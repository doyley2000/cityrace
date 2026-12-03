package server

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"

	"github.com/doyley2000/cityrace/backend/internal/api/gen"
	"github.com/doyley2000/cityrace/backend/internal/auth"
	"github.com/doyley2000/cityrace/backend/internal/auth/store"
)

// ---- security handler: verifies CityRace access tokens for every secured operation.

type claimsKey struct{}

type bearerAuth struct{ signer *auth.Signer }

func (b bearerAuth) HandleBearerAuth(ctx context.Context, _ gen.OperationName, t gen.BearerAuth) (context.Context, error) {
	if b.signer == nil {
		return ctx, errors.New("auth not configured")
	}
	c, err := b.signer.Verify(t.Token)
	if err != nil {
		return ctx, err
	}
	return context.WithValue(ctx, claimsKey{}, c), nil
}

func callerID(ctx context.Context) (uuid.UUID, bool) {
	c, ok := ctx.Value(claimsKey{}).(auth.Claims)
	if !ok {
		return uuid.Nil, false
	}
	id, err := c.UserID()
	return id, err == nil
}

// ---- sign-in

func (h *Handler) SignInWithApple(ctx context.Context, req *gen.SignInWithAppleReq) (gen.SignInWithAppleRes, error) {
	id, err := h.deps.Apple.Verify(ctx, req.IdentityToken, req.Nonce)
	if err != nil {
		h.deps.Log.InfoContext(ctx, "apple sign-in rejected", "err", err)
		p := problem(ctx, http.StatusUnauthorized, "invalid_token", "identity token could not be verified")
		return (*gen.SignInWithAppleUnauthorized)(p), nil
	}
	sess, err := h.deps.Auth.SignIn(ctx, id, auth.SignInParams{
		DisplayName: optString(req.FullName), DeviceID: deviceID(req.Device),
	})
	if err != nil {
		return nil, err
	}
	return authTokens(sess), nil
}

func (h *Handler) SignInWithGoogle(ctx context.Context, req *gen.SignInWithGoogleReq) (gen.SignInWithGoogleRes, error) {
	id, err := h.deps.Google.Verify(ctx, req.IDToken, req.Nonce.Or(""))
	if err != nil {
		h.deps.Log.InfoContext(ctx, "google sign-in rejected", "err", err)
		p := problem(ctx, http.StatusUnauthorized, "invalid_token", "identity token could not be verified")
		return (*gen.SignInWithGoogleUnauthorized)(p), nil
	}
	sess, err := h.deps.Auth.SignIn(ctx, id, auth.SignInParams{DeviceID: deviceID(req.Device)})
	if err != nil {
		return nil, err
	}
	return authTokens(sess), nil
}

// SignInDev exists only with AUTH_DEV_LOGIN_ENABLED (config refuses it outside APP_ENV=local).
func (h *Handler) SignInDev(ctx context.Context, req *gen.SignInDevReq) (gen.SignInDevRes, error) {
	if !h.deps.DevLogin {
		return problem(ctx, http.StatusNotFound, "not_found", ""), nil
	}
	roles := make([]string, len(req.Roles))
	for i, r := range req.Roles {
		roles[i] = string(r)
	}
	email := req.Email
	var name *string
	if req.DisplayName.Set {
		n := string(req.DisplayName.Value)
		name = &n
	}
	sess, err := h.deps.Auth.SignIn(ctx, auth.Identity{Provider: auth.ProviderDev, Subject: email, Email: &email},
		auth.SignInParams{DisplayName: name, Roles: roles})
	if err != nil {
		return nil, err
	}
	return authTokens(sess), nil
}

func (h *Handler) RefreshTokens(ctx context.Context, req *gen.RefreshTokensReq) (gen.RefreshTokensRes, error) {
	sess, err := h.deps.Auth.Refresh(ctx, req.RefreshToken)
	if errors.Is(err, auth.ErrInvalidRefresh) {
		return problem(ctx, http.StatusUnauthorized, "invalid_refresh_token", ""), nil
	}
	if err != nil {
		return nil, err
	}
	return authTokens(sess), nil
}

