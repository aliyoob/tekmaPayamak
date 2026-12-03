// Package customers owns the people who use the customer portal: users
// (mobile + password, optional email and TOTP), their memberships in
// customer accounts (tenants) with a role, invitations, sessions and the
// login challenges. Owner: portal session (docs/customer-panel-plan.md §5).
//
// Customer auth is separate from admin auth (internal/iam): its own
// tables, cookie (tekma_portal_session) and permissions.
//
// This file is the contract the portal API gate (internal/portalapi) and
// other modules rely on: roles, permissions and the principal in the
// request context. The service lives in this package.
package customers

import (
	"context"
	"errors"
	"slices"
)

// Errors shared by the gate and the modules.
var (
	// ErrSessionInvalid: unknown, expired or revoked session token.
	ErrSessionInvalid = errors.New("customers: session invalid")
)

// Role of a user in one customer account (Role in api/portal/openapi.yaml).
type Role string

const (
	RoleOwner     Role = "owner"     // everything, incl. team and money; exactly one per account
	RoleAdmin     Role = "admin"     // everything except ownership
	RoleFinance   Role = "finance"   // wallet and invoices
	RoleSender    Role = "sender"    // send, phone book, reports
	RoleDeveloper Role = "developer" // API keys, webhooks, logs
	RoleViewer    Role = "viewer"    // read only
)

// Valid reports whether r is a defined role.
func (r Role) Valid() bool {
	_, ok := RolePermissions[r]
	return ok
}

// Permission is what an operation needs (x-permission in the portal spec).
type Permission string

const (
	PermAccountManage    Permission = "account.manage"
	PermActivityRead     Permission = "activity.read"
	PermTeamManage       Permission = "team.manage"
	PermKYCManage        Permission = "kyc.manage"
	PermWalletRead       Permission = "wallet.read"
	PermWalletPay        Permission = "wallet.pay"
	PermMessagesSend     Permission = "messages.send"
	PermMessagesRead     Permission = "messages.read"
	PermTemplatesManage  Permission = "templates.manage"
	PermContactsRead     Permission = "contacts.read"
	PermContactsManage   Permission = "contacts.manage"
	PermLinesRequest     Permission = "lines.request"
	PermDevelopersManage Permission = "developers.manage"
	PermSupportUse       Permission = "support.use"
)

// PermSession is the x-permission value of operations any member may use.
// It is not a Permission a role holds.
const PermSession = "session"

// allPermissions lists every Permission in spec order.
var allPermissions = []Permission{
	PermAccountManage, PermActivityRead, PermTeamManage, PermKYCManage, PermWalletRead, PermWalletPay,
	PermMessagesSend, PermMessagesRead, PermTemplatesManage, PermContactsRead, PermContactsManage,
	PermLinesRequest, PermDevelopersManage, PermSupportUse,
}

// AllPermissions returns every permission.
func AllPermissions() []Permission { return slices.Clone(allPermissions) }

// Valid reports whether p is a defined permission.
func (p Permission) Valid() bool { return slices.Contains(allPermissions, p) }

// RolePermissions is fixed in code, like iam.RolePermissions; the portal
// spec's Role.x-role-permissions mirrors it (a test checks).
var RolePermissions = map[Role][]Permission{
	RoleOwner: allPermissions,
	RoleAdmin: allPermissions,
	RoleFinance: {
		PermWalletRead, PermWalletPay, PermMessagesRead, PermSupportUse,
	},
	RoleSender: {
		PermMessagesSend, PermMessagesRead, PermTemplatesManage, PermContactsRead, PermContactsManage, PermSupportUse,
	},
	RoleDeveloper: {
		PermMessagesRead, PermTemplatesManage, PermDevelopersManage, PermSupportUse,
	},
	RoleViewer: {
		PermWalletRead, PermMessagesRead, PermContactsRead, PermSupportUse,
	},
}

// Has reports whether role r grants p.
func (r Role) Has(p Permission) bool { return slices.Contains(RolePermissions[r], p) }

// Principal is the authenticated portal user of a request, acting in one
// account. The gate builds it from the session; handlers read it with
// PrincipalFrom and scope every query by TenantID.
type Principal struct {
	UserID    string
	UserName  string
	Mobile    string // canonical 989…; log only through logx.MaskMSISDN
	SessionID string
	// TenantID is the active account; "" when the user belongs to none
	// (operations outside /auth/* then answer 403 no_account).
	TenantID string
	// Role in TenantID ("" when TenantID is "").
	Role Role
}

// Has reports whether the principal's role in the active account grants p.
func (p Principal) Has(perm Permission) bool { return p.TenantID != "" && p.Role.Has(perm) }

type principalKey struct{}

// WithPrincipal returns ctx carrying p (set by the portal API gate).
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// PrincipalFrom returns the principal stored by WithPrincipal.
func PrincipalFrom(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok
}

// Authenticated is a valid session resolved from its cookie value.
type Authenticated struct {
	Principal Principal
	// CSRFToken is the value non-GET requests must send in X-CSRF-Token.
	CSRFToken string
}

// SessionAuthenticator resolves the portal session cookie (implemented by
// Service). It returns ErrSessionInvalid for an unknown, expired or
// revoked token and slides the idle timeout of a valid one.
type SessionAuthenticator interface {
	Authenticate(ctx context.Context, token string) (Authenticated, error)
}
