package portalapi

// Area of the messaging, lines, dashboard, contacts and support
// operations (owner: messaging agent). Handlers live in messaging_*.go,
// lines_*.go, dashboard_*.go, contacts_*.go and support_*.go.

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/app"
	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/contacts"
	"tekmapayamak/internal/customers"
	"tekmapayamak/internal/inbound"
	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/messaging"
	"tekmapayamak/internal/payments"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/support"
	"tekmapayamak/internal/templates"
	"tekmapayamak/internal/tenant"
)

// messagingArea holds the services of the messaging, lines, dashboard,
// contacts and support operations.
type messagingArea struct {
	db        *pgxpool.Pool
	tenants   tenant.Directory
	lines     lines.Directory
	ledger    ledgerBalance
	messages  *messaging.Service
	inbound   inboundLister
	templates *templates.Service
	contacts  *contacts.Service
	tickets   *support.Service
	requests  *lines.RequestService
	// wallet reads the balance with the top-up bounds and the low-balance
	// flag (the kyc agent's payments service); nil falls back to ledger.
	wallet func(ctx context.Context, tenantID string) (payments.WalletInfo, error)
}

// tenantRecords is the optional part of tenant.Directory that reads the
// account type (tenant.Service implements it).
type tenantRecords interface {
	GetRecord(ctx context.Context, q db.Querier, id string) (tenant.Record, error)
}

func newMessagingArea(s *Server, a *app.App) (*messagingArea, error) {
	_ = s
	ms := a.Messaging()
	if ms == nil {
		return nil, errors.New("portalapi: messaging is not wired")
	}
	m := &messagingArea{db: a.DB, tenants: a.Tenants, lines: a.Lines, ledger: a.Ledger, messages: ms.Messages,
		inbound: ms.Inbound}
	if t, ok := a.Templates.(*templates.Service); ok {
		m.templates = t
	} else {
		m.templates = templates.NewService(a.DB, s.clock)
	}
	if ks := a.KYC(); ks != nil && ks.Payments != nil {
		m.wallet = ks.Payments.Wallet
	}
	if cs := a.Contacts(); cs != nil {
		m.contacts, m.tickets, m.requests = cs.Contacts, cs.Tickets, cs.LineRequests
	} else {
		// Not wired (an App built without wireContacts): the same services
		// without notifications.
		m.contacts = &contacts.Service{DB: a.DB, Clock: s.clock, Log: a.Log, Lists: ms.Messages}
		m.tickets = &support.Service{DB: a.DB, Clock: s.clock, Log: a.Log}
		m.requests = &lines.RequestService{DB: a.DB, Clock: s.clock}
	}
	return m, nil
}

// ---------------------------------------------------------------- errors

func msgUnprocessable(code, title string, fields ...httpx.FieldError) *httpx.Error {
	return &httpx.Error{Status: http.StatusUnprocessableEntity, Code: code, Title: title, Fields: fields}
}

func msgFieldError(field, code, msg string) *httpx.Error {
	return msgUnprocessable("validation_failed", "Validation failed", httpx.FieldError{Field: field, Code: code, Message: msg})
}

func msgTooLarge() *httpx.Error {
	return &httpx.Error{Status: http.StatusRequestEntityTooLarge, Code: "payload_too_large", Title: "File too large"}
}

