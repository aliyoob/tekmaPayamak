package notify

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/jobs"
	"tekmapayamak/internal/platform/money"
)

// ErrInvalidMobile is returned by OTP.Start for a msisdn that is not an
// Iranian mobile.
var ErrInvalidMobile = errors.New("notify: not an Iranian mobile")

// ErrNoSMSSender is returned when a system SMS must go out but no sender is
// configured (NOTIFY_SYSTEM_TENANT_ID unset outside dev/test).
var ErrNoSMSSender = errors.New("notify: system SMS is not configured")

// SMSSender sends one system SMS. wireCustomers implements it with
// messaging from the internal account NOTIFY_SYSTEM_TENANT_ID (its default
// service line, live, source panel). ref identifies the message for logs
// (a challenge or delivery id). An *httpx.Error with a 4xx status is a
// permanent refusal (no retry).
type SMSSender interface {
	SendSMS(ctx context.Context, to, body, ref string) error
}

// Recipient is a member of an account to tell about an event.
type Recipient struct {
	UserID string
	// Mobile is canonical 989…; Email is "" unless the user verified it.
	Mobile string
	Email  string
}

// Watcher is a member of an account (TenantID) that may receive a kind of
// notification (the low-balance check).
type Watcher struct {
	TenantID string
	Recipient
}

// Directory resolves who hears about an event. internal/customers
// implements it (it knows members and roles); it is set with
// Service.SetDirectory during wiring.
type Directory interface {
	// Recipients returns the members of tenantID to tell about kind: only
	// userID when it is set (and still a member), otherwise every member
	// whose role grants Audience(kind).
	Recipients(ctx context.Context, q db.Querier, tenantID, userID string, kind Kind) ([]Recipient, error)
	// Watchers returns every (account, member) pair whose role grants
	// Audience(kind), across accounts.
	Watchers(ctx context.Context, q db.Querier, kind Kind) ([]Watcher, error)
}

// Config tunes Service. Zero fields take the defaults of DefaultConfig.
type Config struct {
	CodeTTL      time.Duration // one-time code lifetime (2m)
	ResendAfter  time.Duration // minimum gap between two codes for one mobile and purpose (60s)
	MaxAttempts  int           // wrong codes per challenge (5)
	MobileHourly int           // codes per mobile per hour (5)
	IPHourly     int           // codes per client IP per hour (20)
	// DevOutbox (TEKMA_ENV dev/test) records every system SMS and email in
	// notify_dev_outbox.
	DevOutbox bool
	// PortalOrigin prefixes notification links in emails.
	PortalOrigin string
	// LowBalanceThreshold is the default threshold of the preferences.
	LowBalanceThreshold money.Rial
	// LowBalanceCooldown is the minimum gap between two low-balance alerts
	// of one account (24h).
	LowBalanceCooldown time.Duration
}

// DefaultConfig returns the plan's values (§5).
func DefaultConfig() Config {
	return Config{
		CodeTTL:             2 * time.Minute,
		ResendAfter:         60 * time.Second,
		MaxAttempts:         5,
		MobileHourly:        5,
		IPHourly:            20,
		LowBalanceThreshold: 1_000_000, // 100,000 toman
		LowBalanceCooldown:  24 * time.Hour,
	}
}

// Service implements OTP and Notifier, the notification lists and
// preferences, the delivery job and the periodic low-balance check. It is
// safe for concurrent use once built.
type Service struct {
	pool  *pgxpool.Pool
	jobs  *jobs.Client
	clock clock.Clock
	log   *slog.Logger
	cfg   Config
	sms   SMSSender
	dir   Directory
}

var (
	_ OTP      = (*Service)(nil)
	_ Notifier = (*Service)(nil)
)

// NewService returns a Service. jc is the insert-only River client
// (App.Jobs); sms may be nil (no system SMS: dev/test outbox only).
func NewService(pool *pgxpool.Pool, jc *jobs.Client, clk clock.Clock, log *slog.Logger, sms SMSSender, cfg Config) *Service {
	d := DefaultConfig()
	if cfg.CodeTTL <= 0 {
		cfg.CodeTTL = d.CodeTTL
	}
	if cfg.ResendAfter <= 0 {
		cfg.ResendAfter = d.ResendAfter
	}
	if cfg.MaxAttempts <= 0 {
		cfg.MaxAttempts = d.MaxAttempts
	}
	if cfg.MobileHourly <= 0 {
		cfg.MobileHourly = d.MobileHourly
	}
	if cfg.IPHourly <= 0 {
		cfg.IPHourly = d.IPHourly
	}
	if cfg.LowBalanceThreshold <= 0 {
		cfg.LowBalanceThreshold = d.LowBalanceThreshold
	}
	if cfg.LowBalanceCooldown <= 0 {
		cfg.LowBalanceCooldown = d.LowBalanceCooldown
	}
	cfg.PortalOrigin = strings.TrimRight(cfg.PortalOrigin, "/")
	if clk == nil {
		clk = clock.System{}
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Service{pool: pool, jobs: jc, clock: clk, log: log, cfg: cfg, sms: sms}
}

// SetDirectory sets who receives notifications (internal/customers). Call
// it during wiring, before the Service is used.
func (s *Service) SetDirectory(d Directory) { s.dir = d }

// Config returns the effective configuration.
func (s *Service) Config() Config { return s.cfg }

func (s *Service) now() time.Time { return s.clock.Now().UTC().Truncate(time.Microsecond) }

func nullStr(v string) any {
	if v == "" {
		return nil
	}
	return v
}
