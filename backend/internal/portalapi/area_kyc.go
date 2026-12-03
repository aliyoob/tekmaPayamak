package portalapi

// The kyc area: the kyc and wallet operations (kyc agent). Handlers live
// in kyc_handlers.go and wallet_handlers.go; this file holds the area, its
// constructor, the error mapping and the view converters.

import (
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/oapi-codegen/nullable"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"tekmapayamak/internal/app"
	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/kyc"
	"tekmapayamak/internal/notify"
	"tekmapayamak/internal/payments"
	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/portalapi/portalgen"
	"tekmapayamak/internal/tenant"
)

// kycArea holds the services of the kyc and wallet operations.
type kycArea struct {
	kyc     *kyc.Service
	pay     *payments.Service
	wallet  *billing.Wallet
	pricing *billing.Pricing
}

// newKycArea builds the area from the services wired in wire_kyc.go and,
// in dev/test with PAYMENT_GATEWAY=fake, mounts the fake gateway page
// (GET /portal/v1/_fake/gateway/{token}).
func newKycArea(s *Server, a *app.App) (*kycArea, error) {
	ks := a.KYC()
	if ks == nil || ks.KYC == nil || ks.Payments == nil {
		return nil, errors.New("portalapi: kyc services are not wired (wireKYC)")
	}
	area := &kycArea{kyc: ks.KYC, pay: ks.Payments, wallet: ks.Wallet, pricing: ks.Pricing}
	if ks.FakeGateway != nil && (a.Cfg.Env == config.EnvDev || a.Cfg.Env == config.EnvTest) {
		gw := ks.FakeGateway
		s.extraRoutes = append(s.extraRoutes, func(r chi.Router) { gw.Mount(r) })
	}
	return area, nil
}

// ---------------------------------------------------------------- errors

func kycProblem(status int, code, title string) *httpx.Error {
	return &httpx.Error{Status: status, Code: code, Title: title}
}

func kycField(code, title, field, fieldCode, msg string) *httpx.Error {
	e := httpx.Unprocessable(code, title)
	e.Fields = []httpx.FieldError{{Field: field, Code: fieldCode, Message: msg}}
	return e
}

