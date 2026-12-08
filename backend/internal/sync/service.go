// Package sync ingests the offline outbox: it stores every uploaded event once
// (idempotent by event_id), grades attempts, folds accepted events into the race
// with internal/engine, and settles the race outcome. The server is the
// authority; clients reconcile from the race snapshot the handler returns.
package sync

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/doyley2000/cityrace/backend/internal/engine"
	"github.com/doyley2000/cityrace/backend/internal/geo"
	"github.com/doyley2000/cityrace/backend/internal/leaderboard"
	"github.com/doyley2000/cityrace/backend/internal/movement"
	"github.com/doyley2000/cityrace/backend/internal/platform/httpx"
	racestore "github.com/doyley2000/cityrace/backend/internal/races/store"
	"github.com/doyley2000/cityrace/backend/internal/sync/store"
	teamstore "github.com/doyley2000/cityrace/backend/internal/teams/store"
)

// Window is how long after a race closes its late uploads are still taken.
const Window = 24 * time.Hour

// Event is one uploaded race event.
type Event struct {
	ID              uuid.UUID
	Type            string
	MonotonicMs     int64
	Location        *engine.Fix
	StopID          string
	Method          string
	EvidenceMediaID string
	MediaID         string
	AnswerText      string
	ChoiceID        string
	HintIndex       int
	Payload         []byte // the event as uploaded, for the log
}

// Position is the racer's latest known position in the batch.
type Position struct {
	geo.Point
	MonotonicMs int64
}

// Breadcrumb is one GPS sample; Alt, Spd and Hdg are optional.
type Breadcrumb struct {
	TMs           int64
	Lat, Lng, Acc float64
	Alt, Spd, Hdg *float64
}

// Motion is one OS motion-activity segment.
type Motion struct {
	StartMs, EndMs int64
	Activity       string
	Confidence     string
	Steps          *int
}

// Request is one outbox batch.
type Request struct {
	DeviceID    uuid.UUID
	BatchID     uuid.UUID
	Events      []Event
	Breadcrumbs []Breadcrumb
	Motion      []Motion
}

// Rejection is the final verdict on an event that did not count.
type Rejection struct {
	EventID uuid.UUID
	Code    string
	Message string
}

// Result reports what happened to each event of a batch.
type Result struct {
	Accepted  []uuid.UUID
	Duplicate []uuid.UUID
	Rejected  []Rejection
	Cursor    int64
	// How many breadcrumbs and motion segments of the batch were new.
	Breadcrumbs, Motion int
}

type Service struct {
	pool *pgxpool.Pool
	now  func() time.Time
}

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool, now: time.Now} }

// SetClock replaces the clock (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

var messages = map[engine.Code]string{
	engine.UnknownStop:       "that stop is not on this map",
	engine.OutOfOrder:        "that is not possible at this point of the route",
	engine.StopLocked:        "that stop is still locked",
	engine.OutsideGeofence:   "you were not close enough to the stop",
	engine.ManualNotAllowed:  "a manual check-in is not allowed here",
	engine.AttemptsExhausted: "no attempts left on this challenge",
	engine.AfterFinish:       "the race was already over",
	engine.InvalidPayload:    "the event is missing something it needs, or the map does not allow it",
	implausibleTime:          "the event is timed after the moment it was uploaded",
}

const implausibleTime engine.Code = "implausible_time"

// view is what sync reads from the version document besides the engine.
type view struct {
	Rules struct {
		Team struct {
			ProximityRadiusM *float64 `json:"proximity_radius_m"`
			ActiveTimeout    *int     `json:"active_member_timeout_seconds"`
		} `json:"team"`
	} `json:"rules"`
	Stops []struct {
		ID        string    `json:"id"`
		Location  geo.Point `json:"location"`
		Challenge Challenge `json:"challenge"`
	} `json:"stops"`
}

// Plausible reports whether an event stamped at monotonicMs can have happened
// by the time elapsed has passed on the server clock since the start
// (ADR-0003: clocks must agree within 2% plus 60 s).
func Plausible(monotonicMs int64, elapsed time.Duration) bool {
	return float64(monotonicMs) <= float64(elapsed.Milliseconds())*1.02+60_000
}

