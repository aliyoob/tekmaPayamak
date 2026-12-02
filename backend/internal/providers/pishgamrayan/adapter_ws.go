package pishgamrayan

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/logx"
	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/providers"
)

// Provider limits from the web service guide.
const (
	// MaxRecipients per send call (status code 26).
	MaxRecipients = 100
	// MaxTotalParts per send call: recipients × parts (status code 23).
	MaxTotalParts = 100
	// MaxDLRItems per GetDelivery / GetMultipleSmsDeliveries call.
	MaxDLRItems = 100
	// InboundPageLimit is the most messages one GetMessage answer holds.
	InboundPageLimit = 100
	// TTSMinLead is how far ahead SendVoiceWithText's sendDateTime must be.
	TTSMinLead = 2 * time.Minute
	// ttsLeadMargin is added to TTSMinLead to absorb clock skew and
	// request latency.
	ttsLeadMargin = 30 * time.Second
)

// WSAdapter is the KindPishgamWS adapter: SMS, OTP templates, DLR and
// inbound polling, account inspection and voice. It is stateless (the
// shared HTTP client carries the connections) and safe for concurrent use.
type WSAdapter struct {
	accountID string
	api       *Client
	clock     clock.Clock
	log       *slog.Logger
	caps      providers.Capabilities
}

var (
	_ providers.SMSProvider       = (*WSAdapter)(nil)
	_ providers.DLRPuller         = (*WSAdapter)(nil)
	_ providers.InboundPuller     = (*WSAdapter)(nil)
	_ providers.AccountInspector  = (*WSAdapter)(nil)
	_ providers.HealthChecker     = (*WSAdapter)(nil)
	_ providers.EgressIPReporter  = (*WSAdapter)(nil)
	_ providers.AccountSummarizer = (*WSAdapter)(nil)
	_ providers.VoiceProvider     = (*WSAdapter)(nil)
	_ providers.VoiceGroupManager = (*WSAdapter)(nil)
)

// NewWSAdapter builds the adapter for one account (cfg from ParseConfig,
// token = Account.Secret). It does no I/O.
func NewWSAdapter(accountID string, cfg Config, token string, deps providers.FactoryDeps) *WSAdapter {
	clk, log := depsOrDefaults(deps)
	log = log.With(slog.String("provider", string(providers.KindPishgamWS)), slog.String("provider_account", accountID))
	return &WSAdapter{
		accountID: accountID,
		api: NewClient(ClientOptions{
			BaseURL: cfg.BaseURL, Token: token, HTTPClient: deps.HTTPClient, Timeout: cfg.Timeout(), Log: log,
		}),
		clock: clk,
		log:   log,
		caps: providers.Capabilities{
			Broadcast: true, P2P: true, Template: true, TemplateP2P: true,
			VoiceTTS: true, VoiceFile: true, VoiceOTP: true,
			VoiceDLR:             false, // no documented voice delivery report
			Inbound:              true,
			PushDLR:              false, // no webhooks: DLR and MO are polled
			MaxRecipientsPerCall: MaxRecipients,
			MaxTotalParts:        MaxTotalParts,
			Idempotent:           false, // no idempotency key upstream
		},
	}
}

// Kind implements providers.Adapter.
func (a *WSAdapter) Kind() providers.Kind { return providers.KindPishgamWS }

// API returns the typed web service client bound to this account (for
// tools and modules that need a method the provider contract lacks, e.g.
// voice groups).
func (a *WSAdapter) API() WebServiceAPI { return a.api }

// Capabilities implements providers.SMSProvider.
func (a *WSAdapter) Capabilities() providers.Capabilities { return a.caps }

