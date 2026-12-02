package messaging

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/provideraccounts"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/routing"
	"tekmapayamak/internal/templates"
)

// SubmitWorker works SubmitArgs in the process where the account's adapter
// lives (each account's queue is declared only there).
type SubmitWorker struct {
	river.WorkerDefaults[SubmitArgs]
	S *Service
}

// Timeout allows several provider calls per job (each bounded by the
// provider HTTP timeout).
func (w *SubmitWorker) Timeout(*river.Job[SubmitArgs]) time.Duration { return 5 * time.Minute }

// Work implements river.Worker.
func (w *SubmitWorker) Work(ctx context.Context, job *river.Job[SubmitArgs]) error {
	return w.S.submit(ctx, job)
}

// readyStatuses are the statuses a submit job may claim.
var readyStatuses = []string{string(providers.StatusAccepted), string(providers.StatusDeferred), string(providers.StatusQueued)}

func isReady(s providers.Status) bool { return slices.Contains(readyStatuses, string(s)) }

// route is a usable account in this process.
type route struct {
	rec  provideraccounts.Record
	sms  providers.SMSProvider
	caps providers.Capabilities
	// pull: DLRs must be polled (DLRPuller and not PushDLR).
	pull bool
}

// resolveRoute loads the account fresh and gets its adapter. A non-nil
// *providers.Error means the account cannot carry these messages (fail
// over); a plain error means retry the job.
func (s *Service) resolveRoute(ctx context.Context, accID string) (*route, *providers.Error, error) {
	rec, err := s.Accounts.Get(ctx, s.DB, accID)
	if errors.Is(err, provideraccounts.ErrNotFound) {
		return nil, &providers.Error{Class: providers.ClassAccountBlocked, Scope: providers.ScopeAccount,
			Code: "messaging.account_missing", Message: "provider account not found"}, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("messaging: load account: %w", err)
	}
	if rec.Status != provideraccounts.StatusActive {
		return nil, &providers.Error{Class: providers.ClassAccountBlocked, Scope: providers.ScopeAccount,
			Code: "messaging.account_disabled", Message: "provider account disabled"}, nil
	}
	ad, err := s.Providers.Get(rec.Account)
	if errors.Is(err, providers.ErrWrongProcess) {
		return nil, nil, err // queue declared in the wrong process: retry until fixed
	}
	if err != nil {
		return nil, &providers.Error{Class: providers.ClassAccountBlocked, Scope: providers.ScopeAccount,
			Code: "messaging.adapter_unavailable", Message: "provider adapter cannot be built", Err: err}, nil
	}
	sms, ok := providers.AsSMS(ad)
	if !ok {
		return nil, &providers.Error{Class: providers.ClassPermanent, Scope: providers.ScopeCapability,
			Code: providers.CodeUnsupportedKind, Message: "account cannot send SMS"}, nil
	}
	caps := sms.Capabilities()
	_, puller := ad.(providers.DLRPuller)
	return &route{rec: rec, sms: sms, caps: caps, pull: puller && !caps.PushDLR}, nil, nil
}

// loadReady returns the job's messages that are still waiting on accID.
func (s *Service) loadReady(ctx context.Context, q db.Querier, ids []string, accID string) ([]*Message, error) {
	rows, err := q.Query(ctx, `SELECT `+messageCols+` FROM messages WHERE id = ANY($1::uuid[]) AND account_id = $2
		AND status = ANY($3) ORDER BY request_id, seq`, ids, accID, readyStatuses)
	if err != nil {
		return nil, fmt.Errorf("messaging: load messages: %w", err)
	}
	return scanMessages(rows)
}

