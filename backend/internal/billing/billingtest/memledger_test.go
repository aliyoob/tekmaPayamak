package billingtest

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/platform/money"
)

// TestMemLedgerConformance runs the suite without a database (nil tx).
func TestMemLedgerConformance(t *testing.T) {
	l := NewMemLedger()
	var n atomic.Int64
	Run(t, Harness{
		Ledger: l,
		NewTenant: func(t *testing.T, funds money.Rial) string {
			id := fmt.Sprintf("01900000-0000-7000-9000-%012d", n.Add(1))
			l.Fund(id, funds)
			return id
		},
		Do:            func(t *testing.T, fn func(pgx.Tx) error) error { return fn(nil) },
		HoldExpiresAt: func(t *testing.T, holdID string) time.Time { return l.HoldExpiresAt(holdID) },
	})
}
