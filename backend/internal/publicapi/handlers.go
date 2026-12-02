package publicapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/oapi-codegen/nullable"

	"tekmapayamak/internal/app"
	"tekmapayamak/internal/inbound"
	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/messaging"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/publicapi/publicgen"
	"tekmapayamak/internal/templates"
	"tekmapayamak/internal/tenant"
)

// server implements publicgen.StrictServerInterface.
type server struct {
	app *app.App
	svc *app.MessagingServices
}

var _ publicgen.StrictServerInterface = (*server)(nil)

func principal(ctx context.Context, scope tenant.Scope) (tenant.APIKeyPrincipal, error) {
	p, ok := tenant.APIKeyFrom(ctx)
	if !ok {
		return p, httpx.Unauthorized()
	}
	if !p.Has(scope) {
		return p, &httpx.Error{Status: http.StatusForbidden, Code: "insufficient_scope",
			Title: "API key lacks the required scope", Detail: "required scope: " + string(scope)}
	}
	return p, nil
}

func notImplemented(what string) error {
	return &httpx.Error{Status: http.StatusNotImplemented, Code: "not_implemented", Title: what + " is not available yet"}
}

// hashBody is the Idempotency-Key fingerprint of a request.
func hashBody(op string, body any) string {
	b, _ := json.Marshal(body)
	h := sha256.Sum256(append([]byte(op+"\x00"), b...))
	return hex.EncodeToString(h[:])
}

