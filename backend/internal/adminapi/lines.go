package adminapi

import (
	"context"
	"errors"
	"strconv"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"tekmapayamak/internal/adminapi/coreapi"
	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/provideraccounts"
	"tekmapayamak/internal/providers"
)

func itoa(i int) string { return strconv.Itoa(i) }

func lineError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, lines.ErrNotFound):
		return httpx.NotFound("line")
	case errors.Is(err, lines.ErrExists):
		return httpx.Conflict("line_exists", "A line with this number exists")
	case errors.Is(err, lines.ErrVoiceInbound):
		return fieldErr("inbound", "invalid_value", "voice lines cannot collect inbound messages")
	case errors.Is(err, lines.ErrInvalidAssignment):
		return httpx.Unprocessable("invalid_assignment", "A dedicated line cannot also be shared")
	case errors.Is(err, lines.ErrInvalidInput):
		return validationFailed(httpx.FieldError{Code: "invalid_value", Message: "invalid input"})
	}
	return err
}

func lineView(r lines.Record) coreapi.Line {
	out := coreapi.Line{
		Id: mustUUID(r.ID), Number: r.Number, Type: coreapi.LineType(r.Type), Class: coreapi.LineClass(r.Class),
		Status: coreapi.LineStatus(r.Status), Shared: r.Shared, Inbound: r.Inbound, TenantId: nullUUID(r.TenantID),
		ProviderAccountIds: make([]openapi_types.UUID, len(r.ProviderAccountIDs)),
		ExpiresAt:          nullTime(r.ExpiresAt), Note: nullString(r.Note), CreatedAt: r.CreatedAt,
	}
	for i, id := range r.ProviderAccountIDs {
		out.ProviderAccountIds[i] = mustUUID(id)
	}
	return out
}

func uuidStrings(in []openapi_types.UUID) []string {
	out := make([]string, len(in))
	for i, u := range in {
		out[i] = u.String()
	}
	return out
}

// checkAccounts refuses unknown provider account ids (422 on field).
func (s *Server) checkAccounts(ctx context.Context, field string, ids []string) error {
	missing, err := s.core.accounts.MissingIDs(ctx, s.pool, ids)
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		for i, id := range ids {
			if id == missing[0] {
				return fieldErr(field+"."+itoa(i), "not_found", "provider account does not exist")
			}
		}
	}
	return nil
}

func (s *Server) ListLines(ctx context.Context, req coreapi.ListLinesRequestObject) (coreapi.ListLinesResponseObject, error) {
	p := req.Params
	after, err := decodeIDCursor(p.Cursor)
	if err != nil {
		return nil, err
	}
	f := lines.Filter{Search: strOrEmpty(p.Q)}
	if p.TenantId != nil {
		f.TenantID = p.TenantId.String()
	}
	if p.ProviderAccountId != nil {
		f.ProviderAccountID = p.ProviderAccountId.String()
	}
	if p.Class != nil {
		f.Class = lines.Class(*p.Class)
	}
	if p.Type != nil {
		f.Type = lines.Type(*p.Type)
	}
	if p.Status != nil {
		f.Status = lines.Status(*p.Status)
	}
	items, next, err := s.core.lines.List(ctx, s.pool, f, pageLimit(p.Limit), after)
	if err != nil {
		return nil, lineError(err)
	}
	out := coreapi.ListLines200JSONResponse{Items: make([]coreapi.Line, len(items)), NextCursor: nullCursor(next)}
	for i, r := range items {
		out.Items[i] = lineView(r)
	}
	return out, nil
}

func (s *Server) CreateLine(ctx context.Context, req coreapi.CreateLineRequestObject) (coreapi.CreateLineResponseObject, error) {
	b := req.Body
	ids := uuidStrings(b.ProviderAccountIds)
	if err := s.checkAccounts(ctx, "providerAccountIds", ids); err != nil {
		return nil, err
	}
	in := lines.CreateInput{Number: b.Number, Type: lines.Type(b.Type), Class: lines.Class(b.Class),
		ProviderAccountIDs: ids, Inbound: b.Inbound, Note: strOrEmpty(b.Note)}
	if b.ExpiresAt != nil {
		in.ExpiresAt = *b.ExpiresAt
	}
	r, err := s.core.lines.Create(ctx, in)
	if err != nil {
		return nil, lineError(err)
	}
	return coreapi.CreateLine201JSONResponse(lineView(r)), nil
}

