package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/doyley2000/cityrace/backend/internal/auth/store"
)

var (
	// ErrInvalidRefresh covers unknown, expired, revoked and reused refresh tokens.
	ErrInvalidRefresh = errors.New("invalid refresh token")
	// ErrUserNotFound means the user does not exist or was deleted.
	ErrUserNotFound = errors.New("user not found")
)

// Session is what every sign-in and refresh returns (api.yaml AuthTokens).
type Session struct {
	AccessToken   string
	AccessExpires time.Time
	RefreshToken  string
	User          store.User
	Providers     []string
	IsNewUser     bool
}

// SignInParams carries the optional extras a sign-in request may include.
type SignInParams struct {
	DisplayName *string    // Apple gives the name only on first sign-in
	DeviceID    *uuid.UUID // ties the refresh family to a device
	Roles       []string   // dev login only
}

type Service struct {
	pool   *pgxpool.Pool
	signer *Signer
	now    func() time.Time
}

func NewService(pool *pgxpool.Pool, signer *Signer) *Service {
	return &Service{pool: pool, signer: signer, now: time.Now}
}

// Signer exposes access-token verification for the HTTP security handler.
func (s *Service) Signer() *Signer { return s.signer }

// SignIn finds or creates the user for a verified identity and starts a new refresh family.
func (s *Service) SignIn(ctx context.Context, id Identity, p SignInParams) (Session, error) {
	var sess Session
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		user, isNew, err := findOrCreateUser(ctx, q, id, p)
		if err != nil {
			return err
		}
		sess, err = s.issue(ctx, q, user, uuid.Must(uuid.NewV7()), p.DeviceID)
		sess.IsNewUser = isNew
		return err
	})
	return sess, err
}

func findOrCreateUser(ctx context.Context, q *store.Queries, id Identity, p SignInParams) (store.User, bool, error) {
	ident, err := q.GetIdentity(ctx, store.GetIdentityParams{Provider: id.Provider, Subject: id.Subject})
	switch {
	case err == nil:
		user, err := q.GetUser(ctx, ident.UserID)
		if err != nil {
			return store.User{}, false, fmt.Errorf("load user: %w", err)
		}
		if id.Provider == ProviderDev && len(p.Roles) > 0 {
			if err := q.SetUserRoles(ctx, store.SetUserRolesParams{ID: user.ID, Roles: withPlayer(p.Roles)}); err != nil {
				return store.User{}, false, err
			}
			user.Roles = withPlayer(p.Roles)
		}
		return user, false, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return store.User{}, false, fmt.Errorf("get identity: %w", err)
	}

	roles := []string{RolePlayer}
	if id.Provider == ProviderDev && len(p.Roles) > 0 {
		roles = withPlayer(p.Roles)
	}
	user, err := q.CreateUser(ctx, store.CreateUserParams{
		ID:          uuid.Must(uuid.NewV7()),
		DisplayName: defaultDisplayName(p.DisplayName, id.Email),
		Email:       id.Email,
		Roles:       roles,
	})
	if err != nil {
		return store.User{}, false, fmt.Errorf("create user: %w", err)
	}
	if err := q.CreateIdentity(ctx, store.CreateIdentityParams{
		Provider: id.Provider, Subject: id.Subject, UserID: user.ID, Email: id.Email,
	}); err != nil {
		return store.User{}, false, fmt.Errorf("create identity: %w", err)
	}
	return user, true, nil
}

// Refresh rotates a refresh token. Presenting an already-used token revokes the
// whole family, so a stolen token stops working for both thief and owner.
func (s *Service) Refresh(ctx context.Context, token string) (Session, error) {
	var (
		sess     Session
		rejected bool // set when the family was revoked; the revocation must still commit
	)
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		rt, err := q.GetRefreshTokenForUpdate(ctx, hashRefresh(token))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidRefresh
		}
		if err != nil {
			return err
		}
		if rt.UsedAt != nil || rt.RevokedAt != nil {
			rejected = true
			return q.RevokeRefreshFamily(ctx, rt.FamilyID)
		}
		if !s.now().Before(rt.ExpiresAt) {
			return ErrInvalidRefresh
		}
		if err := q.MarkRefreshTokenUsed(ctx, rt.ID); err != nil {
			return err
		}
		user, err := q.GetUser(ctx, rt.UserID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidRefresh
		}
		if err != nil {
			return err
		}
		sess, err = s.issue(ctx, q, user, rt.FamilyID, rt.DeviceID)
		return err
	})
	if err != nil {
		return Session{}, err
	}
	if rejected {
		return Session{}, ErrInvalidRefresh
	}
	return sess, nil
}

