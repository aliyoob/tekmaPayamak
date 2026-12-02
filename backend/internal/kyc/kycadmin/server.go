package kycadmin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oapi-codegen/nullable"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/kyc"
	"tekmapayamak/internal/kyc/kycadmin/kycadmingen"
	"tekmapayamak/internal/payments"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/tenant"
)

// MaxBodyBytes bounds admin request bodies.
const MaxBodyBytes = 1 << 20

// Server implements kycadmingen.StrictServerInterface.
type Server struct {
	KYC      *kyc.Service
	Payments *payments.Service
	DB       *pgxpool.Pool
	Log      *slog.Logger
	Clock    clock.Clock
}

var _ kycadmingen.StrictServerInterface = (*Server)(nil)

// Mount registers the routes on r (inside the authenticated /admin/v1
// group). Every operation is authorized by OperationPermissions; an
// operation missing from it is refused (fail closed).
func (s *Server) Mount(r chi.Router) {
	log := s.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	reqErr := httpx.RequestErrorHandler(log, MaxBodyBytes)
	strict := kycadmingen.NewStrictHandlerWithOptions(s, []kycadmingen.StrictMiddlewareFunc{authorize},
		kycadmingen.StrictHTTPServerOptions{RequestErrorHandlerFunc: reqErr, ResponseErrorHandlerFunc: httpx.ResponseErrorHandler(log)})
	r.Group(func(r chi.Router) {
		r.Use(func(next http.Handler) http.Handler { return http.MaxBytesHandler(next, MaxBodyBytes) })
		kycadmingen.HandlerWithOptions(strict, kycadmingen.ChiServerOptions{BaseRouter: r, ErrorHandlerFunc: reqErr})
	})
}

// authorize enforces OperationPermissions (401 without an admin, 403
// forbidden naming the permission).
func authorize(f kycadmingen.StrictHandlerFunc, op string) kycadmingen.StrictHandlerFunc {
	perm, known := OperationPermissions[op]
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, req any) (any, error) {
		admin, ok := iam.AdminFrom(ctx)
		if !ok {
			return nil, httpx.Unauthorized()
		}
		if !known || !admin.Has(perm) {
			e := httpx.Forbidden()
			if known {
				e.Detail = "missing permission " + string(perm)
			}
			return nil, e
		}
		return f(ctx, w, r, req)
	}
}

// ---------------------------------------------------------------- errors

func validationFailed(field, code, msg string) *httpx.Error {
	e := httpx.Unprocessable("validation_failed", "Validation failed")
	if field != "" {
		e.Fields = []httpx.FieldError{{Field: field, Code: code, Message: msg}}
	}
	return e
}

// mapErr turns kyc and payments errors into problems.
func mapErr(err error, what string) error {
	var he *httpx.Error
	var inc *kyc.IncompleteError
	var fe *kyc.FourEyesError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &he):
		return he
	case errors.As(err, &inc):
		e := httpx.Conflict("kyc_incomplete", "The case is not complete")
		e.Detail = "missing: " + strings.Join(inc.Missing, ", ")
		return e
	case errors.As(err, &fe):
		e := httpx.Conflict("four_eyes_violation", "A different, independent admin must give the second approval")
		switch fe.Link {
		case "same_admin":
			e.Detail = "you gave the first approval yourself"
		case string(iam.LinkRequesterIssued):
			e.Detail = "the first approver created your account or reset your password"
		case string(iam.LinkDeciderIssued):
			e.Detail = "you created the first approver's account or reset their password"
		case string(iam.LinkSharedIssuer):
			e.Detail = "the same admin issued the credentials of both approvers"
		}
		return e
	case errors.Is(err, kyc.ErrNotFound), errors.Is(err, payments.ErrNotFound), errors.Is(err, tenant.ErrNotFound):
		return httpx.NotFound(what)
	case errors.Is(err, kyc.ErrNothingToDecide):
		return httpx.Conflict("invalid_kyc_transition", "Nothing to decide in this state")
	case errors.Is(err, kyc.ErrInProgress):
		return httpx.Conflict("kyc_in_progress", "Automatic checks are running")
	case errors.Is(err, kyc.ErrAlreadyReviewed):
		return httpx.Conflict("already_decided", "The document was already reviewed")
	case errors.Is(err, kyc.ErrLegalNameRequired):
		e := httpx.Unprocessable("legal_name_required", "The registry gave no name: set legalName")
		e.Fields = []httpx.FieldError{{Field: "legalName", Code: "required", Message: "is required when the registry gave no name"}}
		return e
	case errors.Is(err, kyc.ErrInvalidDecision):
		return validationFailed("", "", "")
	case errors.Is(err, payments.ErrInvalidCursor):
		return httpx.BadRequest(httpx.CodeInvalidRequest, "Invalid cursor")
	}
	return err
}

