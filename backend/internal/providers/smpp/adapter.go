package smpp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/linxGnu/gosmpp/data"
	"github.com/linxGnu/gosmpp/pdu"

	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/smsparts"
	"tekmapayamak/internal/providers"
)

// Options tune the adapter; zero fields take the defaults below.
type Options struct {
	// ResponseTimeout bounds the wait for submit_sm_resp / enquire_link_resp
	// once a PDU is written (default 10s). A submit_sm without a response
	// in time makes its recipient AMBIGUOUS.
	ResponseTimeout time.Duration
	// WriteTimeout bounds one PDU write (default 10s).
	WriteTimeout time.Duration
	// ConnectTimeout bounds TCP connect + bind (default 10s).
	ConnectTimeout time.Duration
	// BindWait is how long Submit waits for a transmit-capable bind before
	// handing the call back with CodeNotBound (default 5s).
	BindWait time.Duration
	// RebindMin / RebindMax bound the rebind backoff (default 1s / 60s);
	// each wait is jittered to [d/2, d].
	RebindMin, RebindMax time.Duration
	// StableAfter: a bind that lived this long resets the backoff
	// (default 30s).
	StableAfter time.Duration
	// UnbindTimeout bounds the wait for unbind_resp on close (default 2s).
	UnbindTimeout time.Duration
	// DeliverConcurrency caps concurrently handled deliver_sm per adapter;
	// above it a deliver_sm is answered ESME_RX_T_APPN so the SMSC
	// redelivers it later (default 512).
	DeliverConcurrency int
	// ReceiptWait bounds how long a receipt waits for its submit mapping
	// to be persisted (default 30s).
	ReceiptWait time.Duration
	// UnmatchedGrace is the extra wait before a receipt whose segment is
	// unknown is acknowledged and dropped (default 2s): with tx_rx binds
	// the receipt may overtake the submit_sm_resp on another connection.
	UnmatchedGrace time.Duration
	// EnquireLink overrides the config's enquireLinkSeconds (tests only).
	EnquireLink time.Duration
	// MaxCallParts caps Capabilities.MaxTotalParts (default 5000).
	MaxCallParts int
	// ContinuationBudget bounds sending one later segment of a message
	// whose first segment already left (limiter, bind wait, response;
	// default 30s, below WORKER_SOFT_STOP_TIMEOUT).
	ContinuationBudget time.Duration
}

func (o Options) withDefaults() Options {
	def := func(d *time.Duration, v time.Duration) {
		if *d <= 0 {
			*d = v
		}
	}
	def(&o.ResponseTimeout, 10*time.Second)
	def(&o.WriteTimeout, 10*time.Second)
	def(&o.ConnectTimeout, 10*time.Second)
	def(&o.BindWait, 5*time.Second)
	def(&o.RebindMin, time.Second)
	def(&o.RebindMax, time.Minute)
	def(&o.StableAfter, 30*time.Second)
	def(&o.UnbindTimeout, 2*time.Second)
	def(&o.ReceiptWait, 30*time.Second)
	def(&o.UnmatchedGrace, 2*time.Second)
	def(&o.ContinuationBudget, 30*time.Second)
	if o.DeliverConcurrency <= 0 {
		o.DeliverConcurrency = 512
	}
	if o.MaxCallParts <= 0 {
		o.MaxCallParts = 5000
	}
	return o
}

// Adapter is the SMPP adapter of one provider account. It implements
// providers.SMSProvider, providers.HealthChecker and providers.Closer. It
// owns the account's binds (opened in the background by New, released by
// Close), the account's submit rate and the DLR/MO handling of its
// deliver_sm traffic.
type Adapter struct {
	accountID string
	name      string
	cfg       Config
	secret    string
	opts      Options
	log       *slog.Logger
	clock     clock.Clock
	sink      providers.EventSink
	store     Store
	builder   builder
	rate      *rateControl
	ref       atomic.Uint32
	onClose   func(*Adapter)

	binds  []*bind
	ctx    context.Context // adapter lifetime; cancelled by Close
	cancel context.CancelFunc
	loops  sync.WaitGroup

	changedMu sync.Mutex
	changed   chan struct{} // closed and replaced on every bind state change
	rr        atomic.Uint32

	callsMu  sync.Mutex
	calls    int           // Submit calls in progress
	idle     chan struct{} // closed when calls drops to 0 while closing
	closing  bool
	closeErr error
	closed   chan struct{}

	persistMu sync.Mutex
	persisted map[string]chan struct{} // SMSC id → closed once its mapping is stored

	deliverSem chan struct{}
	msgLocks   [64]sync.Mutex // see lockMessage
	metrics    adapterMetrics
}

