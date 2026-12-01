package smpp

import (
	"fmt"
	"time"

	"github.com/linxGnu/gosmpp/data"

	"tekmapayamak/internal/providers"
)

// Error codes of the *providers.Error values this adapter returns. They are
// stable (metrics, alerts, tests match on them).
const (
	CodeNotBound    = "smpp.not_bound"    // no bind can transmit; nothing was sent
	CodeBindFailed  = "smpp.bind_failed"  // the SMSC refused our credentials; nothing was sent
	CodeClosed      = "smpp.closed"       // the adapter is closing/closed; nothing was sent
	CodeThrottled   = "smpp.throttled"    // ESME_RTHROTTLED / ESME_RMSGQFUL or our own backoff window
	CodeCancelled   = "smpp.cancelled"    // the caller's context ended before the PDU was sent
	CodeNoResponse  = "smpp.no_response"  // submit_sm sent, no submit_sm_resp in time (or the bind dropped)
	CodePartial     = "smpp.partial"      // some segments accepted, others refused or unanswered
	CodeEncoding    = "smpp.encoding"     // the body or an address cannot be encoded
	CodeStatusParam = "smpp.status."      // prefix: "smpp.status.0x0000000B" for a submit_sm_resp error
)

// statusCode renders a command_status as an Error.Code / RawCode.
func statusCode(s data.CommandStatusType) string {
	return fmt.Sprintf("%s0x%08X", CodeStatusParam, uint32(s))
}

// throttleBackoff bounds the pause after a throttling response.
const (
	throttleMinBackoff = time.Second
	throttleMaxBackoff = 30 * time.Second
)

// isThrottle reports the "slow down" statuses.
func isThrottle(s data.CommandStatusType) bool {
	return s == data.ESME_RTHROTTLED || s == data.ESME_RMSGQFUL
}

// classifySubmitStatus maps a non-zero submit_sm_resp command_status (the
// SMSC refused the PDU, so it was not sent) to the recipient's outcome and
// error. Operator-specific codes (0x0400..0x04FF) and unknown codes are
// treated as transient on this route until an operator contract documents
// them (docs/handoff/smpp.md).
func classifySubmitStatus(s data.CommandStatusType, retryAfter time.Duration) (providers.Outcome, *providers.Error) {
	code := statusCode(s)
	msg := s.String()
	switch s {
	case data.ESME_RTHROTTLED, data.ESME_RMSGQFUL:
		return providers.OutcomeRetry, &providers.Error{
			Class: providers.ClassRateLimited, Scope: providers.ScopeAccount,
			Code: code, Message: msg, RetryAfter: retryAfter,
		}
	case data.ESME_RINVDSTADR:
		// The number itself: another route would refuse it too.
		return providers.OutcomeRejected, &providers.Error{
			Class: providers.ClassPermanent, Scope: providers.ScopeRecipient,
			Code: code, Message: msg, Status: providers.StatusRejectedInvalid,
		}
	case data.ESME_RINVMSGLEN:
		// Message too long for this SMSC; our splitting matches the
		// standard limits, so this is the route's limit, not the text's.
		return providers.OutcomeRetry, &providers.Error{
			Class: providers.ClassAccountBlocked, Scope: providers.ScopeCapability,
			Code: code, Message: msg,
		}
	case data.ESME_RINVSRCADR:
		// Our sender line is not provisioned on this SMSC account.
		return providers.OutcomeRetry, &providers.Error{
			Class: providers.ClassAccountBlocked, Scope: providers.ScopeSenderLine,
			Code: code, Message: msg,
		}
	case data.ESME_RINVSRCTON, data.ESME_RINVSRCNPI, data.ESME_RINVDSTTON, data.ESME_RINVDSTNPI,
		data.ESME_RINVESMCLASS, data.ESME_RINVSERTYP, data.ESME_RINVREGDLVFLG, data.ESME_RINVPRTFLG,
		data.ESME_RINVEXPIRY, data.ESME_RINVSCHED, data.ESME_RINVDFTMSGID, data.ESME_RINVCMDLEN,
		data.ESME_RINVCMDID, data.ESME_RINVSYSTYP, data.ESME_RPROVNOTALLWD,
		0x000000C0, 0x000000C1, 0x000000C2, 0x000000C3, 0x000000C4:
		// Our PDU does not suit this SMSC (TON/NPI, flags, TLVs): an
		// account configuration problem. Break the account, fail over.
		return providers.OutcomeRetry, &providers.Error{
			Class: providers.ClassAccountBlocked, Scope: providers.ScopeAccount,
			Code: code, Message: msg,
		}
	case data.ESME_RINVBNDSTS, data.ESME_RBINDFAIL, data.ESME_RINVPASWD, data.ESME_RINVSYSID:
		return providers.OutcomeRetry, &providers.Error{
			Class: providers.ClassAccountBlocked, Scope: providers.ScopeAccount,
			Code: code, Message: msg,
		}
	}
	// ESME_RSYSERR, ESME_RSUBMITFAIL, vendor and unknown codes.
	return providers.OutcomeRetry, &providers.Error{
		Class: providers.ClassTransient, Scope: providers.ScopeAccount,
		Code: code, Message: msg,
	}
}

// receiptStatus maps a delivery receipt state to the unified status. The
// text form uses the SMPP 3.4 Appendix B stat values; the message_state
// TLV uses their numeric values. ok is false for an unknown state (the
// receipt is acknowledged and ignored).
func receiptStatus(stat string) (providers.Status, bool) {
	switch stat {
	case "DELIVRD", "DELIVERED", "2":
		return providers.StatusDelivered, true
	case "UNDELIV", "UNDELIVERABLE", "5", "DELETED", "4":
		return providers.StatusUndelivered, true
	case "EXPIRED", "3":
		return providers.StatusExpired, true
	case "REJECTD", "REJECTED", "8":
		return providers.StatusRejectedInvalid, true
	case "UNKNOWN", "7":
		return providers.StatusUnknown, true
	case "ENROUTE", "1", "ACCEPTD", "ACCEPTED", "6", "SCHEDULED", "0":
		// In the operator network, not final.
		return providers.StatusSentToOperator, true
	}
	return "", false
}
