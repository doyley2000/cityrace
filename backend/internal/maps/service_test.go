package maps

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/doyley2000/cityrace/backend/internal/assets"
	"github.com/doyley2000/cityrace/backend/internal/mapdef"
	"github.com/doyley2000/cityrace/backend/internal/maps/store"
	"github.com/doyley2000/cityrace/backend/internal/platform/db/dbtest"
)

const seedID = "nyc-midtown-to-the-park"

func newService(t *testing.T) (*Service, *pgxpool.Pool, uuid.UUID) {
	pool := dbtest.Pool(t)
	v, err := mapdef.New()
	if err != nil {
		t.Fatal(err)
	}
	editor := uuid.Must(uuid.NewV7())
	if _, err := pool.Exec(t.Context(), `INSERT INTO users (id, display_name, roles) VALUES ($1, 'Ed', ARRAY['player','editor'])`, editor); err != nil {
		t.Fatal(err)
	}
	return NewService(pool, v, allUploaded{}), pool, editor
}

// allUploaded treats every storage key as a verified upload (asset uploads
// themselves are tested in internal/server against MinIO).
type allUploaded struct{}

func (allUploaded) Verified(_ context.Context, keys []string) (map[string]assets.Verified, error) {
	out := map[string]assets.Verified{}
	for _, k := range keys {
		s := sha256.Sum256([]byte(k))
		out[k] = assets.Verified{Bytes: 1000, SHA256: hex.EncodeToString(s[:])}
	}
	return out, nil
}