// msgErr maps the errors of this area's modules to problems (what names
// the resource of a 404).
func msgErr(ctx context.Context, err error, what string) error {
	var (
		he  *httpx.Error
		cie *contacts.InputError
		sie *support.InputError
		lie *lines.RequestInputError
		rle *support.RateLimitError
	)
	switch {
	case err == nil:
		return nil
	case errors.As(err, &he):
		return he
	case errors.Is(err, messaging.ErrNotFound), errors.Is(err, contacts.ErrNotFound), errors.Is(err, support.ErrNotFound),
		errors.Is(err, lines.ErrRequestNotFound), errors.Is(err, templates.ErrNotFound):
		return httpx.NotFound(what)
	case errors.Is(err, messaging.ErrInvalidCursor), errors.Is(err, contacts.ErrInvalidCursor), errors.Is(err, support.ErrInvalidCursor):
		return badCursor()

	case errors.Is(err, contacts.ErrContactExists):
		return httpx.Conflict("contact_exists", "This mobile is already in the phone book")
	case errors.Is(err, contacts.ErrGroupExists):
		return httpx.Conflict("group_exists", "A group with this name exists")
	case errors.Is(err, contacts.ErrNoMobileColumn):
		return msgUnprocessable("no_mobile_column", "The file has no mobile column")
	case errors.Is(err, contacts.ErrUnsupportedFile), errors.Is(err, support.ErrUnsupportedFile):
		return msgUnprocessable("unsupported_file", "Unsupported file type")
	case errors.Is(err, contacts.ErrTooManyRows):
		return msgUnprocessable("too_many_rows", "The file has more than 20,000 rows")
	case errors.Is(err, contacts.ErrFileTooLarge), errors.Is(err, support.ErrFileTooLarge):
		return msgTooLarge()
	case errors.As(err, &cie):
		if cie.Code == "invalid_mobile" {
			return msgUnprocessable("invalid_mobile", "Not an Iranian mobile number",
				httpx.FieldError{Field: cie.Field, Code: cie.Code, Message: cie.Message})
		}
		return msgFieldError(cie.Field, cie.Code, cie.Message)

	case errors.Is(err, support.ErrTicketClosed):
		return httpx.Conflict("ticket_closed", "The ticket is closed")
	case errors.As(err, &rle):
		return tooMany(ctx, "rate_limited", rle.RetryAfter)
	case errors.As(err, &sie):
		return msgFieldError(sie.Field, sie.Code, sie.Message)

	case errors.Is(err, lines.ErrKYCLevelRequired):
		return httpx.Conflict("kyc_level_required", "Line requests need full identity verification (KYC level 2)")
	case errors.Is(err, lines.ErrCompanyRequired):
		return msgUnprocessable("company_required", "1000 and 3000 lines are only for company accounts",
			httpx.FieldError{Field: "prefix", Code: "company_required", Message: "company account required"})
	case errors.Is(err, lines.ErrRequestOpen):
		return httpx.Conflict("request_open", "A request of this kind is already open")
	case errors.Is(err, lines.ErrRequestClosed):
		return httpx.Conflict("request_closed", "The request is closed")
	case errors.As(err, &lie):
		return msgFieldError(lie.Field, lie.Code, lie.Message)

	case errors.Is(err, templates.ErrInvalidPlaceholders):
		return msgFieldError("body", "invalid_placeholders", "parameters must be {0}, {1}, … without gaps")
	case errors.Is(err, templates.ErrTooManyPending):
		return msgUnprocessable("too_many_pending", "Too many templates are waiting for review")
	}
	return err
}

// ledgerBalance reads a wallet (billing.Ledger).
type ledgerBalance interface {
	Balance(ctx context.Context, q db.Querier, tenantID string) (billing.Balance, error)
}

// inboundLister lists MO messages (inbound.Service).
type inboundLister interface {
	List(ctx context.Context, f inbound.Filter, p messaging.Page) ([]inbound.Message, string, error)
}

// msgTenant is the active account of the request; the gate guarantees
// one, and an empty one fails closed (403 no_account) so no query ever
// runs unscoped.
func msgTenant(ctx context.Context) (string, error) {
	if t := tenantOf(ctx); t != "" {
		return t, nil
	}
	return "", noAccount()
}

// msgPrincipal is the session principal with an active account.
func msgPrincipal(ctx context.Context) (*customers.Principal, error) {
	p := principalFrom(ctx)
	if p == nil {
		return nil, httpx.Unauthorized()
	}
	if p.TenantID == "" {
		return nil, noAccount()
	}
	return p, nil
}
