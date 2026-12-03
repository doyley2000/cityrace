package auth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"

	"github.com/coreos/go-oidc/v3/oidc"
)

// Provider names match the user_identities.provider check constraint.
const (
	ProviderApple  = "apple"
	ProviderGoogle = "google"
	ProviderDev    = "dev"
)

// ErrInvalidIDToken is returned for any provider token that fails verification.
var ErrInvalidIDToken = errors.New("invalid identity token")

// Identity is a verified external login.
type Identity struct {
	Provider      string
	Subject       string
	Email         *string
	EmailVerified bool
}

// IDTokenVerifier verifies a provider ID token. rawNonce may be empty when the
// client did not use one (Google only; Apple requires it).
type IDTokenVerifier interface {
	Verify(ctx context.Context, idToken, rawNonce string) (Identity, error)
}

// OIDCConfig describes one provider. Audiences lists every accepted client id
// (iOS bundle id, Android/web client ids, Apple Services ID for web).
type OIDCConfig struct {
	Provider  string
	Issuers   []string // Google uses two issuer spellings
	JWKSURL   string
	Audiences []string
	// HashedNonce: Apple puts SHA-256(rawNonce) in the token; Google puts the raw nonce.
	HashedNonce bool
}

func AppleConfig(audiences []string) OIDCConfig {
	return OIDCConfig{
		Provider: ProviderApple, Issuers: []string{"https://appleid.apple.com"},
		JWKSURL: "https://appleid.apple.com/auth/keys", Audiences: audiences, HashedNonce: true,
	}
}

func GoogleConfig(audiences []string) OIDCConfig {
	return OIDCConfig{
		Provider: ProviderGoogle, Issuers: []string{"https://accounts.google.com", "accounts.google.com"},
		JWKSURL: "https://www.googleapis.com/oauth2/v3/certs", Audiences: audiences,
	}
}

type oidcVerifier struct {
	cfg      OIDCConfig
	verifier *oidc.IDTokenVerifier
}

// NewOIDCVerifier builds a verifier backed by the provider's JWKS (cached and
// refreshed by go-oidc on unknown key ids).
func NewOIDCVerifier(ctx context.Context, cfg OIDCConfig) IDTokenVerifier {
	keys := oidc.NewRemoteKeySet(ctx, cfg.JWKSURL)
	v := oidc.NewVerifier(cfg.Issuers[0], keys, &oidc.Config{
		SkipClientIDCheck: true, // checked below against several audiences
		SkipIssuerCheck:   true, // checked below against several issuer spellings
	})
	return &oidcVerifier{cfg: cfg, verifier: v}
}

func (o *oidcVerifier) Verify(ctx context.Context, idToken, rawNonce string) (Identity, error) {
	if len(o.cfg.Audiences) == 0 {
		return Identity{}, fmt.Errorf("%w: %s sign-in is not configured", ErrInvalidIDToken, o.cfg.Provider)
	}
	tok, err := o.verifier.Verify(ctx, idToken) // signature, exp
	if err != nil {
		return Identity{}, fmt.Errorf("%w: %w", ErrInvalidIDToken, err)
	}
	if !slices.Contains(o.cfg.Issuers, tok.Issuer) {
		return Identity{}, fmt.Errorf("%w: issuer %q", ErrInvalidIDToken, tok.Issuer)
	}
	if !slices.ContainsFunc(tok.Audience, func(a string) bool { return slices.Contains(o.cfg.Audiences, a) }) {
		return Identity{}, fmt.Errorf("%w: audience not accepted", ErrInvalidIDToken)
	}

	var c struct {
		Nonce         string `json:"nonce"`
		Email         string `json:"email"`
		EmailVerified any    `json:"email_verified"` // Apple sends "true" as a string
	}
	if err := tok.Claims(&c); err != nil {
		return Identity{}, fmt.Errorf("%w: claims: %w", ErrInvalidIDToken, err)
	}
	if err := checkNonce(c.Nonce, rawNonce, o.cfg.HashedNonce); err != nil {
		return Identity{}, err
	}

	id := Identity{Provider: o.cfg.Provider, Subject: tok.Subject}
	if c.Email != "" {
		id.Email = &c.Email
	}
	switch v := c.EmailVerified.(type) {
	case bool:
		id.EmailVerified = v
	case string:
		id.EmailVerified = v == "true"
	}
	return id, nil
}

func checkNonce(claim, raw string, hashed bool) error {
	if raw == "" {
		if hashed {
			return fmt.Errorf("%w: nonce required", ErrInvalidIDToken)
		}
		return nil
	}
	want := raw
	if hashed {
		sum := sha256.Sum256([]byte(raw))
		want = hex.EncodeToString(sum[:])
	}
	if subtle.ConstantTimeCompare([]byte(claim), []byte(want)) != 1 {
		return fmt.Errorf("%w: nonce mismatch", ErrInvalidIDToken)
	}
	return nil
}
