package geo

import (
	"encoding/json"
	"math"
	"os"
	"testing"
)

type fix struct {
	Point
	AccuracyM float64 `json:"accuracy_m"`
}

type vectors struct {
	ToleranceM float64 `json:"tolerance_m"`
	Factor     float64 `json:"accuracy_slack_factor"`
	MaxSlack   float64 `json:"max_accuracy_slack_m"`
	Circle     []struct {
		Note     string  `json:"note"`
		Centre   Point   `json:"centre"`
		RadiusM  float64 `json:"radius_m"`
		Fix      fix     `json:"fix"`
		Expected struct {
			DistanceM        float64 `json:"distance_m"`
			EffectiveRadiusM float64 `json:"effective_radius_m"`
			Inside           bool    `json:"inside"`
		} `json:"expected"`
	} `json:"circle"`
	Polygon []struct {
		Note     string  `json:"note"`
		Ring     []Point `json:"ring"`
		Fix      fix     `json:"fix"`
		Expected struct {
			InsideRing      bool    `json:"inside_ring"`
			DistanceToEdgeM float64 `json:"distance_to_edge_m"`
			SlackM          float64 `json:"slack_m"`
			Inside          bool    `json:"inside"`
		} `json:"expected"`
	} `json:"polygon"`
	Manual []struct {
		Note            string     `json:"note"`
		Stop            Point      `json:"stop"`
		MaxDistanceM    float64    `json:"max_distance_m"`
		LookbackSeconds int        `json:"lookback_seconds"`
		NowMs           int64      `json:"now_ms"`
		Fixes           []TimedFix `json:"fixes"`
		Expected        struct {
			Best    *float64 `json:"best_distance_m"`
			Allowed bool     `json:"allowed"`
		} `json:"expected"`
	} `json:"manual_checkin"`
}

func TestSharedVectors(t *testing.T) {
	b, err := os.ReadFile("../../../contracts/examples/geofence-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v vectors
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Circle) == 0 || len(v.Polygon) == 0 || len(v.Manual) == 0 {
		t.Fatal("vector file has an empty section")
	}
	near := func(a, b float64) bool { return math.Abs(a-b) <= v.ToleranceM }
	for _, c := range v.Circle {
		got := Circle(c.Centre, c.RadiusM, c.Fix.Point, c.Fix.AccuracyM, v.Factor, v.MaxSlack)
		if !near(got.DistanceM, c.Expected.DistanceM) || !near(got.EffectiveRadiusM, c.Expected.EffectiveRadiusM) || got.Inside != c.Expected.Inside {
			t.Errorf("circle %q: got %+v, want %+v", c.Note, got, c.Expected)
		}
	}
	for _, c := range v.Polygon {
		got := Polygon(c.Ring, c.Fix.Point, c.Fix.AccuracyM, v.Factor, v.MaxSlack)
		if got.InsideRing != c.Expected.InsideRing || !near(got.DistanceToEdgeM, c.Expected.DistanceToEdgeM) ||
			!near(got.SlackM, c.Expected.SlackM) || got.Inside != c.Expected.Inside {
			t.Errorf("polygon %q: got %+v, want %+v", c.Note, got, c.Expected)
		}
	}
	for _, c := range v.Manual {
		best, ok := ManualCheckin(c.Stop, c.Fixes, c.NowMs, c.MaxDistanceM, c.LookbackSeconds)
		if ok != c.Expected.Allowed || (c.Expected.Best == nil) != (best < 0) || (c.Expected.Best != nil && !near(best, *c.Expected.Best)) {
			t.Errorf("manual %q: got %v %v, want %+v", c.Note, best, ok, c.Expected)
		}
	}
}

func TestDegenerateSegment(t *testing.T) {
	if d := segDist(3, 4, 0, 0, 0, 0); d != 5 {
		t.Errorf("zero-length segment: %v", d)
	}
}
