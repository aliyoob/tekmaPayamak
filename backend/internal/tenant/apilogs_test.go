package tenant

import (
	"context"
	"testing"
	"time"

	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/ids"
)

func TestAPILogWriterAndRetention(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	clk := clock.NewFake(time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC))
	store := &APILogStore{Pool: pool, Clock: clk}
	tid, kid := ids.NewString(), ids.NewString()

	w := NewAPILogWriter(store, nil)
	for i := range 250 {
		w.Record(APICall{TenantID: tid, APIKeyID: kid, Method: "GET", Path: "/v1/account", Status: 200 + i%2, At: clk.Now()})
	}
	w.Record(APICall{TenantID: "bad", APIKeyID: kid, Method: "GET", Path: "/x", Status: 200}) // skipped
	w.Close(5 * time.Second)
	w.Close(time.Second)                                         // idempotent
	w.Record(APICall{TenantID: tid, APIKeyID: kid, Status: 200}) // after close: dropped

	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM api_call_logs`).Scan(&n); err != nil || n != 250 {
		t.Fatalf("stored %d %v", n, err)
	}
	calls, next, err := store.ListAPICalls(ctx, tid, APILogFilter{ErrorsOnly: true}, 10, "")
	if err != nil || len(calls) != 0 || next != "" {
		t.Fatalf("errors only = %v %q %v", calls, next, err)
	}
	if calls, next, _ = store.ListAPICalls(ctx, tid, APILogFilter{}, 100, ""); len(calls) != 100 || next == "" {
		t.Fatalf("page = %d %q", len(calls), next)
	}
	if other, _, _ := store.ListAPICalls(ctx, ids.NewString(), APILogFilter{}, 10, ""); len(other) != 0 {
		t.Fatalf("another tenant sees %d calls", len(other))
	}

	// 30-day retention.
	clk.Advance(APILogRetention + time.Second)
	if calls, _, _ := store.ListAPICalls(ctx, tid, APILogFilter{}, 10, ""); len(calls) != 0 {
		t.Fatalf("expired calls listed: %d", len(calls))
	}
	deleted, err := store.DeleteOldAPICalls(ctx)
	if err != nil || deleted != 250 {
		t.Fatalf("deleted %d %v", deleted, err)
	}
}
