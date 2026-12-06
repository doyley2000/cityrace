package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/doyley2000/cityrace/backend/internal/api/gen"
	"github.com/doyley2000/cityrace/backend/internal/assets"
)

// Admin asset uploads (editor or admin role). Domain logic is in internal/assets.

func (h *Handler) AdminCreateAssetUpload(ctx context.Context, req *gen.AdminCreateAssetUploadReq) (gen.AdminCreateAssetUploadRes, error) {
	by, pr := editor(ctx)
	if pr != nil {
		return (*gen.AdminCreateAssetUploadForbidden)(pr), nil
	}
	slot, err := h.deps.Assets.CreateUpload(ctx, assets.NewUpload{
		MapID: string(req.MapID), AssetID: string(req.AssetID), Kind: string(req.Kind),
		MimeType: req.MimeType, Bytes: int64(req.Bytes), SHA256: req.SHA256.Or(""),
	}, by)
	switch {
	case errors.Is(err, assets.ErrUnsupported):
		return (*gen.AdminCreateAssetUploadUnsupportedMediaType)(problem(ctx, http.StatusUnsupportedMediaType, "unsupported_media_type", err.Error())), nil
	case errors.Is(err, assets.ErrTooLarge):
		return (*gen.AdminCreateAssetUploadRequestEntityTooLarge)(problem(ctx, http.StatusRequestEntityTooLarge, "asset_too_large", err.Error())), nil
	case err != nil:
		return nil, err
	}
	u, err := url.Parse(slot.URL)
	if err != nil {
		return nil, err
	}
	return &gen.UploadSlot{
		UploadID: gen.UUID(slot.ID), Method: gen.UploadSlotMethodPUT, URL: *u,
		Headers: slot.Headers, ExpiresAt: slot.ExpiresAt, StorageKey: gen.NewOptString(slot.StorageKey),
	}, nil
}

func (h *Handler) AdminCompleteAssetUpload(ctx context.Context, p gen.AdminCompleteAssetUploadParams) (gen.AdminCompleteAssetUploadRes, error) {
	if _, pr := editor(ctx); pr != nil {
		return (*gen.AdminCompleteAssetUploadForbidden)(pr), nil
	}
	u, err := h.deps.Assets.Complete(ctx, uuid.UUID(p.UploadId))
	// The contract has no 404 here; an unknown upload is a 409 like the other
	// "this upload cannot be completed" cases.
	conflict := func(code string) (gen.AdminCompleteAssetUploadRes, error) {
		return (*gen.AdminCompleteAssetUploadConflict)(problem(ctx, http.StatusConflict, code, err.Error())), nil
	}
	switch {
	case errors.Is(err, assets.ErrUploadNotFound):
		return conflict("upload_not_found")
	case errors.Is(err, assets.ErrNotUploaded):
		return conflict("upload_missing")
	case errors.Is(err, assets.ErrMismatch):
		return conflict("upload_mismatch")
	case err != nil:
		return nil, err
	}
	return &gen.AdminCompleteAssetUploadOK{
		ID: gen.Slug(u.AssetID), Kind: u.Kind, MimeType: u.MimeType, StorageKey: u.StorageKey,
		Bytes: int(u.Bytes), SHA256: *u.Sha256,
	}, nil
}
