package server

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/doyley2000/cityrace/backend/internal/api/gen"
	"github.com/doyley2000/cityrace/backend/internal/auth"
	"github.com/doyley2000/cityrace/backend/internal/mapdef"
	"github.com/doyley2000/cityrace/backend/internal/maps"
	"github.com/doyley2000/cityrace/backend/internal/maps/store"
)

// Admin map operations. Every one requires the editor or admin role (403
// otherwise); domain logic is in internal/maps.

const (
	defaultPageSize = 20
	maxPageSize     = 100
)

// editor returns the caller's id, or a 403 problem when they lack an authoring role.
func editor(ctx context.Context) (uuid.UUID, *gen.Problem) {
	c, ok := ctx.Value(claimsKey{}).(auth.Claims)
	if ok && (c.HasRole("editor") || c.HasRole("admin")) {
		if id, err := c.UserID(); err == nil {
			return id, nil
		}
	}
	return uuid.Nil, problem(ctx, http.StatusForbidden, "forbidden", "map authoring needs the editor or admin role")
}

func notFound(ctx context.Context) *gen.Problem {
	return problem(ctx, http.StatusNotFound, "map_not_found", "")
}

func (h *Handler) AdminListMaps(ctx context.Context, p gen.AdminListMapsParams) (gen.AdminListMapsRes, error) {
	if _, pr := editor(ctx); pr != nil {
		return (*gen.AdminListMapsForbidden)(pr), nil
	}
	limit := min(max(p.Limit.Or(defaultPageSize), 1), maxPageSize)
	rows, next, err := h.deps.Maps.List(ctx, p.Q.Or(""), p.Cursor.Or(""), limit)
	if err != nil {
		return nil, err
	}
	out := &gen.AdminListMapsOK{Items: make([]gen.AdminMapSummary, len(rows))}
	for i, m := range rows {
		out.Items[i] = mapSummary(m)
	}
	if next != "" {
		out.NextCursor = gen.NewOptNilNextCursor(gen.NextCursor(next))
	}
	return out, nil
}

func (h *Handler) AdminCreateMap(ctx context.Context, req *gen.AdminCreateMapReq) (gen.AdminCreateMapRes, error) {
	by, pr := editor(ctx)
	if pr != nil {
		return (*gen.AdminCreateMapForbidden)(pr), nil
	}
	var draft []byte
	if req.Draft.Set {
		b, err := req.Draft.Value.MarshalJSON()
		if err != nil {
			return nil, err
		}
		draft = b
	}
	var clone *store.GetVersionParams
	if c, ok := req.CloneFrom.Get(); ok {
		clone = &store.GetVersionParams{MapID: string(c.MapID), Version: int32(c.Version)}
	}
	m, err := h.deps.Maps.Create(ctx, string(req.MapID), draft, clone, by)
	switch {
	case errors.Is(err, maps.ErrExists):
		return (*gen.AdminCreateMapConflict)(problem(ctx, http.StatusConflict, "map_exists", "a map with this id already exists")), nil
	case errors.Is(err, maps.ErrCloneNotFound):
		return validationProblem(ctx, "clone_source_not_found", "clone_from does not name a published version", nil), nil
	case err != nil:
		return nil, err
	}
	return h.adminMap(m)
}

func (h *Handler) AdminGetMap(ctx context.Context, p gen.AdminGetMapParams) (gen.AdminGetMapRes, error) {
	if _, pr := editor(ctx); pr != nil {
		return (*gen.AdminGetMapForbidden)(pr), nil
	}
	m, err := h.deps.Maps.Get(ctx, string(p.MapId))
	if errors.Is(err, maps.ErrNotFound) {
		return (*gen.AdminGetMapNotFound)(notFound(ctx)), nil
	} else if err != nil {
		return nil, err
	}
	return h.adminMap(m)
}

func (h *Handler) AdminArchiveMap(ctx context.Context, p gen.AdminArchiveMapParams) (gen.AdminArchiveMapRes, error) {
	by, pr := editor(ctx)
	if pr != nil {
		return (*gen.AdminArchiveMapForbidden)(pr), nil
	}
	err := h.deps.Maps.Archive(ctx, string(p.MapId), by)
	if errors.Is(err, maps.ErrNotFound) {
		return (*gen.AdminArchiveMapNotFound)(notFound(ctx)), nil
	} else if err != nil {
		return nil, err
	}
	return &gen.AdminArchiveMapNoContent{}, nil
}