func (h *Handler) Logout(ctx context.Context, req *gen.LogoutReq) (gen.LogoutRes, error) {
	if err := h.deps.Auth.Logout(ctx, req.RefreshToken); err != nil {
		return nil, err
	}
	return &gen.LogoutNoContent{}, nil
}

// ---- me

func (h *Handler) GetMe(ctx context.Context) (gen.GetMeRes, error) {
	uid, _ := callerID(ctx)
	u, providers, err := h.deps.Auth.GetUser(ctx, uid)
	if errors.Is(err, auth.ErrUserNotFound) {
		return problem(ctx, http.StatusUnauthorized, "user_not_found", ""), nil
	}
	if err != nil {
		return nil, err
	}
	out := toUser(u, providers)
	return &out, nil
}

func (h *Handler) UpdateMe(ctx context.Context, req *gen.UpdateMeReq) (gen.UpdateMeRes, error) {
	uid, _ := callerID(ctx)
	var name, color *string
	if req.DisplayName.Set {
		v := string(req.DisplayName.Value)
		name = &v
	}
	if req.AvatarColor.Set {
		v := string(req.AvatarColor.Value)
		color = &v
	}
	if name == nil && color == nil {
		return problem(ctx, http.StatusBadRequest, "bad_request", "nothing to update"), nil
	}
	u, providers, err := h.deps.Auth.UpdateProfile(ctx, uid, name, color)
	if errors.Is(err, auth.ErrUserNotFound) {
		return problem(ctx, http.StatusBadRequest, "user_not_found", ""), nil
	}
	if err != nil {
		return nil, err
	}
	out := toUser(u, providers)
	return &out, nil
}

func (h *Handler) DeleteMe(ctx context.Context) (gen.DeleteMeRes, error) {
	uid, _ := callerID(ctx)
	if err := h.deps.Auth.DeleteAccount(ctx, uid); err != nil {
		return nil, err
	}
	return &gen.DeleteMeAccepted{}, nil
}

// ---- mapping helpers

func problem(ctx context.Context, status int, code, detail string) *gen.Problem {
	p := &gen.Problem{
		Type:      "about:blank",
		Title:     http.StatusText(status),
		Status:    status,
		Code:      code,
		RequestID: gen.NewOptString(middleware.GetReqID(ctx)),
	}
	if detail != "" {
		p.Detail = gen.NewOptString(detail)
	}
	return p
}

func authTokens(s auth.Session) *gen.AuthTokens {
	return &gen.AuthTokens{
		AccessToken:          s.AccessToken,
		AccessTokenExpiresAt: s.AccessExpires.UTC(),
		RefreshToken:         s.RefreshToken,
		User:                 toUser(s.User, s.Providers),
		IsNewUser:            gen.NewOptBool(s.IsNewUser),
	}
}

func toUser(u store.User, providers []string) gen.User {
	out := gen.User{
		ID:          gen.UUID(u.ID),
		DisplayName: gen.DisplayName(u.DisplayName),
		CreatedAt:   u.CreatedAt.UTC(),
		Roles:       make([]gen.UserRolesItem, 0, len(u.Roles)),
		Providers:   make([]gen.UserProvidersItem, 0, len(providers)),
	}
	if u.AvatarColor != nil {
		out.AvatarColor = gen.NewOptHexColor(gen.HexColor(*u.AvatarColor))
	}
	if u.Email != nil {
		out.Email = gen.NewOptNilString(*u.Email)
	} else {
		out.Email.SetToNull()
	}
	for _, r := range u.Roles {
		out.Roles = append(out.Roles, gen.UserRolesItem(r))
	}
	for _, p := range providers {
		if p == auth.ProviderDev { // local-only provider is not part of the public contract
			continue
		}
		out.Providers = append(out.Providers, gen.UserProvidersItem(p))
	}
	return out
}

func optString(o gen.OptString) *string {
	if !o.Set {
		return nil
	}
	v := o.Value
	return &v
}

func deviceID(d gen.OptDeviceInfo) *uuid.UUID {
	if !d.Set {
		return nil
	}
	id := uuid.UUID(d.Value.DeviceID)
	return &id
}
