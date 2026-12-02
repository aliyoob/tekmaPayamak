package publicgen

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

const specPath = "../../../api/public/openapi.yaml"

// TestSpecValid loads and validates the Public API spec and checks that the
// generated strict server has exactly one method per operation.
func TestSpecValid(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromFile(specPath)
	if err != nil {
		t.Fatalf("load %s: %v", specPath, err)
	}
	if err := doc.Validate(context.Background()); err != nil {
		t.Fatalf("validate %s: %v", specPath, err)
	}
	ops := map[string]bool{}
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			if op.OperationID == "" {
				t.Errorf("%s %s: no operationId", method, path)
				continue
			}
			ops[strings.ToUpper(op.OperationID[:1])+op.OperationID[1:]] = true
		}
	}
	typ := reflect.TypeFor[StrictServerInterface]()
	if typ.NumMethod() != len(ops) {
		t.Errorf("generated server has %d operations, spec has %d (run make gen)", typ.NumMethod(), len(ops))
	}
	for i := range typ.NumMethod() {
		if name := typ.Method(i).Name; !ops[name] {
			t.Errorf("generated operation %s is not in the spec (run make gen)", name)
		}
	}
}
