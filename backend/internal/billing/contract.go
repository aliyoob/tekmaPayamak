// Package billing owns the double-entry ledger, wallets, holds, price
// lists and top-ups. Owner: core session (see CLAUDE.md).
//
// This file is the contract other modules (messaging, voice, smart) depend
// on. Implementations live in this package; consumers depend only on these
// interfaces so they can be developed and tested in parallel with fakes.
// A fake must follow the documented idempotency, hold-lifecycle and error
// rules exactly, or the two sides will disagree at integration.
package billing

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/platform/smsparts"
)

var (
	// ErrInsufficientFunds: Hold needs more than the wallet's Available.
	ErrInsufficientFunds = errors.New("billing: insufficient funds")
	// ErrHoldNotFound: the hold id is unknown (never a closed hold; see
	// ErrHoldClosed).
	ErrHoldNotFound = errors.New("billing: hold not found")
	// ErrHoldExceeded: a Capture or Release is larger than what remains on
	// the open hold. Nothing is posted.
	ErrHoldExceeded = errors.New("billing: capture/release exceeds remaining hold")
	// ErrHoldClosed: Capture or Release on a hold that was closed by
	// ReleaseRemaining, by expiry, or by full settlement. Nothing is posted.
	ErrHoldClosed = errors.New("billing: hold closed")
	// ErrRefConflict: the ref was already used in the same scope with
	// different arguments. This is a caller bug; retrying cannot succeed.
	ErrRefConflict = errors.New("billing: ref already used with different arguments")
	// ErrInvalidRequest: a non-positive amount, a negative Charge
	// component, or an empty tenant id or ref.
	ErrInvalidRequest = errors.New("billing: invalid request")
	// ErrNoPrice: no price list item matches a QuoteRequest.
	ErrNoPrice = errors.New("billing: no price configured")
)

// Channel is what is being sold.
type Channel string

const (
	ChannelSMS       Channel = "sms"
	ChannelOTP       Channel = "otp"
	ChannelVoiceTTS  Channel = "voice_tts"
	ChannelVoiceFile Channel = "voice_file"
	ChannelVoiceOTP  Channel = "voice_otp"
	ChannelSmart     Channel = "smart"
)

// Charge is a customer amount split for correct ledger posting: Net goes
// to revenue, VAT and Levy to their payable accounts. Every component is
// >= 0 and Gross() > 0 when passed to the Ledger. Gross = Net + VAT + Levy.
type Charge struct {
	Net  money.Rial // our revenue
	VAT  money.Rial // value-added tax payable
	Levy money.Rial // per-part government levy payable (e.g. 40 rial/part)
}

// Gross returns the total customer cost.
func (c Charge) Gross() money.Rial { return c.Net + c.VAT + c.Levy }

// HoldRequest reserves funds before sending.
type HoldRequest struct {
	TenantID string
	// Amount is the gross amount to reserve (> 0), normally the sum of
	// Quote.Charge.Gross() over the messages the hold covers.
	Amount money.Rial
	// Ref makes Hold idempotent; unique per tenant among holds, stable
	// across retries, e.g. "message_request:<uuid>". At most 200 bytes.
	Ref string
	// ExpiresAt (UTC) is when core's expiry job may release whatever is
	// left (best effort, shortly after). Zero = never expires. Use zero for
	// any hold that may cover a message ending AMBIGUOUS, and otherwise
	// pick a time after the last possible Capture: a Capture after expiry
	// fails with ErrHoldClosed. It is not compared on a replay: a Hold
	// repeating an applied Ref keeps the original hold and its original
	// ExpiresAt, so a retry may recompute it freely (see Ledger.Hold).
	ExpiresAt time.Time
}

// Balance of a tenant wallet.
type Balance struct {
	// Available may be spent by new holds.
	Available money.Rial
	// Held is the sum of what remains on the tenant's open holds.
	// Captured amounts have already left the wallet.
	Held money.Rial
}

