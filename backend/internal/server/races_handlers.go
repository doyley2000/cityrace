package server

import (
	"context"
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
	if r.StartedAt != nil && r.FinishedAt != nil {
		out.RawElapsedSeconds = gen.NewOptInt(int(r.FinishedAt.Sub(*r.StartedAt).Seconds()))
	}
	for _, s := range races.InitialStops(r.Document) {
		out.Stops = append(out.Stops, gen.StopProgress{StopID: gen.Slug(s.ID), State: gen.StopProgressState(s.State)})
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
	return raceOut(r), nil
}
