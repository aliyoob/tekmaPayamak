package messaging

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/tenant"
)

var (
	// ErrNotFound: unknown (or another tenant's) request or message.
	ErrNotFound = errors.New("messaging: not found")
	// ErrTransition: the lifecycle (providers.CanTransition) forbids a
	// status change. It indicates a bug when it escapes a worker.
	ErrTransition = errors.New("messaging: status transition not allowed")
	// ErrTooEarly: a provider report arrived for a message that is not yet
	// SUBMITTED (a push DLR racing the submit worker). Retry later.
	ErrTooEarly = errors.New("messaging: provider report before submit completed")
)

// Webhook event types (same values as package webhooks).
const (
	EventMessageStatusChanged = "message.status_changed"
	EventInboundReceived      = "inbound.received"
)

// StatusEvent is the data of a message.status_changed webhook.
type StatusEvent struct {
	MessageID      string           `json:"messageId"`
	RequestID      string           `json:"requestId"`
	Recipient      string           `json:"recipient"`
	Status         providers.Status `json:"status"`
	PreviousStatus providers.Status `json:"previousStatus"`
	ErrorCode      string           `json:"errorCode,omitempty"`
	Sandbox        bool             `json:"sandbox"`
	At             time.Time        `json:"at"`
}

// customerVisible lists the statuses that produce a webhook. ACCEPTED,
// QUEUED and SUBMITTING are internal steps.
func customerVisible(s providers.Status) bool {
	switch s {
	case providers.StatusAccepted, providers.StatusQueued, providers.StatusSubmitting:
		return false
	}
	return true
}

// uow collects the side effects of status changes made in one database
// transaction: timeline events, webhooks, billing and DLR bookkeeping.
type uow struct {
	s       *Service
	tx      pgx.Tx
	now     time.Time
	events  []Event
	forget  []string
	tenants map[string]tenant.Tenant
}

func (s *Service) newUOW(tx pgx.Tx) *uow {
	return &uow{s: s, tx: tx, now: s.Clock.Now(), tenants: map[string]tenant.Tenant{}}
}

// move changes m's status (checked with providers.CanTransition), records
// the timeline event and the customer webhook. The caller saves m.
func (u *uow) move(ctx context.Context, m *Message, to providers.Status, source, raw, detail string) error {
	from := m.Status
	if !providers.CanTransition(from, to) {
		return fmt.Errorf("%w: %s → %s (message %s)", ErrTransition, from, to, m.ID)
	}
	m.Status, m.StatusAt = to, u.now
	if to == providers.StatusSubmitted && m.SubmittedAt == nil {
		t := u.now
		m.SubmittedAt = &t
	}
	if to.IsFinal() {
		t := u.now
		m.FinalAt = &t
		m.NotBefore = nil
		u.forget = append(u.forget, m.ID)
	}
	u.events = append(u.events, Event{MessageID: m.ID, From: from, To: to, Source: source, RawCode: raw, Detail: detail, At: u.now})
	if customerVisible(to) && u.s.Webhooks != nil {
		ev := StatusEvent{MessageID: m.ID, RequestID: m.RequestID, Recipient: m.MSISDN, Status: to,
			PreviousStatus: from, ErrorCode: m.ErrorCode, Sandbox: !m.Live, At: u.now}
		if err := u.s.Webhooks.Enqueue(ctx, u.tx, m.TenantID, EventMessageStatusChanged, "evt_"+ids.NewString(), ev); err != nil {
			return fmt.Errorf("messaging: webhook: %w", err)
		}
	}
	return nil
}

// note records a timeline entry without a status change (e.g. failover to
// another account while QUEUED).
func (u *uow) note(m *Message, source, detail string) {
	u.events = append(u.events, Event{MessageID: m.ID, From: m.Status, To: m.Status, Source: source, Detail: detail, At: u.now})
}

// flush writes the collected events and drops final messages from the DLR
// schedule. Call it once, before committing.
func (u *uow) flush(ctx context.Context) error {
	if err := insertEvents(ctx, u.tx, u.events); err != nil {
		return err
	}
	u.events = nil
	if len(u.forget) > 0 && u.s.DLR != nil {
		if err := u.s.DLR.Forget(ctx, u.tx, u.forget); err != nil {
			return err
		}
	}
	u.forget = nil
	return nil
}

func (u *uow) tenant(ctx context.Context, id string) (tenant.Tenant, error) {
	if t, ok := u.tenants[id]; ok {
		return t, nil
	}
	t, err := u.s.Tenants.Get(ctx, u.tx, id)
	if err != nil {
		return tenant.Tenant{}, fmt.Errorf("messaging: load tenant: %w", err)
	}
	u.tenants[id] = t
	return t, nil
}

