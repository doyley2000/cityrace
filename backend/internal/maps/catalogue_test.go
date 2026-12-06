package maps

import (
	"encoding/json"
	"testing"
	"time"
)

func TestOpenNow(t *testing.T) {
	ts := func(s string) *time.Time { v, _ := time.Parse(time.RFC3339, s); return &v }
	hours := func(from, to string) *availability {
		a := &availability{}
		a.LocalHours = &struct {
			From string `json:"from"`
			To   string `json:"to"`
		}{from, to}
		return a
	}
	noon := *ts("2026-12-06T17:00:00Z") // 12:00 in New York
	cases := []struct {
		name string
		a    *availability
		tz   string
		want bool
	}{
		{"no availability", nil, "America/New_York", true},
		{"before opens_at", &availability{OpensAt: ts("2026-12-07T00:00:00Z")}, "", false},
		{"at closes_at", &availability{ClosesAt: &noon}, "", false},
		{"inside window", &availability{OpensAt: ts("2026-12-01T00:00:00Z"), ClosesAt: ts("2027-01-01T00:00:00Z")}, "", true},
		{"inside local hours", hours("08:00", "20:00"), "America/New_York", true},
		{"outside local hours", hours("13:00", "20:00"), "America/New_York", false},
		{"overnight window, noon", hours("22:00", "02:00"), "America/New_York", false},
		{"overnight window, inside", hours("11:00", "02:00"), "America/New_York", true},
		{"bad timezone falls back to UTC", hours("16:00", "18:00"), "Not/AZone", true},
	}
	for _, c := range cases {
		if got := openNow(c.a, c.tz, noon); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

func TestStartPointAndCard(t *testing.T) {
	stops := `"stops":[{"id":"a","location":{"lat":1,"lng":2}},{"id":"b","location":{"lat":3,"lng":4}}]`
	cases := map[string]latLng{
		`{"start":{"location":{"lat":9,"lng":8}},` + stops + `}`: {9, 8},
		`{"route":{"first_stop_id":"b"},` + stops + `}`:          {3, 4},
		`{` + stops + `}`: {1, 2},
		`{"stops":[]}`:    {},
	}
	for doc, want := range cases {
		if got := startPoint([]byte(doc)); got != want {
			t.Errorf("startPoint(%s) = %v, want %v", doc, got, want)
		}
	}

	doc, _ := json.Marshal(map[string]any{
		"map":   map[string]any{"kind": "tour", "title": map[string]string{"fr-FR": "", "de-DE": "Tour"}, "default_locale": "en-US", "city": "NYC"},
		"route": map[string]any{"mode": "nonlinear"},
		"rules": map[string]any{"team": map[string]any{"max_size": 4}},
		"stops": []any{map[string]any{"id": "a"}},
	})
	c, err := card("m", 2, doc, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if c.Title != "Tour" || c.Summary != "" || c.StopCount != 1 || c.Team == nil || c.Team.MaxSize != 4 ||
		!c.Team.AllowSolo || c.Team.CheckinRule != "all_active_members" || !c.OpenNow || c.CoverStorageKey != "" {
		t.Errorf("card: %+v %+v", c, c.Team)
	}
	if _, err := card("m", 1, []byte(`{`), nil, time.Now()); err == nil {
		t.Error("bad document: no error")
	}
}
