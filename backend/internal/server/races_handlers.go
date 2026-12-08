package server

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/doyley2000/cityrace/backend/internal/api/gen"
	"github.com/doyley2000/cityrace/backend/internal/geo"
	"github.com/doyley2000/cityrace/backend/internal/races"
)

// Race lifecycle (any signed-in user). Domain logic is in internal/races.

func raceOut(r races.Race) *gen.Race {
	out := &gen.Race{
		ID: gen.UUID(r.ID), MapID: gen.Slug(r.MapID), MapVersion: int(r.MapVersion), MapTitle: gen.NewOptString(r.MapTitle),
		Status: gen.RaceStatus(r.Status), LeaderboardEligible: r.Status == "lobby" || r.Status == "in_progress" || r.Status == "finished",
		ParticipantUserIds: make([]gen.UUID, len(r.Participants)),
	}
	for i, p := range r.Participants {
		out.ParticipantUserIds[i] = gen.UUID(p)
	}
	if r.TeamID != nil {
		out.TeamID = gen.NewOptNilUUID(gen.UUID(*r.TeamID))
	} else {
		out.TeamID.SetToNull()
	}
	optTime := func(t *time.Time) gen.OptDateTime {
		if t == nil {
			return gen.OptDateTime{}
		}
		return gen.NewOptDateTime(t.UTC())
	}
	out.StartedAt, out.FinishedAt, out.TimeLimitAt = optTime(r.StartedAt), optTime(r.FinishedAt), optTime(r.TimeLimitAt)
	switch r.Status {
	case "abandoned":
		out.IneligibleReason = gen.NewOptRaceIneligibleReason(gen.RaceIneligibleReasonAbandoned)
	case "timed_out":
		out.IneligibleReason = gen.NewOptRaceIneligibleReason(gen.RaceIneligibleReasonTimedOut)
	}
	p := &r.Progress
	out.PenaltySeconds, out.BonusSeconds = p.PenaltySeconds(), p.BonusSeconds
	if r.Status == "finished" && p.Finished() {
		out.RawElapsedSeconds = gen.NewOptInt(p.RawSeconds())
		out.AdjustedElapsedSeconds = gen.NewOptInt(p.AdjustedSeconds())
	}
	at := func(ms int64) time.Time {
		if r.StartedAt == nil {
			return time.Time{}
		}
		return r.StartedAt.Add(time.Duration(ms) * time.Millisecond).UTC()
	}
	for _, s := range p.Stops {
		sp := gen.StopProgress{
			StopID: gen.Slug(s.StopID), State: gen.StopProgressState(s.State), Attempts: gen.NewOptInt(s.Attempts),
			HintsUsed: gen.NewOptInt(s.HintsUsed), PenaltySeconds: gen.NewOptInt(s.PenaltySeconds),
		}
		if s.UnlockMethod != "" {
			sp.UnlockMethod = gen.NewOptStopProgressUnlockMethod(gen.StopProgressUnlockMethod(s.UnlockMethod))
		}
		if s.UnlockedMs != nil {
			sp.UnlockedAt = gen.NewOptDateTime(at(*s.UnlockedMs))
		}
		if s.CompletedMs != nil {
			sp.CompletedAt = gen.NewOptDateTime(at(*s.CompletedMs))
		}
		for _, u := range s.CheckedIn {
			if id, err := uuid.Parse(u); err == nil {
				sp.CheckinSatisfiedUserIds = append(sp.CheckinSatisfiedUserIds, gen.UUID(id))
			}
		}
		out.Stops = append(out.Stops, sp)
	}
	for i, pen := range p.Penalties {
		gp := gen.Penalty{
			// Stable across reads: derived from the race and the penalty's position.
			ID:     gen.UUID(uuid.NewSHA1(r.ID, fmt.Appendf(nil, "penalty-%d", i))),
			Reason: gen.PenaltyReason(pen.Reason), Seconds: pen.Seconds, StopID: gen.NewOptSlug(gen.Slug(pen.StopID)),
			AppliedAt: at(pen.AtMs),
		}
		if id, err := uuid.Parse(pen.User); err == nil {
			gp.UserID = gen.NewOptUUID(gen.UUID(id))
		}
		if id, err := uuid.Parse(pen.SourceEventID); err == nil {
			gp.SourceEventID = gen.NewOptUUID(gen.UUID(id))
		}
		out.Penalties = append(out.Penalties, gp)
	}
	return out
}

func (h *Handler) CreateRace(ctx context.Context, req *gen.CreateRaceReq, p gen.CreateRaceParams) (gen.CreateRaceRes, error) {
	user, _ := callerID(ctx)
	r, err := h.deps.Races.Create(ctx, user, string(req.MapID), req.MapVersion, optKey(req.TeamID), optKey(p.IdempotencyKey))
	if res, ok := createRaceProblem(ctx, err); ok {
		return res, nil
	} else if err != nil {
		return nil, err
	}
	return raceOut(r), nil
}

func (h *Handler) GetRace(ctx context.Context, p gen.GetRaceParams) (gen.GetRaceRes, error) {
	user, _ := callerID(ctx)
	r, err := h.deps.Races.Get(ctx, uuid.UUID(p.RaceId), user)
	if res, ok := getRaceProblem(ctx, err); ok {
		return res, nil
	} else if err != nil {
		return nil, err
	}
	return raceOut(r), nil
}

func (h *Handler) StartRace(ctx context.Context, req *gen.StartRaceReq, p gen.StartRaceParams) (gen.StartRaceRes, error) {
	user, _ := callerID(ctx)
	fix := races.Fix{Point: geo.Point{Lat: req.Location.Lat, Lng: req.Location.Lng}, AccuracyM: req.Location.AccuracyM}
	r, err := h.deps.Races.Start(ctx, uuid.UUID(p.RaceId), user, fix, optKey(p.IdempotencyKey))
	if res, ok := startRaceProblem(ctx, err); ok {
		return res, nil
	} else if err != nil {
		return nil, err
	}
	lobby := r
	lobby.Status = "lobby"
	h.announce(lobby, r)
	return raceOut(r), nil
}

func (h *Handler) AbandonRace(ctx context.Context, p gen.AbandonRaceParams) (gen.AbandonRaceRes, error) {
	user, _ := callerID(ctx)
	r, err := h.deps.Races.Abandon(ctx, uuid.UUID(p.RaceId), user)
	if res, ok := abandonRaceProblem(ctx, err); ok {
		return res, nil
	} else if err != nil {
		return nil, err
	}
	open := r
	open.Status = "in_progress"
	h.announce(open, r)
	return raceOut(r), nil
}

// announce tells connected teammates what changed (best-effort, B8).
func (h *Handler) announce(before, after races.Race) {
	if h.deps.Realtime != nil {
		h.deps.Realtime.Changed(before, after)
	}
}
