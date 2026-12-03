package portalapi

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/oapi-codegen/nullable"

	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/portalapi/portalgen"
	"tekmapayamak/internal/tenant"
)

// ListLines implements portalgen.StrictServerInterface: the lines the
// account may send from; isDefault marks the line sendSms uses without a
// sender.
func (s *Server) ListLines(ctx context.Context, _ portalgen.ListLinesRequestObject) (portalgen.ListLinesResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	lister, ok := s.msg.lines.(lines.TenantLister)
	if !ok {
		return nil, errNotImplemented
	}
	ls, err := lister.ListForTenant(ctx, s.msg.db, tid)
	if err != nil {
		return nil, err
	}
	def := ""
	if d, err := s.msg.lines.Default(ctx, s.msg.db, tid, lines.ClassService, lines.TypeSMS); err == nil {
		def = d.ID
	} else if !errors.Is(err, lines.ErrNotFound) {
		return nil, err
	}
	out := portalgen.LineList{Items: make([]portalgen.Line, 0, len(ls)), NextCursor: nullable.NewNullNullable[string]()}
	for _, l := range ls {
		id, err := uuid.Parse(l.ID)
		if err != nil {
			continue
		}
		out.Items = append(out.Items, portalgen.Line{Id: id, Number: l.Number, Type: portalgen.LineType(l.Type),
			Class: portalgen.LineClass(l.Class), Shared: l.Shared || l.TenantID == "", Inbound: l.Inbound,
			Status: portalgen.LineStatus(l.Status), IsDefault: l.ID == def})
	}
	return portalgen.ListLines200JSONResponse(out), nil
}

func msgToLineRequest(r lines.Request) portalgen.LineRequest {
	cl := make([]portalgen.LineRequestChecklistItem, len(r.Checklist))
	for i, it := range r.Checklist {
		cl[i] = portalgen.LineRequestChecklistItem{Key: it.Key, Done: it.Done}
	}
	out := portalgen.LineRequest{Id: uuid.MustParse(r.ID), Kind: portalgen.LineRequestKind(r.Kind),
		PreferredNumber: msgNullString(r.PreferredNumber), Note: msgNullString(r.Note),
		Status: portalgen.LineRequestStatus(r.Status), AdminNote: msgNullString(r.AdminNote), Checklist: cl,
		CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(), Prefix: nullable.NewNullNullable[portalgen.LineRequestPrefix](),
		LineId: nullable.NewNullNullable[uuid.UUID]()}
	if r.Prefix != "" {
		out.Prefix = nullable.NewNullableWithValue(portalgen.LineRequestPrefix(r.Prefix))
	}
	if id, err := uuid.Parse(r.LineID); err == nil {
		out.LineId = nullable.NewNullableWithValue(id)
	}
	return out
}

// ListLineRequests implements portalgen.StrictServerInterface.
func (s *Server) ListLineRequests(ctx context.Context, _ portalgen.ListLineRequestsRequestObject) (portalgen.ListLineRequestsResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	rs, err := s.msg.requests.List(ctx, tid)
	if err != nil {
		return nil, err
	}
	out := portalgen.LineRequestList{Items: make([]portalgen.LineRequest, len(rs)), NextCursor: nullable.NewNullNullable[string]()}
	for i, r := range rs {
		out.Items[i] = msgToLineRequest(r)
	}
	return portalgen.ListLineRequests200JSONResponse(out), nil
}

// tenantFacts reads what a line request depends on: the KYC level and
// whether the account is a company.
func (m *messagingArea) tenantFacts(ctx context.Context, tenantID string) (lines.TenantFacts, error) {
	t, err := m.tenants.Get(ctx, m.db, tenantID)
	if err != nil {
		return lines.TenantFacts{}, err
	}
	f := lines.TenantFacts{KYCLevel: t.KYCLevel}
	if rec, ok := m.tenants.(tenantRecords); ok {
		r, err := rec.GetRecord(ctx, m.db, tenantID)
		if err != nil {
			return lines.TenantFacts{}, err
		}
		f.Company = r.Type == tenant.TypeCompany
		return f, nil
	}
	var typ string
	if err := m.db.QueryRow(ctx, `SELECT type FROM tenants WHERE id = $1`, tenantID).Scan(&typ); err != nil {
		return lines.TenantFacts{}, err
	}
	f.Company = tenant.Type(typ) == tenant.TypeCompany
	return f, nil
}

// CreateLineRequest implements portalgen.StrictServerInterface.
func (s *Server) CreateLineRequest(ctx context.Context, req portalgen.CreateLineRequestRequestObject) (portalgen.CreateLineRequestResponseObject, error) {
	p, err := msgPrincipal(ctx)
	if err != nil {
		return nil, err
	}
	facts, err := s.msg.tenantFacts(ctx, p.TenantID)
	if err != nil {
		return nil, err
	}
	b := req.Body
	in := lines.RequestInput{Kind: lines.RequestKind(b.Kind), PreferredNumber: strOrEmpty(b.PreferredNumber),
		Note: strOrEmpty(b.Note), CreatedBy: p.UserID}
	if b.Prefix != nil {
		in.Prefix = string(*b.Prefix)
	}
	if b.LineId != nil {
		in.LineID = b.LineId.String()
	}
	r, err := s.msg.requests.Create(ctx, p.TenantID, facts, in)
	if err != nil {
		return nil, msgErr(ctx, err, "line")
	}
	return portalgen.CreateLineRequest201JSONResponse(msgToLineRequest(r)), nil
}

// CancelLineRequest implements portalgen.StrictServerInterface.
func (s *Server) CancelLineRequest(ctx context.Context, req portalgen.CancelLineRequestRequestObject) (portalgen.CancelLineRequestResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	r, err := s.msg.requests.Cancel(ctx, tid, req.LineRequestId.String())
	if err != nil {
		return nil, msgErr(ctx, err, "line request")
	}
	return portalgen.CancelLineRequest200JSONResponse(msgToLineRequest(r)), nil
}
