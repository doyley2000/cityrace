package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/doyley2000/cityrace/backend/internal/contracttest"
)

type fakePinger struct{ err error }

func (f fakePinger) Ping(context.Context) error { return f.err }

func newTestServer(t *testing.T, pingErr error) http.Handler {
	t.Helper()
	h, err := New(Deps{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), DB: fakePinger{pingErr}, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestHealth(t *testing.T) {
	tests := []struct {
		name       string
		pingErr    error
		wantStatus int
		wantType   string
		wantKey    string
	}{
		{"healthy", nil, http.StatusOK, "application/json", "status"},
		{"db down", errors.New("boom"), http.StatusServiceUnavailable, "application/problem+json", "code"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/healthz", nil)
			newTestServer(t, tt.pingErr).ServeHTTP(rec, req)
			contracttest.AssertResponse(t, req, rec)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, tt.wantType) {
				t.Errorf("content-type = %q, want %q", ct, tt.wantType)
			}
			var body map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if _, ok := body[tt.wantKey]; !ok {
				t.Errorf("body missing %q: %v", tt.wantKey, body)
			}
		})
	}
}

// Every non-contract response must still be problem+json with a stable code.
func TestFallbackResponsesAreProblems(t *testing.T) {
	tests := []struct {
		name, method, path, auth string
		wantStatus               int
		wantCode                 string
	}{
		{"unknown route", http.MethodGet, "/v1/nope", "", http.StatusNotFound, "not_found"},
		{"wrong method", http.MethodDelete, "/healthz", "", http.StatusMethodNotAllowed, "method_not_allowed"},
		{"secured op without token", http.MethodGet, "/v1/me", "", http.StatusUnauthorized, "unauthorized"},
		{"auth not built yet", http.MethodGet, "/v1/me", "Bearer x", http.StatusUnauthorized, "unauthorized"},
		{"unimplemented public op", http.MethodPost, "/v1/auth/refresh", "", http.StatusNotImplemented, "not_implemented"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var body io.Reader
			if tt.method == http.MethodPost {
				body = strings.NewReader(`{"refresh_token":"abc"}`)
			}
			req := httptest.NewRequestWithContext(t.Context(), tt.method, tt.path, body)
			if body != nil {
				req.Header.Set("Content-Type", "application/json")
			}
			if tt.auth != "" {
				req.Header.Set("Authorization", tt.auth)
			}
			rec := httptest.NewRecorder()
			newTestServer(t, nil).ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body %s)", rec.Code, tt.wantStatus, rec.Body)
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
				t.Errorf("content-type = %q", ct)
			}
			var p struct{ Code string }
			_ = json.Unmarshal(rec.Body.Bytes(), &p)
			if p.Code != tt.wantCode {
				t.Errorf("code = %q, want %q", p.Code, tt.wantCode)
			}
		})
	}
}
