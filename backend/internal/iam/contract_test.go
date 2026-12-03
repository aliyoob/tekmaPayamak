package iam

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestPermissionValuesAreUniqueAndValid(t *testing.T) {
	seen := map[Permission]bool{}
	for _, p := range AllPermissions() {
		if seen[p] {
			t.Errorf("duplicate permission %q", p)
		}
		seen[p] = true
		if !p.Valid() {
			t.Errorf("%q.Valid() = false", p)
		}
	}
	if got, want := len(seen), 31; got != want {
		t.Errorf("len(AllPermissions()) = %d, want %d (update the list and the spec together)", got, want)
	}
	for _, p := range []Permission{"", "tenants", "wallet.adjust", "TENANTS.READ"} {
		if p.Valid() {
			t.Errorf("%q.Valid() = true, want false", p)
		}
	}
}

func TestRolePermissions(t *testing.T) {
	var reads []Permission
	for _, p := range AllPermissions() {
		if strings.HasSuffix(string(p), ".read") {
			reads = append(reads, p)
		}
	}
	tests := []struct {
		role Role
		want []Permission
	}{
		{RoleSuperAdmin, AllPermissions()},
		{RoleFinance, []Permission{
			PermTenantsRead, PermWalletRead, PermTopupCreate, PermTopupApprove,
			PermAdjustCreate, PermAdjustApprove, PermPriceListsRead, PermPriceListsWrite,
			PermAuditRead, PermReportsRead,
		}},
		{RoleSupport, []Permission{
			PermTenantsRead, PermTenantsWrite, PermAPIKeysManage, PermLinesRead,
			PermTemplatesRead, PermMessagesRead, PermSupportManage,
		}},
		{RoleCompliance, []Permission{
			PermTenantsRead, PermTenantsKYC, PermTemplatesRead, PermTemplatesReview,
			PermAuditRead, PermMessagesRead, PermModerationReview, PermKYCReview, PermKYCExport,
		}},
		{RoleOperations, []Permission{
			PermLinesRead, PermLinesWrite, PermProvidersRead, PermProvidersManage,
			PermSettingsRead, PermMessagesRead, PermMessagesManage, PermSmartManage,
			PermVoiceManage, PermReportsRead,
		}},
		{RoleReadOnly, reads},
	}
	if len(tests) != len(RolePermissions) {
		t.Fatalf("RolePermissions has %d roles, test covers %d", len(RolePermissions), len(tests))
	}
	for _, tt := range tests {
		t.Run(string(tt.role), func(t *testing.T) {
			if !tt.role.Valid() {
				t.Fatalf("%q.Valid() = false", tt.role)
			}
			// PermissionsFor returns declaration order without duplicates;
			// normalize puts the expectation in the same form.
			got := PermissionsFor(tt.role)
			if want := normalize(tt.want); !slices.Equal(got, want) {
				t.Errorf("PermissionsFor(%q) =\n %v\nwant\n %v", tt.role, got, want)
			}
			if len(RolePermissions[tt.role]) != len(got) {
				t.Errorf("RolePermissions[%q] has duplicates", tt.role)
			}
			for _, p := range RolePermissions[tt.role] {
				if !p.Valid() {
					t.Errorf("role %q has undefined permission %q", tt.role, p)
				}
			}
		})
	}
	if Role("owner").Valid() {
		t.Error(`Role("owner").Valid() = true`)
	}
}

func normalize(ps []Permission) []Permission {
	var out []Permission
	for _, p := range AllPermissions() {
		if slices.Contains(ps, p) {
			out = append(out, p)
		}
	}
	return out
}