func (s *Service) submit(ctx context.Context, job *river.Job[SubmitArgs]) error {
	accID := job.Args.AccountID
	msgs, err := s.loadReady(ctx, s.DB, job.Args.MessageIDs, accID)
	if err != nil || len(msgs) == 0 {
		return err
	}
	// Jobs are created per request; group defensively anyway.
	byReq := map[string][]*Message{}
	var order []string
	for _, m := range msgs {
		if _, ok := byReq[m.RequestID]; !ok {
			order = append(order, m.RequestID)
		}
		byReq[m.RequestID] = append(byReq[m.RequestID], m)
	}
	rt, routeErr, err := s.resolveRoute(ctx, accID)
	if err != nil {
		return err
	}
	for i, reqID := range order {
		req, err := getRequest(ctx, s.DB, reqID)
		if err != nil {
			return err
		}
		last := i == len(order)-1
		if routeErr != nil {
			// A deleted or disabled account is out of service, not unhealthy: no breaker.
			trip := routeErr.Code != "messaging.account_missing" && routeErr.Code != "messaging.account_disabled"
			if err := s.failBeforeSubmit(ctx, job, last, req, byReq[reqID], accID, routeErr, trip); err != nil {
				return err
			}
			continue
		}
		if err := s.submitRequest(ctx, job, last, rt, req, byReq[reqID]); err != nil {
			return err
		}
	}
	return nil
}

// failBeforeSubmit fails over messages that were never claimed (the account
// is unusable in this process).
func (s *Service) failBeforeSubmit(ctx context.Context, job *river.Job[SubmitArgs], complete bool, req *Request, msgs []*Message, accID string, pe *providers.Error, trip bool) error {
	s.Log.WarnContext(ctx, "account unusable; failing over", "account", accID, "code", pe.Code, "messages", len(msgs))
	var kind providers.SubmitKind
	if trip && s.Circuits != nil && pe.EffectiveScope() == providers.ScopeCapability {
		// The breaker key must name the shape this account would have been
		// sent (template or rendered text), as routing.Planner checks it.
		k, _, err := s.shape(ctx, req, accID)
		if err != nil {
			return err
		}
		kind = k
	}
	return db.WithTx(context.WithoutCancel(ctx), s.DB, func(tx pgx.Tx) error {
		u := s.newUOW(tx)
		locked, err := lockMessages(ctx, tx, idsOf(msgs))
		if err != nil {
			return err
		}
		var todo []*Message
		for _, m := range locked {
			if m.AccountID == accID && isReady(m.Status) {
				todo = append(todo, m)
			}
		}
		if trip && s.Circuits != nil {
			if k, ok := routing.KeyFor(pe.EffectiveScope(), accID, req.LineNumber, req.TemplateID, kind); ok {
				cooldown := routing.CooldownRoutePermanent
				if pe.Class == providers.ClassAccountBlocked {
					cooldown = routing.CooldownAccountBlocked
				}
				if err := s.Circuits.Trip(ctx, tx, k, cooldown, pe.Code); err != nil {
					return err
				}
			}
		}
		jobs, _, err := s.failover(ctx, u, req, todo, decision{act: actFailover, err: pe})
		if err != nil {
			return err
		}
		return s.finishTx(ctx, tx, u, jobs, job, complete)
	})
}

// shutdownSnooze is how long a submit job that stopped early for a
// shutdown waits before River offers it again (to the restarted process).
const shutdownSnooze = 5 * time.Second

