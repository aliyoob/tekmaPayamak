package portalapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/oapi-codegen/nullable"

	"tekmapayamak/internal/contacts"
	"tekmapayamak/internal/messaging"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/platform/smsparts"
	"tekmapayamak/internal/portalapi/portalgen"
	"tekmapayamak/internal/tenant"
)

// msgHash is the Idempotency-Key fingerprint of a send request.
func msgHash(op string, body any) string {
	b, _ := json.Marshal(body)
	h := sha256.Sum256(append([]byte(op+"\x00"), b...))
	return hex.EncodeToString(h[:])
}

// checkLive refuses real traffic for an account that may not send yet:
// 409 kyc_required (identity not verified) or tenant_inactive.
func (m *messagingArea) checkLive(ctx context.Context, tenantID string) error {
	t, err := m.tenants.Get(ctx, m.db, tenantID)
	if errors.Is(err, tenant.ErrNotFound) {
		return httpx.Conflict(messaging.CodeTenantInactive, "The account may not send")
	}
	if err != nil {
		return err
	}
	if t.CanSend() {
		return nil
	}
	if t.KYCStatus != tenant.KYCVerified {
		return httpx.Conflict(tenant.CodeKYCRequired, "Verify your identity (KYC level 1) to send real messages; sandbox sends work now")
	}
	return httpx.Conflict(messaging.CodeTenantInactive, "The account is not active")
}

// sendErr maps intake errors for the portal: the account check is a 409
// here (intake answers 403 to API keys).
func msgSendErr(ctx context.Context, err error) error {
	var he *httpx.Error
	if errors.As(err, &he) {
		switch he.Code {
		case messaging.CodeTenantInactive:
			return httpx.Conflict(messaging.CodeTenantInactive, "The account may not send")
		case messaging.CodeTemplateNotFound:
			return httpx.NotFound("template")
		}
	}
	return msgErr(ctx, err, "group")
}