// adapterMetrics are account-level counters (bind-level ones are in
// bindStats).
type adapterMetrics struct {
	Calls            atomic.Int64
	RecipientsOK     atomic.Int64
	RecipientsRetry  atomic.Int64
	RecipientsReject atomic.Int64
	RecipientsAmbig  atomic.Int64
	ReceiptsApplied  atomic.Int64
	ReceiptsUnknown  atomic.Int64 // unknown stat values
	ReceiptsNoMatch  atomic.Int64 // acknowledged and dropped: no segment mapping
	StatusReported   atomic.Int64 // StatusUpdates the sink accepted
	InboundReported  atomic.Int64 // InboundMessages the sink accepted
	SinkErrors       atomic.Int64
	StoreErrors      atomic.Int64
	DeliverBusy      atomic.Int64 // deliver_sm refused for lack of handler capacity
}

// New builds the adapter for acc and starts its binds in the background.
// It never blocks on the network.
func New(acc providers.Account, cfg Config, deps providers.FactoryDeps, store Store, opts Options) (*Adapter, error) {
	if deps.Sink == nil {
		return nil, errors.New("smpp: FactoryDeps.Sink is nil (push DLR/MO need a sink)")
	}
	if store == nil {
		return nil, errors.New("smpp: nil store")
	}
	log := deps.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	clk := deps.Clock
	if clk == nil {
		clk = clock.System{}
	}
	opts = opts.withDefaults()
	ctx, cancel := context.WithCancel(context.Background())
	a := &Adapter{
		accountID:  acc.ID,
		name:       acc.Name,
		cfg:        cfg,
		secret:     acc.Secret,
		opts:       opts,
		log:        log.With("provider", "smpp", "account", acc.ID),
		clock:      clk,
		sink:       deps.Sink,
		store:      store,
		rate:       newRateControl(cfg.TPS),
		ctx:        ctx,
		cancel:     cancel,
		changed:    make(chan struct{}),
		closed:     make(chan struct{}),
		persisted:  map[string]chan struct{}{},
		deliverSem: make(chan struct{}, opts.DeliverConcurrency),
	}
	a.builder = builder{cfg: cfg, nextRef: func() uint16 { return uint16(a.ref.Add(1)) }}
	for i := range cfg.Binds {
		if cfg.BindType == BindTxRx {
			a.binds = append(a.binds, &bind{a: a, index: i, role: roleTX}, &bind{a: a, index: i, role: roleRX})
		} else {
			a.binds = append(a.binds, &bind{a: a, index: i, role: roleTRX})
		}
	}
	for _, b := range a.binds {
		b.state, b.since = StateConnecting, clk.Now()
		a.loops.Add(1)
		go func() {
			defer a.loops.Done()
			b.run(ctx)
		}()
	}
	return a, nil
}

// Kind implements providers.Adapter.
func (a *Adapter) Kind() providers.Kind { return providers.KindSMPP }

// AccountID returns the provider account id.
func (a *Adapter) AccountID() string { return a.accountID }

// Capabilities implements providers.SMSProvider. A call is sized to about
// five seconds of the configured TPS (at least one maximal message), so the
// account's few concurrent submit jobs each finish well inside the soft
// stop; a cancelled call hands its unsent recipients back anyway.
func (a *Adapter) Capabilities() providers.Capabilities {
	parts := min(max(smsparts.MaxParts, a.cfg.TPS*5), a.opts.MaxCallParts)
	return providers.Capabilities{
		Broadcast:            true,
		P2P:                  true,
		Inbound:              true,
		PushDLR:              true,
		MaxRecipientsPerCall: min(parts, 1000),
		MaxTotalParts:        parts,
	}
}

