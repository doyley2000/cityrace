package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/doyley2000/cityrace/backend/internal/api/gen"
	"github.com/doyley2000/cityrace/backend/internal/bundles"
	"github.com/doyley2000/cityrace/backend/internal/maps"
)

// Player catalogue and offline bundle download (any signed-in user).

func (h *Handler) ListMaps(ctx context.Context, p gen.ListMapsParams) (gen.ListMapsRes, error) {
	var near *maps.Near
	if s, ok := p.Near.Get(); ok {
		lat, lng, _ := strings.Cut(s, ",")
		la, err1 := strconv.ParseFloat(lat, 64)
		ln, err2 := strconv.ParseFloat(lng, 64)
		// The contract has no 400 here; out-of-range coordinates are ignored
		// (unsorted, no distance_m) rather than failing the catalogue.
		if err1 == nil && err2 == nil && la >= -90 && la <= 90 && ln >= -180 && ln <= 180 {
			near = &maps.Near{Lat: la, Lng: ln}
		}
	}
	limit := min(max(p.Limit.Or(defaultPageSize), 1), maxPageSize)
	cards, next, err := h.deps.Maps.Catalogue(ctx, near, p.City.Or(""), p.Cursor.Or(""), limit, time.Now())
	if err != nil {
		return nil, err
	}
	out := &gen.ListMapsOK{Items: make([]gen.MapCard, 0, len(cards))}
	for _, c := range cards {
		mc, err := h.mapCard(ctx, c)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, mc)
	}
	if next != "" {
		out.NextCursor = gen.NewOptNilNextCursor(gen.NextCursor(next))
	}
	return out, nil
}

func (h *Handler) GetMap(ctx context.Context, p gen.GetMapParams) (gen.GetMapRes, error) {
	c, err := h.deps.Maps.CatalogueCard(ctx, string(p.MapId), time.Now())
	if errors.Is(err, maps.ErrNotFound) {
		return notFound(ctx), nil
	} else if err != nil {
		return nil, err
	}
	mc, err := h.mapCard(ctx, c)
	if err != nil {
		return nil, err
	}
	return &mc, nil
}

func (h *Handler) mapCard(ctx context.Context, c maps.Card) (gen.MapCard, error) {
	out := gen.MapCard{
		MapID: gen.Slug(c.MapID), Version: c.Version, Kind: gen.MapCardKind(c.Kind), Title: c.Title,
		City: c.City, Neighborhoods: c.Neighborhoods, RouteMode: gen.MapCardRouteMode(c.RouteMode),
		StopCount: c.StopCount, Start: gen.LatLng{Lat: c.Start.Lat, Lng: c.Start.Lng},
		AvailabilityOpenNow: gen.NewOptBool(c.OpenNow),
	}
	out.BestTimeSeconds.SetToNull() // leaderboards arrive in B7
	if c.Summary != "" {
		out.Summary = gen.NewOptString(c.Summary)
	}
	if c.Difficulty != "" {
		out.Difficulty = gen.NewOptMapCardDifficulty(gen.MapCardDifficulty(c.Difficulty))
	}
	if c.EstimatedDurationMinutes != nil {
		out.EstimatedDurationMinutes = gen.NewOptInt(*c.EstimatedDurationMinutes)
	}
	if c.EstimatedDistanceM != nil {
		out.EstimatedDistanceM = gen.NewOptInt(*c.EstimatedDistanceM)
	}
	if c.DistanceM != nil {
		out.DistanceM = gen.NewOptFloat64(*c.DistanceM)
	}
	if c.BundleBytes != nil {
		out.BundleBytes = gen.NewOptInt(int(*c.BundleBytes))
	}
	if t := c.Team; t != nil {
		out.TeamRulesSummary = gen.NewOptMapCardTeamRulesSummary(gen.MapCardTeamRulesSummary{
			AllowSolo: gen.NewOptBool(t.AllowSolo), MaxSize: gen.NewOptInt(t.MaxSize),
			CheckinRule: gen.NewOptMapCardTeamRulesSummaryCheckinRule(gen.MapCardTeamRulesSummaryCheckinRule(t.CheckinRule)),
		})
	}
	if c.CoverStorageKey != "" {
		s, err := h.deps.Assets.Bucket().PresignGet(ctx, c.CoverStorageKey, bundles.URLTTL)
		if err != nil {
			return out, err
		}
		u, err := url.Parse(s)
		if err != nil {
			return out, err
		}
		out.CoverURL = gen.NewOptURI(*u)
	}
	return out, nil
}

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
