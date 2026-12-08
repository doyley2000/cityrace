package server

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/doyley2000/cityrace/backend/internal/assets"
	"github.com/doyley2000/cityrace/backend/internal/auth"
	"github.com/doyley2000/cityrace/backend/internal/bundles"
	"github.com/doyley2000/cityrace/backend/internal/contracttest"
	"github.com/doyley2000/cityrace/backend/internal/leaderboard"
	"github.com/doyley2000/cityrace/backend/internal/mapdef"
	"github.com/doyley2000/cityrace/backend/internal/maps"
	"github.com/doyley2000/cityrace/backend/internal/media"
	"github.com/doyley2000/cityrace/backend/internal/platform/db/dbtest"
	"github.com/doyley2000/cityrace/backend/internal/platform/s3/s3test"
	"github.com/doyley2000/cityrace/backend/internal/races"
	"github.com/doyley2000/cityrace/backend/internal/realtime"
	racesync "github.com/doyley2000/cityrace/backend/internal/sync"
	"github.com/doyley2000/cityrace/backend/internal/teams"
)

// fakeVerifier accepts the token "good:<subject>" and rejects everything else.
type fakeVerifier struct{ provider string }

func (f fakeVerifier) Verify(_ context.Context, tok, _ string) (auth.Identity, error) {
	sub, ok := strings.CutPrefix(tok, "good:")
	if !ok {
		return auth.Identity{}, auth.ErrInvalidIDToken
	}
	email := sub + "@privaterelay.appleid.com"
	return auth.Identity{Provider: f.provider, Subject: sub, Email: &email}, nil
}

type authHarness struct {
	t      *testing.T
	h      http.Handler
	assets *assets.Service
	races  *races.Service
	sync   *racesync.Service
	boards *leaderboard.Service
	hub    *realtime.Hub
	media  *media.Service
	pool   *pgxpool.Pool
}

func newAuthHarness(t *testing.T, devLogin bool) *authHarness {
	return newHarnessWith(t, devLogin, nil)
}

// newHarnessWith is newAuthHarness with a last change to the server's Deps.
func newHarnessWith(t *testing.T, devLogin bool, alter func(*Deps)) *authHarness {
	pool := dbtest.Pool(t)
	bucket := s3test.Require(t)
	as := assets.NewService(pool, bucket)
	rs, ss, ls := races.NewService(pool), racesync.NewService(pool), leaderboard.NewService(pool)
	hub := realtime.NewHub(rs, ss)
	ms := media.NewService(pool, bucket, rs)
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	v, err := mapdef.New()
	if err != nil {
		t.Fatal(err)
	}
	deps := Deps{
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), DB: pool, Version: "test",
		Auth:  auth.NewService(pool, auth.NewSigner(key, "cityrace-test")),
		Apple: fakeVerifier{auth.ProviderApple}, Google: fakeVerifier{auth.ProviderGoogle},
		DevLogin: devLogin,
		Maps:     maps.NewService(pool, v, as),
		Assets:   as,
		Bundles:  bundles.NewService(pool, as.Bucket()),
		Teams:    teams.NewService(pool),
		Races:    rs,
		Sync:     ss,

		Leaderboard: ls,
		Realtime:    hub,
		Media:       ms,
		PublicURL:   "https://api.test",
	}
	if alter != nil {
		alter(&deps)
	}
	h, err := New(deps)
	if err != nil {
		t.Fatal(err)
	}
	return &authHarness{t: t, h: h, assets: as, races: rs, sync: ss, boards: ls, hub: hub, media: ms, pool: pool}
}

// do sends a request, checks it against the contract and decodes the JSON body.
func (a *authHarness) do(method, path, token, body string) (int, map[string]any) {
	a.t.Helper()
	code, out, _ := a.doH(method, path, token, body, nil)
	return code, out
}

// doH is do with extra request headers, also returning the response headers.
func (a *authHarness) doH(method, path, token, body string, hdr map[string]string) (int, map[string]any, http.Header) {
	a.t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequestWithContext(a.t.Context(), method, path, r)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, req)
	contracttest.AssertResponse(a.t, req, rec)
	out := map[string]any{}
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			a.t.Fatalf("%s %s: decode %q: %v", method, path, rec.Body, err)
		}
	}
	return rec.Code, out, rec.Header()
}

func str(m map[string]any, k string) string { s, _ := m[k].(string); return s }

