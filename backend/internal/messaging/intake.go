package messaging

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/jalali"
	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/platform/smsparts"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/routing"
	"tekmapayamak/internal/settings"
	"tekmapayamak/internal/templates"
	"tekmapayamak/internal/tenant"
)

// Stable error codes of the send endpoints (problem+json "code").
const (
	CodeValidation          = "validation_failed"
	CodeInvalidRecipients   = "invalid_recipients"
	CodeTenantInactive      = "tenant_inactive"
	CodeLineNotAllowed      = "line_not_allowed"
	CodeTemplateNotFound    = "template_not_found"
	CodeTemplateNotApproved = "template_not_approved"
	CodeTemplateParams      = "template_params"
	CodeContentRejected     = "content_rejected"
	CodeNoRoute             = "no_route"
	CodeNoPrice             = "no_price"
	CodeInsufficientFunds   = "insufficient_funds"
	CodeDailyLimit          = "daily_limit_exceeded"
	CodeIdempotencyReused   = "idempotency_key_reused"
	CodeWindowClosed        = "sending_window_closed"
	CodeNotCancelable       = "not_cancelable"
	CodeNotAmbiguous        = "not_ambiguous"
	CodeKYCLevelRequired    = "kyc_level_required"
)

// AdvertisingKYCLevel is the KYC level a tenant needs to send live traffic
// from an advertising-class line (docs/customer-panel-plan.md §4.2).
const AdvertisingKYCLevel = 2

// SendInput is one send call, already authenticated. The API layer checks
// scopes; everything else is checked here.
type SendInput struct {
	TenantID string
	APIKeyID string // "" for panel sends
	// Live is false for sk_test_ sandbox keys: no provider call, no money,
	// no limits (tenant.APIKeyPrincipal.Live).
	Live   bool
	Source Source
	Kind   Kind
	// Sender is the line number; "" = the tenant's default line.
	Sender     string
	Recipients []string  // KindSMS, KindOTP (exactly one)
	Body       string    // KindSMS
	P2P        []P2PItem // KindP2P
	TemplateID string    // KindOTP
	Params     []string  // KindOTP
	SendAt     *time.Time
	ClientRef  string
	// IdempotencyKey makes the call replayable: the same key with the same
	// RequestHash returns the original result. Keys are unique per API key,
	// or per tenant for calls without one (panel sends, which put the user
	// in the key: see PanelSend).
	IdempotencyKey string
	RequestHash    string
}

// P2PItem is one recipient of a P2P send.
type P2PItem struct {
	Recipient string
	Body      string
}

// Rejection is a recipient refused at intake.
type Rejection struct {
	Index     int    `json:"index"`
	Recipient string `json:"recipient"`
	Reason    string `json:"reason"`
}

// SentMessage is one accepted recipient.
type SentMessage struct {
	ID        string           `json:"id"`
	Recipient string           `json:"recipient"`
	Status    providers.Status `json:"status"`
	Parts     int              `json:"parts"`
	Price     money.Rial       `json:"price"`
}

// SendResult answers a send call.
type SendResult struct {
	RequestID  string        `json:"requestId"`
	Sandbox    bool          `json:"sandbox"`
	Status     string        `json:"status"` // queued | scheduled | deferred
	SendAt     *time.Time    `json:"sendAt"`
	Accepted   int           `json:"accepted"`
	Rejected   []Rejection   `json:"rejected"`
	TotalParts int           `json:"totalParts"`
	TotalPrice money.Rial    `json:"totalPrice"`
	Messages   []SentMessage `json:"messages"`
	// Replayed is true when the result was replayed for an Idempotency-Key.
	Replayed bool `json:"-"`
}

func apiErr(status int, code, title string, fields ...httpx.FieldError) *httpx.Error {
	return &httpx.Error{Status: status, Code: code, Title: title, Fields: fields}
}

func validation(fields ...httpx.FieldError) *httpx.Error {
	return apiErr(http.StatusUnprocessableEntity, CodeValidation, "Validation failed", fields...)
}

