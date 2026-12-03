package messaging

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/platform/smsparts"
	"tekmapayamak/internal/tenant"
)

// Recipient issue reasons of a quote (RecipientIssue.reason in the portal
// spec): intake's invalid_number is split by its cause.
const (
	IssueInvalid     = "invalid"
	IssueLandline    = "landline"
	IssueForeign     = "foreign"
	IssueDuplicate   = ReasonDuplicate
	IssueOptedOut    = ReasonOptedOut
	IssueBlacklisted = ReasonBlacklisted
)

// Quote warnings (SmsWarning in the portal spec).
const (
	// WarnAdvertisingWindow: the advertising window is closed at send
	// time; the messages would wait (DEFERRED) until it opens.
	WarnAdvertisingWindow = "advertising_window"
	// WarnOptOutMissing: an advertising body lacks the «لغو۱۱» opt-out
	// hint.
	WarnOptOutMissing = "opt_out_missing"
	// WarnLinks: a body contains a URL or domain name.
	WarnLinks = "links"
	// WarnScheduled: the send is scheduled for later.
	WarnScheduled = "scheduled"
	// WarnSandbox: simulated send, no money and no provider.
	WarnSandbox = "sandbox"
	// WarnLowBalance: after this send the balance would not cover another
	// one of the same cost (also set when it does not cover this one).
	WarnLowBalance = "low_balance"
)

// MaxQuoteIssues bounds QuoteResult.Issues.
const MaxQuoteIssues = 100

// QuoteResult previews a send: what intake would accept and hold.
type QuoteResult struct {
	// Recipients is the number of messages the send would create.
	Recipients int
	// Issues are the first MaxQuoteIssues skipped recipients (Index in the
	// call, IssueXxx reasons); IssuesTotal counts them all.
	Issues      []Rejection
	IssuesTotal int
	// Parts over all messages; PartsPerMessage of the longest body.
	Parts           int
	PartsPerMessage int
	// Encoding and Characters (runes) of the longest body.
	Encoding   smsparts.Encoding
	Characters int
	// Charge is the sum over the messages (0 for a sandbox quote).
	Charge billing.Charge
	// Balance is the wallet's available amount; Sufficient reports whether
	// it covers Charge (always true for a sandbox quote).
	Balance    money.Rial
	Sufficient bool
	// Sender and LineClass are the line that would be used.
	Sender    string
	LineClass lines.Class
	Warnings  []string
}

// Total is the gross amount the send would hold.
func (q QuoteResult) Total() money.Rial { return q.Charge.Gross() }