func TestAuthLifecycle(t *testing.T) {
	a := newAuthHarness(t, false)

	// First Apple sign-in creates the user with the name Apple sends once.
	code, s1 := a.do("POST", "/v1/auth/apple", "", `{"identity_token":"good:001","nonce":"n","full_name":"Sam Rivera",
		"device":{"device_id":"6f1c2a9e-3b4d-4e5f-8a7b-9c0d1e2f3a4b","platform":"ios"}}`)
	if code != 200 || s1["is_new_user"] != true {
		t.Fatalf("apple sign-in: %d %v", code, s1)
	}
	user := s1["user"].(map[string]any)
	if user["display_name"] != "Sam Rivera" || user["providers"].([]any)[0] != "apple" {
		t.Errorf("user = %v", user)
	}

	// Second sign-in with the same Apple subject returns the same user, not new.
	_, s2 := a.do("POST", "/v1/auth/apple", "", `{"identity_token":"good:001","nonce":"n"}`)
	if s2["is_new_user"] != false || s2["user"].(map[string]any)["id"] != user["id"] {
		t.Errorf("repeat sign-in = %v", s2)
	}

	// Bad identity token -> 401 problem.
	if code, p := a.do("POST", "/v1/auth/apple", "", `{"identity_token":"forged","nonce":"n"}`); code != 401 || p["code"] != "invalid_token" {
		t.Errorf("forged token: %d %v", code, p)
	}

	access := str(s1, "access_token")
	if code, me := a.do("GET", "/v1/me", access, ""); code != 200 || me["id"] != user["id"] {
		t.Fatalf("GET /me: %d %v", code, me)
	}
	if code, _ := a.do("GET", "/v1/me", "not-a-token", ""); code != 401 {
		t.Errorf("bad bearer: %d", code)
	}

	code, me := a.do("PATCH", "/v1/me", access, `{"display_name":"Sammy","avatar_color":"#E4572E"}`)
	if code != 200 || me["display_name"] != "Sammy" || me["avatar_color"] != "#E4572E" {
		t.Errorf("PATCH /me: %d %v", code, me)
	}
	if code, _ := a.do("PATCH", "/v1/me", access, `{"avatar_color":"red"}`); code != 400 {
		t.Errorf("invalid colour accepted: %d", code)
	}

	// Refresh rotation: r1 -> r2 works once; reusing r1 revokes the family, so r2 dies too.
	r1 := str(s1, "refresh_token")
	code, s3 := a.do("POST", "/v1/auth/refresh", "", `{"refresh_token":"`+r1+`"}`)
	if code != 200 {
		t.Fatalf("refresh: %d %v", code, s3)
	}
	r2 := str(s3, "refresh_token")
	if code, p := a.do("POST", "/v1/auth/refresh", "", `{"refresh_token":"`+r1+`"}`); code != 401 || p["code"] != "invalid_refresh_token" {
		t.Errorf("reuse of r1: %d %v", code, p)
	}
	if code, _ := a.do("POST", "/v1/auth/refresh", "", `{"refresh_token":"`+r2+`"}`); code != 401 {
		t.Errorf("r2 should be revoked after reuse detection, got %d", code)
	}

	// The second sign-in's family is independent; logout revokes it.
	r4 := str(s2, "refresh_token")
	if code, _ := a.do("POST", "/v1/auth/logout", str(s2, "access_token"), `{"refresh_token":"`+r4+`"}`); code != 204 {
		t.Errorf("logout: %d", code)
	}
	if code, _ := a.do("POST", "/v1/auth/refresh", "", `{"refresh_token":"`+r4+`"}`); code != 401 {
		t.Errorf("refresh after logout: %d", code)
	}

	// Account deletion: 202, then /me is gone and the Apple subject signs up fresh.
	_, s5 := a.do("POST", "/v1/auth/google", "", `{"id_token":"good:g-77"}`)
	if code, _ := a.do("DELETE", "/v1/me", access, ""); code != 202 {
		t.Fatalf("DELETE /me: %d", code)
	}
	if code, p := a.do("GET", "/v1/me", access, ""); code != 401 || p["code"] != "user_not_found" {
		t.Errorf("/me after delete: %d %v", code, p)
	}
	_, s6 := a.do("POST", "/v1/auth/apple", "", `{"identity_token":"good:001","nonce":"n"}`)
	if s6["is_new_user"] != true || s6["user"].(map[string]any)["id"] == user["id"] {
		t.Errorf("sign-in after delete should create a new account: %v", s6)
	}
	if s5["user"].(map[string]any)["providers"].([]any)[0] != "google" {
		t.Errorf("google user: %v", s5)
	}
}

func TestDevLogin(t *testing.T) {
	off := newAuthHarness(t, false)
	if code, p := off.do("POST", "/v1/auth/dev", "", `{"email":"dev@example.com"}`); code != 404 || p["code"] != "not_found" {
		t.Fatalf("dev login when disabled: %d %v", code, p)
	}

	on := newAuthHarness(t, true)
	code, s := on.do("POST", "/v1/auth/dev", "", `{"email":"editor@example.com","roles":["editor"]}`)
	if code != 200 {
		t.Fatalf("dev login: %d %v", code, s)
	}
	u := s["user"].(map[string]any)
	if roles := u["roles"].([]any); len(roles) != 2 || roles[1] != "editor" {
		t.Errorf("roles = %v", roles)
	}
	if len(u["providers"].([]any)) != 0 || u["display_name"] != "editor" {
		t.Errorf("dev user = %v", u)
	}
}