// kycErr maps kyc, payments, billing and notify errors to the problem
// codes the spec documents; other errors pass through (500).
func kycErr(ctx context.Context, err error) error {
	var inc *kyc.IncompleteError
	var kl *kyc.LimitError
	var kp *kyc.ProviderError
	var pl *payments.LimitError
	var pg *payments.GatewayError
	var nrl *notify.RateLimitError
	var mbe *http.MaxBytesError
	var he *httpx.Error
	switch {
	case err == nil:
		return nil
	case errors.As(err, &he):
		return he
	case errors.As(err, &inc):
		e := httpx.Conflict("kyc_incomplete", "The case is not complete")
		e.Detail = "missing: " + strings.Join(inc.Missing, ", ")
		return e
	case errors.As(err, &kl):
		return tooMany(ctx, kl.Code, kl.RetryAfter)
	case errors.As(err, &pl):
		return tooMany(ctx, "rate_limited", pl.RetryAfter)
	case errors.As(err, &nrl):
		return tooMany(ctx, "too_many_attempts", nrl.RetryAfter)
	case errors.As(err, &kp), errors.As(err, &pg):
		return kycProblem(http.StatusBadGateway, "gateway_error", "The provider did not answer; try again shortly")
	case errors.As(err, &mbe), errors.Is(err, kyc.ErrFileTooLarge), errors.Is(err, payments.ErrFileTooLarge):
		return httpx.PayloadTooLarge(maxUploadFile)
	case errors.Is(err, kyc.ErrNotFound), errors.Is(err, payments.ErrNotFound), errors.Is(err, tenant.ErrNotFound),
		errors.Is(err, tenant.ErrDocumentNotFound):
		return httpx.NotFound("resource")
	case errors.Is(err, kyc.ErrInvalidNationalCode):
		return kycField("invalid_national_code", "Invalid national code", "nationalCode", "invalid_national_code", "check digit does not match")
	case errors.Is(err, kyc.ErrInvalidBirthDate):
		return kycField("invalid_birth_date", "Invalid birth date", "birthDate", "invalid_birth_date", "not a past Jalali date")
	case errors.Is(err, kyc.ErrUnderAge):
		return kycField("under_age", "Account holders must be 18 or older", "birthDate", "under_age", "younger than 18")
	case errors.Is(err, kyc.ErrInvalidPostalCode), errors.Is(err, kyc.ErrPostalInvalid):
		return kycField("postal_invalid", "Unknown postal code", "postalCode", "postal_invalid", "postal code not found")
	case errors.Is(err, kyc.ErrInvalidCompanyID):
		return kycField("invalid_company_id", "Invalid company national ID", "nationalId", "invalid_company_id", "check digit does not match")
	case errors.Is(err, kyc.ErrInProgress):
		return httpx.Conflict("kyc_in_progress", "Checks are running; wait for the result")
	case errors.Is(err, kyc.ErrAlreadyVerified):
		return httpx.Conflict("kyc_already_verified", "Already verified at this level")
	case errors.Is(err, kyc.ErrNotCompanyAccount):
		return httpx.Conflict("not_company_account", "Only company accounts register a company")
	case errors.Is(err, kyc.ErrLevel1Required):
		return httpx.Conflict("level1_required", "Complete level 1 first")
	case errors.Is(err, kyc.ErrInReview):
		return httpx.Conflict("kyc_in_review", "The case is waiting for review")
	case errors.Is(err, kyc.ErrLivenessUnavailable):
		return httpx.Conflict("liveness_unavailable", "Liveness check is not available; upload documents for review")
	case errors.Is(err, kyc.ErrLivenessPassed):
		return httpx.Conflict("liveness_passed", "Liveness already passed")
	case errors.Is(err, kyc.ErrLivenessCompleted):
		return httpx.Conflict("liveness_completed", "This liveness session is already completed")
	case errors.Is(err, kyc.ErrLivenessExpired):
		return kycProblem(http.StatusGone, "liveness_expired", "The liveness session expired; start a new one")
	case errors.Is(err, kyc.ErrInquiryUnavailable):
		return httpx.Conflict("inquiry_unavailable", "Automatic inquiries are not available")
	case errors.Is(err, kyc.ErrUnsupportedFile), errors.Is(err, payments.ErrUnsupportedFile):
		return httpx.Unprocessable("unsupported_file", "Unsupported file type")
	case errors.Is(err, kyc.ErrDocumentLocked):
		return httpx.Conflict("document_locked", "The document is accepted or under review")
	case errors.Is(err, kyc.ErrTooManyDocuments):
		return httpx.Conflict("too_many_documents", "Too many documents; remove some first")
	case errors.Is(err, kyc.ErrCommitmentSigned):
		return httpx.Conflict("commitment_signed", "The commitment letter is already signed")
	case errors.Is(err, kyc.ErrOTPUnavailable):
		return kycProblem(http.StatusServiceUnavailable, "otp_unavailable", "One-time codes are unavailable; try again later")
	case errors.Is(err, kyc.ErrMobileMismatch), errors.Is(err, notify.ErrInvalidCode):
		return kycProblem(http.StatusUnauthorized, "invalid_code", "Wrong code")
	case errors.Is(err, notify.ErrChallengeExpired):
		return kycProblem(http.StatusUnauthorized, "challenge_expired", "The code expired; request a new one")
	case errors.Is(err, kyc.ErrInvalidDecision), errors.Is(err, payments.ErrInvalidInput):
		return httpx.Unprocessable("validation_failed", "Validation failed")
	case errors.Is(err, payments.ErrGatewayUnavailable):
		return httpx.Conflict("gateway_unavailable", "Online payment is not available; report a bank transfer instead")
	case errors.Is(err, payments.ErrKYCRequired):
		return httpx.Conflict("kyc_required", "Complete identity verification (level 1) first")
	case errors.Is(err, payments.ErrAmountOutOfRange):
		return kycField("amount_out_of_range", "Amount out of range", "amount", "amount_out_of_range", "outside topupMin..topupMax")
	case errors.Is(err, payments.ErrDailyLimit):
		return httpx.Unprocessable("daily_topup_limit", "Daily top-up limit of new accounts reached")
	case errors.Is(err, payments.ErrIdempotencyReused):
		return httpx.Unprocessable("idempotency_key_reused", "This Idempotency-Key was used with a different request")
	case errors.Is(err, payments.ErrReceiptNotFound):
		return validationFailed(httpx.FieldError{Field: "receiptFileId", Code: "not_found", Message: "no receipt of this account has this id"})
	case errors.Is(err, billing.ErrDuplicateReference):
		return httpx.Conflict("duplicate_reference", "This bank reference is already used by another top-up")
	case errors.Is(err, payments.ErrInvalidCursor), errors.Is(err, billing.ErrInvalidRequest):
		return badCursor()
	}
	return err
}