// submitRequest chunks one request's messages, claims and submits each
// chunk, and applies the results.
func (s *Service) submitRequest(ctx context.Context, job *river.Job[SubmitArgs], complete bool, rt *route, req *Request, msgs []*Message) error {
	kind, ref, err := s.shape(ctx, req, rt.rec.ID)
	if err != nil {
		return err
	}
	calls, tooBig := chunk(msgs, rt.caps)
	if len(tooBig) > 0 {
		pe := &providers.Error{Class: providers.ClassPermanent, Scope: providers.ScopeCapability,
			Code: providers.CodeTooManyParts, Message: "message longer than this account accepts in one call"}
		if err := s.failBeforeSubmit(ctx, job, complete && len(calls) == 0, req, tooBig, rt.rec.ID, pe, false); err != nil {
			return err
		}
	}
	for i, call := range calls {
		// River lets running jobs finish for WORKER_SOFT_STOP_TIMEOUT only,
		// which covers one provider call, not a job's remaining chunks:
		// once shutdown began, leave the unclaimed messages ready and let
		// the job run again in the restarted process (the messages already
		// submitted are skipped by loadReady then).
		if s.shuttingDown() {
			s.Log.InfoContext(ctx, "shutting down; submit job snoozed before its next chunk",
				"account", rt.rec.ID, "request", req.ID, "chunks_left", len(calls)-i)
			return river.JobSnooze(shutdownSnooze)
		}
		if err := s.qps.wait(ctx, rt.rec); err != nil {
			return err
		}
		claimed, err := s.claim(ctx, req, call, rt.rec.ID)
		if err != nil {
			return err
		}
		if len(claimed) == 0 {
			continue
		}
		sreq := buildSubmit(req, claimed, kind, ref)
		var (
			res     providers.SubmitResult
			callErr error
		)
		if verr := sreq.Validate(rt.caps); verr != nil {
			callErr = verr
		} else {
			res, callErr = rt.sms.Submit(ctx, sreq)
		}
		// The provider call is over: record its outcome even if the job's
		// context is being cancelled (soft stop), or an accepted batch would
		// be lost and turn AMBIGUOUS.
		if err := s.applySubmit(context.WithoutCancel(ctx), job, complete && i == len(calls)-1, rt, req, sreq, claimed, res, callErr); err != nil {
			return err
		}
	}
	return nil
}

// shape returns the submit kind for req on account accID and, for template
// sends, the provider template id (a missing mapping sends the rendered
// text instead).
func (s *Service) shape(ctx context.Context, req *Request, accID string) (providers.SubmitKind, string, error) {
	switch req.Kind {
	case KindP2P:
		return providers.SubmitP2P, "", nil
	case KindOTP:
		ref, err := s.Templates.ProviderRef(ctx, s.DB, req.TemplateID, accID)
		if errors.Is(err, templates.ErrNoProviderRef) {
			return providers.SubmitBroadcast, "", nil
		}
		if err != nil {
			return 0, "", fmt.Errorf("messaging: template ref: %w", err)
		}
		return providers.SubmitTemplate, ref, nil
	}
	return providers.SubmitBroadcast, "", nil
}

// claim moves a chunk to SUBMITTING in its own transaction (the intent is
// durable before the provider call: a crash leaves SUBMITTING, which the
// sweeper turns AMBIGUOUS). Advertising messages outside the window are
// DEFERRED instead and re-enqueued for the window start.
func (s *Service) claim(ctx context.Context, req *Request, call []*Message, accID string) ([]*Message, error) {
	var claimed []*Message
	err := db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		claimed = claimed[:0]
		u := s.newUOW(tx)
		locked, err := lockMessages(ctx, tx, idsOf(call))
		if err != nil {
			return err
		}
		// The tenant may have been suspended or closed since intake (a
		// scheduled, deferred, paced, retried or re-sent message): its
		// traffic must not reach a provider or be charged.
		canSend, err := u.canSend(ctx, req.TenantID)
		if err != nil {
			return err
		}
		window, err := s.windowFor(ctx, tx, req)
		if err != nil {
			return err
		}
		var deferred []string
		var deferAt time.Time
		inactive := 0
		for _, m := range locked {
			if m.AccountID != accID || !isReady(m.Status) || notYet(m, u.now) {
				continue
			}
			if !canSend {
				if err := u.finish(ctx, m, providers.StatusFailed, "submit", errTenantInactive()); err != nil {
					return err
				}
				inactive++
				continue
			}
			if window != nil && !window.open {
				if err := u.toDeferred(ctx, m, window.next, "window"); err != nil {
					return err
				}
				deferred, deferAt = append(deferred, m.ID), window.next
				continue
			}
			if m.Status != providers.StatusQueued {
				if err := u.move(ctx, m, providers.StatusQueued, "submit", "", ""); err != nil {
					return err
				}
			}
			if err := u.move(ctx, m, providers.StatusSubmitting, "submit", "", "account "+accID); err != nil {
				return err
			}
			m.Attempts++
			m.NotBefore = nil
			if err := saveMessage(ctx, tx, m, u.now); err != nil {
				return err
			}
			claimed = append(claimed, m)
		}
		if inactive > 0 {
			s.Log.WarnContext(ctx, "tenant may not send; queued messages failed", "tenant", req.TenantID,
				"request", req.ID, "messages", inactive)
		}
		var params []river.InsertManyParams
		for _, ch := range chunkIDs(deferred, JobBatchSize) {
			params = append(params, submitJob(accID, ch, req.Class, &deferAt))
		}
		return s.finishTx(ctx, tx, u, params, nil, false)
	})
	return claimed, err
}

