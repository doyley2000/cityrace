package server

import (
	"context"
	"time"

	"github.com/go-chi/chi/v5/middleware"

	"github.com/doyley2000/cityrace/backend/internal/api/gen"
)

// Handler implements gen.Handler. Operations not yet built fall through to
// gen.UnimplementedHandler and return 501 problem+json.
type Handler struct {
	gen.UnimplementedHandler
	deps Deps
}

var _ gen.Handler = (*Handler)(nil)

// GetHealth implements GET /healthz.
func (h *Handler) GetHealth(ctx context.Context) (gen.GetHealthRes, error) {
	pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	if err := h.deps.DB.Ping(pingCtx); err != nil {
		h.deps.Log.WarnContext(ctx, "health: database ping failed", "err", err)
		return &gen.Problem{
			Type:      "about:blank",
			Title:     "Service Unavailable",
			Status:    503,
			Code:      "dependency_down",
			Detail:    gen.NewOptString("database unreachable"),
			RequestID: gen.NewOptString(middleware.GetReqID(ctx)),
		}, nil
	}
	return &gen.GetHealthOK{
		Status:  gen.GetHealthOKStatusOk,
		Version: gen.NewOptString(h.deps.Version),
		Checks:  gen.NewOptGetHealthOKChecks(gen.GetHealthOKChecks{"database": gen.GetHealthOKChecksItemOk}),
	}, nil
}