// Send validates, prices, reserves and enqueues one request, atomically:
// the request, its messages, the wallet hold, the daily-limit counter and
// the submit jobs commit together or not at all.
func (s *Service) Send(ctx context.Context, in SendInput) (SendResult, error) {
	if in.IdempotencyKey != "" {
		if res, ok, err := s.replay(ctx, in); ok || err != nil {
			return res, err
		}
	}
	res, err := s.send(ctx, in)
	if err != nil && in.IdempotencyKey != "" && isIdempotencyConflict(err) {
		// A concurrent call with the same key won the race.
		if res, ok, rerr := s.replay(ctx, in); ok || rerr != nil {
			return res, rerr
		}
	}
	return res, err
}

// isIdempotencyConflict reports a lost race for an Idempotency-Key: the
// unique index of API keys or the one of keyless (panel) calls.
func isIdempotencyConflict(err error) bool {
	return db.IsUniqueViolation(err, "message_requests_idempotency") ||
		db.IsUniqueViolation(err, "message_requests_panel_idempotency")
}

func (s *Service) replay(ctx context.Context, in SendInput) (SendResult, bool, error) {
	var (
		hash *string
		resp []byte
		err  error
	)
	if in.APIKeyID != "" {
		err = s.DB.QueryRow(ctx, `SELECT request_hash, response FROM message_requests
			WHERE api_key_id = $1 AND idempotency_key = $2`, in.APIKeyID, in.IdempotencyKey).Scan(&hash, &resp)
	} else {
		if _, perr := ids.Parse(in.TenantID); perr != nil {
			return SendResult{}, false, nil
		}
		err = s.DB.QueryRow(ctx, `SELECT request_hash, response FROM message_requests
			WHERE tenant_id = $1 AND api_key_id IS NULL AND idempotency_key = $2`, in.TenantID, in.IdempotencyKey).Scan(&hash, &resp)
	}
	if db.IsNotFound(err) {
		return SendResult{}, false, nil
	}
	if err != nil {
		return SendResult{}, false, fmt.Errorf("messaging: idempotency lookup: %w", err)
	}
	if deref(hash) != in.RequestHash || len(resp) == 0 {
		return SendResult{}, false, apiErr(http.StatusUnprocessableEntity, CodeIdempotencyReused,
			"Idempotency-Key was already used with a different request")
	}
	var res SendResult
	if err := json.Unmarshal(resp, &res); err != nil {
		return SendResult{}, false, fmt.Errorf("messaging: idempotency replay: %w", err)
	}
	res.Replayed = true
	return res, true, nil
}

// prepared is the request-independent part of intake (no database).
type prepared struct {
	recipients []recipient
	rejected   []Rejection
	total      int
}

func prepare(in SendInput) (prepared, error) {
	return prepareLimits(in, MaxRecipients, MaxP2PMessages)
}

// prepareLimits is prepare with the recipient limits of the caller: one
// request (MaxRecipients, MaxP2PMessages) or a whole panel send previewed
// by Quote.
func prepareLimits(in SendInput, maxRecipients, maxP2P int) (prepared, error) {
	var p prepared
	var fields []httpx.FieldError
	if len(in.ClientRef) > MaxClientRef {
		fields = append(fields, httpx.FieldError{Field: "clientRef", Code: "too_long", Message: "at most 64 characters"})
	}
	switch in.Kind {
	case KindSMS, KindOTP:
		max := maxRecipients
		if in.Kind == KindOTP {
			max = 1
		}
		if len(in.Recipients) == 0 || len(in.Recipients) > max {
			fields = append(fields, httpx.FieldError{Field: "recipients", Code: "count",
				Message: "between 1 and " + strconv.Itoa(max) + " recipients"})
			break
		}
		p.total = len(in.Recipients)
		p.recipients, p.rejected = normalizeRecipients(in.Recipients, nil, true)
		if in.Kind == KindSMS {
			if _, err := smsparts.Validate(in.Body); err != nil {
				fields = append(fields, bodyError("body", err))
			}
		}
	case KindP2P:
		if len(in.P2P) == 0 || len(in.P2P) > maxP2P {
			fields = append(fields, httpx.FieldError{Field: "messages", Code: "count",
				Message: "between 1 and " + strconv.Itoa(maxP2P) + " messages"})
			break
		}
		raw, bodies := make([]string, len(in.P2P)), make([]string, len(in.P2P))
		for i, it := range in.P2P {
			raw[i], bodies[i] = it.Recipient, it.Body
			if _, err := smsparts.Validate(it.Body); err != nil {
				fields = append(fields, bodyError("messages."+strconv.Itoa(i)+".body", err))
			}
		}
		p.total = len(in.P2P)
		p.recipients, p.rejected = normalizeRecipients(raw, bodies, false)
	default:
		return p, fmt.Errorf("messaging: unknown kind %q", in.Kind)
	}
	if len(fields) > 0 {
		return p, validation(fields...)
	}
	return p, nil
}

