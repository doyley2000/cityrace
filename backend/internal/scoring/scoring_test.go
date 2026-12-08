package scoring

import "testing"

func TestRawAndAdjusted(t *testing.T) {
	cases := []struct {
		ms                  int64
		penalty, bonus, raw int
		adjusted            int
	}{
		{745_999, 0, 0, 745, 745},
		{331_000, 325, 0, 331, 656},
		{512_345, 30, 240, 512, 302},
		{120_000, 0, 3600, 120, 0},
	}
	for _, c := range cases {
		raw := RawSeconds(c.ms)
		if raw != c.raw || Adjusted(raw, c.penalty, c.bonus) != c.adjusted {
			t.Errorf("%+v: raw %d adjusted %d", c, raw, Adjusted(raw, c.penalty, c.bonus))
		}
	}
}

func TestLess(t *testing.T) {
	fast := Result{AdjustedSeconds: 100, PenaltySeconds: 50, FinishedAtUnix: 9}
	slow := Result{AdjustedSeconds: 101, PenaltySeconds: 0, FinishedAtUnix: 1}
	clean := Result{AdjustedSeconds: 100, PenaltySeconds: 0, FinishedAtUnix: 20}
	later := Result{AdjustedSeconds: 100, PenaltySeconds: 50, FinishedAtUnix: 10}
	cases := []struct {
		name string
		a, b Result
		tie  string
		want bool
	}{
		{"lower adjusted wins", fast, slow, "", true},
		{"higher adjusted loses", slow, fast, "", false},
		{"tie: fewer penalties", clean, fast, "fewest_penalties", true},
		{"tie: more penalties", fast, clean, "", false},
		{"tie on penalties: earlier finish", fast, later, "fewest_penalties", true},
		{"earliest_finish ignores penalties", fast, clean, "earliest_finish", true},
		{"earliest_finish, later", clean, fast, "earliest_finish", false},
	}
	for _, c := range cases {
		if got := Less(c.a, c.b, c.tie); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}
