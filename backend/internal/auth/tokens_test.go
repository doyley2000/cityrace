package auth

import (
	"crypto/ed25519"
	"crypto/rand"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func newTestSigner(t *testing.T) *Signer {
	t.Helper()
	_, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return NewSigner(k, "cityrace-test")
}

func TestSignerRoundTrip(t *testing.T) {
	s := newTestSigner(t)
	uid := uuid.Must(uuid.NewV7())
	tok, exp, err := s.Issue(uid, []string{RolePlayer, RoleEditor})
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Until(exp); d < 14*time.Minute || d > 15*time.Minute {
		t.Errorf("expiry in %v, want ~15m", d)
	}
	c, err := s.Verify(tok)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if got, _ := c.UserID(); got != uid || !c.HasRole(RoleEditor) || c.HasRole(RoleAdmin) {
		t.Errorf("claims = %+v", c)
	}
}

func TestSignerRejects(t *testing.T) {
	s := newTestSigner(t)
	uid := uuid.Must(uuid.NewV7())
	good, _, _ := s.Issue(uid, []string{RolePlayer})

	expired := newTestSigner(t)
	expired.key = s.key
	expired.now = func() time.Time { return time.Now().Add(-time.Hour) }
	old, _, _ := expired.Issue(uid, nil)

	other := newTestSigner(t)
	foreign, _, _ := other.Issue(uid, nil)

	wrongIss := NewSigner(s.key, "someone-else")
	wrongIssTok, _, _ := wrongIss.Issue(uid, nil)

	hs, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"sub": uid.String(), "iss": "cityrace-test",
		"exp": time.Now().Add(time.Hour).Unix()}).SignedString([]byte("secret"))

	parts := strings.Split(good, ".")
	tampered := parts[0] + "." + parts[1] + "x." + parts[2]

	for name, tok := range map[string]string{
		"expired": old, "other key": foreign, "wrong issuer": wrongIssTok,
		"HS256 alg": hs, "tampered": tampered, "garbage": "not-a-jwt",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := s.Verify(tok); err == nil {
				t.Fatal("expected rejection")
			}
		})
	}
}

func TestRefreshTokenHash(t *testing.T) {
	tok, hash, err := newRefreshToken()
	if err != nil {
		t.Fatal(err)
	}
	if len(tok) < 40 || string(hashRefresh(tok)) != string(hash) {
		t.Fatalf("token %q hash mismatch", tok)
	}
	tok2, _, _ := newRefreshToken()
	if tok == tok2 {
		t.Fatal("tokens must be random")
	}
}

func TestDefaultDisplayName(t *testing.T) {
	s := func(v string) *string { return &v }
	tests := []struct {
		name, email *string
		want        string
	}{
		{s("  Sam Rivera "), nil, "Sam Rivera"},
		{nil, s("chris@example.com"), "chris"},
		{nil, s("x1y2@privaterelay.appleid.com"), "Racer"},
		{s(""), nil, "Racer"},
		{s(strings.Repeat("é", 50)), nil, strings.Repeat("é", 40)},
	}
	for _, tt := range tests {
		if got := defaultDisplayName(tt.name, tt.email); got != tt.want {
			t.Errorf("defaultDisplayName = %q, want %q", got, tt.want)
		}
	}
}

func TestWithPlayer(t *testing.T) {
	got := withPlayer([]string{"admin", "player", "superuser"})
	if strings.Join(got, ",") != "player,admin" {
		t.Errorf("got %v", got)
	}
}