func bodyError(field string, err error) httpx.FieldError {
	if errors.Is(err, smsparts.ErrEmpty) {
		return httpx.FieldError{Field: field, Code: "empty", Message: "must not be empty"}
	}
	return httpx.FieldError{Field: field, Code: "too_long",
		Message: "longer than " + strconv.Itoa(smsparts.MaxParts) + " SMS parts"}
}

// intake carries the state of one Send through its transaction.
type intake struct {
	in       SendInput
	p        prepared
	now      time.Time
	tenant   tenant.Tenant
	line     lines.Line
	set      settings.Settings
	body     string // broadcast or rendered template body
	tpl      templates.Template
	tplParts int
	class    routing.TrafficClass
	flagged  bool
	reqID    string
}

func (s *Service) send(ctx context.Context, in SendInput) (SendResult, error) {
	p, err := prepare(in)
	if err != nil {
		return SendResult{}, err
	}
	it := &intake{in: in, p: p, now: s.Clock.Now(), body: in.Body, reqID: ids.NewString()}
	var res SendResult
	err = db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		var err error
		res, err = s.sendTx(ctx, tx, it)
		return err
	})
	return res, err
}

func (s *Service) sendTx(ctx context.Context, tx pgx.Tx, it *intake) (SendResult, error) {
	in := it.in
	var err error
	it.tenant, err = s.Tenants.Get(ctx, tx, in.TenantID)
	if errors.Is(err, tenant.ErrNotFound) || (err == nil && !in.mayUse(it.tenant)) {
		return SendResult{}, apiErr(http.StatusForbidden, CodeTenantInactive, "Tenant may not send (inactive or KYC not verified)")
	}
	if err != nil {
		return SendResult{}, fmt.Errorf("messaging: load tenant: %w", err)
	}
	if err := s.resolveLine(ctx, tx, it); err != nil {
		return SendResult{}, err
	}
	if err := checkKYCLevel(in, it.tenant, it.line); err != nil {
		return SendResult{}, err
	}
	if it.set, err = s.Settings.Get(ctx, tx); err != nil {
		return SendResult{}, fmt.Errorf("messaging: settings: %w", err)
	}
	if in.Kind == KindOTP {
		if err := s.resolveTemplate(ctx, tx, it); err != nil {
			return SendResult{}, err
		}
	}
	it.class = classify(in.Kind, it.line.Class)
	if err := s.checkContent(ctx, tx, it); err != nil {
		return SendResult{}, err
	}
	if err := s.filterLists(ctx, tx, it); err != nil {
		return SendResult{}, err
	}
	if len(it.p.recipients) == 0 {
		fields := make([]httpx.FieldError, 0, min(len(it.p.rejected), 100))
		for _, r := range it.p.rejected[:min(len(it.p.rejected), 100)] {
			fields = append(fields, httpx.FieldError{Field: recipientField(in.Kind, r.Index), Code: r.Reason, Message: "recipient rejected"})
		}
		return SendResult{}, apiErr(http.StatusUnprocessableEntity, CodeInvalidRecipients, "No acceptable recipient", fields...)
	}

	// Timing: schedule, then the advertising window.
	sendTime, scheduled, deferred, err := s.timing(it)
	if err != nil {
		return SendResult{}, err
	}
	initial := providers.StatusQueued
	switch {
	case deferred:
		initial = providers.StatusDeferred
	case scheduled:
		initial = providers.StatusAccepted
	}
	var notBefore *time.Time
	if scheduled || deferred {
		t := sendTime
		notBefore = &t
	}

	msgs, err := s.buildMessages(ctx, tx, it, initial, notBefore, sendTime)
	if err != nil {
		return SendResult{}, err
	}
	var total money.Rial
	totalParts := 0
	for _, m := range msgs {
		total += m.Price.Gross()
		totalParts += m.Parts
	}

	req := &Request{ID: it.reqID, TenantID: in.TenantID, APIKeyID: in.APIKeyID, Live: in.Live, Source: in.Source,
		Kind: in.Kind, Class: it.class, LineID: it.line.ID, LineNumber: it.line.Number, LineClass: it.line.Class,
		Body: it.body, TemplateID: in.TemplateID, TemplateParts: it.tplParts, Params: in.Params, SendAt: in.SendAt,
		ClientRef: in.ClientRef, RecipientsTotal: it.p.total, RejectedTotal: len(it.p.rejected), Flagged: it.flagged,
		CreatedAt: it.now}
	if in.Kind == KindP2P {
		req.Body = ""
	}

	var pacedFrom *time.Time
	if in.Live {
		if err := s.checkDailyLimit(ctx, tx, it, len(msgs)); err != nil {
			return SendResult{}, err
		}
		if notBefore == nil && it.class != routing.ClassOTP && it.tenant.MaxTPS > 0 {
			if pacedFrom, err = s.pace(ctx, tx, it, len(msgs)); err != nil {
				return SendResult{}, err
			}
		}
		if total > 0 {
			holdID, err := s.Ledger.Hold(ctx, tx, billing.HoldRequest{TenantID: in.TenantID, Amount: total,
				Ref: "message_request:" + it.reqID})
			if errors.Is(err, billing.ErrInsufficientFunds) {
				return SendResult{}, apiErr(http.StatusPaymentRequired, CodeInsufficientFunds, "Insufficient wallet balance")
			}
			if err != nil {
				return SendResult{}, fmt.Errorf("messaging: hold: %w", err)
			}
			req.HoldID, req.HoldAmount = holdID, total
			for _, m := range msgs {
				if m.Price.Gross() > 0 {
					m.HoldID, m.ChargeState = holdID, ChargeHeld
				}
			}
		}
	}

	if err := insertRequest(ctx, tx, req, in.IdempotencyKey, in.RequestHash); err != nil {
		return SendResult{}, err
	}
	jobs := s.planIntakeJobs(it, msgs, notBefore, pacedFrom)
	if err := insertMessages(ctx, tx, msgs); err != nil {
		return SendResult{}, err
	}
	evs := make([]Event, 0, 2*len(msgs))
	for _, m := range msgs {
		evs = append(evs, Event{MessageID: m.ID, To: providers.StatusAccepted, Source: "intake", At: it.now})
		if m.Status != providers.StatusAccepted {
			evs = append(evs, Event{MessageID: m.ID, From: providers.StatusAccepted, To: m.Status, Source: "intake", At: it.now})
		}
	}
	if err := insertEvents(ctx, tx, evs); err != nil {
		return SendResult{}, err
	}
	if len(jobs) > 0 {
		if _, err := s.Jobs.InsertManyTx(ctx, tx, jobs); err != nil {
			return SendResult{}, fmt.Errorf("messaging: enqueue: %w", err)
		}
	}

	res := SendResult{RequestID: it.reqID, Sandbox: !in.Live, Status: "queued", Accepted: len(msgs),
		Rejected: it.p.rejected, TotalParts: totalParts, TotalPrice: total, Messages: make([]SentMessage, len(msgs))}
	if res.Rejected == nil {
		res.Rejected = []Rejection{}
	}
	switch {
	case deferred:
		res.Status, res.SendAt = "deferred", notBefore
	case scheduled:
		res.Status, res.SendAt = "scheduled", notBefore
	}
	for i, m := range msgs {
		res.Messages[i] = SentMessage{ID: m.ID, Recipient: m.MSISDN, Status: m.Status, Parts: m.Parts, Price: m.Price.Gross()}
	}
	if in.IdempotencyKey != "" {
		b, err := json.Marshal(res)
		if err != nil {
			return SendResult{}, err
		}
		if _, err := tx.Exec(ctx, `UPDATE message_requests SET response = $2 WHERE id = $1`, it.reqID, b); err != nil {
			return SendResult{}, fmt.Errorf("messaging: store response: %w", err)
		}
	}
	return res, nil
}

