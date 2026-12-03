package kyc

import (
	"context"
	"errors"
	"fmt"
	"time"

	"tekmapayamak/internal/platform/jalali"
	"tekmapayamak/internal/platform/money"
)

// Inquiry layer (docs/customer-panel-plan.md §4.6). Like the SMS provider
// contract, one small interface every adapter implements and optional
// interfaces for the inquiries it offers. The service type-asserts them;
// a missing inquiry means that check cannot run automatically and the case
// goes to manual review.
//
// Every method returns either a result or an *Error (wrap others with
// AsError): Class says what to do over time, Reason what the customer is
// told. Adapters never log national codes, mobiles or raw responses.

// Inquirer is an identity inquiry adapter (jibit, zibal, the fake).
type Inquirer interface {
	// Kind is the adapter name recorded with every check (kyc_checks.provider).
	Kind() string
}

// CivilRegistryInquirer looks a person up in the civil registry (ثبت احوال).
type CivilRegistryInquirer interface {
	// PersonIdentity returns the registered identity of nationalCode when
	// birthDate matches the registry. No such person, or a birth date that
	// does not match, is a ClassPermanent error with ReasonInvalidNationalCode
	// or ReasonIdentityMismatch.
	PersonIdentity(ctx context.Context, nationalCode string, birthDate jalali.Date) (Person, error)
}

// ShahkarInquirer matches a mobile number with a national code (شاهکار).
type ShahkarInquirer interface {
	// MobileOwnership reports whether msisdn (canonical 989…) is registered
	// to nationalCode.
	MobileOwnership(ctx context.Context, nationalCode, msisdn string) (Match, error)
}

// LegalEntityInquirer looks a company up in the legal entities registry.
type LegalEntityInquirer interface {
	// Company returns the registered company; an unknown id is a
	// ClassPermanent error with ReasonCompanyNotFound.
	Company(ctx context.Context, nationalID string) (Company, error)
}

// SignatoryInquirer is optional for LegalEntityInquirer adapters whose
// provider answers "is this person a signatory of this company" directly
// (instead of listing Company.Signatories).
type SignatoryInquirer interface {
	IsSignatory(ctx context.Context, companyNationalID, nationalCode string) (Match, error)
}

// PostalInquirer resolves a postal code to an address.
type PostalInquirer interface {
	// PostalAddress returns the address; an unknown code is a
	// ClassPermanent error with ReasonPostalInvalid.
	PostalAddress(ctx context.Context, postalCode string) (Address, error)
}

// BankAccountInquirer matches an IBAN (شبا) with a national code.
type BankAccountInquirer interface {
	IBANOwnership(ctx context.Context, iban, nationalCode string) (Match, error)
}

// LivenessVerifier runs a liveness check (selfie video against the
// registry photo).
type LivenessVerifier interface {
	// StartSession opens a session for the person; the customer records the
	// session's phrase.
	StartSession(ctx context.Context, nationalCode string, birthDate jalali.Date) (Session, error)
	// Result returns the outcome of a session (LivenessPending until the
	// provider has decided).
	Result(ctx context.Context, sessionID string) (LivenessResult, error)
}

// LivenessMediaSubmitter is optional for LivenessVerifier adapters that
// receive the recording from us (rather than from the browser directly).
// The service calls it before Result.
type LivenessMediaSubmitter interface {
	SubmitMedia(ctx context.Context, sessionID, contentType string, media []byte) error
}

// CostReporter is optional: the price of one inquiry of a kind, recorded
// in kyc_checks.cost for the cost report (plan §14.1). Without it the cost
// is 0.
type CostReporter interface {
	Cost(kind CheckKind) money.Rial
}

// CheckKind is an inquiry kind (kyc_checks.kind).
type CheckKind string

const (
	CheckCivilRegistry CheckKind = "civil_registry"
	CheckShahkar       CheckKind = "shahkar"
	CheckLegalEntity   CheckKind = "legal_entity"
	CheckSignatory     CheckKind = "signatory"
	CheckPostal        CheckKind = "postal"
	CheckIBAN          CheckKind = "iban"
	CheckLiveness      CheckKind = "liveness"
)

