// Package engine is the authoritative race state machine: stop states, route
// progress, team check-in rules, penalties and the finish. It is a pure fold
// over events with no I/O. The rule book is the docstring of
// scripts/reference_engine.py; this package must agree with it on every
// scenario in contracts/examples/scoring-scenarios.json, as must the iOS and
// Android race engines.
package engine

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"slices"

	"github.com/doyley2000/cityrace/backend/internal/geo"
	"github.com/doyley2000/cityrace/backend/internal/scoring"
)

// Code is a SyncResponse rejection code. The zero value means accepted.
type Code string

const (
	Accepted          Code = ""
	UnknownStop       Code = "unknown_stop"
	OutOfOrder        Code = "out_of_order"
	StopLocked        Code = "stop_locked"
	OutsideGeofence   Code = "outside_geofence"
	ManualNotAllowed  Code = "manual_not_allowed"
	AttemptsExhausted Code = "attempts_exhausted"
	AfterFinish       Code = "after_finish"
	InvalidPayload    Code = "invalid_payload"
)

// Event types. Refresh is not a wire event: it re-checks team rules.
const (
	StopUnlocked       = "stop_unlocked"
	ChallengeAttempt   = "challenge_attempt"
	HintUsed           = "hint_used"
	StopSkipped        = "stop_skipped"
	RaceFinished       = "race_finished"
	MovementWarningAck = "movement_warning_ack"
	Refresh            = "refresh"
)

// Stop states.
const (
	Locked    = "locked"
	Visible   = "visible"
	Unlocked  = "unlocked"
	Completed = "completed"
	Skipped   = "skipped"
)

// Fix is the location an event was recorded at.
type Fix struct {
	geo.Point
	AccuracyM float64 `json:"accuracy_m"`
}

// Event is one racer action, already graded (Correct) by the caller.
type Event struct {
	ID              string `json:"event_id"`
	Type            string `json:"type"`
	User            string `json:"user"`
	MonotonicMs     int64  `json:"monotonic_ms"`
	StopID          string `json:"stop_id,omitempty"`
	Method          string `json:"method,omitempty"`
	Fix             *Fix   `json:"fix,omitempty"`
	EvidenceMediaID string `json:"evidence_media_id,omitempty"`
	Correct         bool   `json:"correct,omitempty"`
	MediaID         string `json:"media_id,omitempty"`
	HintIndex       int    `json:"hint_index,omitempty"`
	// Active lists the racers who count for team rules; nil means everyone.
	Active []string `json:"active_user_ids,omitempty"`
	// Nearby lists racers whose latest pin is within proximity of the stop.
	Nearby []string `json:"nearby_user_ids,omitempty"`
}

// Stop is the progress of one stop. The fields after CheckedIn are engine
// bookkeeping and are not part of the API.
type Stop struct {
	StopID         string   `json:"stop_id"`
	State          string   `json:"state"`
	UnlockMethod   string   `json:"unlock_method,omitempty"`
	UnlockedMs     *int64   `json:"unlocked_ms,omitempty"`
	CompletedMs    *int64   `json:"completed_ms,omitempty"`
	Attempts       int      `json:"attempts"`
	HintsUsed      int      `json:"hints_used"`
	PenaltySeconds int      `json:"penalty_seconds"`
	CheckedIn      []string `json:"checkin_satisfied_user_ids"`

	UserAttempts map[string]int `json:"user_attempts,omitempty"`
	Hints        []int          `json:"hints,omitempty"`
	Manual       bool           `json:"manual,omitempty"`
	Passed       []string       `json:"passed,omitempty"`
}

// Penalty is time added to the race.
type Penalty struct {
	Reason        string `json:"reason"`
	Seconds       int    `json:"seconds"`
	StopID        string `json:"stop_id"`
	User          string `json:"user"`
	SourceEventID string `json:"source_event_id"`
	AtMs          int64  `json:"at_ms"`
}

// State is everything the fold accumulates. It round-trips through JSON so a
// race can be stored between syncs.
type State struct {
	Users        []string  `json:"users"`
	Stops        []Stop    `json:"stops"`
	Penalties    []Penalty `json:"penalties"`
	BonusSeconds int       `json:"bonus_seconds"`
	Skips        int       `json:"skips_used"`
	FinishedMs   *int64    `json:"finished_ms,omitempty"`
}

type manualPolicy struct {
	Enabled      *bool    `json:"enabled"`
	MaxDistanceM *float64 `json:"max_distance_m"`
	RequirePhoto *bool    `json:"require_photo"`
}

