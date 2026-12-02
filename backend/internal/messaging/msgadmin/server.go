package msgadmin

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oapi-codegen/nullable"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/inbound"
	"tekmapayamak/internal/messaging"
	"tekmapayamak/internal/messaging/msgadmin/msgadmingen"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/provideraccounts"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/routing"
	"tekmapayamak/internal/webhooks"
)

// MaxBodyBytes bounds admin request bodies.
const MaxBodyBytes = 1 << 20

// Server implements msgadmingen.StrictServerInterface.
type Server struct {
	Messages *messaging.Service
	Inbound  *inbound.Service
	Webhooks *webhooks.Service
	Circuits *routing.Circuits
	Rules    routing.RuleStore
	Accounts provideraccounts.Store
	DB       *pgxpool.Pool
	Log      *slog.Logger
	Clock    clock.Clock
}

var _ msgadmingen.StrictServerInterface = (*Server)(nil)

func (s *Server) now() time.Time {
	if s.Clock == nil {
		return time.Now().UTC()
	}
	return s.Clock.Now().UTC()
}

// audited runs a mutation in one transaction with its audit log entry
// (actor from ctx: the admin session, set by the Admin API gate). Every
// mutating operation of this API is audited, here or in the service method
// it calls (messaging cancel/resolve, webhooks).
func (s *Server) audited(ctx context.Context, fn func(tx pgx.Tx) (audit.Entry, error)) error {
	return db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		e, err := fn(tx)
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, s.now(), e)
	})
}

// Mount registers the routes on r (inside the authenticated /admin/v1
// group). Every operation is authorized by OperationPermissions; an
// operation missing from it is refused (fail closed).
func (s *Server) Mount(r chi.Router) {
	reqErr := httpx.RequestErrorHandler(s.Log, MaxBodyBytes)
	strict := msgadmingen.NewStrictHandlerWithOptions(s, []msgadmingen.StrictMiddlewareFunc{authorize},
		msgadmingen.StrictHTTPServerOptions{RequestErrorHandlerFunc: reqErr, ResponseErrorHandlerFunc: httpx.ResponseErrorHandler(s.Log)})
	r.Group(func(r chi.Router) {
		r.Use(func(next http.Handler) http.Handler { return http.MaxBytesHandler(next, MaxBodyBytes) })
		msgadmingen.HandlerWithOptions(strict, msgadmingen.ChiServerOptions{BaseRouter: r, ErrorHandlerFunc: reqErr})
	})
}

// authorize enforces OperationPermissions (iam contract: 401 without an
// admin, 403 forbidden naming the permission).
func authorize(f msgadmingen.StrictHandlerFunc, op string) msgadmingen.StrictHandlerFunc {
	perm, known := OperationPermissions[op]
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, req any) (any, error) {
		admin, ok := iam.AdminFrom(ctx)
		if !ok {
			return nil, httpx.Unauthorized()
		}
		if !known || !admin.Has(perm) {
			e := httpx.Forbidden()
			if known {
				e.Detail = "missing permission " + string(perm)
			}
			return nil, e
		}
		return f(ctx, w, r, req)
	}
}

func actor(ctx context.Context) string {
	a, _ := iam.AdminFrom(ctx)
	return a.ID
}

func unprocessable(code, title string) *httpx.Error {
	return &httpx.Error{Status: http.StatusUnprocessableEntity, Code: code, Title: title}
}

// mapErr turns domain errors into problems.
func mapErr(err error, what string) error {
	var he *httpx.Error
	var cre *messaging.ContentRuleError
	switch {
	case errors.As(err, &he):
		return he
	case errors.Is(err, messaging.ErrNotFound), errors.Is(err, webhooks.ErrNotFound), errors.Is(err, routing.ErrRuleNotFound):
		return httpx.NotFound(what)
	case errors.Is(err, messaging.ErrInvalidCursor), errors.Is(err, webhooks.ErrInvalidCursor):
		return httpx.BadRequest(httpx.CodeInvalidRequest, "Invalid cursor")
	case errors.Is(err, messaging.ErrInvalidMSISDN):
		return &httpx.Error{Status: http.StatusUnprocessableEntity, Code: messaging.CodeValidation, Title: "Validation failed",
			Fields: []httpx.FieldError{{Field: "msisdn", Code: "invalid_number", Message: "not an Iranian mobile number"}}}
	case errors.As(err, &cre):
		return &httpx.Error{Status: http.StatusUnprocessableEntity, Code: messaging.CodeValidation, Title: "Validation failed",
			Fields: []httpx.FieldError{{Field: cre.Field, Code: cre.Code, Message: cre.Message}}}
	case isUnknownReference(err):
		return unknownReference(err)
	case errors.Is(err, messaging.ErrInvalidContentRule), errors.Is(err, routing.ErrInvalidRule), errors.Is(err, webhooks.ErrInvalidInput):
		return &httpx.Error{Status: http.StatusUnprocessableEntity, Code: messaging.CodeValidation, Title: "Validation failed", Detail: err.Error()}
	case errors.Is(err, webhooks.ErrInvalidURL):
		return unprocessable("invalid_url", "Webhook URL is not allowed")
	case errors.Is(err, webhooks.ErrInvalidEvents):
		return unprocessable("invalid_events", "Unknown or empty webhook events")
	case errors.Is(err, webhooks.ErrEndpointDisabled):
		return httpx.Conflict("endpoint_disabled", "Webhook endpoint is disabled")
	}
	return err
}

// isUnknownReference reports whether err is a foreign key violation on a
// tenant or provider account reference: the request named a tenantId or
// accountId that does not exist (e.g. an opt-out, webhook endpoint or
// routing rule for an unknown tenant). Other foreign key violations are
// internal errors and stay 500.
func isUnknownReference(err error) bool {
	c, ok := db.ForeignKeyViolation(err)
	return ok && (strings.HasSuffix(c, "_tenant_id_fkey") || strings.HasSuffix(c, "_account_id_fkey"))
}

