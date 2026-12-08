// Package movement evaluates a map's movement policy (rules.movement) against
// a racer's motion telemetry. It is pure: sync stores the telemetry and calls
// Evaluate over everything the racer has uploaded, so the result does not
// depend on how the uploads were batched.
package movement

import (
	"cmp"
	"encoding/json"
	"slices"

	"github.com/doyley2000/cityrace/backend/internal/geo"
)

// GapMs is how far apart two segments of the same activity may be and still
// count as one sustained run.
const GapMs = 5000

// Segment is one OS motion-activity segment, on the race's monotonic clock.
type Segment struct {
	StartMs, EndMs int64
	Activity       string
	Confidence     string // low | medium | high
}

// Crumb is a GPS breadcrumb, used to corroborate speed.
type Crumb struct {
	TMs int64
	geo.Point
}

// Rule is one rules.movement.rules[] entry.
type Rule struct {
	Activity           string   `json:"activity"`
	Action             string   `json:"action"` // allow | warn | time_penalty | disqualify_leaderboard
	MinConfidence      string   `json:"min_confidence"`
	MinDurationSeconds *int     `json:"min_duration_seconds"`
	MinSpeedMps        *float64 `json:"min_speed_mps"`
	PenaltySeconds     int      `json:"penalty_seconds"`
	MaxOccurrences     *int     `json:"max_occurrences_before_escalation"`
	EscalateTo         string   `json:"escalate_to"`
}

// Violation is one time a rule fired.
type Violation struct {
	Rule            int // index into the policy's rules
	Activity        string
	Action          string // warn | time_penalty | disqualify_leaderboard
	StartMs         int64
	DurationSeconds int
	PenaltySeconds  int
}

// Rules reads rules.movement.rules from a map document.
func Rules(doc []byte) []Rule {
	var d struct {
		Rules struct {
			Movement struct {
				Rules []Rule `json:"rules"`
			} `json:"movement"`
		} `json:"rules"`
	}
	_ = json.Unmarshal(doc, &d)
	return d.Rules.Movement.Rules
}

var rank = map[string]int{"low": 1, "medium": 2, "high": 3}

type run struct{ start, end int64 }

// runs merges the segments that match a rule into sustained runs, ignoring
// anything after limitMs.
func runs(r Rule, segs []Segment, limitMs int64) []run {
	need := rank[cmp.Or(r.MinConfidence, "medium")]
	var out []run
	for _, s := range segs { // segs are sorted by start
		start, end := s.StartMs, min(s.EndMs, limitMs)
		if s.Activity != r.Activity || rank[s.Confidence] < need || end <= start {
			continue
		}
		if n := len(out); n > 0 && start <= out[n-1].end+GapMs {
			out[n-1].end = max(out[n-1].end, end)
			continue
		}
		out = append(out, run{start, end})
	}
	return out
}

// speed is the racer's average speed over a run, from the breadcrumbs inside
// it; ok is false when fewer than two breadcrumbs fall in the run.
func speed(r run, crumbs []Crumb) (mps float64, ok bool) {
	var first, last *Crumb
	dist := 0.0
	for i := range crumbs { // crumbs are sorted by time
		c := &crumbs[i]
		if c.TMs < r.start || c.TMs > r.end {
			continue
		}
		if first == nil {
			first = c
		} else {
			dist += geo.Haversine(last.Point, c.Point)
		}
		last = c
	}
	if first == nil || last.TMs == first.TMs {
		return 0, false
	}
	return dist / (float64(last.TMs-first.TMs) / 1000), true
}

// Evaluate lists every time a rule fired, in time order. Per rule, a
// violation is a sustained run of the rule's activity (at or above
// min_confidence, at least min_duration_seconds long, and at least
// min_speed_mps on average when the rule has a speed floor; a run with no
// breadcrumbs to measure speed does not fire). The Nth violation of a rule
// escalates to escalate_to once N exceeds max_occurrences_before_escalation.
// Telemetry after limitMs (the finish, or the time limit) is ignored.
func Evaluate(rules []Rule, segs []Segment, crumbs []Crumb, limitMs int64) []Violation {
	segs, crumbs = slices.Clone(segs), slices.Clone(crumbs)
	slices.SortStableFunc(segs, func(a, b Segment) int { return cmp.Compare(a.StartMs, b.StartMs) })
	slices.SortStableFunc(crumbs, func(a, b Crumb) int { return cmp.Compare(a.TMs, b.TMs) })
	var out []Violation
	for i, r := range rules {
		if r.Action == "allow" {
			continue
		}
		minMs, n := int64(60), 0
		if r.MinDurationSeconds != nil {
			minMs = int64(*r.MinDurationSeconds)
		}
		minMs *= 1000
		for _, rn := range runs(r, segs, limitMs) {
			if rn.end-rn.start < minMs {
				continue
			}
			if r.MinSpeedMps != nil {
				if mps, ok := speed(rn, crumbs); !ok || mps < *r.MinSpeedMps {
					continue
				}
			}
			n++
			v := Violation{Rule: i, Activity: r.Activity, Action: r.Action, StartMs: rn.start, DurationSeconds: int((rn.end - rn.start) / 1000)}
			if r.MaxOccurrences != nil && r.EscalateTo != "" && n > *r.MaxOccurrences {
				v.Action = r.EscalateTo
			}
			if v.Action == "time_penalty" {
				v.PenaltySeconds = r.PenaltySeconds
			}
			out = append(out, v)
		}
	}
	slices.SortStableFunc(out, func(a, b Violation) int {
		return cmp.Or(cmp.Compare(a.StartMs, b.StartMs), cmp.Compare(a.Rule, b.Rule))
	})
	return out
}

// Disqualifies reports whether any violation takes the race off the leaderboard.
func Disqualifies(vs []Violation) bool {
	return slices.ContainsFunc(vs, func(v Violation) bool { return v.Action == "disqualify_leaderboard" })
}