// CodeTenantInactiveMsg is the error code of messages failed before submit
// because their tenant may no longer send (suspended, closed, KYC no
// longer verified).
const CodeTenantInactiveMsg = "messaging.tenant_inactive"

func errTenantInactive() *providers.Error {
	return &providers.Error{Class: providers.ClassPermanent, Scope: providers.ScopeRequest, Code: CodeTenantInactiveMsg,
		Message: "tenant may not send (suspended, closed or KYC not verified)"}
}

// ClaimSkew tolerates clock skew between the database (which makes River
// jobs available at their scheduled time) and this process: a message whose
// not_before is at most this far ahead is claimed by its job.
const ClaimSkew = 30 * time.Second

// notYet reports whether m must wait for a later job.
func notYet(m *Message, now time.Time) bool {
	return m.NotBefore != nil && m.NotBefore.After(now.Add(ClaimSkew))
}

type windowState struct {
	open bool
	next time.Time
}

// windowFor returns the advertising window state for bulk requests (nil
// for other classes).
func (s *Service) windowFor(ctx context.Context, q db.Querier, req *Request) (*windowState, error) {
	if req.Class != routing.ClassBulk {
		return nil, nil
	}
	set, err := s.Settings.Get(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("messaging: settings: %w", err)
	}
	now := s.Clock.Now()
	if set.AdvertisingWindow.Contains(now) {
		return &windowState{open: true}, nil
	}
	next, ok := set.AdvertisingWindow.Next(now)
	if !ok {
		next = now.Add(time.Hour) // empty window: check again later
	}
	return &windowState{next: next}, nil
}

// toDeferred moves a ready (or SUBMITTING) message to DEFERRED until at.
func (u *uow) toDeferred(ctx context.Context, m *Message, at time.Time, why string) error {
	if m.Status == providers.StatusAccepted {
		if err := u.move(ctx, m, providers.StatusQueued, "submit", "", ""); err != nil {
			return err
		}
	}
	if m.Status != providers.StatusDeferred {
		if err := u.move(ctx, m, providers.StatusDeferred, why, "", ""); err != nil {
			return err
		}
	}
	t := at
	m.NotBefore = &t
	return saveMessage(ctx, u.tx, m, u.now)
}

func buildSubmit(req *Request, msgs []*Message, kind providers.SubmitKind, ref string) providers.SubmitRequest {
	sreq := providers.SubmitRequest{Kind: kind, Sender: req.LineNumber, Recipients: make([]providers.Recipient, len(msgs))}
	h := sha256.New()
	for i, m := range msgs {
		rc := providers.Recipient{MessageID: m.ID, MSISDN: m.MSISDN, Operator: m.Operator}
		if kind == providers.SubmitP2P {
			rc.Body, rc.Encoding, rc.Parts = m.Body, m.Encoding, m.Parts
		}
		sreq.Recipients[i] = rc
		h.Write([]byte(m.ID))
	}
	sreq.IdempotencyKey = "sub_" + hex.EncodeToString(h.Sum(nil)[:16])
	switch kind {
	case providers.SubmitBroadcast:
		sreq.Body = req.Body
		if len(msgs) > 0 {
			sreq.Encoding, sreq.Parts = msgs[0].Encoding, msgs[0].Parts
		}
	case providers.SubmitTemplate:
		sreq.TemplateRef, sreq.Params, sreq.Parts = ref, req.Params, req.TemplateParts
	}
	if req.Class == routing.ClassOTP {
		sreq.ValidityPeriod = 5 * time.Minute
	}
	return sreq
}