// Submit implements providers.SMSProvider:
//
//   - SubmitBroadcast → Send with one body (success 1);
//   - SubmitP2P → Send with one body per recipient (success 2);
//   - SubmitTemplate → SendOtp with otpId = TemplateRef (success 32);
//   - SubmitTemplateP2P → SendP2POtpSms (success 32).
//
// Send accepts 1 and 2 as success for both shapes: the guide does not say
// which one a P2P send to a single recipient returns.
//
// A success answer yields one RecipientResult per recipient: recipients
// named in invalidInputs are OutcomeRejected (REJECTED_INVALID); when the
// provider silently dropped recipients (blackListCount, or invalidInputs
// we cannot match to a request number) every other recipient is
// OutcomePendingDLR and SubmitResult.ProviderDropped says how many,
// otherwise they are OutcomeAccepted. Any other answer is a whole-call
// *providers.Error (ClassAmbiguous when the request may have executed).
func (a *WSAdapter) Submit(ctx context.Context, req providers.SubmitRequest) (providers.SubmitResult, error) {
	if err := req.Validate(a.caps); err != nil {
		return providers.SubmitResult{}, err
	}
	numbers := make([]string, len(req.Recipients))
	for i, rc := range req.Recipients {
		numbers[i] = rc.MSISDN
	}
	var (
		resp *MessageResponse
		err  error
	)
	switch req.Kind {
	case providers.SubmitBroadcast:
		resp, err = a.api.Send(ctx, SendRequest{SenderNumber: req.Sender, MessageBodies: []string{req.Body}, RecipientNumbers: numbers})
	case providers.SubmitP2P:
		bodies := make([]string, len(req.Recipients))
		for i, rc := range req.Recipients {
			bodies[i] = rc.Body
		}
		resp, err = a.api.Send(ctx, SendRequest{SenderNumber: req.Sender, MessageBodies: bodies, RecipientNumbers: numbers})
	case providers.SubmitTemplate, providers.SubmitTemplateP2P:
		otpID, perr := parseTemplateRef(req.TemplateRef)
		if perr != nil {
			return providers.SubmitResult{}, perr
		}
		if req.Kind == providers.SubmitTemplate {
			resp, err = a.api.SendOtp(ctx, SendOtpRequest{OtpID: otpID, Parameters: req.Params, SenderNumber: req.Sender, RecipientNumbers: numbers})
			break
		}
		recipients := make([]P2POtpRecipient, len(req.Recipients))
		for i, rc := range req.Recipients {
			recipients[i] = P2POtpRecipient{RecipientNumber: rc.MSISDN, Parameters: rc.Params}
		}
		resp, err = a.api.SendP2POtpSms(ctx, SendP2POtpRequest{OtpID: otpID, SenderNumber: req.Sender, Recipients: recipients})
	}
	if err != nil {
		pe := providers.AsError(err)
		a.log.WarnContext(ctx, "pishgamrayan submit failed", slog.String("submit_kind", req.Kind.String()),
			slog.Int("recipients", len(req.Recipients)), slog.String("code", pe.Code), slog.String("class", string(pe.Class)))
		return providers.SubmitResult{}, pe
	}
	res := submitResult(req, resp)
	if res.ProviderDropped > 0 || len(resp.InvalidInputs) > 0 {
		a.log.WarnContext(ctx, "pishgamrayan removed recipients", slog.String("batch", res.BatchRef),
			slog.Int("dropped", res.ProviderDropped), slog.Int("invalid_inputs", len(resp.InvalidInputs)))
	}
	if resp.MessageID == 0 {
		a.log.ErrorContext(ctx, "pishgamrayan accepted a send without messageId: DLRs cannot be polled",
			slog.String("submit_kind", req.Kind.String()), slog.Int("code", int(resp.StatusCode)))
	}
	return res, nil
}

// parseTemplateRef reads an otpId. A non-numeric ref is a template mapping
// problem of this route (another route may map the template correctly).
func parseTemplateRef(ref string) (int64, *providers.Error) {
	id, err := strconv.ParseInt(strings.TrimSpace(ref), 10, 64)
	if err != nil || id <= 0 {
		return 0, &providers.Error{
			Class: providers.ClassPermanent, Scope: providers.ScopeTemplate, Code: CodeBadTemplateRef,
			Message: "template ref is not a PishgamRayan otpId (positive integer)",
		}
	}
	return id, nil
}

