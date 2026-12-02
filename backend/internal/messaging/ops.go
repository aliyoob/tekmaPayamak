package messaging

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/jobs"
	"tekmapayamak/internal/provideraccounts"
	"tekmapayamak/internal/providers"
)

// ApplyProviderStatus applies one provider report (DLR poll or push, or
// the provider's answer for an AMBIGUOUS message) in tx. It correlates the
// update by MessageID, else (account, ProviderRef), else (BatchRef,
// MSISDN), and only for messages routed through accountID. The status is
// applied only when the current status Supersedes it; final statuses are
// sticky and late reports never move a message backwards. It returns the
// message (nil when unknown), whether it changed, and ErrTooEarly when the
// message is not SUBMITTED yet (the caller retries later).
func (s *Service) ApplyProviderStatus(ctx context.Context, tx pgx.Tx, accountID string, upd providers.StatusUpdate, source string) (*Message, bool, error) {
	m, err := s.findForUpdate(ctx, tx, accountID, upd)
	if err != nil || m == nil {
		return nil, false, err
	}
	if upd.Status == "" || !upd.Status.Valid() {
		return m, false, nil
	}
	if !m.Status.Supersedes(upd.Status) {
		switch m.Status {
		case providers.StatusAccepted, providers.StatusDeferred, providers.StatusQueued, providers.StatusSubmitting:
			return m, false, ErrTooEarly
		}
		return m, false, nil
	}
	u := s.newUOW(tx)
	from := m.Status
	if upd.Status.IsRejection() || upd.Status == providers.StatusUndelivered || upd.Status == providers.StatusExpired {
		m.ErrorCode = upd.RawCode
	}
	if m.ProviderRef == "" && upd.ProviderRef != "" {
		m.ProviderRef = upd.ProviderRef
	}
	if err := u.move(ctx, m, upd.Status, source, upd.RawCode, ""); err != nil {
		return nil, false, err
	}
	if err := u.settle(ctx, m, false); err != nil {
		return nil, false, err
	}
	if err := saveMessage(ctx, tx, m, u.now); err != nil {
		return nil, false, err
	}
	if from == providers.StatusAmbiguous && !m.Status.IsFinal() && s.DLR != nil {
		// Leaving AMBIGUOUS for a non-final status: make sure the message
		// still expires if no final report ever comes.
		if err := s.DLR.EnsureExpiry(ctx, tx, s.expiryItem(m, u.now)); err != nil {
			return nil, false, err
		}
	}
	return m, true, u.flush(ctx)
}

// expiryItem is an expiry-only DLR row for m.
func (s *Service) expiryItem(m *Message, now time.Time) DLRItem {
	return DLRItem{MessageID: m.ID, AccountID: m.AccountID, BatchRef: m.BatchRef, ProviderRef: m.ProviderRef,
		MSISDN: m.MSISDN, SubmittedAt: now, Push: true}
}

func (s *Service) findForUpdate(ctx context.Context, tx pgx.Tx, accountID string, upd providers.StatusUpdate) (*Message, error) {
	var (
		m   *Message
		err error
	)
	switch {
	case upd.MessageID != "":
		if _, perr := ids.Parse(upd.MessageID); perr != nil {
			return nil, nil
		}
		m, err = scanMessage(tx.QueryRow(ctx, `SELECT `+messageCols+` FROM messages WHERE id = $1 FOR UPDATE`, upd.MessageID))
	case upd.ProviderRef != "":
		m, err = scanMessage(tx.QueryRow(ctx, `SELECT `+messageCols+` FROM messages WHERE account_id = $1 AND provider_ref = $2
			ORDER BY created_at DESC LIMIT 1 FOR UPDATE`, accountID, upd.ProviderRef))
	case upd.BatchRef != "" && upd.MSISDN != "":
		m, err = scanMessage(tx.QueryRow(ctx, `SELECT `+messageCols+` FROM messages WHERE provider_batch_ref = $1 AND msisdn = $2
			AND account_id = $3 ORDER BY created_at DESC LIMIT 1 FOR UPDATE`, upd.BatchRef, upd.MSISDN, accountID))
	default:
		return nil, nil
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("messaging: find message: %w", err)
	}
	if m.AccountID != accountID {
		s.Log.WarnContext(ctx, "status update from an account the message was not routed through; ignored",
			"message", m.ID, "account", accountID)
		return nil, nil
	}
	return m, nil
}