// unknownReference is the 422 answer for isUnknownReference errors.
func unknownReference(err error) error {
	c, _ := db.ForeignKeyViolation(err)
	f := httpx.FieldError{Field: "tenantId", Code: "unknown_tenant", Message: "no tenant has this id"}
	if strings.HasSuffix(c, "_account_id_fkey") {
		f = httpx.FieldError{Field: "accountId", Code: "unknown_account", Message: "no provider account has this id"}
	}
	return &httpx.Error{Status: http.StatusUnprocessableEntity, Code: messaging.CodeValidation, Title: "Validation failed",
		Fields: []httpx.FieldError{f}}
}

func uid(s string) uuid.UUID {
	u, _ := uuid.Parse(s)
	return u
}

func nstr(s string) nullable.Nullable[string] {
	if s == "" {
		return nullable.NewNullNullable[string]()
	}
	return nullable.NewNullableWithValue(s)
}

func nuuid(s string) nullable.Nullable[uuid.UUID] {
	u, err := uuid.Parse(s)
	if err != nil {
		return nullable.NewNullNullable[uuid.UUID]()
	}
	return nullable.NewNullableWithValue(u)
}

func ntime(t *time.Time) nullable.Nullable[time.Time] {
	if t == nil {
		return nullable.NewNullNullable[time.Time]()
	}
	return nullable.NewNullableWithValue(*t)
}

func optUUID(u *uuid.UUID) string {
	if u == nil {
		return ""
	}
	return u.String()
}

// ---- messages

func toAdminMessage(m *messaging.Message) msgadmingen.AdminMessage {
	tried := make([]uuid.UUID, 0, len(m.TriedAccounts))
	for _, t := range m.TriedAccounts {
		tried = append(tried, uid(t))
	}
	return msgadmingen.AdminMessage{Id: uid(m.ID), RequestId: uid(m.RequestID), TenantId: uid(m.TenantID),
		Recipient: m.MSISDN, Sender: m.LineNumber, Status: msgadmingen.MessageStatus(m.Status),
		TrafficClass: msgadmingen.TrafficClass(m.Class), Parts: m.Parts, Encoding: msgadmingen.Encoding(m.Encoding.String()),
		AccountId: nuuid(m.AccountID), TriedAccountIds: tried, Attempts: m.Attempts,
		ProviderBatchRef: nstr(m.BatchRef), ProviderRef: nstr(m.ProviderRef), ErrorCode: nstr(m.ErrorCode),
		ErrorMessage: nstr(m.ErrorMessage), PriceNet: int64(m.Price.Net), PriceVat: int64(m.Price.VAT),
		PriceLevy: int64(m.Price.Levy), PriceGross: int64(m.Price.Gross()), Cost: int64(m.Cost),
		ChargeState: msgadmingen.ChargeState(m.ChargeState), Sandbox: !m.Live, CreatedAt: m.CreatedAt,
		StatusAt: m.StatusAt, SubmittedAt: ntime(m.SubmittedAt), FinalAt: ntime(m.FinalAt)}
}

func toMessageList(msgs []*messaging.Message, next string) msgadmingen.AdminMessageList {
	out := msgadmingen.AdminMessageList{Items: make([]msgadmingen.AdminMessage, len(msgs)), NextCursor: nstr(next)}
	for i, m := range msgs {
		out.Items[i] = toAdminMessage(m)
	}
	return out
}

// ListMessages implements msgadmingen.StrictServerInterface.
func (s *Server) ListMessages(ctx context.Context, req msgadmingen.ListMessagesRequestObject) (msgadmingen.ListMessagesResponseObject, error) {
	q := req.Params
	f := messaging.MessageFilter{TenantID: optUUID(q.TenantId), RequestID: optUUID(q.RequestId), AccountID: optUUID(q.AccountId),
		From: q.From, To: q.To}
	if q.Recipient != nil {
		f.Recipient = *q.Recipient
	}
	if q.Status != nil {
		if !q.Status.Valid() {
			return nil, messaging.InvalidQueryParam("status", "invalid_value", "unknown message status")
		}
		f.Status = providers.Status(*q.Status)
	}
	pg, err := messaging.PageOf(q.Cursor, q.Limit)
	if err != nil {
		return nil, err
	}
	msgs, next, err := s.Messages.ListMessages(ctx, f, pg)
	if err != nil {
		return nil, mapErr(err, "message")
	}
	return msgadmingen.ListMessages200JSONResponse(toMessageList(msgs, next)), nil
}

// ListAmbiguousMessages implements msgadmingen.StrictServerInterface.
func (s *Server) ListAmbiguousMessages(ctx context.Context, req msgadmingen.ListAmbiguousMessagesRequestObject) (msgadmingen.ListAmbiguousMessagesResponseObject, error) {
	q := req.Params
	pg, err := messaging.PageOf(q.Cursor, q.Limit)
	if err != nil {
		return nil, err
	}
	msgs, next, err := s.Messages.ListMessages(ctx, messaging.MessageFilter{TenantID: optUUID(q.TenantId),
		AccountID: optUUID(q.AccountId), Status: providers.StatusAmbiguous}, pg)
	if err != nil {
		return nil, mapErr(err, "message")
	}
	return msgadmingen.ListAmbiguousMessages200JSONResponse(toMessageList(msgs, next)), nil
}

