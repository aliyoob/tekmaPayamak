package adminapi

import (
	"flag"
	"os"
	"sort"
	"testing"

	"tekmapayamak/internal/adminapi/coreapi"
	"tekmapayamak/internal/platform/dbtest"
)

// TestAllOperationsCovered runs last (file order) and fails when an
// operation of core.yaml was never called by the integration tests of
// this package. It needs the full run (no -run filter) with a database.
func TestAllOperationsCovered(t *testing.T) {
	if os.Getenv(dbtest.EnvVar) == "" {
		t.Skip("integration tests did not run")
	}
	if f := flag.Lookup("test.run"); f != nil && f.Value.String() != "" {
		t.Skip("partial run")
	}
	doc, err := coreapi.GetSwagger()
	if err != nil {
		t.Fatal(err)
	}
	var missing []string
	for _, item := range doc.Paths.Map() {
		for _, op := range item.Operations() {
			if _, ok := coveredOps.Load(goOpName(op.OperationID)); !ok {
				missing = append(missing, op.OperationID)
			}
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("operations without an integration test: %v", missing)
	}
}