func mapErr(err error, what string) error {
	switch {
	case errors.Is(err, messaging.ErrNotFound):
		return httpx.NotFound(what)
	case errors.Is(err, messaging.ErrInvalidCursor):
		return httpx.BadRequest(httpx.CodeInvalidRequest, "Invalid cursor")
	}
	return err
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// ---- sends

func (s *server) send(ctx context.Context, scope tenant.Scope, in messaging.SendInput, idem *string, op string, body any) (publicgen.SendResult, bool, error) {
	p, err := principal(ctx, scope)
	if err != nil {
		return publicgen.SendResult{}, false, err
	}
	in.TenantID, in.APIKeyID, in.Live, in.Source = p.TenantID, p.KeyID, p.Live, messaging.SourceAPI
	if idem != nil && *idem != "" {
		in.IdempotencyKey, in.RequestHash = *idem, hashBody(op, body)
	}
	res, err := s.svc.Messages.Send(ctx, in)
	if err != nil {
		return publicgen.SendResult{}, false, err
	}
	return toSendResult(res), res.Replayed, nil
}

func toSendResult(r messaging.SendResult) publicgen.SendResult {
	out := publicgen.SendResult{RequestId: uuid.MustParse(r.RequestID), Sandbox: r.Sandbox, Status: publicgen.SendStatus(r.Status),
		Accepted: r.Accepted, TotalParts: r.TotalParts, TotalPrice: int64(r.TotalPrice),
		Rejected: make([]publicgen.RejectedRecipient, len(r.Rejected)), Messages: make([]publicgen.SentMessage, len(r.Messages))}
	out.SendAt = nullTime(r.SendAt)
	for i, x := range r.Rejected {
		out.Rejected[i] = publicgen.RejectedRecipient{Index: x.Index, Recipient: x.Recipient, Reason: publicgen.RejectReason(x.Reason)}
	}
	for i, m := range r.Messages {
		out.Messages[i] = publicgen.SentMessage{Id: uuid.MustParse(m.ID), Recipient: m.Recipient,
			Status: publicgen.MessageStatus(m.Status), Parts: m.Parts, Price: int64(m.Price)}
	}
	return out
}

// replayedResponse adds Idempotency-Replayed to a replayed send result.
type replayedResponse struct{ publicgen.SendResult }

func (r replayedResponse) visit(w http.ResponseWriter) error {
	w.Header().Set("Idempotency-Replayed", "true")
	httpx.WriteJSON(w, http.StatusAccepted, r.SendResult)
	return nil
}

type replayedSms struct{ replayedResponse }

func (r replayedSms) VisitSendSmsResponse(w http.ResponseWriter) error { return r.visit(w) }

type replayedP2P struct{ replayedResponse }

func (r replayedP2P) VisitSendP2pSmsResponse(w http.ResponseWriter) error { return r.visit(w) }

type replayedOtp struct{ replayedResponse }

func (r replayedOtp) VisitSendOtpResponse(w http.ResponseWriter) error { return r.visit(w) }

// SendSms implements publicgen.StrictServerInterface.
func (s *server) SendSms(ctx context.Context, req publicgen.SendSmsRequestObject) (publicgen.SendSmsResponseObject, error) {
	b := req.Body
	if b == nil {
		return nil, httpx.BadRequest(httpx.CodeInvalidJSON, "Invalid JSON body")
	}
	res, replayed, err := s.send(ctx, tenant.ScopeSMSSend, messaging.SendInput{Kind: messaging.KindSMS, Sender: str(b.Sender),
		Recipients: b.Recipients, Body: b.Body, SendAt: b.SendAt, ClientRef: str(b.ClientRef)},
		req.Params.IdempotencyKey, "sendSms", b)
	if err != nil {
		return nil, err
	}
	if replayed {
		return replayedSms{replayedResponse{res}}, nil
	}
	return publicgen.SendSms202JSONResponse(res), nil
}

// SendP2pSms implements publicgen.StrictServerInterface.
func (s *server) SendP2pSms(ctx context.Context, req publicgen.SendP2pSmsRequestObject) (publicgen.SendP2pSmsResponseObject, error) {
	b := req.Body
	if b == nil {
		return nil, httpx.BadRequest(httpx.CodeInvalidJSON, "Invalid JSON body")
	}
	items := make([]messaging.P2PItem, len(b.Messages))
	for i, m := range b.Messages {
		items[i] = messaging.P2PItem{Recipient: m.Recipient, Body: m.Body}
	}
	res, replayed, err := s.send(ctx, tenant.ScopeSMSSend, messaging.SendInput{Kind: messaging.KindP2P, Sender: str(b.Sender),
		P2P: items, SendAt: b.SendAt, ClientRef: str(b.ClientRef)}, req.Params.IdempotencyKey, "sendP2pSms", b)
	if err != nil {
		return nil, err
	}
	if replayed {
		return replayedP2P{replayedResponse{res}}, nil
	}
	return publicgen.SendP2pSms202JSONResponse(res), nil
}

// SendOtp implements publicgen.StrictServerInterface. channel=voice needs
// the voice module (501); auto sends SMS.
func (s *server) SendOtp(ctx context.Context, req publicgen.SendOtpRequestObject) (publicgen.SendOtpResponseObject, error) {
	b := req.Body
	if b == nil {
		return nil, httpx.BadRequest(httpx.CodeInvalidJSON, "Invalid JSON body")
	}
	if b.Channel != nil && *b.Channel == "voice" {
		if _, err := principal(ctx, tenant.ScopeOTPSend); err != nil {
			return nil, err
		}
		return nil, notImplemented("Voice OTP")
	}
	res, replayed, err := s.send(ctx, tenant.ScopeOTPSend, messaging.SendInput{Kind: messaging.KindOTP, Sender: str(b.Sender),
		Recipients: []string{b.Recipient}, TemplateID: b.TemplateId.String(), Params: b.Params,
		ClientRef: str(b.ClientRef)}, req.Params.IdempotencyKey, "sendOtp", b)
	if err != nil {
		return nil, err
	}
	if replayed {
		return replayedOtp{replayedResponse{res}}, nil
	}
	return publicgen.SendOtp202JSONResponse(res), nil
}

// SendVoiceTts implements publicgen.StrictServerInterface (placeholder).
func (s *server) SendVoiceTts(ctx context.Context, _ publicgen.SendVoiceTtsRequestObject) (publicgen.SendVoiceTtsResponseObject, error) {
	if _, err := principal(ctx, tenant.ScopeVoiceSend); err != nil {
		return nil, err
	}
	return nil, notImplemented("Voice")
}

// SendVoiceOtp implements publicgen.StrictServerInterface (placeholder).
func (s *server) SendVoiceOtp(ctx context.Context, _ publicgen.SendVoiceOtpRequestObject) (publicgen.SendVoiceOtpResponseObject, error) {
	if _, err := principal(ctx, tenant.ScopeVoiceSend); err != nil {
		return nil, err
	}
	return nil, notImplemented("Voice OTP")
}

// ---- reads

func toMessage(m *messaging.Message) publicgen.Message {
	return publicgen.Message{Id: uuid.MustParse(m.ID), RequestId: uuid.MustParse(m.RequestID), Recipient: m.MSISDN,
		Sender: m.LineNumber, Status: publicgen.MessageStatus(m.Status), Parts: m.Parts,
		Encoding: publicgen.Encoding(m.Encoding.String()), Price: int64(m.Price.Gross()), ErrorCode: nullStr(m.ErrorCode),
		Sandbox: !m.Live, CreatedAt: m.CreatedAt, StatusAt: m.StatusAt, SubmittedAt: nullTime(m.SubmittedAt),
		FinalAt: nullTime(m.FinalAt)}
}

// GetMessage implements publicgen.StrictServerInterface.
func (s *server) GetMessage(ctx context.Context, req publicgen.GetMessageRequestObject) (publicgen.GetMessageResponseObject, error) {
	p, err := principal(ctx, tenant.ScopeRead)
	if err != nil {
		return nil, err
	}
	m, err := s.svc.Messages.GetMessage(ctx, p.TenantID, req.MessageId.String())
	if err == nil && m.Live != p.Live {
		err = messaging.ErrNotFound // a key sees only the traffic of its own mode
	}
	if err != nil {
		return nil, mapErr(err, "message")
	}
	return publicgen.GetMessage200JSONResponse(toMessage(m)), nil
}

// ListMessages implements publicgen.StrictServerInterface.
func (s *server) ListMessages(ctx context.Context, req publicgen.ListMessagesRequestObject) (publicgen.ListMessagesResponseObject, error) {
	p, err := principal(ctx, tenant.ScopeRead)
	if err != nil {
		return nil, err
	}
	q := req.Params
	f := messaging.MessageFilter{TenantID: p.TenantID, Recipient: str(q.Recipient), From: q.From, To: q.To, Live: &p.Live}
	if q.RequestId != nil {
		f.RequestID = q.RequestId.String()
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
	msgs, next, err := s.svc.Messages.ListMessages(ctx, f, pg)
	if err != nil {
		return nil, mapErr(err, "message")
	}
	out := publicgen.MessageList{Items: make([]publicgen.Message, len(msgs)), NextCursor: nullStr(next)}
	for i, m := range msgs {
		out.Items[i] = toMessage(m)
	}
	return publicgen.ListMessages200JSONResponse(out), nil
}

// GetMessageRequest implements publicgen.StrictServerInterface.
func (s *server) GetMessageRequest(ctx context.Context, req publicgen.GetMessageRequestRequestObject) (publicgen.GetMessageRequestResponseObject, error) {
	p, err := principal(ctx, tenant.ScopeRead)
	if err != nil {
		return nil, err
	}
	r, counts, err := s.svc.Messages.GetRequest(ctx, p.TenantID, req.RequestId.String())
	if err == nil && r.Live != p.Live {
		err = messaging.ErrNotFound
	}
	if err != nil {
		return nil, mapErr(err, "message request")
	}
	return publicgen.GetMessageRequest200JSONResponse(publicgen.MessageRequest{Id: uuid.MustParse(r.ID),
		Kind: publicgen.RequestKind(r.Kind), Sender: r.LineNumber, Sandbox: !r.Live, ClientRef: nullStr(r.ClientRef),
		CreatedAt: r.CreatedAt, SendAt: nullTime(r.SendAt), CanceledAt: nullTime(r.CanceledAt),
		Recipients: r.Created(), Rejected: r.RejectedTotal, TotalPrice: int64(r.HoldAmount), StatusCounts: counts}), nil
}

// CancelMessageRequest implements publicgen.StrictServerInterface.
func (s *server) CancelMessageRequest(ctx context.Context, req publicgen.CancelMessageRequestRequestObject) (publicgen.CancelMessageRequestResponseObject, error) {
	p, err := principal(ctx, tenant.ScopeSMSSend)
	if err != nil {
		if p2, err2 := principal(ctx, tenant.ScopeOTPSend); err2 == nil {
			p, err = p2, nil
		}
	}
	if err != nil {
		return nil, err
	}
	n, err := s.svc.Messages.CancelRequestFor(ctx, p.TenantID, p.Live, req.RequestId.String(), "api:"+p.KeyID)
	if err != nil {
		return nil, mapErr(err, "message request")
	}
	return publicgen.CancelMessageRequest200JSONResponse(publicgen.CancelResult{RequestId: req.RequestId, Canceled: n}), nil
}

// ListInbound implements publicgen.StrictServerInterface.
func (s *server) ListInbound(ctx context.Context, req publicgen.ListInboundRequestObject) (publicgen.ListInboundResponseObject, error) {
	p, err := principal(ctx, tenant.ScopeInbound)
	if err != nil {
		return nil, err
	}
	q := req.Params
	if !p.Live {
		// Inbound SMS are real messages from real people; a sandbox key
		// (handed to dev/CI code) never reads them.
		return publicgen.ListInbound200JSONResponse(publicgen.InboundList{Items: []publicgen.InboundMessage{},
			NextCursor: nullStr("")}), nil
	}
	pg, err := messaging.PageOf(q.Cursor, q.Limit)
	if err != nil {
		return nil, err
	}
	items, next, err := s.svc.Inbound.List(ctx, inbound.Filter{TenantID: p.TenantID, Line: str(q.Line), From: q.From, To: q.To},
		pg)
	if err != nil {
		return nil, mapErr(err, "inbound message")
	}
	out := publicgen.InboundList{Items: make([]publicgen.InboundMessage, len(items)), NextCursor: nullStr(next)}
	for i, m := range items {
		out.Items[i] = publicgen.InboundMessage{Id: uuid.MustParse(m.ID), Line: m.Line, From: m.From, Text: m.Text, ReceivedAt: m.ReceivedAt}
	}
	return publicgen.ListInbound200JSONResponse(out), nil
}

// GetBalance implements publicgen.StrictServerInterface.
func (s *server) GetBalance(ctx context.Context, _ publicgen.GetBalanceRequestObject) (publicgen.GetBalanceResponseObject, error) {
	p, err := principal(ctx, tenant.ScopeAccount)
	if err != nil {
		return nil, err
	}
	b, err := s.app.Ledger.Balance(ctx, s.app.DB, p.TenantID)
	if err != nil {
		return nil, err
	}
	return publicgen.GetBalance200JSONResponse(publicgen.Balance{Available: int64(b.Available), Held: int64(b.Held),
		Currency: publicgen.CurrencyIRR}), nil
}

// ListLines implements publicgen.StrictServerInterface.
func (s *server) ListLines(ctx context.Context, _ publicgen.ListLinesRequestObject) (publicgen.ListLinesResponseObject, error) {
	p, err := principal(ctx, tenant.ScopeAccount)
	if err != nil {
		return nil, err
	}
	// Optional contract extension (lines.TenantLister): 501 without it.
	ll, ok := s.app.Lines.(lines.TenantLister)
	if !ok {
		return nil, notImplemented("Line listing")
	}
	ls, err := ll.ListForTenant(ctx, s.app.DB, p.TenantID)
	if err != nil {
		return nil, err
	}
	out := publicgen.LineList{Items: make([]publicgen.Line, 0, len(ls)), NextCursor: nullable.NewNullNullable[string]()}
	for _, l := range ls {
		out.Items = append(out.Items, publicgen.Line{Number: l.Number, Type: publicgen.LineType(l.Type),
			Class: publicgen.LineClass(l.Class), Shared: l.Shared || l.TenantID == ""})
	}
	return publicgen.ListLines200JSONResponse(out), nil
}

// ListTemplates implements publicgen.StrictServerInterface.
func (s *server) ListTemplates(ctx context.Context, _ publicgen.ListTemplatesRequestObject) (publicgen.ListTemplatesResponseObject, error) {
	p, err := principal(ctx, tenant.ScopeAccount)
	if err != nil {
		return nil, err
	}
	// Optional contract extension (templates.TenantLister): 501 without it.
	tl, ok := s.app.Templates.(templates.TenantLister)
	if !ok {
		return nil, notImplemented("Template listing")
	}
	ts, err := tl.ListForTenant(ctx, s.app.DB, p.TenantID)
	if err != nil {
		return nil, err
	}
	out := publicgen.TemplateList{Items: make([]publicgen.Template, 0, len(ts)), NextCursor: nullable.NewNullNullable[string]()}
	for _, t := range ts {
		id, err := uuid.Parse(t.ID)
		if err != nil {
			continue
		}
		out.Items = append(out.Items, publicgen.Template{Id: id, Kind: publicgen.TemplateKind(t.Kind), Body: t.Body,
			ParamCount: t.ParamCount, Status: publicgen.TemplateStatus(t.Status)})
	}
	return publicgen.ListTemplates200JSONResponse(out), nil
}

// ---- helpers

func nullStr(s string) nullable.Nullable[string] {
	if s == "" {
		return nullable.NewNullNullable[string]()
	}
	return nullable.NewNullableWithValue(s)
}

func nullTime(t *time.Time) nullable.Nullable[time.Time] {
	if t == nil {
		return nullable.NewNullNullable[time.Time]()
	}
	return nullable.NewNullableWithValue(*t)
}
