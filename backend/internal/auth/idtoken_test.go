package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/golang-jwt/jwt/v5"
)

// fakeIdP serves a JWKS and signs RS256 ID tokens like Apple/Google do.
type fakeIdP struct {
	key *rsa.PrivateKey
	srv *httptest.Server
}

func newFakeIdP(t *testing.T) *fakeIdP {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeIdP{key: k}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		set := jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &k.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}}
		_ = json.NewEncoder(w).Encode(set)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeIdP) sign(t *testing.T, claims jwt.MapClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	tok.Header["kid"] = "k1"
	s, err := tok.SignedString(f.key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func sha(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

func TestOIDCVerifier(t *testing.T) {
	idp := newFakeIdP(t)
	ctx := context.Background()
	apple := AppleConfig([]string{"app.cityrace.ios"})
	apple.JWKSURL = idp.srv.URL
	google := GoogleConfig([]string{"web-client", "ios-client"})
	google.JWKSURL = idp.srv.URL

	base := func(iss, aud string) jwt.MapClaims {
		return jwt.MapClaims{
			"iss": iss, "aud": aud, "sub": "000123.abc", "email": "racer@example.com",
			"iat": time.Now().Unix(), "exp": time.Now().Add(10 * time.Minute).Unix(),
		}
	}
	with := func(c jwt.MapClaims, k string, v any) jwt.MapClaims { c[k] = v; return c }

	tests := []struct {
		name    string
		cfg     OIDCConfig
		claims  jwt.MapClaims
		nonce   string
		wantErr bool
	}{
		{"apple ok (hashed nonce, string email_verified)", apple,
			with(with(base("https://appleid.apple.com", "app.cityrace.ios"), "nonce", sha("n0nce")), "email_verified", "true"), "n0nce", false},
		{"apple raw nonce in token is rejected", apple,
			with(base("https://appleid.apple.com", "app.cityrace.ios"), "nonce", "n0nce"), "n0nce", true},
		{"apple missing nonce", apple, base("https://appleid.apple.com", "app.cityrace.ios"), "", true},
		{"apple wrong audience", apple,
			with(base("https://appleid.apple.com", "com.evil"), "nonce", sha("n")), "n", true},
		{"apple wrong issuer", apple,
			with(base("https://accounts.google.com", "app.cityrace.ios"), "nonce", sha("n")), "n", true},
		{"apple expired", apple,
			with(with(base("https://appleid.apple.com", "app.cityrace.ios"), "nonce", sha("n")), "exp", time.Now().Add(-time.Minute).Unix()), "n", true},
		{"google ok, second audience, legacy issuer, no nonce", google, base("accounts.google.com", "ios-client"), "", false},
		{"google raw nonce ok", google, with(base("https://accounts.google.com", "web-client"), "nonce", "abc"), "abc", false},
		{"google nonce mismatch", google, with(base("https://accounts.google.com", "web-client"), "nonce", "abc"), "xyz", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := NewOIDCVerifier(ctx, tt.cfg)
			id, err := v.Verify(ctx, idp.sign(t, tt.claims), tt.nonce)
			if tt.wantErr {
				if !errors.Is(err, ErrInvalidIDToken) {
					t.Fatalf("err = %v, want ErrInvalidIDToken", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("verify: %v", err)
			}
			if id.Subject != "000123.abc" || id.Email == nil || *id.Email != "racer@example.com" || id.Provider != tt.cfg.Provider {
				t.Errorf("identity = %+v", id)
			}
		})
	}

	t.Run("token signed by another key", func(t *testing.T) {
		other := newFakeIdP(t)
		v := NewOIDCVerifier(ctx, google)
		_, err := v.Verify(ctx, other.sign(t, base("https://accounts.google.com", "web-client")), "")
		if !errors.Is(err, ErrInvalidIDToken) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("provider not configured", func(t *testing.T) {
		v := NewOIDCVerifier(ctx, GoogleConfig(nil))
		if _, err := v.Verify(ctx, "x", ""); !errors.Is(err, ErrInvalidIDToken) {
			t.Fatalf("err = %v", err)
		}
	})
}