// GetMessage implements msgadmingen.StrictServerInterface.
func (s *Server) GetMessage(ctx context.Context, req msgadmingen.GetMessageRequestObject) (msgadmingen.GetMessageResponseObject, error) {
	m, err := s.Messages.GetMessage(ctx, "", req.MessageId.String())
	if err != nil {
		return nil, mapErr(err, "message")
	}
	evs, err := s.Messages.Events(ctx, m.ID)
	if err != nil {
		return nil, err
	}
	body, ok, err := s.Messages.BodyOf(ctx, m)
	if err != nil {
		return nil, err
	}
	out := msgadmingen.AdminMessageDetail{Message: toAdminMessage(m), Events: make([]msgadmingen.MessageEvent, len(evs)),
		Body: nullable.NewNullNullable[string]()}
	if ok {
		out.Body = nullable.NewNullableWithValue(body)
	}
	for i, e := range evs {
		ev := msgadmingen.MessageEvent{Id: e.ID, ToStatus: msgadmingen.MessageStatus(e.To), Source: e.Source,
			RawCode: nstr(e.RawCode), Detail: nstr(e.Detail), At: e.At, FromStatus: nullable.NewNullNullable[msgadmingen.MessageStatus]()}
		if e.From != "" {
			ev.FromStatus = nullable.NewNullableWithValue(msgadmingen.MessageStatus(e.From))
		}
		out.Events[i] = ev
	}
	return msgadmingen.GetMessage200JSONResponse(out), nil
}

// ResolveAmbiguousMessage implements msgadmingen.StrictServerInterface.
func (s *Server) ResolveAmbiguousMessage(ctx context.Context, req msgadmingen.ResolveAmbiguousMessageRequestObject) (msgadmingen.ResolveAmbiguousMessageResponseObject, error) {
	if req.Body == nil {
		return nil, httpx.BadRequest(httpx.CodeInvalidJSON, "Invalid JSON body")
	}
	note := ""
	if req.Body.Note != nil {
		note = *req.Body.Note
	}
	m, err := s.Messages.ResolveAmbiguous(ctx, req.MessageId.String(), messaging.Resolution(req.Body.Decision), note, actor(ctx))
	if err != nil {
		return nil, mapErr(err, "message")
	}
	return msgadmingen.ResolveAmbiguousMessage200JSONResponse(toAdminMessage(m)), nil
}

func toAdminRequest(r messaging.RequestSummary) msgadmingen.AdminMessageRequest {
	out := msgadmingen.AdminMessageRequest{Id: uid(r.ID), TenantId: uid(r.TenantID), ApiKeyId: nuuid(r.APIKeyID),
		Source: msgadmingen.RequestSource(r.Source), Kind: msgadmingen.RequestKind(r.Kind),
		TrafficClass: msgadmingen.TrafficClass(r.Class), Sender: r.LineNumber, Sandbox: !r.Live,
		Body: nullable.NewNullNullable[string](), TemplateId: nuuid(r.TemplateID), ClientRef: nstr(r.ClientRef),
		Flagged: r.Flagged, SendAt: ntime(r.SendAt), CanceledAt: ntime(r.CanceledAt), Recipients: r.Created(),
		Rejected: r.RejectedTotal, HoldAmount: int64(r.HoldAmount), StatusCounts: r.StatusCounts, CreatedAt: r.CreatedAt}
	if r.Kind != messaging.KindOTP && r.Body != "" { // OTP texts carry codes
		out.Body = nullable.NewNullableWithValue(r.Body)
	}
	if out.StatusCounts == nil {
		out.StatusCounts = map[string]int{}
	}
	return out
}

// ListMessageRequests implements msgadmingen.StrictServerInterface.
func (s *Server) ListMessageRequests(ctx context.Context, req msgadmingen.ListMessageRequestsRequestObject) (msgadmingen.ListMessageRequestsResponseObject, error) {
	q := req.Params
	pg, err := messaging.PageOf(q.Cursor, q.Limit)
	if err != nil {
		return nil, err
	}
	rs, next, err := s.Messages.ListRequests(ctx, messaging.RequestFilter{TenantID: optUUID(q.TenantId), From: q.From, To: q.To},
		pg)
	if err != nil {
		return nil, mapErr(err, "message request")
	}
	out := msgadmingen.AdminMessageRequestList{Items: make([]msgadmingen.AdminMessageRequest, len(rs)), NextCursor: nstr(next)}
	for i, r := range rs {
		out.Items[i] = toAdminRequest(r)
	}
	return msgadmingen.ListMessageRequests200JSONResponse(out), nil
}

// GetMessageRequest implements msgadmingen.StrictServerInterface.
func (s *Server) GetMessageRequest(ctx context.Context, req msgadmingen.GetMessageRequestRequestObject) (msgadmingen.GetMessageRequestResponseObject, error) {
	r, counts, err := s.Messages.GetRequest(ctx, "", req.RequestId.String())
	if err != nil {
		return nil, mapErr(err, "message request")
	}
	return msgadmingen.GetMessageRequest200JSONResponse(toAdminRequest(messaging.RequestSummary{Request: r, StatusCounts: counts})), nil
}

// CancelMessageRequest implements msgadmingen.StrictServerInterface.
func (s *Server) CancelMessageRequest(ctx context.Context, req msgadmingen.CancelMessageRequestRequestObject) (msgadmingen.CancelMessageRequestResponseObject, error) {
	n, err := s.Messages.CancelRequest(ctx, "", req.RequestId.String(), "admin:"+actor(ctx))
	if err != nil {
		return nil, mapErr(err, "message request")
	}
	return msgadmingen.CancelMessageRequest200JSONResponse(msgadmingen.CancelResult{RequestId: req.RequestId, Canceled: n}), nil
}

// ListInboundMessages implements msgadmingen.StrictServerInterface.
func (s *Server) ListInboundMessages(ctx context.Context, req msgadmingen.ListInboundMessagesRequestObject) (msgadmingen.ListInboundMessagesResponseObject, error) {
	q := req.Params
	f := inbound.Filter{TenantID: optUUID(q.TenantId), From: q.From, To: q.To}
	if q.Line != nil {
		f.Line = *q.Line
	}
	pg, err := messaging.PageOf(q.Cursor, q.Limit)
	if err != nil {
		return nil, err
	}
	items, next, err := s.Inbound.List(ctx, f, pg)
	if err != nil {
		return nil, mapErr(err, "inbound message")
	}
	out := msgadmingen.AdminInboundMessageList{Items: make([]msgadmingen.AdminInboundMessage, len(items)), NextCursor: nstr(next)}
	for i, m := range items {
		out.Items[i] = msgadmingen.AdminInboundMessage{Id: uid(m.ID), AccountId: uid(m.AccountID), Line: m.Line,
			TenantId: nuuid(m.TenantID), From: m.From, Text: m.Text, Keyword: nstr(m.Keyword), ReceivedAt: m.ReceivedAt,
			CreatedAt: m.CreatedAt}
	}
	return msgadmingen.ListInboundMessages200JSONResponse(out), nil
}

