package kycadmin

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/kyc"
	"tekmapayamak/internal/kyc/kycadmin/kycadmingen"
)

const specPath = "../../../api/admin/kyc.yaml"

func loadSpec(t *testing.T) *openapi3.T {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile(specPath)
	if err != nil {
		t.Fatalf("load %s: %v", specPath, err)
	}
	if err := doc.Validate(context.Background()); err != nil {
		t.Fatalf("validate %s: %v", specPath, err)
	}
	return doc
}

// TestOperationPermissionsMatchSpec keeps OperationPermissions and the
// spec's x-permission values in sync (and valid iam permissions).
func TestOperationPermissionsMatchSpec(t *testing.T) {
	doc := loadSpec(t)
	spec := map[string]string{}
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			name := strings.ToUpper(op.OperationID[:1]) + op.OperationID[1:]
			raw, ok := op.Extensions["x-permission"].(string)
			if !ok || !iam.Permission(raw).Valid() {
				t.Errorf("%s %s: x-permission %v is not an iam.Permission", method, path, op.Extensions["x-permission"])
				continue
			}
			spec[name] = raw
		}
	}
	for op, perm := range spec {
		if got, ok := OperationPermissions[op]; !ok || string(got) != perm {
			t.Errorf("operation %s: map has %q, spec %q", op, got, perm)
		}
	}
	for op := range OperationPermissions {
		if _, ok := spec[op]; !ok {
			t.Errorf("OperationPermissions has %s, which is not in the spec", op)
		}
	}
}

// TestGeneratedServerMatchesMap catches a stale kycadmingen.gen.go.
func TestGeneratedServerMatchesMap(t *testing.T) {
	typ := reflect.TypeFor[kycadmingen.StrictServerInterface]()
	methods := map[string]bool{}
	for i := range typ.NumMethod() {
		methods[typ.Method(i).Name] = true
	}
	for name := range methods {
		if _, ok := OperationPermissions[name]; !ok {
			t.Errorf("generated operation %s has no permission", name)
		}
	}
	for name := range OperationPermissions {
		if !methods[name] {
			t.Errorf("OperationPermissions has %s, which the generated server lacks (run make gen)", name)
		}
	}
}

// TestReasonCodesMatch keeps the spec's KycReasonCode equal to kyc's reasons.
func TestReasonCodesMatch(t *testing.T) {
	doc := loadSpec(t)
	var spec []string
	for _, v := range doc.Components.Schemas["KycReasonCode"].Value.Enum {
		spec = append(spec, v.(string))
	}
	var code []string
	for _, r := range kyc.AllReasons() {
		code = append(code, string(r))
	}
	if !reflect.DeepEqual(spec, code) {
		t.Errorf("KycReasonCode = %v, kyc.AllReasons = %v", spec, code)
	}
}
