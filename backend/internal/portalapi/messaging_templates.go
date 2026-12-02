package portalapi

import (
	"context"

	"github.com/google/uuid"
	"github.com/oapi-codegen/nullable"

	"tekmapayamak/internal/portalapi/portalgen"
	"tekmapayamak/internal/templates"
)

func msgToTemplate(r templates.Record) portalgen.Template {
	t := portalgen.Template{Id: uuid.MustParse(r.ID), Kind: portalgen.TemplateKind(r.Kind), Title: msgNullString(r.Title),
		Body: r.Body, ParamCount: r.ParamCount, Status: portalgen.TemplateStatus(r.Status), CreatedAt: r.CreatedAt.UTC(),
		ReviewNote: nullable.NewNullNullable[string]()}
	if r.Status == templates.StatusRejected && r.RejectReason != "" {
		t.ReviewNote = nullable.NewNullableWithValue(r.RejectReason)
	}
	return t
}

// ListTemplates implements portalgen.StrictServerInterface.
func (s *Server) ListTemplates(ctx context.Context, _ portalgen.ListTemplatesRequestObject) (portalgen.ListTemplatesResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	recs, err := s.msg.templates.ListForPortal(ctx, s.msg.db, tid)
	if err != nil {
		return nil, err
	}
	out := portalgen.TemplateList{Items: make([]portalgen.Template, len(recs)), NextCursor: nullable.NewNullNullable[string]()}
	for i, r := range recs {
		out.Items[i] = msgToTemplate(r)
	}
	return portalgen.ListTemplates200JSONResponse(out), nil
}

// CreateTemplate implements portalgen.StrictServerInterface: a pending
// template an admin reviews.
func (s *Server) CreateTemplate(ctx context.Context, req portalgen.CreateTemplateRequestObject) (portalgen.CreateTemplateResponseObject, error) {
	p, err := msgPrincipal(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	r, err := s.msg.templates.RequestByCustomer(ctx, p.TenantID, templates.Kind(b.Kind), strOrEmpty(b.Title), b.Body, p.UserID)
	if err != nil {
		return nil, msgErr(ctx, err, "template")
	}
	return portalgen.CreateTemplate201JSONResponse(msgToTemplate(r)), nil
}

// GetTemplate implements portalgen.StrictServerInterface.
func (s *Server) GetTemplate(ctx context.Context, req portalgen.GetTemplateRequestObject) (portalgen.GetTemplateResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	r, err := s.msg.templates.GetForTenant(ctx, s.msg.db, tid, req.TemplateId.String())
	if err != nil {
		return nil, msgErr(ctx, err, "template")
	}
	return portalgen.GetTemplate200JSONResponse(msgToTemplate(r)), nil
}
