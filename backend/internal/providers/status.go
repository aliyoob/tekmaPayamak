package providers

// Status is the unified message lifecycle status shared by the messaging
// core, DLR handling and every adapter. Stored as text in the database.
//
// Lifecycle (docs/execution-plan.md §8; the full table is CanTransition):
//
//	ACCEPTED → (DEFERRED) → QUEUED → SUBMITTING → SUBMITTED
//	  → QUEUED_AT_PROVIDER → SENT_TO_OPERATOR → DELIVERED
//	                                         ↘ UNDELIVERED | EXPIRED | UNKNOWN
//	SUBMITTING ↘ FAILED | AMBIGUOUS | REJECTED_* | FAILED_PROVIDER
//	SUBMITTING ↘ QUEUED (retry / failover) | DEFERRED (outside window)
//	SUBMITTED… ↘ REJECTED_* | FAILED_PROVIDER (provider report)
//	ACCEPTED|QUEUED|DEFERRED ↘ CANCELED (only before SUBMITTING)
//	AMBIGUOUS ↘ provider report | FAILED | QUEUED (operator decision)
type Status string

const (
	StatusAccepted         Status = "ACCEPTED"
	StatusDeferred         Status = "DEFERRED" // waiting for an allowed sending window
	StatusQueued           Status = "QUEUED"
	StatusSubmitting       Status = "SUBMITTING"
	StatusSubmitted        Status = "SUBMITTED"
	StatusQueuedAtProvider Status = "QUEUED_AT_PROVIDER"
	StatusSentToOperator   Status = "SENT_TO_OPERATOR"
	StatusDelivered        Status = "DELIVERED"
	StatusUndelivered      Status = "UNDELIVERED"
	StatusExpired          Status = "EXPIRED"
	StatusUnknown          Status = "UNKNOWN"

	StatusRejectedBlacklist Status = "REJECTED_BLACKLIST"
	StatusRejectedContent   Status = "REJECTED_CONTENT"
	StatusRejectedSender    Status = "REJECTED_SENDER"
	StatusRejectedInvalid   Status = "REJECTED_INVALID" // bad number / params
	StatusFailedProvider    Status = "FAILED_PROVIDER"  // upstream account issue (e.g. no credit)

	// StatusFailed: the message permanently failed without being accepted
	// by any provider (our validation, no eligible route, or a permanent
	// whole-call error without a more precise Error.Status).
	StatusFailed    Status = "FAILED"
	StatusAmbiguous Status = "AMBIGUOUS" // may or may not have been sent
	StatusCanceled  Status = "CANCELED"
)

// IsFinal reports whether no further transitions are expected.
// AMBIGUOUS is not final: an operator resolves it manually.
func (s Status) IsFinal() bool {
	switch s {
	case StatusDelivered, StatusUndelivered, StatusExpired, StatusUnknown,
		StatusRejectedBlacklist, StatusRejectedContent, StatusRejectedSender,
		StatusRejectedInvalid, StatusFailedProvider, StatusFailed, StatusCanceled:
		return true
	}
	return false
}

// IsRejection reports statuses where the provider did not send the message
// (the customer is normally not charged; see billing policy).
func (s Status) IsRejection() bool {
	switch s {
	case StatusRejectedBlacklist, StatusRejectedContent, StatusRejectedSender,
		StatusRejectedInvalid, StatusFailedProvider, StatusFailed, StatusCanceled:
		return true
	}
	return false
}

// Valid reports whether s is a known status.
func (s Status) Valid() bool {
	switch s {
	case StatusAccepted, StatusDeferred, StatusQueued, StatusSubmitting, StatusSubmitted,
		StatusQueuedAtProvider, StatusSentToOperator, StatusDelivered, StatusUndelivered,
		StatusExpired, StatusUnknown, StatusRejectedBlacklist, StatusRejectedContent,
		StatusRejectedSender, StatusRejectedInvalid, StatusFailedProvider, StatusFailed,
		StatusAmbiguous, StatusCanceled:
		return true
	}
	return false
}

// Status groups used to build the transition table.
var (
	// providerRejections are final statuses a provider can report for a
	// message it refused (at submit or later by DLR).
	providerRejections = []Status{
		StatusRejectedBlacklist, StatusRejectedContent, StatusRejectedSender,
		StatusRejectedInvalid, StatusFailedProvider,
	}
	// deliveryFinals are final statuses of a message the provider accepted.
	deliveryFinals = []Status{StatusDelivered, StatusUndelivered, StatusExpired, StatusUnknown}
)