func (p *manualPolicy) set() bool {
	return p != nil && (p.Enabled != nil || p.MaxDistanceM != nil || p.RequirePhoto != nil)
}

type challenge struct {
	Type        string     `json:"type"`
	MaxAttempts int        `json:"max_attempts"`
	Fallback    *challenge `json:"fallback_challenge"`
}

type stopDef struct {
	ID           string    `json:"id"`
	Location     geo.Point `json:"location"`
	Optional     bool      `json:"optional"`
	BonusSeconds int       `json:"bonus_seconds"`
	RevealAfter  []string  `json:"reveal_after_stop_ids"`
	Geofence     struct {
		Shape         string        `json:"shape"`
		RadiusM       *float64      `json:"radius_m"`
		Polygon       []geo.Point   `json:"polygon"`
		ManualCheckin *manualPolicy `json:"manual_checkin"`
	} `json:"geofence"`
	Hints []struct {
		PenaltySeconds *int   `json:"penalty_seconds"`
		AppliesTo      string `json:"applies_to"`
	} `json:"hints"`
	Challenge challenge `json:"challenge"`
}

// Definition is the part of a map document the engine reads (authoring and
// bundle form are the same here).
type Definition struct {
	Route struct {
		Mode              string `json:"mode"`
		RequiredStopCount int    `json:"required_stop_count"`
		FirstStopID       string `json:"first_stop_id"`
		LastStopID        string `json:"last_stop_id"`
	} `json:"route"`
	Rules struct {
		Scoring struct {
			TimeLimitSeconds int   `json:"time_limit_seconds"`
			HintPenalty      *int  `json:"hint_penalty_seconds"`
			WrongAnswer      *int  `json:"wrong_answer_penalty_seconds"`
			Skip             *int  `json:"skip_penalty_seconds"`
			ManualCheckin    *int  `json:"manual_checkin_penalty_seconds"`
			AllowSkip        *bool `json:"allow_skip"`
			MaxSkips         *int  `json:"max_skips"`
		} `json:"scoring"`
		Verification struct {
			RadiusM       *float64      `json:"geofence_radius_m"`
			Factor        *float64      `json:"accuracy_slack_factor"`
			MaxSlackM     *float64      `json:"max_accuracy_slack_m"`
			ManualCheckin *manualPolicy `json:"manual_checkin"`
		} `json:"verification"`
		Team struct {
			CheckinRule         string   `json:"checkin_rule"`
			QuorumFraction      *float64 `json:"quorum_fraction"`
			ChallengeAnsweredBy string   `json:"challenge_answered_by"`
		} `json:"team"`
	} `json:"rules"`
	Stops []stopDef `json:"stops"`
}

func or[T any](p *T, def T) T {
	if p != nil {
		return *p
	}
	return def
}

// Race is a race in play: a map definition plus the state folded so far.
type Race struct {
	def   Definition
	index map[string]int
	State State
}

// Parse reads the engine's view of a map document.
func Parse(doc []byte) (Definition, error) {
	var d Definition
	if err := json.Unmarshal(doc, &d); err != nil {
		return d, fmt.Errorf("decode map: %w", err)
	}
	for i := range d.Stops {
		if ch := &d.Stops[i].Challenge; ch.Fallback != nil && ch.Type != "question" && ch.Type != "photo" && ch.Type != "clue_deduction" {
			*ch = *ch.Fallback // future challenge types play their fallback
		}
	}
	return d, nil
}

// New starts a race over doc for the given racers.
func New(doc []byte, users []string) (*Race, error) {
	d, err := Parse(doc)
	if err != nil {
		return nil, err
	}
	st := State{Users: slices.Clone(users), Stops: make([]Stop, len(d.Stops)), Penalties: []Penalty{}}
	for i, s := range d.Stops {
		st.Stops[i] = Stop{StopID: s.ID, State: Locked, CheckedIn: []string{}}
	}
	r := resume(d, st)
	r.reveal()
	return r, nil
}

// Load resumes a race from stored state.
func Load(doc, state []byte) (*Race, error) {
	d, err := Parse(doc)
	if err != nil {
		return nil, err
	}
	var st State
	if err := json.Unmarshal(state, &st); err != nil {
		return nil, fmt.Errorf("decode race state: %w", err)
	}
	if len(st.Stops) != len(d.Stops) {
		return nil, fmt.Errorf("race state has %d stops, map has %d", len(st.Stops), len(d.Stops))
	}
	return resume(d, st), nil
}

func resume(d Definition, st State) *Race {
	r := &Race{def: d, index: make(map[string]int, len(d.Stops)), State: st}
	for i, s := range d.Stops {
		r.index[s.ID] = i
	}
	return r
}

// ---- route

func done(s *Stop) bool { return s.State == Completed || s.State == Skipped }

func (r *Race) doneID(id string) bool {
	i, ok := r.index[id]
	return ok && done(&r.State.Stops[i])
}

func (r *Race) linear() bool { return r.def.Route.Mode != "nonlinear" }

func (r *Race) required() int {
	if n := r.def.Route.RequiredStopCount; n > 0 {
		return n
	}
	n := 0
	for _, s := range r.def.Stops {
		if !s.Optional {
			n++
		}
	}
	return n
}

func (r *Race) requiredDone(excluding string) int {
	n := 0
	for i, s := range r.def.Stops {
		if !s.Optional && s.ID != excluding && done(&r.State.Stops[i]) {
			n++
		}
	}
	return n
}

func (r *Race) reachable(i int) bool {
	s := r.def.Stops[i]
	if r.linear() {
		for p := range i {
			if !done(&r.State.Stops[p]) {
				return false
			}
		}
		return true
	}
	for _, id := range s.RevealAfter {
		if !r.doneID(id) {
			return false
		}
	}
	first, last := r.def.Route.FirstStopID, r.def.Route.LastStopID
	if first != "" && first != s.ID && !r.doneID(first) {
		return false
	}
	return last != s.ID || r.requiredDone(last) >= r.required()-1
}

func (r *Race) reveal() {
	for i := range r.State.Stops {
		if st := &r.State.Stops[i]; st.State == Locked && r.reachable(i) {
			st.State = Visible
		}
	}
}

// Finishable reports whether a race_finished event would be accepted now.
func (r *Race) Finishable() bool {
	if r.linear() {
		for i := range r.State.Stops {
			if !done(&r.State.Stops[i]) {
				return false
			}
		}
		return true
	}
	last := r.def.Route.LastStopID
	return r.requiredDone("") >= r.required() && (last == "" || r.doneID(last))
}

// TimeLimitMs is the last monotonic offset at which an event still counts.
func (r *Race) TimeLimitMs() int64 { return int64(r.def.Rules.Scoring.TimeLimitSeconds) * 1000 }

// ---- helpers

func (r *Race) penalty(reason string, seconds int, ev Event, st *Stop) {
	if seconds <= 0 {
		return
	}
	r.State.Penalties = append(r.State.Penalties, Penalty{
		Reason: reason, Seconds: seconds, StopID: st.StopID, User: ev.User, SourceEventID: ev.ID, AtMs: ev.MonotonicMs,
	})
	st.PenaltySeconds += seconds
}

func (r *Race) active(ev Event) []string {
	if ev.Active == nil {
		return r.State.Users
	}
	var out []string
	for _, u := range r.State.Users {
		if slices.Contains(ev.Active, u) {
			out = append(out, u)
		}
	}
	return out
}

// teamRule unlocks a visible stop when the check-in rule holds. method is the
// check-in method of the event that triggered the check ("" for a refresh).
func (r *Race) teamRule(st *Stop, ev Event, method string) {
	if st.State != Visible {
		return
	}
	active := r.active(ev)
	checked, counted := 0, 0
	for _, u := range active {
		in := slices.Contains(st.CheckedIn, u)
		if in {
			checked++
		}
		if in || slices.Contains(ev.Nearby, u) {
			counted++
		}
	}
	var ok bool
	switch r.def.Rules.Team.CheckinRule {
	case "any_member":
		ok = counted >= 1
	case "quorum":
		need := int(math.Ceil(or(r.def.Rules.Team.QuorumFraction, 0.5)*float64(len(active)) - 1e-9))
		ok = counted >= max(1, need)
	default:
		ok = len(active) > 0 && counted == len(active)
	}
	if !ok {
		return
	}
	ms := ev.MonotonicMs
	st.State, st.UnlockedMs = Unlocked, &ms
	everyone := true
	for _, u := range r.State.Users {
		everyone = everyone && slices.Contains(st.CheckedIn, u)
	}
	switch {
	case counted > checked:
		st.UnlockMethod = "proximity"
	case !everyone || method == "":
		st.UnlockMethod = "team_rule"
	default:
		st.UnlockMethod = method
	}
}

func (r *Race) complete(i int, ms int64) {
	st := &r.State.Stops[i]
	st.State, st.CompletedMs = Completed, &ms
	if d := r.def.Stops[i]; d.Optional {
		r.State.BonusSeconds += d.BonusSeconds
	}
	r.reveal()
}

func (r *Race) eachMember() bool {
	return r.def.Rules.Team.ChallengeAnsweredBy == "each_member" && len(r.State.Users) > 1
}

func (r *Race) everyonePassed(st *Stop, ev Event) bool {
	if len(st.Passed) == 0 {
		return false
	}
	for _, u := range r.active(ev) {
		if !slices.Contains(st.Passed, u) {
			return false
		}
	}
	return true
}

// ---- apply

// Apply folds one event into the race and returns Accepted or the rejection
// code. A rejected event leaves the state untouched.
func (r *Race) Apply(ev Event) Code {
	if r.State.FinishedMs != nil || ev.MonotonicMs > r.TimeLimitMs() {
		return AfterFinish
	}
	switch ev.Type {
	case MovementWarningAck:
		return Accepted
	case Refresh:
		r.refresh(ev)
		return Accepted
	case RaceFinished:
		if !r.Finishable() {
			return OutOfOrder
		}
		ms := ev.MonotonicMs
		r.State.FinishedMs = &ms
		return Accepted
	}
	i, ok := r.index[ev.StopID]
	if !ok {
		return UnknownStop
	}
	st := &r.State.Stops[i]
	switch {
	case done(st) && ev.Type == StopUnlocked:
		return Accepted
	case done(st):
		return OutOfOrder
	case st.State == Locked && r.linear():
		return OutOfOrder
	case st.State == Locked:
		return StopLocked
	}
	switch ev.Type {
	case StopUnlocked:
		return r.stopUnlocked(ev, i)
	case ChallengeAttempt:
		return r.challengeAttempt(ev, i)
	case HintUsed:
		return r.hintUsed(ev, i)
	case StopSkipped:
		return r.stopSkipped(ev, i)
	}
	return InvalidPayload
}

func (r *Race) stopUnlocked(ev Event, i int) Code {
	st, d, v := &r.State.Stops[i], r.def.Stops[i], r.def.Rules.Verification
	switch ev.Method {
	case "geofence":
		if ev.Fix == nil {
			return InvalidPayload
		}
		factor, slack := or(v.Factor, 0.5), or(v.MaxSlackM, 40)
		var inside bool
		if d.Geofence.Shape == "polygon" {
			inside = geo.Polygon(d.Geofence.Polygon, ev.Fix.Point, ev.Fix.AccuracyM, factor, slack).Inside
		} else {
			radius := or(d.Geofence.RadiusM, or(v.RadiusM, 60))
			inside = geo.Circle(d.Location, radius, ev.Fix.Point, ev.Fix.AccuracyM, factor, slack).Inside
		}
		if !inside {
			return OutsideGeofence
		}
	case "manual":
		pol := d.Geofence.ManualCheckin
		if !pol.set() {
			pol = v.ManualCheckin
		}
		if pol == nil {
			pol = &manualPolicy{}
		}
		if !or(pol.Enabled, true) || ev.Fix == nil || (or(pol.RequirePhoto, false) && ev.EvidenceMediaID == "") ||
			geo.Haversine(d.Location, ev.Fix.Point) > or(pol.MaxDistanceM, 300) {
			return ManualNotAllowed
		}
		if !st.Manual {
			st.Manual = true
			r.penalty("manual_checkin", or(r.def.Rules.Scoring.ManualCheckin, 0), ev, st)
		}
	default:
		return InvalidPayload
	}
	if !slices.Contains(st.CheckedIn, ev.User) {
		st.CheckedIn = append(st.CheckedIn, ev.User)
	}
	r.teamRule(st, ev, ev.Method)
	return Accepted
}

func (r *Race) challengeAttempt(ev Event, i int) Code {
	st, ch := &r.State.Stops[i], r.def.Stops[i].Challenge
	if st.State != Unlocked {
		return StopLocked
	}
	if ch.Type == "photo" && ev.MediaID == "" {
		return InvalidPayload
	}
	each := r.eachMember()
	if each && slices.Contains(st.Passed, ev.User) {
		return Accepted
	}
	used := st.Attempts
	if each {
		used = st.UserAttempts[ev.User]
	}
	if ch.MaxAttempts > 0 && used >= ch.MaxAttempts {
		return AttemptsExhausted
	}
	if each {
		if st.UserAttempts == nil {
			st.UserAttempts = map[string]int{}
		}
		st.UserAttempts[ev.User]++
	}
	st.Attempts++
	if !ev.Correct {
		r.penalty("wrong_answer", or(r.def.Rules.Scoring.WrongAnswer, 30), ev, st)
		return Accepted
	}
	if each {
		st.Passed = append(st.Passed, ev.User)
		if !r.everyonePassed(st, ev) {
			return Accepted
		}
	}
	r.complete(i, ev.MonotonicMs)
	return Accepted
}

func (r *Race) hintUsed(ev Event, i int) Code {
	st, hints := &r.State.Stops[i], r.def.Stops[i].Hints
	if ev.HintIndex < 0 || ev.HintIndex >= len(hints) {
		return InvalidPayload
	}
	h := hints[ev.HintIndex]
	if h.AppliesTo != "navigation" && st.State != Unlocked {
		return StopLocked
	}
	if !slices.Contains(st.Hints, ev.HintIndex) {
		st.Hints = append(st.Hints, ev.HintIndex)
		st.HintsUsed++
		r.penalty("hint", or(h.PenaltySeconds, or(r.def.Rules.Scoring.HintPenalty, 120)), ev, st)
	}
	return Accepted
}

func (r *Race) stopSkipped(ev Event, i int) Code {
	sc := r.def.Rules.Scoring
	if !or(sc.AllowSkip, true) || r.State.Skips >= or(sc.MaxSkips, 1) {
		return InvalidPayload
	}
	st := &r.State.Stops[i]
	r.State.Skips++
	st.State = Skipped
	r.penalty("skip", or(sc.Skip, 600), ev, st)
	r.reveal()
	return Accepted
}

func (r *Race) refresh(ev Event) {
	tick := ev
	tick.Nearby = nil
	for i := range r.State.Stops {
		st := &r.State.Stops[i]
		switch {
		case st.State == Visible && len(st.CheckedIn) > 0:
			r.teamRule(st, tick, "")
		case st.State == Unlocked && r.everyonePassed(st, ev):
			r.complete(i, ev.MonotonicMs)
		}
	}
}

// ---- output

// PenaltySeconds is the total of all penalties.
func (s *State) PenaltySeconds() int {
	n := 0
	for _, p := range s.Penalties {
		n += p.Seconds
	}
	return n
}

// Finished reports whether the race has an accepted finish.
func (s *State) Finished() bool { return s.FinishedMs != nil }

// RawSeconds and AdjustedSeconds are meaningful once Finished.
func (s *State) RawSeconds() int { return scoring.RawSeconds(or(s.FinishedMs, 0)) }

func (s *State) AdjustedSeconds() int {
	return scoring.Adjusted(s.RawSeconds(), s.PenaltySeconds(), s.BonusSeconds)
}

// Split is the time a stop was completed at.
type Split struct {
	StopID         string
	ElapsedSeconds int // from race start
	SplitSeconds   int // from the previous completion (from the start for the first)
}

// Splits lists the completed stops in the order they were completed.
func (s *State) Splits() []Split {
	type done struct {
		id string
		ms int64
	}
	var ds []done
	for _, st := range s.Stops {
		if st.State == Completed && st.CompletedMs != nil {
			ds = append(ds, done{st.StopID, *st.CompletedMs})
		}
	}
	slices.SortStableFunc(ds, func(a, b done) int { return cmp.Compare(a.ms, b.ms) })
	out := make([]Split, len(ds))
	prev := 0
	for i, d := range ds {
		at := scoring.RawSeconds(d.ms)
		out[i] = Split{StopID: d.id, ElapsedSeconds: at, SplitSeconds: at - prev}
		prev = at
	}
	return out
}

// MovementViolation is the penalty reason for movement policy violations.
const MovementViolation = "movement_violation"

// SetMovementPenalties replaces a racer's movement penalties. They come from
// telemetry (internal/movement), not from events, and are re-derived as a
// whole whenever more telemetry arrives.
func (s *State) SetMovementPenalties(user string, ps []Penalty) {
	s.Penalties = slices.DeleteFunc(s.Penalties, func(p Penalty) bool { return p.Reason == MovementViolation && p.User == user })
	for _, p := range ps {
		if p.Seconds > 0 {
			p.Reason, p.User, p.StopID = MovementViolation, user, ""
			s.Penalties = append(s.Penalties, p)
		}
	}
}