// mayUse reports whether t may make this call: Tenant.CanSend, except
// that a sandbox call from the customer panel only needs an account that
// is not suspended or closed (any KYC level may simulate sends).
func (in SendInput) mayUse(t tenant.Tenant) bool {
	if in.Source == SourcePanel && !in.Live {
		return t.Status == tenant.StatusActive || t.Status == tenant.StatusPendingKYC
	}
	return t.CanSend()
}

// checkKYCLevel refuses live traffic on an advertising line below
// AdvertisingKYCLevel (422 kyc_level_required). Sandbox calls are exempt.
func checkKYCLevel(in SendInput, t tenant.Tenant, l lines.Line) error {
	if in.Live && l.Class == lines.ClassAdvertising && t.KYCLevel < AdvertisingKYCLevel {
		return apiErr(http.StatusUnprocessableEntity, CodeKYCLevelRequired,
			"Advertising lines need full identity verification (KYC level 2)",
			httpx.FieldError{Field: "sender", Code: CodeKYCLevelRequired, Message: "advertising line needs KYC level 2"})
	}
	return nil
}

func recipientField(k Kind, i int) string {
	if k == KindP2P {
		return "messages." + strconv.Itoa(i) + ".recipient"
	}
	if k == KindOTP {
		return "recipient"
	}
	return "recipients." + strconv.Itoa(i)
}