// transitions is the lifecycle table behind CanTransition: from → allowed
// targets. Final statuses have no entry.
var transitions = func() map[Status]map[Status]bool {
	t := map[Status]map[Status]bool{}
	allow := func(from Status, to ...Status) {
		if t[from] == nil {
			t[from] = map[Status]bool{}
		}
		for _, s := range to {
			t[from][s] = true
		}
	}
	// Before submit. FAILED covers our own pre-submit failures (no
	// eligible route, validation); CANCELED is a user cancel and is only
	// possible before SUBMITTING.
	allow(StatusAccepted, StatusDeferred, StatusQueued, StatusCanceled, StatusFailed)
	allow(StatusDeferred, StatusQueued, StatusCanceled, StatusFailed)
	allow(StatusQueued, StatusSubmitting, StatusDeferred, StatusCanceled, StatusFailed)

	// Submit outcomes: accepted (OutcomeAccepted/PendingDLR), retry or
	// failover (OutcomeRetry, transient whole-call error), outside the
	// sending window (PishgamRayan 12/56), ambiguous, permanent failure
	// (Error.FinalStatus, OutcomeRejected).
	allow(StatusSubmitting, StatusSubmitted, StatusQueued, StatusDeferred, StatusAmbiguous, StatusFailed)
	allow(StatusSubmitting, providerRejections...)

	// Provider reports (DLR poll/push). DLRs may skip intermediate states;
	// a provider-reported rejection may arrive late (billing refunds).
	allow(StatusSubmitted, StatusQueuedAtProvider, StatusSentToOperator)
	allow(StatusSubmitted, deliveryFinals...)
	allow(StatusSubmitted, providerRejections...)
	allow(StatusQueuedAtProvider, StatusSentToOperator)
	allow(StatusQueuedAtProvider, deliveryFinals...)
	allow(StatusQueuedAtProvider, providerRejections...)
	allow(StatusSentToOperator, deliveryFinals...)
	allow(StatusSentToOperator, providerRejections...)

	// AMBIGUOUS is resolved by a provider report, or by an operator who
	// decides it was not sent (FAILED) or re-sends it (QUEUED). Never
	// CANCELED: the message may have left.
	allow(StatusAmbiguous, StatusSubmitted, StatusQueuedAtProvider, StatusSentToOperator)
	allow(StatusAmbiguous, deliveryFinals...)
	allow(StatusAmbiguous, providerRejections...)
	allow(StatusAmbiguous, StatusFailed, StatusQueued)
	return t
}()

// CanTransition reports whether the lifecycle allows moving a message from
// from to to. It is the single transition table shared by messaging
// (submit, cancel, defer, retry, operator actions), dlr and billing, and
// matches docs/execution-plan.md §8:
//
//   - CANCELED only from ACCEPTED, QUEUED or DEFERRED (never once a submit
//     started, so a cancel racing a submit cannot refund a sent message —
//     do the cancel as a conditional UPDATE on these statuses);
//   - SUBMITTING may go back to QUEUED (retry/failover) or to DEFERRED
//     (outside the sending window);
//   - final statuses never change; from == to is not a transition.
//
// Unknown statuses never transition.
func CanTransition(from, to Status) bool {
	return transitions[from][to]
}

// providerReported lists the statuses a provider status update (DLR poll
// or push) may carry.
var providerReported = func() map[Status]bool {
	m := map[Status]bool{
		StatusSubmitted: true, StatusQueuedAtProvider: true, StatusSentToOperator: true,
	}
	for _, s := range deliveryFinals {
		m[s] = true
	}
	for _, s := range providerRejections {
		m[s] = true
	}
	return m
}()

// Supersedes reports whether a provider-reported status update next (a DLR
// from poll or push, or the provider's answer that resolves an AMBIGUOUS
// message) should replace the current status s. Late or out-of-order
// reports never move a message backwards, and final statuses are sticky.
//
// It is a narrowing of CanTransition to provider reports and is NOT the
// lifecycle guard for cancel, defer, retry or fail — use CanTransition for
// those. It is false while s is before SUBMITTED (ACCEPTED…SUBMITTING): a
// push DLR that races the submit worker must be retried by the sink, not
// dropped.
func (s Status) Supersedes(next Status) bool {
	return providerReported[next] && CanTransition(s, next)
}

// AggregateSegments returns the status to report for one recipient whose
// message went out as several segments (SMPP submit_sm PDUs), given each
// segment's latest status in segment order (see RecipientResult and
// StatusUpdate). final reports whether the result is a final status.
//
//   - While some segment is not final, the result is the least advanced
//     non-final segment status (SUBMITTED < QUEUED_AT_PROVIDER <
//     SENT_TO_OPERATOR) and final is false: a message is only as far as
//     its slowest segment.
//   - Once every segment is final, the result is DELIVERED when all are
//     DELIVERED, otherwise the worst final status by rank — provider
//     rejection (REJECTED_*, FAILED_PROVIDER) > UNDELIVERED > EXPIRED >
//     UNKNOWN > DELIVERED — the earliest segment winning a tie.
//
// Statuses a provider never reports count conservatively: FAILED and
// CANCELED (e.g. a segment recorded with Error.FinalStatus when the SMSC
// refused it) as FAILED_PROVIDER, and every other one ("" for no report
// yet, AMBIGUOUS for an unanswered submit_sm, unknown values) as SUBMITTED.
// The result is therefore always a status Supersedes accepts as a provider
// report. No segments yields ("", false).
func AggregateSegments(segments []Status) (agg Status, final bool) {
	if len(segments) == 0 {
		return "", false
	}
	var progress, worst Status
	for _, s := range segments {
		switch {
		case s == StatusFailed || s == StatusCanceled:
			s = StatusFailedProvider
		case !providerReported[s]:
			s = StatusSubmitted
		}
		if !s.IsFinal() {
			if progress == "" || progressRank[s] < progressRank[progress] {
				progress = s
			}
			continue
		}
		if worst == "" || finalRank(s) > finalRank(worst) {
			worst = s
		}
	}
	if progress != "" {
		return progress, false
	}
	return worst, true
}

// progressRank orders the non-final statuses a provider reports.
var progressRank = map[Status]int{
	StatusSubmitted: 0, StatusQueuedAtProvider: 1, StatusSentToOperator: 2,
}

// finalRank orders provider-reported final statuses from best to worst for
// AggregateSegments.
func finalRank(s Status) int {
	switch s {
	case StatusDelivered:
		return 0
	case StatusUnknown:
		return 1
	case StatusExpired:
		return 2
	case StatusUndelivered:
		return 3
	}
	return 4 // providerRejections
}
