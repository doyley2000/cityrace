package leaderboard

import (
	"testing"
	"time"
)

func TestSince(t *testing.T) {
	now := time.Date(2026, 12, 8, 17, 0, 0, 0, time.UTC)
	cases := map[string]time.Time{
		"day":      time.Date(2026, 12, 7, 17, 0, 0, 0, time.UTC),
		"week":     time.Date(2026, 12, 1, 17, 0, 0, 0, time.UTC),
		"month":    time.Date(2026, 11, 8, 17, 0, 0, 0, time.UTC),
		"all_time": {},
		"":         {},
	}
	for period, want := range cases {
		if got := Since(period, now); !got.Equal(want) {
			t.Errorf("%q: got %v, want %v", period, got, want)
		}
	}
}

func TestCursor(t *testing.T) {
	for _, n := range []int{0, 1, 25, 100000} {
		if got := Offset(Cursor(n)); got != n {
			t.Errorf("round trip %d: got %d", n, got)
		}
	}
	for _, bad := range []string{"", "!!!", "bm9wZQ", Cursor(-5)} {
		if got := Offset(bad); got != 0 {
			t.Errorf("%q: got %d, want 0", bad, got)
		}
	}
}

func TestParse(t *testing.T) {
	cases := []struct {
		doc                            string
		enabled, separate, byPenalties bool
	}{
		{`{}`, true, true, true},
		{`{"rules":{"scoring":{"leaderboard":{"enabled":false,"separate_solo_and_team":false,"tie_breaker":"earliest_finish"}}}}`, false, false, false},
		{`{"rules":{"scoring":{"leaderboard":{"enabled":true,"tie_breaker":"fewest_penalties"}}}}`, true, true, true},
	}
	for _, c := range cases {
		e, s, p, err := parse([]byte(c.doc))
		if err != nil || e != c.enabled || s != c.separate || p != c.byPenalties {
			t.Errorf("%s: %v %v %v %v", c.doc, e, s, p, err)
		}
	}
	if _, _, _, err := parse([]byte(`{`)); err == nil {
		t.Error("broken document accepted")
	}
}