// canonical returns n as a canonical mobile when it parses as one, else n
// trimmed (for matching provider echoes of our numbers).
func canonical(n string) string {
	if c, err := msisdn.Normalize(n); err == nil {
		return c
	}
	return strings.TrimSpace(n)
}

// submitResult maps a success MessageResponse to per-recipient results.
func submitResult(req providers.SubmitRequest, resp *MessageResponse) providers.SubmitResult {
	inRequest := make(map[string]bool, len(req.Recipients))
	for _, rc := range req.Recipients {
		inRequest[rc.MSISDN] = true
	}
	invalid := map[string]bool{}
	unmatched := 0
	for _, in := range resp.InvalidInputs {
		n := canonical(in.RecipientNumber)
		switch {
		case invalid[n]:
		case inRequest[n]:
			invalid[n] = true
		default:
			unmatched++
		}
	}
	dropped := max(resp.BlackListCount, 0) + unmatched
	res := providers.SubmitResult{
		BatchRef: idString(resp.MessageID),
		Results:  make([]providers.RecipientResult, len(req.Recipients)),
		RawCode:  resp.StatusCode.String(),
	}
	pending := 0
	for i, rc := range req.Recipients {
		rr := providers.RecipientResult{MessageID: rc.MessageID}
		switch {
		case invalid[rc.MSISDN]:
			rr.Outcome = providers.OutcomeRejected
			rr.Status = providers.StatusRejectedInvalid
			rr.Err = &providers.Error{
				Class: providers.ClassPermanent, Scope: providers.ScopeRecipient, Code: CodeInvalidInput,
				Status:  providers.StatusRejectedInvalid,
				Message: "provider listed the recipient in invalidInputs (wrong number, filtered text or link)",
			}
		case dropped > 0:
			rr.Outcome = providers.OutcomePendingDLR
			rr.Status = providers.StatusSubmitted
			pending++
		default:
			rr.Outcome = providers.OutcomeAccepted
			rr.Status = providers.StatusSubmitted
		}
		res.Results[i] = rr
	}
	// The provider cannot drop more recipients than it did not name.
	res.ProviderDropped = min(dropped, pending)
	return res
}

// ---- DLR

// MaxDLRBatch implements providers.DLRPuller.
func (a *WSAdapter) MaxDLRBatch() int { return MaxDLRItems }

// deliveryStatus maps a deliveryStatus to our status (plan §5.1). ok is
// false for values the guide does not document; notFound for 34.
func deliveryStatus(d DeliveryStatus) (st providers.Status, notFound, ok bool) {
	switch d {
	case DeliveryUnknown:
		return providers.StatusSubmitted, false, true
	case DeliveryInQueue:
		return providers.StatusQueuedAtProvider, false, true
	case DeliverySentToOp:
		return providers.StatusSentToOperator, false, true
	case DeliveryDelivered:
		return providers.StatusDelivered, false, true
	case DeliveryUndelivered:
		return providers.StatusUndelivered, false, true
	case DeliveryBlacklisted:
		return providers.StatusRejectedBlacklist, false, true
	case DeliveryFiltered:
		return providers.StatusRejectedContent, false, true
	case DeliveryNoCredit:
		return providers.StatusFailedProvider, false, true
	case DeliveryInvalidSender:
		return providers.StatusRejectedSender, false, true
	case DeliveryNotFound:
		return "", true, true
	}
	return "", false, false
}

type dlrKey struct {
	batch  int64
	msisdn string
}

