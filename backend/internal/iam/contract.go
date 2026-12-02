package iam

// This file is the cross-module contract for admin authorization. Modules
// that contribute admin routes (via app.AddAdminRoutes) guard them with
// RequirePermission; they must not import internal/adminapi or
// internal/app. The admin session middleware (owned by core, in adminapi)
// authenticates the session, resolves the admin's roles to permissions with
// PermissionsFor and stores the result with WithAdmin.

import (
	"context"
	"net/http"
	"slices"

	"tekmapayamak/internal/platform/httpx"
)

// Permission is a fine-grained admin capability. Values are stable API
// identifiers: they appear in the Admin API (Permission enum in
// api/admin/core.yaml, Me.permissions) and the admin panel hides UI based
// on them. Never rename a value; add new ones instead.
type Permission string

// Permission values. "*.read" permissions only allow viewing; every
// mutating endpoint requires a write/manage/create/approve permission.
const (
	PermTenantsRead      Permission = "tenants.read"
	PermTenantsWrite     Permission = "tenants.write"
	PermTenantsKYC       Permission = "tenants.kyc" // review KYC documents, approve/reject
	PermAPIKeysManage    Permission = "apikeys.manage"
	PermLinesRead        Permission = "lines.read"
	PermLinesWrite       Permission = "lines.write"
	PermProvidersRead    Permission = "providers.read"
	PermProvidersManage  Permission = "providers.manage" // accounts, secrets, checks
	PermWalletRead       Permission = "wallet.read"
	PermTopupCreate      Permission = "wallet.topup.create"
	PermTopupApprove     Permission = "wallet.topup.approve"
	PermAdjustCreate     Permission = "wallet.adjust.create"  // request a manual adjustment
	PermAdjustApprove    Permission = "wallet.adjust.approve" // approve another admin's request
	PermPriceListsRead   Permission = "pricelists.read"
	PermPriceListsWrite  Permission = "pricelists.write"
	PermTemplatesRead    Permission = "templates.read"
	PermTemplatesReview  Permission = "templates.review"
	PermAdminsRead       Permission = "admins.read"
	PermAdminsManage     Permission = "admins.manage"
	PermAuditRead        Permission = "audit.read"
	PermSettingsRead     Permission = "settings.read"
	PermSettingsManage   Permission = "settings.manage"
	PermMessagesRead     Permission = "messages.read"
	PermMessagesManage   Permission = "messages.manage" // cancel, resolve AMBIGUOUS, resend
	PermModerationReview Permission = "moderation.review"
	PermSmartManage      Permission = "smart.manage"
	PermVoiceManage      Permission = "voice.manage"
	PermReportsRead      Permission = "reports.read"
	// Customer portal (docs/customer-panel-plan.md §4.8): the KYC review
	// queue and decisions, exporting a sender's identity file for
	// authorities, and support tickets / line requests.
	PermKYCReview     Permission = "kyc.review"
	PermKYCExport     Permission = "kyc.export"
	PermSupportManage Permission = "support.manage"
)

// allPermissions is every Permission in declaration order.
var allPermissions = []Permission{
	PermTenantsRead, PermTenantsWrite, PermTenantsKYC, PermAPIKeysManage,
	PermLinesRead, PermLinesWrite, PermProvidersRead, PermProvidersManage,
	PermWalletRead, PermTopupCreate, PermTopupApprove, PermAdjustCreate, PermAdjustApprove,
	PermPriceListsRead, PermPriceListsWrite, PermTemplatesRead, PermTemplatesReview,
	PermAdminsRead, PermAdminsManage, PermAuditRead, PermSettingsRead, PermSettingsManage,
	PermMessagesRead, PermMessagesManage, PermModerationReview, PermSmartManage,
	PermVoiceManage, PermReportsRead, PermKYCReview, PermKYCExport, PermSupportManage,
}

// AllPermissions returns a new slice with every defined Permission in
// declaration order.
func AllPermissions() []Permission { return slices.Clone(allPermissions) }

// Valid reports whether p is a defined Permission.
func (p Permission) Valid() bool { return slices.Contains(allPermissions, p) }

// Role is a named, fixed bundle of permissions assigned to admin users. An
// admin may hold several roles; their effective permissions are the union
// (see PermissionsFor).
type Role string

// Role values (RoleName enum in api/admin/core.yaml).
const (
	RoleSuperAdmin Role = "super_admin"
	RoleFinance    Role = "finance"
	RoleSupport    Role = "support"
	RoleCompliance Role = "compliance"
	RoleOperations Role = "operations"
	RoleReadOnly   Role = "read_only"
)

// Valid reports whether r is a defined Role.
func (r Role) Valid() bool {
	_, ok := RolePermissions[r]
	return ok
}