// Sync applies one batch. Errors: 404 race_not_found, 403 not_a_participant,
// 409 race_not_started, race_closed or device_mismatch.
func (s *Service) Sync(ctx context.Context, raceID, user uuid.UUID, req Request) (Result, error) {
	var res Result
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		res = Result{}
		q, rq := store.New(tx), racestore.New(tx)
		race, err := rq.GetRaceForUpdate(ctx, raceID)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.E(http.StatusNotFound, "race_not_found", "")
		} else if err != nil {
			return err
		}
		present, err := q.Presence(ctx, raceID)
		if err != nil {
			return err
		}
		me := slices.IndexFunc(present, func(p store.PresenceRow) bool { return p.UserID == user })
		now := s.now().UTC()
		switch {
		case me < 0:
			return httpx.E(http.StatusForbidden, "not_a_participant", "you are not in this race")
		case race.StartedAt == nil:
			return httpx.E(http.StatusConflict, "race_not_started", "this race has not started")
		case race.Status != "in_progress" && race.FinishedAt != nil && now.After(race.FinishedAt.Add(Window)):
			return httpx.E(http.StatusConflict, "race_closed", "this race closed more than 24 hours ago")
		case present[me].DeviceID != nil && *present[me].DeviceID != req.DeviceID:
			return httpx.E(http.StatusConflict, "device_mismatch", "this race is being played on another device")
		}
		if err := q.Touch(ctx, store.TouchParams{RaceID: raceID, UserID: user, DeviceID: &req.DeviceID, LastSeenAt: &now}); err != nil {
			return err
		}
		present[me].LastSeenAt = &now
		if p := latest(req); p != nil {
			if err := q.SetLocation(ctx, store.SetLocationParams{RaceID: raceID, UserID: user, Lat: p.Lat, Lng: p.Lng, At: &now}); err != nil {
				return err
			}
			present[me].HasLocation, present[me].Lat, present[me].Lng, present[me].LastLocationAt = true, p.Lat, p.Lng, &now
		}

		v, err := rq.GetVersionForRace(ctx, racestore.GetVersionForRaceParams{MapID: race.MapID, Version: race.MapVersion})
		if err != nil {
			return fmt.Errorf("load version: %w", err)
		}
		var doc view
		if err := json.Unmarshal(v.Document, &doc); err != nil {
			return fmt.Errorf("decode version: %w", err)
		}
		eng, err := engine.Load(v.Document, race.State)
		if err != nil {
			return err
		}

		fresh, err := s.dedupe(ctx, q, req.Events, &res)
		if err != nil {
			return err
		}
		timeout := time.Duration(or(doc.Rules.Team.ActiveTimeout, 600)) * time.Second
		var active []string
		for _, p := range present {
			if p.LastSeenAt != nil && now.Sub(*p.LastSeenAt) <= timeout {
				active = append(active, p.UserID.String())
			}
		}
		elapsed := now.Sub(*race.StartedAt)
		for _, ev := range fresh {
			code := implausibleTime
			if Plausible(ev.MonotonicMs, elapsed) {
				code = eng.Apply(s.engineEvent(ev, user, doc, present, active, now, timeout))
			}
			var rejected *string
			if code != engine.Accepted {
				c := string(code)
				rejected = &c
				res.Rejected = append(res.Rejected, Rejection{EventID: ev.ID, Code: c, Message: messages[code]})
			} else {
				res.Accepted = append(res.Accepted, ev.ID)
			}
			if res.Cursor, err = q.InsertEvent(ctx, store.InsertEventParams{
				EventID: ev.ID, RaceID: raceID, UserID: user, DeviceID: req.DeviceID, BatchID: req.BatchID,
				Type: ev.Type, MonotonicMs: ev.MonotonicMs, Payload: ev.Payload, RejectedCode: rejected,
			}); err != nil {
				return fmt.Errorf("store event: %w", err)
			}
		}
		// A member timing out can satisfy a team rule without any new event.
		if race.Status == "in_progress" {
			eng.Apply(engine.Event{Type: engine.Refresh, MonotonicMs: min(elapsed.Milliseconds(), eng.TimeLimitMs()), Active: active})
		}
		if res.Breadcrumbs, res.Motion, err = storeTelemetry(ctx, q, raceID, user, req); err != nil {
			return err
		}
		disqualified, err := judgeMovement(ctx, q, race, user, eng, v.Document)
		if err != nil {
			return err
		}
		if err := settle(ctx, tx, race, eng, v.Document, len(present), disqualified, now); err != nil {
			return err
		}
		state, err := json.Marshal(eng.State)
		if err != nil {
			return err
		}
		if err := q.SaveState(ctx, store.SaveStateParams{ID: raceID, State: state}); err != nil {
			return err
		}
		res.Cursor, err = q.LastSeq(ctx, raceID)
		return err
	})
	return res, err
}

