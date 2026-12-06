// Package maps owns map authoring: drafts with optimistic concurrency, validation,
// publishing immutable versions, and version status. HTTP handlers stay thin and
// map the errors below to problems.
package maps

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/doyley2000/cityrace/backend/internal/answer"
	"github.com/doyley2000/cityrace/backend/internal/assets"
	"github.com/doyley2000/cityrace/backend/internal/bundles"
	"github.com/doyley2000/cityrace/backend/internal/mapdef"
	"github.com/doyley2000/cityrace/backend/internal/maps/store"
)

var (
	ErrNotFound      = errors.New("map not found")
	ErrExists        = errors.New("map id already exists")
	ErrArchived      = errors.New("map is archived")
	ErrStale         = errors.New("draft was changed by someone else")
	ErrInvalid       = errors.New("draft has validation errors")
	ErrCloneNotFound = errors.New("clone source version not found")
	ErrUnchanged     = errors.New("this draft revision is already published")
)

// InvalidError carries the report for ErrInvalid.
type InvalidError struct{ Report mapdef.Report }

func (e *InvalidError) Error() string { return ErrInvalid.Error() }
func (e *InvalidError) Unwrap() error { return ErrInvalid }

// RuleMapIDMismatch flags a draft whose map.id differs from the map it is saved under.
const RuleMapIDMismatch = "map_id_mismatch"

// Map is a map row plus its derived fields.
type Map struct {
	store.Map
	ETag string
}

// Status is draft (never published), published or archived.
func (m Map) Status() string {
	switch {
	case m.ArchivedAt != nil:
		return "archived"
	case m.PublishedRevision != nil:
		return "published"
	default:
		return "draft"
	}
}

// HasUnpublishedChanges is true when the draft was saved after the last publish.
func (m Map) HasUnpublishedChanges() bool {
	return m.PublishedRevision == nil || *m.PublishedRevision != m.DraftRevision
}

// Version is a published version; Status is published, current or retired.
type Version struct {
	store.MapVersion
	Status string
}

// AssetVerifier reports which storage keys hold verified uploads (*assets.Service).
type AssetVerifier interface {
	Verified(ctx context.Context, keys []string) (map[string]assets.Verified, error)
}

type Service struct {
	pool   *pgxpool.Pool
	v      *mapdef.Validator
	assets AssetVerifier
}

func NewService(pool *pgxpool.Pool, v *mapdef.Validator, a AssetVerifier) *Service {
	return &Service{pool: pool, v: v, assets: a}
}

// actor is the user recorded as editor/publisher; uuid.Nil (the seed loader) records none.
func actor(by uuid.UUID) *uuid.UUID {
	if by == uuid.Nil {
		return nil
	}
	return &by
}

func wrap(m store.Map) Map { return Map{Map: m, ETag: etag(m.DraftRevision)} }

func etag(rev int32) string { return `"r` + strconv.Itoa(int(rev)) + `"` }

// parseETag accepts `"r7"`, `W/"r7"` or `r7`.
func parseETag(s string) (int32, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "W/")
	s = strings.TrimPrefix(strings.Trim(s, `"`), "r")
	n, err := strconv.ParseInt(s, 10, 32)
	return int32(n), err == nil
}

// Create makes a map with the given draft, a clone of a published version, or a skeleton.
func (s *Service) Create(ctx context.Context, id string, draft []byte, clone *store.GetVersionParams, by uuid.UUID) (Map, error) {
	switch {
	case clone != nil:
		v, err := store.New(s.pool).GetVersion(ctx, *clone)
		if errors.Is(err, pgx.ErrNoRows) {
			return Map{}, ErrCloneNotFound
		} else if err != nil {
			return Map{}, err
		}
		if draft, err = rewriteMeta(v.Document, id, 0); err != nil {
			return Map{}, err
		}
	case draft == nil:
		draft = skeleton(id)
	}
	title, city := summary(draft, id)
	m, err := store.New(s.pool).CreateMap(ctx, store.CreateMapParams{ID: id, Title: title, City: city, Draft: draft, CreatedBy: actor(by)})
	if errors.Is(err, pgx.ErrNoRows) { // ON CONFLICT DO NOTHING
		return Map{}, ErrExists
	}
	if err != nil {
		return Map{}, fmt.Errorf("create map: %w", err)
	}
	return wrap(m), nil
}

func (s *Service) Get(ctx context.Context, id string) (Map, error) {
	m, err := store.New(s.pool).GetMap(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Map{}, ErrNotFound
	}
	if err != nil {
		return Map{}, err
	}
	return wrap(m), nil
}

