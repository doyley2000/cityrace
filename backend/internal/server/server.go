// Package server assembles the HTTP router. Domain packages register their
// routes here as their milestones land (B2 auth, B3 maps, ...).
package server

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/doyley2000/cityrace/backend/internal/platform/httpx"
)

// Pinger is satisfied by *pgxpool.Pool; kept as an interface so handlers test without a DB.
type Pinger interface {
	Ping(ctx context.Context) error
}

type Deps struct {
	Log     *slog.Logger
	DB      Pinger
	Version string
}

// New returns the root router (a chi.Router so tests can walk its routes).
func New(d Deps) chi.Router {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(httpx.RequestLogger(d.Log))
	r.Use(httpx.Recoverer(d.Log))
	r.NotFound(httpx.NotFound)
	r.MethodNotAllowed(httpx.MethodNotAllowed)

	r.Get("/healthz", health(d))
	return r
}

// healthResponse mirrors api.yaml operation getHealth (200 body).
type healthResponse struct {
	Status  string            `json:"status"`
	Version string            `json:"version,omitempty"`
	Checks  map[string]string `json:"checks"`
}

func health(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		if err := d.DB.Ping(ctx); err != nil {
			d.Log.WarnContext(ctx, "health: database ping failed", "err", err)
			httpx.WriteProblem(w, r, http.StatusServiceUnavailable, "dependency_down", "database unreachable")
			return
		}
		httpx.WriteJSON(w, r, http.StatusOK, healthResponse{
			Status:  "ok",
			Version: d.Version,
			Checks:  map[string]string{"database": "ok"},
		})
	}
}
