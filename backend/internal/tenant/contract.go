// Package tenant owns customer organizations, their users, API keys, IP
// allowlists, KYC state and limits. Owner: core session.
//
// This file is the contract other modules (messaging, publicapi, voice,
// smart) depend on; they build against fakes of Directory while core
// implements it.
package tenant

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"

	"tekmapayamak/internal/platform/db"
)

var (
	ErrNotFound      = errors.New("tenant: not found")
	ErrInvalidAPIKey = errors.New("tenant: invalid api key")
	ErrIPNotAllowed  = errors.New("tenant: client ip not allowed")
	// ErrKYCRequired is returned when a tenant would become active without
	// verified KYC. The Admin API maps it to 409 problem+json with code
	// CodeKYCRequired.
	ErrKYCRequired = errors.New("tenant: kyc verification required")
	// ErrInvalidStatus is returned for an unknown Status value.
	ErrInvalidStatus = errors.New("tenant: invalid status")
)

// CodeKYCRequired is the stable problem+json code for ErrKYCRequired.
const CodeKYCRequired = "kyc_required"

// Status of a tenant (TenantStatus in api/admin/core.yaml).
type Status string

const (
	// StatusPendingKYC is the initial status: the tenant exists but may not
	// send until KYC is verified and an admin (or KYC approval) activates it.
	StatusPendingKYC Status = "pending_kyc"
	// StatusActive may send. Invariant enforced by core (service and DB):
	// a tenant is active only while its KYCStatus is KYCVerified.
	StatusActive    Status = "active"
	StatusSuspended Status = "suspended" // temporarily blocked by an admin
	StatusClosed    Status = "closed"    // terminated
)

// Valid reports whether s is a defined Status.
func (s Status) Valid() bool {
	switch s {
	case StatusPendingKYC, StatusActive, StatusSuspended, StatusClosed:
		return true
	}
	return false
}

// CanSend reports whether the status alone allows submitting traffic.
// Prefer Tenant.CanSend, which also checks KYC.
func (s Status) CanSend() bool { return s == StatusActive }

// KYCStatus is the know-your-customer review state of a tenant (kycStatus
// in api/admin/core.yaml).
type KYCStatus string

const (
	KYCNotSubmitted KYCStatus = "not_submitted" // no documents uploaded yet
	KYCChecking     KYCStatus = "checking"      // automatic inquiries running (portal KYC)
	KYCPending      KYCStatus = "pending"       // documents uploaded, awaiting review
	KYCVerified     KYCStatus = "verified"      // approved by an admin with tenants.kyc
	KYCRejected     KYCStatus = "rejected"      // rejected; the tenant may resubmit (→ pending)
)

// Level1DailyLimit caps the default daily limit of tenants below KYC level
// 2 (plan §4.2: shared line, low limit). An admin override replaces it.
const Level1DailyLimit = 2000

// Valid reports whether k is a defined KYCStatus.
func (k KYCStatus) Valid() bool {
	switch k {
	case KYCNotSubmitted, KYCChecking, KYCPending, KYCVerified, KYCRejected:
		return true
	}
	return false
}

// CheckStatusChange validates moving a tenant to status to while its KYC
// state is kyc. It returns ErrInvalidStatus for an unknown status and
// ErrKYCRequired when to is StatusActive but kyc is not KYCVerified.
// Other statuses (pending_kyc, suspended, closed) need no KYC. Core calls
// it for every status change; consumers' fakes should too.
func CheckStatusChange(to Status, kyc KYCStatus) error {
	if !to.Valid() {
		return fmt.Errorf("%w: %q", ErrInvalidStatus, to)
	}
	if to == StatusActive && kyc != KYCVerified {
		return ErrKYCRequired
	}
	return nil
}

