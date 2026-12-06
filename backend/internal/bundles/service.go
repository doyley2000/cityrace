package bundles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/doyley2000/cityrace/backend/internal/maps/store"
)

var (
	ErrNotFound = errors.New("bundle not found")
	ErrGone     = errors.New("version retired or map archived")
)

// URLTTL is how long presigned asset URLs in a served bundle stay valid.
const URLTTL = 24 * time.Hour

// Presigner signs asset downloads (satisfied by *s3.Client).
type Presigner interface {
	PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error)
}

type Service struct {
	pool *pgxpool.Pool
	urls Presigner
}

func NewService(pool *pgxpool.Pool, p Presigner) *Service { return &Service{pool: pool, urls: p} }

// Asset is a download manifest entry.
type Asset struct {
	ID, URI, SHA256, MimeType string
	Bytes                     int64
	RequiredOffline           bool
}

// Bundle is a stored bundle with presigned asset URIs filled in.
type Bundle struct {
	MapID       string
	Version     int
	SHA256      string
	GeneratedAt time.Time
	ExpiresAt   time.Time
	Document    []byte // bundle form, assets carry uri
	Assets      []Asset
	TotalBytes  int64
}

// ETag is the bundle's entity tag. It names the content (bundle_sha256), not
// the presigned URIs, so a client holding the bundle gets 304; one that needs
// fresh URIs fetches without If-None-Match.
func ETag(sha string) string { return `"` + sha + `"` }

// Lookup returns the bundle's sha256 without presigning, for conditional GETs.
func (s *Service) Lookup(ctx context.Context, mapID string, version int) (string, error) {
	row, err := s.row(ctx, mapID, version)
	if err != nil {
		return "", err
	}
	return *row.BundleSha256, nil
}

func (s *Service) row(ctx context.Context, mapID string, version int) (store.GetBundleRow, error) {
	row, err := store.New(s.pool).GetBundle(ctx, store.GetBundleParams{MapID: mapID, Version: int32(version)})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return row, ErrNotFound
	case err != nil:
		return row, err
	case row.Status == "retired" || row.ArchivedAt != nil:
		return row, ErrGone
	case row.Bundle == nil || row.BundleSha256 == nil: // published before bundles existed
		return row, ErrNotFound
	}
	return row, nil
}

// Get returns a published, live version's bundle with asset URIs presigned
// for URLTTL. Retired versions and archived maps are ErrGone.
func (s *Service) Get(ctx context.Context, mapID string, version int) (Bundle, error) {
	row, err := s.row(ctx, mapID, version)
	if err != nil {
		return Bundle{}, err
	}
	keys, err := storageKeys(row.Document)
	if err != nil {
		return Bundle{}, err
	}
	var d map[string]any
	if err := json.Unmarshal(row.Bundle, &d); err != nil {
		return Bundle{}, fmt.Errorf("decode bundle: %w", err)
	}
	out := Bundle{
		MapID: row.MapID, Version: int(row.Version), SHA256: *row.BundleSha256,
		GeneratedAt: row.PublishedAt.UTC(), ExpiresAt: time.Now().Add(URLTTL).UTC(),
	}
	list, _ := d["assets"].([]any)
	for _, a := range list {
		asset := a.(map[string]any)
		id, _ := asset["id"].(string)
		uri, err := s.urls.PresignGet(ctx, keys[id], URLTTL)
		if err != nil {
			return Bundle{}, err
		}
		asset["uri"] = uri
		e := Asset{ID: id, URI: uri, RequiredOffline: true}
		e.SHA256, _ = asset["sha256"].(string)
		e.MimeType, _ = asset["mime_type"].(string)
		if b, ok := asset["bytes"].(float64); ok {
			e.Bytes = int64(b)
		}
		if r, ok := asset["required_offline"].(bool); ok {
			e.RequiredOffline = r
		}
		out.Assets = append(out.Assets, e)
		out.TotalBytes += e.Bytes
	}
	if out.Document, err = json.Marshal(d); err != nil {
		return Bundle{}, err
	}
	out.TotalBytes += int64(len(out.Document))
	return out, nil
}

// storageKeys maps asset id to storage key from the frozen authoring document.
func storageKeys(doc []byte) (map[string]string, error) {
	var d struct {
		Assets []struct {
			ID         string `json:"id"`
			StorageKey string `json:"storage_key"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(doc, &d); err != nil {
		return nil, fmt.Errorf("decode document: %w", err)
	}
	out := make(map[string]string, len(d.Assets))
	for _, a := range d.Assets {
		out[a.ID] = a.StorageKey
	}
	return out, nil
}
