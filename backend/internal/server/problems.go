package server

import (
	"context"
	"errors"

	"github.com/doyley2000/cityrace/backend/internal/api/gen"
	"github.com/doyley2000/cityrace/backend/internal/platform/httpx"
)

// Each operation declares its own problem type per status (ogen). The
// functions below turn a domain *httpx.Error into the operation's typed problem;
// ok is false when err is not a domain error or the operation does not declare
// that status, and the caller returns err as an internal error.

func domainProblem(ctx context.Context, err error) *gen.Problem {
	var e *httpx.Error
	if !errors.As(err, &e) {
		return nil
	}
	return problem(ctx, e.Status, e.Code, e.Detail)
}

func createTeamProblem(ctx context.Context, err error) (gen.CreateTeamRes, bool) {
	pr := domainProblem(ctx, err)
	if pr == nil {
		return nil, false
	}
	switch pr.Status {
	case 401:
		return (*gen.CreateTeamUnauthorized)(pr), true
	case 404:
		return (*gen.CreateTeamNotFound)(pr), true
	case 409:
		return (*gen.CreateTeamConflict)(pr), true
	case 422:
		return validationProblem(ctx, pr.Code, pr.Detail.Or(""), nil), true
	}
	return nil, false
}

func joinTeamProblem(ctx context.Context, err error) (gen.JoinTeamRes, bool) {
	pr := domainProblem(ctx, err)
	if pr == nil {
		return nil, false
	}
	switch pr.Status {
	case 401:
		return (*gen.JoinTeamUnauthorized)(pr), true
	case 404:
		return (*gen.JoinTeamNotFound)(pr), true
	case 409:
		return (*gen.JoinTeamConflict)(pr), true
	}
	return nil, false
}

func getTeamProblem(ctx context.Context, err error) (gen.GetTeamRes, bool) {
	pr := domainProblem(ctx, err)
	if pr == nil {
		return nil, false
	}
	switch pr.Status {
	case 401:
		return (*gen.GetTeamUnauthorized)(pr), true
	case 403:
		return (*gen.GetTeamForbidden)(pr), true
	case 404:
		return (*gen.GetTeamNotFound)(pr), true
	}
	return nil, false
}

func rotateInviteCodeProblem(ctx context.Context, err error) (gen.RotateInviteCodeRes, bool) {
	pr := domainProblem(ctx, err)
	if pr == nil {
		return nil, false
	}
	switch pr.Status {
	case 401:
		return (*gen.RotateInviteCodeUnauthorized)(pr), true
	case 403:
		return (*gen.RotateInviteCodeForbidden)(pr), true
	case 404:
		return (*gen.RotateInviteCodeNotFound)(pr), true
	case 409:
		return (*gen.RotateInviteCodeConflict)(pr), true
	}
	return nil, false
}

func removeTeamMemberProblem(ctx context.Context, err error) (gen.RemoveTeamMemberRes, bool) {
	pr := domainProblem(ctx, err)
	if pr == nil {
		return nil, false
	}
	switch pr.Status {
	case 401:
		return (*gen.RemoveTeamMemberUnauthorized)(pr), true
	case 403:
		return (*gen.RemoveTeamMemberForbidden)(pr), true
	case 404:
		return (*gen.RemoveTeamMemberNotFound)(pr), true
	case 409:
		return (*gen.RemoveTeamMemberConflict)(pr), true
	}
	return nil, false
}

func setReadyProblem(ctx context.Context, err error) (gen.SetReadyRes, bool) {
	pr := domainProblem(ctx, err)
	if pr == nil {
		return nil, false
	}
	switch pr.Status {
	case 401:
		return (*gen.SetReadyUnauthorized)(pr), true
	case 403:
		return (*gen.SetReadyForbidden)(pr), true
	case 404:
		return (*gen.SetReadyNotFound)(pr), true
	case 409:
		return (*gen.SetReadyConflict)(pr), true
	}
	return nil, false
}

func createRaceProblem(ctx context.Context, err error) (gen.CreateRaceRes, bool) {
	pr := domainProblem(ctx, err)
	if pr == nil {
		return nil, false
	}
	switch pr.Status {
	case 401:
		return (*gen.CreateRaceUnauthorized)(pr), true
	case 403:
		return (*gen.CreateRaceForbidden)(pr), true
	case 404:
		return (*gen.CreateRaceNotFound)(pr), true
	case 409:
		return (*gen.CreateRaceConflict)(pr), true
	case 422:
		return validationProblem(ctx, pr.Code, pr.Detail.Or(""), nil), true
	}
	return nil, false
}