// RolePermissions maps every Role to its permissions. It is the single
// source of truth for RBAC (the Admin API's GET /roles serves it); treat it
// as read-only — callers must not modify the map or its slices. Use
// PermissionsFor to resolve an admin's roles.
//
//   - super_admin: every permission.
//   - finance: wallet.*, pricelists.*, tenants.read, reports.read, audit.read.
//   - support: tenants.read/write, apikeys.manage, lines.read, templates.read, messages.read,
//     support.manage.
//   - compliance: tenants.read, tenants.kyc, kyc.review, kyc.export, templates.read/review,
//     moderation.review, messages.read, audit.read.
//   - operations: providers.*, lines.*, messages.*, settings.read, reports.read,
//     voice.manage, smart.manage.
//   - read_only: every *.read permission.
var RolePermissions = map[Role][]Permission{
	RoleSuperAdmin: AllPermissions(),
	RoleFinance: {
		PermWalletRead, PermTopupCreate, PermTopupApprove, PermAdjustCreate, PermAdjustApprove,
		PermPriceListsRead, PermPriceListsWrite,
		PermTenantsRead, PermReportsRead, PermAuditRead,
	},
	RoleSupport: {
		PermTenantsRead, PermTenantsWrite, PermAPIKeysManage,
		PermLinesRead, PermTemplatesRead, PermMessagesRead, PermSupportManage,
	},
	RoleCompliance: {
		PermTenantsRead, PermTenantsKYC, PermTemplatesRead, PermTemplatesReview,
		PermModerationReview, PermMessagesRead, PermAuditRead, PermKYCReview, PermKYCExport,
	},
	RoleOperations: {
		PermProvidersRead, PermProvidersManage, PermLinesRead, PermLinesWrite,
		PermMessagesRead, PermMessagesManage, PermSettingsRead, PermReportsRead,
		PermVoiceManage, PermSmartManage,
	},
	RoleReadOnly: {
		PermTenantsRead, PermLinesRead, PermProvidersRead, PermWalletRead,
		PermPriceListsRead, PermTemplatesRead, PermAdminsRead, PermAuditRead,
		PermSettingsRead, PermMessagesRead, PermReportsRead,
	},
}

// PermissionsFor returns the union of the permissions of roles, without
// duplicates, in declaration order. Unknown roles contribute nothing, so a
// role removed from the code fails closed.
func PermissionsFor(roles ...Role) []Permission {
	granted := make(map[Permission]bool, len(allPermissions))
	for _, r := range roles {
		for _, p := range RolePermissions[r] {
			granted[p] = true
		}
	}
	out := make([]Permission, 0, len(granted))
	for _, p := range allPermissions {
		if granted[p] {
			out = append(out, p)
		}
	}
	return out
}

// AdminPrincipal is the authenticated admin user of the current Admin API
// request. Permissions is the already-resolved union of the admin's roles
// (PermissionsFor); authorization checks use only Permissions, never role
// names.
type AdminPrincipal struct {
	ID          string // admin_users.id (UUID); recorded as the actor in audit logs
	Name        string // display name for audit logs and UI
	Permissions []Permission
}

// Has reports whether the principal holds permission p.
func (a AdminPrincipal) Has(p Permission) bool { return slices.Contains(a.Permissions, p) }

type adminCtxKey struct{}

// WithAdmin returns a copy of ctx carrying p. The admin session middleware
// calls it once per authenticated request. Permissions is copied, so later
// changes to the caller's slice do not affect the stored principal.
func WithAdmin(ctx context.Context, p AdminPrincipal) context.Context {
	p.Permissions = slices.Clone(p.Permissions)
	return context.WithValue(ctx, adminCtxKey{}, p)
}

// AdminFrom returns the admin stored by WithAdmin. ok is false when the
// request is not authenticated as an admin. Callers must not modify the
// returned Permissions slice.
func AdminFrom(ctx context.Context) (p AdminPrincipal, ok bool) {
	p, ok = ctx.Value(adminCtxKey{}).(AdminPrincipal)
	return p, ok
}

// RequirePermission returns middleware that lets a request through only if
// its context carries an AdminPrincipal (WithAdmin) holding p. Otherwise it
// writes an RFC 9457 problem: 401 "unauthorized" when no admin is present,
// 403 "forbidden" (detail names the missing permission) when the admin
// lacks p. It must run after the admin session middleware.
func RequirePermission(p Permission) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			admin, ok := AdminFrom(r.Context())
			if !ok {
				httpx.WriteError(w, r, nil, httpx.Unauthorized())
				return
			}
			if !admin.Has(p) {
				e := httpx.Forbidden()
				e.Detail = "missing permission " + string(p)
				httpx.WriteError(w, r, nil, e)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