// PullDLR implements providers.DLRPuller with GetMultipleSmsDeliveries in
// chunks of MaxDLRItems. Queries without a numeric BatchRef or MSISDN, and
// recipients the provider does not report, are omitted; deliveryStatus 34
// is reported as NotFound; undocumented values are omitted (and logged).
// Each answer is matched back by (scheduledMessageId, number); an entry
// without scheduledMessageId is matched by number when that is unambiguous
// within its chunk.
func (a *WSAdapter) PullDLR(ctx context.Context, q []providers.DLRQuery) ([]providers.StatusUpdate, error) {
	idx := map[dlrKey][]int{}
	var items []DeliveryItem
	for i, x := range q {
		batch, err := strconv.ParseInt(x.BatchRef, 10, 64)
		if err != nil || batch <= 0 || x.MSISDN == "" {
			continue
		}
		k := dlrKey{batch, canonical(x.MSISDN)}
		if _, seen := idx[k]; !seen {
			items = append(items, DeliveryItem{MessageID: batch, RecipientNumber: x.MSISDN})
		}
		idx[k] = append(idx[k], i)
	}
	var out []providers.StatusUpdate
	for start := 0; start < len(items); start += MaxDLRItems {
		chunk := items[start:min(start+MaxDLRItems, len(items))]
		resp, err := a.api.GetMultipleSmsDeliveries(ctx, GetMultipleDeliveriesRequest{Items: chunk})
		if err != nil {
			return nil, providers.AsError(err)
		}
		now := a.clock.Now()
		reported := map[dlrKey]bool{}
		for _, d := range resp.NumberDeliveryStatus {
			k, ok := matchDelivery(chunk, d)
			if !ok || reported[k] {
				continue
			}
			st, notFound, known := deliveryStatus(d.DeliveryStatus)
			if !known {
				a.log.WarnContext(ctx, "pishgamrayan undocumented deliveryStatus", slog.Int("delivery_status", int(d.DeliveryStatus)),
					slog.Int64("batch", k.batch), logx.MSISDN("msisdn", k.msisdn))
				continue
			}
			reported[k] = true
			for _, qi := range idx[k] {
				out = append(out, providers.StatusUpdate{
					MessageID: q[qi].MessageID, BatchRef: q[qi].BatchRef, ProviderRef: q[qi].ProviderRef, MSISDN: q[qi].MSISDN,
					Status: st, NotFound: notFound, RawCode: strconv.Itoa(int(d.DeliveryStatus)), OccurredAt: now,
				})
			}
		}
	}
	return out, nil
}

// matchDelivery finds the queried pair a delivery entry answers.
func matchDelivery(chunk []DeliveryItem, d MultipleDelivery) (dlrKey, bool) {
	n := canonical(d.ToNumber)
	if d.ScheduledMessageID != 0 {
		for _, it := range chunk {
			if it.MessageID == d.ScheduledMessageID && canonical(it.RecipientNumber) == n {
				return dlrKey{it.MessageID, n}, true
			}
		}
		return dlrKey{}, false
	}
	var found dlrKey
	hits := 0
	for _, it := range chunk {
		if canonical(it.RecipientNumber) == n {
			found = dlrKey{it.MessageID, n}
			hits++
		}
	}
	return found, hits == 1
}

// ---- inbound

