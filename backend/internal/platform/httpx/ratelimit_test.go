package httpx

import (
	"testing"
	"time"
)

func TestLimiter(t *testing.T) {
	t0 := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	perMinute := Rate{Burst: 3, Per: time.Minute}
	type step struct {
		key   string
		rate  Rate
		at    time.Duration
		ok    bool
		retry time.Duration
	}
	tests := []struct {
		name  string
		steps []step
	}{
		{"burst then refuse", []step{
			{"a", perMinute, 0, true, 0},
			{"a", perMinute, 0, true, 0},
			{"a", perMinute, 0, true, 0},
			{"a", perMinute, 0, false, 20 * time.Second},
			{"a", perMinute, 5 * time.Second, false, 15 * time.Second},
		}},
		{"refills one request per interval", []step{
			{"a", perMinute, 0, true, 0},
			{"a", perMinute, 0, true, 0},
			{"a", perMinute, 0, true, 0},
			{"a", perMinute, 20 * time.Second, true, 0},
			{"a", perMinute, 20 * time.Second, false, 20 * time.Second},
			{"a", perMinute, 40 * time.Second, true, 0},
		}},
		{"full again after the period", []step{
			{"a", perMinute, 0, true, 0},
			{"a", perMinute, 0, true, 0},
			{"a", perMinute, 0, true, 0},
			{"a", perMinute, time.Minute, true, 0},
			{"a", perMinute, time.Minute, true, 0},
			{"a", perMinute, time.Minute, true, 0},
			{"a", perMinute, time.Minute, false, 20 * time.Second},
		}},
		{"keys do not share a bucket", []step{
			{"a", Rate{Burst: 1, Per: time.Hour}, 0, true, 0},
			{"b", Rate{Burst: 1, Per: time.Hour}, 0, true, 0},
			{"a", Rate{Burst: 1, Per: time.Hour}, 0, false, time.Hour},
			{"b", Rate{Burst: 1, Per: time.Hour}, 30 * time.Minute, false, 30 * time.Minute},
		}},
		{"zero rate allows everything", []step{
			{"a", Rate{}, 0, true, 0},
			{"a", Rate{}, 0, true, 0},
			{"a", Rate{Burst: 5}, 0, true, 0},
			{"a", Rate{Per: time.Second}, 0, true, 0},
		}},
		{"a clock that steps back does not open the gate", []step{
			{"a", Rate{Burst: 1, Per: time.Minute}, time.Minute, true, 0},
			{"a", Rate{Burst: 1, Per: time.Minute}, 0, false, 2 * time.Minute},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := NewLimiter()
			for i, s := range tt.steps {
				ok, retry := l.Allow(s.key, s.rate, t0.Add(s.at))
				if ok != s.ok || retry != s.retry {
					t.Fatalf("step %d: got %v %v, want %v %v", i, ok, retry, s.ok, s.retry)
				}
			}
		})
	}
}

func TestLimiterForgetsIdleKeys(t *testing.T) {
	t0 := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	l := NewLimiter()
	short, long := Rate{Burst: 2, Per: 10 * time.Second}, Rate{Burst: 1, Per: time.Hour}
	l.Allow("short", short, t0)
	l.Allow("long", long, t0)
	l.Allow("unlimited", Rate{}, t0)
	if l.Len() != 2 {
		t.Fatalf("keys held: %d, want 2", l.Len())
	}
	// Within a minute of the last sweep nothing is dropped, even refilled keys.
	l.Allow("other", short, t0.Add(30*time.Second))
	if l.Len() != 3 {
		t.Fatalf("keys held before the sweep: %d, want 3", l.Len())
	}
	// The next sweep drops refilled keys and keeps the one still filling.
	l.Allow("other", short, t0.Add(2*time.Minute))
	if l.Len() != 2 {
		t.Fatalf("keys held after the sweep: %d, want 2 (long, other)", l.Len())
	}
	if ok, _ := l.Allow("long", long, t0.Add(2*time.Minute)); ok {
		t.Fatal("the sweep must not reset a key that is still limited")
	}
}