// Tenant is the read view other modules need. Directory.Get returns
// effective values: consumers never apply defaults themselves.
type Tenant struct {
	ID        string
	Name      string
	Status    Status
	KYCStatus KYCStatus
	// KYCLevel is the verification level reached (docs/customer-panel-plan.md
	// §4.2): 0 signup only, 1 automatic basic checks, 2 full. Verified
	// tenants have level >= 1. Messaging requires level 2 for advertising
	// lines (code kyc_level_required).
	KYCLevel int
	// DailyMessageLimit is the effective maximum number of messages
	// (recipients, not parts) the tenant may submit per Tehran calendar day:
	// the tenant's override when set, otherwise the system default
	// (settings.Settings.DefaultDailyMessageLimit), capped at
	// Level1DailyLimit while KYCLevel < 2. Core always returns
	// > 0; 0 (only possible from partial fakes) means no limit is enforced.
	DailyMessageLimit int64
	// MaxTPS is the effective maximum submit rate (messages per second)
	// for the tenant, resolved like DailyMessageLimit from
	// settings.Settings.DefaultMaxTPS. Core always returns > 0; 0 means
	// no limit is enforced.
	MaxTPS int
	// PriceListID is the tenant's price list ("" = the default list).
	// Informational for consumers: billing.Pricer resolves it itself.
	PriceListID string
	// RefundUndelivered reports whether a message that ends UNDELIVERED,
	// EXPIRED or UNKNOWN is refunded to the tenant. false — the zero value
	// and the market default (plan §8) — keeps it charged. Rejections,
	// FAILED and CANCELED are always released/refunded regardless.
	RefundUndelivered bool
}

// CanSend reports whether the tenant may submit traffic: it must be active
// and KYC-verified. Core keeps these consistent (active implies verified);
// checking both makes a partly filled fake fail closed.
func (t Tenant) CanSend() bool { return t.Status.CanSend() && t.KYCStatus == KYCVerified }

// Scope is an API key permission.
type Scope string

const (
	ScopeSMSSend   Scope = "sms:send"
	ScopeOTPSend   Scope = "otp:send"
	ScopeVoiceSend Scope = "voice:send"
	ScopeRead      Scope = "messages:read"
	ScopeInbound   Scope = "inbound:read"
	ScopeAccount   Scope = "account:read"
)

// APIKeyPrincipal is the authenticated caller of the Public API.
type APIKeyPrincipal struct {
	TenantID string
	KeyID    string // api_keys.id, recorded on messages for audit
	Scopes   []Scope
	// Live is true for an sk_live_ key (real traffic) and false for an
	// sk_test_ sandbox key. Sandbox rule, the same in every environment
	// (dev, test, staging, prod): for a request made with Live == false,
	// messaging never calls a real provider adapter, never routes to a
	// provider account and needs no registered fake kind; it simulates the
	// outcome in-process the way providers/fake would (accepted, then a
	// final status). It never holds, captures or refunds through
	// billing.Ledger, and the request does not count against the tenant's
	// limits (DailyMessageLimit, MaxTPS). Everything else (authentication,
	// scopes, intake validation, Tenant.CanSend) applies as for live keys.
	Live bool
}

// Has reports whether the principal holds scope s.
func (p APIKeyPrincipal) Has(s Scope) bool { return slices.Contains(p.Scopes, s) }

type apiKeyCtxKey struct{}

// WithAPIKey returns a copy of ctx carrying p. The Public API's
// authentication middleware calls it once per request after
// Directory.AuthenticateAPIKey succeeds. Scopes is copied, so later
// changes to the caller's slice do not affect the stored principal.
func WithAPIKey(ctx context.Context, p APIKeyPrincipal) context.Context {
	p.Scopes = slices.Clone(p.Scopes)
	return context.WithValue(ctx, apiKeyCtxKey{}, p)
}

// APIKeyFrom returns the principal stored by WithAPIKey. ok is false when
// the request is not authenticated with an API key. Callers must not
// modify the returned Scopes slice.
func APIKeyFrom(ctx context.Context) (p APIKeyPrincipal, ok bool) {
	p, ok = ctx.Value(apiKeyCtxKey{}).(APIKeyPrincipal)
	return p, ok
}

// Directory is what the messaging core and Public API need from tenants.
type Directory interface {
	// Get returns the tenant with effective limits (see Tenant), or
	// ErrNotFound. It returns tenants in every status; callers gate
	// traffic with Tenant.CanSend.
	Get(ctx context.Context, q db.Querier, tenantID string) (Tenant, error)
	// AuthenticateAPIKey validates a raw key ("sk_live_…" / "sk_test_…")
	// presented by clientIP. It returns ErrInvalidAPIKey for an unknown,
	// revoked or expired key and ErrIPNotAllowed when the key has an IP
	// allowlist that does not contain clientIP. It does not check the
	// tenant's status: callers load the tenant with Get and check CanSend
	// before accepting traffic. Must be constant-time with respect to the
	// secret part.
	AuthenticateAPIKey(ctx context.Context, rawKey string, clientIP netip.Addr) (APIKeyPrincipal, error)
}