// classify maps a request to its traffic class: OTP sends are otp,
// advertising lines are bulk, everything else is transactional.
func classify(k Kind, c lines.Class) routing.TrafficClass {
	switch {
	case k == KindOTP:
		return routing.ClassOTP
	case c == lines.ClassAdvertising:
		return routing.ClassBulk
	}
	return routing.ClassTransactional
}

func (s *Service) resolveLine(ctx context.Context, tx pgx.Tx, it *intake) error {
	var err error
	if it.in.Sender != "" {
		it.line, err = s.Lines.ResolveForTenant(ctx, tx, it.in.TenantID, it.in.Sender)
	} else {
		class := lines.ClassService
		if it.in.Kind == KindOTP {
			class = lines.ClassOTP
		}
		it.line, err = s.Lines.Default(ctx, tx, it.in.TenantID, class, lines.TypeSMS)
		if errors.Is(err, lines.ErrNotFound) && class == lines.ClassOTP {
			it.line, err = s.Lines.Default(ctx, tx, it.in.TenantID, lines.ClassService, lines.TypeSMS)
		}
	}
	switch {
	case errors.Is(err, lines.ErrNotFound), errors.Is(err, lines.ErrNotAllowed), errors.Is(err, lines.ErrLineInactive):
		return apiErr(http.StatusUnprocessableEntity, CodeLineNotAllowed, "Sender line not available to this tenant",
			httpx.FieldError{Field: "sender", Code: CodeLineNotAllowed, Message: "line not found, not assigned or inactive"})
	case err != nil:
		return fmt.Errorf("messaging: resolve line: %w", err)
	}
	if it.line.Type != lines.TypeSMS || it.line.Status != lines.StatusActive {
		return apiErr(http.StatusUnprocessableEntity, CodeLineNotAllowed, "Sender line cannot send SMS",
			httpx.FieldError{Field: "sender", Code: CodeLineNotAllowed, Message: "not an active SMS line"})
	}
	return nil
}

func (s *Service) resolveTemplate(ctx context.Context, tx pgx.Tx, it *intake) error {
	if _, err := ids.Parse(it.in.TemplateID); err != nil {
		return apiErr(http.StatusUnprocessableEntity, CodeTemplateNotFound, "Template not found")
	}
	t, err := s.Templates.Get(ctx, tx, it.in.TenantID, it.in.TemplateID)
	if errors.Is(err, templates.ErrNotFound) {
		return apiErr(http.StatusUnprocessableEntity, CodeTemplateNotFound, "Template not found")
	}
	if err != nil {
		return fmt.Errorf("messaging: load template: %w", err)
	}
	switch err := t.CheckParams(it.in.Params); {
	case errors.Is(err, templates.ErrNotApproved):
		return apiErr(http.StatusUnprocessableEntity, CodeTemplateNotApproved, "Template is not approved")
	case err != nil:
		return apiErr(http.StatusUnprocessableEntity, CodeTemplateParams, "Template parameters do not match",
			httpx.FieldError{Field: "params", Code: CodeTemplateParams, Message: "expected " + strconv.Itoa(t.ParamCount) + " parameters"})
	}
	it.tpl = t
	it.body = renderTemplate(t.Body, it.in.Params)
	info, err := smsparts.Validate(it.body)
	if err != nil {
		return validation(bodyError("params", err))
	}
	it.tplParts = info.Parts
	return nil
}