// ---------------------------------------------------------------- uploads

// kycUpload is a multipart body read by kycReadUpload.
type kycUpload struct {
	name    string
	content []byte
	fields  map[string]string
}

// kycReadUpload reads a multipart body: the part named file (at most
// maxUploadFile bytes) and small text fields. The gate already bounds the
// whole body (maxUploadBody).
func kycReadUpload(mr *multipart.Reader) (kycUpload, error) {
	out := kycUpload{fields: map[string]string{}}
	if mr == nil {
		return out, httpx.BadRequest(httpx.CodeInvalidRequest, "Expected a multipart/form-data body")
	}
	seen := false
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var mbe *http.MaxBytesError
			if errors.As(err, &mbe) {
				return out, httpx.PayloadTooLarge(maxUploadFile)
			}
			return out, httpx.BadRequest(httpx.CodeInvalidRequest, "Malformed multipart body")
		}
		switch part.FormName() {
		case "file":
			b, err := io.ReadAll(io.LimitReader(part, maxUploadFile+1))
			if err != nil {
				var mbe *http.MaxBytesError
				if errors.As(err, &mbe) {
					return out, httpx.PayloadTooLarge(maxUploadFile)
				}
				return out, httpx.BadRequest(httpx.CodeInvalidRequest, "Malformed multipart body")
			}
			if len(b) > maxUploadFile {
				return out, httpx.PayloadTooLarge(maxUploadFile)
			}
			out.name, out.content, seen = part.FileName(), b, true
		default:
			b, err := io.ReadAll(io.LimitReader(part, 1025))
			if err != nil || len(b) > 1024 {
				return out, httpx.BadRequest(httpx.CodeInvalidRequest, "Malformed multipart body")
			}
			out.fields[part.FormName()] = string(b)
		}
		_ = part.Close()
	}
	if !seen {
		return out, validationFailed(httpx.FieldError{Field: "file", Code: "required", Message: "is required"})
	}
	return out, nil
}

// ---------------------------------------------------------------- converters

func kycNullStr(s string) nullable.Nullable[string] {
	if s == "" {
		return nullable.NewNullNullable[string]()
	}
	return nullable.NewNullableWithValue(s)
}

func kycNullTime(t time.Time) nullable.Nullable[time.Time] {
	if t.IsZero() {
		return nullable.NewNullNullable[time.Time]()
	}
	return nullable.NewNullableWithValue(t.UTC())
}

func kycNullUUID(s string) nullable.Nullable[openapi_types.UUID] {
	u, err := uuid.Parse(s)
	if err != nil {
		return nullable.NewNullNullable[openapi_types.UUID]()
	}
	return nullable.NewNullableWithValue(u)
}

func kycUUID(s string) openapi_types.UUID {
	u, _ := uuid.Parse(s)
	return u
}

func kycReasonPtr(r kyc.Reason) *portalgen.KycReasonCode {
	if r == "" {
		return nil
	}
	c := portalgen.KycReasonCode(r)
	return &c
}

func kycDocumentOut(d kyc.Document) portalgen.KycDocument {
	return portalgen.KycDocument{Id: kycUUID(d.ID), Type: portalgen.KycDocumentType(d.Type), FileName: d.FileName,
		ContentType: d.ContentType, Size: d.Size, Status: portalgen.KycDocumentStatus(d.Status), Reason: kycReasonPtr(d.Reason),
		CreatedAt: d.CreatedAt}
}

