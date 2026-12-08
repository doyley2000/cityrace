// Package server assembles the HTTP stack: chi middleware in front of the
// ogen-generated router (internal/api/gen). Domain handlers are added to
// Handler as their milestones land (B2 auth, B3 maps, ...).
package server

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/ogen-go/ogen/ogenerrors"

	"github.com/doyley2000/cityrace/backend/internal/api/gen"
	"github.com/doyley2000/cityrace/backend/internal/assets"
	"github.com/doyley2000/cityrace/backend/internal/auth"
	"github.com/doyley2000/cityrace/backend/internal/bundles"
	"github.com/doyley2000/cityrace/backend/internal/leaderboard"
	"github.com/doyley2000/cityrace/backend/internal/maps"
	"github.com/doyley2000/cityrace/backend/internal/media"
	"github.com/doyley2000/cityrace/backend/internal/platform/httpx"
	"github.com/doyley2000/cityrace/backend/internal/races"
	"github.com/doyley2000/cityrace/backend/internal/realtime"
	racesync "github.com/doyley2000/cityrace/backend/internal/sync"
	"github.com/doyley2000/cityrace/backend/internal/teams"
)

// Pinger is satisfied by *pgxpool.Pool; kept as an interface so handlers test without a DB.
type Pinger interface {
	Ping(ctx context.Context) error
}

type Deps struct {
	Log     *slog.Logger
	DB      Pinger
	Version string

	Auth     *auth.Service        // nil in tests that only exercise health/fallbacks
	Apple    auth.IDTokenVerifier // Sign in with Apple
	Google   auth.IDTokenVerifier // Google Sign-In
	DevLogin bool                 // POST /v1/auth/dev enabled (local only)

	Maps    *maps.Service     // admin map authoring (B3)
	Assets  *assets.Service   // admin asset uploads (B3)
	Bundles *bundles.Service  // offline race bundles (B3)
	Teams   *teams.Service    // team lobbies (B4)
	Races   *races.Service    // race lifecycle (B4)
	Sync    *racesync.Service // offline outbox ingest (B5)

	Leaderboard *leaderboard.Service // rankings and results (B7)
	Media       *media.Service       // race photo uploads (B6)
	Realtime    *realtime.Hub        // live pins and team notifications (B8); nil disables
	PublicURL   string               // base URL clients use, for the realtime ticket URL
	WebAdmin    fs.FS                // built Web Admin served on every non-API path (B9); nil disables
	RateLimits  *RateLimits          // limits on sign-in, sync and tickets (CLAUDE.md §9); nil disables
	// ClientIPHeader is the header the hosting proxy sets to the client address
	// (Fly-Client-IP); rate limits use it. Empty uses the connection's address.
	ClientIPHeader string
}

// maxBodyBytes caps a request body after decompression. The largest request is
// a full sync batch (500 events, 2000 breadcrumbs, 2000 motion segments).
const maxBodyBytes = 4 << 20

// New returns the root HTTP handler.
func New(d Deps) (http.Handler, error) {
	var signer *auth.Signer
	if d.Auth != nil {
		signer = d.Auth.Signer()
	}
	// Paths the API does not know are the Web Admin's when it is bundled, so both
	// share one origin and the admin needs no CORS.
	notFound := httpx.NotFound
	if d.WebAdmin != nil {
		notFound = httpx.SPA(d.WebAdmin).ServeHTTP
	}
	api, err := gen.NewServer(&Handler{deps: d}, bearerAuth{signer: signer},
		gen.WithNotFound(notFound),
		gen.WithMethodNotAllowed(func(w http.ResponseWriter, r *http.Request, _ string) {
			httpx.MethodNotAllowed(w, r)
		}),
		gen.WithErrorHandler(errorHandler(d.Log)),
	)
	if err != nil {
		return nil, fmt.Errorf("build api server: %w", err)
	}

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(httpx.RequestLogger(d.Log))
	r.Use(httpx.Recoverer(d.Log))
	if d.RateLimits != nil {
		r.Use(rateLimit(d.RateLimits, signer, d.ClientIPHeader, time.Now))
	}
	r.Use(httpx.Gunzip(maxBodyBytes))
	if d.Realtime != nil {
		// The WebSocket upgrade needs the raw connection, so it bypasses the generated router.
		r.Method(http.MethodGet, "/v1/realtime", d.Realtime)
	}
	r.Mount("/", api)
	return r, nil
}

// errorHandler renders ogen's decode/validation/security errors as RFC 9457 problems.
func errorHandler(log *slog.Logger) gen.ErrorHandler {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, err error) {
		status := ogenerrors.ErrorCode(err)
		code := "bad_request"
		var secErr *ogenerrors.SecurityError
		switch {
		case errors.As(err, &secErr):
			status, code = http.StatusUnauthorized, "unauthorized"
		case status == http.StatusNotImplemented:
			code = "not_implemented"
		case status == http.StatusUnsupportedMediaType:
			code = "unsupported_media_type"
		case status >= 500:
			code = "internal"
			log.ErrorContext(ctx, "handler error", "err", err, "request_id", middleware.GetReqID(ctx))
		}
		detail := ""
		if status < 500 && status != http.StatusUnauthorized {
			detail = err.Error() // decode/validation messages are safe and help client devs
		}
		httpx.WriteProblem(w, r, status, code, detail)
	}
}
