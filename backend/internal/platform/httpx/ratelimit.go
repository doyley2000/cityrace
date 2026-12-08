package httpx

import (
	"sync"
	"time"
)

// Rate allows Burst requests at once and refills them evenly over Per.
// The zero Rate allows everything.
type Rate struct {
	Burst int
	Per   time.Duration
}

// Limiter is an in-memory rate limiter for one API process. It keeps one
// timestamp per key (the generic cell rate algorithm), so a key costs a map
// entry until its bucket is full again.
type Limiter struct {
	mu        sync.Mutex
	next      map[string]time.Time // when the key's bucket is full again
	lastSweep time.Time
}

// sweepEvery is how often Allow drops keys whose bucket has refilled.
const sweepEvery = time.Minute

func NewLimiter() *Limiter {
	return &Limiter{next: map[string]time.Time{}}
}

// Allow takes one request from key's bucket at time now. When the bucket is
// empty it reports how long until the next request fits.
func (l *Limiter) Allow(key string, r Rate, now time.Time) (bool, time.Duration) {
	if r.Burst <= 0 || r.Per <= 0 {
		return true, 0
	}
	interval := r.Per / time.Duration(r.Burst)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sweep(now)
	full := l.next[key]
	if full.Before(now) {
		full = now
	}
	if wait := full.Sub(now) - (r.Per - interval); wait > 0 {
		return false, wait
	}
	l.next[key] = full.Add(interval)
	return true, 0
}

// Len is the number of keys held, for tests.
func (l *Limiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.next)
}

func (l *Limiter) sweep(now time.Time) {
	if now.Sub(l.lastSweep) < sweepEvery {
		return
	}
	l.lastSweep = now
	for k, full := range l.next {
		if !full.After(now) {
			delete(l.next, k)
		}
	}
}
