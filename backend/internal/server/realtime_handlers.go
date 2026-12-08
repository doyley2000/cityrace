package server

import (
	"context"
	"net/url"

	"github.com/google/uuid"

	"github.com/doyley2000/cityrace/backend/internal/api/gen"
)

// Realtime tickets. The socket itself is served by internal/realtime, outside
// the generated router (see New).

// realtimeURL turns the public base URL into the WebSocket URL for a ticket.
func realtimeURL(base, ticket string) url.URL {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		u = &url.URL{Scheme: "http", Host: "localhost:8080"}
	}
	out := url.URL{Scheme: "wss", Host: u.Host, Path: "/v1/realtime", RawQuery: url.Values{"ticket": {ticket}}.Encode()}
	if u.Scheme == "http" {
		out.Scheme = "ws"
	}
	return out
}

func (h *Handler) CreateRealtimeTicket(ctx context.Context, req *gen.CreateRealtimeTicketReq) (gen.CreateRealtimeTicketRes, error) {
	if h.deps.Realtime == nil {
		return h.UnimplementedHandler.CreateRealtimeTicket(ctx, req)
	}
	user, _ := callerID(ctx)
	ticket, expires, err := h.deps.Realtime.Ticket(ctx, user, uuid.UUID(req.RaceID))
	if res, ok := createRealtimeTicketProblem(ctx, err); ok {
		return res, nil
	} else if err != nil {
		return nil, err
	}
	return &gen.CreateRealtimeTicketCreated{Ticket: ticket, URL: realtimeURL(h.deps.PublicURL, ticket), ExpiresAt: expires.UTC()}, nil
}