func (h *Handler) AdminSaveDraft(ctx context.Context, req gen.MapDefinition, p gen.AdminSaveDraftParams) (gen.AdminSaveDraftRes, error) {
	by, pr := editor(ctx)
	if pr != nil {
		return (*gen.AdminSaveDraftForbidden)(pr), nil
	}
	ifMatch, ok := p.IfMatch.Get()
	if !ok {
		return (*gen.AdminSaveDraftPreconditionRequired)(preconditionRequired(ctx)), nil
	}
	draft, err := req.MarshalJSON()
	if err != nil {
		return nil, err
	}
	m, rep, err := h.deps.Maps.SaveDraft(ctx, string(p.MapId), ifMatch, draft, by)
	switch {
	case errors.Is(err, maps.ErrNotFound):
		return (*gen.AdminSaveDraftNotFound)(notFound(ctx)), nil
	case errors.Is(err, maps.ErrArchived):
		return (*gen.AdminSaveDraftConflict)(archived(ctx)), nil
	case errors.Is(err, maps.ErrStale):
		return (*gen.AdminSaveDraftPreconditionFailed)(stale(ctx)), nil
	case err != nil:
		return nil, err
	}
	return &gen.AdminSaveDraftOKHeaders{
		ETag:     gen.NewOptString(m.ETag),
		Response: gen.AdminSaveDraftOK{SavedAt: m.UpdatedAt.UTC(), Validation: report(rep)},
	}, nil
}

func (h *Handler) AdminValidateDraft(ctx context.Context, p gen.AdminValidateDraftParams) (gen.AdminValidateDraftRes, error) {
	if _, pr := editor(ctx); pr != nil {
		return (*gen.AdminValidateDraftForbidden)(pr), nil
	}
	m, err := h.deps.Maps.Get(ctx, string(p.MapId))
	if errors.Is(err, maps.ErrNotFound) {
		return (*gen.AdminValidateDraftNotFound)(notFound(ctx)), nil
	} else if err != nil {
		return nil, err
	}
	r := report(h.deps.Maps.Validate(m.ID, m.Draft))
	return &r, nil
}

func (h *Handler) AdminPublishMap(ctx context.Context, req gen.OptAdminPublishMapReq, p gen.AdminPublishMapParams) (gen.AdminPublishMapRes, error) {
	by, pr := editor(ctx)
	if pr != nil {
		return (*gen.AdminPublishMapForbidden)(pr), nil
	}
	ifMatch, ok := p.IfMatch.Get()
	if !ok {
		return (*gen.AdminPublishMapPreconditionRequired)(preconditionRequired(ctx)), nil
	}
	params := maps.PublishParams{MakeCurrent: true}
	if r, ok := req.Get(); ok {
		params.ReleaseNotes = optString(r.ReleaseNotes)
		params.MakeCurrent = r.MakeCurrent.Or(true)
	}
	v, err := h.deps.Maps.Publish(ctx, string(p.MapId), ifMatch, params, by)
	var inv *maps.InvalidError
	switch {
	case errors.As(err, &inv):
		return validationProblem(ctx, "draft_invalid", "fix the validation errors before publishing", inv.Report.Issues), nil
	case errors.Is(err, maps.ErrNotFound):
		return (*gen.AdminPublishMapNotFound)(notFound(ctx)), nil
	case errors.Is(err, maps.ErrArchived):
		return (*gen.AdminPublishMapConflict)(archived(ctx)), nil
	case errors.Is(err, maps.ErrUnchanged):
		return (*gen.AdminPublishMapConflict)(problem(ctx, http.StatusConflict, "already_published",
			"this draft revision is already published; save a change first")), nil
	case errors.Is(err, maps.ErrStale):
		return (*gen.AdminPublishMapPreconditionFailed)(stale(ctx)), nil
	case err != nil:
		return nil, err
	}
	out := mapVersion(v)
	return &out, nil
}

func (h *Handler) AdminListVersions(ctx context.Context, p gen.AdminListVersionsParams) (gen.AdminListVersionsRes, error) {
	if _, pr := editor(ctx); pr != nil {
		return (*gen.AdminListVersionsForbidden)(pr), nil
	}
	vs, err := h.deps.Maps.ListVersions(ctx, string(p.MapId))
	if errors.Is(err, maps.ErrNotFound) {
		return (*gen.AdminListVersionsNotFound)(notFound(ctx)), nil
	} else if err != nil {
		return nil, err
	}
	out := &gen.AdminListVersionsOK{Items: make([]gen.MapVersion, len(vs))}
	for i, v := range vs {
		out.Items[i] = mapVersion(v)
	}
	return out, nil
}

func (h *Handler) AdminGetVersion(ctx context.Context, p gen.AdminGetVersionParams) (gen.AdminGetVersionRes, error) {
	if _, pr := editor(ctx); pr != nil {
		return (*gen.AdminGetVersionForbidden)(pr), nil
	}
	v, err := h.deps.Maps.GetVersion(ctx, string(p.MapId), p.Version)
	if errors.Is(err, maps.ErrNotFound) {
		return (*gen.AdminGetVersionNotFound)(problem(ctx, http.StatusNotFound, "version_not_found", "")), nil
	} else if err != nil {
		return nil, err
	}
	var doc gen.MapDefinition
	if err := doc.UnmarshalJSON(v.Document); err != nil {
		return nil, err
	}
	return &gen.AdminGetVersionOK{Version: mapVersion(v), Document: doc}, nil
}