func adminOf(ctx context.Context) iam.AdminPrincipal {
	a, _ := iam.AdminFrom(ctx)
	return a
}

// ---------------------------------------------------------------- paging

func limitOf(l *int) int {
	if l == nil || *l < 1 {
		return 50
	}
	return min(*l, 200)
}

func encodeCursor(raw string) nullable.Nullable[string] {
	if raw == "" {
		return nullable.NewNullNullable[string]()
	}
	return nullable.NewNullableWithValue(base64.RawURLEncoding.EncodeToString([]byte(raw)))
}

func decodeCursor(c *string) (string, error) {
	if c == nil || *c == "" {
		return "", nil
	}
	b, err := base64.RawURLEncoding.DecodeString(*c)
	if err != nil {
		return "", httpx.BadRequest(httpx.CodeInvalidRequest, "Invalid cursor")
	}
	return string(b), nil
}

// ---------------------------------------------------------------- converters

func nstr(s string) nullable.Nullable[string] {
	if s == "" {
		return nullable.NewNullNullable[string]()
	}
	return nullable.NewNullableWithValue(s)
}

func ntime(t time.Time) nullable.Nullable[time.Time] {
	if t.IsZero() {
		return nullable.NewNullNullable[time.Time]()
	}
	return nullable.NewNullableWithValue(t.UTC())
}

func nuuid(s string) nullable.Nullable[openapi_types.UUID] {
	u, err := uuid.Parse(s)
	if err != nil {
		return nullable.NewNullNullable[openapi_types.UUID]()
	}
	return nullable.NewNullableWithValue(u)
}

func nreason(r kyc.Reason) nullable.Nullable[kycadmingen.KycReasonCode] {
	if r == "" {
		return nullable.NewNullNullable[kycadmingen.KycReasonCode]()
	}
	return nullable.NewNullableWithValue(kycadmingen.KycReasonCode(r))
}

func uid(s string) openapi_types.UUID {
	u, _ := uuid.Parse(s)
	return u
}

func summaryOut(c kyc.CaseSummary) kycadmingen.KycCaseSummary {
	out := kycadmingen.KycCaseSummary{TenantId: uid(c.TenantID), TenantName: c.TenantName, AccountType: kycadmingen.AccountType(c.AccountType),
		TenantStatus: kycadmingen.TenantStatus(c.TenantStatus), KycStatus: kycadmingen.KycStatus(c.KYCStatus), KycLevel: c.KYCLevel,
		ReviewRequested: c.ReviewRequested, ReviewLevel: nullable.NewNullNullable[int](), WaitingSince: c.WaitingSince,
		Reason: nreason(c.Reason), FirstApprovalBy: nuuid(c.FirstApprovalBy), RiskFlags: make([]kycadmingen.KycRiskFlag, len(c.RiskFlags))}
	if c.ReviewLevel > 0 {
		out.ReviewLevel = nullable.NewNullableWithValue(c.ReviewLevel)
	}
	for i, f := range c.RiskFlags {
		out.RiskFlags[i] = kycadmingen.KycRiskFlag(f)
	}
	return out
}

func documentOut(d kyc.Document) kycadmingen.KycDocument {
	return kycadmingen.KycDocument{Id: uid(d.ID), Type: kycadmingen.KycDocumentType(d.Type), FileName: d.FileName, ContentType: d.ContentType,
		Size: d.Size, Status: kycadmingen.KycDocumentStatus(d.Status), Reason: nreason(d.Reason), CreatedAt: d.CreatedAt}
}