func or[T any](p *T, def T) T {
	if p != nil {
		return *p
	}
	return def
}

// latest is the racer's newest position in the batch: the newest breadcrumb,
// else the newest event that carries a fix.
func latest(req Request) *Position {
	var best *Position
	for _, b := range req.Breadcrumbs {
		if best == nil || b.TMs > best.MonotonicMs {
			best = &Position{Point: geo.Point{Lat: b.Lat, Lng: b.Lng}, MonotonicMs: b.TMs}
		}
	}
	for _, ev := range req.Events {
		if ev.Location != nil && (best == nil || ev.MonotonicMs > best.MonotonicMs) {
			best = &Position{Point: ev.Location.Point, MonotonicMs: ev.MonotonicMs}
		}
	}
	return best
}

// dedupe drops events already in the log (or repeated in the batch) and
// returns the rest in (monotonic_ms, event_id) order.
func (s *Service) dedupe(ctx context.Context, q *store.Queries, events []Event, res *Result) ([]Event, error) {
	ids := make([]uuid.UUID, len(events))
	for i, ev := range events {
		ids[i] = ev.ID
	}
	known, err := q.KnownEvents(ctx, ids)
	if err != nil {
		return nil, err
	}
	seen := make(map[uuid.UUID]bool, len(events))
	for _, id := range known {
		seen[id] = true
	}
	var fresh []Event
	for _, ev := range events {
		if seen[ev.ID] {
			res.Duplicate = append(res.Duplicate, ev.ID)
			continue
		}
		seen[ev.ID] = true
		fresh = append(fresh, ev)
	}
	slices.SortStableFunc(fresh, func(a, b Event) int {
		return cmp.Or(cmp.Compare(a.MonotonicMs, b.MonotonicMs), cmp.Compare(a.ID.String(), b.ID.String()))
	})
	return fresh, nil
}

// engineEvent grades the event and attaches who is active and who is near its stop.
func (s *Service) engineEvent(ev Event, user uuid.UUID, doc view, present []store.PresenceRow, active []string, now time.Time, timeout time.Duration) engine.Event {
	out := engine.Event{
		ID: ev.ID.String(), Type: ev.Type, User: user.String(), MonotonicMs: ev.MonotonicMs, StopID: ev.StopID,
		Method: ev.Method, Fix: ev.Location, EvidenceMediaID: ev.EvidenceMediaID, MediaID: ev.MediaID,
		HintIndex: ev.HintIndex, Active: active,
	}
	for _, st := range doc.Stops {
		if st.ID != ev.StopID {
			continue
		}
		if ev.Type == engine.ChallengeAttempt {
			out.Correct = Grade(st.Challenge, ev.AnswerText, ev.ChoiceID)
		}
		radius := or(doc.Rules.Team.ProximityRadiusM, 100)
		for _, p := range present {
			if p.HasLocation && p.LastLocationAt != nil && now.Sub(*p.LastLocationAt) <= timeout &&
				geo.Haversine(st.Location, geo.Point{Lat: p.Lat, Lng: p.Lng}) <= radius {
				out.Nearby = append(out.Nearby, p.UserID.String())
			}
		}
	}
	return out
}