// applySubmit records the outcome of one provider call.
func (s *Service) applySubmit(ctx context.Context, job *river.Job[SubmitArgs], complete bool, rt *route, req *Request,
	sreq providers.SubmitRequest, call []*Message, res providers.SubmitResult, callErr error) error {
	return db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		u := s.newUOW(tx)
		locked, err := lockMessages(ctx, tx, idsOf(call))
		if err != nil {
			return err
		}
		idempotent := rt.caps.Idempotent
		decisions := map[string]decision{}
		results := map[string]providers.RecipientResult{}
		rawCode := res.RawCode
		switch {
		case callErr != nil:
			pe := providers.AsError(callErr)
			rawCode = pe.Code
			if pe.Code == providers.CodeTooManyParts || pe.Code == providers.CodeTooManyRecipients ||
				pe.Code == providers.CodeDuplicateMSISDN || pe.Code == providers.CodeDuplicateMessageID {
				s.Log.ErrorContext(ctx, "submit request rejected by the shared contract: chunker bug", "code", pe.Code, "account", rt.rec.ID)
			}
			for _, m := range locked {
				decisions[m.ID] = decideError(pe, m.Class, m.Attempts, idempotent)
			}
		case res.Validate(sreq) != nil:
			verr := res.Validate(sreq)
			s.Log.ErrorContext(ctx, "adapter returned an invalid submit result; recipients marked AMBIGUOUS",
				"account", rt.rec.ID, "err", verr)
			pe := &providers.Error{Class: providers.ClassAmbiguous, Scope: providers.ScopeAccount,
				Code: "messaging.adapter_contract", Message: "invalid submit result", Err: verr}
			for _, m := range locked {
				decisions[m.ID] = decision{act: actAmbiguous, err: pe}
			}
		default:
			if res.ProviderDropped > 0 {
				s.Log.WarnContext(ctx, "provider dropped recipients without naming them", "account", rt.rec.ID,
					"dropped", res.ProviderDropped, "batch", res.BatchRef)
			}
			for _, rr := range res.Results {
				results[rr.MessageID] = rr
			}
			for _, m := range locked {
				rr, ok := results[m.ID]
				if !ok {
					continue
				}
				decisions[m.ID] = decideResult(rr, m.Class, m.Attempts, idempotent)
			}
		}

		var (
			dlrItems  []DLRItem
			failovers []*Message
			params    []river.InsertManyParams
			retryAt   = map[time.Time][]string{}
			trips     = map[routing.Key]decision{}
			success   bool
			transient bool
		)
		for _, m := range locked {
			d, ok := decisions[m.ID]
			if !ok || m.Status != providers.StatusSubmitting {
				continue
			}
			rr := results[m.ID]
			if d.trip && d.err != nil {
				if k, ok := routing.KeyFor(d.err.EffectiveScope(), rt.rec.ID, req.LineNumber, req.TemplateID, sreq.Kind); ok {
					trips[k] = d
				}
			}
			transient = transient || d.transient
			switch d.act {
			case actAccept, actPending:
				success = true
				m.BatchRef, m.ProviderRef = res.BatchRef, rr.ProviderRef
				m.ErrorCode, m.ErrorMessage = "", ""
				if err := u.move(ctx, m, providers.StatusSubmitted, "submit", rawCode, ""); err != nil {
					return err
				}
				if err := u.settle(ctx, m, d.act == actPending); err != nil {
					return err
				}
				if err := saveMessage(ctx, tx, m, u.now); err != nil {
					return err
				}
				dlrItems = append(dlrItems, s.dlrItem(m, rt, u.now))
			case actFinal:
				if err := u.finish(ctx, m, d.final, "submit", d.err); err != nil {
					return err
				}
			case actAmbiguous:
				m.BatchRef, m.ProviderRef = res.BatchRef, rr.ProviderRef
				m.ErrorCode, m.ErrorMessage = d.err.Code, d.err.Message
				if err := u.move(ctx, m, providers.StatusAmbiguous, "submit", d.err.Code, ""); err != nil {
					return err
				}
				if err := saveMessage(ctx, tx, m, u.now); err != nil {
					return err
				}
				s.Log.WarnContext(ctx, "message AMBIGUOUS; needs operator review", "message", m.ID, "account", rt.rec.ID, "code", d.err.Code)
				if m.BatchRef != "" || m.ProviderRef != "" {
					dlrItems = append(dlrItems, s.dlrItem(m, rt, u.now))
				}
			case actRetry:
				at := u.now.Add(d.delay)
				if err := u.requeue(ctx, m, at, d.err); err != nil {
					return err
				}
				retryAt[at] = append(retryAt[at], m.ID)
			case actDefer:
				at, err := s.deferUntil(ctx, tx, req, d.delay, u.now)
				if err != nil {
					return err
				}
				m.ErrorCode = d.err.Code
				if err := u.move(ctx, m, providers.StatusDeferred, "submit", d.err.Code, ""); err != nil {
					return err
				}
				m.NotBefore = &at
				if err := saveMessage(ctx, tx, m, u.now); err != nil {
					return err
				}
				retryAt[at] = append(retryAt[at], m.ID)
			case actFailover:
				m.ErrorCode, m.ErrorMessage = d.err.Code, d.err.Message
				if d.ambiguous {
					// Kept for the timeline (and for the DLR poll if no other
					// route is left and the message stays AMBIGUOUS here).
					m.BatchRef, m.ProviderRef = res.BatchRef, rr.ProviderRef
					s.Log.WarnContext(ctx, "OTP submit AMBIGUOUS; failing over to another route", "message", m.ID,
						"account", rt.rec.ID, "code", d.err.Code)
				}
				failovers = append(failovers, m)
			}
		}
		for at, ids := range retryAt {
			t := at
			for _, ch := range chunkIDs(ids, JobBatchSize) {
				params = append(params, submitJob(rt.rec.ID, ch, req.Class, &t))
			}
		}
		// Fail over per distinct error: a call-wide error is shared, per-recipient
		// errors keep their own final status and retry rules.
		groups := map[*providers.Error][]*Message{}
		var groupOrder []*providers.Error
		for _, m := range failovers {
			e := decisions[m.ID].err
			if _, ok := groups[e]; !ok {
				groupOrder = append(groupOrder, e)
			}
			groups[e] = append(groups[e], m)
		}
		for _, e := range groupOrder {
			ms := groups[e]
			jobs, stayed, err := s.failover(ctx, u, req, ms, decisions[ms[0].ID])
			if err != nil {
				return err
			}
			params = append(params, jobs...)
			for _, m := range stayed {
				s.Log.WarnContext(ctx, "message AMBIGUOUS; no other route; needs operator review", "message", m.ID,
					"account", rt.rec.ID, "code", m.ErrorCode)
				if m.BatchRef != "" || m.ProviderRef != "" {
					dlrItems = append(dlrItems, s.dlrItem(m, rt, u.now))
				}
			}
		}
		if s.Circuits != nil {
			for k, d := range trips {
				cooldown := routing.CooldownRoutePermanent
				if d.err.Class == providers.ClassAccountBlocked {
					cooldown = routing.CooldownAccountBlocked
				}
				if err := s.Circuits.Trip(ctx, tx, k, cooldown, d.err.Code); err != nil {
					return err
				}
			}
			_, tripped := trips[routing.AccountKey(rt.rec.ID)]
			switch {
			case tripped:
				// Opened by this very call (e.g. credit ran out mid-batch):
				// accepted recipients must not close it again.
			case success:
				if err := s.Circuits.Success(ctx, tx, routing.AccountKey(rt.rec.ID)); err != nil {
					return err
				}
			case transient:
				if _, err := s.Circuits.Failure(ctx, tx, routing.AccountKey(rt.rec.ID), rawCode); err != nil {
					return err
				}
			}
		}
		if len(dlrItems) > 0 && s.DLR != nil {
			if err := s.DLR.Schedule(ctx, tx, dlrItems); err != nil {
				return err
			}
		}
		return s.finishTx(ctx, tx, u, params, job, complete)
	})
}