func TestPermissionsForUnion(t *testing.T) {
	tests := []struct {
		name  string
		roles []Role
		want  []Permission
	}{
		{"none", nil, []Permission{}},
		{"unknown role fails closed", []Role{"ghost"}, []Permission{}},
		{"support+compliance", []Role{RoleSupport, RoleCompliance}, []Permission{
			PermTenantsRead, PermTenantsWrite, PermTenantsKYC, PermAPIKeysManage, PermLinesRead,
			PermTemplatesRead, PermTemplatesReview, PermAuditRead, PermMessagesRead, PermModerationReview,
			PermKYCReview, PermKYCExport, PermSupportManage,
		}},
		{"duplicate role", []Role{RoleSupport, RoleSupport}, PermissionsFor(RoleSupport)},
		{"super_admin absorbs others", []Role{RoleReadOnly, RoleSuperAdmin}, AllPermissions()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := PermissionsFor(tt.roles...); !slices.Equal(got, tt.want) {
				t.Errorf("PermissionsFor(%v) = %v, want %v", tt.roles, got, tt.want)
			}
		})
	}
}

func TestAllPermissionsReturnsCopy(t *testing.T) {
	a := AllPermissions()
	a[0] = "mutated"
	if AllPermissions()[0] == "mutated" {
		t.Fatal("AllPermissions exposes its backing array")
	}
}

func TestAdminContext(t *testing.T) {
	if _, ok := AdminFrom(context.Background()); ok {
		t.Fatal("AdminFrom(empty ctx) ok = true")
	}
	perms := []Permission{PermTenantsRead}
	ctx := WithAdmin(context.Background(), AdminPrincipal{ID: "a1", Name: "Sara", Permissions: perms})
	perms[0] = PermAdminsManage // must not leak into the stored principal
	got, ok := AdminFrom(ctx)
	if !ok || got.ID != "a1" || got.Name != "Sara" {
		t.Fatalf("AdminFrom = %+v, %v", got, ok)
	}
	if !got.Has(PermTenantsRead) || got.Has(PermAdminsManage) {
		t.Errorf("stored permissions = %v, want [%s]", got.Permissions, PermTenantsRead)
	}
}

func TestRequirePermission(t *testing.T) {
	tests := []struct {
		name       string
		admin      *AdminPrincipal
		wantStatus int
		wantCode   string
	}{
		{"no admin", nil, http.StatusUnauthorized, "unauthorized"},
		{"lacks permission", &AdminPrincipal{ID: "a1", Permissions: []Permission{PermTenantsRead}}, http.StatusForbidden, "forbidden"},
		{"no permissions", &AdminPrincipal{ID: "a1"}, http.StatusForbidden, "forbidden"},
		{"has permission", &AdminPrincipal{ID: "a1", Permissions: []Permission{PermTenantsRead, PermTenantsWrite}}, http.StatusNoContent, ""},
		{"super admin", &AdminPrincipal{ID: "a1", Permissions: PermissionsFor(RoleSuperAdmin)}, http.StatusNoContent, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			called := false
			h := RequirePermission(PermTenantsWrite)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				w.WriteHeader(http.StatusNoContent)
			}))
			req := httptest.NewRequest(http.MethodPost, "/admin/v1/tenants", nil)
			if tt.admin != nil {
				req = req.WithContext(WithAdmin(req.Context(), *tt.admin))
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if called != (tt.wantCode == "") {
				t.Fatalf("next called = %v", called)
			}
			if tt.wantCode == "" {
				return
			}
			if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/problem+json") {
				t.Errorf("Content-Type = %q", ct)
			}
			var body struct {
				Code   string `json:"code"`
				Status int    `json:"status"`
				Detail string `json:"detail"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode problem: %v", err)
			}
			if body.Code != tt.wantCode || body.Status != tt.wantStatus {
				t.Errorf("problem = %+v, want code %q status %d", body, tt.wantCode, tt.wantStatus)
			}
			if tt.wantStatus == http.StatusForbidden && !strings.Contains(body.Detail, string(PermTenantsWrite)) {
				t.Errorf("detail %q does not name the missing permission", body.Detail)
			}
		})
	}
}
