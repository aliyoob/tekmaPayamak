package providers

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrorClass says what to do over time about a failed provider call (or one
// failed recipient): retry, defer, never retry, or wait for an operator.
// ErrorScope, carried next to it, says what is broken, so the router knows
// where to fail over and which circuit breaker to trip.
type ErrorClass string

const (
	// ClassPermanent: retrying the same thing on the same route can never
	// succeed. With ScopeRequest/ScopeRecipient the request itself is wrong
	// (bad params, filtered content): fail the messages everywhere with
	// Error.FinalStatus. With a route scope (sender_line, template,
	// capability, account) only this route cannot do it: fail over to
	// another eligible route and fail the messages only when none is left.
	ClassPermanent ErrorClass = "permanent"
	// ClassTransient: temporary upstream problem; retry with backoff on the
	// same route (OTP may fail over immediately instead).
	ClassTransient ErrorClass = "transient"
	// ClassAccountBlocked: our upstream account, line, template mapping,
	// token, IP or credit is the problem. Open the circuit breaker at the
	// error's scope (whole account only for ScopeAccount), alert ops, fail
	// over.
	ClassAccountBlocked ErrorClass = "account_blocked"
	// ClassOutsideWindow: upstream refuses this time of day. Defer to the
	// next allowed window (SUBMITTING → DEFERRED); not a failure.
	ClassOutsideWindow ErrorClass = "outside_window"
	// ClassRateLimited: slow down; retry after RetryAfter.
	ClassRateLimited ErrorClass = "rate_limited"
	// ClassAmbiguous: the request may have been executed (e.g. timeout
	// after sending). Never auto-retry on a non-idempotent provider.
	ClassAmbiguous ErrorClass = "ambiguous"
)

// ErrorScope is what a failure is about. The router keys circuit breakers
// and failover decisions on (account, scope, the request's sender line or
// template), never on provider-specific codes.
type ErrorScope string

const (
	// ScopeRequest: the request content or parameters (filtered text,
	// malformed params, our chunker's limits). Another route would fail too.
	ScopeRequest ErrorScope = "request"
	// ScopeRecipient: one destination number (invalid, blacklisted). Used on
	// RecipientResult.Err; never trips a breaker.
	ScopeRecipient ErrorScope = "recipient"
	// ScopeSenderLine: the request's sender line on this account (invalid,
	// inactive, expired — PishgamRayan 17–19). Break (account, line) only,
	// fail over to other accounts that carry the line, and let the lines
	// module mark the line.
	ScopeSenderLine ErrorScope = "sender_line"
	// ScopeTemplate: the request's provider-side template on this account
	// (PishgamRayan 31 "otpId not found", 29 when our own param check
	// passed). Break (account, template); fail over to a route where the
	// template is mapped or the rendered text can be sent.
	ScopeTemplate ErrorScope = "template"
	// ScopeCapability: this account cannot perform this kind of operation
	// (voice not enabled on the line — PishgamRayan 40, method forbidden —
	// 62, unsupported SubmitKind). Break (account, operation); fail over.
	ScopeCapability ErrorScope = "capability"
	// ScopeAccount: the whole upstream account (token, IP allowlist, user
	// expired, provider credit — PishgamRayan 8–11, 13–16, 33–35, 39, 66).
	// Break the account; fail over.
	ScopeAccount ErrorScope = "account"
)

// Valid reports whether s is a known scope. The zero value is not valid;
// read it through Error.EffectiveScope.
func (s ErrorScope) Valid() bool {
	switch s {
	case ScopeRequest, ScopeRecipient, ScopeSenderLine, ScopeTemplate, ScopeCapability, ScopeAccount:
		return true
	}
	return false
}

// Error is the only error type adapters return from contract methods.
type Error struct {
	Class ErrorClass
	// Scope is what the failure is about; zero means the class default
	// (see EffectiveScope). Adapters should always set it.
	Scope   ErrorScope
	Code    string // namespaced provider code, e.g. "pishgamrayan.66"
	Message string // human-readable (may be Persian, from provider); never a full phone number
	// Status is the final status for the affected messages when the core
	// gives up because of this error. Adapters set it for permanent errors
	// with a precise meaning, e.g. StatusRejectedContent for filtered text
	// (PishgamRayan 5, 6, 57) or StatusRejectedBlacklist when every
	// recipient was blacklisted (22). It must be a final rejection status
	// (Status.IsRejection, not CANCELED). Zero means FinalStatus's default.
	Status     Status
	RetryAfter time.Duration
	Err        error // underlying cause
}

func (e *Error) Error() string {
	s := fmt.Sprintf("provider %s/%s error %s", e.Class, e.EffectiveScope(), e.Code)
	if e.Message != "" {
		s += ": " + e.Message
	}
	if e.Err != nil {
		s += ": " + e.Err.Error()
	}
	return s
}

func (e *Error) Unwrap() error { return e.Err }

// EffectiveScope returns Scope, or the class default when Scope is unset:
// ScopeRequest for ClassPermanent, ScopeAccount for every other class.
func (e *Error) EffectiveScope() ErrorScope {
	if e.Scope != "" {
		return e.Scope
	}
	if e.Class == ClassPermanent {
		return ScopeRequest
	}
	return ScopeAccount
}

// RouteIndependent reports whether no other route can succeed either:
// ClassPermanent about the request or the recipient. The core then
// finalises the affected messages with FinalStatus instead of failing over.
// Every other error is route-specific (retry, defer or fail over).
func (e *Error) RouteIndependent() bool {
	if e.Class != ClassPermanent {
		return false
	}
	s := e.EffectiveScope()
	return s == ScopeRequest || s == ScopeRecipient
}

// FinalStatus is the status the core records when it gives up on the
// affected messages because of e (route-independent error, or every
// eligible route exhausted): Status when set, StatusFailedProvider for
// ClassAccountBlocked (an upstream account problem), StatusFailed
// otherwise. The core never parses Code to choose it.
func (e *Error) FinalStatus() Status {
	if e.Status != "" {
		return e.Status
	}
	if e.Class == ClassAccountBlocked {
		return StatusFailedProvider
	}
	return StatusFailed
}

// AsError extracts *Error from err. Errors that are not *Error are treated
// conservatively: context cancellation/deadline become ClassAmbiguous (the
// request may already be in flight), anything else ClassTransient.
// Adapters should not rely on this and should classify themselves.
func AsError(err error) *Error {
	if err == nil {
		return nil
	}
	var pe *Error
	if errors.As(err, &pe) {
		return pe
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return &Error{Class: ClassAmbiguous, Scope: ScopeAccount, Code: "context", Err: err}
	}
	return &Error{Class: ClassTransient, Scope: ScopeAccount, Code: "unclassified", Err: err}
}

// Retryable reports whether the same request may be retried on the same
// route given the provider's idempotency.
func (e *Error) Retryable(idempotent bool) bool {
	switch e.Class {
	case ClassTransient, ClassRateLimited:
		return true
	case ClassAmbiguous:
		return idempotent
	}
	return false
}