// CancelRequest cancels every message of the request that has not started
// submitting (ACCEPTED, QUEUED, DEFERRED) and releases their reservation.
// tenantID "" (admin) skips the tenant check. It returns the number of
// canceled messages; 409 not_cancelable when none could be.
func (s *Service) CancelRequest(ctx context.Context, tenantID, requestID, actor string) (int, error) {
	return s.cancelRequest(ctx, tenantID, nil, requestID, actor)
}

// CancelRequestFor is CancelRequest for an API key: only a request of
// tenantID sent in the key's mode (live, or sandbox for an sk_test_ key)
// is found; any other is ErrNotFound. A sandbox key never touches live
// traffic or money.
func (s *Service) CancelRequestFor(ctx context.Context, tenantID string, live bool, requestID, actor string) (int, error) {
	if tenantID == "" {
		return 0, ErrNotFound
	}
	return s.cancelRequest(ctx, tenantID, &live, requestID, actor)
}

func (s *Service) cancelRequest(ctx context.Context, tenantID string, live *bool, requestID, actor string) (int, error) {
	if _, err := ids.Parse(requestID); err != nil {
		return 0, ErrNotFound
	}
	n := 0
	err := db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		req, err := scanRequest(tx.QueryRow(ctx, `SELECT `+requestCols+` FROM message_requests WHERE id = $1 FOR UPDATE`, requestID))
		if db.IsNotFound(err) || (err == nil && tenantID != "" && req.TenantID != tenantID) ||
			(err == nil && live != nil && req.Live != *live) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("messaging: cancel: %w", err)
		}
		rows, err := tx.Query(ctx, `SELECT `+messageCols+` FROM messages WHERE request_id = $1 AND status = ANY($2)
			ORDER BY seq FOR UPDATE`, requestID, readyStatuses)
		if err != nil {
			return fmt.Errorf("messaging: cancel: %w", err)
		}
		msgs, err := scanMessages(rows)
		if err != nil {
			return err
		}
		if len(msgs) == 0 {
			return apiErr(http.StatusConflict, CodeNotCancelable, "Nothing left to cancel")
		}
		u := s.newUOW(tx)
		detail := ""
		if actor != "" {
			detail = "by " + actor
		}
		for _, m := range msgs {
			if err := u.move(ctx, m, providers.StatusCanceled, "cancel", "", detail); err != nil {
				return err
			}
			if err := u.settle(ctx, m, false); err != nil {
				return err
			}
			if err := saveMessage(ctx, tx, m, u.now); err != nil {
				return err
			}
		}
		n = len(msgs)
		if _, err := tx.Exec(ctx, `UPDATE message_requests SET canceled_at = $2 WHERE id = $1`, requestID, u.now); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, u.now, audit.Entry{Action: "message_request.cancel", EntityType: "message_request",
			EntityID: requestID, After: map[string]any{"tenantId": req.TenantID, "canceled": n, "sandbox": !req.Live}}); err != nil {
			return err
		}
		return u.flush(ctx)
	})
	return n, err
}

// Resolution of an AMBIGUOUS message by an operator.
type Resolution string

const (
	ResolveFailed Resolution = "failed" // not sent: FAILED, reservation released
	ResolveResend Resolution = "resend" // send again: QUEUED, reservation kept
	ResolveSent   Resolution = "sent"   // it went out: SUBMITTED, charged; DLR polling resumes
)