func (s *Service) dlrItem(m *Message, rt *route, now time.Time) DLRItem {
	return DLRItem{MessageID: m.ID, AccountID: rt.rec.ID, BatchRef: m.BatchRef, ProviderRef: m.ProviderRef,
		MSISDN: m.MSISDN, SubmittedAt: now, Fast: m.Class == routing.ClassOTP, Push: !rt.pull}
}

// requeue puts a SUBMITTING (or ready) message back to QUEUED on its
// account after at.
func (u *uow) requeue(ctx context.Context, m *Message, at time.Time, pe *providers.Error) error {
	if pe != nil {
		m.ErrorCode, m.ErrorMessage = pe.Code, pe.Message
	}
	if m.Status != providers.StatusQueued {
		raw := ""
		if pe != nil {
			raw = pe.Code
		}
		if err := u.move(ctx, m, providers.StatusQueued, "retry", raw, ""); err != nil {
			return err
		}
	}
	t := at
	m.NotBefore = &t
	return saveMessage(ctx, u.tx, m, u.now)
}

// deferUntil is when a message refused for the time of day may be tried
// again: the advertising window start for bulk, else delay (or 30m).
func (s *Service) deferUntil(ctx context.Context, q db.Querier, req *Request, delay time.Duration, now time.Time) (time.Time, error) {
	if req.Class == routing.ClassBulk {
		w, err := s.windowFor(ctx, q, req)
		if err != nil {
			return time.Time{}, err
		}
		if w != nil && !w.open {
			return w.next, nil
		}
	}
	if delay <= 0 {
		delay = 30 * time.Minute
	}
	return now.Add(delay), nil
}

