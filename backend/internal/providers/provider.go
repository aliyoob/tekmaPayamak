// Package providers is the contract between the messaging core and every
// upstream route (PishgamRayan HTTP API, direct operator SMPP, fakes).
//
// The messaging core never imports a concrete adapter. It resolves a
// provider account to an implementation through Manager (a per-process
// cache over Registry) and talks only to the interfaces below. Adapters
// translate their wire protocol, status codes and calendars into these
// types.
//
// Every adapter implements Adapter. What else it implements depends on the
// product it serves; callers type-assert (or use AsSMS) to reach it:
//
//   - SMSProvider: SMS submit (PishgamRayan web service, SMPP, fake).
//   - DLRPuller, InboundPuller: polling-only providers (PishgamRayan).
//   - AccountInspector, HealthChecker, EgressIPReporter (or the single-call
//     AccountSummarizer): monitoring, credit/line sync and the admin "check".
//   - VoiceProvider: TTS, voice file and voice OTP (PishgamRayan).
//   - VoiceGroupManager: provider-side voice message groups (PishgamRayan).
//   - Closer: adapters that own long-lived resources (SMPP binds).
//
// KindPishgamSmart adapters implement Adapter (plus the optional monitoring
// interfaces) and no SMSProvider: SmartSMS is a two-step, anonymous-audience
// flow without recipients. Its own optional interface (SmartProvider) is
// added to this package, additively, before the smart work starts.
//
// Ownership: this package is shared. Changing an exported type or method is
// a cross-team change — record it in docs/adr and notify all owners
// (see CLAUDE.md). Adding optional interfaces is fine.
package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"

	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/platform/smsparts"
)

// Kind identifies an adapter implementation.
type Kind string

const (
	KindPishgamWS    Kind = "pishgamrayan_ws"    // regular SMS / OTP / voice web service
	KindPishgamSmart Kind = "pishgamrayan_smart" // location-based SmartSMS web service (Adapter only, no SMSProvider)
	KindSMPP         Kind = "smpp"               // direct operator / aggregator SMPP (PlacementGateway)
	KindFake         Kind = "fake"               // in-memory, tests and local dev
)

// Account is a configured upstream account (row in provider_accounts).
type Account struct {
	ID   string
	Kind Kind
	Name string
	// Config is exactly the core.yaml ProviderConfig object of this account
	// as stored (ProviderConfigPishgamWS, ProviderConfigPishgamSmart,
	// ProviderConfigSMPP or ProviderConfigFake), INCLUDING its "kind"
	// discriminator, e.g. {"kind":"smpp","host":"…","port":2775,…}. It never
	// holds the secret (see Secret). Rules every adapter follows, implemented
	// once by DecodeConfig:
	//
	//   - "kind" is accepted; a value other than the adapter's Kind() is an
	//     error. It may be absent (accounts built by hand in tests and
	//     seeds).
	//   - Every other key must be one core.yaml defines for that kind;
	//     unknown keys are an error (typo protection; a new key starts in
	//     core.yaml, see CLAUDE.md).
	//   - Optional keys may be absent whether or not core filled them in:
	//     the adapter applies the core.yaml default for every absent key.
	//     (providers/fake is the one exception: an absent key keeps the
	//     running instance's value, so a test's setters survive a rebuild;
	//     see fake.Config.)
	//   - Empty input and JSON null mean "every key at its default".
	//
	// A config the adapter rejects makes its Factory fail, so Manager.Get
	// returns that error for the account until the config is fixed. Each
	// kind also registers the same checks as a ConfigCheck
	// (WithConfigCheck), which Registry.CheckConfig runs without building an
	// adapter, so core validates admin input in cmd/api for every kind.
	Config json.RawMessage
	// Secret is already decrypted (token, SMPP password).
	Secret string
	// Version changes whenever the stored account configuration changes
	// (config, secret, kind, status) and never because of runtime state;
	// provideraccounts fills it from a config-change timestamp that
	// runtime-state writes (Store.RecordBalance, RecordCheck, RecordCircuit)
	// do not touch, so they never force a rebuild or an SMPP re-bind.
	// Manager rebuilds a cached adapter when the Version it was built from
	// differs from the one passed to Get. Opaque: compared for equality only.
	Version string
}

// DecodeConfig decodes an Account.Config into dst, a pointer to the
// adapter's config struct whose json tags are the core.yaml keys of kind k,
// following the rules documented on Account.Config. Adapters use it in
// both their Factory and their ConfigCheck (WithConfigCheck):
//
//   - empty input or JSON null leaves dst unchanged;
//   - otherwise raw must be one JSON object; its "kind", when present, must
//     be the string k, and is not decoded into dst;
//   - every other key must match the json name of a field of dst exactly,
//     case included (encoding/json alone would accept "baseURL" for
//     "baseUrl"): unknown keys are an error; absent keys leave their
//     fields unchanged, so callers pre-fill dst with the core.yaml
//     defaults and validate ranges afterwards.
//
// Errors carry no package prefix; adapters wrap them, e.g.
// fmt.Errorf("smpp: config: %w", err).
func DecodeConfig(raw json.RawMessage, k Kind, dst any) error {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return fmt.Errorf("not a JSON object: %w", err)
	}
	if v, ok := fields["kind"]; ok {
		var got string
		if err := json.Unmarshal(v, &got); err != nil || Kind(got) != k {
			return fmt.Errorf("kind must be %q", k)
		}
		delete(fields, "kind")
	}
	if err := checkExactKeys(fields, dst); err != nil {
		return err
	}
	rest, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(rest))
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