// ---- blacklist / opt-outs

func toBlacklist(e messaging.BlacklistEntry) msgadmingen.BlacklistEntry {
	return msgadmingen.BlacklistEntry{Msisdn: e.MSISDN, Reason: nstr(e.Reason), Source: e.Source, CreatedAt: e.CreatedAt}
}

// ListBlacklist implements msgadmingen.StrictServerInterface.
func (s *Server) ListBlacklist(ctx context.Context, req msgadmingen.ListBlacklistRequestObject) (msgadmingen.ListBlacklistResponseObject, error) {
	q := req.Params
	prefix := ""
	if q.Msisdn != nil {
		prefix = *q.Msisdn
	}
	pg, err := messaging.PageOf(q.Cursor, q.Limit)
	if err != nil {
		return nil, err
	}
	es, next, err := s.Messages.ListBlacklist(ctx, s.DB, prefix, pg)
	if err != nil {
		return nil, mapErr(err, "blacklist entry")
	}
	out := msgadmingen.BlacklistList{Items: make([]msgadmingen.BlacklistEntry, len(es)), NextCursor: nstr(next)}
	for i, e := range es {
		out.Items[i] = toBlacklist(e)
	}
	return msgadmingen.ListBlacklist200JSONResponse(out), nil
}

// AddBlacklistEntry implements msgadmingen.StrictServerInterface.
func (s *Server) AddBlacklistEntry(ctx context.Context, req msgadmingen.AddBlacklistEntryRequestObject) (msgadmingen.AddBlacklistEntryResponseObject, error) {
	if req.Body == nil {
		return nil, httpx.BadRequest(httpx.CodeInvalidJSON, "Invalid JSON body")
	}
	reason := ""
	if req.Body.Reason != nil {
		reason = *req.Body.Reason
	}
	var e messaging.BlacklistEntry
	err := s.audited(ctx, func(tx pgx.Tx) (audit.Entry, error) {
		var err error
		e, err = s.Messages.AddBlacklist(ctx, tx, req.Body.Msisdn, reason, "admin", actor(ctx))
		return audit.Entry{Action: "blacklist.add", EntityType: "blacklist_entry", EntityID: e.MSISDN,
			After: map[string]any{"msisdn": e.MSISDN, "reason": e.Reason, "source": e.Source}}, err
	})
	if err != nil {
		return nil, mapErr(err, "blacklist entry")
	}
	return msgadmingen.AddBlacklistEntry201JSONResponse(toBlacklist(e)), nil
}

// RemoveBlacklistEntry implements msgadmingen.StrictServerInterface.
func (s *Server) RemoveBlacklistEntry(ctx context.Context, req msgadmingen.RemoveBlacklistEntryRequestObject) (msgadmingen.RemoveBlacklistEntryResponseObject, error) {
	err := s.audited(ctx, func(tx pgx.Tx) (audit.Entry, error) {
		n, _ := msisdn.Normalize(req.Msisdn)
		return audit.Entry{Action: "blacklist.remove", EntityType: "blacklist_entry", EntityID: n,
			Before: map[string]any{"msisdn": n}}, s.Messages.RemoveBlacklist(ctx, tx, req.Msisdn)
	})
	if err != nil {
		return nil, mapErr(err, "blacklist entry")
	}
	return msgadmingen.RemoveBlacklistEntry204Response{}, nil
}

func toOptout(o messaging.OptOut) msgadmingen.Optout {
	return msgadmingen.Optout{TenantId: uid(o.TenantID), Msisdn: o.MSISDN, Source: o.Source, CreatedAt: o.CreatedAt}
}

// ListOptouts implements msgadmingen.StrictServerInterface.
func (s *Server) ListOptouts(ctx context.Context, req msgadmingen.ListOptoutsRequestObject) (msgadmingen.ListOptoutsResponseObject, error) {
	q := req.Params
	number := ""
	if q.Msisdn != nil {
		number = *q.Msisdn
	}
	pg, err := messaging.PageOf(q.Cursor, q.Limit)
	if err != nil {
		return nil, err
	}
	os, next, err := s.Messages.ListOptOuts(ctx, s.DB, optUUID(q.TenantId), number, pg)
	if err != nil {
		return nil, mapErr(err, "opt-out")
	}
	out := msgadmingen.OptoutList{Items: make([]msgadmingen.Optout, len(os)), NextCursor: nstr(next)}
	for i, o := range os {
		out.Items[i] = toOptout(o)
	}
	return msgadmingen.ListOptouts200JSONResponse(out), nil
}

// AddOptout implements msgadmingen.StrictServerInterface.
func (s *Server) AddOptout(ctx context.Context, req msgadmingen.AddOptoutRequestObject) (msgadmingen.AddOptoutResponseObject, error) {
	if req.Body == nil {
		return nil, httpx.BadRequest(httpx.CodeInvalidJSON, "Invalid JSON body")
	}
	var o messaging.OptOut
	err := s.audited(ctx, func(tx pgx.Tx) (audit.Entry, error) {
		var err error
		o, err = s.Messages.AddOptOut(ctx, tx, req.Body.TenantId.String(), req.Body.Msisdn, "admin")
		return audit.Entry{Action: "optout.add", EntityType: "optout", EntityID: o.TenantID + "/" + o.MSISDN,
			After: map[string]any{"tenantId": o.TenantID, "msisdn": o.MSISDN, "source": o.Source}}, err
	})
	if err != nil {
		return nil, mapErr(err, "opt-out")
	}
	return msgadmingen.AddOptout201JSONResponse(toOptout(o)), nil
}

