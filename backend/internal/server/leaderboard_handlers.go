package server

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/doyley2000/cityrace/backend/internal/api/gen"
	"github.com/doyley2000/cityrace/backend/internal/leaderboard"
	"github.com/doyley2000/cityrace/backend/internal/platform/httpx"
)

// Leaderboards and race results. Domain logic is in internal/leaderboard.

func entryOut(e leaderboard.Entry) gen.LeaderboardEntry {
	return gen.LeaderboardEntry{
		Rank: e.Rank, RaceID: gen.UUID(e.RaceID), Name: e.Name, MemberCount: gen.NewOptInt(e.MemberCount),
		AdjustedElapsedSeconds: e.Adjusted, RawElapsedSeconds: gen.NewOptInt(e.Raw), PenaltySeconds: gen.NewOptInt(e.Penalty),
		FinishedAt: e.FinishedAt.UTC(),
	}
}

func (h *Handler) GetLeaderboard(ctx context.Context, p gen.GetLeaderboardParams) (gen.GetLeaderboardRes, error) {
	user, _ := callerID(ctx)
	in := leaderboard.Query{
		MapID: string(p.MapId), Division: string(p.Division.Or(gen.GetLeaderboardDivisionTeam)),
		Period: string(p.Period.Or(gen.GetLeaderboardPeriodAllTime)), AroundMe: p.AroundMe.Or(false),
		Cursor: p.Cursor.Or(""), Limit: p.Limit.Or(25),
	}
	if v, ok := p.Version.Get(); ok {
		in.Version = &v
	}
	b, err := h.deps.Leaderboard.Board(ctx, user, in)
	if res, ok := getLeaderboardProblem(ctx, err); ok {
		return res, nil
	} else if err != nil {
		return nil, err
	}
	out := &gen.Leaderboard{
		MapID: gen.Slug(b.MapID), Version: b.Version, Division: gen.LeaderboardDivision(b.Division),
		Period: gen.LeaderboardPeriod(b.Period), TotalEntries: gen.NewOptInt(b.Total), Entries: make([]gen.LeaderboardEntry, len(b.Entries)),
	}
	for i, e := range b.Entries {
		out.Entries[i] = entryOut(e)
	}
	if b.Me != nil {
		out.Me = gen.NewOptNilLeaderboardEntry(entryOut(*b.Me))
	} else {
		out.Me.SetToNull()
	}
	if b.NextCursor != "" {
		out.NextCursor = gen.NewOptNilNextCursor(gen.NextCursor(b.NextCursor))
	} else {
		out.NextCursor.SetToNull()
	}
	return out, nil
}

func (h *Handler) GetRaceResult(ctx context.Context, p gen.GetRaceResultParams) (gen.GetRaceResultRes, error) {
	user, _ := callerID(ctx)
	r, err := h.deps.Races.Get(ctx, uuid.UUID(p.RaceId), user)
	if err == nil && (r.Status == "lobby" || r.Status == "in_progress") {
		err = httpx.E(http.StatusConflict, "race_not_finished", "this race is still "+r.Status)
	}
	if res, ok := getRaceResultProblem(ctx, err); ok {
		return res, nil
	} else if err != nil {
		return nil, err
	}
	rank, division, err := h.deps.Leaderboard.Rank(ctx, r.ID)
	if err != nil {
		return nil, err
	}
	out := &gen.RaceResult{Race: *raceOut(r), Splits: []gen.RaceResultSplitsItem{}}
	out.Rank.SetToNull()
	if rank != nil {
		out.Rank = gen.NewNilInt(*rank)
		out.Division = gen.NewOptRaceResultDivision(gen.RaceResultDivision(division))
	}
	for _, s := range r.Progress.Splits() {
		out.Splits = append(out.Splits, gen.RaceResultSplitsItem{StopID: gen.Slug(s.StopID), ElapsedSeconds: s.ElapsedSeconds, SplitSeconds: gen.NewOptInt(s.SplitSeconds)})
	}
	out.HighlightReel.SetToNull()
	return out, nil
}
