package maps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/doyley2000/cityrace/backend/internal/maps/store"
)

// Card is the player catalogue projection of a map's current version: no
// answers, no stop details beyond the count.
type Card struct {
	MapID, Kind, Title, Summary, City, RouteMode, Difficulty string
	Version, StopCount                                       int
	Neighborhoods                                            []string
	EstimatedDurationMinutes, EstimatedDistanceM             *int
	Start                                                    latLng
	DistanceM                                                *float64
	CoverStorageKey                                          string // presigned by the handler
	BundleBytes                                              *int64
	Team                                                     *TeamSummary
	OpenNow                                                  bool
}

type TeamSummary struct {
	AllowSolo   bool
	MaxSize     int
	CheckinRule string
}

// Near is the point the catalogue sorts by distance from.
type Near struct{ Lat, Lng float64 }

// Catalogue lists live maps' current versions, nearest first when near is set,
// else by id. The cursor is an opaque offset.
func (s *Service) Catalogue(ctx context.Context, near *Near, city, cursor string, limit int, now time.Time) ([]Card, string, error) {
	off, _ := strconv.Atoi(cursor)
	p := store.ListCatalogueParams{Off: int32(max(off, 0)), Lim: int32(limit + 1)}
	if near != nil {
		p.NearLat, p.NearLng = &near.Lat, &near.Lng
	}
	if city != "" {
		p.City = &city
	}
	rows, err := store.New(s.pool).ListCatalogue(ctx, p)
	if err != nil {
		return nil, "", fmt.Errorf("list catalogue: %w", err)
	}
	next := ""
	if len(rows) > limit {
		rows, next = rows[:limit], strconv.Itoa(int(p.Off)+limit)
	}
	out := make([]Card, 0, len(rows))
	for _, r := range rows {
		c, err := card(r.MapID, int(r.Version), r.Document, r.BundleBytes, now)
		if err != nil {
			return nil, "", err
		}
		if near != nil {
			c.DistanceM = &r.DistanceM
		}
		out = append(out, c)
	}
	return out, next, nil
}

// CatalogueCard returns one live map's card, or ErrNotFound when it has no
// current version or is archived.
func (s *Service) CatalogueCard(ctx context.Context, id string, now time.Time) (Card, error) {
	r, err := store.New(s.pool).GetCatalogueEntry(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Card{}, ErrNotFound
	} else if err != nil {
		return Card{}, err
	}
	return card(r.MapID, int(r.Version), r.Document, r.BundleBytes, now)
}

type availability struct {
	OpensAt    *time.Time `json:"opens_at"`
	ClosesAt   *time.Time `json:"closes_at"`
	LocalHours *struct {
		From string `json:"from"`
		To   string `json:"to"`
	} `json:"local_hours"`
}

func card(id string, version int, doc []byte, bundleBytes *int64, now time.Time) (Card, error) {
	var d struct {
		Map struct {
			Kind                     string            `json:"kind"`
			Title                    map[string]string `json:"title"`
			Summary                  map[string]string `json:"summary"`
			City                     string            `json:"city"`
			Neighborhoods            []string          `json:"neighborhoods"`
			DefaultLocale            string            `json:"default_locale"`
			Timezone                 string            `json:"timezone"`
			Difficulty               string            `json:"difficulty"`
			EstimatedDurationMinutes *int              `json:"estimated_duration_minutes"`
			EstimatedDistanceM       *int              `json:"estimated_distance_m"`
			CoverAssetID             string            `json:"cover_asset_id"`
			Availability             *availability     `json:"availability"`
		} `json:"map"`
		Route struct {
			Mode string `json:"mode"`
		} `json:"route"`
		Rules struct {
			Team *struct {
				AllowSolo   *bool   `json:"allow_solo"`
				MaxSize     *int    `json:"max_size"`
				CheckinRule *string `json:"checkin_rule"`
			} `json:"team"`
		} `json:"rules"`
		Assets []struct {
			ID         string `json:"id"`
			StorageKey string `json:"storage_key"`
		} `json:"assets"`
		Stops []json.RawMessage `json:"stops"`
	}
	if err := json.Unmarshal(doc, &d); err != nil {
		return Card{}, fmt.Errorf("decode version %s/%d: %w", id, version, err)
	}
	m := d.Map
	c := Card{
		MapID: id, Version: version, Kind: m.Kind, City: m.City, RouteMode: d.Route.Mode,
		Title: localized(m.Title, m.DefaultLocale), Summary: localized(m.Summary, m.DefaultLocale),
		Difficulty: m.Difficulty, Neighborhoods: m.Neighborhoods, StopCount: len(d.Stops),
		EstimatedDurationMinutes: m.EstimatedDurationMinutes, EstimatedDistanceM: m.EstimatedDistanceM,
		Start: startPoint(doc), BundleBytes: bundleBytes,
		OpenNow: openNow(m.Availability, m.Timezone, now),
	}
	for _, a := range d.Assets {
		if a.ID == m.CoverAssetID && m.CoverAssetID != "" {
			c.CoverStorageKey = a.StorageKey
		}
	}
	if t := d.Rules.Team; t != nil { // schema defaults: allow_solo true, max_size 6, all_active_members
		c.Team = &TeamSummary{AllowSolo: true, MaxSize: 6, CheckinRule: "all_active_members"}
		if t.AllowSolo != nil {
			c.Team.AllowSolo = *t.AllowSolo
		}
		if t.MaxSize != nil {
			c.Team.MaxSize = *t.MaxSize
		}
		if t.CheckinRule != nil {
			c.Team.CheckinRule = *t.CheckinRule
		}
	}
	return c, nil
}

// localized picks the default locale's text, else the first non-empty locale.
func localized(t map[string]string, locale string) string {
	if s := t[locale]; s != "" {
		return s
	}
	keys := make([]string, 0, len(t))
	for k := range t {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if t[k] != "" {
			return t[k]
		}
	}
	return ""
}

// openNow reports whether a new race may start at now: inside opens_at/closes_at
// and, when set, the daily local_hours window in the map's timezone (a window
// whose end is before its start runs past midnight). No availability = open.
// OpenNow reports whether a version document's availability window allows a
// new race to start at now.
func OpenNow(doc []byte, now time.Time) bool {
	var d struct {
		Map struct {
			Timezone     string        `json:"timezone"`
			Availability *availability `json:"availability"`
		} `json:"map"`
	}
	if json.Unmarshal(doc, &d) != nil {
		return false
	}
	return openNow(d.Map.Availability, d.Map.Timezone, now)
}

func openNow(a *availability, tz string, now time.Time) bool {
	if a == nil {
		return true
	}
	if (a.OpensAt != nil && now.Before(*a.OpensAt)) || (a.ClosesAt != nil && !now.Before(*a.ClosesAt)) {
		return false
	}
	if a.LocalHours == nil {
		return true
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	local := now.In(loc).Format("15:04")
	from, to := a.LocalHours.From, a.LocalHours.To
	if from <= to {
		return local >= from && local < to
	}
	return local >= from || local < to
}
