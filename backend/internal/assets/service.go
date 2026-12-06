// Package assets owns map asset uploads (audio, images, future AR media): it
// hands out presigned PUTs, verifies what was uploaded, and answers which
// storage keys hold verified bytes, so publishing can freeze the manifest.
package assets

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/doyley2000/cityrace/backend/internal/assets/store"
	"github.com/doyley2000/cityrace/backend/internal/platform/s3"
)

var (
	ErrUnsupported    = errors.New("unsupported media type")
	ErrTooLarge       = errors.New("asset too large for its type")
	ErrUploadNotFound = errors.New("upload not found")
	ErrNotUploaded    = errors.New("no object at the upload URL yet")
	ErrMismatch       = errors.New("uploaded object does not match the upload slot")
)

// UploadTTL is how long a presigned PUT stays valid.
const UploadTTL = 15 * time.Minute

// Bucket is the object storage the service needs (satisfied by *s3.Client).
type Bucket interface {
	PresignPut(ctx context.Context, key, contentType string, size int64, sha256Hex string, ttl time.Duration) (s3.PutURL, error)
	PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error)
	Size(ctx context.Context, key string) (int64, error)
	Open(ctx context.Context, key string) (io.ReadCloser, error)
	Put(ctx context.Context, key, contentType string, body []byte) error
}

type Service struct {
	pool   *pgxpool.Pool
	bucket Bucket
}

func NewService(pool *pgxpool.Pool, b Bucket) *Service { return &Service{pool: pool, bucket: b} }

// Bucket returns the assets bucket (the bundle builder presigns downloads with it).
func (s *Service) Bucket() Bucket { return s.bucket }

// NewUpload is a request for an upload slot.
type NewUpload struct {
	MapID, AssetID, Kind, MimeType string
	Bytes                          int64
	SHA256                         string // optional; when set the PUT must match it
}

// Slot is a presigned upload.
type Slot struct {
	ID         uuid.UUID
	StorageKey string
	s3.PutURL
}

// CreateUpload records a pending upload and presigns its PUT.
func (s *Service) CreateUpload(ctx context.Context, in NewUpload, by uuid.UUID) (Slot, error) {
	mt, ok := mediaTypes[in.MimeType]
	if !ok || mt.kind != in.Kind {
		return Slot{}, fmt.Errorf("%w: %s is not accepted for kind %s", ErrUnsupported, in.MimeType, in.Kind)
	}
	if in.Bytes > mt.maxBytes {
		return Slot{}, fmt.Errorf("%w: %s uploads are limited to %d MB", ErrTooLarge, in.MimeType, mt.maxBytes/mb)
	}
	id := uuid.Must(uuid.NewV7())
	key := fmt.Sprintf("maps/%s/%s/%s%s", in.MapID, in.AssetID, id, mt.ext)
	put, err := s.bucket.PresignPut(ctx, key, in.MimeType, in.Bytes, in.SHA256, UploadTTL)
	if err != nil {
		return Slot{}, err
	}
	var sum *string
	if in.SHA256 != "" {
		sum = &in.SHA256
	}
	if _, err := store.New(s.pool).CreateUpload(ctx, store.CreateUploadParams{
		ID: id, MapID: in.MapID, AssetID: in.AssetID, Kind: in.Kind, MimeType: in.MimeType,
		Bytes: in.Bytes, DeclaredSha256: sum, StorageKey: key, CreatedBy: nilUUID(by),
	}); err != nil {
		return Slot{}, fmt.Errorf("create upload: %w", err)
	}
	return Slot{ID: id, StorageKey: key, PutURL: put}, nil
}

func nilUUID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

