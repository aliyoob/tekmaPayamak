package kyc

import (
	"errors"
	"strings"
	"time"
)

// Errors of the KYC flow; portalapi and kycadmin map them to the problem
// codes in the comments.
var (
	ErrNotFound            = errors.New("kyc: not found")                       // 404 not_found
	ErrInvalidNationalCode = errors.New("kyc: invalid national code")           // 422 invalid_national_code
	ErrInvalidBirthDate    = errors.New("kyc: invalid birth date")              // 422 invalid_birth_date
	ErrUnderAge            = errors.New("kyc: under age")                       // 422 under_age
	ErrInvalidPostalCode   = errors.New("kyc: invalid postal code")             // 422 postal_invalid
	ErrInvalidCompanyID    = errors.New("kyc: invalid company national id")     // 422 invalid_company_id
	ErrInProgress          = errors.New("kyc: checks in progress")              // 409 kyc_in_progress
	ErrAlreadyVerified     = errors.New("kyc: already verified")                // 409 kyc_already_verified
	ErrNotCompanyAccount   = errors.New("kyc: not a company account")           // 409 not_company_account
	ErrLevel1Required      = errors.New("kyc: level 1 required")                // 409 level1_required
	ErrInReview            = errors.New("kyc: case in review")                  // 409 kyc_in_review
	ErrLivenessUnavailable = errors.New("kyc: liveness check unavailable")      // 409 liveness_unavailable
	ErrLivenessPassed      = errors.New("kyc: liveness already passed")         // 409 liveness_passed
	ErrLivenessCompleted   = errors.New("kyc: liveness session completed")      // 409 liveness_completed
	ErrLivenessExpired     = errors.New("kyc: liveness session expired")        // 410 liveness_expired
	ErrInquiryUnavailable  = errors.New("kyc: inquiry unavailable")             // 409 inquiry_unavailable
	ErrUnsupportedFile     = errors.New("kyc: unsupported file")                // 422 unsupported_file
	ErrFileTooLarge        = errors.New("kyc: file too large")                  // 413 payload_too_large
	ErrDocumentLocked      = errors.New("kyc: document locked")                 // 409 document_locked
	ErrTooManyDocuments    = errors.New("kyc: too many documents")              // 409 too_many_documents
	ErrCommitmentSigned    = errors.New("kyc: commitment already signed")       // 409 commitment_signed
	ErrOTPUnavailable      = errors.New("kyc: one-time codes unavailable")      // 503 otp_unavailable
	ErrPostalInvalid       = errors.New("kyc: postal code not found")           // 422 postal_invalid
	ErrNothingToDecide     = errors.New("kyc: nothing to decide")               // 409 invalid_kyc_transition
	ErrInvalidDecision     = errors.New("kyc: invalid decision")                // 422 validation_failed
	ErrLegalNameRequired   = errors.New("kyc: legal name required")             // 422 legal_name_required
	ErrAlreadyReviewed     = errors.New("kyc: document already reviewed")       // 409 already_decided
	ErrMobileMismatch      = errors.New("kyc: code was sent to another mobile") // 401 invalid_code
)

// IncompleteError lists what a case still needs (409 kyc_incomplete, the
// missing step keys in detail).
type IncompleteError struct {
	Missing []string
}

func (e *IncompleteError) Error() string {
	return "kyc: incomplete: " + strings.Join(e.Missing, ", ")
}

// LimitError is a used-up allowance: Code kyc_attempts_exceeded (3 level-1
// attempts a day) or rate_limited (postal lookups, liveness sessions);
// 429 with Retry-After.
type LimitError struct {
	Code       string
	RetryAfter time.Duration
}

func (e *LimitError) Error() string {
	return "kyc: " + e.Code + ", retry after " + e.RetryAfter.String()
}

// Limit codes.
const (
	CodeAttemptsExceeded = "kyc_attempts_exceeded"
	CodeRateLimited      = "rate_limited"
)

// ProviderError is a synchronous inquiry (postal lookup, liveness) that
// failed temporarily at the provider (502 gateway_error).
type ProviderError struct{ Err *Error }

func (e *ProviderError) Error() string { return "kyc: provider: " + e.Err.Error() }
func (e *ProviderError) Unwrap() error { return e.Err }

// FourEyesError is a second approval by an admin who is not independent of
// the first (409 four_eyes_violation). Link is the iam.CredentialLink, or
// "same_admin".
type FourEyesError struct{ Link string }

func (e *FourEyesError) Error() string { return "kyc: four-eyes violation: " + e.Link }
