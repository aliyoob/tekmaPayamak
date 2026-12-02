package settings

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/dbtest"
)

func TestStore(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	clk := clock.NewFake(time.Now())
	s := NewStore(clk)
	got, err := s.Get(ctx, pool)
	if err != nil || got.DefaultMaxTPS != Defaults().DefaultMaxTPS || got.AlertMobiles == nil {
		t.Fatalf("defaults: %+v %v", got, err)
	}
	bad := Defaults()
	bad.DefaultMaxTPS = 0
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error { return s.Save(ctx, tx, bad, "") }); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid saved: %v", err)
	}
	want := Defaults()
	want.DefaultMaxTPS, want.AlertMobiles, want.AdvertisingWindow = 7, []string{"989121234567"}, Window{Start: 1320, End: 360}
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error { return s.Save(ctx, tx, want, "") }); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Get(ctx, pool)
	if got.DefaultMaxTPS != 7 || len(got.AlertMobiles) != 1 || got.AdvertisingWindow.Start != 1320 {
		t.Fatalf("saved: %+v", got)
	}
	// Another instance caches for CacheTTL.
	other := NewStore(clk)
	if g, _ := other.Get(ctx, pool); g.DefaultMaxTPS != 7 {
		t.Fatal("other store")
	}
	want.DefaultMaxTPS = 9
	_ = db.WithTx(ctx, pool, func(tx pgx.Tx) error { return s.Save(ctx, tx, want, "") })
	if g, _ := other.Get(ctx, pool); g.DefaultMaxTPS != 7 {
		t.Fatal("cache bypassed")
	}
	clk.Advance(CacheTTL)
	if g, _ := other.Get(ctx, pool); g.DefaultMaxTPS != 9 {
		t.Fatal("cache not expired")
	}
	g, _ := other.Get(ctx, pool)
	g.AlertMobiles[0] = "mutated"
	if g2, _ := other.Get(ctx, pool); g2.AlertMobiles[0] != "989121234567" {
		t.Fatal("cached slice shared with callers")
	}
}
