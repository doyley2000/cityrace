package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/doyley2000/cityrace/backend/internal/api/gen"
	"github.com/doyley2000/cityrace/backend/internal/bundles"
)

// Offline bundle download (any signed-in user).

func (h *Handler) GetRaceBundle(ctx context.Context, p gen.GetRaceBundleParams) (gen.GetRaceBundleRes, error) {
	id, ver := string(p.MapId), p.Version
	fail := func(err error) (gen.GetRaceBundleRes, error) {
		switch {
		case errors.Is(err, bundles.ErrNotFound):
			return (*gen.GetRaceBundleNotFound)(problem(ctx, http.StatusNotFound, "bundle_not_found", "no published version with that number")), nil
		case errors.Is(err, bundles.ErrGone):
			return (*gen.GetRaceBundleGone)(problem(ctx, http.StatusGone, "version_retired", "this version is retired or the map is archived")), nil
		}
		return nil, err
	}
	if inm, ok := p.IfNoneMatch.Get(); ok {
		sha, err := h.deps.Bundles.Lookup(ctx, id, ver)
		if err != nil {
			return fail(err)
		}
		if etagMatch(inm, bundles.ETag(sha)) {
			return &gen.GetRaceBundleNotModified{}, nil
		}
	}
	b, err := h.deps.Bundles.Get(ctx, id, ver)
	if err != nil {
		return fail(err)
	}
	var doc gen.MapDefinition
	if err := doc.UnmarshalJSON(b.Document); err != nil {
		return nil, err
	}
	out := gen.RaceBundle{
		MapID: gen.Slug(b.MapID), Version: b.Version, BundleSHA256: b.SHA256, GeneratedAt: b.GeneratedAt,
		AssetsExpireAt: b.ExpiresAt, Document: doc, Assets: make([]gen.RaceBundleAssetsItem, 0, len(b.Assets)),
		TotalBytes: gen.NewOptInt(int(b.TotalBytes)),
	}
	for _, a := range b.Assets {
		u, err := url.Parse(a.URI)
		if err != nil {
			return nil, err
		}
		item := gen.RaceBundleAssetsItem{ID: gen.Slug(a.ID), URI: *u, Bytes: int(a.Bytes), SHA256: a.SHA256, RequiredOffline: a.RequiredOffline}
		if a.MimeType != "" {
			item.MimeType = gen.NewOptString(a.MimeType)
		}
		out.Assets = append(out.Assets, item)
	}
	return &gen.RaceBundleHeaders{ETag: gen.NewOptString(bundles.ETag(b.SHA256)), Response: out}, nil
}

// etagMatch implements If-None-Match: a list of tags (weak or strong) or "*".
func etagMatch(header, tag string) bool {
	for _, t := range strings.Split(header, ",") {
		t = strings.TrimPrefix(strings.TrimSpace(t), "W/")
		if t == "*" || t == tag {
			return true
		}
	}
	return false
}