// Quote previews in without sending: the same validation, normalization,
// dedupe, blacklist/opt-out filtering, content rules, KYC level gate, part
// counting and pricing as Send, in a read-only transaction (nothing is
// held, written or enqueued). Recipient limits are those of a whole panel
// send (MaxPanelRecipients) rather than one request, since the panel
// splits larger sends. Only KindSMS and KindP2P are quoted.
//
// Errors are Send's for problems that would refuse the whole call
// (validation_failed, line_not_allowed, content_rejected, no_price,
// kyc_level_required, sending_window_closed). What Send reports per
// recipient (invalid, duplicate, opted out, blacklisted) and per wallet
// (insufficient funds) is reported in the result instead, and an account
// that may not send live traffic yet still gets its prices.
func (s *Service) Quote(ctx context.Context, in SendInput) (QuoteResult, error) {
	if in.Kind != KindSMS && in.Kind != KindP2P {
		return QuoteResult{}, fmt.Errorf("messaging: quote: unsupported kind %q", in.Kind)
	}
	p, err := prepareLimits(in, MaxPanelRecipients, MaxPanelRecipients)
	if err != nil {
		return QuoteResult{}, err
	}
	it := &intake{in: in, p: p, now: s.Clock.Now(), body: in.Body}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return QuoteResult{}, fmt.Errorf("messaging: quote: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	return s.quoteTx(ctx, tx, it)
}

func (s *Service) quoteTx(ctx context.Context, tx pgx.Tx, it *intake) (QuoteResult, error) {
	in := it.in
	var err error
	it.tenant, err = s.Tenants.Get(ctx, tx, in.TenantID)
	if errors.Is(err, tenant.ErrNotFound) {
		return QuoteResult{}, apiErr(http.StatusForbidden, CodeTenantInactive, "Tenant may not send (inactive or KYC not verified)")
	}
	if err != nil {
		return QuoteResult{}, fmt.Errorf("messaging: load tenant: %w", err)
	}
	if err := s.resolveLine(ctx, tx, it); err != nil {
		return QuoteResult{}, err
	}
	if err := checkKYCLevel(in, it.tenant, it.line); err != nil {
		return QuoteResult{}, err
	}
	if it.set, err = s.Settings.Get(ctx, tx); err != nil {
		return QuoteResult{}, fmt.Errorf("messaging: settings: %w", err)
	}
	it.class = classify(in.Kind, it.line.Class)
	if err := s.checkContent(ctx, tx, it); err != nil {
		return QuoteResult{}, err
	}
	if err := s.filterLists(ctx, tx, it); err != nil {
		return QuoteResult{}, err
	}
	sendTime, scheduled, deferred, err := s.timing(it)
	if err != nil {
		return QuoteResult{}, err
	}

	res := QuoteResult{Recipients: len(it.p.recipients), Sender: it.line.Number, LineClass: it.line.Class,
		IssuesTotal: len(it.p.rejected), Issues: quoteIssues(in, it.p.rejected)}

	// Bodies: the broadcast body, or each P2P body.
	var bodies []string
	if in.Kind == KindP2P {
		for _, r := range it.p.recipients {
			bodies = append(bodies, r.body)
		}
	} else {
		bodies = []string{it.body}
	}
	longest := it.body
	if in.Kind == KindP2P {
		bestParts, bestRunes := -1, -1
		for _, b := range bodies {
			parts, runes := smsparts.Count(b).Parts, utf8.RuneCountInString(b)
			if parts > bestParts || (parts == bestParts && runes > bestRunes) {
				longest, bestParts, bestRunes = b, parts, runes
			}
		}
	}
	li := smsparts.Count(longest)
	res.Encoding, res.PartsPerMessage, res.Characters = li.Encoding, li.Parts, utf8.RuneCountInString(longest)

	pr := s.newPricer(tx, in, billing.ChannelSMS, it.line.Class, sendTime)
	bodyInfo := smsparts.Count(it.body)
	for _, r := range it.p.recipients {
		info := bodyInfo
		if in.Kind == KindP2P {
			info = smsparts.Count(r.body)
		}
		q, err := pr.price(ctx, r.operator, info.Encoding, info.Parts)
		if err != nil {
			return QuoteResult{}, err
		}
		res.Parts += info.Parts
		res.Charge.Net += q.Charge.Net
		res.Charge.VAT += q.Charge.VAT
		res.Charge.Levy += q.Charge.Levy
	}

	bal, err := s.Ledger.Balance(ctx, tx, in.TenantID)
	if err != nil {
		return QuoteResult{}, fmt.Errorf("messaging: balance: %w", err)
	}
	res.Balance = bal.Available
	res.Sufficient = !in.Live || res.Total() <= bal.Available

	if deferred {
		res.Warnings = append(res.Warnings, WarnAdvertisingWindow)
	}
	if it.line.Class == lines.ClassAdvertising {
		for _, b := range bodies {
			if !HasOptOutHint(b) {
				res.Warnings = append(res.Warnings, WarnOptOutMissing)
				break
			}
		}
	}
	for _, b := range bodies {
		if containsLink(b) {
			res.Warnings = append(res.Warnings, WarnLinks)
			break
		}
	}
	if scheduled {
		res.Warnings = append(res.Warnings, WarnScheduled)
	}
	if !in.Live {
		res.Warnings = append(res.Warnings, WarnSandbox)
	} else if res.Total() > 0 && bal.Available-res.Total() < res.Total() {
		res.Warnings = append(res.Warnings, WarnLowBalance)
	}
	if res.Warnings == nil {
		res.Warnings = []string{}
	}
	return res, nil
}

// quoteIssues maps intake rejections to quote issues (first
// MaxQuoteIssues, in call order).
func quoteIssues(in SendInput, rejs []Rejection) []Rejection {
	// Intake appends list rejections after the number ones; report them in
	// call order.
	sorted := slices.Clone(rejs)
	slices.SortStableFunc(sorted, func(a, b Rejection) int { return a.Index - b.Index })
	n := min(len(sorted), MaxQuoteIssues)
	out := make([]Rejection, n)
	for i, r := range sorted[:n] {
		r.Reason = issueReason(r)
		if r.Reason != IssueDuplicate && r.Reason != IssueOptedOut && r.Reason != IssueBlacklisted {
			// Invalid numbers are reported as given.
			r.Recipient = rawRecipient(in, r.Index, r.Recipient)
		}
		out[i] = r
	}
	return out
}

func issueReason(r Rejection) string {
	if r.Reason != ReasonInvalidNumber {
		return r.Reason
	}
	_, err := msisdn.Normalize(r.Recipient)
	switch {
	case errors.Is(err, msisdn.ErrLandline):
		return IssueLandline
	case errors.Is(err, msisdn.ErrForeign):
		return IssueForeign
	}
	return IssueInvalid
}

func rawRecipient(in SendInput, i int, fallback string) string {
	switch {
	case in.Kind == KindP2P && i < len(in.P2P):
		return in.P2P[i].Recipient
	case in.Kind != KindP2P && i < len(in.Recipients):
		return in.Recipients[i]
	}
	return fallback
}

// HasOptOutHint reports whether body carries the opt-out instruction
// «لغو۱۱» (any digit script, spacing or ZWNJ), which advertising messages
// must include.
func HasOptOutHint(body string) bool {
	t := normalizeText(body)
	var b strings.Builder
	for _, r := range t {
		if unicode.IsSpace(r) {
			continue
		}
		b.WriteRune(r)
	}
	return strings.Contains(b.String(), "لغو11")
}
