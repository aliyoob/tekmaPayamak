package portalapi

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"tekmapayamak/internal/inbound"
	"tekmapayamak/internal/messaging"
	"tekmapayamak/internal/platform/jalali"
	"tekmapayamak/internal/portalapi/portalgen"
	"tekmapayamak/internal/providers"
)

// msgMaxExportRows bounds a messages export (exportMessages).
const msgMaxExportRows = 50000

func msgToMessage(m *messaging.Message) portalgen.Message {
	return portalgen.Message{Id: uuid.MustParse(m.ID), RequestId: uuid.MustParse(m.RequestID), Recipient: m.MSISDN,
		Sender: m.LineNumber, Operator: ptr(portalgen.MessageOperator(m.Operator.String())),
		Status: portalgen.MessageStatus(m.Status), Parts: m.Parts, Price: int64(m.Price.Gross()), Sandbox: !m.Live,
		ErrorCode: msgNullString(m.ErrorCode), StatusAt: m.StatusAt.UTC(), CreatedAt: m.CreatedAt.UTC()}
}

// msgPreview is the first 120 characters of a request's text; OTP texts
// carry codes and p2p requests have no common text, so both are "".
func msgPreview(r *messaging.Request) string {
	if r.Kind != messaging.KindSMS {
		return ""
	}
	if utf8.RuneCountInString(r.Body) <= 120 {
		return r.Body
	}
	return string([]rune(r.Body)[:120])
}

func msgToRequest(r *messaging.Request, counts map[string]int) portalgen.MessageRequest {
	if counts == nil {
		counts = map[string]int{}
	}
	return portalgen.MessageRequest{Id: uuid.MustParse(r.ID), Kind: portalgen.MessageRequestKind(r.Kind),
		Source: portalgen.MessageRequestSource(r.Source), Sender: r.LineNumber, BodyPreview: msgPreview(r),
		Recipients: r.Created(), Rejected: r.RejectedTotal, StatusCounts: counts, TotalPrice: ptr(int64(r.HoldAmount)),
		Sandbox: !r.Live, SendAt: msgNullTime(r.SendAt), CanceledAt: msgNullTime(r.CanceledAt), CreatedAt: r.CreatedAt.UTC()}
}

// msgFilter builds the message filter of the list and export parameters.
func msgFilter(tenantID string, recipient *string, status *portalgen.MessageStatus, requestID *uuid.UUID, sandbox *bool,
	from, to *portalgen.From) messaging.MessageFilter {
	f := messaging.MessageFilter{TenantID: tenantID, Recipient: strOrEmpty(recipient), From: from, To: to}
	if status != nil {
		f.Status = providers.Status(*status)
	}
	if requestID != nil {
		f.RequestID = requestID.String()
	}
	if sandbox != nil {
		live := !*sandbox
		f.Live = &live
	}
	return f
}

// ListMessages implements portalgen.StrictServerInterface.
func (s *Server) ListMessages(ctx context.Context, req portalgen.ListMessagesRequestObject) (portalgen.ListMessagesResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	q := req.Params
	cursor, err := decodeCursor(q.Cursor)
	if err != nil {
		return nil, err
	}
	f := msgFilter(tid, q.Recipient, q.Status, q.RequestId, q.Sandbox, q.From, q.To)
	msgs, next, err := s.msg.messages.ListMessages(ctx, f, messaging.Page{Cursor: cursor, Limit: pageLimit(q.Limit)})
	if err != nil {
		return nil, msgErr(ctx, err, "message")
	}
	out := portalgen.MessagePage{Items: make([]portalgen.Message, len(msgs)), NextCursor: msgNullString(strOrEmpty(encodeCursor(next)))}
	for i, m := range msgs {
		out.Items[i] = msgToMessage(m)
	}
	return portalgen.ListMessages200JSONResponse(out), nil
}

