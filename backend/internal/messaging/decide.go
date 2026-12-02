package messaging

import (
	"time"

	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/routing"
)

// MaxSameRouteAttempts bounds retries of a transient failure on one account
// before the message fails over (plan §5.1: at most 3 for bulk; OTP fails
// over at once).
const MaxSameRouteAttempts = 3

// action is what the submit worker does with one message after a call.
type action uint8

const (
	actAccept    action = iota + 1 // SUBMITTED, capture
	actPending                     // SUBMITTED, keep held until a DLR (provider dropped some)
	actFinal                       // final status, release
	actAmbiguous                   // AMBIGUOUS, hold stays for an operator
	actRetry                       // QUEUED again on the same account after delay
	actDefer                       // DEFERRED until the window opens / delay
	actFailover                    // QUEUED on the next candidate account (or final when none)
)

func (a action) String() string {
	return [...]string{"", "accept", "pending_dlr", "final", "ambiguous", "retry", "defer", "failover"}[a]
}

// decision is the outcome for one message.
type decision struct {
	act   action
	final providers.Status // actFinal
	err   *providers.Error
	delay time.Duration // actRetry, actDefer
	// trip: open the breaker of err's scope on this account (route-scoped
	// permanent and account-blocked errors).
	trip bool
	// transient: count a transient failure against the account breaker.
	transient bool
	// retryable: when failover finds no other account, retrying on the same
	// account is acceptable (transient / rate limited).
	retryable bool
	// ambiguous: the call may have gone out (actFailover of an OTP after an
	// AMBIGUOUS submit). The first attempt's refs are kept in the timeline,
	// and with no other account left the message becomes AMBIGUOUS, never
	// FAILED: a send that may have reached the provider is not released.
	ambiguous bool
}

// decideError classifies a whole-call error (or a per-recipient error) by
// Class and Scope, never by provider code.
func decideError(pe *providers.Error, class routing.TrafficClass, attempts int, idempotent bool) decision {
	d := decision{err: pe}
	switch {
	case pe.RouteIndependent():
		d.act, d.final = actFinal, pe.FinalStatus()
	case pe.Class == providers.ClassAmbiguous:
		return decideAmbiguous(pe, class, attempts, idempotent)
	case pe.Class == providers.ClassTransient || pe.Class == providers.ClassRateLimited:
		d.transient = pe.Class == providers.ClassTransient && pe.EffectiveScope() == providers.ScopeAccount
		d.retryable = true
		d.delay = retryDelay(pe, class, attempts)
		if class == routing.ClassOTP || attempts >= MaxSameRouteAttempts {
			d.act = actFailover
		} else {
			d.act = actRetry
		}
	case pe.Class == providers.ClassOutsideWindow:
		d.act, d.delay = actDefer, pe.RetryAfter
	case pe.Class == providers.ClassAccountBlocked:
		d.act, d.trip = actFailover, true
	default: // permanent, route-scoped (sender_line, template, capability, account)
		d.act, d.trip = actFailover, true
	}
	return d
}

// decideResult classifies one RecipientResult (already validated).
func decideResult(rr providers.RecipientResult, class routing.TrafficClass, attempts int, idempotent bool) decision {
	switch rr.Outcome {
	case providers.OutcomeAccepted:
		return decision{act: actAccept}
	case providers.OutcomePendingDLR:
		return decision{act: actPending}
	case providers.OutcomeRejected:
		if rr.Err.RouteIndependent() {
			return decision{act: actFinal, final: rr.Status, err: rr.Err}
		}
		d := decideError(rr.Err, class, attempts, idempotent)
		d.final = rr.Status // final status if no other route is left
		return d
	case providers.OutcomeRetry:
		d := decideError(rr.Err, class, attempts, idempotent)
		d.transient = false // one recipient never trips the account breaker
		return d
	case providers.OutcomeAmbiguous:
		return decideAmbiguous(rr.Err, class, attempts, idempotent)
	}
	return decision{act: actAmbiguous, err: &providers.Error{Class: providers.ClassAmbiguous,
		Scope: providers.ScopeRecipient, Code: "messaging.unknown_outcome"}}
}

// decideAmbiguous handles a submit whose outcome is unknown (timeout after
// the request was written, 5xx, undecodable answer). An idempotent call is
// retried on the same account. Otherwise bulk and transactional messages
// wait AMBIGUOUS for a provider report or an operator, but an OTP fails
// over at once to another route (plan §2): its code expires long before an
// operator could resolve it, and the user would rather get a second SMS
// than none. If no other route is left the OTP stays AMBIGUOUS.
func decideAmbiguous(pe *providers.Error, class routing.TrafficClass, attempts int, idempotent bool) decision {
	switch {
	case idempotent && attempts < MaxSameRouteAttempts:
		return decision{act: actRetry, err: pe, delay: retryDelay(pe, class, attempts)}
	case class == routing.ClassOTP:
		return decision{act: actFailover, err: pe, ambiguous: true}
	}
	return decision{act: actAmbiguous, err: pe}
}

// retryDelay is RetryAfter when the provider gave one, else an exponential
// backoff (OTP retries fast).
func retryDelay(pe *providers.Error, class routing.TrafficClass, attempts int) time.Duration {
	if pe != nil && pe.RetryAfter > 0 {
		return pe.RetryAfter
	}
	if class == routing.ClassOTP {
		return 2 * time.Second
	}
	d := 10 * time.Second
	for i := 1; i < attempts && d < 10*time.Minute; i++ {
		d *= 2
	}
	return min(d, 10*time.Minute)
}

// chunk splits msgs into provider calls that respect caps: at most
// MaxRecipientsPerCall recipients and MaxTotalParts parts per call (0 = no
// limit), and every MSISDN at most once per call (a repeated number goes to
// another call). A message whose own parts exceed MaxTotalParts can never
// be sent through this account and is returned in tooBig.
func chunk(msgs []*Message, caps providers.Capabilities) (calls [][]*Message, tooBig []*Message) {
	type call struct {
		msgs  []*Message
		parts int
		seen  map[string]bool
	}
	var open []*call
	for _, m := range msgs {
		p := max(m.Parts, 1)
		if caps.MaxTotalParts > 0 && p > caps.MaxTotalParts {
			tooBig = append(tooBig, m)
			continue
		}
		var dst *call
		for _, c := range open {
			if caps.MaxRecipientsPerCall > 0 && len(c.msgs) >= caps.MaxRecipientsPerCall {
				continue
			}
			if caps.MaxTotalParts > 0 && c.parts+p > caps.MaxTotalParts {
				continue
			}
			if c.seen[m.MSISDN] {
				continue
			}
			dst = c
			break
		}
		if dst == nil {
			dst = &call{seen: map[string]bool{}}
			open = append(open, dst)
		}
		dst.msgs = append(dst.msgs, m)
		dst.parts += p
		dst.seen[m.MSISDN] = true
	}
	for _, c := range open {
		calls = append(calls, c.msgs)
	}
	return calls, tooBig
}
