// Package leaderboard ranks finished races per map version (ADR-0003): lowest
// adjusted time first, ties broken per the map's tie_breaker. Entries are
// written by sync when a race finishes; this package reads them back as pages.
package leaderboard

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/doyley2000/cityrace/backend/internal/engine"
	"github.com/doyley2000/cityrace/backend/internal/leaderboard/store"
	"github.com/doyley2000/cityrace/backend/internal/platform/httpx"
)

// rules is the leaderboard part of a version document.
type rules struct {
	Rules struct {
		Scoring struct {
			Leaderboard struct {
				Enabled    *bool  `json:"enabled"`
				Separate   *bool  `json:"separate_solo_and_team"`
				TieBreaker string `json:"tie_breaker"`
			} `json:"leaderboard"`
		} `json:"scoring"`
	} `json:"rules"`
}

func parse(doc []byte) (enabled, separate, byPenalties bool, err error) {
	var r rules
	if err = json.Unmarshal(doc, &r); err != nil {
		return false, false, false, fmt.Errorf("decode version: %w", err)
	}
	lb := r.Rules.Scoring.Leaderboard
	return lb.Enabled == nil || *lb.Enabled, lb.Separate == nil || *lb.Separate, lb.TieBreaker != "earliest_finish", nil
}

// Finished is a race that has just finished.
type Finished struct {
	RaceID      uuid.UUID
	MapID       string
	MapVersion  int32
	TeamID      *uuid.UUID
	Racer       uuid.UUID // the solo racer (ignored for teams)
	MemberCount int
	FinishedAt  time.Time
}

// Record adds a finished race to its board, unless the map has leaderboards
// switched off. Recording twice is a no-op.
func Record(ctx context.Context, db store.DBTX, f Finished, doc []byte, st *engine.State) error {
	enabled, _, _, err := parse(doc)
	if err != nil || !enabled {
		return err
	}
	p := store.InsertEntryParams{
		RaceID: f.RaceID, MapID: f.MapID, MapVersion: f.MapVersion, Division: "solo", UserID: &f.Racer, MemberCount: 1,
		AdjustedElapsedSeconds: int32(st.AdjustedSeconds()), RawElapsedSeconds: int32(st.RawSeconds()),
		PenaltySeconds: int32(st.PenaltySeconds()), FinishedAt: f.FinishedAt,
	}
	if f.TeamID != nil {
		p.Division, p.TeamID, p.UserID, p.MemberCount = "team", f.TeamID, nil, int32(f.MemberCount)
	}
	return store.New(db).InsertEntry(ctx, p)
}

// Remove takes a race off its board (movement disqualification).
func Remove(ctx context.Context, db store.DBTX, raceID uuid.UUID) error {
	return store.New(db).DeleteEntry(ctx, raceID)
}

// Entry is one ranked race.
type Entry struct {
	Rank        int
	RaceID      uuid.UUID
	Name        string
	MemberCount int
	Adjusted    int
	Raw         int
	Penalty     int
	FinishedAt  time.Time
}

// Board is one page of a leaderboard.
type Board struct {
	MapID      string
	Version    int
	Division   string
	Period     string
	Total      int
	Entries    []Entry
	Me         *Entry
	NextCursor string // "" on the last page
}

// Query selects a board page.
type Query struct {
	MapID    string
	Version  *int   // nil: the map's current version
	Division string // solo | team
	Period   string // all_time | month | week | day (rolling windows)
	AroundMe bool
	Cursor   string
	Limit    int
}

type Service struct {
	pool *pgxpool.Pool
	now  func() time.Time
}

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool, now: time.Now} }

// SetClock replaces the clock (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// Since is the start of a period's rolling window ending at now.
func Since(period string, now time.Time) time.Time {
	switch period {
	case "day":
		return now.Add(-24 * time.Hour)
	case "week":
		return now.Add(-7 * 24 * time.Hour)
	case "month":
		return now.Add(-30 * 24 * time.Hour)
	}
	return time.Time{}
}

