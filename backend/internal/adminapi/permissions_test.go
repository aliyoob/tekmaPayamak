package adminapi

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"tekmapayamak/internal/adminapi/coreapi"
	"tekmapayamak/internal/iam"
)

// TestSpecPermissionsMatchIAM keeps core.yaml, opPermissions and
// internal/iam consistent (docs/handoff/integrator.md, core section).
func TestSpecPermissionsMatchIAM(t *testing.T) {
	doc, err := coreapi.GetSwagger()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			name := goOpName(op.OperationID)
			seen[name] = true
			raw, hasPerm := op.Extensions["x-permission"]
			public := op.Security != nil && len(*op.Security) == 0
			switch {
			case strings.HasPrefix(path, "/auth/"):
				if hasPerm {
					t.Errorf("%s %s: /auth operations carry no x-permission", method, path)
				}
				if public != publicOps[name] {
					t.Errorf("%s: public=%v in spec, publicOps=%v", name, public, publicOps[name])
				}
				if !public && !sessionOps[name] {
					t.Errorf("%s: authenticated /auth operation missing from sessionOps", name)
				}
			default:
				if !hasPerm {
					t.Errorf("%s %s: no x-permission", method, path)
					continue
				}
				perm, _ := raw.(string)
				if !iam.Permission(perm).Valid() {
					t.Errorf("%s: x-permission %q is not an iam.Permission", name, perm)
				}
				if got, ok := opPermissions[name]; !ok || string(got) != perm {
					t.Errorf("%s: opPermissions has %q, spec %q", name, got, perm)
				}
			}
		}
	}
	for name := range opPermissions {
		if !seen[name] {
			t.Errorf("opPermissions has %s, which is not in core.yaml", name)
		}
	}
	for name := range publicOps {
		if !seen[name] {
			t.Errorf("publicOps has unknown %s", name)
		}
	}
	for name := range sessionOps {
		if !seen[name] {
			t.Errorf("sessionOps has unknown %s", name)
		}
	}

	// Permission enum == iam.AllPermissions(), in order.
	var enum []string
	for _, v := range doc.Components.Schemas["Permission"].Value.Enum {
		enum = append(enum, v.(string))
	}
	var all []string
	for _, p := range iam.AllPermissions() {
		all = append(all, string(p))
	}
	if !slices.Equal(enum, all) {
		t.Errorf("Permission enum %v != iam.AllPermissions %v", enum, all)
	}

	// RoleName enum and x-role-permissions == iam.RolePermissions.
	role := doc.Components.Schemas["RoleName"].Value
	var roles []string
	for _, v := range role.Enum {
		roles = append(roles, v.(string))
	}
	var want []string
	for _, r := range roleOrder {
		want = append(want, string(r))
	}
	if !slices.Equal(roles, want) || len(roles) != len(iam.RolePermissions) {
		t.Errorf("RoleName enum %v, iam roles %v", roles, want)
	}
	raw, err := json.Marshal(role.Extensions["x-role-permissions"])
	if err != nil {
		t.Fatal(err)
	}
	var spec map[string][]string
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	for r, perms := range iam.RolePermissions {
		got := spec[string(r)]
		if slices.Equal(got, []string{"*"}) {
			got = all
		}
		var w []string
		for _, p := range perms {
			w = append(w, string(p))
		}
		if !slices.Equal(got, w) {
			t.Errorf("role %s: spec %v, iam %v", r, got, w)
		}
	}
}