func (a *Adapter) timeouts() sessionTimeouts {
	el := time.Duration(a.cfg.EnquireLinkSeconds) * time.Second
	if a.opts.EnquireLink > 0 {
		el = a.opts.EnquireLink
	}
	return sessionTimeouts{response: a.opts.ResponseTimeout, write: a.opts.WriteTimeout, enquireLink: el}
}

// bindChanged wakes callers waiting for a bind.
func (a *Adapter) bindChanged() {
	a.changedMu.Lock()
	close(a.changed)
	a.changed = make(chan struct{})
	a.changedMu.Unlock()
}

func (a *Adapter) changedCh() <-chan struct{} {
	a.changedMu.Lock()
	defer a.changedMu.Unlock()
	return a.changed
}

// pick returns the bound transmit-capable session with the most free
// window slots (round robin among equals), or nil.
func (a *Adapter) pick() *session {
	n := len(a.binds)
	start := int(a.rr.Add(1))
	var best *session
	bestUsed := 0
	for i := range n {
		b := a.binds[(start+i)%n]
		if !b.role.canTransmit() {
			continue
		}
		s := b.current()
		if s == nil || s.isClosed() {
			continue
		}
		if used := s.inFlight(); best == nil || used < bestUsed {
			best, bestUsed = s, used
		}
	}
	return best
}

// waitSession returns a usable session, waiting up to BindWait (and ctx)
// for one to come up.
func (a *Adapter) waitSession(ctx context.Context) (*session, error) {
	var timer *time.Timer
	for {
		if s := a.pick(); s != nil {
			return s, nil
		}
		if timer == nil {
			timer = time.NewTimer(a.opts.BindWait)
			defer timer.Stop()
		}
		ch := a.changedCh()
		if s := a.pick(); s != nil {
			return s, nil
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
			return nil, errNotBound
		case <-a.ctx.Done():
			return nil, errAdapterClosed
		}
	}
}

var (
	errNotBound      = errors.New("smpp: no bind available")
	errAdapterClosed = errors.New("smpp: adapter closed")
	errPaused        = errors.New("smpp: throttle pause")
)

// notBoundError classifies "nothing could be sent because no bind is up":
// ClassAccountBlocked when the SMSC refused our credentials, else
// ClassTransient (the bind is reconnecting).
func (a *Adapter) notBoundError() *providers.Error {
	auth, last := false, ""
	for _, b := range a.binds {
		if !b.role.canTransmit() {
			continue
		}
		b.mu.Lock()
		if b.authFail {
			auth = true
		}
		if b.lastErr != "" {
			last = b.lastErr
		}
		b.mu.Unlock()
	}
	if auth {
		return &providers.Error{Class: providers.ClassAccountBlocked, Scope: providers.ScopeAccount,
			Code: CodeBindFailed, Message: "smsc refused the bind credentials: " + last}
	}
	return &providers.Error{Class: providers.ClassTransient, Scope: providers.ScopeAccount,
		Code: CodeNotBound, Message: "no smpp bind is up", RetryAfter: 5 * time.Second}
}

func closedError() *providers.Error {
	return &providers.Error{Class: providers.ClassTransient, Scope: providers.ScopeAccount,
		Code: CodeClosed, Message: "smpp adapter closed", RetryAfter: time.Second}
}

// beginCall registers a Submit in progress; false once Close started.
func (a *Adapter) beginCall() bool {
	a.callsMu.Lock()
	defer a.callsMu.Unlock()
	if a.closing {
		return false
	}
	a.calls++
	return true
}

func (a *Adapter) endCall() {
	a.callsMu.Lock()
	defer a.callsMu.Unlock()
	a.calls--
	if a.calls == 0 && a.idle != nil {
		close(a.idle)
		a.idle = nil
	}
}

