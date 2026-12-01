// Package fake is a programmable in-memory provider for tests and local
// development. It implements providers.SMSProvider, DLRPuller,
// InboundPuller, AccountInspector and HealthChecker, and behaves like
// PishgamRayan by default (100 recipients and 100 total parts per call,
// unique MSISDNs, 100 MO messages per inbound page, no push DLR).
//
// Every method is safe for concurrent use: River workers may call Submit
// and PullDLR while a test scripts the fake through its setters.
//
// Scripting:
//   - per call: SetSubmitFunc;
//   - per recipient: Reject, ScriptRecipient, Drop (silent provider-side
//     removal reported only as a count, like PishgamRayan blackListCount);
//   - delivery: SetStatus, MarkNotFound, SetAutoDeliver;
//   - inbound: AddInbound, SetInboundPageSize;
//   - account: SetCapabilities, SetBalance, SetLines, SetHealthErr.
//
// Local dev can script the fake without code through the account's config
// JSON (see Config), e.g. {"kind":"fake","autoDeliver":true} to reach
// DELIVERED.
package fake

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/providers"
)

// Defaults mirroring PishgamRayan.
const (
	DefaultMaxRecipientsPerCall = 100
	DefaultMaxTotalParts        = 100
	DefaultInboundPageSize      = 100
	DefaultMaxDLRBatch          = 100
)

// SubmitFunc fully replaces the outcome of Submit (any result or error
// class). The request is still recorded in SubmittedRequests.
type SubmitFunc func(ctx context.Context, req providers.SubmitRequest) (providers.SubmitResult, error)

// script is a scripted per-recipient outcome.
type script struct {
	outcome providers.Outcome
	err     *providers.Error
}

// dlrState is what PullDLR knows about one (batch, msisdn).
type dlrState struct {
	update      providers.StatusUpdate
	submittedAt time.Time
}

// Provider is the fake adapter. The zero value is not usable; use New.
type Provider struct {
	mu        sync.Mutex
	accountID string
	clock     clock.Clock
	caps      providers.Capabilities

	submitFunc       SubmitFunc
	scripts          map[string]script   // msisdn → scripted outcome
	drops            map[string]struct{} // msisdn silently removed upstream
	autoDeliver      bool
	autoDeliverAfter time.Duration

	submitted []providers.SubmitRequest
	statuses  map[string]dlrState // key: batch|msisdn

	inbound         []providers.InboundMessage
	inboundPageSize int

	balance   money.Rial
	lines     []providers.ProviderLine
	healthErr error
}

// New returns a fake with PishgamRayan-like limits. A nil clock means the
// system clock.
func New(c clock.Clock) *Provider {
	if c == nil {
		c = clock.System{}
	}
	return &Provider{
		clock: c,
		caps: providers.Capabilities{
			Broadcast: true, P2P: true, Template: true, TemplateP2P: true,
			Inbound:              true,
			MaxRecipientsPerCall: DefaultMaxRecipientsPerCall,
			MaxTotalParts:        DefaultMaxTotalParts,
		},
		scripts:         map[string]script{},
		drops:           map[string]struct{}{},
		statuses:        map[string]dlrState{},
		inboundPageSize: DefaultInboundPageSize,
		balance:         1_000_000_000,
	}
}

// Config is the provider-account config of a fake account: the core.yaml
// ProviderConfigFake object, whose keys must match these json tags
// exactly. Like every Account.Config it carries the discriminator
// "kind": "fake" (any other kind is an error; it may be absent), and
// unknown keys are an error (typo protection). Every option is optional,
// and an absent one leaves the instance's current setting unchanged (so a
// test's setters survive a rebuild); a fresh instance starts at the
// defaults given below. Example:
//
//	{"kind":"fake","autoDeliver":true,"autoDeliverAfter":"10s",
//	 "reject":{"989121111111":"REJECTED_BLACKLIST"},"maxRecipientsPerCall":100}
type Config struct {
	// AutoDeliver (boolean, default false) makes PullDLR report DELIVERED
	// for every accepted, non-final recipient once AutoDeliverAfter has
	// passed since its submit.
	AutoDeliver *bool `json:"autoDeliver,omitempty"`
	// AutoDeliverAfter (string, a non-negative Go duration such as "10s" or
	// "1m30s"; default "0s" = at the first PullDLR) is the AutoDeliver
	// delay.
	AutoDeliverAfter string `json:"autoDeliverAfter,omitempty"`
	// Reject (object, default {}) maps a canonical mobile MSISDN
	// ("989XXXXXXXXX") to the final rejection status Submit reports for it
	// (OutcomeRejected): one of REJECTED_BLACKLIST, REJECTED_CONTENT,
	// REJECTED_SENDER, REJECTED_INVALID, FAILED_PROVIDER or FAILED. Entries
	// are added to the instance's scripts; absent numbers keep theirs.
	Reject map[string]providers.Status `json:"reject,omitempty"`
	// MaxRecipientsPerCall and MaxTotalParts (integers >= 0, default 100,
	// 0 = no limit) set Capabilities.MaxRecipientsPerCall and
	// MaxTotalParts, the batching limits Submit enforces.
	MaxRecipientsPerCall *int `json:"maxRecipientsPerCall,omitempty"`
	MaxTotalParts        *int `json:"maxTotalParts,omitempty"`
	// InboundPageSize (integer >= 0, default 100, 0 = no limit) is how many
	// messages one PullInbound returns before it reports Truncated.
	InboundPageSize *int `json:"inboundPageSize,omitempty"`
}

