package server

import (
	"context"
	"net/url"

	"github.com/google/uuid"

	"github.com/doyley2000/cityrace/backend/internal/api/gen"
	"github.com/doyley2000/cityrace/backend/internal/geo"
	"github.com/doyley2000/cityrace/backend/internal/media"
)

// Race media uploads (any racer of the race). Domain logic is in internal/media.

func (h *Handler) CreateMediaUpload(ctx context.Context, req *gen.CreateMediaUploadReq, p gen.CreateMediaUploadParams) (gen.CreateMediaUploadRes, error) {
	user, _ := callerID(ctx)
	in := media.Upload{
		MediaID: uuid.UUID(req.MediaID), Kind: string(req.Kind), MimeType: string(req.MimeType), Bytes: int64(req.Bytes),
		SHA256: req.SHA256.Or(""), StopID: string(req.StopID.Or("")), CapturedAt: req.CapturedAt,
	}
	if f, ok := req.Location.Get(); ok {
		in.Location = &geo.Point{Lat: f.Lat, Lng: f.Lng}
	}
	slot, err := h.deps.Media.CreateUpload(ctx, user, uuid.UUID(p.RaceId), in)
	if res, ok := createMediaUploadProblem(ctx, err); ok {
		return res, nil
	} else if err != nil {
		return nil, err
	}
	u, err := url.Parse(slot.URL)
	if err != nil {
		return nil, err
	}
	return &gen.UploadSlot{
		UploadID: gen.UUID(slot.MediaID), Method: gen.UploadSlotMethodPUT, URL: *u,
		Headers: slot.Headers, ExpiresAt: slot.ExpiresAt, StorageKey: gen.NewOptString(slot.StorageKey),
	}, nil
}
