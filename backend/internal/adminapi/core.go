package adminapi

import (
	"strings"

	"github.com/oapi-codegen/nullable"

	"tekmapayamak/internal/app"
	"tekmapayamak/internal/platform/clock"
)

// coreServices are the core module services the handlers use, built from
// the App's infrastructure (see NewServer).
type coreServices struct{}

func newCoreServices(a *app.App, clk clock.Clock) *coreServices {
	_ = a
	_ = clk
	return &coreServices{}
}

// nullCursor is the opaque nextCursor, null on the last page.
func nullCursor(raw string) nullable.Nullable[string] {
	if c := encodeCursor(raw); c != nil {
		return nullable.NewNullableWithValue(*c)
	}
	return nullable.NewNullNullable[string]()
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }
