package engine

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

type scenario struct {
	Name     string          `json:"name"`
	Map      json.RawMessage `json:"map"`
	Users    []string        `json:"users"`
	Events   []Event         `json:"events"`
	Expected map[string]any  `json:"expected"`
}

// snapshot renders the state in the shape of `expected` in the scenario file.
func snapshot(t *testing.T, r *Race, results []map[string]any) map[string]any {
	t.Helper()
	s := &r.State
	stops := make([]map[string]any, len(s.Stops))
	for i, st := range s.Stops {
		m := map[string]any{"stop_id": st.StopID, "state": st.State, "attempts": st.Attempts, "hints_used": st.HintsUsed,
			"penalty_seconds": st.PenaltySeconds, "checkin_satisfied_user_ids": st.CheckedIn}
		if st.UnlockMethod != "" {
			m["unlock_method"] = st.UnlockMethod
		}
		if st.UnlockedMs != nil {
			m["unlocked_ms"] = *st.UnlockedMs
		}
		if st.CompletedMs != nil {
			m["completed_ms"] = *st.CompletedMs
		}
		stops[i] = m
	}
	pens := make([]map[string]any, len(s.Penalties))
	for i, p := range s.Penalties {
		pens[i] = map[string]any{"reason": p.Reason, "seconds": p.Seconds, "stop_id": p.StopID, "user": p.User, "source_event_id": p.SourceEventID}
	}
	out := map[string]any{"results": results, "stops": stops, "penalties": pens, "penalty_seconds": s.PenaltySeconds(),
		"bonus_seconds": s.BonusSeconds, "skips_used": s.Skips, "finished": s.Finished()}
	if s.Finished() {
		out["finished_ms"], out["raw_elapsed_seconds"], out["adjusted_elapsed_seconds"] = *s.FinishedMs, s.RawSeconds(), s.AdjustedSeconds()
	}
	// Through JSON so numbers and slices compare like the decoded file.
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	var norm map[string]any
	if err := json.Unmarshal(b, &norm); err != nil {
		t.Fatal(err)
	}
	return norm
}

func TestScoringScenarios(t *testing.T) {
	raw, err := os.ReadFile("../../../contracts/examples/scoring-scenarios.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Scenarios []scenario `json:"scenarios"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Scenarios) < 16 {
		t.Fatalf("only %d scenarios", len(file.Scenarios))
	}
	for _, sc := range file.Scenarios {
		t.Run(sc.Name, func(t *testing.T) {
			r, err := New(sc.Map, sc.Users)
			if err != nil {
				t.Fatal(err)
			}
			results := []map[string]any{}
			for _, ev := range sc.Events {
				// Store and reload between events: the state must survive a round trip.
				state, err := json.Marshal(r.State)
				if err != nil {
					t.Fatal(err)
				}
				if r, err = Load(sc.Map, state); err != nil {
					t.Fatal(err)
				}
				before, _ := json.Marshal(r.State)
				code := r.Apply(ev)
				if ev.Type == Refresh {
					continue
				}
				res := map[string]any{"event_id": ev.ID, "result": "accepted"}
				if code != Accepted {
					res["result"], res["code"] = "rejected", string(code)
					if after, _ := json.Marshal(r.State); string(after) != string(before) {
						t.Errorf("%s: rejected event changed the state", ev.ID)
					}
				}
				results = append(results, res)
			}
			got := snapshot(t, r, results)
			for k, want := range sc.Expected {
				if !reflect.DeepEqual(got[k], want) {
					g, _ := json.Marshal(got[k])
					w, _ := json.Marshal(want)
					t.Errorf("%s:\n got  %s\n want %s", k, g, w)
				}
			}
			if len(got) != len(sc.Expected) {
				t.Errorf("got %d keys, want %d", len(got), len(sc.Expected))
			}
		})
	}
}

const twoStops = `{"route":{"mode":"linear"},"rules":{"scoring":{"time_limit_seconds":600,"wrong_answer_penalty_seconds":0}},
 "stops":[{"id":"a","location":{"lat":0,"lng":0},"challenge":{"type":"vision_photo","max_attempts":9,
   "fallback_challenge":{"type":"photo","max_attempts":1}}},{"id":"b","location":{"lat":0,"lng":0},"challenge":{"type":"question"}}]}`