// checkContent applies the advertising link rule and the content rules
// to every body of the request.
func (s *Service) checkContent(ctx context.Context, tx pgx.Tx, it *intake) error {
	advertising := it.line.Class == lines.ClassAdvertising
	var bodies []string
	if it.in.Kind == KindP2P {
		for _, r := range it.p.recipients {
			bodies = append(bodies, r.body)
		}
	} else {
		bodies = []string{it.body}
	}
	if advertising && it.set.BlockLinksOnAdvertising {
		for _, b := range bodies {
			if containsLink(b) {
				return apiErr(http.StatusUnprocessableEntity, CodeContentRejected, "Links are not allowed on advertising lines")
			}
		}
	}
	rules, err := s.ContentRules(ctx, tx)
	if err != nil {
		return err
	}
	blocked, flagged := contentVerdict(rules, bodies, advertising)
	if blocked != "" {
		return apiErr(http.StatusUnprocessableEntity, CodeContentRejected, "Message content is not allowed")
	}
	it.flagged = flagged
	return nil
}

// filterLists removes blacklisted numbers (every class except OTP) and the
// tenant's opt-outs (advertising lines only).
func (s *Service) filterLists(ctx context.Context, tx pgx.Tx, it *intake) error {
	if len(it.p.recipients) == 0 {
		return nil
	}
	nums := make([]string, len(it.p.recipients))
	for i, r := range it.p.recipients {
		nums[i] = r.msisdn
	}
	block := map[string]string{}
	if it.in.Kind != KindOTP {
		rows, err := tx.Query(ctx, `SELECT msisdn FROM blacklist WHERE msisdn = ANY($1)`, nums)
		if err != nil {
			return fmt.Errorf("messaging: blacklist: %w", err)
		}
		listed, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, n := range listed {
			block[n] = ReasonBlacklisted
		}
	}
	if it.line.Class == lines.ClassAdvertising {
		rows, err := tx.Query(ctx, `SELECT msisdn FROM optouts WHERE tenant_id = $1 AND msisdn = ANY($2)`, it.in.TenantID, nums)
		if err != nil {
			return fmt.Errorf("messaging: optouts: %w", err)
		}
		listed, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, n := range listed {
			if _, ok := block[n]; !ok {
				block[n] = ReasonOptedOut
			}
		}
	}
	if len(block) == 0 {
		return nil
	}
	kept := it.p.recipients[:0]
	for _, r := range it.p.recipients {
		if reason, ok := block[r.msisdn]; ok {
			it.p.rejected = append(it.p.rejected, Rejection{Index: r.index, Recipient: r.msisdn, Reason: reason})
			continue
		}
		kept = append(kept, r)
	}
	it.p.recipients = kept
	return nil
}

// timing returns when the request may first be sent: scheduled is true for
// a future SendAt, deferred when the advertising window is closed then.
func (s *Service) timing(it *intake) (at time.Time, scheduled, deferred bool, err error) {
	at = it.now
	if sa := it.in.SendAt; sa != nil && sa.After(it.now.Add(time.Second)) {
		if sa.After(it.now.AddDate(0, 0, MaxScheduleAhead)) {
			return at, false, false, validation(httpx.FieldError{Field: "sendAt", Code: "too_far",
				Message: "at most " + strconv.Itoa(MaxScheduleAhead) + " days ahead"})
		}
		at, scheduled = sa.UTC(), true
	}
	if it.line.Class == lines.ClassAdvertising && !it.set.AdvertisingWindow.Contains(at) {
		next, ok := it.set.AdvertisingWindow.Next(at)
		if !ok {
			return at, false, false, apiErr(http.StatusUnprocessableEntity, CodeWindowClosed, "Advertising sending window is closed")
		}
		return next, scheduled, true, nil
	}
	return at, scheduled, false, nil
}