func caseOut(c kyc.Case) kycadmingen.KycCase {
	out := kycadmingen.KycCase{Summary: summaryOut(c.CaseSummary), ContactMobile: c.ContactMobile, LegalName: nstr(c.LegalName),
		CommitmentVersion: nstr(c.CommitmentVersion), CommitmentSignedAt: ntime(c.CommitmentSignedAt), LivenessPassedAt: ntime(c.LivenessPassedAt),
		Person: nullable.NewNullNullable[kycadmingen.KycPerson](), Company: nullable.NewNullNullable[kycadmingen.KycCompany](),
		Checks: make([]kycadmingen.KycCheck, len(c.Checks)), Documents: make([]kycadmingen.KycDocument, len(c.Documents)),
		Liveness: make([]kycadmingen.KycLivenessSession, len(c.Liveness)), Consents: make([]kycadmingen.KycConsent, len(c.Consents)),
		Reviews: make([]kycadmingen.KycReview, len(c.Reviews)), History: make([]kycadmingen.KycHistoryEntry, len(c.History))}
	if p := c.Person; p != nil {
		kp := kycadmingen.KycPerson{SubjectId: uid(p.SubjectID), Role: kycadmingen.KycPersonRole(p.Role), Status: kycadmingen.KycSubjectStatus(p.Status),
			Reason: nreason(p.Reason), NationalCode: p.NationalCode, BirthDate: p.BirthDate, FullName: nstr(p.FullName), Mobile: p.Mobile,
			Address: nullable.NewNullNullable[kycadmingen.Address](), CreatedAt: p.CreatedAt, VerifiedAt: ntime(p.VerifiedAt)}
		if a := p.Address; a != nil {
			kp.Address = nullable.NewNullableWithValue(kycadmingen.Address{PostalCode: a.PostalCode, Province: a.Province, City: a.City, Line: a.Line})
		}
		out.Person = nullable.NewNullableWithValue(kp)
	}
	if co := c.Company; co != nil {
		kc := kycadmingen.KycCompany{SubjectId: uid(co.SubjectID), Status: kycadmingen.KycSubjectStatus(co.Status), Reason: nreason(co.Reason),
			NationalId: co.NationalID, Name: nstr(co.Name), RegistrationNumber: nstr(co.RegistrationNumber),
			CompanyStatus: nullable.NewNullNullable[kycadmingen.KycCompanyCompanyStatus](), EconomicCode: nstr(co.EconomicCode),
			Address: nstr(co.Address), PostalCode: nstr(co.PostalCode), SignatoryMatch: nullable.NewNullNullable[bool](),
			CreatedAt: co.CreatedAt, VerifiedAt: ntime(co.VerifiedAt)}
		if co.CompanyStatus != "" {
			kc.CompanyStatus = nullable.NewNullableWithValue(kycadmingen.KycCompanyCompanyStatus(co.CompanyStatus))
		}
		if co.SignatoryMatch != nil {
			kc.SignatoryMatch = nullable.NewNullableWithValue(*co.SignatoryMatch)
		}
		out.Company = nullable.NewNullableWithValue(kc)
	}
	for i, x := range c.Checks {
		out.Checks[i] = kycadmingen.KycCheck{Id: uid(x.ID), SubjectId: nuuid(x.SubjectID), Kind: kycadmingen.KycCheckKind(x.Kind),
			Provider: x.Provider, Outcome: kycadmingen.KycCheckOutcome(x.Outcome), Reason: nreason(x.Reason), ErrorCode: nstr(x.ErrorCode),
			Cost: x.Cost, Cached: x.Cached, CreatedAt: x.CreatedAt}
	}
	for i, d := range c.Documents {
		out.Documents[i] = documentOut(d)
	}
	for i, l := range c.Liveness {
		out.Liveness[i] = kycadmingen.KycLivenessSession{Id: uid(l.ID), Status: kycadmingen.KycLivenessSessionStatus(l.Status),
			Reason: nreason(l.Reason), ContentType: nstr(l.ContentType), Size: l.Size, CreatedAt: l.CreatedAt, CompletedAt: ntime(l.CompletedAt)}
	}
	for i, x := range c.Consents {
		out.Consents[i] = kycadmingen.KycConsent{Id: uid(x.ID), Kind: kycadmingen.KycConsentKind(x.Kind), Version: x.Version,
			Ip: nstr(x.IP), UserAgent: nstr(x.UserAgent), CreatedAt: x.CreatedAt}
	}
	for i, r := range c.Reviews {
		rv := kycadmingen.KycReview{Id: uid(r.ID), AdminId: nuuid(r.AdminID), AdminName: nstr(r.AdminName),
			Decision: kycadmingen.KycReviewDecision(r.Decision), Level: nullable.NewNullNullable[int](), Reason: nreason(r.Reason),
			Note: nstr(r.Note), CreatedAt: r.CreatedAt}
		if r.Level > 0 {
			rv.Level = nullable.NewNullableWithValue(r.Level)
		}
		out.Reviews[i] = rv
	}
	for i, h := range c.History {
		he := kycadmingen.KycHistoryEntry{Action: h.Action, ActorType: kycadmingen.KycHistoryEntryActorType(h.ActorType),
			ActorName: nstr(h.ActorName), After: nullable.NewNullNullable[map[string]any](), CreatedAt: h.CreatedAt}
		var m map[string]any
		if len(h.After) > 0 && json.Unmarshal(h.After, &m) == nil && m != nil {
			he.After = nullable.NewNullableWithValue(m)
		}
		out.History[i] = he
	}
	return out
}