// Person is a civil registry identity.
type Person struct {
	FirstName  string
	LastName   string
	FatherName string
	// Alive is false for a deceased person (the service rejects with
	// ReasonDeceased).
	Alive bool
}

// FullName is "first last".
func (p Person) FullName() string {
	switch {
	case p.FirstName == "":
		return p.LastName
	case p.LastName == "":
		return p.FirstName
	}
	return p.FirstName + " " + p.LastName
}

// Match is the answer of a matching inquiry.
type Match struct {
	Matched bool
}

// CompanyStatus is the registry status of a company.
type CompanyStatus string

const (
	CompanyActive      CompanyStatus = "active"
	CompanyDissolved   CompanyStatus = "dissolved"
	CompanyLiquidating CompanyStatus = "liquidating"
	CompanyUnknown     CompanyStatus = "unknown"
)

// Company is a legal entities registry record.
type Company struct {
	NationalID         string
	Name               string
	RegistrationNumber string
	RegisteredAt       time.Time
	Status             CompanyStatus
	EconomicCode       string
	Address            string
	PostalCode         string
	// Signatories are the people who may sign for the company (board
	// members, CEO), when the provider lists them.
	Signatories []Signatory
}

// Signatory is a person who signs for a company.
type Signatory struct {
	NationalCode string
	Name         string
	Position     string
}

// Address is a postal address.
type Address struct {
	PostalCode string `json:"postalCode"`
	Province   string `json:"province"`
	City       string `json:"city"`
	Line       string `json:"line"`
}

// String is the address on one line (invoices).
func (a Address) String() string {
	s := a.Province
	if a.City != "" && a.City != a.Province {
		if s != "" {
			s += "، "
		}
		s += a.City
	}
	if a.Line != "" {
		if s != "" {
			s += "، "
		}
		s += a.Line
	}
	return s
}

// Session is a started liveness session.
type Session struct {
	ID        string
	Phrase    string // Persian digits/words to read aloud
	ExpiresAt time.Time
}

// LivenessStatus is the outcome of a liveness session.
type LivenessStatus string

const (
	LivenessPending LivenessStatus = "pending"
	LivenessPassed  LivenessStatus = "passed"
	LivenessFailed  LivenessStatus = "failed"
)

// LivenessResult is the provider's decision.
type LivenessResult struct {
	Status LivenessStatus
	Reason Reason // for LivenessFailed (default ReasonLivenessFailed)
}

// ErrorClass says what to do about a failed inquiry over time.
type ErrorClass string

const (
	// ClassTemporary: the provider is unavailable (timeout, 5xx, rate
	// limit, our credit). Retry later with backoff (or a backup provider);
	// never reject the customer for it.
	ClassTemporary ErrorClass = "temporary"
	// ClassPermanent: the inquiry answered and the answer is final for this
	// input (e.g. no such national code). Reason says why.
	ClassPermanent ErrorClass = "permanent"
	// ClassReview: the provider cannot decide automatically; a person must
	// review the case (manual queue).
	ClassReview ErrorClass = "review"
)

// Error is the only error type adapters return from inquiry methods.
type Error struct {
	Class      ErrorClass
	Reason     Reason // customer-facing reason (ClassPermanent / ClassReview)
	Code       string // namespaced provider code, e.g. "jibit.NOT_FOUND"
	Message    string // never contains a national code or a phone number
	RetryAfter time.Duration
	Err        error
}

func (e *Error) Error() string {
	s := fmt.Sprintf("kyc inquiry %s error %s", e.Class, e.Code)
	if e.Reason != "" {
		s += " (" + string(e.Reason) + ")"
	}
	if e.Message != "" {
		s += ": " + e.Message
	}
	if e.Err != nil {
		s += ": " + e.Err.Error()
	}
	return s
}

func (e *Error) Unwrap() error { return e.Err }

// Temporary reports whether the inquiry should be retried later.
func (e *Error) Temporary() bool { return e.Class == ClassTemporary }

// AsError extracts *Error from err; any other error (network, context) is
// ClassTemporary with ReasonProviderUnavailable, so it is retried and never
// rejects the customer.
func AsError(err error) *Error {
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return &Error{Class: ClassTemporary, Reason: ReasonProviderUnavailable, Code: "unclassified", Err: err}
}