// buildMessages prices the accepted recipients and assigns each its first
// route (live only).
func (s *Service) buildMessages(ctx context.Context, tx pgx.Tx, it *intake, initial providers.Status, notBefore *time.Time, sendTime time.Time) ([]*Message, error) {
	in := it.in
	channel := billing.ChannelSMS
	if in.Kind == KindOTP {
		channel = billing.ChannelOTP
	}
	pr := s.newPricer(tx, in, channel, it.line.Class, sendTime)
	routes := map[msisdn.Operator]string{}
	bodyInfo := smsparts.Count(it.body)
	msgs := make([]*Message, 0, len(it.p.recipients))
	for seq, r := range it.p.recipients {
		m := &Message{ID: ids.NewString(), RequestID: it.reqID, TenantID: in.TenantID, Live: in.Live, Seq: seq,
			MSISDN: r.msisdn, Operator: r.operator, Class: it.class, LineNumber: it.line.Number, Status: initial,
			StatusAt: it.now, NotBefore: notBefore, ChargeState: ChargeNone, TriedAccounts: []string{},
			CreatedAt: it.now, UpdatedAt: it.now}
		info := bodyInfo
		if in.Kind == KindP2P {
			m.Body = r.body
			info = smsparts.Count(r.body)
		}
		m.Encoding, m.Parts = info.Encoding, info.Parts
		if in.Kind == KindOTP {
			m.Parts = it.tplParts
		}

		q, err := pr.price(ctx, r.operator, m.Encoding, m.Parts)
		if err != nil {
			return nil, err
		}
		m.Price, m.Cost, m.PriceListID = q.Charge, q.Cost, q.PriceListID

		if in.Live {
			acc, ok := routes[r.operator]
			if !ok {
				cands, err := s.Planner.Plan(ctx, tx, routing.Query{TenantID: in.TenantID, Class: it.class,
					Operator: r.operator, Line: it.line, TemplateID: in.TemplateID, AllowRendered: in.Kind == KindOTP,
					Kind: submitKindOf(in.Kind, true)})
				if err != nil {
					return nil, err
				}
				if len(cands) == 0 {
					return nil, apiErr(http.StatusUnprocessableEntity, CodeNoRoute, "No provider route for this sender line")
				}
				acc = cands[0].AccountID
				routes[r.operator] = acc
			}
			m.AccountID = acc
		}
		msgs = append(msgs, m)
	}
	return msgs, nil
}

// pricer prices the recipients of one request (or one quote), caching
// one billing.Pricer quote per (operator, encoding, parts). Send and Quote
// share it, so a preview costs exactly what the send holds.
type pricer struct {
	s         *Service
	q         db.Querier
	tenantID  string
	live      bool
	channel   billing.Channel
	lineClass lines.Class
	at        time.Time
	cache     map[pricerKey]billing.Quote
}

type pricerKey struct {
	op    msisdn.Operator
	enc   smsparts.Encoding
	parts int
}

func (s *Service) newPricer(q db.Querier, in SendInput, channel billing.Channel, lineClass lines.Class, at time.Time) *pricer {
	return &pricer{s: s, q: q, tenantID: in.TenantID, live: in.Live, channel: channel, lineClass: lineClass, at: at,
		cache: map[pricerKey]billing.Quote{}}
}

// price returns the quote of one recipient's message. Sandbox traffic is
// free: its Charge and Cost are 0 everywhere they are reported
// (api/public/openapi.yaml, "Sandbox"), and an unpriced sandbox message is
// not an error.
func (p *pricer) price(ctx context.Context, op msisdn.Operator, enc smsparts.Encoding, parts int) (billing.Quote, error) {
	k := pricerKey{op, enc, parts}
	if q, ok := p.cache[k]; ok {
		return q, nil
	}
	q, err := p.s.Pricer.Quote(ctx, p.q, billing.QuoteRequest{TenantID: p.tenantID, Channel: p.channel,
		Operator: op, Encoding: enc, Parts: parts, LineClass: p.lineClass, At: p.at})
	switch {
	case errors.Is(err, billing.ErrNoPrice) && !p.live:
		q = billing.Quote{}
	case errors.Is(err, billing.ErrNoPrice):
		return billing.Quote{}, apiErr(http.StatusUnprocessableEntity, CodeNoPrice, "No price is configured for this message")
	case err != nil:
		return billing.Quote{}, fmt.Errorf("messaging: quote: %w", err)
	}
	if !p.live {
		q.Charge, q.Cost = billing.Charge{}, 0
	}
	p.cache[k] = q
	return q, nil
}