// settle moves the race row to its outcome: finished when the engine has an
// accepted finish (also for a race already timed out, so a finish uploaded
// late from the subway still counts), timed out when the limit has passed. A
// finished race is put on its leaderboard, or taken off it when a movement
// rule disqualified it; scores are refreshed because late telemetry can still
// add penalties.
func settle(ctx context.Context, tx pgx.Tx, race racestore.Race, eng *engine.Race, doc []byte, racers int, disqualified bool, now time.Time) error {
	q := store.New(tx)
	status, at := race.Status, race.FinishedAt
	switch {
	case eng.State.Finished() && (race.Status == "in_progress" || race.Status == "timed_out"):
		t := race.StartedAt.Add(time.Duration(*eng.State.FinishedMs) * time.Millisecond)
		status, at = "finished", &t
	case race.Status == "in_progress" && race.TimeLimitAt != nil && !now.Before(*race.TimeLimitAt):
		status, at = "timed_out", race.TimeLimitAt
	}
	if status != race.Status {
		if err := q.SetOutcome(ctx, store.SetOutcomeParams{ID: race.ID, Status: status, FinishedAt: at}); err != nil {
			return err
		}
		if race.TeamID != nil && race.Status == "in_progress" {
			tq := teamstore.New(tx)
			if err := tq.SetTeamStatus(ctx, teamstore.SetTeamStatusParams{ID: *race.TeamID, Status: "finished"}); err != nil {
				return err
			}
			if err := tq.ResetReady(ctx, *race.TeamID); err != nil {
				return err
			}
		}
	}
	if status != "finished" || at == nil {
		return nil
	}
	if disqualified {
		return leaderboard.Remove(ctx, tx, race.ID)
	}
	f := leaderboard.Finished{RaceID: race.ID, MapID: race.MapID, MapVersion: race.MapVersion, TeamID: race.TeamID,
		Racer: race.CreatedBy, MemberCount: racers, FinishedAt: *at}
	if err := leaderboard.Record(ctx, tx, f, doc, &eng.State); err != nil {
		return fmt.Errorf("record leaderboard entry: %w", err)
	}
	return nil
}

func nan(p *float64) float32 {
	if p == nil {
		return float32(math.NaN())
	}
	return float32(*p)
}

// storeTelemetry keeps the batch's breadcrumbs and motion segments; re-sent
// samples are not stored twice. It returns how many of each were new.
func storeTelemetry(ctx context.Context, q *store.Queries, raceID, user uuid.UUID, req Request) (crumbs, motion int, err error) {
	if n := len(req.Breadcrumbs); n > 0 {
		p := store.InsertBreadcrumbsParams{RaceID: raceID, UserID: user, T: make([]int64, n), Lat: make([]float64, n), Lng: make([]float64, n),
			Acc: make([]float32, n), Alt: make([]float32, n), Spd: make([]float32, n), Hdg: make([]float32, n)}
		for i, b := range req.Breadcrumbs {
			p.T[i], p.Lat[i], p.Lng[i], p.Acc[i], p.Alt[i], p.Spd[i], p.Hdg[i] = b.TMs, b.Lat, b.Lng, float32(b.Acc), nan(b.Alt), nan(b.Spd), nan(b.Hdg)
		}
		added, err := q.InsertBreadcrumbs(ctx, p)
		if err != nil {
			return 0, 0, fmt.Errorf("store breadcrumbs: %w", err)
		}
		crumbs = int(added)
	}
	if n := len(req.Motion); n > 0 {
		p := store.InsertMotionParams{RaceID: raceID, UserID: user, TStart: make([]int64, n), TEnd: make([]int64, n),
			Activity: make([]string, n), Confidence: make([]string, n), Steps: make([]int32, n)}
		for i, m := range req.Motion {
			p.TStart[i], p.TEnd[i], p.Activity[i], p.Confidence[i], p.Steps[i] = m.StartMs, m.EndMs, m.Activity, m.Confidence, -1
			if m.Steps != nil {
				p.Steps[i] = int32(*m.Steps)
			}
		}
		added, err := q.InsertMotion(ctx, p)
		if err != nil {
			return 0, 0, fmt.Errorf("store motion: %w", err)
		}
		motion = int(added)
	}
	return crumbs, motion, nil
}