// Adapter is the one interface every provider implementation satisfies.
// Everything else is an optional interface the caller type-asserts to.
type Adapter interface {
	Kind() Kind
}

// Closer is implemented by adapters that own long-lived resources (SMPP
// binds, enquire_link goroutines, token buckets). Manager calls Close when
// the account's Version changes, on Invalidate and on CloseAll.
//
// Other goroutines may still hold the adapter while Close runs; calls that
// are in flight or start afterwards must fail with a classified *Error
// (ClassTransient when nothing was sent, ClassAmbiguous when a PDU may have
// left) and must not panic. Close must honour ctx and be idempotent.
type Closer interface {
	Close(ctx context.Context) error
}

// AsSMS returns a as an SMSProvider when it implements one. A false result
// means the account cannot carry SMS (e.g. KindPishgamSmart). Routing
// excludes such accounts by Account.Kind, without building an adapter (see
// SMSProvider); a submit worker that still gets false treats it like a
// ScopeCapability failure and fails over to the next account.
func AsSMS(a Adapter) (SMSProvider, bool) {
	p, ok := a.(SMSProvider)
	return p, ok
}

// Capabilities tell the submit worker's chunker what one live adapter can
// do (submit shapes, batching limits, idempotency). They are read from the
// adapter itself, so only in a process that can build it; routing never
// needs them (see SMSProvider).
type Capabilities struct {
	Broadcast   bool // one body, many recipients
	P2P         bool // a different body per recipient
	Template    bool // provider-side approved template (e.g. PishgamRayan otpId)
	TemplateP2P bool // template with per-recipient params

	VoiceTTS  bool
	VoiceFile bool
	VoiceOTP  bool
	// VoiceDLR is true when voice BatchRefs/ProviderRefs can be polled
	// through DLRPuller. PishgamRayan: false (no documented voice delivery
	// report), so voice sends stay SUBMITTED until the core expires them.
	VoiceDLR bool

	Inbound bool // can deliver MO messages (pull or push)
	PushDLR bool // delivers status via EventSink (SMPP); false = must poll

	// Batching limits for one Submit call, enforced by
	// SubmitRequest.Validate. 0 means "no limit".
	//
	// MaxRecipientsPerCall caps len(SubmitRequest.Recipients).
	// PishgamRayan: 100 (status code 26).
	MaxRecipientsPerCall int
	// MaxTotalParts caps SubmitRequest.TotalParts(): the sum, over all
	// recipients of the call, of the SMS parts each recipient receives.
	// For SubmitBroadcast that is recipients × parts. PishgamRayan: 100
	// (status code 23). For P2P the provider does not document how it
	// counts; summing per-recipient parts is our assumption (see plan §16).
	MaxTotalParts int

	// Idempotent is true if retrying a Submit after an ambiguous failure
	// cannot produce a duplicate send. PishgamRayan: false.
	Idempotent bool
}

// Supports reports whether c allows the submit shape k.
func (c Capabilities) Supports(k SubmitKind) bool {
	switch k {
	case SubmitBroadcast:
		return c.Broadcast
	case SubmitP2P:
		return c.P2P
	case SubmitTemplate:
		return c.Template
	case SubmitTemplateP2P:
		return c.TemplateP2P
	}
	return false
}

// SubmitKind selects the send shape.
type SubmitKind uint8

const (
	SubmitBroadcast   SubmitKind = iota + 1 // Body to all Recipients
	SubmitP2P                               // Recipients[i].Body each
	SubmitTemplate                          // TemplateRef + Params to all Recipients
	SubmitTemplateP2P                       // TemplateRef + Recipients[i].Params each
)

// String returns a stable lowercase name, for logs and metrics.
func (k SubmitKind) String() string {
	switch k {
	case SubmitBroadcast:
		return "broadcast"
	case SubmitP2P:
		return "p2p"
	case SubmitTemplate:
		return "template"
	case SubmitTemplateP2P:
		return "template_p2p"
	}
	return fmt.Sprintf("SubmitKind(%d)", uint8(k))
}

// Recipient is one destination inside a submit (or voice) batch.
type Recipient struct {
	// MessageID is our id for this recipient's message row. Adapters must
	// echo it in RecipientResult and, where the protocol allows, in DLRs.
	// Unique within one request.
	MessageID string
	// MSISDN is the destination in canonical form.
	//
	// SMS (SubmitRequest): a canonical mobile "989XXXXXXXXX"
	// (msisdn.Normalize). MSISDNs must be unique within one SubmitRequest:
	// PishgamRayan removes duplicates before sending and correlates DLRs by
	// (BatchRef, MSISDN), so a repeated number would be silently dropped yet
	// share one DLR. The chunker puts a repeated number into another call;
	// SubmitRequest.Validate rejects duplicates.
	//
	// Voice (TTSRequest, VoiceFileRequest): may also be a canonical
	// landline, "98" + the national number without its leading 0 (e.g.
	// "983131234567"), as produced by msisdn.NormalizeDestination. Adapters
	// convert to the provider's wire form (PishgamRayan: "03131234567").
	MSISDN string
	// Operator is the best-effort home operator (routing/pricing hint);
	// msisdn.OperatorUnknown for landlines.
	Operator msisdn.Operator
	// Body is the text for SubmitP2P (required, non-empty).
	Body string
	// Encoding and Parts describe Body for SubmitP2P as priced by the core
	// (smsparts.Count). For SubmitTemplateP2P, Parts is the rendered part
	// count when the core knows it (0 = unknown). Adapters that need the
	// encoding on the wire (SMPP data_coding) derive it from the text they
	// actually send; TotalParts never trusts a Parts value lower than the
	// count of Body.
	Encoding smsparts.Encoding
	Parts    int
	// Params are used for SubmitTemplateP2P.
	Params []string
}

// SubmitRequest is one provider call. The submit worker builds it by
// chunking against the live adapter's Capabilities and calls Validate
// before Submit (see SMSProvider); adapters must still call Validate (or
// check equivalently) before touching the wire.
type SubmitRequest struct {
	Kind   SubmitKind
	Sender string // sender line number exactly as the provider knows it
	Body   string // SubmitBroadcast
	// Encoding and Parts describe Body for SubmitBroadcast (Parts = parts
	// each recipient receives, smsparts.Count). For SubmitTemplate, Parts is
	// the rendered part count when the core knows it (0 = unknown). Not
	// used for the P2P kinds: see Recipient.Encoding/Parts.
	Encoding    smsparts.Encoding
	Parts       int
	TemplateRef string   // SubmitTemplate*: provider template id (otpId)
	Params      []string // SubmitTemplate
	Recipients  []Recipient
	// ValidityPeriod bounds delivery attempts (honoured by SMPP; ignored
	// where unsupported). Zero = provider default.
	ValidityPeriod time.Duration
	// IdempotencyKey is stable across retries of the same batch; adapters
	// that support dedupe should pass it upstream.
	IdempotencyKey string
}

// TotalParts returns the number of SMS parts this call sends in total, the
// quantity Capabilities.MaxTotalParts limits: the sum over recipients of the
// parts each one receives (recipients × parts for SubmitBroadcast).
//
// Per recipient it takes the larger of the declared Parts and
// smsparts.Count of the body, so a core that under-counts cannot slip past
// the limit; an empty or unknown body counts as one part. exact is false
// when some recipient's count is a guess: a template kind whose rendered
// length the core did not supply (Parts == 0), counted as one part. The
// chunker should then chunk by MaxRecipientsPerCall and keep templates
// short enough that one part is the truth.
func (r SubmitRequest) TotalParts() (total int, exact bool) {
	exact = true
	switch r.Kind {
	case SubmitBroadcast:
		total = len(r.Recipients) * partsOf(r.Body, r.Parts)
	case SubmitP2P:
		for _, rc := range r.Recipients {
			total += partsOf(rc.Body, rc.Parts)
		}
	case SubmitTemplate:
		if r.Parts <= 0 {
			exact = false
		}
		total = len(r.Recipients) * max(r.Parts, 1)
	case SubmitTemplateP2P:
		for _, rc := range r.Recipients {
			p := rc.Parts
			if p <= 0 {
				p = r.Parts
			}
			if p <= 0 {
				exact = false
				p = 1
			}
			total += p
		}
	default:
		total, exact = len(r.Recipients), false
	}
	return total, exact
}

// partsOf is the conservative part count of one body: the larger of the
// declared count and the counted one, at least 1.
func partsOf(body string, declared int) int {
	return max(declared, smsparts.Count(body).Parts, 1)
}

// Codes of the *Error returned by SubmitRequest.Validate. They are stable:
// tests, metrics and alerts match on them. A Validate failure means the
// chunker or intake has a bug; the core fails the affected messages and
// alerts the team (plan §5.1: codes 23/26 are "our chunker bug").
const (
	CodeNoRecipients       = "providers.no_recipients"
	CodeUnsupportedKind    = "providers.unsupported_kind"
	CodeTooManyRecipients  = "providers.too_many_recipients"
	CodeTooManyParts       = "providers.too_many_parts"
	CodeDuplicateMSISDN    = "providers.duplicate_msisdn"
	CodeDuplicateMessageID = "providers.duplicate_message_id"
	CodeInvalidRequest     = "providers.invalid_request"
)

// Validate checks r against the shared submit contract and the limits in c.
// It returns nil or a *Error of ClassPermanent:
//
//   - CodeUnsupportedKind (ScopeCapability): this route cannot send r.Kind;
//     another route may, so the submit worker fails over to the next
//     candidate account (see SMSProvider).
//   - every other code (ScopeRequest): r itself is malformed — no
//     recipients, an unknown Kind, too many recipients, TotalParts over
//     MaxTotalParts, a repeated MSISDN or MessageID, a non-canonical mobile
//     MSISDN, an empty MessageID, Sender, broadcast Body, P2P Body or
//     TemplateRef.
//
// The messaging chunker, the fake and every adapter call Validate, so the
// three cannot drift apart.
func (r SubmitRequest) Validate(c Capabilities) error {
	if len(r.Recipients) == 0 {
		return invalid(CodeNoRecipients, ScopeRequest, "no recipients")
	}
	if r.Kind < SubmitBroadcast || r.Kind > SubmitTemplateP2P {
		return invalid(CodeInvalidRequest, ScopeRequest, "unknown submit kind "+r.Kind.String())
	}
	if !c.Supports(r.Kind) {
		return invalid(CodeUnsupportedKind, ScopeCapability, "submit kind "+r.Kind.String()+" not supported")
	}
	if r.Sender == "" {
		return invalid(CodeInvalidRequest, ScopeRequest, "empty sender")
	}
	switch r.Kind {
	case SubmitBroadcast:
		if r.Body == "" {
			return invalid(CodeInvalidRequest, ScopeRequest, "empty body")
		}
	case SubmitTemplate, SubmitTemplateP2P:
		if r.TemplateRef == "" {
			return invalid(CodeInvalidRequest, ScopeRequest, "empty template ref")
		}
	}
	if n := c.MaxRecipientsPerCall; n > 0 && len(r.Recipients) > n {
		return invalid(CodeTooManyRecipients, ScopeRequest,
			fmt.Sprintf("%d recipients > limit %d", len(r.Recipients), n))
	}
	if n := c.MaxTotalParts; n > 0 {
		if total, _ := r.TotalParts(); total > n {
			return invalid(CodeTooManyParts, ScopeRequest, fmt.Sprintf("%d total parts > limit %d", total, n))
		}
	}
	numbers := make(map[string]struct{}, len(r.Recipients))
	ids := make(map[string]struct{}, len(r.Recipients))
	for i, rc := range r.Recipients {
		if rc.MessageID == "" {
			return invalid(CodeInvalidRequest, ScopeRequest, fmt.Sprintf("recipient %d: empty message id", i))
		}
		if _, dup := ids[rc.MessageID]; dup {
			return invalid(CodeDuplicateMessageID, ScopeRequest, fmt.Sprintf("recipient %d: repeated message id", i))
		}
		ids[rc.MessageID] = struct{}{}
		if !msisdn.IsCanonical(rc.MSISDN) {
			return invalid(CodeInvalidRequest, ScopeRequest, fmt.Sprintf("recipient %d: msisdn not canonical mobile", i))
		}
		if _, dup := numbers[rc.MSISDN]; dup {
			return invalid(CodeDuplicateMSISDN, ScopeRequest, fmt.Sprintf("recipient %d: repeated msisdn", i))
		}
		numbers[rc.MSISDN] = struct{}{}
		if r.Kind == SubmitP2P && rc.Body == "" {
			return invalid(CodeInvalidRequest, ScopeRequest, fmt.Sprintf("recipient %d: empty body", i))
		}
	}
	return nil
}

// invalid builds a Validate error. The message never contains a phone
// number (it ends up in logs).
func invalid(code string, scope ErrorScope, msg string) *Error {
	return &Error{Class: ClassPermanent, Scope: scope, Code: code, Message: msg}
}

// Outcome is what happened to one recipient of a submit (or voice) call.
// It tells the core the next lifecycle step and the billing effect.
type Outcome uint8

const (
	// OutcomeAccepted: the provider took responsibility for the recipient.
	// Status = StatusSubmitted, Err = nil. The core moves the message to
	// SUBMITTED and captures the charge; DLRs follow.
	OutcomeAccepted Outcome = iota + 1
	// OutcomeRejected: the provider refused this recipient for good.
	// Status = the final rejection (REJECTED_*, FAILED_PROVIDER or FAILED),
	// Err = a ClassPermanent *Error. The core finalises the message and
	// releases the reservation.
	OutcomeRejected
	// OutcomeRetry: this recipient was NOT sent and may be sent again
	// (SMPP ESME_RTHROTTLED/ESME_RMSGQFUL, bind dropped before the PDU
	// left). Status = "", Err = *Error whose Class (transient, rate_limited,
	// account_blocked, outside_window) and Scope say how: re-queue on the
	// same route after RetryAfter, fail over, or DEFERRED until the window
	// opens. The reservation stays.
	OutcomeRetry
	// OutcomeAmbiguous: the recipient may or may not have been sent (no
	// submit_sm_resp before the window timeout), or only some segments of
	// its multi-segment message were accepted (see RecipientResult).
	// Status = StatusAmbiguous, Err = a ClassAmbiguous *Error. No automatic
	// retry unless Capabilities.Idempotent; the reservation stays open for
	// an operator.
	OutcomeAmbiguous
	// OutcomePendingDLR: the call succeeded, but the provider reported
	// that it silently removed some recipients without saying which
	// (PishgamRayan blackListCount, see SubmitResult.ProviderDropped).
	// Status = StatusSubmitted, Err = nil. The core moves the message to
	// SUBMITTED but keeps the charge reserved until a DLR settles it
	// (PishgamRayan deliveryStatus 14 → REJECTED_BLACKLIST → release).
	OutcomePendingDLR
)

// String returns a stable lowercase name, for logs and metrics.
func (o Outcome) String() string {
	switch o {
	case OutcomeAccepted:
		return "accepted"
	case OutcomeRejected:
		return "rejected"
	case OutcomeRetry:
		return "retry"
	case OutcomeAmbiguous:
		return "ambiguous"
	case OutcomePendingDLR:
		return "pending_dlr"
	}
	return fmt.Sprintf("Outcome(%d)", uint8(o))
}

// Valid reports whether o is a known outcome (the zero value is not).
func (o Outcome) Valid() bool { return o >= OutcomeAccepted && o <= OutcomePendingDLR }

// RecipientResult is the per-recipient outcome of a Submit.
//
// Multi-segment messages: there is exactly one RecipientResult per
// recipient, however many upstream PDUs its message took (SMPP sends a
// long message as several submit_sm segments, each with its own
// message_id and DLR). The adapter folds the segments into one result:
//
//   - every segment accepted: OutcomeAccepted;
//   - no segment accepted or unanswered (each was refused, or not sent
//     after an earlier refusal): the outcome and Err of the first refused
//     segment in segment order (OutcomeRejected or OutcomeRetry);
//   - otherwise — accepted and refused segments mixed, or any segment
//     without a response (as for a single PDU): OutcomeAmbiguous with a
//     ClassAmbiguous Err, since parts may reach the handset and a resend
//     would duplicate them.
//
// The adapter persists the segment → (MessageID, segment number) mapping
// in its own tables (smpp: migrations *_smpp_*) and aggregates the
// segments' DLRs into per-recipient StatusUpdates (see StatusUpdate and
// AggregateSegments). The core never sees segment ids.
type RecipientResult struct {
	MessageID string
	// Outcome classifies the result; the Outcome constants document which
	// Status and Err go with each value.
	Outcome Outcome
	// ProviderRef identifies this recipient upstream for DLR correlation.
	// It is the adapter's primary id for the recipient: for SMPP the
	// message_id of the first segment (in segment order) the SMSC
	// acknowledged, "" when none was. For PishgamRayan the batch id is in
	// BatchRef and the pair BatchRef+MSISDN identifies the recipient —
	// unique because MSISDNs are unique per request — so ProviderRef may be
	// "".
	ProviderRef string
	// Status after submit; see the Outcome constants.
	Status Status
	// Err explains every outcome except OutcomeAccepted/OutcomePendingDLR.
	Err *Error
}

// Validate checks that the fields of r agree with r.Outcome. The core
// treats a violation as an adapter bug: it records the recipient as
// AMBIGUOUS (it may have been sent) and alerts.
func (r RecipientResult) Validate() error {
	if r.MessageID == "" {
		return fmt.Errorf("providers: recipient result without message id")
	}
	bad := func(why string) error {
		return fmt.Errorf("providers: recipient %s outcome %s: %s", r.MessageID, r.Outcome, why)
	}
	switch r.Outcome {
	case OutcomeAccepted, OutcomePendingDLR:
		if r.Status != StatusSubmitted {
			return bad("status must be SUBMITTED, got " + string(r.Status))
		}
		if r.Err != nil {
			return bad("err must be nil")
		}
	case OutcomeRejected:
		if !r.Status.IsFinal() || !r.Status.IsRejection() || r.Status == StatusCanceled {
			return bad("status must be a final rejection, got " + string(r.Status))
		}
		if r.Err == nil || r.Err.Class != ClassPermanent {
			return bad("err must be a permanent *Error")
		}
	case OutcomeRetry:
		if r.Status != "" {
			return bad("status must be empty (the core sets QUEUED/DEFERRED), got " + string(r.Status))
		}
		if r.Err == nil {
			return bad("err must say why")
		}
		switch r.Err.Class {
		case ClassTransient, ClassRateLimited, ClassAccountBlocked, ClassOutsideWindow:
		default:
			return bad("err class must be transient, rate_limited, account_blocked or outside_window, got " + string(r.Err.Class))
		}
	case OutcomeAmbiguous:
		if r.Status != StatusAmbiguous {
			return bad("status must be AMBIGUOUS, got " + string(r.Status))
		}
		if r.Err == nil || r.Err.Class != ClassAmbiguous {
			return bad("err must be an ambiguous *Error")
		}
	default:
		return bad("unknown outcome")
	}
	return nil
}

// SubmitResult is returned by a Submit call that reached the provider.
//
// Rule for adapters: once any recipient of the call may have reached the
// upstream, return a SubmitResult (nil error) with exactly one
// RecipientResult per request recipient, so accepted ProviderRefs are never
// lost. Return a whole-call *Error (and a zero SubmitResult) only when every
// recipient shares one fate: nothing was sent (Validate failed, transport
// error before the request left, the provider rejected the whole request),
// or the whole call's fate is unknown (ClassAmbiguous, e.g. HTTP timeout
// after sending). The core applies a whole-call *Error to every recipient.
type SubmitResult struct {
	BatchRef string // provider batch id (PishgamRayan messageId)
	// Results has exactly one entry per request recipient, in request order.
	Results []RecipientResult
	// ProviderDropped is the number of recipients the provider says it
	// removed before sending and billing without naming them (PishgamRayan
	// blackListCount). When it is > 0, every recipient the adapter cannot
	// otherwise account for is OutcomePendingDLR; the core alerts and
	// reconciles at batch level, per-recipient truth comes from DLRs.
	ProviderDropped int
	// RawCode is the provider's response code, stored for audit.
	RawCode string
}

// Validate checks res against the request it answers: one valid result per
// recipient, in order, and enough OutcomePendingDLR results to cover
// ProviderDropped. Like RecipientResult.Validate, a failure is an adapter
// bug.
func (res SubmitResult) Validate(req SubmitRequest) error {
	if len(res.Results) != len(req.Recipients) {
		return fmt.Errorf("providers: %d results for %d recipients", len(res.Results), len(req.Recipients))
	}
	if res.ProviderDropped < 0 {
		return fmt.Errorf("providers: negative ProviderDropped %d", res.ProviderDropped)
	}
	pending := 0
	for i, rr := range res.Results {
		if rr.MessageID != req.Recipients[i].MessageID {
			return fmt.Errorf("providers: result %d is for message %q, want %q", i, rr.MessageID, req.Recipients[i].MessageID)
		}
		if err := rr.Validate(); err != nil {
			return err
		}
		if rr.Outcome == OutcomePendingDLR {
			pending++
		}
	}
	if pending < res.ProviderDropped {
		return fmt.Errorf("providers: provider dropped %d recipients but only %d are pending_dlr", res.ProviderDropped, pending)
	}
	return nil
}

// SMSProvider sends SMS. Every SMS-capable adapter implements it.
//
// Where its methods are used (the capability source for routing):
//
//   - Routing picks the ordered candidate accounts for a message from
//     static data only: the sender line's lines.Line.ProviderAccountIDs,
//     the template's provider refs (templates.Directory.ProviderRef) for
//     template sends, Account.Kind (no SMS on KindPishgamSmart) and circuit
//     state. It never builds an adapter or reads Capabilities, so it works
//     in every process, including for PlacementGateway kinds that
//     Manager.Get refuses outside the smpp-gateway (ErrWrongProcess).
//   - The submit worker runs in the process where the adapter lives
//     (cmd/worker for PlacementAnyProcess kinds, cmd/smpp-gateway for
//     PlacementGateway kinds, each working that account's submit queue). It
//     gets the adapter through Manager.Get, chunks by the live
//     Capabilities (Supports, MaxRecipientsPerCall, MaxTotalParts) and calls
//     SubmitRequest.Validate before Submit. A ScopeCapability error from
//     Validate or Submit (e.g. CodeUnsupportedKind) fails the chunk over to
//     the next candidate account; it is not a reason to fail the messages
//     while candidates remain.
type SMSProvider interface {
	Adapter
	// Capabilities returns the adapter's current capabilities. They may
	// change when the account's config changes (a rebuild); callers read
	// them per chunk rather than caching them across Manager.Get calls.
	Capabilities() Capabilities
	// Submit sends one batch. It must call req.Validate(Capabilities())
	// first. See SubmitResult for when to return a result and when a
	// whole-call *Error, whose Class/Scope the submit worker uses to decide
	// retry, failover, deferral and circuit breaking.
	Submit(ctx context.Context, req SubmitRequest) (SubmitResult, error)
}

// DLRQuery asks for the current status of one submitted recipient.
type DLRQuery struct {
	MessageID   string
	BatchRef    string
	ProviderRef string
	MSISDN      string
	SubmittedAt time.Time
}

// StatusUpdate is a delivery status change reported by a provider for one
// recipient (one message row), never for a segment of it.
//
// For a message sent as several segments (see RecipientResult), the adapter
// keeps each segment's latest status in its own tables and reports the
// recipient's aggregate as computed by AggregateSegments: while some
// segment is not final, the progress of the least advanced segment; once
// all are final, DELIVERED only when every segment is DELIVERED, otherwise
// the worst final status among them (any rejection, UNDELIVERED, EXPIRED or
// UNKNOWN wins over DELIVERED). It sends a StatusUpdate whenever the
// aggregate changes, carrying the recipient's MessageID and ProviderRef
// (its primary id), the RawCode of the segment report that decided the
// aggregate and the OccurredAt of the report that produced it.
type StatusUpdate struct {
	// MessageID is our id, set when the adapter can correlate the report
	// to it (pull adapters echo the matching DLRQuery.MessageID). Push
	// adapters (SMPP) always set it, from their own segment → message
	// mapping, so the core never has to correlate a push update by
	// ProviderRef.
	MessageID   string
	BatchRef    string
	ProviderRef string // RecipientResult.ProviderRef of the recipient
	MSISDN      string
	// Status is the provider-reported status; the core applies it only
	// when the current status Supersedes it. Empty when NotFound.
	Status Status
	// NotFound is true when the provider explicitly answered that it has no
	// record of this recipient (PishgamRayan deliveryStatus 34). It is not a
	// final answer: the dlr module counts consecutive NotFound replies and
	// decides UNKNOWN by its own policy (plan §5.1: after 3 attempts).
	NotFound   bool
	RawCode    string // provider-native code, stored for audit
	OccurredAt time.Time
}

// DLRPuller is implemented by providers without push DLR (PishgamRayan).
type DLRPuller interface {
	// MaxDLRBatch is the largest len(q) accepted by PullDLR.
	MaxDLRBatch() int
	// PullDLR returns the provider's current view of the queried
	// recipients. A query the provider has nothing to say about is simply
	// omitted (order of the result is not significant): adapters never
	// synthesise a final status such as UNKNOWN for state they do not
	// know; expiry and UNKNOWN are the dlr module's decisions.
	PullDLR(ctx context.Context, q []DLRQuery) ([]StatusUpdate, error)
}

// InboundMessage is an MO (mobile-originated) message to one of our lines.
type InboundMessage struct {
	AccountID  string
	Line       string // our sender line that received it
	From       string // canonical MSISDN when parseable, raw otherwise
	Text       string
	ReceivedAt time.Time
	// ProviderRef is a required, deterministic dedupe key: the provider's
	// message id, or — when the provider has none (PishgamRayan GetMessage)
	// — a hash of (line, normalised sender, text, ReceivedAt in UTC). The
	// same upstream message always yields the same ProviderRef.
	ProviderRef string
}

// InboundPage is the result of one PullInbound call.
type InboundPage struct {
	// Messages received in the requested window, oldest first when the
	// provider allows.
	Messages []InboundMessage
	// Truncated is true when the provider's page limit was hit
	// (PishgamRayan: 100 messages per response), so the window may hold
	// more messages than returned. The core then splits the window and
	// pulls the halves; it never hard-codes a provider page size.
	Truncated bool
}

// InboundPuller is implemented by providers that require polling for MO.
//
// PullInbound returns the messages received on line in [from, to). It must
// be non-destructive and repeatable: adapters never mark messages read or
// consumed upstream (PishgamRayan: markAsRead=false), so pulling the same
// window twice returns a superset of the first answer and a crash between
// the pull and the core's commit loses nothing. The core dedupes on
// ProviderRef and advances its cursor only after the rows commit.
type InboundPuller interface {
	PullInbound(ctx context.Context, line string, from, to time.Time) (InboundPage, error)
}

// EventSink receives push events from providers that have them (SMPP).
// The implementation (owned by the messaging core) persists the event —
// typically by enqueuing a River job — and must be idempotent because
// providers may redeliver. An adapter acknowledges the upstream PDU only
// after the sink returned nil.
//
// HandleStatus receives per-recipient updates only (see StatusUpdate):
// never one per segment, and ProviderRef is always the recipient's primary
// id, never another segment's message_id. A segment DLR that does not
// change the recipient's aggregate is only recorded in the adapter's own
// tables, and its PDU is acknowledged once that write committed. One that changes it is
// acknowledged only after both the write and HandleStatus succeeded; if
// the sink fails, the adapter leaves the PDU unacknowledged and hands the
// same aggregate to the sink again when the SMSC redelivers it, even
// though the segment status is already recorded.
type EventSink interface {
	HandleStatus(ctx context.Context, accountID string, u StatusUpdate) error
	HandleInbound(ctx context.Context, m InboundMessage) error
}

// LineType of a provider line.
type LineType uint8

const (
	LineSMS   LineType = 1
	LineVoice LineType = 4 // value mirrors PishgamRayan PrivateNumber.type
)

// ProviderLine is a sender number registered on the provider side.
type ProviderLine struct {
	Number string
	Type   LineType
}

// AccountInspector exposes upstream account state for monitoring/sync.
type AccountInspector interface {
	Balance(ctx context.Context) (money.Rial, error)
	Lines(ctx context.Context) ([]ProviderLine, error)
}

// HealthChecker is a cheap connectivity/auth probe used by the admin
// "check" action and circuit-breaker half-open checks. It uses the stored
// account only and must not open long-lived connections. Adapters of a
// PlacementGateway kind are only built inside the gateway, so callers in
// other processes get ErrWrongProcess from Manager and must read the bind
// state the gateway persists instead.
type HealthChecker interface {
	Health(ctx context.Context) error
}

// EgressIPReporter is implemented by adapters whose provider reports the
// public IP our requests arrive from (PishgamRayan GetIp). The admin
// "check" shows it (ProviderCheck.egressIp, provideraccounts.CheckResult)
// so operators can verify the whitelisted egress. Like HealthChecker it
// uses the stored account only.
type EgressIPReporter interface {
	EgressIP(ctx context.Context) (string, error)
}

// AccountSummary is upstream account state fetched in one provider call.
type AccountSummary struct {
	Balance  money.Rial
	Lines    []ProviderLine
	EgressIP string // "" when the provider does not report it
}

// AccountSummarizer is an optional single-call alternative to
// AccountInspector + EgressIPReporter (PishgamRayan
// GetIpCreditPrivateNumberPhonebook). Callers prefer it when implemented
// and fall back to the separate interfaces otherwise.
type AccountSummarizer interface {
	Summary(ctx context.Context) (AccountSummary, error)
}

// ---- Voice (PishgamRayan today; optional for other adapters)

// VoiceGender for TTS. Adapters map to provider enums.
type VoiceGender uint8

const (
	VoiceMale VoiceGender = iota + 1
	VoiceFemale
)

// TTSRequest sends a text-to-speech call to many recipients. Recipients
// may be mobiles or landlines (see Recipient.MSISDN).
type TTSRequest struct {
	Title            string
	Sender           string
	Text             string
	Gender           VoiceGender
	Recipients       []Recipient
	MaxTries         int
	MinutesBetween   int
	SendAt           time.Time // zero = as soon as the provider allows
	ProviderGroupRef string
}

// VoiceFileRequest plays an approved uploaded file. Recipients may be
// mobiles or landlines (see Recipient.MSISDN).
type VoiceFileRequest struct {
	Sender         string
	FileRef        string
	Recipients     []Recipient
	MaxTries       int
	MinutesBetween int
	SendAt         time.Time
}

// VoiceOTPRequest calls one number and reads a code.
type VoiceOTPRequest struct {
	MessageID string
	Sender    string
	// MSISDN is a canonical mobile or canonical landline (see
	// Recipient.MSISDN and msisdn.NormalizeDestination).
	MSISDN string
	Code   string // 4–8 digits; empty = provider generates
}

// VoiceOTPResult carries the code actually read out.
type VoiceOTPResult struct {
	BatchRef string
	// QuickSendRef is the provider's secondary id (PishgamRayan
	// quickSendId), stored for audit and support tickets.
	QuickSendRef string
	Code         string
	RawCode      string
}

// VoiceUpload is an audio file to register upstream.
type VoiceUpload struct {
	Sender           string
	Title            string
	Audio            []byte
	Persist          bool
	ProviderGroupRef string
}

// VoiceApproval is the moderation state of an uploaded file.
type VoiceApproval uint8

const (
	VoicePending VoiceApproval = iota
	VoiceApproved
	VoiceRejected
	VoicePendingPhone // PishgamRayan: awaiting phone confirmation
)

// VoiceProvider is implemented by adapters supporting voice.
//
// SendTTS and SendVoiceFile follow Submit's result rules: one
// RecipientResult per recipient, in request order, or a whole-call *Error.
// A provider that answers with a batch id only (PishgamRayan) yields
// OutcomeAccepted with an empty ProviderRef for every recipient; such
// BatchRefs are polled through DLRPuller only when Capabilities.VoiceDLR.
type VoiceProvider interface {
	SendTTS(ctx context.Context, r TTSRequest) (SubmitResult, error)
	SendVoiceFile(ctx context.Context, r VoiceFileRequest) (SubmitResult, error)
	SendVoiceOTP(ctx context.Context, r VoiceOTPRequest) (VoiceOTPResult, error)
	UploadVoice(ctx context.Context, u VoiceUpload) (fileRef string, err error)
	VoiceFileStatus(ctx context.Context, sender, fileRef string) (VoiceApproval, error)
}

// VoiceGroup is a provider-side group of voice messages. Its Ref is what
// TTSRequest.ProviderGroupRef and VoiceUpload.ProviderGroupRef carry.
type VoiceGroup struct {
	// Ref is the provider's id of the group (PishgamRayan
	// voiceMessageGroupId, in decimal), opaque to the core.
	Ref   string
	Title string
}

// VoiceGroupManager is implemented by voice adapters whose provider files
// voice messages into named groups (PishgamRayan CreateVoiceMessageGroup /
// GetVoiceMessageGroups), so the voice module can create the group a
// campaign is filed under and list the existing ones without importing a
// concrete adapter. Errors are classified *Error values like every other
// provider call.
type VoiceGroupManager interface {
	// CreateVoiceGroup creates a group named title (non-empty) and returns
	// its Ref. Creating a title that already exists is a ClassPermanent
	// error at PishgamRayan (status code 61).
	CreateVoiceGroup(ctx context.Context, title string) (ref string, err error)
	// VoiceGroups lists the account's groups; an empty slice when there
	// are none.
	VoiceGroups(ctx context.Context) ([]VoiceGroup, error)
}
