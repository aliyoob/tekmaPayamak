package adminapi

import (
	"context"
	"errors"

	"tekmapayamak/internal/adminapi/coreapi"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/templates"
)

func templateError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, templates.ErrNotFound):
		return httpx.NotFound("template")
	case errors.Is(err, templates.ErrInvalidPlaceholders):
		e := httpx.Unprocessable("invalid_placeholders", "Placeholders must be {0}, {1}, … without gaps")
		e.Fields = []httpx.FieldError{{Field: "body", Code: "invalid_placeholders", Message: "placeholders must be {0}…{n-1}"}}
		return e
	case errors.Is(err, templates.ErrAlreadyDecided):
		return httpx.Conflict("already_decided", "The template was already decided")
	case errors.Is(err, templates.ErrNoteRequired):
		e := httpx.Unprocessable("note_required", "A note of at least 3 characters is required to reject")
		e.Fields = []httpx.FieldError{{Field: "note", Code: "required", Message: "is required when rejecting"}}
		return e
	case errors.Is(err, templates.ErrNotApproved):
		return httpx.Conflict("template_not_approved", "Only approved templates get provider ids")
	case errors.Is(err, templates.ErrRefNotFound):
		return httpx.NotFound("template provider ref")
	}
	return err
}

func templateView(r templates.Record) coreapi.Template {
	out := coreapi.Template{
		Id: mustUUID(r.ID), TenantId: mustUUID(r.TenantID), Kind: coreapi.TemplateKind(r.Kind), Title: nullString(r.Title),
		Body: r.Body, ParamCount: r.ParamCount, Status: coreapi.TemplateStatus(r.Status), RejectReason: nullString(r.RejectReason),
		ReviewedBy: nullUUID(r.ReviewedBy), ReviewedAt: nullTime(r.ReviewedAt), CreatedAt: r.CreatedAt,
		ProviderRefs: make([]coreapi.TemplateProviderRef, len(r.ProviderRefs)),
	}
	for i, p := range r.ProviderRefs {
		out.ProviderRefs[i] = coreapi.TemplateProviderRef{ProviderAccountId: mustUUID(p.ProviderAccountID), ExternalId: p.ExternalID, UpdatedAt: p.UpdatedAt}
	}
	return out
}

func (s *Server) ListTemplates(ctx context.Context, req coreapi.ListTemplatesRequestObject) (coreapi.ListTemplatesResponseObject, error) {
	p := req.Params
	after, err := decodeIDCursor(p.Cursor)
	if err != nil {
		return nil, err
	}
	tid := ""
	if p.TenantId != nil {
		tid = p.TenantId.String()
	}
	var st templates.Status
	if p.Status != nil {
		st = templates.Status(*p.Status)
	}
	items, next, err := s.core.templates.List(ctx, s.pool, tid, st, pageLimit(p.Limit), after)
	if err != nil {
		return nil, templateError(err)
	}
	out := coreapi.ListTemplates200JSONResponse{Items: make([]coreapi.Template, len(items)), NextCursor: nullCursor(next)}
	for i, r := range items {
		out.Items[i] = templateView(r)
	}
	return out, nil
}

func (s *Server) CreateTemplate(ctx context.Context, req coreapi.CreateTemplateRequestObject) (coreapi.CreateTemplateResponseObject, error) {
	b := req.Body
	if err := s.tenantMustExist(ctx, b.TenantId.String()); err != nil {
		return nil, err
	}
	r, err := s.core.templates.Create(ctx, b.TenantId.String(), templates.Kind(b.Kind), strOrEmpty(b.Title), b.Body, ctxAdminID(ctx))
	if err != nil {
		return nil, templateError(err)
	}
	return coreapi.CreateTemplate201JSONResponse(templateView(r)), nil
}

func (s *Server) GetTemplate(ctx context.Context, req coreapi.GetTemplateRequestObject) (coreapi.GetTemplateResponseObject, error) {
	r, err := s.core.templates.GetRecord(ctx, s.pool, req.TemplateId.String())
	if err != nil {
		return nil, templateError(err)
	}
	return coreapi.GetTemplate200JSONResponse(templateView(r)), nil
}

func (s *Server) DecideTemplate(ctx context.Context, req coreapi.DecideTemplateRequestObject) (coreapi.DecideTemplateResponseObject, error) {
	r, err := s.core.templates.Decide(ctx, req.TemplateId.String(), req.Body.Decision == coreapi.DecisionApprove,
		strOrEmpty(req.Body.Note), ctxAdminID(ctx))
	if err != nil {
		return nil, templateError(err)
	}
	return coreapi.DecideTemplate200JSONResponse(templateView(r)), nil
}

func (s *Server) SetTemplateProviderRef(ctx context.Context, req coreapi.SetTemplateProviderRefRequestObject) (coreapi.SetTemplateProviderRefResponseObject, error) {
	if _, err := s.core.templates.GetRecord(ctx, s.pool, req.TemplateId.String()); err != nil {
		return nil, templateError(err)
	}
	if err := s.accountMustExist(ctx, req.ProviderAccountId.String()); err != nil {
		return nil, err
	}
	r, err := s.core.templates.SetProviderRef(ctx, req.TemplateId.String(), req.ProviderAccountId.String(), req.Body.ExternalId)
	if err != nil {
		return nil, templateError(err)
	}
	return coreapi.SetTemplateProviderRef200JSONResponse(templateView(r)), nil
}

func (s *Server) DeleteTemplateProviderRef(ctx context.Context, req coreapi.DeleteTemplateProviderRefRequestObject) (coreapi.DeleteTemplateProviderRefResponseObject, error) {
	r, err := s.core.templates.DeleteProviderRef(ctx, req.TemplateId.String(), req.ProviderAccountId.String())
	if err != nil {
		return nil, templateError(err)
	}
	return coreapi.DeleteTemplateProviderRef200JSONResponse(templateView(r)), nil
}
