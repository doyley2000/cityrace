package realtime

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/doyley2000/cityrace/backend/internal/engine"
)

func TestRequired(t *testing.T) {
	cases := []struct {
		rule TeamRule
		n    int
		want int
	}{
		{TeamRule{Rule: "any_member"}, 4, 1},
		{TeamRule{Rule: "all_active_members"}, 4, 4},
		{TeamRule{Rule: "all_active_members"}, 0, 1},
		{TeamRule{Rule: "quorum", QuorumFraction: 0.5}, 3, 2},
		{TeamRule{Rule: "quorum", QuorumFraction: 0.5}, 4, 2},
		{TeamRule{Rule: "quorum", QuorumFraction: 0.1}, 1, 1},
	}
	for _, c := range cases {
		if got := c.rule.Required(c.n); got != c.want {
			t.Errorf("%+v of %d: got %d, want %d", c.rule, c.n, got, c.want)
		}
	}
}

func TestPinValid(t *testing.T) {
	ok := Pin{Lat: 40.7, Lng: -73.9, AccuracyM: 8, CapturedAt: "2026-12-08T17:00:00Z"}
	bad := []func(*Pin){
		func(p *Pin) { p.Lat = 91 }, func(p *Pin) { p.Lng = -181 }, func(p *Pin) { p.AccuracyM = -1 },
		func(p *Pin) { p.AccuracyM = 10001 }, func(p *Pin) { p.CapturedAt = "" },
	}
	if !ok.valid() {
		t.Error("good pin refused")
	}
	for i, f := range bad {
		p := ok
		if f(&p); p.valid() {
			t.Errorf("bad pin %d accepted", i)
		}
	}
}

func kinds(msgs []Message) string {
	out := ""
	for _, m := range msgs {
		out += m.Type + " "
	}
	return out
}

func payload(t *testing.T, m Message) map[string]any {
	t.Helper()
	b, err := json.Marshal(m.Payload)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	return out
}

func TestDiff(t *testing.T) {
	ms := func(v int64) *int64 { return &v }
	start := time.Date(2026, 12, 8, 17, 0, 0, 0, time.UTC)
	now := start.Add(time.Hour)
	users := []string{"u1", "u2"}
	rule := TeamRule{Rule: "all_active_members"}
	base := engine.State{Users: users, Stops: []engine.Stop{
		{StopID: "a", State: engine.Visible, CheckedIn: []string{}},
		{StopID: "b", State: engine.Locked, CheckedIn: []string{}},
	}}
	view := func(status string, stops ...engine.Stop) RaceView {
		return RaceView{RaceID: uuid.Nil, Status: status, Eligible: true, StartedAt: &start, Progress: engine.State{Users: users, Stops: stops}}
	}

	// Nothing changed: nothing to say.
	if got := Diff(base, "in_progress", view("in_progress", base.Stops...), rule, now); len(got) != 0 {
		t.Errorf("no change: %v", kinds(got))
	}

	// One of two checked in.
	got := Diff(base, "in_progress", view("in_progress",
		engine.Stop{StopID: "a", State: engine.Visible, CheckedIn: []string{"u1"}}, base.Stops[1]), rule, now)
	if p := payload(t, got[0]); kinds(got) != TypeCheckinProgress+" " || p["required_count"] != float64(2) ||
		len(p["satisfied_user_ids"].([]any)) != 1 || p["waiting_on_user_ids"].([]any)[0] != "u2" || p["rule"] != "all_active_members" {
		t.Errorf("progress: %v %v", kinds(got), p)
	}

	// Unlocked and completed in one batch; the next stop is announced.
	got = Diff(base, "in_progress", view("in_progress",
		engine.Stop{StopID: "a", State: engine.Completed, UnlockMethod: "proximity", UnlockedMs: ms(60_000), CompletedMs: ms(90_000), PenaltySeconds: 30, CheckedIn: users},
		engine.Stop{StopID: "b", State: engine.Visible, CheckedIn: []string{}}), rule, now)
	if kinds(got) != TypeStopUnlocked+" "+TypeStopCompleted+" " {
		t.Fatalf("unlock and complete: %v", kinds(got))
	}
	if u, c := payload(t, got[0]), payload(t, got[1]); u["method"] != "proximity" || u["unlocked_at"] != "2026-12-08T17:01:00Z" ||
		c["completed_at"] != "2026-12-08T17:01:30Z" || c["outcome"] != "passed" || c["penalty_seconds"] != float64(30) || c["next_stop_id"] != "b" {
		t.Errorf("payloads: %v %v", u, c)
	}

	// A skip of a stop nobody unlocked, as the race finishes: stamped now, no next stop.
	fin := start.Add(30 * time.Minute)
	after := view("finished",
		engine.Stop{StopID: "a", State: engine.Skipped, PenaltySeconds: 600, CheckedIn: []string{}},
		engine.Stop{StopID: "b", State: engine.Completed, UnlockMethod: "geofence", UnlockedMs: ms(1), CompletedMs: ms(2), CheckedIn: users})
	after.FinishedAt = &fin
	before := base
	before.Stops = []engine.Stop{base.Stops[0], {StopID: "b", State: engine.Completed, UnlockMethod: "geofence", CheckedIn: users}}
	got = Diff(before, "in_progress", after, rule, now)
	if kinds(got) != TypeStopCompleted+" "+TypeRaceState+" " {
		t.Fatalf("skip and finish: %v", kinds(got))
	}
	if c, s := payload(t, got[0]), payload(t, got[1]); c["outcome"] != "skipped" || c["completed_at"] != "2026-12-08T18:00:00Z" || c["next_stop_id"] != nil ||
		s["status"] != "finished" || s["finished_at"] != "2026-12-08T17:30:00Z" || s["penalty_seconds"] != float64(0) ||
		len(s["completed_stop_ids"].([]any)) != 1 || len(s["unlocked_stop_ids"].([]any)) != 0 {
		t.Errorf("payloads: %v %v", c, s)
	}

	// A race that never started has no clock: times fall back to now.
	lobby := RaceView{Status: "abandoned", Progress: engine.State{Stops: []engine.Stop{{StopID: "a", State: engine.Unlocked, UnlockMethod: "geofence", UnlockedMs: ms(5)}}}}
	got = Diff(engine.State{}, "lobby", lobby, rule, now)
	if u, s := payload(t, got[0]), payload(t, got[1]); kinds(got) != TypeStopUnlocked+" "+TypeRaceState+" " || u["unlocked_at"] != "2026-12-08T18:00:00Z" ||
		s["started_at"] != nil || s["unlocked_stop_ids"].([]any)[0] != "a" {
		t.Errorf("no clock: %v %v %v", kinds(got), u, s)
	}
}