// Submit implements providers.SMSProvider. Each recipient's segments go
// out in order on one of the account's binds (pipelined across recipients
// up to each bind's window, at the account's TPS); the result has one
// RecipientResult per recipient, folded from its segments as
// providers.RecipientResult documents. Whole-call errors are returned only
// when nothing was sent (Validate, closed adapter, no bind, throttle
// pause, cancelled before the first PDU).
func (a *Adapter) Submit(ctx context.Context, req providers.SubmitRequest) (providers.SubmitResult, error) {
	if err := req.Validate(a.Capabilities()); err != nil {
		return providers.SubmitResult{}, err
	}
	if !a.beginCall() {
		return providers.SubmitResult{}, closedError()
	}
	defer a.endCall()
	a.metrics.Calls.Add(1)

	plans := make([]segmentPlan, len(req.Recipients))
	for i, rc := range req.Recipients {
		body := req.Body
		if req.Kind == providers.SubmitP2P {
			body = rc.Body
		}
		p, err := a.builder.plan(req.Sender, rc.MSISDN, body, req.ValidityPeriod)
		if err != nil {
			return providers.SubmitResult{}, &providers.Error{Class: providers.ClassPermanent, Scope: providers.ScopeRequest,
				Code: CodeEncoding, Message: err.Error()}
		}
		plans[i] = p
	}
	if d := a.rate.paused(a.clock.Now()); d > 0 {
		return providers.SubmitResult{}, throttledError(d)
	}
	if _, err := a.waitSession(ctx); err != nil {
		switch {
		case errors.Is(err, errAdapterClosed):
			return providers.SubmitResult{}, closedError()
		case ctx.Err() != nil:
			return providers.SubmitResult{}, &providers.Error{Class: providers.ClassTransient, Scope: providers.ScopeAccount,
				Code: CodeCancelled, Message: "cancelled before sending", Err: ctx.Err()}
		}
		return providers.SubmitResult{}, a.notBoundError()
	}

	results := make([]recipientOutcome, len(req.Recipients))
	var wg sync.WaitGroup
	for i := range req.Recipients {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = a.sendRecipient(ctx, plans[i])
		}()
	}
	wg.Wait()

	// Persist the segment mapping of everything the SMSC accepted (even in
	// part) before reporting, so receipts can be matched.
	now := a.clock.Now()
	var toStore []SubmittedMessage
	var smscIDs []string
	for i, r := range results {
		if r.firstID == "" {
			continue
		}
		reported := providers.StatusSubmitted
		if r.outcome == providers.OutcomeAmbiguous {
			reported = providers.StatusAmbiguous
		}
		toStore = append(toStore, SubmittedMessage{
			MessageID: req.Recipients[i].MessageID, ProviderRef: r.firstID, MSISDN: req.Recipients[i].MSISDN,
			Reported: reported, SubmittedAt: now, Segments: r.segments,
		})
		for _, s := range r.segments {
			if s.SMSCID != "" {
				smscIDs = append(smscIDs, s.SMSCID)
			}
		}
	}
	if len(toStore) > 0 {
		a.persist(toStore, smscIDs)
	}

	out := providers.SubmitResult{Results: make([]providers.RecipientResult, len(results))}
	for i, r := range results {
		rr := providers.RecipientResult{MessageID: req.Recipients[i].MessageID, Outcome: r.outcome, ProviderRef: r.firstID, Err: r.err}
		switch r.outcome {
		case providers.OutcomeAccepted:
			rr.Status = providers.StatusSubmitted
			a.metrics.RecipientsOK.Add(1)
		case providers.OutcomeRejected:
			rr.Status = r.err.FinalStatus()
			a.metrics.RecipientsReject.Add(1)
		case providers.OutcomeAmbiguous:
			rr.Status = providers.StatusAmbiguous
			a.metrics.RecipientsAmbig.Add(1)
		case providers.OutcomeRetry:
			a.metrics.RecipientsRetry.Add(1)
		}
		out.Results[i] = rr
	}
	return out, nil
}

func throttledError(d time.Duration) *providers.Error {
	return &providers.Error{Class: providers.ClassRateLimited, Scope: providers.ScopeAccount,
		Code: CodeThrottled, Message: "smsc throttling; backing off", RetryAfter: d}
}

// recipientOutcome is one recipient's folded result.
type recipientOutcome struct {
	outcome  providers.Outcome
	err      *providers.Error
	firstID  string          // first acknowledged segment's SMSC id
	segments []SegmentRecord // every planned segment once any was accepted
}

// maxSegmentRetries bounds resends of a throttled segment after earlier
// segments of the same message went out.
const maxSegmentRetries = 3