func (h *Handler) AdminUpdateVersionStatus(ctx context.Context, req *gen.AdminUpdateVersionStatusReq, p gen.AdminUpdateVersionStatusParams) (gen.AdminUpdateVersionStatusRes, error) {
	by, pr := editor(ctx)
	if pr != nil {
		return (*gen.AdminUpdateVersionStatusForbidden)(pr), nil
	}
	v, err := h.deps.Maps.SetVersionStatus(ctx, string(p.MapId), p.Version, string(req.Status), by)
	switch {
	case errors.Is(err, maps.ErrNotFound):
		return (*gen.AdminUpdateVersionStatusNotFound)(problem(ctx, http.StatusNotFound, "version_not_found", "")), nil
	case errors.Is(err, maps.ErrArchived):
		return (*gen.AdminUpdateVersionStatusConflict)(archived(ctx)), nil
	case err != nil:
		return nil, err
	}
	out := mapVersion(v)
	return &out, nil
}

// ---- mapping helpers

func (h *Handler) adminMap(m maps.Map) (*gen.AdminMapHeaders, error) {
	var draft gen.MapDefinition
	if err := draft.UnmarshalJSON(m.Draft); err != nil {
		return nil, err
	}
	s := mapSummary(m)
	return &gen.AdminMapHeaders{
		ETag: gen.NewOptString(m.ETag),
		Response: gen.AdminMap{
			MapID: s.MapID, Title: s.Title, City: s.City, Status: gen.AdminMapStatus(s.Status),
			CurrentVersion: s.CurrentVersion, DraftHasUnpublishedChanges: s.DraftHasUnpublishedChanges,
			UpdatedAt: s.UpdatedAt, UpdatedBy: s.UpdatedBy, Draft: draft,
			Validation: gen.NewOptValidationReport(report(h.deps.Maps.Validate(m.ID, m.Draft))),
		},
	}, nil
}

func mapSummary(m maps.Map) gen.AdminMapSummary {
	s := gen.AdminMapSummary{
		MapID: gen.Slug(m.ID), Title: m.Title, Status: gen.AdminMapSummaryStatus(m.Status()),
		DraftHasUnpublishedChanges: gen.NewOptBool(m.HasUnpublishedChanges()),
		UpdatedAt:                  m.UpdatedAt.UTC(),
	}
	if m.City != nil {
		s.City = gen.NewOptString(*m.City)
	}
	if m.CurrentVersion != nil {
		s.CurrentVersion = gen.NewOptNilInt(int(*m.CurrentVersion))
	} else {
		s.CurrentVersion.SetToNull()
	}
	if m.UpdatedBy != nil {
		s.UpdatedBy = gen.NewOptUUID(gen.UUID(*m.UpdatedBy))
	}
	return s
}

func mapVersion(v maps.Version) gen.MapVersion {
	out := gen.MapVersion{
		MapID: gen.Slug(v.MapID), Version: int(v.Version), Status: gen.MapVersionStatus(v.Status),
		SchemaVersion: gen.NewOptString(v.SchemaVersion), PublishedAt: v.PublishedAt.UTC(),
		DocumentSHA256: v.DocumentSha256,
	}
	if v.PublishedBy != nil {
		out.PublishedBy = gen.NewOptUUID(gen.UUID(*v.PublishedBy))
	}
	if v.ReleaseNotes != nil {
		out.ReleaseNotes = gen.NewOptString(*v.ReleaseNotes)
	}
	return out
}

func issues(in []mapdef.Issue) []gen.ValidationIssue {
	out := make([]gen.ValidationIssue, len(in))
	for i, is := range in {
		out[i] = gen.ValidationIssue{Path: is.Path, Message: is.Message, Severity: gen.ValidationIssueSeverity(is.Severity)}
		if is.Rule != "" {
			out[i].Rule = gen.NewOptString(is.Rule)
		}
	}
	return out
}

func report(r mapdef.Report) gen.ValidationReport {
	return gen.ValidationReport{Valid: r.Valid, Issues: issues(r.Issues)}
}

func validationProblem(ctx context.Context, code, detail string, errs []mapdef.Issue) *gen.ValidationProblem {
	p := problem(ctx, http.StatusUnprocessableEntity, code, detail)
	return &gen.ValidationProblem{
		Type: p.Type, Title: p.Title, Status: p.Status, Detail: p.Detail, Code: p.Code,
		RequestID: p.RequestID, Errors: issues(errs),
	}
}

func preconditionRequired(ctx context.Context) *gen.Problem {
	return problem(ctx, http.StatusPreconditionRequired, "if_match_required", "send If-Match with the ETag from your last read or save")
}

func stale(ctx context.Context) *gen.Problem {
	return problem(ctx, http.StatusPreconditionFailed, "draft_changed", "the draft was changed since your copy; reload and reapply your edits")
}

func archived(ctx context.Context) *gen.Problem {
	return problem(ctx, http.StatusConflict, "map_archived", "this map is archived")
}
