package server

import (
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/doyley2000/cityrace/backend/internal/platform/httpx"
)

// expectLimited checks a 429 problem with a usable Retry-After header.
func expectLimited(t *testing.T, what string, code int, p map[string]any, retryAfter string) {
	t.Helper()
	seconds, err := strconv.Atoi(retryAfter)
	if code != 429 || p["code"] != "rate_limited" || err != nil || seconds < 1 {
		t.Errorf("%s: %d %v Retry-After %q, want 429 rate_limited", what, code, p, retryAfter)
	}
}

func TestRateLimits(t *testing.T) {
	once := httpx.Rate{Burst: 1, Per: time.Hour}
	a := newHarnessWith(t, true, func(d *Deps) {
		d.RateLimits = &RateLimits{
			SignInPerIP:   httpx.Rate{Burst: 2, Per: time.Hour},
			RefreshPerIP:  once,
			SyncPerIP:     httpx.Rate{Burst: 3, Per: time.Hour},
			SyncPerUser:   once,
			TicketPerUser: once,
		}
	})
	const noRace = "0193a1c2-0000-7000-8000-000000000000"
	device := newID()

	// Sign-in: two per address, whichever provider; another address is not affected.
	eve, bob := a.signIn("eve@example.com"), a.signIn("bob@example.com")
	code, p, h := a.doH("POST", "/v1/auth/google", "", `{"id_token":"good:001","nonce":"n"}`, nil)
	expectLimited(t, "third sign-in", code, p, h.Get("Retry-After"))
	other := map[string]string{"X-Forwarded-For": "203.0.113.9"}
	if code, p, _ := a.doH("POST", "/v1/auth/dev", "", `{"email":"dan@example.com"}`, other); code != 200 {
		t.Errorf("sign-in from another address: %d %v", code, p)
	}
	// Other endpoints are not limited by the sign-in bucket.
	if code, _ := a.do("GET", "/v1/me", eve, ""); code != 200 {
		t.Errorf("profile after the sign-in limit: %d", code)
	}

	// Refresh has its own bucket per address.
	if code, _ := a.do("POST", "/v1/auth/refresh", "", `{"refresh_token":"unknown"}`); code != 401 {
		t.Errorf("first refresh: %d, want the API's own 401", code)
	}
	code, p, h = a.doH("POST", "/v1/auth/refresh", "", `{"refresh_token":"unknown"}`, nil)
	expectLimited(t, "second refresh", code, p, h.Get("Retry-After"))

	// Sync: one per user here; the limit follows the user, not the race or address.
	if code, p := a.syncBatch(eve, noRace, device, nil); code != 404 {
		t.Errorf("first sync: %d %v", code, p)
	}
	code, p, h = a.doH("POST", "/v1/races/"+noRace+"/sync", eve, `{}`, other)
	expectLimited(t, "second sync by the same user", code, p, h.Get("Retry-After"))
	if code, p := a.syncBatch(bob, noRace, device, nil); code != 404 {
		t.Errorf("first sync by another user: %d %v", code, p)
	}
	// No token: limited by address only (the third from this address), then refused as before.
	if code, _ := a.syncBatch("", noRace, device, nil); code != 401 {
		t.Errorf("sync without a token: %d", code)
	}
	code, p, h = a.doH("POST", "/v1/races/"+noRace+"/sync", "not-a-token", `{}`, nil)
	expectLimited(t, "fourth sync from one address", code, p, h.Get("Retry-After"))

	// Tickets: per user, with no address limit configured.
	ticket := `{"race_id":"` + noRace + `"}`
	if code, p := a.do("POST", "/v1/realtime/tickets", eve, ticket); code != 404 {
		t.Errorf("first ticket: %d %v", code, p)
	}
	code, p, h = a.doH("POST", "/v1/realtime/tickets", eve, ticket, nil)
	expectLimited(t, "second ticket", code, p, h.Get("Retry-After"))
	if code, p := a.do("POST", "/v1/realtime/tickets", bob, ticket); code != 404 {
		t.Errorf("first ticket by another user: %d %v", code, p)
	}
}

func TestRateLimitsOffByDefault(t *testing.T) {
	a := newAuthHarness(t, true)
	for i := range 40 {
		if code, p := a.do("POST", "/v1/auth/dev", "", `{"email":"eve@example.com"}`); code != 200 {
			t.Fatalf("sign-in %d without limits: %d %v", i, code, p)
		}
	}
}

func TestClientIP(t *testing.T) {
	tests := []struct {
		name, remote, header, value, want string
	}{
		{"connection address", "192.0.2.1:1234", "", "", "192.0.2.1"},
		{"IPv6 connection address", "[2001:db8::1]:443", "", "", "2001:db8::1"},
		{"address without a port", "192.0.2.1", "", "", "192.0.2.1"},
		{"proxy header wins", "172.16.0.2:80", "Fly-Client-IP", " 203.0.113.9 ", "203.0.113.9"},
		{"proxy header missing", "172.16.0.2:80", "Fly-Client-IP", "", "172.16.0.2"},
		{"header ignored unless configured", "192.0.2.1:1234", "", "203.0.113.9", "192.0.2.1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequestWithContext(t.Context(), "POST", "/v1/auth/dev", nil)
			r.RemoteAddr = tt.remote
			if tt.value != "" {
				r.Header.Set("Fly-Client-IP", tt.value)
			}
			if got := clientIP(r, tt.header); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
