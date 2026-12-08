package movement

import (
	"fmt"
	"testing"

	"github.com/doyley2000/cityrace/backend/internal/geo"
)

const policy = `{"rules":{"movement":{"rules":[
 {"activity":"running","action":"time_penalty","min_confidence":"medium","min_duration_seconds":45,"min_speed_mps":2.8,
  "penalty_seconds":120,"max_occurrences_before_escalation":2,"escalate_to":"disqualify_leaderboard"},
 {"activity":"cycling","action":"disqualify_leaderboard","min_confidence":"high","min_duration_seconds":120},
 {"activity":"automotive","action":"warn","min_confidence":"high"},
 {"activity":"walking","action":"allow"}]}}}`

func seg(startS, endS int64, activity, conf string) Segment {
	return Segment{StartMs: startS * 1000, EndMs: endS * 1000, Activity: activity, Confidence: conf}
}

// trail lays a breadcrumb every 10 s from startS to endS moving north at mps.
func trail(startS, endS int64, mps float64) []Crumb {
	var out []Crumb
	for t := startS; t <= endS; t += 10 {
		out = append(out, Crumb{TMs: t * 1000, Point: geo.Point{Lat: 40.75 + float64(t-startS)*mps/111_195, Lng: -73.98}})
	}
	return out
}

func show(vs []Violation) string {
	out := ""
	for _, v := range vs {
		out += fmt.Sprintf("%s:%s@%d/%ds+%d ", v.Activity, v.Action, v.StartMs/1000, v.DurationSeconds, v.PenaltySeconds)
	}
	return out
}

func TestEvaluate(t *testing.T) {
	rules := Rules([]byte(policy))
	if len(rules) != 4 || Rules([]byte(`{`)) != nil {
		t.Fatalf("rules: %d", len(rules))
	}
	const hour = 3600_000
	cases := []struct {
		name   string
		segs   []Segment
		crumbs []Crumb
		limit  int64
		want   string
	}{
		{"nothing", nil, nil, hour, ""},
		{"walking is allowed", []Segment{seg(0, 600, "walking", "high")}, nil, hour, ""},
		{"a fast run fires", []Segment{seg(100, 160, "running", "medium")}, trail(100, 160, 3.5), hour, "running:time_penalty@100/60s+120 "},
		{"a jog under the speed floor does not", []Segment{seg(100, 160, "running", "high")}, trail(100, 160, 2), hour, ""},
		{"no breadcrumbs, no speed, no penalty", []Segment{seg(100, 160, "running", "high")}, nil, hour, ""},
		{"one breadcrumb is not a speed", []Segment{seg(100, 160, "running", "high")}, trail(150, 155, 9), hour, ""},
		{"too short", []Segment{seg(100, 140, "running", "high")}, trail(100, 140, 4), hour, ""},
		{"low confidence is ignored", []Segment{seg(100, 200, "running", "low")}, trail(100, 200, 4), hour, ""},
		{"segments within the gap merge, in any order", []Segment{seg(125, 150, "running", "high"), seg(100, 122, "running", "medium")},
			trail(100, 150, 4), hour, "running:time_penalty@100/50s+120 "},
		{"segments past the gap do not merge", []Segment{seg(100, 125, "running", "high"), seg(131, 160, "running", "high")}, trail(100, 160, 4), hour, ""},
		{"the third run escalates", []Segment{seg(100, 160, "running", "high"), seg(300, 360, "running", "high"), seg(500, 560, "running", "high")},
			append(append(trail(100, 160, 4), trail(300, 360, 4)...), trail(500, 560, 4)...), hour,
			"running:time_penalty@100/60s+120 running:time_penalty@300/60s+120 running:disqualify_leaderboard@500/60s+0 "},
		{"cycling needs high confidence", []Segment{seg(0, 300, "cycling", "medium")}, nil, hour, ""},
		{"cycling disqualifies", []Segment{seg(0, 300, "cycling", "high")}, nil, hour, "cycling:disqualify_leaderboard@0/300s+0 "},
		{"automotive warns, default 60 s and no speed floor", []Segment{seg(10, 70, "automotive", "high"), seg(200, 259, "automotive", "high")}, nil, hour,
			"automotive:warn@10/60s+0 "},
		{"after the finish does not count", []Segment{seg(500, 800, "cycling", "high")}, nil, 500_000, ""},
		{"clipped at the finish", []Segment{seg(400, 800, "cycling", "high")}, nil, 530_000, "cycling:disqualify_leaderboard@400/130s+0 "},
		{"time order across rules", []Segment{seg(300, 500, "cycling", "high"), seg(10, 80, "automotive", "high")}, nil, hour,
			"automotive:warn@10/70s+0 cycling:disqualify_leaderboard@300/200s+0 "},
	}
	for _, c := range cases {
		got := Evaluate(rules, c.segs, c.crumbs, c.limit)
		if show(got) != c.want {
			t.Errorf("%s:\n got  %s\n want %s", c.name, show(got), c.want)
		}
		if Disqualifies(got) != (len(got) > 0 && got[len(got)-1].Action == "disqualify_leaderboard") {
			t.Errorf("%s: Disqualifies = %v", c.name, Disqualifies(got))
		}
	}
}