// ResolveAmbiguous applies an operator decision to an AMBIGUOUS message.
func (s *Service) ResolveAmbiguous(ctx context.Context, messageID string, decision Resolution, note, actor string) (*Message, error) {
	if _, err := ids.Parse(messageID); err != nil {
		return nil, ErrNotFound
	}
	var out *Message
	err := db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		m, err := scanMessage(tx.QueryRow(ctx, `SELECT `+messageCols+` FROM messages WHERE id = $1 FOR UPDATE`, messageID))
		if db.IsNotFound(err) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("messaging: resolve: %w", err)
		}
		if m.Status != providers.StatusAmbiguous {
			return apiErr(http.StatusConflict, CodeNotAmbiguous, "Message is not AMBIGUOUS")
		}
		u := s.newUOW(tx)
		detail := "operator " + actor
		if note != "" {
			detail += ": " + note
		}
		var params []river.InsertManyParams
		switch decision {
		case ResolveFailed:
			if err := u.move(ctx, m, providers.StatusFailed, "operator", "", detail); err != nil {
				return err
			}
			if err := u.settle(ctx, m, false); err != nil {
				return err
			}
		case ResolveResend:
			canSend, err := u.canSend(ctx, m.TenantID)
			if err != nil {
				return err
			}
			if m.Live && !canSend {
				return apiErr(http.StatusConflict, CodeTenantInactive,
					"The tenant may not send (suspended, closed or KYC not verified); resolve as failed or sent instead")
			}
			if err := u.move(ctx, m, providers.StatusQueued, "operator", "", detail); err != nil {
				return err
			}
			m.Attempts, m.NotBefore = 0, nil
			if m.AccountID == "" {
				return apiErr(http.StatusConflict, CodeNotAmbiguous, "Message has no route to resend through")
			}
			params = append(params, submitJob(m.AccountID, []string{m.ID}, m.Class, nil))
		case ResolveSent:
			if err := u.move(ctx, m, providers.StatusSubmitted, "operator", "", detail); err != nil {
				return err
			}
			if err := u.settle(ctx, m, false); err != nil {
				return err
			}
			if s.DLR != nil {
				pull := false
				if m.BatchRef != "" || m.ProviderRef != "" {
					if rec, err := s.Accounts.Get(ctx, tx, m.AccountID); err == nil && s.Placement != nil &&
						s.Placement(rec.Kind) == providers.PlacementAnyProcess {
						pull = true // the poller asks pull providers; it turns non-pullers into expiry-only rows
					}
				}
				item := s.expiryItem(m, u.now)
				if pull {
					item.Push = false
					if err := s.DLR.Schedule(ctx, tx, []DLRItem{item}); err != nil {
						return err
					}
				} else if err := s.DLR.EnsureExpiry(ctx, tx, item); err != nil {
					// Without refs nothing can be polled, but the message
					// must still reach a final status (EXPIRED after 72h).
					return err
				}
			}
		default:
			return apiErr(http.StatusUnprocessableEntity, CodeValidation, "Unknown decision")
		}
		if err := saveMessage(ctx, tx, m, u.now); err != nil {
			return err
		}
		out = m
		// Money moves with this decision (released, captured or kept for a
		// re-send): who decided is in the audit log.
		if err := audit.Record(ctx, tx, u.now, audit.Entry{Action: "message.resolve_ambiguous", EntityType: "message",
			EntityID: m.ID, Before: map[string]any{"status": providers.StatusAmbiguous},
			After: map[string]any{"decision": decision, "note": note, "status": m.Status, "chargeState": m.ChargeState,
				"tenantId": m.TenantID, "accountId": m.AccountID}}); err != nil {
			return err
		}
		return s.finishTx(ctx, tx, u, params, nil, false)
	})
	return out, err
}

// Sweep thresholds (variables so tests can shrink them).
var (
	// StuckSubmittingAfter: a message SUBMITTING this long lost its worker
	// mid-call (crash); whether it reached the provider is unknown.
	StuckSubmittingAfter = 10 * time.Minute
	// OrphanAfter: a waiting message this long past its time without being
	// claimed gets a fresh job (its job was lost or discarded).
	OrphanAfter = 30 * time.Minute
	sweepBatch  = 500
)

// SweepWorker runs Sweep periodically.
type SweepWorker struct {
	river.WorkerDefaults[SweepArgs]
	S *Service
}

// Work implements river.Worker.
func (w *SweepWorker) Work(ctx context.Context, _ *river.Job[SweepArgs]) error { return w.S.Sweep(ctx) }