func seedDoc(t *testing.T) []byte {
	b, err := os.ReadFile("../../../docs/seed-maps/" + seedID + ".json")
	if err != nil {
		t.Fatal(err)
	}
	// Drafts carry version 0; the server assigns the real number on publish.
	b, err = rewriteMeta(b, seedID, 0)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestDraftLifecycle(t *testing.T) {
	s, _, ed := newService(t)
	ctx := t.Context()

	m, err := s.Create(ctx, "midtown-test", nil, nil, ed)
	if err != nil {
		t.Fatal(err)
	}
	if m.Status() != "draft" || m.ETag != `"r1"` || m.Title != "midtown-test" {
		t.Fatalf("created %+v", m)
	}
	if _, err := s.Create(ctx, "midtown-test", nil, nil, ed); !errors.Is(err, ErrExists) {
		t.Errorf("duplicate create: %v", err)
	}
	// The skeleton saves fine but is not publishable (no stops).
	if r := s.Validate("midtown-test", m.Draft); r.Valid {
		t.Error("skeleton should not be publishable")
	}

	// Save with the right ETag bumps it; a second save with the old ETag is stale.
	draft, _ := rewriteMeta(seedDoc(t), "midtown-test", 0)
	m2, rep, err := s.SaveDraft(ctx, "midtown-test", m.ETag, draft, ed)
	if err != nil || !rep.Valid || m2.ETag != `"r2"` || m2.Title != "Midtown to the Park" || *m2.City != "New York City" {
		t.Fatalf("save: %v %+v %+v", err, rep, m2)
	}
	if _, _, err := s.SaveDraft(ctx, "midtown-test", m.ETag, draft, ed); !errors.Is(err, ErrStale) {
		t.Errorf("stale save: %v", err)
	}
	if _, _, err := s.SaveDraft(ctx, "nope", `"r1"`, draft, ed); !errors.Is(err, ErrNotFound) {
		t.Errorf("save unknown map: %v", err)
	}

	// An invalid draft still saves, with its problems reported.
	bad, _ := rewriteMeta(seedDoc(t), "someone-else", 0)
	m3, rep, err := s.SaveDraft(ctx, "midtown-test", m2.ETag, bad, ed)
	if err != nil || rep.Valid || rep.Issues[0].Rule != RuleMapIDMismatch {
		t.Fatalf("invalid save: %v %+v", err, rep)
	}
	if _, err := s.Publish(ctx, "midtown-test", m3.ETag, PublishParams{MakeCurrent: true}, ed); !errors.Is(err, ErrInvalid) {
		t.Errorf("publish invalid: %v", err)
	}

	// List and search.
	if _, err := s.Create(ctx, "brooklyn-bridge", nil, nil, ed); err != nil {
		t.Fatal(err)
	}
	page, next, err := s.List(ctx, "", "", 1)
	if err != nil || len(page) != 1 || page[0].ID != "brooklyn-bridge" || next != "brooklyn-bridge" {
		t.Fatalf("list page 1: %v %v %q", err, page, next)
	}
	page, next, _ = s.List(ctx, "", next, 1)
	if len(page) != 1 || page[0].ID != "midtown-test" || next != "" {
		t.Errorf("list page 2: %v %q", page, next)
	}
	if page, _, _ := s.List(ctx, "park", "", 10); len(page) != 1 || page[0].ID != "midtown-test" {
		t.Errorf("search by title: %v", page)
	}

	// Archive is idempotent and blocks saves.
	if err := s.Archive(ctx, "midtown-test", ed); err != nil {
		t.Fatal(err)
	}
	if err := s.Archive(ctx, "midtown-test", ed); err != nil {
		t.Errorf("second archive: %v", err)
	}
	if _, _, err := s.SaveDraft(ctx, "midtown-test", m3.ETag, draft, ed); !errors.Is(err, ErrArchived) {
		t.Errorf("save archived: %v", err)
	}
	if err := s.Archive(ctx, "nope", ed); !errors.Is(err, ErrNotFound) {
		t.Errorf("archive unknown: %v", err)
	}
}

func TestPublishAndVersions(t *testing.T) {
	s, _, ed := newService(t)
	ctx := t.Context()

	m, err := s.Create(ctx, seedID, seedDoc(t), nil, ed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Publish(ctx, seedID, `"r99"`, PublishParams{}, ed); !errors.Is(err, ErrStale) {
		t.Errorf("publish with stale etag: %v", err)
	}
	notes := "First cut"
	v1, err := s.Publish(ctx, seedID, m.ETag, PublishParams{ReleaseNotes: &notes, MakeCurrent: true}, ed)
	if err != nil {
		t.Fatal(err)
	}
	if v1.Version != 1 || v1.Status != "current" || v1.SchemaVersion != "1.0.0" || *v1.ReleaseNotes != notes {
		t.Fatalf("v1 = %+v", v1)
	}
	if _, err := s.Publish(ctx, seedID, m.ETag, PublishParams{}, ed); !errors.Is(err, ErrUnchanged) {
		t.Errorf("republish same revision: %v", err)
	}
	got, _ := s.Get(ctx, seedID)
	if got.Status() != "published" || got.HasUnpublishedChanges() || *got.CurrentVersion != 1 {
		t.Errorf("after publish: %s %v %v", got.Status(), got.HasUnpublishedChanges(), got.CurrentVersion)
	}

	// The stored document has map.version = 1 and hashes to document_sha256 in canonical form.
	stored, err := s.GetVersion(ctx, seedID, 1)
	if err != nil {
		t.Fatal(err)
	}
	canon, _ := rewriteMeta(stored.Document, seedID, 1)
	sum := sha256.Sum256(canon)
	if hex.EncodeToString(sum[:]) != stored.DocumentSha256 {
		t.Error("document_sha256 does not match the stored document")
	}
	var meta struct {
		Map struct{ Version int } `json:"map"`
	}
	_ = json.Unmarshal(stored.Document, &meta)
	if meta.Map.Version != 1 {
		t.Errorf("stored map.version = %d", meta.Map.Version)
	}

	// Edit, publish v2 without making it current.
	m, _, _ = s.SaveDraft(ctx, seedID, got.ETag, seedDoc(t), ed)
	if !m.HasUnpublishedChanges() {
		t.Error("save after publish should leave unpublished changes")
	}
	v2, err := s.Publish(ctx, seedID, m.ETag, PublishParams{MakeCurrent: false}, ed)
	if err != nil || v2.Version != 2 || v2.Status != "published" {
		t.Fatalf("v2 = %+v %v", v2, err)
	}

	// Make v2 current, then retire it: no current version remains.
	if v, err := s.SetVersionStatus(ctx, seedID, 2, "current", ed); err != nil || v.Status != "current" {
		t.Fatalf("make current: %+v %v", v, err)
	}
	if v, err := s.SetVersionStatus(ctx, seedID, 2, "retired", ed); err != nil || v.Status != "retired" {
		t.Fatalf("retire: %+v %v", v, err)
	}
	vs, _ := s.ListVersions(ctx, seedID)
	if len(vs) != 2 || vs[0].Version != 2 || vs[0].Status != "retired" || vs[1].Status != "published" {
		t.Errorf("versions = %+v", vs)
	}
	if got, _ := s.Get(ctx, seedID); got.CurrentVersion != nil {
		t.Errorf("current after retire = %v", *got.CurrentVersion)
	}
	if _, err := s.SetVersionStatus(ctx, seedID, 9, "current", ed); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown version: %v", err)
	}

	// Clone a published version into a new map: map.id rewritten, version 0.
	c, err := s.Create(ctx, "midtown-remix", nil, &store.GetVersionParams{MapID: seedID, Version: 1}, ed)
	if err != nil {
		t.Fatal(err)
	}
	if r := s.Validate("midtown-remix", c.Draft); !r.Valid {
		t.Errorf("clone not valid: %+v", r.Issues)
	}
	if _, err := s.Create(ctx, "x-clone", nil, &store.GetVersionParams{MapID: seedID, Version: 7}, ed); !errors.Is(err, ErrCloneNotFound) {
		t.Errorf("clone of missing version: %v", err)
	}
}

// Two editors publishing the same draft at once: one wins, the other is told it is already published.
func TestConcurrentPublish(t *testing.T) {
	s, _, ed := newService(t)
	ctx := context.Background()
	m, err := s.Create(ctx, seedID, seedDoc(t), nil, ed)
	if err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := s.Publish(ctx, seedID, m.ETag, PublishParams{MakeCurrent: true}, ed)
			errs <- err
		}()
	}
	e1, e2 := <-errs, <-errs
	oneWon := e1 == nil && errors.Is(e2, ErrUnchanged) || e2 == nil && errors.Is(e1, ErrUnchanged)
	if !oneWon {
		t.Fatalf("want one success and one ErrUnchanged: %v / %v", e1, e2)
	}
	vs, _ := s.ListVersions(ctx, seedID)
	if len(vs) != 1 {
		t.Errorf("versions = %d", len(vs))
	}
}

func TestSeedIsIdempotent(t *testing.T) {
	s, _, _ := newService(t)
	ctx := t.Context()
	doc := seedDoc(t)
	for i, want := range []string{"created", "unchanged"} {
		if got, err := s.Seed(ctx, seedID, doc); err != nil || got != want {
			t.Fatalf("run %d: %q %v", i, got, err)
		}
	}
	var d map[string]any
	_ = json.Unmarshal(doc, &d)
	d["map"].(map[string]any)["difficulty"] = "hard"
	changed, _ := json.Marshal(d)
	if got, err := s.Seed(ctx, seedID, changed); err != nil || got != "updated" {
		t.Fatalf("changed seed: %q %v", got, err)
	}
	vs, _ := s.ListVersions(ctx, seedID)
	if len(vs) != 2 || vs[0].Status != "current" || vs[0].PublishedBy != nil {
		t.Errorf("versions = %+v", vs)
	}
}
