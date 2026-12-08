package server

import (
	"context"
	"net/url"

	"github.com/google/uuid"

	"github.com/doyley2000/cityrace/backend/internal/api/gen"
	"github.com/doyley2000/cityrace/backend/internal/teams"
)

// Team lobbies (any signed-in user). Domain logic is in internal/teams.

// inviteBase is the universal/app link prefix for invite codes.
const inviteBase = "https://cityrace.app/join/"

func optKey(k gen.OptUUID) *uuid.UUID {
	if v, ok := k.Get(); ok {
		id := uuid.UUID(v)
		return &id
	}
	return nil
}

func teamOut(t teams.Team) *gen.Team {
	out := &gen.Team{
		ID: gen.UUID(t.ID), MapID: gen.Slug(t.MapID), Name: t.Name, InviteCode: gen.InviteCode(t.InviteCode),
		Status: gen.TeamStatus(t.Status), MaxSize: int(t.MaxSize), CreatedAt: t.CreatedAt.UTC(),
		Members: make([]gen.TeamMember, len(t.Members)),
	}
	if u, err := url.Parse(inviteBase + t.InviteCode); err == nil {
		out.InviteURL = gen.NewOptURI(*u)
	}
	if t.ActiveRaceID != nil {
		out.ActiveRaceID = gen.NewOptNilUUID(gen.UUID(*t.ActiveRaceID))
	} else {
		out.ActiveRaceID.SetToNull()
	}
	for i, m := range t.Members {
		out.Members[i] = gen.TeamMember{
			UserID: gen.UUID(m.UserID), DisplayName: gen.DisplayName(m.DisplayName),
			Role: gen.TeamMemberRole(m.Role), Ready: m.Ready, JoinedAt: m.JoinedAt.UTC(),
		}
		if m.AvatarColor != nil {
			out.Members[i].AvatarColor = gen.NewOptHexColor(gen.HexColor(*m.AvatarColor))
		}
	}
	return out
}

func (h *Handler) CreateTeam(ctx context.Context, req *gen.CreateTeamReq, p gen.CreateTeamParams) (gen.CreateTeamRes, error) {
	user, _ := callerID(ctx)
	t, err := h.deps.Teams.Create(ctx, user, string(req.MapID), req.Name, optKey(p.IdempotencyKey))
	if res, ok := createTeamProblem(ctx, err); ok {
		return res, nil
	} else if err != nil {
		return nil, err
	}
	return teamOut(t), nil
}

func (h *Handler) JoinTeam(ctx context.Context, req *gen.JoinTeamReq) (gen.JoinTeamRes, error) {
	user, _ := callerID(ctx)
	t, err := h.deps.Teams.Join(ctx, user, string(req.InviteCode))
	if res, ok := joinTeamProblem(ctx, err); ok {
		return res, nil
	} else if err != nil {
		return nil, err
	}
	return teamOut(t), nil
}

func (h *Handler) GetTeam(ctx context.Context, p gen.GetTeamParams) (gen.GetTeamRes, error) {
	user, _ := callerID(ctx)
	t, err := h.deps.Teams.Get(ctx, uuid.UUID(p.TeamId), user)
	if res, ok := getTeamProblem(ctx, err); ok {
		return res, nil
	} else if err != nil {
		return nil, err
	}
	return teamOut(t), nil
}

func (h *Handler) RotateInviteCode(ctx context.Context, p gen.RotateInviteCodeParams) (gen.RotateInviteCodeRes, error) {
	user, _ := callerID(ctx)
	t, err := h.deps.Teams.RotateCode(ctx, uuid.UUID(p.TeamId), user)
	if res, ok := rotateInviteCodeProblem(ctx, err); ok {
		return res, nil
	} else if err != nil {
		return nil, err
	}
	return teamOut(t), nil
}

func (h *Handler) RemoveTeamMember(ctx context.Context, p gen.RemoveTeamMemberParams) (gen.RemoveTeamMemberRes, error) {
	user, _ := callerID(ctx)
	err := h.deps.Teams.Remove(ctx, uuid.UUID(p.TeamId), user, uuid.UUID(p.UserId))
	if res, ok := removeTeamMemberProblem(ctx, err); ok {
		return res, nil
	} else if err != nil {
		return nil, err
	}
	return &gen.RemoveTeamMemberNoContent{}, nil
}

func (h *Handler) SetReady(ctx context.Context, req *gen.SetReadyReq, p gen.SetReadyParams) (gen.SetReadyRes, error) {
	user, _ := callerID(ctx)
	t, err := h.deps.Teams.SetReady(ctx, uuid.UUID(p.TeamId), user, req.Ready, req.BundleSHA256)
	if res, ok := setReadyProblem(ctx, err); ok {
		return res, nil
	} else if err != nil {
		return nil, err
	}
	return teamOut(t), nil
}
