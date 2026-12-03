package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/doyley2000/cityrace/backend/internal/contracttest"
)

type fakePinger struct{ err error }

func (f fakePinger) Ping(context.Context) error { return f.err }

func TestHealth(t *testing.T) {
	tests := []struct {
		name        string
		pingErr     error
		wantStatus  int
		wantType    string
		wantCodeKey string
	}{
		{"healthy", nil, http.StatusOK, "application/json", "status"},
		{"db down", errors.New("boom"), http.StatusServiceUnavailable, "application/problem+json", "code"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := New(Deps{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), DB: fakePinger{tt.pingErr}, Version: "test"})
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
			h.ServeHTTP(rec, req)
			contracttest.AssertResponse(t, req, rec)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if ct := rec.Header().Get("Content-Type"); ct != tt.wantType {
				t.Errorf("content-type = %q, want %q", ct, tt.wantType)
			}
			var body map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if _, ok := body[tt.wantCodeKey]; !ok {
				t.Errorf("body missing %q: %v", tt.wantCodeKey, body)
			}
		})
	}
}

func TestUnknownRouteIsProblem(t *testing.T) {
	h := New(Deps{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), DB: fakePinger{}})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/nope", nil))
	if rec.Code != http.StatusNotFound || rec.Header().Get("Content-Type") != "application/problem+json" {
		t.Fatalf("got %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestRoutesAreInContract(t *testing.T) {
	h := New(Deps{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), DB: fakePinger{}})
	contracttest.AssertRoutesInContract(t, h)
}