func (s *Server) GetLine(ctx context.Context, req coreapi.GetLineRequestObject) (coreapi.GetLineResponseObject, error) {
	r, err := s.core.lines.GetRecord(ctx, s.pool, req.LineId.String())
	if err != nil {
		return nil, lineError(err)
	}
	return coreapi.GetLine200JSONResponse(lineView(r)), nil
}

func (s *Server) UpdateLine(ctx context.Context, req coreapi.UpdateLineRequestObject) (coreapi.UpdateLineResponseObject, error) {
	b := req.Body
	p := lines.Patch{Inbound: b.Inbound}
	if b.Class != nil {
		c := lines.Class(*b.Class)
		p.Class = &c
	}
	if b.Status != nil {
		st := lines.Status(*b.Status)
		p.Status = &st
	}
	if b.ProviderAccountIds != nil {
		p.ProviderAccountIDs = uuidStrings(*b.ProviderAccountIds)
		if err := s.checkAccounts(ctx, "providerAccountIds", p.ProviderAccountIDs); err != nil {
			return nil, err
		}
	}
	if e := optional(b.ExpiresAt); e.Set {
		if e.Null {
			p.ClearExpiresAt = true
		} else {
			t := e.Value
			p.ExpiresAt = &t
		}
	}
	if n := optional(b.Note); n.Set {
		if n.Null {
			p.ClearNote = true
		} else {
			p.Note = &n.Value
		}
	}
	r, err := s.core.lines.Update(ctx, req.LineId.String(), p)
	if err != nil {
		return nil, lineError(err)
	}
	return coreapi.UpdateLine200JSONResponse(lineView(r)), nil
}

func (s *Server) AssignLine(ctx context.Context, req coreapi.AssignLineRequestObject) (coreapi.AssignLineResponseObject, error) {
	tid := ""
	if t := optional(req.Body.TenantId); t.Set && !t.Null {
		tid = t.Value.String()
		if req.Body.Shared {
			return nil, lineError(lines.ErrInvalidAssignment)
		}
		ok, err := s.core.tenants.Exists(ctx, s.pool, tid)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, httpx.NotFound("tenant")
		}
	}
	r, err := s.core.lines.Assign(ctx, req.LineId.String(), tid, req.Body.Shared)
	if err != nil {
		return nil, lineError(err)
	}
	return coreapi.AssignLine200JSONResponse(lineView(r)), nil
}

func lineTypeOf(t providers.LineType) lines.Type {
	if t == providers.LineVoice {
		return lines.TypeVoice
	}
	return lines.TypeSMS
}

func syncItems(in []lines.SyncItem) []coreapi.LineSyncItem {
	out := make([]coreapi.LineSyncItem, len(in))
	for i, it := range in {
		out[i] = coreapi.LineSyncItem{Number: it.Number, Type: coreapi.LineType(it.Type), LineId: nullUUID(it.LineID)}
	}
	return out
}

func (s *Server) SyncProviderLines(ctx context.Context, req coreapi.SyncProviderLinesRequestObject) (coreapi.SyncProviderLinesResponseObject, error) {
	_, a, err := s.core.accounts.Adapter(ctx, s.core.manager, req.ProviderAccountId.String())
	if err != nil {
		return nil, accountError(err)
	}
	in, ok := a.(providers.AccountInspector)
	if !ok {
		return nil, httpx.Unprocessable("not_supported", "This provider kind cannot list its lines")
	}
	cctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	ups, err := in.Lines(cctx)
	if err != nil {
		return nil, providerError(err)
	}
	up := make([]lines.UpstreamLine, len(ups))
	for i, l := range ups {
		up[i] = lines.UpstreamLine{Number: l.Number, Type: lineTypeOf(l.Type)}
	}
	dry := req.Body.DryRun != nil && *req.Body.DryRun
	res, err := s.core.lines.Sync(ctx, req.ProviderAccountId.String(), up, lines.Class(req.Body.DefaultClass), dry)
	if err != nil {
		return nil, lineError(err)
	}
	return coreapi.SyncProviderLines200JSONResponse{
		ProviderAccountId: req.ProviderAccountId, DryRun: dry,
		Created: syncItems(res.Created), Linked: syncItems(res.Linked), Missing: syncItems(res.Missing), Unchanged: res.Unchanged,
	}, nil
}

// providerError is 502 provider_error with the class and code.
func providerError(err error) *httpx.Error {
	pe := providers.AsError(err)
	return &httpx.Error{Status: 502, Code: "provider_error", Title: "Provider call failed",
		Detail: "class " + string(pe.Class) + ", code " + pe.Code}
}

var _ = provideraccounts.ErrNotFound