func kycStateOut(st kyc.State) portalgen.KycState {
	out := portalgen.KycState{Level: st.Level, Status: portalgen.KycStatus(st.Status), AccountType: portalgen.AccountType(st.AccountType),
		AttemptsLeft: st.AttemptsLeft, CommitmentSigned: st.CommitmentSigned, LivenessPassed: st.LivenessPassed,
		Steps: make([]portalgen.KycStep, len(st.Steps)), Documents: make([]portalgen.KycDocument, len(st.Documents))}
	for i, s := range st.Steps {
		out.Steps[i] = portalgen.KycStep{Key: portalgen.KycStepKey(s.Key), Level: s.Level, Status: portalgen.KycStepStatus(s.Status),
			Reason: kycReasonPtr(s.Reason)}
	}
	for i, d := range st.Documents {
		out.Documents[i] = kycDocumentOut(d)
	}
	if p := st.Person; p != nil {
		out.Person = nullable.NewNullableWithValue(portalgen.KycPerson{FullName: kycNullStr(p.FullName),
			NationalCodeMasked: p.NationalCodeMasked, BirthDate: p.BirthDate})
	} else {
		out.Person = nullable.NewNullNullable[portalgen.KycPerson]()
	}
	if c := st.Company; c != nil {
		pc := portalgen.KycCompany{NationalId: c.NationalID, Name: kycNullStr(c.Name), RegistrationNumber: kycNullStr(c.RegistrationNumber),
			EconomicCode: kycNullStr(c.EconomicCode), Status: nullable.NewNullNullable[portalgen.KycCompanyStatus](),
			SignatoryMatch: nullable.NewNullNullable[bool]()}
		if c.Status != "" {
			pc.Status = nullable.NewNullableWithValue(portalgen.KycCompanyStatus(c.Status))
		}
		if c.SignatoryMatch != nil {
			pc.SignatoryMatch = nullable.NewNullableWithValue(*c.SignatoryMatch)
		}
		out.Company = nullable.NewNullableWithValue(pc)
	} else {
		out.Company = nullable.NewNullNullable[portalgen.KycCompany]()
	}
	if a := st.Address; a != nil {
		out.Address = nullable.NewNullableWithValue(portalgen.Address{PostalCode: a.PostalCode, Province: a.Province, City: a.City, Line: a.Line})
	} else {
		out.Address = nullable.NewNullNullable[portalgen.Address]()
	}
	if st.Rejection != "" {
		out.Rejection = nullable.NewNullableWithValue(portalgen.KycReasonCode(st.Rejection))
	} else {
		out.Rejection = nullable.NewNullNullable[portalgen.KycReasonCode]()
	}
	return out
}

func kycLivenessOut(l kyc.LivenessSession) portalgen.LivenessSession {
	return portalgen.LivenessSession{Id: kycUUID(l.ID), Status: portalgen.LivenessSessionStatus(l.Status), Phrase: l.Phrase,
		ExpiresAt: l.ExpiresAt, Reason: kycReasonPtr(l.Reason)}
}

func walletPaymentOut(p payments.Payment) portalgen.Payment {
	out := portalgen.Payment{Id: kycUUID(p.ID), Amount: int64(p.Amount), Status: portalgen.PaymentStatus(p.Status), Gateway: p.Gateway,
		RedirectUrl: kycNullStr(p.RedirectURL), RefNumber: kycNullStr(p.RefNumber), CardMasked: kycNullStr(p.CardMasked),
		FailureCode: kycNullStr(p.FailureCode), InvoiceId: kycNullUUID(p.InvoiceID), CreatedAt: p.CreatedAt, PaidAt: kycNullTime(p.PaidAt)}
	return out
}

func walletTopupOut(t payments.Topup) portalgen.Topup {
	return portalgen.Topup{Id: kycUUID(t.ID), Amount: int64(t.Amount), Reference: t.Reference, PaidAt: t.PaidAt,
		Status: portalgen.TopupStatus(t.Status), Note: kycNullStr(t.Note), CreatedAt: t.CreatedAt}
}

func walletPartyOut(p payments.Party) portalgen.Party {
	return portalgen.Party{Name: p.Name, NationalId: kycNullStr(p.NationalID), EconomicCode: kycNullStr(p.EconomicCode),
		Address: kycNullStr(p.Address), PostalCode: kycNullStr(p.PostalCode)}
}

func walletInvoiceOut(inv payments.Invoice) portalgen.Invoice {
	return portalgen.Invoice{Id: kycUUID(inv.ID), Number: inv.Number, Kind: portalgen.InvoiceKind(inv.Kind), Amount: int64(inv.Amount),
		Description: inv.Description, PaymentId: kycNullUUID(inv.PaymentID), RefNumber: kycNullStr(inv.RefNumber),
		Seller: walletPartyOut(inv.Seller), Buyer: walletPartyOut(inv.Buyer), IssuedAt: inv.IssuedAt}
}

// kycNextCursor is the opaque nextCursor of a page (null on the last).
func kycNextCursor(raw string) nullable.Nullable[string] {
	if c := encodeCursor(raw); c != nil {
		return nullable.NewNullableWithValue(*c)
	}
	return nullable.NewNullNullable[string]()
}