func paymentOut(p payments.Payment) kycadmingen.OnlinePayment {
	return kycadmingen.OnlinePayment{Id: uid(p.ID), TenantId: uid(p.TenantID), Amount: int64(p.Amount), Gateway: p.Gateway,
		Status: kycadmingen.PaymentStatus(p.Status), RefNumber: nstr(p.RefNumber), CardMasked: nstr(p.CardMasked),
		FailureCode: nstr(p.FailureCode), InvoiceId: nuuid(p.InvoiceID), CreatedAt: p.CreatedAt, PaidAt: ntime(p.PaidAt)}
}

// ---------------------------------------------------------------- inline files

// inlineFile shows a stored file in the admin panel's viewer: its own
// type, inline, never sniffed, never cached.
type inlineFile struct {
	Name        string
	ContentType string
	Data        []byte
}

func (f inlineFile) write(w http.ResponseWriter) error {
	h := w.Header()
	h.Set("Content-Type", f.ContentType)
	h.Set("Content-Length", strconv.Itoa(len(f.Data)))
	h.Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": f.Name}))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, no-store")
	csp := "default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'"
	if f.ContentType != "application/pdf" {
		// Browsers' PDF viewers do not run in a sandbox; everything else does.
		csp += "; sandbox"
	}
	h.Set("Content-Security-Policy", csp)
	w.WriteHeader(http.StatusOK)
	_, err := w.Write(f.Data)
	return err
}

// VisitGetKycDocumentContentResponse implements the generated interface.
func (f inlineFile) VisitGetKycDocumentContentResponse(w http.ResponseWriter) error {
	return f.write(w)
}

// VisitGetKycLivenessMediaResponse implements the generated interface.
func (f inlineFile) VisitGetKycLivenessMediaResponse(w http.ResponseWriter) error { return f.write(w) }

// ---------------------------------------------------------------- handlers