// Ledger moves money between a tenant's wallet (available), its holds
// (reserved) and the platform's revenue, VAT and levy accounts, as balanced
// double-entry postings.
//
// # Transactions
//
// Every mutating method takes the caller's transaction, so the posting and
// the record of its ref commit or roll back together with the business
// change that caused them (message state, River job completion). If the
// caller's transaction rolls back, nothing happened and a retry with the
// same ref is applied afresh.
//
// # Concurrency
//
// Mutating methods lock the tenant's wallet row (SELECT … FOR UPDATE) in
// the caller's transaction; the lock is held until that transaction ends.
// Capture, Release and ReleaseRemaining lock the wallet of the hold's
// tenant. Keep these transactions short and touch one tenant per
// transaction (or lock tenants in ascending id order) to avoid deadlocks.
// Available never goes below zero.
//
// # Idempotency
//
// River runs jobs at least once, so every mutating call carries a ref that
// the caller derives from the business event and keeps stable across
// retries (e.g. "message:<id>:capture"). A ref is unique within its scope:
//
//   - Hold: per tenant, among that tenant's holds (HoldRequest.Ref).
//   - Capture, Release, ReleaseRemaining: per (hold, kind), where kind is
//     the method; the same ref may be used once for each kind.
//   - Refund: per tenant, among that tenant's refunds.
//
// Repeating a call whose ref was already applied in its scope, with the
// same arguments, is a no-op that returns the original result (Hold
// returns the existing hold id) and posts nothing, even if the hold has
// closed since. Repeating it with different arguments (amount, Charge
// split, tenant) returns ErrRefConflict.
//
// For Hold, the compared arguments are exactly HoldRequest.TenantID and
// Amount (TenantID also scopes the ref). ExpiresAt and any other field
// are ignored on a replay: the original hold, including its ExpiresAt, is
// kept and its id returned. The planned billing/billingtest conformance
// suite (docs/handoff/integrator.md) must cover this.
//
// Hold operations check, in order: ErrInvalidRequest, ErrHoldNotFound, a
// replayed ref (nil or ErrRefConflict), ErrHoldClosed, ErrHoldExceeded.
//
// # Hold lifecycle
//
// A hold is open from Hold until it is closed by ReleaseRemaining, by
// expiry (core's job calls ReleaseRemaining with ref "expiry" once a
// non-zero ExpiresAt has passed), or automatically when its captures plus
// releases reach its amount. Capture and Release on a closed hold return
// ErrHoldClosed; ReleaseRemaining on a closed hold is a no-op returning
// nil. Messages ending AMBIGUOUS keep their share of the hold open until an
// admin decides (plan §8), then the caller captures or releases it.
//
// There is deliberately no hold-less Debit: every charge is Hold then
// Capture.
//
// A River worker that moves money should also complete its job in the same
// transaction (river.JobCompleteTx). Refs stay mandatory: the same business
// event can still reach the ledger twice, e.g. through a polled and a pushed
// DLR, or through a job that completes outside the posting transaction.
type Ledger interface {
	// Hold moves req.Amount from Available to Held, all or nothing. It
	// returns ErrInsufficientFunds when Available < Amount. A replay of
	// req.Ref compares only TenantID and Amount and keeps the original
	// hold (ExpiresAt included); see Idempotency.
	Hold(ctx context.Context, tx pgx.Tx, req HoldRequest) (holdID string, err error)
	// Capture charges c.Gross() from the open hold, posting Net, VAT and
	// Levy to their accounts. The sum of captures and releases never
	// exceeds the hold amount (ErrHoldExceeded).
	Capture(ctx context.Context, tx pgx.Tx, holdID string, c Charge, ref string) error
	// Release returns amount (> 0) from the open hold to Available.
	Release(ctx context.Context, tx pgx.Tx, holdID string, amount money.Rial, ref string) error
	// ReleaseRemaining returns whatever is left on the hold to Available
	// and closes it.
	ReleaseRemaining(ctx context.Context, tx pgx.Tx, holdID string, ref string) error
	// Refund credits c.Gross() to the tenant's Available after a capture,
	// e.g. a late rejection DLR or a RefundUndelivered tenant. It reverses
	// Net, VAT and Levy from the same accounts, so the caller passes the
	// exact split it captured for the refunded message(s). The ledger does
	// not cross-check captures: never refund more than was captured. Works
	// whether or not the original hold is still open.
	Refund(ctx context.Context, tx pgx.Tx, tenantID string, c Charge, ref string) error
	// Balance reads the wallet as of q's snapshot, without locking. It is
	// not a reservation: use Hold to reserve.
	Balance(ctx context.Context, q db.Querier, tenantID string) (Balance, error)
}

// QuoteRequest prices one recipient's message.
type QuoteRequest struct {
	TenantID  string
	Channel   Channel
	Operator  msisdn.Operator
	Encoding  smsparts.Encoding
	Parts     int // parts per recipient (units for voice), >= 1
	LineClass lines.Class
	At        time.Time // price list effective time; zero = now
}

// Quote is the price for one recipient.
type Quote struct {
	UnitNet     money.Rial // net price per part (or per unit for voice)
	Charge      Charge     // total for this recipient (all parts)
	PriceListID string     // for audit
	// Cost is our expected purchase cost (provider_costs), for margin reports.
	Cost money.Rial
}

// Pricer computes customer prices.
type Pricer interface {
	// Quote prices r using the tenant's price list (its override, else
	// the default list) effective at r.At. It returns ErrNoPrice when no
	// item matches; it never posts anything.
	Quote(ctx context.Context, q db.Querier, r QuoteRequest) (Quote, error)
}