// RemoveOptout implements msgadmingen.StrictServerInterface.
func (s *Server) RemoveOptout(ctx context.Context, req msgadmingen.RemoveOptoutRequestObject) (msgadmingen.RemoveOptoutResponseObject, error) {
	err := s.audited(ctx, func(tx pgx.Tx) (audit.Entry, error) {
		n, _ := msisdn.Normalize(req.Msisdn)
		tenantID := req.TenantId.String()
		return audit.Entry{Action: "optout.remove", EntityType: "optout", EntityID: tenantID + "/" + n,
			Before: map[string]any{"tenantId": tenantID, "msisdn": n}}, s.Messages.RemoveOptOut(ctx, tx, tenantID, req.Msisdn)
	})
	if err != nil {
		return nil, mapErr(err, "opt-out")
	}
	return msgadmingen.RemoveOptout204Response{}, nil
}

// ---- content rules

func toContentRule(r messaging.ContentRuleRecord) msgadmingen.ContentRule {
	return msgadmingen.ContentRule{Id: uid(r.ID), Name: r.Name, Pattern: r.Pattern, Match: msgadmingen.ContentRuleMatch(r.Match),
		Action: msgadmingen.ContentRuleAction(r.Action), Scope: msgadmingen.ContentRuleScope(r.Scope), Enabled: r.Enabled,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

// ListContentRules implements msgadmingen.StrictServerInterface.
func (s *Server) ListContentRules(ctx context.Context, _ msgadmingen.ListContentRulesRequestObject) (msgadmingen.ListContentRulesResponseObject, error) {
	rs, err := s.Messages.ListContentRuleRecords(ctx, s.DB)
	if err != nil {
		return nil, err
	}
	out := msgadmingen.ContentRuleList{Items: make([]msgadmingen.ContentRule, len(rs)), NextCursor: nullable.NewNullNullable[string]()}
	for i, r := range rs {
		out.Items[i] = toContentRule(r)
	}
	return msgadmingen.ListContentRules200JSONResponse(out), nil
}

// CreateContentRule implements msgadmingen.StrictServerInterface.
func (s *Server) CreateContentRule(ctx context.Context, req msgadmingen.CreateContentRuleRequestObject) (msgadmingen.CreateContentRuleResponseObject, error) {
	b := req.Body
	if b == nil {
		return nil, httpx.BadRequest(httpx.CodeInvalidJSON, "Invalid JSON body")
	}
	enabled := b.Enabled == nil || *b.Enabled
	var r messaging.ContentRuleRecord
	err := s.audited(ctx, func(tx pgx.Tx) (audit.Entry, error) {
		var err error
		r, err = s.Messages.CreateContentRule(ctx, tx, messaging.ContentRule{Name: b.Name, Pattern: b.Pattern,
			Match: string(b.Match), Action: string(b.Action), Scope: string(b.Scope), Enabled: enabled})
		return audit.Entry{Action: "content_rule.create", EntityType: "content_rule", EntityID: r.ID, After: r.ContentRule}, err
	})
	if err != nil {
		return nil, mapErr(err, "content rule")
	}
	return msgadmingen.CreateContentRule201JSONResponse(toContentRule(r)), nil
}

// UpdateContentRule implements msgadmingen.StrictServerInterface.
func (s *Server) UpdateContentRule(ctx context.Context, req msgadmingen.UpdateContentRuleRequestObject) (msgadmingen.UpdateContentRuleResponseObject, error) {
	b := req.Body
	if b == nil {
		return nil, httpx.BadRequest(httpx.CodeInvalidJSON, "Invalid JSON body")
	}
	p := messaging.ContentRulePatch{Name: b.Name, Pattern: b.Pattern, Enabled: b.Enabled}
	if b.Match != nil {
		v := string(*b.Match)
		p.Match = &v
	}
	if b.Action != nil {
		v := string(*b.Action)
		p.Action = &v
	}
	if b.Scope != nil {
		v := string(*b.Scope)
		p.Scope = &v
	}
	var r messaging.ContentRuleRecord
	err := s.audited(ctx, func(tx pgx.Tx) (audit.Entry, error) {
		before, err := s.contentRule(ctx, tx, req.RuleId.String())
		if err != nil {
			return audit.Entry{}, err
		}
		r, err = s.Messages.UpdateContentRule(ctx, tx, req.RuleId.String(), p)
		return audit.Entry{Action: "content_rule.update", EntityType: "content_rule", EntityID: r.ID,
			Before: before.ContentRule, After: r.ContentRule}, err
	})
	if err != nil {
		return nil, mapErr(err, "content rule")
	}
	return msgadmingen.UpdateContentRule200JSONResponse(toContentRule(r)), nil
}

// DeleteContentRule implements msgadmingen.StrictServerInterface.
func (s *Server) DeleteContentRule(ctx context.Context, req msgadmingen.DeleteContentRuleRequestObject) (msgadmingen.DeleteContentRuleResponseObject, error) {
	err := s.audited(ctx, func(tx pgx.Tx) (audit.Entry, error) {
		before, err := s.contentRule(ctx, tx, req.RuleId.String())
		if err != nil {
			return audit.Entry{}, err
		}
		return audit.Entry{Action: "content_rule.delete", EntityType: "content_rule", EntityID: before.ID,
			Before: before.ContentRule}, s.Messages.DeleteContentRule(ctx, tx, req.RuleId.String())
	})
	if err != nil {
		return nil, mapErr(err, "content rule")
	}
	return msgadmingen.DeleteContentRule204Response{}, nil
}

// contentRule loads one rule (messaging.ErrNotFound when absent).
func (s *Server) contentRule(ctx context.Context, q db.Querier, id string) (messaging.ContentRuleRecord, error) {
	rs, err := s.Messages.ListContentRuleRecords(ctx, q)
	if err != nil {
		return messaging.ContentRuleRecord{}, err
	}
	for _, r := range rs {
		if r.ID == id {
			return r, nil
		}
	}
	return messaging.ContentRuleRecord{}, messaging.ErrNotFound
}

// ---- routing

var operatorNames = map[msgadmingen.Operator]msisdn.Operator{
	msgadmingen.OperatorMci: msisdn.OperatorMCI, msgadmingen.OperatorIrancell: msisdn.OperatorIrancell,
	msgadmingen.OperatorRightel: msisdn.OperatorRightel, msgadmingen.OperatorMvno: msisdn.OperatorMVNO,
}

func operatorName(o msisdn.Operator) (msgadmingen.Operator, bool) {
	for k, v := range operatorNames {
		if v == o {
			return k, true
		}
	}
	return "", false
}

func toRule(r routing.Rule) msgadmingen.RoutingRule {
	out := msgadmingen.RoutingRule{Id: uid(r.ID), Name: r.Name, Priority: r.Priority, TenantId: nuuid(r.TenantID),
		TrafficClass: nullable.NewNullNullable[msgadmingen.TrafficClass](), Operator: nullable.NewNullNullable[msgadmingen.Operator](),
		LineNumber: nstr(r.LineNumber), Exclusive: r.Exclusive, Enabled: r.Enabled, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		AccountIds: make([]uuid.UUID, len(r.AccountIDs))}
	if r.TrafficClass != "" {
		out.TrafficClass = nullable.NewNullableWithValue(msgadmingen.TrafficClass(r.TrafficClass))
	}
	if r.Operator != nil {
		if n, ok := operatorName(*r.Operator); ok {
			out.Operator = nullable.NewNullableWithValue(n)
		}
	}
	for i, id := range r.AccountIDs {
		out.AccountIds[i] = uid(id)
	}
	return out
}

func uuidStrings(us []uuid.UUID) []string {
	out := make([]string, len(us))
	for i, u := range us {
		out[i] = u.String()
	}
	return out
}

// checkAccounts refuses rules naming unknown provider accounts.
func (s *Server) checkAccounts(ctx context.Context, ids []string) error {
	for _, id := range ids {
		if _, err := s.Accounts.Get(ctx, s.DB, id); errors.Is(err, provideraccounts.ErrNotFound) {
			return unprocessable("unknown_account", "Unknown provider account "+id)
		} else if err != nil {
			return err
		}
	}
	return nil
}

// ListRoutingRules implements msgadmingen.StrictServerInterface.
func (s *Server) ListRoutingRules(ctx context.Context, _ msgadmingen.ListRoutingRulesRequestObject) (msgadmingen.ListRoutingRulesResponseObject, error) {
	rs, err := s.Rules.List(ctx, s.DB)
	if err != nil {
		return nil, err
	}
	out := msgadmingen.RoutingRuleList{Items: make([]msgadmingen.RoutingRule, len(rs)), NextCursor: nullable.NewNullNullable[string]()}
	for i, r := range rs {
		out.Items[i] = toRule(r)
	}
	return msgadmingen.ListRoutingRules200JSONResponse(out), nil
}

// CreateRoutingRule implements msgadmingen.StrictServerInterface.
func (s *Server) CreateRoutingRule(ctx context.Context, req msgadmingen.CreateRoutingRuleRequestObject) (msgadmingen.CreateRoutingRuleResponseObject, error) {
	b := req.Body
	if b == nil {
		return nil, httpx.BadRequest(httpx.CodeInvalidJSON, "Invalid JSON body")
	}
	in := routing.RuleInput{Name: b.Name, Priority: b.Priority, TenantID: optUUID(b.TenantId),
		AccountIDs: uuidStrings(b.AccountIds), Exclusive: b.Exclusive != nil && *b.Exclusive, Enabled: b.Enabled == nil || *b.Enabled}
	if b.TrafficClass != nil {
		in.TrafficClass = routing.TrafficClass(*b.TrafficClass)
	}
	if b.Operator != nil {
		o := operatorNames[*b.Operator]
		in.Operator = &o
	}
	if b.LineNumber != nil {
		in.LineNumber = *b.LineNumber
	}
	if err := s.checkAccounts(ctx, in.AccountIDs); err != nil {
		return nil, err
	}
	var r routing.Rule
	err := s.audited(ctx, func(tx pgx.Tx) (audit.Entry, error) {
		var err error
		r, err = s.Rules.Create(ctx, tx, in, s.now())
		return audit.Entry{Action: "routing_rule.create", EntityType: "routing_rule", EntityID: r.ID, After: r}, err
	})
	if err != nil {
		return nil, mapErr(err, "routing rule")
	}
	return msgadmingen.CreateRoutingRule201JSONResponse(toRule(r)), nil
}

// UpdateRoutingRule implements msgadmingen.StrictServerInterface.
func (s *Server) UpdateRoutingRule(ctx context.Context, req msgadmingen.UpdateRoutingRuleRequestObject) (msgadmingen.UpdateRoutingRuleResponseObject, error) {
	b := req.Body
	if b == nil {
		return nil, httpx.BadRequest(httpx.CodeInvalidJSON, "Invalid JSON body")
	}
	p := routing.RulePatch{Name: b.Name, Priority: b.Priority, Exclusive: b.Exclusive, Enabled: b.Enabled}
	if b.AccountIds != nil {
		ids := uuidStrings(*b.AccountIds)
		if err := s.checkAccounts(ctx, ids); err != nil {
			return nil, err
		}
		p.AccountIDs = &ids
	}
	if b.TenantId.IsSpecified() {
		v := ""
		if !b.TenantId.IsNull() {
			u, _ := b.TenantId.Get()
			v = u.String()
		}
		p.TenantID = &v
	}
	if b.TrafficClass.IsSpecified() {
		v := routing.TrafficClass("")
		if !b.TrafficClass.IsNull() {
			c, _ := b.TrafficClass.Get()
			v = routing.TrafficClass(c)
		}
		p.TrafficClass = &v
	}
	if b.LineNumber.IsSpecified() {
		v := ""
		if !b.LineNumber.IsNull() {
			v, _ = b.LineNumber.Get()
		}
		p.LineNumber = &v
	}
	if b.Operator.IsSpecified() {
		if b.Operator.IsNull() {
			p.ClearOperator = true
		} else {
			o, _ := b.Operator.Get()
			op := operatorNames[o]
			p.Operator = &op
		}
	}
	var r routing.Rule
	err := s.audited(ctx, func(tx pgx.Tx) (audit.Entry, error) {
		before, err := s.Rules.Get(ctx, tx, req.RuleId.String())
		if err != nil {
			return audit.Entry{}, err
		}
		r, err = s.Rules.Update(ctx, tx, req.RuleId.String(), p, s.now())
		return audit.Entry{Action: "routing_rule.update", EntityType: "routing_rule", EntityID: r.ID, Before: before, After: r}, err
	})
	if err != nil {
		return nil, mapErr(err, "routing rule")
	}
	return msgadmingen.UpdateRoutingRule200JSONResponse(toRule(r)), nil
}

// DeleteRoutingRule implements msgadmingen.StrictServerInterface.
func (s *Server) DeleteRoutingRule(ctx context.Context, req msgadmingen.DeleteRoutingRuleRequestObject) (msgadmingen.DeleteRoutingRuleResponseObject, error) {
	err := s.audited(ctx, func(tx pgx.Tx) (audit.Entry, error) {
		before, err := s.Rules.Get(ctx, tx, req.RuleId.String())
		if err != nil {
			return audit.Entry{}, err
		}
		return audit.Entry{Action: "routing_rule.delete", EntityType: "routing_rule", EntityID: before.ID, Before: before},
			s.Rules.Delete(ctx, tx, req.RuleId.String())
	})
	if err != nil {
		return nil, mapErr(err, "routing rule")
	}
	return msgadmingen.DeleteRoutingRule204Response{}, nil
}

// ListCircuits implements msgadmingen.StrictServerInterface.
func (s *Server) ListCircuits(ctx context.Context, _ msgadmingen.ListCircuitsRequestObject) (msgadmingen.ListCircuitsResponseObject, error) {
	cs, err := s.Circuits.List(ctx, s.DB)
	if err != nil {
		return nil, err
	}
	out := msgadmingen.CircuitList{Items: make([]msgadmingen.Circuit, len(cs)), NextCursor: nullable.NewNullNullable[string]()}
	for i, c := range cs {
		out.Items[i] = msgadmingen.Circuit{AccountId: uid(c.AccountID), Scope: msgadmingen.ErrorScope(c.Scope), Subject: c.Subject,
			State: msgadmingen.CircuitState(c.State), OpenUntil: ntime(c.OpenUntil), Failures: c.Failures, UpdatedAt: c.UpdatedAt}
	}
	return msgadmingen.ListCircuits200JSONResponse(out), nil
}

// ResetCircuit implements msgadmingen.StrictServerInterface.
func (s *Server) ResetCircuit(ctx context.Context, req msgadmingen.ResetCircuitRequestObject) (msgadmingen.ResetCircuitResponseObject, error) {
	b := req.Body
	if b == nil {
		return nil, httpx.BadRequest(httpx.CodeInvalidJSON, "Invalid JSON body")
	}
	if !providers.ErrorScope(b.Scope).Valid() {
		return nil, unprocessable(messaging.CodeValidation, "Unknown scope")
	}
	k := routing.Key{AccountID: b.AccountId.String(), Scope: providers.ErrorScope(b.Scope), Subject: b.Subject}
	err := s.audited(ctx, func(tx pgx.Tx) (audit.Entry, error) {
		return audit.Entry{Action: "circuit.reset", EntityType: "provider_account", EntityID: k.AccountID,
			After: map[string]any{"scope": k.Scope, "subject": k.Subject, "state": routing.StateClosed}}, s.Circuits.Reset(ctx, tx, k)
	})
	if err != nil {
		return nil, err
	}
	return msgadmingen.ResetCircuit204Response{}, nil
}

// ---- webhooks

func toEndpoint(e webhooks.Endpoint) msgadmingen.WebhookEndpoint {
	evs := make([]msgadmingen.WebhookEvent, len(e.Events))
	for i, ev := range e.Events {
		evs[i] = msgadmingen.WebhookEvent(ev)
	}
	return msgadmingen.WebhookEndpoint{Id: uid(e.ID), TenantId: uid(e.TenantID), Url: e.URL, Events: evs,
		Description: nstr(e.Description), Enabled: e.Enabled, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt}
}

func eventStrings(evs []msgadmingen.WebhookEvent) []string {
	out := make([]string, len(evs))
	for i, e := range evs {
		out[i] = string(e)
	}
	return out
}

// ListWebhookEndpoints implements msgadmingen.StrictServerInterface.
func (s *Server) ListWebhookEndpoints(ctx context.Context, req msgadmingen.ListWebhookEndpointsRequestObject) (msgadmingen.ListWebhookEndpointsResponseObject, error) {
	q := req.Params
	p, err := messaging.PageOf(q.Cursor, q.Limit)
	if err != nil {
		return nil, err
	}
	es, next, err := s.Webhooks.ListEndpoints(ctx, optUUID(q.TenantId), p.Cursor, p.Limit)
	if err != nil {
		return nil, mapErr(err, "webhook endpoint")
	}
	out := msgadmingen.WebhookEndpointList{Items: make([]msgadmingen.WebhookEndpoint, len(es)), NextCursor: nstr(next)}
	for i, e := range es {
		out.Items[i] = toEndpoint(e)
	}
	return msgadmingen.ListWebhookEndpoints200JSONResponse(out), nil
}

// CreateWebhookEndpoint implements msgadmingen.StrictServerInterface.
func (s *Server) CreateWebhookEndpoint(ctx context.Context, req msgadmingen.CreateWebhookEndpointRequestObject) (msgadmingen.CreateWebhookEndpointResponseObject, error) {
	b := req.Body
	if b == nil {
		return nil, httpx.BadRequest(httpx.CodeInvalidJSON, "Invalid JSON body")
	}
	in := webhooks.EndpointInput{TenantID: b.TenantId.String(), URL: b.Url, Events: eventStrings(b.Events),
		Enabled: b.Enabled == nil || *b.Enabled}
	if b.Description != nil {
		in.Description = *b.Description
	}
	e, secret, err := s.Webhooks.CreateEndpoint(ctx, in)
	if err != nil {
		return nil, mapErr(err, "webhook endpoint")
	}
	return msgadmingen.CreateWebhookEndpoint201JSONResponse(msgadmingen.WebhookEndpointWithSecret{Endpoint: toEndpoint(e), Secret: secret}), nil
}

// GetWebhookEndpoint implements msgadmingen.StrictServerInterface.
func (s *Server) GetWebhookEndpoint(ctx context.Context, req msgadmingen.GetWebhookEndpointRequestObject) (msgadmingen.GetWebhookEndpointResponseObject, error) {
	e, err := s.Webhooks.GetEndpoint(ctx, req.EndpointId.String())
	if err != nil {
		return nil, mapErr(err, "webhook endpoint")
	}
	return msgadmingen.GetWebhookEndpoint200JSONResponse(toEndpoint(e)), nil
}

// UpdateWebhookEndpoint implements msgadmingen.StrictServerInterface.
func (s *Server) UpdateWebhookEndpoint(ctx context.Context, req msgadmingen.UpdateWebhookEndpointRequestObject) (msgadmingen.UpdateWebhookEndpointResponseObject, error) {
	b := req.Body
	if b == nil {
		return nil, httpx.BadRequest(httpx.CodeInvalidJSON, "Invalid JSON body")
	}
	p := webhooks.EndpointPatch{URL: b.Url, Description: b.Description, Enabled: b.Enabled}
	if b.Events != nil {
		evs := eventStrings(*b.Events)
		p.Events = &evs
	}
	e, err := s.Webhooks.UpdateEndpoint(ctx, req.EndpointId.String(), p)
	if err != nil {
		return nil, mapErr(err, "webhook endpoint")
	}
	return msgadmingen.UpdateWebhookEndpoint200JSONResponse(toEndpoint(e)), nil
}

// DeleteWebhookEndpoint implements msgadmingen.StrictServerInterface.
func (s *Server) DeleteWebhookEndpoint(ctx context.Context, req msgadmingen.DeleteWebhookEndpointRequestObject) (msgadmingen.DeleteWebhookEndpointResponseObject, error) {
	if err := s.Webhooks.DeleteEndpoint(ctx, req.EndpointId.String()); err != nil {
		return nil, mapErr(err, "webhook endpoint")
	}
	return msgadmingen.DeleteWebhookEndpoint204Response{}, nil
}

// RotateWebhookSecret implements msgadmingen.StrictServerInterface.
func (s *Server) RotateWebhookSecret(ctx context.Context, req msgadmingen.RotateWebhookSecretRequestObject) (msgadmingen.RotateWebhookSecretResponseObject, error) {
	secret, err := s.Webhooks.RotateSecret(ctx, req.EndpointId.String())
	if err != nil {
		return nil, mapErr(err, "webhook endpoint")
	}
	return msgadmingen.RotateWebhookSecret200JSONResponse(msgadmingen.WebhookSecret{Secret: secret}), nil
}

func toDelivery(d webhooks.Delivery) msgadmingen.WebhookDelivery {
	out := msgadmingen.WebhookDelivery{Id: uid(d.ID), EndpointId: uid(d.EndpointID), TenantId: uid(d.TenantID),
		EventId: d.EventID, EventType: msgadmingen.WebhookEvent(d.EventType), Status: msgadmingen.WebhookDeliveryStatus(d.Status),
		Attempts: d.Attempts, LastStatusCode: nullable.NewNullNullable[int](), LastError: nstr(d.LastError),
		NextAttemptAt: ntime(d.NextAttemptAt), CreatedAt: d.CreatedAt, DeliveredAt: ntime(d.DeliveredAt), Payload: map[string]any{}}
	if d.LastStatusCode != nil {
		out.LastStatusCode = nullable.NewNullableWithValue(*d.LastStatusCode)
	}
	_ = json.Unmarshal(d.Payload, &out.Payload)
	return out
}

// ListWebhookDeliveries implements msgadmingen.StrictServerInterface.
func (s *Server) ListWebhookDeliveries(ctx context.Context, req msgadmingen.ListWebhookDeliveriesRequestObject) (msgadmingen.ListWebhookDeliveriesResponseObject, error) {
	q := req.Params
	f := webhooks.DeliveryFilter{EndpointID: optUUID(q.EndpointId), TenantID: optUUID(q.TenantId)}
	if q.Status != nil {
		if !q.Status.Valid() {
			return nil, messaging.InvalidQueryParam("status", "invalid_value", "unknown webhook delivery status")
		}
		f.Status = string(*q.Status)
	}
	p, err := messaging.PageOf(q.Cursor, q.Limit)
	if err != nil {
		return nil, err
	}
	ds, next, err := s.Webhooks.ListDeliveries(ctx, f, p.Cursor, p.Limit)
	if err != nil {
		return nil, mapErr(err, "webhook delivery")
	}
	out := msgadmingen.WebhookDeliveryList{Items: make([]msgadmingen.WebhookDelivery, len(ds)), NextCursor: nstr(next)}
	for i, d := range ds {
		out.Items[i] = toDelivery(d)
	}
	return msgadmingen.ListWebhookDeliveries200JSONResponse(out), nil
}

// ReplayWebhookDelivery implements msgadmingen.StrictServerInterface.
func (s *Server) ReplayWebhookDelivery(ctx context.Context, req msgadmingen.ReplayWebhookDeliveryRequestObject) (msgadmingen.ReplayWebhookDeliveryResponseObject, error) {
	d, err := s.Webhooks.Replay(ctx, req.DeliveryId.String())
	if err != nil {
		return nil, mapErr(err, "webhook delivery")
	}
	return msgadmingen.ReplayWebhookDelivery202JSONResponse(toDelivery(d)), nil
}