// panelSend turns an SmsSendRequest into a panel send: exactly one
// audience; contact groups are expanded, and a body with {name} or custom
// field placeholders becomes one rendered body per contact.
func (m *messagingArea) panelSend(ctx context.Context, tenantID string, b *portalgen.SmsSendRequest, now time.Time) (messaging.PanelSend, error) {
	ps := messaging.PanelSend{TenantID: tenantID, Live: b.Sandbox == nil || !*b.Sandbox, Kind: messaging.KindSMS,
		Sender: strOrEmpty(b.Sender), Body: strOrEmpty(b.Body), SendAt: b.SendAt}
	audiences := 0
	for _, set := range []bool{b.Recipients != nil, b.GroupIds != nil, b.P2p != nil} {
		if set {
			audiences++
		}
	}
	if audiences != 1 {
		return ps, msgFieldError("recipients", "audience", "send exactly one of recipients, groupIds or p2p")
	}
	if b.SendAt != nil {
		at := b.SendAt.UTC()
		switch {
		case at.Before(now.Add(-time.Minute)):
			return ps, msgFieldError("sendAt", "in_past", "the time has passed")
		case at.After(now.AddDate(0, 0, messaging.MaxPanelScheduleDays)):
			return ps, msgFieldError("sendAt", "too_far", "at most "+strconv.Itoa(messaging.MaxPanelScheduleDays)+" days ahead")
		}
		ps.SendAt = &at
	}
	switch {
	case b.Recipients != nil:
		if len(*b.Recipients) == 0 {
			return ps, msgFieldError("recipients", "count", "at least one recipient")
		}
		if ps.Body == "" {
			return ps, msgFieldError("body", "required", "write the message text")
		}
		ps.Recipients = *b.Recipients
	case b.P2p != nil:
		if len(*b.P2p) == 0 {
			return ps, msgFieldError("p2p", "count", "at least one message")
		}
		if ps.Body != "" {
			return ps, msgFieldError("body", "not_allowed", "p2p messages carry their own text")
		}
		ps.Kind = messaging.KindP2P
		ps.P2P = make([]messaging.P2PItem, len(*b.P2p))
		for i, it := range *b.P2p {
			if _, err := smsparts.Validate(it.Body); err != nil {
				return ps, msgBodyErr("p2p."+strconv.Itoa(i)+".body", err)
			}
			ps.P2P[i] = messaging.P2PItem{Recipient: it.Recipient, Body: it.Body}
		}
	default:
		if len(*b.GroupIds) == 0 {
			return ps, msgFieldError("groupIds", "count", "choose at least one group")
		}
		if ps.Body == "" {
			return ps, msgFieldError("body", "required", "write the message text")
		}
		ids := make([]string, len(*b.GroupIds))
		for i, g := range *b.GroupIds {
			ids[i] = g.String()
		}
		aud, err := m.contacts.Expand(ctx, m.db, tenantID, ids, messaging.MaxPanelRecipients)
		if err != nil {
			return ps, msgErr(ctx, err, "group")
		}
		if aud.Truncated {
			return ps, msgFieldError("groupIds", "too_many", "the groups hold more than "+
				strconv.Itoa(messaging.MaxPanelRecipients)+" contacts")
		}
		if len(aud.Recipients) == 0 {
			return ps, msgUnprocessable(messaging.CodeInvalidRecipients, "The groups have no contacts")
		}
		if !contacts.HasPlaceholders(ps.Body, aud.FieldKeys) {
			ps.Recipients = make([]string, len(aud.Recipients))
			for i, r := range aud.Recipients {
				ps.Recipients[i] = r.MSISDN
			}
			break
		}
		ps.Kind, ps.P2P = messaging.KindP2P, make([]messaging.P2PItem, len(aud.Recipients))
		for i, r := range aud.Recipients {
			text := contacts.Render(ps.Body, r, aud.FieldKeys)
			if _, err := smsparts.Validate(text); err != nil {
				return ps, msgBodyErr("body", err)
			}
			ps.P2P[i] = messaging.P2PItem{Recipient: r.MSISDN, Body: text}
		}
		ps.Body = ""
	}
	return ps, nil
}

func msgBodyErr(field string, err error) *httpx.Error {
	if errors.Is(err, smsparts.ErrEmpty) {
		return msgFieldError(field, "empty", "must not be empty")
	}
	return msgFieldError(field, "too_long", "longer than "+strconv.Itoa(smsparts.MaxParts)+" SMS parts")
}

// QuoteSms implements portalgen.StrictServerInterface.
func (s *Server) QuoteSms(ctx context.Context, req portalgen.QuoteSmsRequestObject) (portalgen.QuoteSmsResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	ps, err := s.msg.panelSend(ctx, tid, req.Body, s.now())
	if err != nil {
		return nil, err
	}
	q, err := s.msg.messages.Quote(ctx, messaging.SendInput{TenantID: tid, Live: ps.Live, Source: messaging.SourcePanel,
		Kind: ps.Kind, Sender: ps.Sender, Recipients: ps.Recipients, Body: ps.Body, P2P: ps.P2P, SendAt: ps.SendAt})
	if err != nil {
		return nil, msgSendErr(ctx, err)
	}
	out := portalgen.SmsQuote{Recipients: q.Recipients, IssuesTotal: ptr(q.IssuesTotal), Parts: q.Parts,
		PartsPerMessage: ptr(q.PartsPerMessage), Encoding: portalgen.Encoding(q.Encoding.String()), Characters: q.Characters,
		Net: int64(q.Charge.Net), Vat: int64(q.Charge.VAT), Levy: int64(q.Charge.Levy), Total: int64(q.Total()),
		Balance: int64(q.Balance), Sufficient: q.Sufficient, Sender: q.Sender,
		LineClass: ptr(portalgen.SmsQuoteLineClass(q.LineClass)),
		Issues:    make([]portalgen.RecipientIssue, len(q.Issues)), Warnings: make([]portalgen.SmsWarning, len(q.Warnings))}
	for i, is := range q.Issues {
		out.Issues[i] = portalgen.RecipientIssue{Index: is.Index, Recipient: is.Recipient, Reason: is.Reason}
	}
	for i, w := range q.Warnings {
		out.Warnings[i] = portalgen.SmsWarning(w)
	}
	return portalgen.QuoteSms200JSONResponse(out), nil
}