// sendRecipient sends one recipient's segments in order and folds their
// outcomes (providers.RecipientResult rules):
//   - the first segment refused or not sent → that segment's outcome
//     (OutcomeRejected / OutcomeRetry), nothing else is sent;
//   - every segment accepted → OutcomeAccepted;
//   - a later segment refused or unanswered, or any segment unanswered →
//     OutcomeAmbiguous (parts may reach the handset). A throttled later
//     segment is first resent (up to maxSegmentRetries) so a message is
//     rarely left half-sent.
//
// ctx stops new messages only: once the first segment left, the rest of
// the message is sent under a detached context (bounded per segment).
func (a *Adapter) sendRecipient(ctx context.Context, p segmentPlan) recipientOutcome {
	n := len(p.PDUs)
	segs := make([]SegmentRecord, n)
	for i := range segs {
		segs[i] = SegmentRecord{Seq: i + 1, Status: providers.StatusFailed}
	}
	var out recipientOutcome
	ambiguous := func(code, msg string, cause error) recipientOutcome {
		out.outcome = providers.OutcomeAmbiguous
		out.err = &providers.Error{Class: providers.ClassAmbiguous, Scope: providers.ScopeAccount, Code: code, Message: msg, Err: cause}
		out.segments = segs
		return out
	}
	for k, sm := range p.PDUs {
		sctx := ctx
		var cancel context.CancelFunc = func() {}
		if k > 0 {
			sctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), a.opts.ContinuationBudget)
		} else {
			if d := a.rate.paused(a.clock.Now()); d > 0 {
				out.outcome, out.err = providers.OutcomeRetry, throttledError(d)
				return out
			}
		}
		res := a.sendSegment(sctx, sm, k == 0)
		for retry := 0; k > 0 && res.throttled && retry < maxSegmentRetries; retry++ {
			if !sleepCtx(sctx, a.rate.paused(a.clock.Now())) {
				break
			}
			res = a.sendSegment(sctx, sm, false)
		}
		cancel()
		switch {
		case res.ok:
			segs[k] = SegmentRecord{Seq: k + 1, SMSCID: res.id, Status: providers.StatusSubmitted}
			if out.firstID == "" && res.id != "" {
				out.firstID = res.id
			}
		case k == 0 && !res.sent:
			// Nothing of this message left: safe to retry.
			out.outcome, out.err = providers.OutcomeRetry, res.notSentErr(a)
			return out
		case k == 0 && res.refused:
			out.outcome, out.err = classifySubmitStatus(res.status, a.rate.paused(a.clock.Now()))
			return out
		case k == 0:
			// Sent, no response: the message may or may not exist upstream.
			segs[0].Status = providers.StatusAmbiguous
			return ambiguous(CodeNoResponse, "no submit_sm_resp", res.err)
		case res.refused:
			segs[k].Status, segs[k].RawCode = providers.StatusUndelivered, statusCode(res.status)
			markUnsent(segs, k+1)
			return ambiguous(CodePartial, fmt.Sprintf("segment %d/%d refused: %s", k+1, n, res.status), nil)
		case !res.sent:
			markUnsent(segs, k)
			return ambiguous(CodePartial, fmt.Sprintf("segment %d/%d not sent", k+1, n), res.err)
		default:
			segs[k].Status = providers.StatusAmbiguous
			markUnsent(segs, k+1)
			return ambiguous(CodeNoResponse, fmt.Sprintf("segment %d/%d without submit_sm_resp", k+1, n), res.err)
		}
	}
	out.outcome = providers.OutcomeAccepted
	out.segments = segs
	return out
}

// markUnsent records segments from k on as never sent: the message cannot
// arrive whole (UNDELIVERED in the aggregate).
func markUnsent(segs []SegmentRecord, k int) {
	for i := k; i < len(segs); i++ {
		segs[i].Status = providers.StatusUndelivered
	}
}

// segmentResult is the fate of one submit_sm.
type segmentResult struct {
	ok        bool
	id        string
	sent      bool // the PDU may have reached the SMSC
	refused   bool // submit_sm_resp with an error status
	throttled bool
	status    data.CommandStatusType
	err       error
}