// Complete verifies the uploaded object (size, sniffed type, sha256) and marks
// the upload ready. Completing a ready upload again returns it unchanged. On a
// mismatch the upload stays pending, so the editor can PUT again and retry.
func (s *Service) Complete(ctx context.Context, id uuid.UUID) (store.AssetUpload, error) {
	q := store.New(s.pool)
	u, err := q.GetUpload(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.AssetUpload{}, ErrUploadNotFound
	} else if err != nil {
		return store.AssetUpload{}, err
	}
	if u.Status == "ready" {
		return u, nil
	}
	sum, err := s.verify(ctx, u)
	if err != nil {
		return store.AssetUpload{}, err
	}
	ready, err := q.MarkReady(ctx, store.MarkReadyParams{ID: id, Sha256: &sum})
	if errors.Is(err, pgx.ErrNoRows) { // completed concurrently
		return q.GetUpload(ctx, id)
	}
	return ready, err
}

func (s *Service) verify(ctx context.Context, u store.AssetUpload) (string, error) {
	size, err := s.bucket.Size(ctx, u.StorageKey)
	if errors.Is(err, s3.ErrNotFound) {
		return "", ErrNotUploaded
	} else if err != nil {
		return "", err
	}
	if size != u.Bytes {
		return "", fmt.Errorf("%w: %d bytes uploaded, %d declared", ErrMismatch, size, u.Bytes)
	}
	body, err := s.bucket.Open(ctx, u.StorageKey)
	if err != nil {
		return "", err
	}
	defer func() { _ = body.Close() }()
	head := make([]byte, 512)
	n, err := io.ReadFull(body, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("read object: %w", err)
	}
	head = head[:n]
	if !mediaTypes[u.MimeType].sniff(head) {
		return "", fmt.Errorf("%w: the file content is not %s", ErrMismatch, u.MimeType)
	}
	h := sha256.New()
	h.Write(head)
	if _, err := io.Copy(h, body); err != nil {
		return "", fmt.Errorf("read object: %w", err)
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if u.DeclaredSha256 != nil && *u.DeclaredSha256 != sum {
		return "", fmt.Errorf("%w: sha256 differs from the declared one", ErrMismatch)
	}
	return sum, nil
}

// Verified is the frozen size and checksum of a ready upload.
type Verified struct {
	Bytes  int64
	SHA256 string
}

// Verified returns the ready uploads among keys, by storage key.
func (s *Service) Verified(ctx context.Context, keys []string) (map[string]Verified, error) {
	rows, err := store.New(s.pool).ReadyByKeys(ctx, keys)
	if err != nil {
		return nil, fmt.Errorf("ready uploads: %w", err)
	}
	out := make(map[string]Verified, len(rows))
	for _, r := range rows {
		out[r.StorageKey] = Verified{Bytes: r.Bytes, SHA256: *r.Sha256}
	}
	return out, nil
}

// Adopt records the object at key as a verified upload of asset assetID, so a
// map that names key can publish. It is for the seed loader: if the object is
// missing and placeholder is true, it first writes a small placeholder object
// (local dev has no real seed media). Adopting a key that is already ready is
// a no-op. The type sniff is skipped: the bytes did not come through an upload.
func (s *Service) Adopt(ctx context.Context, mapID, assetID, kind, mimeType, key string, placeholder bool) error {
	if v, err := s.Verified(ctx, []string{key}); err != nil {
		return err
	} else if _, ok := v[key]; ok {
		return nil
	}
	if _, err := s.bucket.Size(ctx, key); errors.Is(err, s3.ErrNotFound) && placeholder {
		if err := s.bucket.Put(ctx, key, mimeType, []byte("cityrace placeholder for "+key+"\n")); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	body, err := s.bucket.Open(ctx, key)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()
	h := sha256.New()
	n, err := io.Copy(h, body)
	if err != nil {
		return fmt.Errorf("read %s: %w", key, err)
	}
	sum := hex.EncodeToString(h.Sum(nil))
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		u, err := q.CreateUpload(ctx, store.CreateUploadParams{
			ID: uuid.Must(uuid.NewV7()), MapID: mapID, AssetID: assetID, Kind: kind, MimeType: mimeType,
			Bytes: n, StorageKey: key,
		})
		if err != nil {
			return fmt.Errorf("record %s: %w", key, err)
		}
		_, err = q.MarkReady(ctx, store.MarkReadyParams{ID: u.ID, Sha256: &sum})
		return err
	})
}