// List returns up to limit maps after the cursor (a map id), and the next cursor.
func (s *Service) List(ctx context.Context, q, cursor string, limit int) ([]Map, string, error) {
	var qp *string
	if q != "" {
		qp = &q
	}
	rows, err := store.New(s.pool).ListMaps(ctx, store.ListMapsParams{After: cursor, Q: qp, Lim: int32(limit + 1)})
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		next = rows[limit-1].ID
	}
	out := make([]Map, len(rows))
	for i, r := range rows {
		out[i] = wrap(r)
	}
	return out, next, nil
}

func (s *Service) Archive(ctx context.Context, id string, by uuid.UUID) error {
	n, err := store.New(s.pool).ArchiveMap(ctx, store.ArchiveMapParams{ID: id, UpdatedBy: actor(by)})
	if err != nil {
		return err
	}
	if n == 0 {
		if _, err := s.Get(ctx, id); err != nil {
			return err
		}
		return nil // already archived: idempotent
	}
	return nil
}

// SaveDraft replaces the draft when ifMatch is the current ETag. Incomplete drafts
// are saved; the report says what publishing still needs.
func (s *Service) SaveDraft(ctx context.Context, id, ifMatch string, draft []byte, by uuid.UUID) (Map, mapdef.Report, error) {
	rev, ok := parseETag(ifMatch)
	if !ok {
		return Map{}, mapdef.Report{}, ErrStale
	}
	title, city := summary(draft, id)
	m, err := store.New(s.pool).SaveDraft(ctx, store.SaveDraftParams{
		ID: id, Draft: draft, Title: title, City: city, UpdatedBy: actor(by), DraftRevision: rev,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		cur, gerr := s.Get(ctx, id)
		switch {
		case gerr != nil:
			return Map{}, mapdef.Report{}, gerr
		case cur.ArchivedAt != nil:
			return Map{}, mapdef.Report{}, ErrArchived
		default:
			return Map{}, mapdef.Report{}, ErrStale
		}
	}
	if err != nil {
		return Map{}, mapdef.Report{}, fmt.Errorf("save draft: %w", err)
	}
	return wrap(m), s.Validate(id, m.Draft), nil
}

// Validate checks a draft for publishing: the map schema, semantic rules, and
// that map.id matches the map it belongs to.
func (s *Service) Validate(id string, draft []byte) mapdef.Report {
	r := s.v.Validate(draft, mapdef.Authoring)
	var meta struct {
		Map struct {
			ID string `json:"id"`
		} `json:"map"`
	}
	if json.Unmarshal(draft, &meta) == nil && meta.Map.ID != "" && meta.Map.ID != id {
		r.Issues = append(r.Issues, mapdef.Issue{
			Path: "/map/id", Rule: RuleMapIDMismatch, Severity: mapdef.SeverityError,
			Message: fmt.Sprintf("map.id %q must equal the map id %q", meta.Map.ID, id),
		})
		r.Valid = false
	}
	return r
}

// PublishParams are the optional publish inputs.
type PublishParams struct {
	ReleaseNotes *string
	MakeCurrent  bool
}

// Publish freezes the draft (at ifMatch) as version previous+1: asset bytes and
// sha256 come from their verified uploads, and the offline bundle is built with
// fresh answer salts.
func (s *Service) Publish(ctx context.Context, id, ifMatch string, p PublishParams, by uuid.UUID) (Version, error) {
	rev, ok := parseETag(ifMatch)
	if !ok {
		return Version{}, ErrStale
	}
	var out Version
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		m, err := q.GetMapForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if m.ArchivedAt != nil {
			return ErrArchived
		}
		if m.DraftRevision != rev {
			return ErrStale
		}
		if m.PublishedRevision != nil && *m.PublishedRevision == rev {
			return ErrUnchanged // also makes a double-click or a racing second publish harmless
		}
		if r := s.Validate(id, m.Draft); !r.Valid {
			return &InvalidError{Report: r}
		}
		next, err := q.NextVersion(ctx, id)
		if err != nil {
			return err
		}
		doc, err := rewriteMeta(m.Draft, id, int(next))
		if err != nil {
			return err
		}
		doc, err = s.freeze(ctx, doc)
		if err != nil {
			return err
		}
		b, err := bundles.Build(doc, func(string) string { return answer.NewSalt() })
		if err != nil {
			return fmt.Errorf("build bundle: %w", err)
		}
		var sv struct {
			SchemaVersion string `json:"schema_version"`
		}
		_ = json.Unmarshal(doc, &sv)
		start := startPoint(doc)
		sum := sha256.Sum256(doc)
		v, err := q.InsertVersion(ctx, store.InsertVersionParams{
			MapID: id, Version: next, SchemaVersion: sv.SchemaVersion, Document: doc,
			DocumentSha256: hex.EncodeToString(sum[:]), ReleaseNotes: p.ReleaseNotes, PublishedBy: actor(by),
			Bundle: b.Document, BundleSha256: &b.SHA256, BundleBytes: &b.Bytes, StartLat: start.Lat, StartLng: start.Lng,
		})
		if err != nil {
			return fmt.Errorf("insert version: %w", err)
		}
		if err := q.MarkPublished(ctx, store.MarkPublishedParams{ID: id, UpdatedBy: actor(by), MakeCurrent: p.MakeCurrent, Version: next}); err != nil {
			return err
		}
		cur := m.CurrentVersion
		if p.MakeCurrent {
			cur = &next
		}
		out = versionStatus(v, cur)
		return nil
	})
	return out, err
}