func getRaceProblem(ctx context.Context, err error) (gen.GetRaceRes, bool) {
	pr := domainProblem(ctx, err)
	if pr == nil {
		return nil, false
	}
	switch pr.Status {
	case 401:
		return (*gen.GetRaceUnauthorized)(pr), true
	case 403:
		return (*gen.GetRaceForbidden)(pr), true
	case 404:
		return (*gen.GetRaceNotFound)(pr), true
	}
	return nil, false
}

func startRaceProblem(ctx context.Context, err error) (gen.StartRaceRes, bool) {
	pr := domainProblem(ctx, err)
	if pr == nil {
		return nil, false
	}
	switch pr.Status {
	case 401:
		return (*gen.StartRaceUnauthorized)(pr), true
	case 403:
		return (*gen.StartRaceForbidden)(pr), true
	case 404:
		return (*gen.StartRaceNotFound)(pr), true
	case 409:
		return (*gen.StartRaceConflict)(pr), true
	}
	return nil, false
}

func abandonRaceProblem(ctx context.Context, err error) (gen.AbandonRaceRes, bool) {
	pr := domainProblem(ctx, err)
	if pr == nil {
		return nil, false
	}
	switch pr.Status {
	case 401:
		return (*gen.AbandonRaceUnauthorized)(pr), true
	case 403:
		return (*gen.AbandonRaceForbidden)(pr), true
	case 404:
		return (*gen.AbandonRaceNotFound)(pr), true
	case 409:
		return (*gen.AbandonRaceConflict)(pr), true
	}
	return nil, false
}

func syncRaceProblem(ctx context.Context, err error) (gen.SyncRaceRes, bool) {
	pr := domainProblem(ctx, err)
	if pr == nil {
		return nil, false
	}
	switch pr.Status {
	case 401:
		return (*gen.SyncRaceUnauthorized)(pr), true
	case 403:
		return (*gen.SyncRaceForbidden)(pr), true
	case 404:
		return (*gen.SyncRaceNotFound)(pr), true
	case 409:
		return (*gen.SyncRaceConflict)(pr), true
	case 413:
		return (*gen.SyncRaceRequestEntityTooLarge)(pr), true
	}
	return nil, false
}

func getLeaderboardProblem(ctx context.Context, err error) (gen.GetLeaderboardRes, bool) {
	pr := domainProblem(ctx, err)
	if pr == nil {
		return nil, false
	}
	switch pr.Status {
	case 401:
		return (*gen.GetLeaderboardUnauthorized)(pr), true
	case 404:
		return (*gen.GetLeaderboardNotFound)(pr), true
	}
	return nil, false
}

func getRaceResultProblem(ctx context.Context, err error) (gen.GetRaceResultRes, bool) {
	pr := domainProblem(ctx, err)
	if pr == nil {
		return nil, false
	}
	switch pr.Status {
	case 401:
		return (*gen.GetRaceResultUnauthorized)(pr), true
	case 403:
		return (*gen.GetRaceResultForbidden)(pr), true
	case 404:
		return (*gen.GetRaceResultNotFound)(pr), true
	case 409:
		return (*gen.GetRaceResultConflict)(pr), true
	}
	return nil, false
}

func createRealtimeTicketProblem(ctx context.Context, err error) (gen.CreateRealtimeTicketRes, bool) {
	pr := domainProblem(ctx, err)
	if pr == nil {
		return nil, false
	}
	switch pr.Status {
	case 401:
		return (*gen.CreateRealtimeTicketUnauthorized)(pr), true
	case 403:
		return (*gen.CreateRealtimeTicketForbidden)(pr), true
	case 404:
		return (*gen.CreateRealtimeTicketNotFound)(pr), true
	case 409:
		return (*gen.CreateRealtimeTicketConflict)(pr), true
	}
	return nil, false
}

func createMediaUploadProblem(ctx context.Context, err error) (gen.CreateMediaUploadRes, bool) {
	pr := domainProblem(ctx, err)
	if pr == nil {
		return nil, false
	}
	switch pr.Status {
	case 401:
		return (*gen.CreateMediaUploadUnauthorized)(pr), true
	case 403:
		return (*gen.CreateMediaUploadForbidden)(pr), true
	case 404:
		return (*gen.CreateMediaUploadNotFound)(pr), true
	case 409:
		return (*gen.CreateMediaUploadConflict)(pr), true
	case 413:
		return (*gen.CreateMediaUploadRequestEntityTooLarge)(pr), true
	case 415:
		return (*gen.CreateMediaUploadUnsupportedMediaType)(pr), true
	}
	return nil, false
}
