package server

import (
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/doyley2000/cityrace/backend/internal/auth"
	"github.com/doyley2000/cityrace/backend/internal/platform/httpx"
)

// RateLimits are the limits on the endpoints CLAUDE.md §9 names: sign-in,
// token refresh, sync and realtime tickets. A zero Rate switches that limit off.
type RateLimits struct {
	SignInPerIP   httpx.Rate // POST /v1/auth/{apple,google,dev}
	RefreshPerIP  httpx.Rate // POST /v1/auth/refresh
	SyncPerIP     httpx.Rate // POST /v1/races/{raceId}/sync
	SyncPerUser   httpx.Rate
	TicketPerIP   httpx.Rate // POST /v1/realtime/tickets
	TicketPerUser httpx.Rate
}

// DefaultRateLimits are far above what an app does in normal play (a sync
// every few seconds, a ticket per reconnect) and low enough to stop a loop.
// Per-address limits are loose because racers on one mobile carrier or one
// Wi-Fi share an address.
func DefaultRateLimits() *RateLimits {
	return &RateLimits{
		SignInPerIP:   httpx.Rate{Burst: 30, Per: time.Minute},
		RefreshPerIP:  httpx.Rate{Burst: 120, Per: time.Minute},
		SyncPerIP:     httpx.Rate{Burst: 600, Per: time.Minute},
		SyncPerUser:   httpx.Rate{Burst: 60, Per: time.Minute},
		TicketPerIP:   httpx.Rate{Burst: 200, Per: time.Minute},
		TicketPerUser: httpx.Rate{Burst: 20, Per: time.Minute},
	}
}

// limitsFor returns the limiter key prefix and the limits of a request, or
// ok false when the request is not rate-limited.
func (l *RateLimits) limitsFor(r *http.Request) (name string, perIP, perUser httpx.Rate, ok bool) {
	if r.Method != http.MethodPost {
		return "", httpx.Rate{}, httpx.Rate{}, false
	}
	p := r.URL.Path
	switch {
	case p == "/v1/auth/apple", p == "/v1/auth/google", p == "/v1/auth/dev":
		return "signin", l.SignInPerIP, httpx.Rate{}, true
	case p == "/v1/auth/refresh":
		return "refresh", l.RefreshPerIP, httpx.Rate{}, true
	case p == "/v1/realtime/tickets":
		return "ticket", l.TicketPerIP, l.TicketPerUser, true
	case strings.HasPrefix(p, "/v1/races/") && strings.HasSuffix(p, "/sync"):
		return "sync", l.SyncPerIP, l.SyncPerUser, true
	}
	return "", httpx.Rate{}, httpx.Rate{}, false
}

// rateLimit answers 429 with Retry-After once a caller exceeds limits. A
// request without a valid token is limited by address only and gets its 401
// from the API as before. ipHeader is the header the hosting proxy puts the
// client address in ("" behind no proxy), see clientIP.
func rateLimit(limits *RateLimits, signer *auth.Signer, ipHeader string, now func() time.Time) func(http.Handler) http.Handler {
	lim := httpx.NewLimiter()
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			name, perIP, perUser, limited := limits.limitsFor(r)
			if !limited {
				next.ServeHTTP(w, r)
				return
			}
			at := now()
			if ok, wait := lim.Allow(name+":ip:"+clientIP(r, ipHeader), perIP, at); !ok {
				tooManyRequests(w, r, wait)
				return
			}
			if user := bearerUser(r, signer); user != "" {
				if ok, wait := lim.Allow(name+":user:"+user, perUser, at); !ok {
					tooManyRequests(w, r, wait)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func tooManyRequests(w http.ResponseWriter, r *http.Request, wait time.Duration) {
	seconds := max(int(math.Ceil(wait.Seconds())), 1)
	w.Header().Set("Retry-After", strconv.Itoa(seconds))
	httpx.WriteProblem(w, r, http.StatusTooManyRequests, "rate_limited",
		"Too many requests. Try again in "+strconv.Itoa(seconds)+" seconds.")
}

// clientIP is the address a request is limited by. Behind a proxy that is the
// header the proxy itself sets (Fly-Client-IP on Fly.io): X-Forwarded-For can
// start with whatever the client sent, so it is not used here. Without the
// header it is the connection's address.
func clientIP(r *http.Request, header string) string {
	if header != "" {
		if ip := strings.TrimSpace(r.Header.Get(header)); ip != "" {
			return ip
		}
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

// bearerUser is the user id of a valid access token, or "".
func bearerUser(r *http.Request, signer *auth.Signer) string {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || signer == nil {
		return ""
	}
	c, err := signer.Verify(token)
	if err != nil {
		return ""
	}
	id, err := c.UserID()
	if err != nil {
		return ""
	}
	return id.String()
}
