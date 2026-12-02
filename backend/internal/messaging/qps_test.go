package messaging

import (
	"context"
	"testing"
	"time"

	"tekmapayamak/internal/provideraccounts"
	"tekmapayamak/internal/providers"
)

func TestQPSLimiters(t *testing.T) {
	q := newQPSLimiters()
	ctx := context.Background()
	rec := provideraccounts.Record{Account: providers.Account{ID: "acc"}}

	// No cap: never waits.
	start := time.Now()
	for range 50 {
		if err := q.wait(ctx, rec); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(start); d > 100*time.Millisecond {
		t.Fatalf("uncapped account waited %s", d)
	}

	// 20 calls per second: 5 calls need at least 4 intervals of 50ms.
	rec.MaxQPS = 20
	start = time.Now()
	for range 5 {
		if err := q.wait(ctx, rec); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(start); d < 190*time.Millisecond {
		t.Fatalf("5 calls at 20 qps took %s", d)
	}

	// A changed cap applies at once; a cancelled context stops the wait.
	rec.MaxQPS = 1
	if err := q.wait(ctx, rec); err != nil {
		t.Fatal(err)
	}
	cctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if err := q.wait(cctx, rec); err == nil {
		t.Fatal("wait at 1 qps returned within 50ms")
	}
}
