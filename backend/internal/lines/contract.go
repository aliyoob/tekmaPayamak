// Package lines owns the sender-number inventory (سرشماره‌ها), their
// assignment to tenants and provider accounts, and the job that syncs the
// inventory from providers (providers.AccountInspector.Lines). Owner: core
// session.
//
// This file is the contract the messaging core, inbound poller and voice
// module depend on; they build against fakes of Directory.
package lines

import (
	"context"
	"errors"

	"tekmapayamak/internal/platform/db"
)

var (
	ErrNotFound     = errors.New("lines: not found")
	ErrNotAllowed   = errors.New("lines: tenant may not use this line")
	ErrLineInactive = errors.New("lines: line inactive")
)

// Class is the regulatory traffic class of a line. Iranian rules (and the
// 1405 sender-identity plan) separate advertising from service/OTP traffic.
type Class string

const (
	ClassAdvertising Class = "advertising" // تبلیغاتی — sending window & opt-out rules apply
	ClassService     Class = "service"     // خدماتی
	ClassOTP         Class = "otp"         // تراکنشی/احراز هویت
)

// Type is the medium.
type Type string

const (
	TypeSMS   Type = "sms"
	TypeVoice Type = "voice"
)

// Status of a line.
type Status string

const (
	StatusActive   Status = "active"
	StatusInactive Status = "inactive"
	StatusExpired  Status = "expired"
)

// Line is a sender number and where it can be sent from.
type Line struct {
	ID string
	// Number is exactly as providers expect and report it, e.g.
	// "50003123". It is unique across all lines (SMS and voice).
	Number string
	Type   Type
	Class  Class
	Status Status
	// TenantID is empty for shared/system lines.
	TenantID string
	// Shared lines may be used by any tenant permitted by policy.
	Shared bool
	// Inbound reports whether MO (mobile-originated) messages to this
	// number are collected: pull providers poll it, push providers'
	// deliveries are accepted. Only meaningful for TypeSMS; false for
	// TypeVoice (core.yaml Line.inbound, which also gives the defaults).
	Inbound bool
	// ProviderAccountIDs lists upstream accounts that own/serve this
	// number, in preference order. Routing may only pick among these.
	ProviderAccountIDs []string
}

// Directory resolves lines for the messaging core and the inbound module.
// Methods are plain reads; q may be a transaction or the pool.
type Directory interface {
	// ResolveForTenant returns the line by number if tenantID may send
	// from it (ErrNotFound / ErrNotAllowed / ErrLineInactive otherwise).
	ResolveForTenant(ctx context.Context, q db.Querier, tenantID, number string) (Line, error)
	// Default returns the tenant's default line for a class (used when the
	// API caller omits a sender, e.g. OTP).
	Default(ctx context.Context, q db.Querier, tenantID string, class Class, typ Type) (Line, error)
	// ByNumber returns the line with this exact number in any status, or
	// ErrNotFound. The inbound module uses it to attribute an MO message
	// (providers.InboundMessage.Line) to Line.TenantID; MO to a shared
	// line ("" TenantID) is stored without a tenant.
	ByNumber(ctx context.Context, q db.Querier, number string) (Line, error)
	// ListInbound returns the active SMS lines with Inbound set that
	// providerAccountID serves (it appears in ProviderAccountIDs), ordered
	// by Number; an empty slice when there are none. The inbound poller
	// calls it each cycle for every active account whose adapter
	// implements providers.InboundPuller.
	ListInbound(ctx context.Context, q db.Querier, providerAccountID string) ([]Line, error)
}

// TenantLister is an optional extension of Directory: callers type-assert
// a Directory to it (the Public API's GET /v1/lines does, and answers 501
// without it). lines.Service implements it.
type TenantLister interface {
	// ListForTenant returns the lines tenantID may send from right now —
	// exactly the ones ResolveForTenant accepts: its dedicated lines and
	// the shared ones, active and not past their expiry, SMS and voice —
	// ordered by Number; an empty slice when there are none.
	ListForTenant(ctx context.Context, q db.Querier, tenantID string) ([]Line, error)
}
