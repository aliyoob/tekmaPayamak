package dbtest_test

import (
	"context"
	"testing"

	"tekmapayamak/internal/platform/dbtest"
)

func TestNewDatabaseIsMigrated(t *testing.T) {
	pool := dbtest.New(t)
	var n int
	err := pool.QueryRow(context.Background(),
		"SELECT count(*) FROM information_schema.tables WHERE table_name IN ('app_settings','river_job')").Scan(&n)
	if err != nil || n != 2 {
		t.Fatalf("expected migrated tables, got %d (%v)", n, err)
	}
}