// failover moves msgs (locked in u.tx; SUBMITTING or ready) to their next
// candidate account, queued at once (a message scheduled for later keeps
// its time). When none is left, a retryable failure stays on the same
// account (bounded by MaxSameRouteAttempts); a submit that may have gone
// out (d.ambiguous) becomes AMBIGUOUS on its account and is returned in
// stayed; otherwise the message finalizes with the error's final status
// (FAILED before submit).
func (s *Service) failover(ctx context.Context, u *uow, req *Request, msgs []*Message, d decision) (params []river.InsertManyParams, stayed []*Message, err error) {
	if len(msgs) == 0 {
		return nil, nil, nil
	}
	pe := d.err
	line, err := s.Lines.ByNumber(ctx, u.tx, req.LineNumber)
	if err != nil && !errors.Is(err, lines.ErrNotFound) {
		return nil, nil, fmt.Errorf("messaging: load line: %w", err)
	}
	type planKey struct {
		op    msisdn.Operator
		tried string
	}
	plans := map[planKey][]routing.Candidate{}
	type jobKey struct {
		acc string
		at  time.Time // zero = now
	}
	next := map[jobKey][]string{}
	var nextOrder []jobKey
	sameRoute := map[jobKey][]string{}
	for _, m := range msgs {
		tried := slices.Clone(m.TriedAccounts)
		if m.AccountID != "" && !slices.Contains(tried, m.AccountID) {
			tried = append(tried, m.AccountID)
		}
		var cands []routing.Candidate
		if line.Number != "" {
			k := planKey{m.Operator, strings.Join(tried, ",")}
			var ok bool
			if cands, ok = plans[k]; !ok {
				cands, err = s.Planner.Plan(ctx, u.tx, routing.Query{TenantID: m.TenantID, Class: m.Class,
					Operator: m.Operator, Line: line, TemplateID: req.TemplateID, AllowRendered: req.Kind == KindOTP,
					Kind: submitKindOf(req.Kind, req.TemplateID != ""), Exclude: tried})
				if err != nil {
					return nil, nil, err
				}
				plans[k] = cands
			}
		}
		switch {
		case len(cands) > 0:
			to := cands[0].AccountID
			prev := m.AccountID
			detail := "failover " + prev + " → " + to
			if d.ambiguous {
				// The attempt on prev may have gone out: keep its refs in the
				// timeline for reconciliation; the message's refs are the new
				// account's from now on.
				detail += " after an AMBIGUOUS submit" + refsDetail(m.BatchRef, m.ProviderRef)
				m.BatchRef, m.ProviderRef = "", ""
			}
			m.TriedAccounts, m.AccountID, m.Attempts = tried, to, 0
			k := jobKey{acc: to}
			if notYet(m, u.now) {
				k.at = *m.NotBefore // scheduled or deferred: keep its time
			} else {
				m.NotBefore = nil
			}
			if m.Status == providers.StatusQueued {
				u.note(m, "failover", detail)
			} else if err := u.move(ctx, m, providers.StatusQueued, "failover", pe.Code, detail); err != nil {
				return nil, nil, err
			}
			if err := saveMessage(ctx, u.tx, m, u.now); err != nil {
				return nil, nil, err
			}
			if _, ok := next[k]; !ok {
				nextOrder = append(nextOrder, k)
			}
			next[k] = append(next[k], m.ID)
		case d.retryable && m.Attempts < MaxSameRouteAttempts:
			at := u.now.Add(d.delay)
			if err := u.requeue(ctx, m, at, pe); err != nil {
				return nil, nil, err
			}
			k := jobKey{m.AccountID, at}
			sameRoute[k] = append(sameRoute[k], m.ID)
		case d.ambiguous && m.Status == providers.StatusSubmitting:
			m.TriedAccounts = tried
			m.ErrorCode, m.ErrorMessage = pe.Code, pe.Message
			if err := u.move(ctx, m, providers.StatusAmbiguous, "submit", pe.Code, "no other route left"); err != nil {
				return nil, nil, err
			}
			if err := saveMessage(ctx, u.tx, m, u.now); err != nil {
				return nil, nil, err
			}
			stayed = append(stayed, m)
		default:
			m.TriedAccounts = tried
			final := pe.FinalStatus()
			if d.final != "" {
				final = d.final // the provider's own per-recipient rejection status
			}
			if m.Status != providers.StatusSubmitting {
				final = providers.StatusFailed // never submitted
			}
			if err := u.finish(ctx, m, final, "failover", pe); err != nil {
				return nil, nil, err
			}
		}
	}
	for _, k := range nextOrder {
		var at *time.Time
		if !k.at.IsZero() {
			t := k.at
			at = &t
		}
		for _, ch := range chunkIDs(next[k], JobBatchSize) {
			params = append(params, submitJob(k.acc, ch, req.Class, at))
		}
	}
	for k, ids := range sameRoute {
		t := k.at
		for _, ch := range chunkIDs(ids, JobBatchSize) {
			params = append(params, submitJob(k.acc, ch, req.Class, &t))
		}
	}
	return params, stayed, nil
}

// refsDetail formats provider refs for a timeline entry ("" when none).
func refsDetail(batch, ref string) string {
	var parts []string
	if batch != "" {
		parts = append(parts, "batch "+batch)
	}
	if ref != "" {
		parts = append(parts, "ref "+ref)
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, ", ") + ")"
}

// finishTx flushes u, inserts follow-up jobs and (optionally) completes the
// running job, all in tx.
func (s *Service) finishTx(ctx context.Context, tx pgx.Tx, u *uow, params []river.InsertManyParams, job *river.Job[SubmitArgs], complete bool) error {
	if err := u.flush(ctx); err != nil {
		return err
	}
	if len(params) > 0 {
		if _, err := s.Jobs.InsertManyTx(ctx, tx, params); err != nil {
			return fmt.Errorf("messaging: enqueue: %w", err)
		}
	}
	if complete && job != nil {
		return completeTx(ctx, tx, job)
	}
	return nil
}

func idsOf(msgs []*Message) []string {
	out := make([]string, len(msgs))
	for i, m := range msgs {
		out[i] = m.ID
	}
	return out
}
