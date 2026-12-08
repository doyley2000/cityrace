// Package media hands racers presigned upload slots for the photos they take
// during a race: challenge photos and manual check-in evidence. The client
// picks the media_id when the photo is taken, so the event that references it
// can sync before the (larger) upload finishes.
package media

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/doyley2000/cityrace/backend/internal/geo"
	"github.com/doyley2000/cityrace/backend/internal/media/store"
	"github.com/doyley2000/cityrace/backend/internal/platform/httpx"
	"github.com/doyley2000/cityrace/backend/internal/platform/s3"
	"github.com/doyley2000/cityrace/backend/internal/races"
)

const (
	// UploadTTL is how long a slot's URL works. A new slot for the same
	// media_id can be asked for at any time.
	UploadTTL = 30 * time.Minute
	// MaxPhotoBytes caps a photo. Clients downscale per rules.media first.
	MaxPhotoBytes = 15 << 20
	// Window matches sync: uploads are taken for a day after the race closes.
	Window = 24 * time.Hour
)

var extensions = map[string]string{"image/jpeg": ".jpg", "image/heic": ".heic"}

// Upload describes the photo a racer wants to upload.
type Upload struct {
	MediaID    uuid.UUID
	Kind       string // challenge_photo | checkin_evidence | highlight_clip
	MimeType   string
	Bytes      int64
	SHA256     string // optional hex
	StopID     string
	CapturedAt time.Time
	Location   *geo.Point
}

// Check validates the kind, type and size of an upload before any I/O.
func Check(in Upload) error {
	switch {
	case in.Kind == "highlight_clip":
		return httpx.E(http.StatusUnsupportedMediaType, "unsupported_media_type", "highlight clips are not accepted yet")
	case extensions[in.MimeType] == "":
		return httpx.E(http.StatusUnsupportedMediaType, "unsupported_media_type", "photos must be image/jpeg or image/heic")
	case in.Bytes > MaxPhotoBytes:
		return httpx.E(http.StatusRequestEntityTooLarge, "payload_too_large", fmt.Sprintf("photos are limited to %d MB", MaxPhotoBytes>>20))
	}
	return nil
}

// Slot is a presigned PUT for one media item.
type Slot struct {
	MediaID    uuid.UUID
	StorageKey string
	s3.PutURL
}

type Service struct {
	pool   *pgxpool.Pool
	bucket *s3.Client
	races  *races.Service
	now    func() time.Time
}

func NewService(pool *pgxpool.Pool, bucket *s3.Client, rs *races.Service) *Service {
	return &Service{pool: pool, bucket: bucket, races: rs, now: time.Now}
}

// SetClock replaces the clock (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// CreateUpload returns an upload slot for a racer's photo. It is idempotent
// per media_id: asking again returns a fresh URL for the same object, and
// notices when the object has landed. Errors: 404 race_not_found, 403
// not_a_participant, 409 race_not_started / race_closed / media_id_taken,
// 413 payload_too_large, 415 unsupported_media_type.
func (s *Service) CreateUpload(ctx context.Context, user, raceID uuid.UUID, in Upload) (Slot, error) {
	r, err := s.races.Get(ctx, raceID, user)
	if err != nil {
		return Slot{}, err
	}
	if err := Check(in); err != nil {
		return Slot{}, err
	}
	switch {
	case r.StartedAt == nil:
		return Slot{}, httpx.E(http.StatusConflict, "race_not_started", "this race has not started")
	case r.Status != "in_progress" && r.FinishedAt != nil && s.now().After(r.FinishedAt.Add(Window)):
		return Slot{}, httpx.E(http.StatusConflict, "race_closed", "this race closed more than 24 hours ago")
	}
	q := store.New(s.pool)
	key := fmt.Sprintf("races/%s/%s/%s%s", raceID, user, in.MediaID, extensions[in.MimeType])
	existing, err := q.GetMedia(ctx, in.MediaID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		var sum *string
		if in.SHA256 != "" {
			sum = &in.SHA256
		}
		var stop *string
		if in.StopID != "" {
			stop = &in.StopID
		}
		p := store.CreateMediaParams{MediaID: in.MediaID, RaceID: raceID, UserID: user, Kind: in.Kind, MimeType: in.MimeType,
			Bytes: in.Bytes, Sha256: sum, StopID: stop, CapturedAt: in.CapturedAt, StorageKey: key}
		if in.Location != nil {
			p.HasLocation, p.Lat, p.Lng = true, in.Location.Lat, in.Location.Lng
		}
		if err := q.CreateMedia(ctx, p); err != nil {
			return Slot{}, fmt.Errorf("create media: %w", err)
		}
	case err != nil:
		return Slot{}, err
	case existing.RaceID != raceID || existing.UserID != user:
		return Slot{}, httpx.E(http.StatusConflict, "media_id_taken", "this media_id belongs to another upload")
	default:
		// Same photo again: sign for what was first declared, and note an upload that has landed.
		key, in.MimeType, in.Bytes = existing.StorageKey, existing.MimeType, existing.Bytes
		in.SHA256 = ""
		if existing.Sha256 != nil {
			in.SHA256 = *existing.Sha256
		}
		if existing.Status == "pending" {
			if size, err := s.bucket.Size(ctx, key); err == nil && size == existing.Bytes {
				if err := q.MarkUploaded(ctx, in.MediaID); err != nil {
					return Slot{}, err
				}
			}
		}
	}
	put, err := s.bucket.PresignPut(ctx, key, in.MimeType, in.Bytes, in.SHA256, UploadTTL)
	if err != nil {
		return Slot{}, err
	}
	return Slot{MediaID: in.MediaID, StorageKey: key, PutURL: put}, nil
}

// purgeBatch is how many photos one PurgeDeleted pass removes at most; the
// rest waits for the next pass.
const purgeBatch = 500

// PurgeDeleted removes the race photos of deleted accounts: the object first,
// then its row, so a failure leaves the row to try again. It returns how many
// photos went.
func (s *Service) PurgeDeleted(ctx context.Context) (int, error) {
	q := store.New(s.pool)
	rows, err := q.ListDeletedUsersMedia(ctx, purgeBatch)
	if err != nil {
		return 0, fmt.Errorf("list deleted accounts' media: %w", err)
	}
	for i, m := range rows {
		if err := s.bucket.Delete(ctx, m.StorageKey); err != nil {
			return i, err
		}
		if err := q.DeleteMedia(ctx, m.MediaID); err != nil {
			return i, fmt.Errorf("delete media row: %w", err)
		}
	}
	return len(rows), nil
}