// SendSms implements portalgen.StrictServerInterface.
func (s *Server) SendSms(ctx context.Context, req portalgen.SendSmsRequestObject) (portalgen.SendSmsResponseObject, error) {
	p, err := msgPrincipal(ctx)
	if err != nil {
		return nil, err
	}
	ps, err := s.msg.panelSend(ctx, p.TenantID, req.Body, s.now())
	if err != nil {
		return nil, err
	}
	if ps.Live {
		if err := s.msg.checkLive(ctx, p.TenantID); err != nil {
			return nil, err
		}
	}
	ps.UserID, ps.IdempotencyKey, ps.RequestHash = p.UserID, req.Params.IdempotencyKey, msgHash("sendSms", req.Body)
	res, err := s.msg.messages.SendPanel(ctx, ps)
	if err != nil {
		return nil, msgSendErr(ctx, err)
	}
	if res.Replayed {
		if w := reqInfoFrom(ctx).w; w != nil {
			w.Header().Set("Idempotency-Replayed", "true")
		}
	}
	out := portalgen.SmsSendResult{RequestIds: make([]uuid.UUID, len(res.RequestIDs)), Accepted: res.Accepted,
		Rejected: res.Rejected, TotalParts: res.TotalParts, TotalPrice: int64(res.TotalPrice),
		Status: portalgen.SmsSendResultStatus(res.Status), SendAt: msgNullTime(res.SendAt), Sandbox: res.Sandbox}
	for i, id := range res.RequestIDs {
		out.RequestIds[i] = uuid.MustParse(id)
	}
	return portalgen.SendSms201JSONResponse(out), nil
}

// SendOtpTest implements portalgen.StrictServerInterface: an approved OTP
// template to the caller's own mobile.
func (s *Server) SendOtpTest(ctx context.Context, req portalgen.SendOtpTestRequestObject) (portalgen.SendOtpTestResponseObject, error) {
	p, err := msgPrincipal(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	live := b.Sandbox == nil || !*b.Sandbox
	if live {
		if err := s.msg.checkLive(ctx, p.TenantID); err != nil {
			return nil, err
		}
	}
	var params []string
	if b.Params != nil {
		params = *b.Params
	}
	if params == nil {
		params = []string{}
	}
	res, err := s.msg.messages.Send(ctx, messaging.SendInput{TenantID: p.TenantID, Live: live, Source: messaging.SourcePanel,
		Kind: messaging.KindOTP, Recipients: []string{p.Mobile}, TemplateID: b.TemplateId.String(), Params: params})
	if err != nil {
		return nil, msgSendErr(ctx, err)
	}
	return portalgen.SendOtpTest201JSONResponse(portalgen.SmsSendResult{RequestIds: []uuid.UUID{uuid.MustParse(res.RequestID)},
		Accepted: res.Accepted, Rejected: len(res.Rejected), TotalParts: res.TotalParts, TotalPrice: int64(res.TotalPrice),
		Status: portalgen.SmsSendResultStatus(res.Status), SendAt: msgNullTime(res.SendAt), Sandbox: res.Sandbox}), nil
}

// nullTime is a nullable time (null for nil).
func msgNullTime(t *time.Time) nullable.Nullable[time.Time] {
	if t == nil {
		return nullable.NewNullNullable[time.Time]()
	}
	return nullable.NewNullableWithValue(t.UTC())
}

// nullString is a nullable string (null for "").
func msgNullString(v string) nullable.Nullable[string] {
	if v == "" {
		return nullable.NewNullNullable[string]()
	}
	return nullable.NewNullableWithValue(v)
}