// GetMessage implements portalgen.StrictServerInterface.
func (s *Server) GetMessage(ctx context.Context, req portalgen.GetMessageRequestObject) (portalgen.GetMessageResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	m, err := s.msg.messages.GetMessage(ctx, tid, req.MessageId.String())
	if err != nil {
		return nil, msgErr(ctx, err, "message")
	}
	body, err := s.msg.messageText(ctx, tid, m)
	if err != nil {
		return nil, err
	}
	evs, err := s.msg.messages.Events(ctx, m.ID)
	if err != nil {
		return nil, err
	}
	base := msgToMessage(m)
	out := portalgen.MessageDetail{Id: base.Id, RequestId: base.RequestId, Recipient: base.Recipient, Sender: base.Sender,
		Operator: (*portalgen.MessageDetailOperator)(base.Operator), Status: base.Status, Parts: base.Parts, Price: base.Price,
		Sandbox: base.Sandbox, ErrorCode: base.ErrorCode, StatusAt: base.StatusAt, CreatedAt: base.CreatedAt, Body: body,
		Events: make([]portalgen.MessageEvent, 0, len(evs))}
	for _, e := range evs {
		ev := portalgen.MessageEvent{To: portalgen.MessageStatus(e.To), At: e.At.UTC()}
		if e.From != "" {
			ev.From.Set(portalgen.MessageStatus(e.From))
		} else {
			ev.From.SetNull()
		}
		out.Events = append(out.Events, ev)
	}
	return portalgen.GetMessage200JSONResponse(out), nil
}

// messageText is the text a message carried. An OTP shows its template
// (with {0}… placeholders), never the code that was sent.
func (m *messagingArea) messageText(ctx context.Context, tenantID string, msg *messaging.Message) (string, error) {
	if msg.Body != "" {
		return msg.Body, nil
	}
	r, _, err := m.messages.GetRequest(ctx, tenantID, msg.RequestID)
	if err != nil {
		return "", msgErr(ctx, err, "message")
	}
	if r.Kind != messaging.KindOTP {
		return r.Body, nil
	}
	if r.TemplateID == "" {
		return "", nil
	}
	t, err := m.templates.GetForTenant(ctx, m.db, tenantID, r.TemplateID)
	if err != nil {
		return "", nil // the template is gone: show nothing rather than the code
	}
	return t.Body, nil
}

// ExportMessages implements portalgen.StrictServerInterface: a CSV (UTF-8
// with BOM, Jalali Tehran times) streamed from one query.
func (s *Server) ExportMessages(ctx context.Context, req portalgen.ExportMessagesRequestObject) (portalgen.ExportMessagesResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	q := req.Params
	f := msgFilter(tid, q.Recipient, q.Status, q.RequestId, q.Sandbox, q.From, q.To)
	return msgCSVResponse{bom: true, name: "messages-" + strings.ReplaceAll(jalali.FromTime(s.now()).String(), "/", "-") + ".csv", write: func(w io.Writer) error {
		cw := csv.NewWriter(w)
		if err := cw.Write([]string{"شناسه", "شناسه درخواست", "گیرنده", "فرستنده", "اپراتور", "وضعیت", "بخش‌ها",
			"هزینه (ریال)", "آزمایشی", "کد خطا", "متن", "زمان ثبت", "زمان وضعیت"}); err != nil {
			return err
		}
		n := 0
		err := s.msg.messages.ExportMessages(ctx, f, msgMaxExportRows, func(r messaging.ExportRow) error {
			sandbox := "خیر"
			if !r.Live {
				sandbox = "بله"
			}
			n++
			if err := cw.Write([]string{r.ID, r.RequestID, r.MSISDN, r.LineNumber, r.Operator.String(), string(r.Status),
				strconv.Itoa(r.Parts), strconv.FormatInt(int64(r.Price.Gross()), 10), sandbox, r.ErrorCode, msgCSVSafe(r.Text),
				jalali.Format(r.CreatedAt), jalali.Format(r.StatusAt)}); err != nil {
				return err
			}
			if n%1000 == 0 {
				cw.Flush()
				return cw.Error()
			}
			return nil
		})
		if err != nil {
			return err
		}
		cw.Flush()
		return cw.Error()
	}}, nil
}

// msgCSVSafe neutralizes spreadsheet formulas in user-written text.
func msgCSVSafe(s string) string {
	if s != "" && (s[0] == '=' || s[0] == '+' || s[0] == '-' || s[0] == '@' || s[0] == '\t' || s[0] == '\r') {
		return "'" + s
	}
	return s
}

// msgCSVResponse streams a CSV download (UTF-8 with a BOM, so Excel reads
// Persian text). The content is the customer's own data and is never
// logged; a failure after the headers ends the body early.
type msgCSVResponse struct {
	name string
	// bom: write the BOM here (false when write adds its own).
	bom   bool
	write func(w io.Writer) error
}