// ListKycCases implements kycadmingen.StrictServerInterface.
func (s *Server) ListKycCases(ctx context.Context, req kycadmingen.ListKycCasesRequestObject) (kycadmingen.ListKycCasesResponseObject, error) {
	p := req.Params
	cursor, err := decodeCursor(p.Cursor)
	if err != nil {
		return nil, err
	}
	var f kyc.CaseFilter
	if p.Status != nil {
		if !p.Status.Valid() {
			return nil, httpx.BadRequest(httpx.CodeInvalidRequest, "Invalid request parameters")
		}
		f.Status = string(*p.Status)
	}
	if p.Level != nil {
		if *p.Level < 0 || *p.Level > 2 {
			return nil, httpx.BadRequest(httpx.CodeInvalidRequest, "Invalid request parameters")
		}
		f.Level = p.Level
	}
	if p.AccountType != nil {
		if !p.AccountType.Valid() {
			return nil, httpx.BadRequest(httpx.CodeInvalidRequest, "Invalid request parameters")
		}
		f.AccountType = tenant.Type(*p.AccountType)
	}
	if p.Flag != nil {
		if !p.Flag.Valid() {
			return nil, httpx.BadRequest(httpx.CodeInvalidRequest, "Invalid request parameters")
		}
		f.Flag = string(*p.Flag)
	}
	items, next, err := s.KYC.ListCases(ctx, f, limitOf(p.Limit), cursor)
	if errors.Is(err, kyc.ErrInvalidDecision) {
		return nil, httpx.BadRequest(httpx.CodeInvalidRequest, "Invalid cursor")
	}
	if err != nil {
		return nil, mapErr(err, "case")
	}
	out := kycadmingen.ListKycCases200JSONResponse{Items: make([]kycadmingen.KycCaseSummary, len(items)), NextCursor: encodeCursor(next)}
	for i, c := range items {
		out.Items[i] = summaryOut(c)
	}
	return out, nil
}

// GetKycCase implements kycadmingen.StrictServerInterface.
func (s *Server) GetKycCase(ctx context.Context, req kycadmingen.GetKycCaseRequestObject) (kycadmingen.GetKycCaseResponseObject, error) {
	c, err := s.KYC.Case(ctx, req.TenantId.String())
	if err != nil {
		return nil, mapErr(err, "case")
	}
	return kycadmingen.GetKycCase200JSONResponse(caseOut(c)), nil
}

// GetKycDocumentContent implements kycadmingen.StrictServerInterface.
func (s *Server) GetKycDocumentContent(ctx context.Context, req kycadmingen.GetKycDocumentContentRequestObject) (kycadmingen.GetKycDocumentContentResponseObject, error) {
	d, data, err := s.KYC.DocumentContent(ctx, req.TenantId.String(), req.DocumentId.String())
	if err != nil {
		return nil, mapErr(err, "document")
	}
	return inlineFile{Name: d.FileName, ContentType: d.ContentType, Data: data}, nil
}

// GetKycLivenessMedia implements kycadmingen.StrictServerInterface.
func (s *Server) GetKycLivenessMedia(ctx context.Context, req kycadmingen.GetKycLivenessMediaRequestObject) (kycadmingen.GetKycLivenessMediaResponseObject, error) {
	ct, data, err := s.KYC.LivenessMedia(ctx, req.TenantId.String(), req.SessionId.String())
	if err != nil {
		return nil, mapErr(err, "liveness recording")
	}
	ext := map[string]string{"video/webm": ".webm", "video/mp4": ".mp4", "image/jpeg": ".jpg", "image/png": ".png"}[ct]
	return inlineFile{Name: "liveness" + ext, ContentType: ct, Data: data}, nil
}

// ReviewKycDocument implements kycadmingen.StrictServerInterface.
func (s *Server) ReviewKycDocument(ctx context.Context, req kycadmingen.ReviewKycDocumentRequestObject) (kycadmingen.ReviewKycDocumentResponseObject, error) {
	b := req.Body
	if !b.Decision.Valid() {
		return nil, validationFailed("decision", "invalid_value", "must be accept or reject")
	}
	var reason kyc.Reason
	if b.Reason != nil {
		reason = kyc.Reason(*b.Reason)
	}
	accept := b.Decision == kycadmingen.KycDocumentReviewDecisionAccept
	if !accept && !reason.Valid() {
		return nil, validationFailed("reason", "required", "a reason code is required to reject")
	}
	d, err := s.KYC.ReviewDocument(ctx, req.TenantId.String(), req.DocumentId.String(), accept, reason, adminOf(ctx).ID)
	if err != nil {
		return nil, mapErr(err, "document")
	}
	return kycadmingen.ReviewKycDocument200JSONResponse(documentOut(d)), nil
}