// Sweep is the safety net run every minute: SUBMITTING messages older
// than StuckSubmittingAfter become AMBIGUOUS; waiting messages of an
// account that is no longer active are rerouted at once (a RerouteArgs job
// per account); waiting messages past their time by OrphanAfter fail over
// (account unusable) or get a new job.
func (s *Service) Sweep(ctx context.Context) error {
	if err := s.enqueueReroutes(ctx); err != nil {
		return err
	}
	now := s.Clock.Now()
	rows, err := s.DB.Query(ctx, `SELECT id FROM messages WHERE status = 'SUBMITTING' AND status_at < $1 LIMIT $2`,
		now.Add(-StuckSubmittingAfter), sweepBatch)
	if err != nil {
		return fmt.Errorf("messaging: sweep: %w", err)
	}
	stuck, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	if len(stuck) > 0 {
		err := db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
			msgs, err := lockMessages(ctx, tx, stuck)
			if err != nil {
				return err
			}
			u := s.newUOW(tx)
			for _, m := range msgs {
				if m.Status != providers.StatusSubmitting {
					continue
				}
				m.ErrorCode, m.ErrorMessage = "messaging.stuck_submitting", "worker lost during the provider call"
				if err := u.move(ctx, m, providers.StatusAmbiguous, "sweeper", m.ErrorCode, ""); err != nil {
					return err
				}
				if err := saveMessage(ctx, tx, m, u.now); err != nil {
					return err
				}
			}
			return u.flush(ctx)
		})
		if err != nil {
			return err
		}
		s.Log.WarnContext(ctx, "stuck SUBMITTING messages marked AMBIGUOUS", "count", len(stuck))
	}
	return s.sweepOrphans(ctx, now)
}

// enqueueReroutes inserts a RerouteArgs job for every provider account
// that is not active (disabled, deleted) but still holds waiting live
// messages that are due: their submit queue is no longer worked anywhere.
// Messages scheduled for later are picked up by the sweep that runs once
// they are due.
func (s *Service) enqueueReroutes(ctx context.Context) error {
	active, err := s.Accounts.ListActive(ctx, s.DB)
	if err != nil {
		return fmt.Errorf("messaging: sweep: list accounts: %w", err)
	}
	ids := make([]string, 0, len(active))
	for _, rec := range active {
		if rec.Status == provideraccounts.StatusActive {
			ids = append(ids, rec.ID)
		}
	}
	rows, err := s.DB.Query(ctx, `SELECT DISTINCT account_id::text FROM messages
		WHERE status = ANY($1) AND live AND account_id IS NOT NULL AND NOT (account_id = ANY($2::uuid[]))
		AND coalesce(not_before, '-infinity') <= $3`,
		readyStatuses, ids, s.Clock.Now().Add(ClaimSkew))
	if err != nil {
		return fmt.Errorf("messaging: sweep: stranded accounts: %w", err)
	}
	stranded, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, acc := range stranded {
		if err := s.EnqueueReroute(ctx, acc); err != nil {
			return err
		}
	}
	return nil
}

// EnqueueReroute inserts the RerouteArgs job of accountID (a no-op while
// one is already queued or running).
func (s *Service) EnqueueReroute(ctx context.Context, accountID string) error {
	args, opts := rerouteJob(accountID)
	if _, err := s.Jobs.Insert(ctx, args, opts); err != nil {
		return fmt.Errorf("messaging: enqueue reroute: %w", err)
	}
	return nil
}

// RerouteWorker works RerouteArgs.
type RerouteWorker struct {
	river.WorkerDefaults[RerouteArgs]
	S *Service
}

// Timeout allows a large backlog to be rerouted in one run.
func (w *RerouteWorker) Timeout(*river.Job[RerouteArgs]) time.Duration { return 10 * time.Minute }

// Work implements river.Worker.
func (w *RerouteWorker) Work(ctx context.Context, job *river.Job[RerouteArgs]) error {
	_, err := w.S.RerouteAccount(ctx, job.Args.AccountID)
	return err
}