// PullInbound implements providers.InboundPuller with GetMessage and
// markAsRead=false, so messages stay unread upstream and a repeated pull
// returns them again.
//
// Window: the request covers [floor(from), ceil(to)] in whole seconds (the
// wire format has no fractions) and the answer is filtered to messages
// whose dateTimeReceive t satisfies from <= t < to, so adjacent windows
// split at any instant partition the messages. Truncated is set when the
// answer holds InboundPageLimit messages (before filtering): the window
// may hold more.
//
// ProviderRef = hex SHA-256 of (line, sender, text, receive time in UTC);
// the k-th identical copy (k >= 1) inside one answer gets the suffix ":k",
// so two identical messages in the same second are both kept.
func (a *WSAdapter) PullInbound(ctx context.Context, line string, from, to time.Time) (providers.InboundPage, error) {
	if !to.After(from) {
		return providers.InboundPage{}, nil
	}
	upper := to.Truncate(time.Second)
	if upper.Before(to) {
		upper = upper.Add(time.Second)
	}
	resp, err := a.api.GetMessage(ctx, GetMessageRequest{
		DateTimeFrom: At(from), DateTimeTo: At(upper), PrivateNumber: line, MarkAsRead: false,
	})
	if err != nil {
		return providers.InboundPage{}, providers.AsError(err)
	}
	page := providers.InboundPage{Truncated: len(resp.Messages) >= InboundPageLimit}
	copies := map[string]int{}
	for _, m := range resp.Messages {
		at, perr := ParseTime(m.DateTimeReceive)
		if perr != nil {
			return providers.InboundPage{}, badResponse(epGetMessage, 0, perr)
		}
		if at.Before(from) || !at.Before(to) {
			continue
		}
		sender := canonical(m.SenderMobile)
		ref := InboundRef(line, sender, m.SMSText, at)
		if k := copies[ref]; k > 0 {
			copies[ref]++
			ref += ":" + strconv.Itoa(k)
		} else {
			copies[ref] = 1
		}
		page.Messages = append(page.Messages, providers.InboundMessage{
			AccountID: a.accountID, Line: line, From: sender, Text: m.SMSText, ReceivedAt: at, ProviderRef: ref,
		})
	}
	slices.SortStableFunc(page.Messages, func(x, y providers.InboundMessage) int { return x.ReceivedAt.Compare(y.ReceivedAt) })
	return page, nil
}

// InboundRef is the deterministic dedupe key of a GetMessage entry (which
// has no id): hex SHA-256 over line, sender, text and the receive instant
// in UTC.
func InboundRef(line, sender, text string, at time.Time) string {
	h := sha256.New()
	for _, part := range []string{line, sender, text, at.UTC().Format(time.RFC3339Nano)} {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ---- account

// Balance implements providers.AccountInspector (GetCredit, rial).
func (a *WSAdapter) Balance(ctx context.Context) (money.Rial, error) {
	resp, err := a.api.GetCredit(ctx)
	if err != nil {
		return 0, providers.AsError(err)
	}
	return money.Rial(resp.Credit), nil
}

// Lines implements providers.AccountInspector (PrivateNumberList).
func (a *WSAdapter) Lines(ctx context.Context) ([]providers.ProviderLine, error) {
	resp, err := a.api.PrivateNumberList(ctx)
	if err != nil {
		return nil, providers.AsError(err)
	}
	return providerLines(resp.Numbers), nil
}

func providerLines(ns []PrivateNumber) []providers.ProviderLine {
	out := make([]providers.ProviderLine, 0, len(ns))
	for _, n := range ns {
		out = append(out, providers.ProviderLine{Number: n.Number, Type: providers.LineType(n.Type)})
	}
	slices.SortFunc(out, func(x, y providers.ProviderLine) int { return cmp.Compare(x.Number, y.Number) })
	return out
}

// Health implements providers.HealthChecker with GetCredit, which checks
// the token, the IP allowlist and the organization in one cheap call.
func (a *WSAdapter) Health(ctx context.Context) error {
	if _, err := a.api.GetCredit(ctx); err != nil {
		return providers.AsError(err)
	}
	return nil
}

// EgressIP implements providers.EgressIPReporter (GetIp).
func (a *WSAdapter) EgressIP(ctx context.Context) (string, error) {
	ip, err := a.api.GetIP(ctx)
	if err != nil {
		return "", providers.AsError(err)
	}
	return strings.TrimSpace(ip), nil
}

// Summary implements providers.AccountSummarizer
// (GetIpCreditPrivateNumberPhonebook).
func (a *WSAdapter) Summary(ctx context.Context) (providers.AccountSummary, error) {
	resp, err := a.api.GetIPCreditPrivateNumberPhonebook(ctx)
	if err != nil {
		return providers.AccountSummary{}, providers.AsError(err)
	}
	return providers.AccountSummary{
		Balance: money.Rial(resp.Credit), Lines: providerLines(resp.Numbers), EgressIP: strings.TrimSpace(resp.IP),
	}, nil
}