// DecideKycCase implements kycadmingen.StrictServerInterface.
func (s *Server) DecideKycCase(ctx context.Context, req kycadmingen.DecideKycCaseRequestObject) (kycadmingen.DecideKycCaseResponseObject, error) {
	b := req.Body
	if !b.Decision.Valid() {
		return nil, validationFailed("decision", "invalid_value", "must be approve or reject")
	}
	admin := adminOf(ctx)
	d := kyc.Decision{TenantID: req.TenantId.String(), AdminID: admin.ID, AdminName: admin.Name,
		Approve: b.Decision == kycadmingen.KycDecisionDecisionApprove}
	if b.Note != nil {
		if len([]rune(*b.Note)) > 1000 {
			return nil, validationFailed("note", "too_long", "is too long")
		}
		d.Note = *b.Note
	}
	if b.LegalName != nil {
		if n := len([]rune(strings.TrimSpace(*b.LegalName))); n < 2 || n > 200 {
			return nil, validationFailed("legalName", "invalid_value", "must be 2 to 200 characters")
		}
		d.LegalName = *b.LegalName
	}
	if d.Approve {
		if b.Level == nil || (*b.Level != 1 && *b.Level != 2) {
			return nil, validationFailed("level", "required", "1 or 2 is required to approve")
		}
		d.Level = *b.Level
	} else {
		if b.Reason == nil || !kyc.Reason(*b.Reason).Valid() {
			return nil, validationFailed("reason", "required", "a reason code is required to reject")
		}
		d.Reason = kyc.Reason(*b.Reason)
	}
	res, err := s.KYC.Decide(ctx, d)
	if err != nil {
		return nil, mapErr(err, "case")
	}
	return kycadmingen.DecideKycCase200JSONResponse{AwaitingSecondApproval: res.AwaitingSecondApproval, KycLevel: res.Level,
		KycStatus: kycadmingen.KycStatus(res.Status)}, nil
}

// ExportKycCase implements kycadmingen.StrictServerInterface.
func (s *Server) ExportKycCase(ctx context.Context, req kycadmingen.ExportKycCaseRequestObject) (kycadmingen.ExportKycCaseResponseObject, error) {
	e, err := s.KYC.Export(ctx, req.TenantId.String())
	if err != nil {
		return nil, mapErr(err, "case")
	}
	lines := e.Sending.LineNumbers
	if lines == nil {
		lines = []string{}
	}
	return kycadmingen.ExportKycCase200JSONResponse{Case: caseOut(e.Case), GeneratedAt: e.GeneratedAt,
		Sending: kycadmingen.KycSendingSummary{Requests: e.Sending.Requests, Recipients: e.Sending.Recipients,
			FirstSentAt: ntime(e.Sending.FirstSentAt), LastSentAt: ntime(e.Sending.LastSentAt), LineNumbers: lines}}, nil
}

// ListOnlinePayments implements kycadmingen.StrictServerInterface.
func (s *Server) ListOnlinePayments(ctx context.Context, req kycadmingen.ListOnlinePaymentsRequestObject) (kycadmingen.ListOnlinePaymentsResponseObject, error) {
	p := req.Params
	after, err := decodeCursor(p.Cursor)
	if err != nil {
		return nil, err
	}
	var f payments.PaymentFilter
	if p.TenantId != nil {
		f.TenantID = p.TenantId.String()
	}
	if p.Status != nil {
		if !p.Status.Valid() {
			return nil, httpx.BadRequest(httpx.CodeInvalidRequest, "Invalid request parameters")
		}
		f.Status = string(*p.Status)
	}
	items, next, err := s.Payments.List(ctx, f, limitOf(p.Limit), after)
	if err != nil {
		return nil, mapErr(err, "payment")
	}
	out := kycadmingen.ListOnlinePayments200JSONResponse{Items: make([]kycadmingen.OnlinePayment, len(items)), NextCursor: encodeCursor(next)}
	for i, x := range items {
		out.Items[i] = paymentOut(x)
	}
	return out, nil
}

// GetOnlinePayment implements kycadmingen.StrictServerInterface.
func (s *Server) GetOnlinePayment(ctx context.Context, req kycadmingen.GetOnlinePaymentRequestObject) (kycadmingen.GetOnlinePaymentResponseObject, error) {
	p, err := s.Payments.Get(ctx, "", req.PaymentId.String())
	if err != nil {
		return nil, mapErr(err, "payment")
	}
	return kycadmingen.GetOnlinePayment200JSONResponse(paymentOut(p)), nil
}