// Logout revokes the refresh family of the given token. Unknown tokens are ignored.
func (s *Service) Logout(ctx context.Context, token string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		rt, err := q.GetRefreshTokenForUpdate(ctx, hashRefresh(token))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return q.RevokeRefreshFamily(ctx, rt.FamilyID)
	})
}

// GetUser returns an active user and their linked providers.
func (s *Service) GetUser(ctx context.Context, id uuid.UUID) (store.User, []string, error) {
	q := store.New(s.pool)
	u, err := q.GetUser(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.User{}, nil, ErrUserNotFound
	}
	if err != nil {
		return store.User{}, nil, err
	}
	providers, err := q.ListProviders(ctx, id)
	return u, providers, err
}

// UpdateProfile changes display name and/or avatar colour (nil = unchanged).
func (s *Service) UpdateProfile(ctx context.Context, id uuid.UUID, name, color *string) (store.User, []string, error) {
	q := store.New(s.pool)
	u, err := q.UpdateUserProfile(ctx, store.UpdateUserProfileParams{ID: id, DisplayName: name, AvatarColor: color})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.User{}, nil, ErrUserNotFound
	}
	if err != nil {
		return store.User{}, nil, err
	}
	providers, err := q.ListProviders(ctx, id)
	return u, providers, err
}

// DeleteAccount anonymises the user, unlinks logins and revokes all sessions.
// The account's telemetry and race photos go at the next purge pass (within
// hours; see sync.Purge and media.PurgeDeleted). Apple token revocation is a
// follow-up.
func (s *Service) DeleteAccount(ctx context.Context, id uuid.UUID) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		if err := q.AnonymiseUser(ctx, id); err != nil {
			return err
		}
		if err := q.DeleteIdentities(ctx, id); err != nil {
			return err
		}
		return q.RevokeUserRefreshTokens(ctx, id)
	})
}

func (s *Service) issue(ctx context.Context, q *store.Queries, u store.User, family uuid.UUID, device *uuid.UUID) (Session, error) {
	access, exp, err := s.signer.Issue(u.ID, u.Roles)
	if err != nil {
		return Session{}, fmt.Errorf("sign access token: %w", err)
	}
	refresh, hash, err := newRefreshToken()
	if err != nil {
		return Session{}, err
	}
	if err := q.InsertRefreshToken(ctx, store.InsertRefreshTokenParams{
		ID: uuid.Must(uuid.NewV7()), FamilyID: family, UserID: u.ID, TokenHash: hash,
		DeviceID: device, ExpiresAt: s.now().Add(RefreshTokenTTL),
	}); err != nil {
		return Session{}, fmt.Errorf("store refresh token: %w", err)
	}
	providers, err := q.ListProviders(ctx, u.ID)
	if err != nil {
		return Session{}, err
	}
	return Session{AccessToken: access, AccessExpires: exp, RefreshToken: refresh, User: u, Providers: providers}, nil
}

func defaultDisplayName(name, email *string) string {
	if name != nil {
		if n := strings.TrimSpace(*name); n != "" {
			return truncate(n, 40)
		}
	}
	if email != nil && !strings.HasSuffix(*email, "@privaterelay.appleid.com") {
		if local, _, ok := strings.Cut(*email, "@"); ok && local != "" {
			return truncate(local, 40)
		}
	}
	return "Racer"
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func withPlayer(roles []string) []string {
	out := []string{RolePlayer}
	for _, r := range roles {
		if r != RolePlayer && (r == RoleEditor || r == RoleAdmin) {
			out = append(out, r)
		}
	}
	return out
}