func (r segmentResult) notSentErr(a *Adapter) *providers.Error {
	switch {
	case errors.Is(r.err, errAdapterClosed):
		return closedError()
	case errors.Is(r.err, errPaused):
		return throttledError(max(a.rate.paused(a.clock.Now()), time.Second))
	case errors.Is(r.err, errNotBound):
		return a.notBoundError()
	case errors.Is(r.err, context.Canceled), errors.Is(r.err, context.DeadlineExceeded):
		return &providers.Error{Class: providers.ClassTransient, Scope: providers.ScopeAccount,
			Code: CodeCancelled, Message: "cancelled before sending", Err: r.err}
	}
	return &providers.Error{Class: providers.ClassTransient, Scope: providers.ScopeAccount,
		Code: CodeNotBound, Message: "submit_sm not sent", Err: r.err, RetryAfter: time.Second}
}

// sendSegment waits for the rate limiter and a bind, sends sm and waits for
// its response. first marks the first segment of a message: it is not sent
// when a throttle pause started while it waited for the limiter. A segment
// whose bind closed before the PDU was written is retried on another bind.
func (a *Adapter) sendSegment(ctx context.Context, sm *pdu.SubmitSM, first bool) segmentResult {
	if first {
		if err := a.rate.waitUnlessPaused(ctx, a.clock.Now()); err != nil {
			return segmentResult{err: err}
		}
	} else if err := a.rate.wait(ctx); err != nil {
		return segmentResult{err: err}
	}
	for attempt := 0; ; attempt++ {
		s, err := a.waitSession(ctx)
		if err != nil {
			return segmentResult{err: err}
		}
		f, sent, err := s.request(ctx, sm, true)
		if err != nil {
			if !sent && errors.Is(err, errSessionClosed) && attempt < 3 {
				continue // that bind dropped before the PDU left; try another
			}
			if sent {
				s.stats.Submitted.Add(1)
				s.stats.NoResponse.Add(1)
			}
			return segmentResult{sent: sent, err: err}
		}
		s.stats.Submitted.Add(1)
		st := f.Header.CommandStatus
		if st == data.ESME_ROK {
			// An SMSC that accepts without a message_id gets an empty
			// ProviderRef: its receipts cannot be matched.
			id := ""
			if r, ok := f.P.(*pdu.SubmitSMResp); ok {
				id = strings.TrimSpace(r.MessageID)
			}
			s.stats.Accepted.Add(1)
			a.rate.accepted(a.clock.Now())
			return segmentResult{ok: true, id: id, sent: true}
		}
		s.stats.Refused.Add(1)
		res := segmentResult{sent: true, refused: true, status: st}
		if isThrottle(st) {
			s.stats.Throttled.Add(1)
			res.throttled = true
			a.rate.throttled(a.clock.Now())
		}
		return res
	}
}

// persist stores the submit mapping (retrying briefly) and then releases
// receipts waiting for these SMSC ids.
func (a *Adapter) persist(msgs []SubmittedMessage, smscIDs []string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(a.ctx), 15*time.Second)
	defer cancel()
	var err error
	for attempt := range 5 {
		if err = a.store.RecordSubmits(ctx, a.accountID, msgs); err == nil {
			break
		}
		a.metrics.StoreErrors.Add(1)
		if !sleepCtx(ctx, time.Duration(attempt+1)*200*time.Millisecond) {
			break
		}
	}
	if err != nil {
		// The messages were accepted upstream; their receipts will not
		// match and are dropped. The core still records them as sent.
		a.log.Error("smpp: persisting submit mapping failed; receipts for these messages will be lost",
			"messages", len(msgs), "err", err)
	}
	a.persistMu.Lock()
	for _, id := range smscIDs {
		if ch, ok := a.persisted[id]; ok {
			close(ch)
			delete(a.persisted, id)
		}
	}
	a.persistMu.Unlock()
}

// onSubmitResp registers an accepted SMSC id as "mapping not stored yet"
// before any later deliver_sm of the same bind is handled.
func (a *Adapter) onSubmitResp(f frame) {
	if f.Header.CommandStatus != data.ESME_ROK {
		return
	}
	r, ok := f.P.(*pdu.SubmitSMResp)
	if !ok || r.MessageID == "" {
		return
	}
	a.persistMu.Lock()
	if _, ok := a.persisted[r.MessageID]; !ok {
		a.persisted[r.MessageID] = make(chan struct{})
	}
	a.persistMu.Unlock()
}

