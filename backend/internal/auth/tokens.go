// Package auth implements sign-in (Apple, Google, local dev), CityRace access
// JWTs, rotating refresh tokens and the account lifecycle (CLAUDE.md §9).
package auth

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const (
	AccessTokenTTL  = 15 * time.Minute
	RefreshTokenTTL = 60 * 24 * time.Hour
)

// Roles from the contract's User.roles enum.
const (
	RolePlayer = "player"
	RoleEditor = "editor"
	RoleAdmin  = "admin"
)

// Claims are the access token claims documented on api.yaml's bearerAuth scheme.
type Claims struct {
	Roles []string `json:"roles"`
	jwt.RegisteredClaims
}

// UserID parses the subject.
func (c Claims) UserID() (uuid.UUID, error) { return uuid.Parse(c.Subject) }

// HasRole reports whether the token carries role.
func (c Claims) HasRole(role string) bool { return slices.Contains(c.Roles, role) }

// Signer issues and verifies Ed25519 (EdDSA) access tokens.
type Signer struct {
	key    ed25519.PrivateKey
	issuer string
	now    func() time.Time
}

func NewSigner(key ed25519.PrivateKey, issuer string) *Signer {
	return &Signer{key: key, issuer: issuer, now: time.Now}
}

// LoadOrGenerateKey reads a PKCS#8 PEM Ed25519 key. When path is empty and
// allowEphemeral is true (APP_ENV=local), a throwaway key is generated, which
// invalidates tokens on every restart.
func LoadOrGenerateKey(path string, allowEphemeral bool) (ed25519.PrivateKey, bool, error) {
	if path == "" {
		if !allowEphemeral {
			return nil, false, errors.New("JWT_PRIVATE_KEY_FILE is required outside local")
		}
		_, k, err := ed25519.GenerateKey(rand.Reader)
		return k, true, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && allowEphemeral {
			_, k, gerr := ed25519.GenerateKey(rand.Reader)
			return k, true, gerr
		}
		return nil, false, fmt.Errorf("read jwt key: %w", err)
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		return nil, false, errors.New("jwt key: no PEM block")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, false, fmt.Errorf("jwt key: %w", err)
	}
	k, ok := parsed.(ed25519.PrivateKey)
	if !ok {
		return nil, false, errors.New("jwt key: not Ed25519")
	}
	return k, false, nil
}

// Issue returns a signed access token and its expiry.
func (s *Signer) Issue(userID uuid.UUID, roles []string) (string, time.Time, error) {
	now := s.now()
	exp := now.Add(AccessTokenTTL)
	claims := Claims{
		Roles: roles,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    s.issuer,
			Subject:   userID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(exp),
			ID:        uuid.NewString(),
		},
	}
	tok, err := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims).SignedString(s.key)
	return tok, exp, err
}

// Verify parses and validates an access token (signature, alg, iss, exp).
func (s *Signer) Verify(token string) (Claims, error) {
	var c Claims
	_, err := jwt.ParseWithClaims(token, &c, func(*jwt.Token) (any, error) {
		return s.key.Public(), nil
	},
		jwt.WithValidMethods([]string{jwt.SigningMethodEdDSA.Alg()}),
		jwt.WithIssuer(s.issuer),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(s.now),
	)
	if err != nil {
		return Claims{}, err
	}
	return c, nil
}

// newRefreshToken returns an opaque token and the hash stored in the DB.
func newRefreshToken() (token string, hash []byte, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, hashRefresh(token), nil
}

func hashRefresh(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}