// judgeMovement re-derives the racer's movement violations from all of their
// stored telemetry, replaces their movement penalties in the race state, and
// reports whether the race is now disqualified from the leaderboard.
func judgeMovement(ctx context.Context, q *store.Queries, race racestore.Race, user uuid.UUID, eng *engine.Race, doc []byte) (bool, error) {
	rules := movement.Rules(doc)
	if len(rules) == 0 {
		return race.Disqualified, nil
	}
	rows, err := q.Motion(ctx, store.MotionParams{RaceID: race.ID, UserID: user})
	if err != nil {
		return false, err
	}
	segs := make([]movement.Segment, len(rows))
	for i, r := range rows {
		segs[i] = movement.Segment{StartMs: r.TStartMs, EndMs: r.TEndMs, Activity: r.Activity, Confidence: r.Confidence}
	}
	var crumbs []movement.Crumb
	if len(segs) > 0 {
		cr, err := q.Breadcrumbs(ctx, store.BreadcrumbsParams{RaceID: race.ID, UserID: user})
		if err != nil {
			return false, err
		}
		for _, c := range cr {
			crumbs = append(crumbs, movement.Crumb{TMs: c.TMs, Point: geo.Point{Lat: c.Lat, Lng: c.Lng}})
		}
	}
	limit := eng.TimeLimitMs()
	if eng.State.Finished() {
		limit = *eng.State.FinishedMs
	}
	vs := movement.Evaluate(rules, segs, crumbs, limit)
	if err := q.ClearViolations(ctx, store.ClearViolationsParams{RaceID: race.ID, UserID: user}); err != nil {
		return false, err
	}
	var penalties []engine.Penalty
	for _, v := range vs {
		id := uuid.NewSHA1(race.ID, fmt.Appendf(nil, "violation/%s/%d/%d", user, v.Rule, v.StartMs))
		if err := q.InsertViolation(ctx, store.InsertViolationParams{
			ID: id, RaceID: race.ID, UserID: user, RuleIndex: int32(v.Rule), Activity: v.Activity, Action: v.Action,
			StartedMs: v.StartMs, DurationSeconds: int32(v.DurationSeconds), PenaltySeconds: int32(v.PenaltySeconds),
		}); err != nil {
			return false, fmt.Errorf("store violation: %w", err)
		}
		penalties = append(penalties, engine.Penalty{Seconds: v.PenaltySeconds, AtMs: v.StartMs})
	}
	eng.State.SetMovementPenalties(user.String(), penalties)
	disqualified, err := q.AnyDisqualifying(ctx, race.ID)
	if err != nil {
		return false, err
	}
	if disqualified != race.Disqualified {
		err = q.SetDisqualified(ctx, store.SetDisqualifiedParams{ID: race.ID, Disqualified: disqualified})
	}
	return disqualified, err
}

// Seen records a live pin (realtime) as presence for team rules: the racer is
// active and at p, exactly as if a breadcrumb had been synced.
func (s *Service) Seen(ctx context.Context, raceID, user uuid.UUID, p geo.Point) error {
	now := s.now().UTC()
	return store.New(s.pool).SeenAt(ctx, store.SeenAtParams{RaceID: raceID, UserID: user, Lat: p.Lat, Lng: p.Lng, At: &now})
}

// Purged counts what one retention pass deleted.
type Purged struct {
	Breadcrumbs, Motion, Locations int64
}

// Purge deletes movement telemetry (breadcrumbs, motion segments and the last
// live-pin position) of races that ended more than rules.telemetry.retain_days
// ago, and all of it for accounts that have been deleted. Violations and
// penalties derived from it stay: they are the race result.
func (s *Service) Purge(ctx context.Context) (Purged, error) {
	q, now := store.New(s.pool), s.now()
	var out Purged
	steps := []struct {
		name  string
		into  *int64
		purge func() (int64, error)
	}{
		{"breadcrumbs", &out.Breadcrumbs, func() (int64, error) { return q.PurgeBreadcrumbs(ctx, now) }},
		{"motion", &out.Motion, func() (int64, error) { return q.PurgeMotion(ctx, now) }},
		{"last locations", &out.Locations, func() (int64, error) { return q.PurgeLastLocations(ctx, now) }},
		{"deleted accounts' breadcrumbs", &out.Breadcrumbs, func() (int64, error) { return q.PurgeDeletedBreadcrumbs(ctx) }},
		{"deleted accounts' motion", &out.Motion, func() (int64, error) { return q.PurgeDeletedMotion(ctx) }},
		{"deleted accounts' last locations", &out.Locations, func() (int64, error) { return q.PurgeDeletedLastLocations(ctx) }},
	}
	for _, step := range steps {
		n, err := step.purge()
		if err != nil {
			return out, fmt.Errorf("purge %s: %w", step.name, err)
		}
		*step.into += n
	}
	return out, nil
}