// RerouteAccount fails over every due waiting live message (ACCEPTED,
// QUEUED, DEFERRED) of account accID to the next route of its line (FAILED
// when none is left), in batches, as long as the account is not active.
// Messages scheduled for later stay until they are due (the minute sweep
// reroutes them then), so a temporarily disabled only route does not fail
// a campaign planned for next week. Then it deletes the account's leftover
// submit jobs (nobody works a disabled account's queue). It returns how
// many messages it handled. An active account is left alone: its own
// queue sends them.
func (s *Service) RerouteAccount(ctx context.Context, accID string) (int, error) {
	if _, err := ids.Parse(accID); err != nil {
		return 0, nil
	}
	pe := &providers.Error{Class: providers.ClassAccountBlocked, Scope: providers.ScopeAccount,
		Code: "messaging.account_unavailable", Message: "provider account disabled or deleted"}
	total := 0
	lastFirst := ""
	for {
		usable, err := s.accountUsable(ctx, accID)
		if err != nil || usable {
			return total, err
		}
		rows, err := s.DB.Query(ctx, `SELECT `+messageCols+` FROM messages WHERE account_id = $1 AND live
			AND status = ANY($2) AND coalesce(not_before, '-infinity') <= $3 ORDER BY request_id, seq LIMIT $4`,
			accID, readyStatuses, s.Clock.Now().Add(ClaimSkew), sweepBatch)
		if err != nil {
			return total, fmt.Errorf("messaging: reroute: %w", err)
		}
		msgs, err := scanMessages(rows)
		if err != nil {
			return total, err
		}
		if len(msgs) == 0 || msgs[0].ID == lastFirst {
			break // done, or a batch that could not move (never loop on it)
		}
		lastFirst = msgs[0].ID
		var order []string
		byReq := map[string][]*Message{}
		for _, m := range msgs {
			if _, ok := byReq[m.RequestID]; !ok {
				order = append(order, m.RequestID)
			}
			byReq[m.RequestID] = append(byReq[m.RequestID], m)
		}
		for _, reqID := range order {
			req, err := getRequest(ctx, s.DB, reqID)
			if err != nil {
				return total, err
			}
			if err := s.failBeforeSubmit(ctx, nil, false, req, byReq[reqID], accID, pe, false); err != nil {
				return total, err
			}
		}
		total += len(msgs)
		if len(msgs) < sweepBatch {
			break
		}
	}
	if usable, err := s.accountUsable(ctx, accID); err != nil || usable {
		return total, err
	}
	// Its queue is no longer worked: once no message waits on the account
	// any more, drop the submit jobs left there (running jobs are never
	// deleted). Jobs of messages scheduled for later stay, so they still
	// run if the account is enabled again before their time.
	var waiting bool
	if err := s.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM messages WHERE account_id = $1 AND status = ANY($2))`,
		accID, readyStatuses).Scan(&waiting); err != nil {
		return total, fmt.Errorf("messaging: reroute: %w", err)
	}
	for !waiting {
		res, err := s.Jobs.JobDeleteMany(ctx, river.NewJobDeleteManyParams().Queues(jobs.SubmitQueue(accID)).
			States(rivertype.JobStateAvailable, rivertype.JobStateScheduled, rivertype.JobStateRetryable).First(1000))
		if err != nil {
			return total, fmt.Errorf("messaging: reroute: delete jobs: %w", err)
		}
		if len(res.Jobs) < 1000 {
			break
		}
	}
	if total > 0 {
		s.Log.WarnContext(ctx, "provider account no longer active; its waiting messages were rerouted",
			"account", accID, "messages", total)
	}
	return total, nil
}

// accountUsable reports whether accID exists and is active.
func (s *Service) accountUsable(ctx context.Context, accID string) (bool, error) {
	rec, err := s.Accounts.Get(ctx, s.DB, accID)
	switch {
	case errors.Is(err, provideraccounts.ErrNotFound):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("messaging: load account: %w", err)
	}
	return rec.Status == provideraccounts.StatusActive, nil
}

func (s *Service) sweepOrphans(ctx context.Context, now time.Time) error {
	rows, err := s.DB.Query(ctx, `SELECT `+messageCols+` FROM messages WHERE status = ANY($1)
		AND coalesce(not_before, status_at) < $2 ORDER BY request_id, seq LIMIT $3`,
		readyStatuses, now.Add(-OrphanAfter), sweepBatch)
	if err != nil {
		return fmt.Errorf("messaging: sweep orphans: %w", err)
	}
	msgs, err := scanMessages(rows)
	if err != nil || len(msgs) == 0 {
		return err
	}
	type key struct{ req, acc string }
	groups := map[key][]*Message{}
	var order []key
	for _, m := range msgs {
		k := key{m.RequestID, m.AccountID}
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], m)
	}
	for _, k := range order {
		group := groups[k]
		if !group[0].Live {
			var params []river.InsertManyParams
			for _, ch := range chunkMsgs(group, JobBatchSize) {
				params = append(params, sandboxJob(idsOf(ch), nil))
			}
			if _, err := s.Jobs.InsertMany(ctx, params); err != nil {
				return err
			}
			continue
		}
		rec, err := s.Accounts.Get(ctx, s.DB, k.acc)
		usable := err == nil && rec.Status == provideraccounts.StatusActive
		if err != nil && !errors.Is(err, provideraccounts.ErrNotFound) {
			return err
		}
		if usable {
			var params []river.InsertManyParams
			for _, ch := range chunkMsgs(group, JobBatchSize) {
				params = append(params, submitJob(k.acc, idsOf(ch), group[0].Class, nil))
			}
			if _, err := s.Jobs.InsertMany(ctx, params); err != nil {
				return err
			}
			continue
		}
		req, err := getRequest(ctx, s.DB, k.req)
		if err != nil {
			return err
		}
		pe := &providers.Error{Class: providers.ClassAccountBlocked, Scope: providers.ScopeAccount,
			Code: "messaging.account_unavailable", Message: "provider account disabled or deleted"}
		if err := s.failBeforeSubmit(ctx, nil, false, req, group, k.acc, pe, false); err != nil {
			return err
		}
	}
	s.Log.InfoContext(ctx, "orphaned messages re-enqueued", "count", len(msgs))
	return nil
}

// SandboxWorker simulates sandbox (sk_test_) messages: no provider, no
// money. Every claimed message goes SUBMITTED then DELIVERED, with the same
// timeline events and webhooks as live traffic.
type SandboxWorker struct {
	river.WorkerDefaults[SandboxArgs]
	S *Service
}

// Work implements river.Worker.
func (w *SandboxWorker) Work(ctx context.Context, job *river.Job[SandboxArgs]) error {
	s := w.S
	return db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		msgs, err := lockMessages(ctx, tx, job.Args.MessageIDs)
		if err != nil {
			return err
		}
		u := s.newUOW(tx)
		var deferred []string
		var deferAt time.Time
		batch := "sandbox-" + ids.NewString()
		var reqClass *Request
		for _, m := range msgs {
			if m.Live || !isReady(m.Status) || notYet(m, u.now) {
				continue
			}
			// Like live traffic: a tenant suspended or closed since intake
			// sends nothing, not even simulated.
			canSend, err := u.canSend(ctx, m.TenantID)
			if err != nil {
				return err
			}
			if !canSend {
				if err := u.finish(ctx, m, providers.StatusFailed, "sandbox", errTenantInactive()); err != nil {
					return err
				}
				continue
			}
			if reqClass == nil || reqClass.ID != m.RequestID {
				if reqClass, err = getRequest(ctx, tx, m.RequestID); err != nil {
					return err
				}
			}
			w, err := s.windowFor(ctx, tx, reqClass)
			if err != nil {
				return err
			}
			if w != nil && !w.open {
				if err := u.toDeferred(ctx, m, w.next, "window"); err != nil {
					return err
				}
				deferred, deferAt = append(deferred, m.ID), w.next
				continue
			}
			steps := []providers.Status{providers.StatusSubmitting, providers.StatusSubmitted, providers.StatusDelivered}
			if m.Status != providers.StatusQueued {
				steps = append([]providers.Status{providers.StatusQueued}, steps...)
			}
			m.BatchRef = batch
			for _, st := range steps {
				if err := u.move(ctx, m, st, "sandbox", "sandbox."+string(st), ""); err != nil {
					return err
				}
			}
			m.NotBefore = nil
			if err := saveMessage(ctx, tx, m, u.now); err != nil {
				return err
			}
		}
		if err := u.flush(ctx); err != nil {
			return err
		}
		if len(deferred) > 0 {
			var params []river.InsertManyParams
			for _, ch := range chunkIDs(deferred, JobBatchSize) {
				params = append(params, sandboxJob(ch, &deferAt))
			}
			if _, err := s.Jobs.InsertManyTx(ctx, tx, params); err != nil {
				return err
			}
		}
		return completeTx(ctx, tx, job)
	})
}