// submitKindOf is the submit shape of a request kind (templated reports
// whether the template is sent as a provider template).
func submitKindOf(k Kind, templated bool) providers.SubmitKind {
	switch k {
	case KindP2P:
		return providers.SubmitP2P
	case KindOTP:
		if templated {
			return providers.SubmitTemplate
		}
	}
	return providers.SubmitBroadcast
}

// checkDailyLimit counts n live messages against the tenant's daily limit
// (Tehran calendar day of intake).
func (s *Service) checkDailyLimit(ctx context.Context, tx pgx.Tx, it *intake, n int) error {
	limit := it.tenant.DailyMessageLimit
	if limit <= 0 {
		return nil
	}
	day := it.now.In(jalali.Tehran()).Format(time.DateOnly)
	var used int64
	err := tx.QueryRow(ctx, `INSERT INTO tenant_daily_usage (tenant_id, day, messages) VALUES ($1, $2, $3)
		ON CONFLICT (tenant_id, day) DO UPDATE SET messages = tenant_daily_usage.messages + EXCLUDED.messages
		RETURNING messages`, it.in.TenantID, day, n).Scan(&used)
	if err != nil {
		return fmt.Errorf("messaging: daily usage: %w", err)
	}
	if used > limit {
		return apiErr(http.StatusTooManyRequests, CodeDailyLimit, "Daily message limit exceeded")
	}
	return nil
}

// pace reserves n messages of the tenant's MaxTPS budget and returns when
// the first of them may be submitted.
func (s *Service) pace(ctx context.Context, tx pgx.Tx, it *intake, n int) (*time.Time, error) {
	span := time.Duration(float64(n) / float64(it.tenant.MaxTPS) * float64(time.Second))
	var start time.Time
	err := tx.QueryRow(ctx, `INSERT INTO tenant_send_pacing (tenant_id, next_slot) VALUES ($1, $2::timestamptz + $3::interval)
		ON CONFLICT (tenant_id) DO UPDATE
		SET next_slot = greatest(tenant_send_pacing.next_slot, $2::timestamptz) + $3::interval
		RETURNING next_slot - $3::interval`, it.in.TenantID, it.now, span).Scan(&start)
	if err != nil {
		return nil, fmt.Errorf("messaging: pacing: %w", err)
	}
	return &start, nil
}

// planIntakeJobs returns the submit (live) or sandbox jobs of a new
// request. A paced message gets its job's time as not_before, so the
// sweeper never mistakes a paced message for an orphan.
func (s *Service) planIntakeJobs(it *intake, msgs []*Message, notBefore, pacedFrom *time.Time) []river.InsertManyParams {
	var params []river.InsertManyParams
	if !it.in.Live {
		for _, ch := range chunkMsgs(msgs, JobBatchSize) {
			params = append(params, sandboxJob(idsOf(ch), notBefore))
		}
		return params
	}
	byAcc := map[string][]*Message{}
	var order []string
	for _, m := range msgs {
		if _, ok := byAcc[m.AccountID]; !ok {
			order = append(order, m.AccountID)
		}
		byAcc[m.AccountID] = append(byAcc[m.AccountID], m)
	}
	offset := 0
	for _, acc := range order {
		for _, ch := range chunkMsgs(byAcc[acc], JobBatchSize) {
			at := notBefore
			if pacedFrom != nil {
				t := pacedFrom.Add(time.Duration(float64(offset) / float64(it.tenant.MaxTPS) * float64(time.Second)))
				if t.After(it.now) {
					at = &t
					for _, m := range ch {
						m.NotBefore = &t
					}
				}
			}
			params = append(params, submitJob(acc, idsOf(ch), it.class, at))
			offset += len(ch)
		}
	}
	return params
}

func chunkMsgs(msgs []*Message, n int) [][]*Message {
	var out [][]*Message
	for len(msgs) > n {
		out = append(out, msgs[:n])
		msgs = msgs[n:]
	}
	if len(msgs) > 0 {
		out = append(out, msgs)
	}
	return out
}
