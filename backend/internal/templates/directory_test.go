package templates

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/ids"
)

// newTenant inserts a minimal tenants row (templates.tenant_id has a
// foreign key to it) and returns its id.
func newTenant(t *testing.T, pool *pgxpool.Pool, now time.Time) string {
	t.Helper()
	id := ids.NewString()
	if _, err := pool.Exec(context.Background(), `INSERT INTO tenants (id, name, type, contact_mobile, created_at, updated_at)
		VALUES ($1, $2, 'company', '989120000000', $3, $3)`, id, "tenant "+id, now); err != nil {
		t.Fatalf("insert tenant: %v", err)
	}
	return id
}

func TestListForTenant(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	start := time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC)
	clk := clock.NewFake(start)
	s := NewService(pool, clk)
	tenantA := newTenant(t, pool, start)
	tenantB := newTenant(t, pool, start)
	reviewer := ids.NewString()

	create := func(tenantID string, at time.Time, kind Kind, body string) Record {
		t.Helper()
		clk.Set(at)
		r, err := s.Create(ctx, tenantID, kind, "", body, "")
		if err != nil {
			t.Fatalf("create %q: %v", body, err)
		}
		return r
	}
	// Created out of id order: the list is oldest first by creation time.
	approved := create(tenantA, start.Add(2*time.Minute), KindOTP, "کد ورود شما: {0}")
	pending := create(tenantA, start.Add(3*time.Minute), KindText, "سلام {0}، سفارش {1} ارسال شد")
	rejected := create(tenantA, start.Add(time.Minute), KindText, "تخفیف ویژه")
	other := create(tenantB, start, KindOTP, "کد: {0}")
	if _, err := s.Decide(ctx, approved.ID, true, "", reviewer); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Decide(ctx, rejected.ID, false, "متن تبلیغاتی", reviewer); err != nil {
		t.Fatal(err)
	}

	var dir Directory = s
	lister, ok := dir.(TenantLister)
	if !ok {
		t.Fatal("templates.Service does not implement TenantLister")
	}
	want := []Template{
		{ID: rejected.ID, TenantID: tenantA, Kind: KindText, Body: "تخفیف ویژه", ParamCount: 0, Status: StatusRejected},
		{ID: approved.ID, TenantID: tenantA, Kind: KindOTP, Body: "کد ورود شما: {0}", ParamCount: 1, Status: StatusApproved},
		{ID: pending.ID, TenantID: tenantA, Kind: KindText, Body: "سلام {0}، سفارش {1} ارسال شد", ParamCount: 2, Status: StatusPending},
	}
	got, err := lister.ListForTenant(ctx, pool, tenantA)
	if err != nil || len(got) != len(want) {
		t.Fatalf("ListForTenant = %+v, %v; want %+v", got, err, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("ListForTenant[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}

	if got, err := lister.ListForTenant(ctx, pool, tenantB); err != nil || len(got) != 1 || got[0].ID != other.ID {
		t.Errorf("tenant B ListForTenant = %+v, %v", got, err)
	}
	for _, tenantID := range []string{ids.NewString(), "not-a-uuid", ""} {
		if got, err := lister.ListForTenant(ctx, pool, tenantID); err != nil || got == nil || len(got) != 0 {
			t.Errorf("ListForTenant(%q) = %#v, %v; want an empty slice", tenantID, got, err)
		}
	}
}
