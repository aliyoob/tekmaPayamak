package messaging

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/jobs"
	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/platform/smsparts"
	"tekmapayamak/internal/provideraccounts"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/routing"
	"tekmapayamak/internal/settings"
	"tekmapayamak/internal/templates"
	"tekmapayamak/internal/tenant"
)

// Kind is the send shape of a request.
type Kind string

const (
	KindSMS Kind = "sms" // one body, many recipients
	KindP2P Kind = "p2p" // a body per recipient
	KindOTP Kind = "otp" // template + params, one recipient
)

// Source is where a request came from.
type Source string

const (
	SourceAPI   Source = "api"
	SourcePanel Source = "panel"
)

// ChargeState is the billing state of one message.
type ChargeState string

const (
	ChargeNone        ChargeState = "none"        // sandbox or zero price: no ledger involvement
	ChargeHeld        ChargeState = "held"        // reserved on the request's hold
	ChargeCaptured    ChargeState = "captured"    // charged
	ChargeReleased    ChargeState = "released"    // reservation returned
	ChargeRefunded    ChargeState = "refunded"    // charged, then refunded
	ChargeUncollected ChargeState = "uncollected" // capture failed (hold closed early); reconciled by ops
)

// Request is one send call (message_requests row).
type Request struct {
	ID              string
	TenantID        string
	APIKeyID        string
	Live            bool
	Source          Source
	Kind            Kind
	Class           routing.TrafficClass
	LineID          string
	LineNumber      string
	LineClass       lines.Class
	Body            string // broadcast body, or the rendered template text
	TemplateID      string
	TemplateParts   int
	Params          []string
	SendAt          *time.Time
	ClientRef       string
	RecipientsTotal int // recipients (sms/otp) or messages (p2p) in the call, rejected ones included
	RejectedTotal   int // skipped at intake (Rejection), never stored as messages
	HoldID          string
	HoldAmount      money.Rial
	Flagged         bool
	CanceledAt      *time.Time
	CreatedAt       time.Time
}

// Created is the number of messages the request created: every recipient
// of the call is either a message or a rejection. The APIs report it as
// `recipients` ("Messages created"), next to `rejected`.
func (r *Request) Created() int { return r.RecipientsTotal - r.RejectedTotal }

// Message is one recipient of a request (messages row).
type Message struct {
	ID            string
	RequestID     string
	TenantID      string
	Live          bool
	Seq           int
	MSISDN        string
	Operator      msisdn.Operator
	Body          string // P2P only; otherwise the request body
	Encoding      smsparts.Encoding
	Parts         int
	Class         routing.TrafficClass
	LineNumber    string
	Status        providers.Status
	StatusAt      time.Time
	NotBefore     *time.Time
	AccountID     string
	TriedAccounts []string
	Attempts      int
	BatchRef      string
	ProviderRef   string
	ErrorCode     string
	ErrorMessage  string
	Price         billing.Charge
	Cost          money.Rial
	PriceListID   string
	HoldID        string
	ChargeState   ChargeState
	SubmittedAt   *time.Time
	FinalAt       *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Event is one timeline entry of a message.
type Event struct {
	ID        int64
	MessageID string
	From      providers.Status // "" for the first event
	To        providers.Status
	Source    string
	RawCode   string
	Detail    string
	At        time.Time
}

// EventPublisher records customer webhook events in the caller's
// transaction (implemented by webhooks.Service).
type EventPublisher interface {
	Enqueue(ctx context.Context, tx pgx.Tx, tenantID, eventType, eventID string, data any) error
}

// DLRItem is one message whose delivery report must be followed.
type DLRItem struct {
	MessageID   string
	AccountID   string
	BatchRef    string
	ProviderRef string
	MSISDN      string
	SubmittedAt time.Time
	// Fast selects the short OTP poll schedule.
	Fast bool
	// Push: the provider pushes DLRs (EventSink) or has none; only expiry
	// is tracked.
	Push bool
}

// DLRScheduler is implemented by package dlr.
type DLRScheduler interface {
	Schedule(ctx context.Context, tx pgx.Tx, items []DLRItem) error
	// Forget drops the schedule of messages that reached a final status.
	Forget(ctx context.Context, tx pgx.Tx, messageIDs []string) error
	// EnsureExpiry adds an expiry-only row for a message that has none
	// (an existing schedule is kept).
	EnsureExpiry(ctx context.Context, tx pgx.Tx, item DLRItem) error
}

// AdapterSource resolves adapters (providers.Manager).
type AdapterSource interface {
	Get(acc providers.Account) (providers.Adapter, error)
}

// Deps are the collaborators of Service. Every field is required except
// where noted.
type Deps struct {
	DB    *pgxpool.Pool
	Jobs  *jobs.Client // insert-only client (App.Jobs)
	Log   *slog.Logger
	Clock clock.Clock

	Ledger    billing.Ledger
	Pricer    billing.Pricer
	Tenants   tenant.Directory
	Lines     lines.Directory
	Templates templates.Directory
	Accounts  provideraccounts.Store
	Settings  settings.Reader

	Planner  *routing.Planner
	Circuits *routing.Circuits
	// Providers is this process's providers.Manager.
	Providers AdapterSource
	// Placement reports where adapters of a kind may be built
	// (providers.Registry.Placement).
	Placement func(providers.Kind) providers.Placement

	Webhooks EventPublisher
	// DLR may be set after New (package dlr depends on Service).
	DLR DLRScheduler

	// ShuttingDown reports that this process began stopping its workers
	// (App.ShuttingDown). A submit job then stops before claiming its next
	// chunk, so no provider call starts that the soft stop could cut off.
	// Optional: nil never shuts down.
	ShuttingDown func() bool
}

// Service is the messaging core: intake, submit worker, status changes and
// their billing effects, cancel and AMBIGUOUS resolution.
type Service struct {
	Deps

	qps *qpsLimiters
}

// New returns the messaging service.
func New(d Deps) *Service {
	if d.Clock == nil {
		d.Clock = clock.System{}
	}
	if d.Log == nil {
		d.Log = slog.New(slog.DiscardHandler)
	}
	return &Service{Deps: d, qps: newQPSLimiters()}
}

// shuttingDown reports whether this process is stopping its workers.
func (s *Service) shuttingDown() bool { return s.ShuttingDown != nil && s.ShuttingDown() }