// ParseConfig decodes and validates a fake account config (see Config and
// providers.DecodeConfig). Empty input and JSON null mean "no options".
func ParseConfig(raw json.RawMessage) (Config, error) {
	var c Config
	if err := providers.DecodeConfig(raw, providers.KindFake, &c); err != nil {
		return Config{}, fmt.Errorf("fake: config: %w", err)
	}
	if c.AutoDeliverAfter != "" {
		d, err := time.ParseDuration(c.AutoDeliverAfter)
		if err != nil || d < 0 {
			return Config{}, fmt.Errorf("fake: config: autoDeliverAfter %q is not a non-negative duration", c.AutoDeliverAfter)
		}
	}
	for n, st := range c.Reject {
		if !msisdn.IsCanonical(n) {
			return Config{}, errors.New("fake: config: reject has a key that is not a canonical mobile MSISDN (989XXXXXXXXX)")
		}
		if !isRejection(st) {
			return Config{}, fmt.Errorf("fake: config: reject status %q is not a final rejection", st)
		}
	}
	for name, v := range map[string]*int{
		"maxRecipientsPerCall": c.MaxRecipientsPerCall, "maxTotalParts": c.MaxTotalParts, "inboundPageSize": c.InboundPageSize,
	} {
		if v != nil && *v < 0 {
			return Config{}, fmt.Errorf("fake: config: %s must be >= 0", name)
		}
	}
	return c, nil
}

// apply sets the options present in c.
func (p *Provider) apply(c Config) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if c.AutoDeliver != nil {
		p.autoDeliver = *c.AutoDeliver
	}
	if c.AutoDeliverAfter != "" {
		p.autoDeliverAfter, _ = time.ParseDuration(c.AutoDeliverAfter) // validated by ParseConfig
	}
	for n, st := range c.Reject {
		p.scripts[n] = rejectScript(st)
	}
	if c.MaxRecipientsPerCall != nil {
		p.caps.MaxRecipientsPerCall = *c.MaxRecipientsPerCall
	}
	if c.MaxTotalParts != nil {
		p.caps.MaxTotalParts = *c.MaxTotalParts
	}
	if c.InboundPageSize != nil {
		p.inboundPageSize = *c.InboundPageSize
	}
}

// Instances holds the fakes built by one Register call: one shared
// *Provider per account ID, so repeated builds (several Managers, a rebuild
// after a Version change) keep Submit/DLR/inbound state.
type Instances struct {
	mu sync.Mutex
	m  map[string]*Provider
}

// Get returns the fake built for accountID, if any. Tests use it to script
// the instance the code under test resolves through providers.Manager.
func (in *Instances) Get(accountID string) (*Provider, bool) {
	in.mu.Lock()
	defer in.mu.Unlock()
	p, ok := in.m[accountID]
	return p, ok
}

// Register adds KindFake (PlacementAnyProcess) to r and returns the set of
// instances its factory shares per account ID. Each build re-applies the
// account's Config (absent fields keep the current setting); an invalid
// config fails the build. Its ConfigCheck (providers.Registry.CheckConfig)
// is ParseConfig.
func Register(r *providers.Registry) *Instances {
	in := &Instances{m: map[string]*Provider{}}
	r.Register(providers.KindFake, providers.PlacementAnyProcess, in.build,
		providers.WithConfigCheck(func(raw json.RawMessage) error {
			_, err := ParseConfig(raw)
			return err
		}))
	return in
}

func (in *Instances) build(acc providers.Account, d providers.FactoryDeps) (providers.Adapter, error) {
	cfg, err := ParseConfig(acc.Config)
	if err != nil {
		return nil, err
	}
	in.mu.Lock()
	p := in.m[acc.ID]
	if p == nil {
		p = New(d.Clock)
		p.accountID = acc.ID
		in.m[acc.ID] = p
	}
	in.mu.Unlock()
	p.apply(cfg)
	return p, nil
}

// ---- scripting

// SetCapabilities overrides capabilities (e.g. to test chunking limits).
func (p *Provider) SetCapabilities(c providers.Capabilities) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.caps = c
}

// SetSubmitFunc makes f decide every Submit outcome (nil restores the
// default behaviour).
func (p *Provider) SetSubmitFunc(f SubmitFunc) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.submitFunc = f
}

// Reject makes Submit refuse msisdn for good with status st (a final
// rejection such as REJECTED_BLACKLIST).
func (p *Provider) Reject(msisdn string, st providers.Status) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.scripts[msisdn] = rejectScript(st)
}

// ScriptRecipient scripts the outcome Submit reports for msisdn:
// OutcomeRejected (Status = err.FinalStatus()), OutcomeRetry (not sent) or
// OutcomeAmbiguous (treated as possibly sent: DLR state is recorded). err
// must carry the class the outcome requires (see
// providers.RecipientResult.Validate); a nil err gets a default of the
// matching class. Any other outcome removes the script.
func (p *Provider) ScriptRecipient(msisdn string, o providers.Outcome, err *providers.Error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch o {
	case providers.OutcomeRejected:
		if err == nil {
			err = &providers.Error{Class: providers.ClassPermanent, Scope: providers.ScopeRecipient,
				Code: "fake.rejected", Status: providers.StatusRejectedInvalid}
		}
	case providers.OutcomeRetry:
		if err == nil {
			err = &providers.Error{Class: providers.ClassTransient, Scope: providers.ScopeRecipient, Code: "fake.retry"}
		}
	case providers.OutcomeAmbiguous:
		if err == nil {
			err = &providers.Error{Class: providers.ClassAmbiguous, Scope: providers.ScopeRecipient, Code: "fake.ambiguous"}
		}
	default:
		delete(p.scripts, msisdn)
		return
	}
	p.scripts[msisdn] = script{outcome: o, err: err}
}

// Drop makes the fake silently remove msisdn before sending, like a
// PishgamRayan blacklist hit: Submit only reports a count
// (SubmitResult.ProviderDropped) and marks every recipient of that call
// OutcomePendingDLR; a later PullDLR reports REJECTED_BLACKLIST for the
// dropped number. If every recipient of a call is dropped, Submit fails
// the whole call (PishgamRayan code 22) with Error.Status
// REJECTED_BLACKLIST.
func (p *Provider) Drop(msisdn string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.drops[msisdn] = struct{}{}
}

// SetAutoDeliver makes PullDLR report DELIVERED for every non-final
// recipient once after has passed since its submit (on = false stops it).
func (p *Provider) SetAutoDeliver(on bool, after time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.autoDeliver, p.autoDeliverAfter = on, after
}

// SetStatus changes the status PullDLR reports for batch+msisdn.
func (p *Provider) SetStatus(batch, msisdn string, st providers.Status) {
	p.mu.Lock()
	defer p.mu.Unlock()
	key := batch + "|" + msisdn
	s := p.statuses[key]
	s.update.BatchRef, s.update.MSISDN, s.update.Status, s.update.NotFound = batch, msisdn, st, false
	s.update.RawCode, s.update.OccurredAt = "fake."+string(st), p.clock.Now()
	p.statuses[key] = s
}

// MarkNotFound makes PullDLR answer "no such record" for batch+msisdn
// (PishgamRayan deliveryStatus 34): StatusUpdate.NotFound, empty Status.
func (p *Provider) MarkNotFound(batch, msisdn string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	key := batch + "|" + msisdn
	s := p.statuses[key]
	s.update = providers.StatusUpdate{BatchRef: batch, MSISDN: msisdn, NotFound: true,
		RawCode: "fake.not_found", OccurredAt: p.clock.Now()}
	p.statuses[key] = s
}

// SubmittedRequests returns a copy of every request Submit received, in
// order, including ones it refused.
func (p *Provider) SubmittedRequests() []providers.SubmitRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]providers.SubmitRequest, len(p.submitted))
	for i, r := range p.submitted {
		out[i] = cloneRequest(r)
	}
	return out
}

// AddInbound queues an MO message for PullInbound. An empty AccountID or
// ProviderRef is filled in (ProviderRef with the deterministic content hash
// a real adapter would use).
func (p *Provider) AddInbound(m providers.InboundMessage) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if m.AccountID == "" {
		m.AccountID = p.accountID
	}
	if m.ProviderRef == "" {
		m.ProviderRef = inboundRef(m)
	}
	p.inbound = append(p.inbound, m)
}

// SetInboundPageSize sets how many messages one PullInbound returns before
// it reports Truncated (0 = unlimited).
func (p *Provider) SetInboundPageSize(n int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.inboundPageSize = n
}

// SetBalance scripts AccountInspector.Balance.
func (p *Provider) SetBalance(b money.Rial) { p.mu.Lock(); p.balance = b; p.mu.Unlock() }

// SetLines scripts AccountInspector.Lines.
func (p *Provider) SetLines(l []providers.ProviderLine) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lines = slices.Clone(l)
}

// SetHealthErr scripts HealthChecker.Health.
func (p *Provider) SetHealthErr(err error) { p.mu.Lock(); p.healthErr = err; p.mu.Unlock() }

// ---- providers interfaces

// Kind implements providers.Adapter.
func (p *Provider) Kind() providers.Kind { return providers.KindFake }

// Capabilities implements providers.SMSProvider.
func (p *Provider) Capabilities() providers.Capabilities {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.caps
}

// Submit records the request, enforces the shared contract
// (SubmitRequest.Validate against the current capabilities: recipient and
// total-part limits, unique MSISDNs, …) and applies the per-recipient
// scripts. Unscripted recipients are accepted.
func (p *Provider) Submit(ctx context.Context, req providers.SubmitRequest) (providers.SubmitResult, error) {
	p.mu.Lock()
	p.submitted = append(p.submitted, cloneRequest(req))
	f, caps := p.submitFunc, p.caps
	p.mu.Unlock()

	if f != nil {
		return f(ctx, req)
	}
	if err := ctx.Err(); err != nil {
		// Checked before anything is "sent": not ambiguous.
		return providers.SubmitResult{}, &providers.Error{Class: providers.ClassTransient,
			Scope: providers.ScopeAccount, Code: "fake.context", Err: err}
	}
	if err := req.Validate(caps); err != nil {
		return providers.SubmitResult{}, err
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.clock.Now()
	batch := "fake-" + ids.NewString()

	dropped := 0
	for _, r := range req.Recipients {
		if _, ok := p.drops[r.MSISDN]; ok {
			dropped++
		}
	}
	if dropped == len(req.Recipients) {
		return providers.SubmitResult{}, &providers.Error{Class: providers.ClassPermanent,
			Scope: providers.ScopeRequest, Code: "fake.all_blacklisted",
			Message: "every recipient is blacklisted", Status: providers.StatusRejectedBlacklist}
	}

	res := providers.SubmitResult{BatchRef: batch, RawCode: "ok", ProviderDropped: dropped,
		Results: make([]providers.RecipientResult, 0, len(req.Recipients))}
	record := func(msisdn, messageID string, st providers.Status, raw string) {
		p.statuses[batch+"|"+msisdn] = dlrState{submittedAt: now, update: providers.StatusUpdate{
			MessageID: messageID, BatchRef: batch, MSISDN: msisdn, Status: st, RawCode: raw, OccurredAt: now}}
	}
	for _, r := range req.Recipients {
		rr := providers.RecipientResult{MessageID: r.MessageID}
		if _, isDrop := p.drops[r.MSISDN]; isDrop {
			// Removed upstream; only visible later through the DLR.
			record(r.MSISDN, r.MessageID, providers.StatusRejectedBlacklist, "fake.dropped")
			rr.Outcome, rr.Status = providers.OutcomePendingDLR, providers.StatusSubmitted
			res.Results = append(res.Results, rr)
			continue
		}
		if s, ok := p.scripts[r.MSISDN]; ok {
			rr.Outcome, rr.Err = s.outcome, s.err
			switch s.outcome {
			case providers.OutcomeRejected:
				rr.Status = s.err.FinalStatus()
			case providers.OutcomeAmbiguous:
				rr.Status = providers.StatusAmbiguous
				record(r.MSISDN, r.MessageID, providers.StatusSubmitted, "fake.ambiguous")
			}
			res.Results = append(res.Results, rr)
			continue
		}
		rr.Outcome, rr.Status = providers.OutcomeAccepted, providers.StatusSubmitted
		if dropped > 0 {
			// Like PishgamRayan: a count only, so nobody is certain.
			rr.Outcome = providers.OutcomePendingDLR
		}
		record(r.MSISDN, r.MessageID, providers.StatusSubmitted, "fake.submitted")
		res.Results = append(res.Results, rr)
	}
	return res, nil
}

// MaxDLRBatch implements providers.DLRPuller.
func (p *Provider) MaxDLRBatch() int { return DefaultMaxDLRBatch }

// PullDLR implements providers.DLRPuller. Queries for state the fake does
// not know (another process, a restart) are omitted, never answered with a
// final UNKNOWN. With auto-delivery on, non-final recipients become
// DELIVERED once the configured delay passed.
func (p *Provider) PullDLR(ctx context.Context, q []providers.DLRQuery) ([]providers.StatusUpdate, error) {
	if len(q) > DefaultMaxDLRBatch {
		return nil, &providers.Error{Class: providers.ClassPermanent, Scope: providers.ScopeRequest,
			Code: "fake.dlr_batch_too_large", Message: fmt.Sprintf("%d queries > %d", len(q), DefaultMaxDLRBatch)}
	}
	if err := ctx.Err(); err != nil {
		return nil, &providers.Error{Class: providers.ClassTransient, Scope: providers.ScopeAccount, Code: "fake.context", Err: err}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.clock.Now()
	out := make([]providers.StatusUpdate, 0, len(q))
	for _, x := range q {
		key := x.BatchRef + "|" + x.MSISDN
		s, ok := p.statuses[key]
		if !ok {
			continue
		}
		u := s.update
		if p.autoDeliver && !u.NotFound && !u.Status.IsFinal() && !now.Before(s.submittedAt.Add(p.autoDeliverAfter)) {
			u.Status, u.RawCode, u.OccurredAt = providers.StatusDelivered, "fake.delivered", now
			s.update = u
			p.statuses[key] = s
		}
		u.MessageID = x.MessageID
		out = append(out, u)
	}
	return out, nil
}

// PullInbound implements providers.InboundPuller: non-destructive (the same
// window always returns the same messages), oldest first, and Truncated
// when more than the page size match.
func (p *Provider) PullInbound(ctx context.Context, line string, from, to time.Time) (providers.InboundPage, error) {
	if err := ctx.Err(); err != nil {
		return providers.InboundPage{}, &providers.Error{Class: providers.ClassTransient, Scope: providers.ScopeAccount,
			Code: "fake.context", Err: err}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	var page providers.InboundPage
	for _, m := range p.inbound {
		if m.Line == line && !m.ReceivedAt.Before(from) && m.ReceivedAt.Before(to) {
			page.Messages = append(page.Messages, m)
		}
	}
	slices.SortStableFunc(page.Messages, func(a, b providers.InboundMessage) int { return a.ReceivedAt.Compare(b.ReceivedAt) })
	if n := p.inboundPageSize; n > 0 && len(page.Messages) > n {
		page.Messages, page.Truncated = page.Messages[:n], true
	}
	return page, nil
}

// Balance implements providers.AccountInspector.
func (p *Provider) Balance(context.Context) (money.Rial, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.balance, nil
}

// Lines implements providers.AccountInspector.
func (p *Provider) Lines(context.Context) ([]providers.ProviderLine, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.lines), nil
}

// Health implements providers.HealthChecker.
func (p *Provider) Health(context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.healthErr
}

// ---- helpers

func rejectScript(st providers.Status) script {
	return script{outcome: providers.OutcomeRejected, err: &providers.Error{Class: providers.ClassPermanent,
		Scope: providers.ScopeRecipient, Code: "fake.rejected", Status: st}}
}

func isRejection(st providers.Status) bool {
	return st.IsFinal() && st.IsRejection() && st != providers.StatusCanceled
}

// cloneRequest copies the slices of r so later mutation by the caller
// cannot race with readers of SubmittedRequests.
func cloneRequest(r providers.SubmitRequest) providers.SubmitRequest {
	r.Params = slices.Clone(r.Params)
	r.Recipients = slices.Clone(r.Recipients)
	for i := range r.Recipients {
		r.Recipients[i].Params = slices.Clone(r.Recipients[i].Params)
	}
	return r
}

// inboundRef is the deterministic dedupe key real adapters derive when the
// provider has no message id.
func inboundRef(m providers.InboundMessage) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00%d", m.Line, m.From, m.Text, m.ReceivedAt.UTC().UnixNano())
	return "fake-mo-" + hex.EncodeToString(h.Sum(nil)[:16])
}

// Compile-time interface checks.
var (
	_ providers.SMSProvider      = (*Provider)(nil)
	_ providers.DLRPuller        = (*Provider)(nil)
	_ providers.InboundPuller    = (*Provider)(nil)
	_ providers.AccountInspector = (*Provider)(nil)
	_ providers.HealthChecker    = (*Provider)(nil)
)
