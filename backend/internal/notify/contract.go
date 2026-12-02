package notify

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Errors of the one-time code flow.
var (
	// ErrInvalidCode: the code does not match (attempts are counted).
	ErrInvalidCode = errors.New("notify: invalid code")
	// ErrChallengeExpired: unknown, expired or consumed challenge, or one
	// of another purpose. A challenge locked by too many wrong codes
	// answers *RateLimitError until it expires.
	ErrChallengeExpired = errors.New("notify: challenge expired")
)

// RateLimitError is returned when a mobile, an IP or a challenge has used
// its allowance; the API answers 429 with Retry-After.
type RateLimitError struct{ RetryAfter time.Duration }

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("notify: rate limited, retry after %s", e.RetryAfter)
}

// Purpose of a one-time code. A code verifies only for its own purpose.
type Purpose string

const (
	PurposeSignup     Purpose = "signup"
	PurposeLogin      Purpose = "login"
	PurposeReset      Purpose = "reset"
	PurposeCommitment Purpose = "commitment" // KYC commitment letter signature
)

// Challenge is a code that was sent (or deliberately not sent, see OTP).
type Challenge struct {
	ID         string
	ExpiresIn  time.Duration
	ResendIn   time.Duration
	CodeLength int
}

// OTP sends and checks one-time SMS codes (plan §5): 5 digits, valid 2
// minutes, at most 5 wrong attempts per challenge, at most 5 codes per
// mobile and 20 per IP per hour. Codes are stored hashed and never logged.
type OTP interface {
	// Start creates a challenge for msisdn (canonical 989…) and sends the
	// code by system SMS. With send = false (login/reset for an unknown
	// mobile) it creates the same kind of challenge and counts the same
	// limits but sends nothing, so callers answer identically either way.
	Start(ctx context.Context, purpose Purpose, msisdn, ip string, send bool) (Challenge, error)
	// Verify checks code against the challenge. On success the challenge is
	// consumed and its msisdn returned. A challenge started with send =
	// false never verifies (ErrInvalidCode). After 5 wrong codes the
	// challenge is locked: *RateLimitError (API 429 too_many_attempts) until
	// a new code may be requested.
	Verify(ctx context.Context, challengeID string, purpose Purpose, code string) (msisdn string, err error)
}

// Kind of an in-panel notification (NotificationKind in the portal spec).
type Kind string

const (
	KindKYCVerified        Kind = "kyc_verified"
	KindKYCRejected        Kind = "kyc_rejected"
	KindKYCPending         Kind = "kyc_pending"
	KindLowBalance         Kind = "low_balance"
	KindPaymentPaid        Kind = "payment_paid"
	KindTopupApproved      Kind = "topup_approved"
	KindTopupRejected      Kind = "topup_rejected"
	KindTemplateApproved   Kind = "template_approved"
	KindTemplateRejected   Kind = "template_rejected"
	KindWebhookFailing     Kind = "webhook_failing"
	KindTicketAnswered     Kind = "ticket_answered"
	KindLineRequestUpdated Kind = "line_request_updated"
	KindInvitation         Kind = "invitation"
	KindLoginNewDevice     Kind = "login_new_device"
)

// Event is something to tell the members of an account about.
type Event struct {
	TenantID string
	// UserID limits the notification to one member; "" = every member whose
	// role may act on Kind (e.g. finance for money, owner/admin for KYC).
	UserID string
	Kind   Kind
	// Title (required) and Body are Persian, shown in the panel and used
	// as the SMS/email text when the member's preferences ask for it.
	Title string
	Body  string
	// Link is a portal path to open, e.g. "/kyc".
	Link string
}

// Notifier records in-panel notifications and sends SMS/email according to
// each member's preferences.
type Notifier interface {
	// Notify stores the notification with tx (the transaction that makes
	// the change it reports) and enqueues its SMS/email deliveries as River
	// jobs in the same transaction, so nothing is sent if tx rolls back.
	Notify(ctx context.Context, tx pgx.Tx, e Event) error
}

// Nop is a Notifier that records nothing (tests of other modules).
type Nop struct{}

// Notify does nothing.
func (Nop) Notify(context.Context, pgx.Tx, Event) error { return nil }