// canSend reports whether tenant id may send now (Tenant.CanSend; a
// tenant that no longer exists may not).
func (u *uow) canSend(ctx context.Context, id string) (bool, error) {
	t, err := u.tenant(ctx, id)
	if errors.Is(err, tenant.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return t.CanSend(), nil
}

// settle applies the billing effect of m's current status (plan §8):
//
//   - SUBMITTED (unless pendingDLR), QUEUED_AT_PROVIDER, SENT_TO_OPERATOR,
//     DELIVERED: capture a held charge.
//   - UNDELIVERED, EXPIRED, UNKNOWN: capture, or — when the tenant has
//     RefundUndelivered — release a held charge / refund a captured one.
//   - rejections, FAILED, FAILED_PROVIDER, CANCELED: release / refund.
//   - anything else (AMBIGUOUS, QUEUED, DEFERRED…): nothing; the hold stays.
//
// Every ledger call carries a per-message ref, so a repeated settle (a
// polled and a pushed DLR) cannot charge twice.
func (u *uow) settle(ctx context.Context, m *Message, pendingDLR bool) error {
	if !m.Live || m.ChargeState == ChargeNone || m.HoldID == "" {
		return nil
	}
	st := m.Status
	switch {
	case st == providers.StatusSubmitted && pendingDLR:
		return nil
	case st == providers.StatusSubmitted, st == providers.StatusQueuedAtProvider,
		st == providers.StatusSentToOperator, st == providers.StatusDelivered:
		return u.capture(ctx, m)
	case st == providers.StatusUndelivered, st == providers.StatusExpired, st == providers.StatusUnknown:
		t, err := u.tenant(ctx, m.TenantID)
		if err != nil {
			return err
		}
		if !t.RefundUndelivered {
			return u.capture(ctx, m)
		}
		return u.giveBack(ctx, m)
	case st.IsRejection():
		return u.giveBack(ctx, m)
	}
	return nil
}

func (u *uow) capture(ctx context.Context, m *Message) error {
	if m.ChargeState != ChargeHeld {
		return nil
	}
	if m.Price.Gross() <= 0 {
		m.ChargeState = ChargeCaptured
		return nil
	}
	err := u.s.Ledger.Capture(ctx, u.tx, m.HoldID, m.Price, "msg:"+m.ID)
	switch {
	case err == nil:
		m.ChargeState = ChargeCaptured
	case errors.Is(err, billing.ErrHoldClosed):
		// The hold was closed under us (expiry or manual action): the
		// message went out but could not be charged. Keep going and leave a
		// trace for reconciliation.
		u.s.Log.ErrorContext(ctx, "capture on closed hold; message uncollected", "message", m.ID, "hold", m.HoldID)
		m.ChargeState = ChargeUncollected
	default:
		return fmt.Errorf("messaging: capture: %w", err)
	}
	return nil
}

// giveBack returns the message's charge to the tenant: a release while it
// is held, a refund once captured.
func (u *uow) giveBack(ctx context.Context, m *Message) error {
	gross := m.Price.Gross()
	switch m.ChargeState {
	case ChargeHeld:
		if gross > 0 {
			err := u.s.Ledger.Release(ctx, u.tx, m.HoldID, gross, "msg:"+m.ID)
			if err != nil && !errors.Is(err, billing.ErrHoldClosed) {
				return fmt.Errorf("messaging: release: %w", err)
			}
		}
		m.ChargeState = ChargeReleased
	case ChargeCaptured:
		if gross > 0 {
			if err := u.s.Ledger.Refund(ctx, u.tx, m.TenantID, m.Price, "msg:"+m.ID+":refund"); err != nil {
				return fmt.Errorf("messaging: refund: %w", err)
			}
		}
		m.ChargeState = ChargeRefunded
	}
	return nil
}

// finish moves m to a final status with the error that caused it, settles
// and saves it.
func (u *uow) finish(ctx context.Context, m *Message, to providers.Status, source string, pe *providers.Error) error {
	raw := ""
	if pe != nil {
		m.ErrorCode, m.ErrorMessage, raw = pe.Code, pe.Message, pe.Code
	}
	if err := u.move(ctx, m, to, source, raw, ""); err != nil {
		return err
	}
	if err := u.settle(ctx, m, false); err != nil {
		return err
	}
	return saveMessage(ctx, u.tx, m, u.now)
}