// waitPersisted waits until no candidate id is pending persistence; it
// reports whether one was pending.
func (a *Adapter) waitPersisted(ctx context.Context, ids []string) bool {
	a.persistMu.Lock()
	var ch chan struct{}
	for _, id := range ids {
		if c, ok := a.persisted[strings.TrimSpace(id)]; ok {
			ch = c
			break
		}
	}
	a.persistMu.Unlock()
	if ch == nil {
		return false
	}
	t := time.NewTimer(a.opts.ReceiptWait)
	defer t.Stop()
	select {
	case <-ch:
	case <-t.C:
	case <-ctx.Done():
	}
	return true
}

// Health implements providers.HealthChecker from the live bind state: nil
// while some transmit-capable bind is bound. It opens no connection.
func (a *Adapter) Health(context.Context) error {
	if a.pick() != nil {
		return nil
	}
	return a.notBoundError()
}

// Rebind drops every bind and reconnects at once (admin action).
func (a *Adapter) Rebind() {
	for _, b := range a.binds {
		b.rebind()
	}
}

// Close implements providers.Closer: it stops new submits (they fail with
// CodeClosed), waits — bounded by half of ctx's remaining time — for
// Submit calls in flight to finish, then unbinds every bind and waits for
// the bind loops. Safe to call more than once.
func (a *Adapter) Close(ctx context.Context) error {
	a.callsMu.Lock()
	if a.closing {
		a.callsMu.Unlock()
		select {
		case <-a.closed:
			return a.closeErr
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	a.closing = true
	var idle chan struct{}
	if a.calls > 0 {
		idle = make(chan struct{})
		a.idle = idle
	}
	a.callsMu.Unlock()

	if idle != nil {
		wait := 5 * time.Second
		if dl, ok := ctx.Deadline(); ok {
			wait = time.Until(dl) / 2
		}
		select {
		case <-idle:
		case <-time.After(wait):
			a.log.Warn("smpp: closing with submits in flight")
		case <-ctx.Done():
		}
	}
	a.cancel()
	a.rate.close()
	done := make(chan struct{})
	go func() {
		a.loops.Wait()
		close(done)
	}()
	var err error
	select {
	case <-done:
	case <-ctx.Done():
		err = fmt.Errorf("smpp: close %s: %w", a.accountID, ctx.Err())
	}
	a.persistMu.Lock()
	for id, ch := range a.persisted {
		close(ch)
		delete(a.persisted, id)
	}
	a.persistMu.Unlock()
	a.closeErr = err
	close(a.closed)
	if a.onClose != nil {
		a.onClose(a)
	}
	return err
}

// Statuses snapshots the account's binds for persistence and the status
// endpoint.
func (a *Adapter) Statuses(instance string, now time.Time) []BindStatus {
	out := make([]BindStatus, 0, len(a.binds))
	for _, b := range a.binds {
		b.mu.Lock()
		st := BindStatus{
			AccountID: a.accountID, Index: b.index, Role: b.role.String(), Instance: instance,
			State: b.state, StateSince: b.since, LastError: b.lastErr, LastErrorAt: b.lastErrAt,
			SMSCSystem: b.smscID, WindowSize: a.cfg.WindowSize, UpdatedAt: now,
		}
		if b.cur != nil {
			st.InFlight = b.cur.inFlight()
		}
		b.mu.Unlock()
		if !b.role.canTransmit() {
			st.WindowSize = 0
		}
		st.Submitted = b.stats.Submitted.Load()
		st.Accepted = b.stats.Accepted.Load()
		st.Refused = b.stats.Refused.Load()
		st.Throttled = b.stats.Throttled.Load()
		st.NoResponse = b.stats.NoResponse.Load()
		st.Receipts = b.stats.Receipts.Load()
		st.MO = b.stats.MO.Load()
		st.Binds = b.stats.Binds.Load()
		st.BindErrors = b.stats.BindErrors.Load()
		out = append(out, st)
	}
	return out
}

// Compile-time checks.
var (
	_ providers.SMSProvider   = (*Adapter)(nil)
	_ providers.HealthChecker = (*Adapter)(nil)
	_ providers.Closer        = (*Adapter)(nil)
)