func (r msgCSVResponse) visit(w http.ResponseWriter) error {
	h := w.Header()
	h.Set("Content-Type", "text/csv; charset=utf-8")
	h.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, r.name))
	h.Set("Cache-Control", "private, no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if r.bom {
		if _, err := io.WriteString(w, "\xef\xbb\xbf"); err != nil {
			return nil
		}
	}
	_ = r.write(w)
	return nil
}

func (r msgCSVResponse) VisitExportMessagesResponse(w http.ResponseWriter) error { return r.visit(w) }
func (r msgCSVResponse) VisitExportContactsResponse(w http.ResponseWriter) error { return r.visit(w) }

// ListMessageRequests implements portalgen.StrictServerInterface.
func (s *Server) ListMessageRequests(ctx context.Context, req portalgen.ListMessageRequestsRequestObject) (portalgen.ListMessageRequestsResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	q := req.Params
	cursor, err := decodeCursor(q.Cursor)
	if err != nil {
		return nil, err
	}
	reqs, next, err := s.msg.messages.ListRequests(ctx, messaging.RequestFilter{TenantID: tid, From: q.From, To: q.To},
		messaging.Page{Cursor: cursor, Limit: pageLimit(q.Limit)})
	if err != nil {
		return nil, msgErr(ctx, err, "message request")
	}
	out := portalgen.MessageRequestPage{Items: make([]portalgen.MessageRequest, len(reqs)),
		NextCursor: msgNullString(strOrEmpty(encodeCursor(next)))}
	for i, r := range reqs {
		out.Items[i] = msgToRequest(r.Request, r.StatusCounts)
	}
	return portalgen.ListMessageRequests200JSONResponse(out), nil
}

// GetMessageRequest implements portalgen.StrictServerInterface.
func (s *Server) GetMessageRequest(ctx context.Context, req portalgen.GetMessageRequestRequestObject) (portalgen.GetMessageRequestResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	r, counts, err := s.msg.messages.GetRequest(ctx, tid, req.RequestId.String())
	if err != nil {
		return nil, msgErr(ctx, err, "message request")
	}
	return portalgen.GetMessageRequest200JSONResponse(msgToRequest(r, counts)), nil
}

// CancelMessageRequest implements portalgen.StrictServerInterface.
func (s *Server) CancelMessageRequest(ctx context.Context, req portalgen.CancelMessageRequestRequestObject) (portalgen.CancelMessageRequestResponseObject, error) {
	p, err := msgPrincipal(ctx)
	if err != nil {
		return nil, err
	}
	id := req.RequestId.String()
	if _, err := s.msg.messages.CancelRequest(ctx, p.TenantID, id, "customer:"+p.UserID); err != nil {
		return nil, msgErr(ctx, err, "message request")
	}
	r, counts, err := s.msg.messages.GetRequest(ctx, p.TenantID, id)
	if err != nil {
		return nil, msgErr(ctx, err, "message request")
	}
	return portalgen.CancelMessageRequest200JSONResponse(msgToRequest(r, counts)), nil
}

// ListInbound implements portalgen.StrictServerInterface: MO messages to
// the account's own lines.
func (s *Server) ListInbound(ctx context.Context, req portalgen.ListInboundRequestObject) (portalgen.ListInboundResponseObject, error) {
	tid, err := msgTenant(ctx)
	if err != nil {
		return nil, err
	}
	q := req.Params
	cursor, err := decodeCursor(q.Cursor)
	if err != nil {
		return nil, err
	}
	items, next, err := s.msg.inbound.List(ctx, inbound.Filter{TenantID: tid, Line: strOrEmpty(q.Line), From: q.From,
		To: q.To}, messaging.Page{Cursor: cursor, Limit: pageLimit(q.Limit)})
	if err != nil {
		return nil, msgErr(ctx, err, "inbound message")
	}
	out := portalgen.InboundPage{Items: make([]portalgen.InboundMessage, len(items)),
		NextCursor: msgNullString(strOrEmpty(encodeCursor(next)))}
	for i, m := range items {
		out.Items[i] = portalgen.InboundMessage{Id: uuid.MustParse(m.ID), Line: m.Line, From: m.From, Body: m.Text,
			OptOut: ptr(m.Keyword == inbound.KeywordOptOut), ReceivedAt: m.ReceivedAt.UTC()}
	}
	return portalgen.ListInbound200JSONResponse(out), nil
}
