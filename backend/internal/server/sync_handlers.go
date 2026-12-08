package server

import (
	"context"
	"strconv"

	"github.com/google/uuid"

	"github.com/doyley2000/cityrace/backend/internal/api/gen"
	"github.com/doyley2000/cityrace/backend/internal/engine"
	"github.com/doyley2000/cityrace/backend/internal/geo"
	racesync "github.com/doyley2000/cityrace/backend/internal/sync"
)

// Sync (any signed-in racer). Domain logic is in internal/sync.

// eventBase is what every RaceEvent variant carries.
type eventBase interface {
	GetEventID() gen.UUID
	GetMonotonicMs() int
	GetLocation() gen.OptFix
	MarshalJSON() ([]byte, error)
}

func optID(o gen.OptUUID) string {
	if v, ok := o.Get(); ok {
		return uuid.UUID(v).String()
	}
	return ""
}

func syncEvent(e gen.RaceEvent) (racesync.Event, error) {
	out := racesync.Event{Type: string(e.Type)}
	var base eventBase
	switch e.Type {
	case gen.StopUnlockedEventRaceEvent:
		v := &e.StopUnlockedEvent
		base, out.StopID, out.Method, out.EvidenceMediaID = v, string(v.StopID), string(v.Method), optID(v.EvidenceMediaID)
	case gen.ChallengeAttemptEventRaceEvent:
		v := &e.ChallengeAttemptEvent
		base, out.StopID, out.MediaID = v, string(v.StopID), optID(v.MediaID)
		out.AnswerText, out.ChoiceID = v.AnswerText.Or(""), string(v.ChoiceID.Or(""))
	case gen.HintUsedEventRaceEvent:
		v := &e.HintUsedEvent
		base, out.StopID, out.HintIndex = v, string(v.StopID), v.HintIndex
	case gen.StopSkippedEventRaceEvent:
		v := &e.StopSkippedEvent
		base, out.StopID = v, string(v.StopID)
	case gen.RaceFinishedEventRaceEvent:
		base = &e.RaceFinishedEvent
	default:
		base = &e.MovementWarningAckEvent
	}
	out.ID, out.MonotonicMs = uuid.UUID(base.GetEventID()), int64(base.GetMonotonicMs())
	if f, ok := base.GetLocation().Get(); ok {
		out.Location = &engine.Fix{Point: geo.Point{Lat: f.Lat, Lng: f.Lng}, AccuracyM: f.AccuracyM}
	}
	var err error
	out.Payload, err = base.MarshalJSON()
	return out, err
}

func (h *Handler) SyncRace(ctx context.Context, req *gen.SyncRequest, p gen.SyncRaceParams) (gen.SyncRaceRes, error) {
	user, _ := callerID(ctx)
	in := racesync.Request{DeviceID: uuid.UUID(req.DeviceID), BatchID: uuid.UUID(req.BatchID), Events: make([]racesync.Event, len(req.Events))}
	for i, e := range req.Events {
		ev, err := syncEvent(e)
		if err != nil {
			return nil, err
		}
		in.Events[i] = ev
	}
	optF := func(o gen.OptFloat64) *float64 {
		if v, ok := o.Get(); ok {
			return &v
		}
		return nil
	}
	for _, b := range req.Breadcrumbs {
		in.Breadcrumbs = append(in.Breadcrumbs, racesync.Breadcrumb{TMs: int64(b.T), Lat: b.Lat, Lng: b.Lng, Acc: b.Acc,
			Alt: optF(b.Alt), Spd: optF(b.Spd), Hdg: optF(b.Hdg)})
	}
	for _, m := range req.Motion {
		seg := racesync.Motion{StartMs: int64(m.TStart), EndMs: int64(m.TEnd), Activity: string(m.Activity), Confidence: string(m.Confidence)}
		if v, ok := m.Steps.Get(); ok {
			seg.Steps = &v
		}
		in.Motion = append(in.Motion, seg)
	}
	id := uuid.UUID(p.RaceId)
	before, beforeErr := h.deps.Races.Get(ctx, id, user)
	res, err := h.deps.Sync.Sync(ctx, id, user, in)
	if pr, ok := syncRaceProblem(ctx, err); ok {
		return pr, nil
	} else if err != nil {
		return nil, err
	}
	race, err := h.deps.Races.Get(ctx, id, user)
	if err != nil {
		return nil, err
	}
	if beforeErr == nil {
		h.announce(before, race)
	}
	out := &gen.SyncResponse{
		AcceptedEventIds: make([]gen.UUID, len(res.Accepted)), DuplicateEventIds: make([]gen.UUID, len(res.Duplicate)),
		Rejected: make([]gen.SyncResponseRejectedItem, len(res.Rejected)), Race: *raceOut(race),
		SyncCursor:          gen.NewOptString(strconv.FormatInt(res.Cursor, 10)),
		BreadcrumbsAccepted: gen.NewOptInt(res.Breadcrumbs), MotionAccepted: gen.NewOptInt(res.Motion),
	}
	out.Race.SyncCursor = out.SyncCursor
	for i, e := range res.Accepted {
		out.AcceptedEventIds[i] = gen.UUID(e)
	}
	for i, e := range res.Duplicate {
		out.DuplicateEventIds[i] = gen.UUID(e)
	}
	for i, r := range res.Rejected {
		out.Rejected[i] = gen.SyncResponseRejectedItem{EventID: gen.UUID(r.EventID), Code: gen.SyncResponseRejectedItemCode(r.Code), Message: gen.NewOptString(r.Message)}
	}
	return out, nil
}