func versionStatus(v store.MapVersion, current *int32) Version {
	st := v.Status
	if st == "published" && current != nil && *current == v.Version {
		st = "current"
	}
	return Version{MapVersion: v, Status: st}
}

func (s *Service) ListVersions(ctx context.Context, id string) ([]Version, error) {
	m, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	rows, err := store.New(s.pool).ListVersions(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]Version, len(rows))
	for i, r := range rows {
		out[i] = versionStatus(r, m.CurrentVersion)
	}
	return out, nil
}

func (s *Service) GetVersion(ctx context.Context, id string, version int) (Version, error) {
	m, err := s.Get(ctx, id)
	if err != nil {
		return Version{}, err
	}
	v, err := store.New(s.pool).GetVersion(ctx, store.GetVersionParams{MapID: id, Version: int32(version)})
	if errors.Is(err, pgx.ErrNoRows) {
		return Version{}, ErrNotFound
	} else if err != nil {
		return Version{}, err
	}
	return versionStatus(v, m.CurrentVersion), nil
}

// SetVersionStatus makes a version current (un-retiring it if needed) or retires it.
// Retiring the current version leaves the map with no current version, so it
// leaves the catalogue until another version is made current.
func (s *Service) SetVersionStatus(ctx context.Context, id string, version int, status string, by uuid.UUID) (Version, error) {
	var out Version
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		m, err := q.GetMapForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if m.ArchivedAt != nil {
			return ErrArchived
		}
		ver := int32(version)
		stored, cur := "published", m.CurrentVersion
		switch status {
		case "current":
			cur = &ver
		case "retired":
			stored = "retired"
			if cur != nil && *cur == ver {
				cur = nil
			}
		default:
			return fmt.Errorf("unknown status %q", status)
		}
		v, err := q.SetVersionStatus(ctx, store.SetVersionStatusParams{MapID: id, Version: ver, Status: stored})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if err := q.SetCurrentVersion(ctx, store.SetCurrentVersionParams{ID: id, CurrentVersion: cur, UpdatedBy: actor(by)}); err != nil {
			return err
		}
		out = versionStatus(v, cur)
		return nil
	})
	return out, err
}

// Seed makes doc the current published version of map id (used by cmd/seed for
// docs/seed-maps). It creates the map if needed and publishes only when the
// content differs from the latest version, so running it again is a no-op.
// It reports "created", "updated" or "unchanged".
func (s *Service) Seed(ctx context.Context, id string, doc []byte) (string, error) {
	draft, err := rewriteMeta(doc, id, 0)
	if err != nil {
		return "", err
	}
	m, err := s.Get(ctx, id)
	result := "updated"
	switch {
	case errors.Is(err, ErrNotFound):
		if m, err = s.Create(ctx, id, draft, nil, uuid.Nil); err != nil {
			return "", err
		}
		result = "created"
	case err != nil:
		return "", err
	case m.ArchivedAt != nil:
		return "", ErrArchived
	default:
		vs, err := s.ListVersions(ctx, id)
		if err != nil {
			return "", err
		}
		if len(vs) > 0 {
			canon, err := rewriteMeta(doc, id, int(vs[0].Version))
			if err != nil {
				return "", err
			}
			if frozen, err := s.freeze(ctx, canon); err == nil { // on error, publish below reports it
				sum := sha256.Sum256(frozen)
				if hex.EncodeToString(sum[:]) == vs[0].DocumentSha256 {
					return "unchanged", nil
				}
			}
		}
		if m, _, err = s.SaveDraft(ctx, id, m.ETag, draft, uuid.Nil); err != nil {
			return "", err
		}
	}
	if _, err := s.Publish(ctx, id, m.ETag, PublishParams{MakeCurrent: true}, uuid.Nil); err != nil {
		return "", err
	}
	return result, nil
}