// Offset decodes a page cursor; anything unreadable starts from the top.
func Offset(cursor string) int {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(string(raw))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// Cursor encodes the offset of the next page.
func Cursor(offset int) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(offset)))
}

func entry(raceID uuid.UUID, rank int64, name string, members, adjusted, raw, penalty int32, at time.Time) Entry {
	return Entry{Rank: int(rank), RaceID: raceID, Name: name, MemberCount: int(members), Adjusted: int(adjusted),
		Raw: int(raw), Penalty: int(penalty), FinishedAt: at}
}

// Board returns a page for the caller. 404 map_not_found when the map or the
// version does not exist (a map that was never published has no board).
func (s *Service) Board(ctx context.Context, user uuid.UUID, in Query) (Board, error) {
	q := store.New(s.pool)
	var version *int32
	if in.Version != nil {
		v := int32(*in.Version)
		version = &v
	}
	ver, err := q.BoardVersion(ctx, store.BoardVersionParams{MapID: in.MapID, Version: version})
	if errors.Is(err, pgx.ErrNoRows) {
		return Board{}, httpx.E(http.StatusNotFound, "map_not_found", "no such map or version")
	} else if err != nil {
		return Board{}, err
	}
	_, separate, byPenalties, err := parse(ver.Document)
	if err != nil {
		return Board{}, err
	}
	out := Board{MapID: in.MapID, Version: int(ver.Version), Division: in.Division, Period: in.Period, Entries: []Entry{}}
	division := in.Division
	if !separate {
		division = "" // one board for everyone
	}
	since := Since(in.Period, s.now().UTC())

	races, err := q.RacesOf(ctx, user)
	if err != nil {
		return Board{}, err
	}
	me, err := q.Best(ctx, store.BestParams{ByPenalties: byPenalties, MapID: in.MapID, MapVersion: ver.Version, Division: division, Since: since, Races: races})
	if err == nil {
		e := entry(me.RaceID, me.Rank, me.Name, me.MemberCount, me.AdjustedElapsedSeconds, me.RawElapsedSeconds, me.PenaltySeconds, me.FinishedAt)
		out.Me = &e
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return Board{}, err
	}

	offset := Offset(in.Cursor)
	if in.AroundMe && in.Cursor == "" && out.Me != nil {
		offset = max(0, out.Me.Rank-1-in.Limit/2)
	}
	rows, err := q.Board(ctx, store.BoardParams{Skip: int32(offset), Take: int32(in.Limit), ByPenalties: byPenalties,
		MapID: in.MapID, MapVersion: ver.Version, Division: division, Since: since})
	if err != nil {
		return Board{}, err
	}
	for _, r := range rows {
		out.Total = int(r.Total)
		out.Entries = append(out.Entries, entry(r.RaceID, r.Rank, r.Name, r.MemberCount, r.AdjustedElapsedSeconds, r.RawElapsedSeconds, r.PenaltySeconds, r.FinishedAt))
	}
	if next := offset + len(rows); len(rows) > 0 && next < out.Total {
		out.NextCursor = Cursor(next)
	}
	return out, nil
}

// Rank is a race's all-time rank on its board and its division; rank is nil
// when the race is not on a board.
func (s *Service) Rank(ctx context.Context, raceID uuid.UUID) (rank *int, division string, err error) {
	q := store.New(s.pool)
	e, err := q.Entry(ctx, raceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", nil
	} else if err != nil {
		return nil, "", err
	}
	ver, err := q.BoardVersion(ctx, store.BoardVersionParams{MapID: e.MapID, Version: &e.MapVersion})
	if err != nil {
		return nil, "", err
	}
	_, separate, byPenalties, err := parse(ver.Document)
	if err != nil {
		return nil, "", err
	}
	div := e.Division
	if !separate {
		div = ""
	}
	best, err := q.Best(ctx, store.BestParams{ByPenalties: byPenalties, MapID: e.MapID, MapVersion: e.MapVersion, Division: div, Races: []uuid.UUID{raceID}})
	if err != nil {
		return nil, "", err
	}
	r := int(best.Rank)
	return &r, e.Division, nil
}
