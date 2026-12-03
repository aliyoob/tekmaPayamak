package supportadmin

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/support/supportadmin/supportadmingen"
)

const specPath = "../../../api/admin/support.yaml"

// specPermissions loads support.yaml, validates it and returns the
// x-permission of every operation keyed by the strict operation name
// (operationId with its first letter upper-cased).
func specPermissions(t *testing.T) map[string]string {
	t.Helper()
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromFile(specPath)
	if err != nil {
		t.Fatalf("load %s: %v", specPath, err)
	}
	if err := doc.Validate(context.Background()); err != nil {
		t.Fatalf("validate %s: %v", specPath, err)
	}
	out := map[string]string{}
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			where := method + " " + path
			if op.OperationID == "" {
				t.Errorf("%s: no operationId", where)
				continue
			}
			name := strings.ToUpper(op.OperationID[:1]) + op.OperationID[1:]
			raw, ok := op.Extensions["x-permission"]
			if !ok {
				t.Errorf("%s (%s): no x-permission", where, op.OperationID)
				continue
			}
			perm, ok := raw.(string)
			if !ok || !iam.Permission(perm).Valid() {
				t.Errorf("%s (%s): x-permission %v is not an iam.Permission", where, op.OperationID, raw)
				continue
			}
			if _, dup := out[name]; dup {
				t.Errorf("%s: duplicate operationId %s", where, op.OperationID)
			}
			out[name] = perm
		}
	}
	return out
}

func TestOperationPermissionsMatchSpec(t *testing.T) {
	spec := specPermissions(t)
	for op, perm := range spec {
		got, ok := OperationPermissions[op]
		if !ok {
			t.Errorf("operation %s (x-permission %s) missing from OperationPermissions", op, perm)
			continue
		}
		if string(got) != perm {
			t.Errorf("operation %s: OperationPermissions has %s, spec x-permission %s", op, got, perm)
		}
	}
	for op, perm := range OperationPermissions {
		if _, ok := spec[op]; !ok {
			t.Errorf("OperationPermissions has %s (%s), which is not an operation of %s", op, perm, specPath)
		}
		if !perm.Valid() {
			t.Errorf("OperationPermissions[%s] = %q is not a defined permission", op, perm)
		}
	}
}

// TestGeneratedServerMatchesMap checks the generated strict server (the
// operation names the strict middleware receives) against the map, so a
// stale supportadmingen.gen.go is caught too.
func TestGeneratedServerMatchesMap(t *testing.T) {
	typ := reflect.TypeFor[supportadmingen.StrictServerInterface]()
	methods := map[string]bool{}
	for i := range typ.NumMethod() {
		methods[typ.Method(i).Name] = true
	}
	for name := range methods {
		if _, ok := OperationPermissions[name]; !ok {
			t.Errorf("generated operation %s has no entry in OperationPermissions (regenerate or update the map)", name)
		}
	}
	for name := range OperationPermissions {
		if !methods[name] {
			t.Errorf("OperationPermissions has %s, which the generated server lacks (run make gen)", name)
		}
	}
}