func TestEdges(t *testing.T) {
	if _, err := New([]byte(`{`), nil); err == nil {
		t.Error("New accepted a broken map")
	}
	if _, err := Load([]byte(`{`), []byte(`{}`)); err == nil {
		t.Error("Load accepted a broken map")
	}
	if _, err := Load([]byte(twoStops), []byte(`[`)); err == nil {
		t.Error("Load accepted broken state")
	}
	if _, err := Load([]byte(twoStops), []byte(`{"stops":[]}`)); err == nil {
		t.Error("Load accepted state for another map")
	}
	r, err := New([]byte(twoStops), []string{"u1"})
	if err != nil {
		t.Fatal(err)
	}
	if r.TimeLimitMs() != 600_000 || r.State.Finished() || r.Finishable() {
		t.Errorf("fresh race: limit %d finished %v finishable %v", r.TimeLimitMs(), r.State.Finished(), r.Finishable())
	}
	here := &Fix{}
	steps := []struct {
		ev   Event
		want Code
	}{
		{Event{Type: "teleport", StopID: "a"}, InvalidPayload},
		{Event{Type: StopUnlocked, StopID: "a", Method: "wormhole", Fix: here}, InvalidPayload},
		{Event{Type: StopUnlocked, StopID: "a", Method: "geofence", Fix: here, User: "u1"}, Accepted},
		// The unknown challenge type plays its fallback: a photo with one attempt.
		{Event{Type: ChallengeAttempt, StopID: "a", User: "u1"}, InvalidPayload},
		{Event{Type: ChallengeAttempt, StopID: "a", User: "u1", MediaID: "m"}, Accepted},
		{Event{Type: ChallengeAttempt, StopID: "a", User: "u1", MediaID: "m"}, AttemptsExhausted},
		{Event{Type: StopSkipped, StopID: "a", User: "u1"}, Accepted},
		{Event{Type: StopUnlocked, StopID: "b", Method: "geofence", Fix: here, User: "u1"}, Accepted},
		{Event{Type: Refresh}, Accepted},
		// A zero penalty is not recorded.
		{Event{Type: ChallengeAttempt, StopID: "b", User: "u1"}, Accepted},
	}
	for i, s := range steps {
		if got := r.Apply(s.ev); got != s.want {
			t.Errorf("step %d: got %q, want %q", i, got, s.want)
		}
	}
	if n := len(r.State.Penalties); n != 1 || r.State.Penalties[0].Reason != "skip" || r.State.Stops[1].Attempts != 1 {
		t.Errorf("penalties %d, attempts %d", n, r.State.Stops[1].Attempts)
	}
}

func TestSplits(t *testing.T) {
	ms := func(v int64) *int64 { return &v }
	st := State{Stops: []Stop{
		{StopID: "a", State: Completed, CompletedMs: ms(300_500)},
		{StopID: "b", State: Skipped},
		{StopID: "c", State: Completed, CompletedMs: ms(90_000)},
		{StopID: "d", State: Unlocked},
	}}
	want := []Split{{"c", 90, 90}, {"a", 300, 210}}
	if got := st.Splits(); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := (&State{}).Splits(); len(got) != 0 {
		t.Errorf("empty race: %v", got)
	}
}

func TestSetMovementPenalties(t *testing.T) {
	st := State{Penalties: []Penalty{{Reason: "hint", Seconds: 60, User: "u1", StopID: "a"}, {Reason: MovementViolation, Seconds: 120, User: "u2"}}}
	st.SetMovementPenalties("u1", []Penalty{{Seconds: 120, AtMs: 5}, {Seconds: 0}, {Seconds: 30, AtMs: 9}})
	if len(st.Penalties) != 4 || st.PenaltySeconds() != 330 || st.Penalties[2].Reason != MovementViolation || st.Penalties[2].User != "u1" {
		t.Fatalf("after first set: %+v", st.Penalties)
	}
	st.SetMovementPenalties("u1", []Penalty{{Seconds: 120, AtMs: 5}})
	if len(st.Penalties) != 3 || st.PenaltySeconds() != 300 {
		t.Errorf("after replace: %+v", st.Penalties)
	}
	st.SetMovementPenalties("u1", nil)
	if len(st.Penalties) != 2 || st.PenaltySeconds() != 180 {
		t.Errorf("after clear: %+v", st.Penalties)
	}
}
