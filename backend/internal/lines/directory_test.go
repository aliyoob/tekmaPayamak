package lines

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/ids"
)

// newTenant inserts a minimal tenants row (sender_lines.tenant_id has a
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

func numbers(ls []Line) []string {
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = l.Number
	}
	return out
}

func TestListForTenant(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	clk := clock.NewFake(time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC))
	s := NewService(pool, clk)
	tenantA := newTenant(t, pool, clk.Now())
	tenantB := newTenant(t, pool, clk.Now())

	create := func(number string, typ Type, class Class) Record {
		t.Helper()
		r, err := s.Create(ctx, CreateInput{Number: number, Type: typ, Class: class})
		if err != nil {
			t.Fatalf("create %s: %v", number, err)
		}
		return r
	}
	assign := func(r Record, tenantID string, shared bool) {
		t.Helper()
		if _, err := s.Assign(ctx, r.ID, tenantID, shared); err != nil {
			t.Fatalf("assign %s: %v", r.Number, err)
		}
	}
	inactive, expired := StatusInactive, StatusExpired
	past, future := clk.Now().Add(-time.Minute), clk.Now().Add(time.Hour)

	assign(create("50009", TypeSMS, ClassService), tenantA, false)
	assign(create("50001", TypeSMS, ClassOTP), tenantA, false)
	assign(create("21000", TypeVoice, ClassService), tenantA, false)
	assign(create("30001", TypeSMS, ClassAdvertising), "", true)
	assign(create("60000", TypeSMS, ClassService), tenantB, false) // another tenant's
	create("70000", TypeSMS, ClassService)                         // unassigned
	off := create("50002", TypeSMS, ClassService)
	assign(off, tenantA, false)
	if _, err := s.Update(ctx, off.ID, Patch{Status: &inactive}); err != nil {
		t.Fatal(err)
	}
	old := create("50003", TypeSMS, ClassService)
	assign(old, tenantA, false)
	if _, err := s.Update(ctx, old.ID, Patch{Status: &expired}); err != nil {
		t.Fatal(err)
	}
	lapsed := create("50004", TypeSMS, ClassService)
	assign(lapsed, tenantA, false)
	if _, err := s.Update(ctx, lapsed.ID, Patch{ExpiresAt: &past}); err != nil {
		t.Fatal(err)
	}
	later := create("50005", TypeSMS, ClassService)
	assign(later, tenantA, false)
	if _, err := s.Update(ctx, later.ID, Patch{ExpiresAt: &future}); err != nil {
		t.Fatal(err)
	}
	sharedOff := create("30002", TypeSMS, ClassService)
	assign(sharedOff, "", true)
	if _, err := s.Update(ctx, sharedOff.ID, Patch{Status: &inactive}); err != nil {
		t.Fatal(err)
	}

	var dir Directory = s
	lister, ok := dir.(TenantLister)
	if !ok {
		t.Fatal("lines.Service does not implement TenantLister")
	}
	cases := []struct {
		name     string
		tenantID string
		want     []string
	}{
		{"own usable lines and shared ones, by number", tenantA, []string{"21000", "30001", "50001", "50005", "50009"}},
		{"other tenant", tenantB, []string{"30001", "60000"}},
		{"tenant without lines sees shared ones", ids.NewString(), []string{"30001"}},
		{"malformed tenant id sees shared ones", "not-a-uuid", []string{"30001"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := lister.ListForTenant(ctx, pool, c.tenantID)
			if err != nil || !slices.Equal(numbers(got), c.want) {
				t.Fatalf("ListForTenant = %v, %v; want %v", numbers(got), err, c.want)
			}
			// Every listed line is one ResolveForTenant accepts.
			for _, l := range got {
				if _, err := s.ResolveForTenant(ctx, pool, c.tenantID, l.Number); err != nil {
					t.Errorf("listed %s but ResolveForTenant = %v", l.Number, err)
				}
			}
		})
	}

	got, err := lister.ListForTenant(ctx, pool, tenantA)
	if err != nil {
		t.Fatal(err)
	}
	if i := slices.IndexFunc(got, func(l Line) bool { return l.Number == "21000" }); i < 0 || got[i].Type != TypeVoice || got[i].TenantID != tenantA || got[i].Inbound {
		t.Errorf("voice line = %+v", got)
	}

	// The expiry is checked against the service clock.
	clk.Advance(2 * time.Hour)
	if got, err := lister.ListForTenant(ctx, pool, tenantA); err != nil || slices.Contains(numbers(got), "50005") {
		t.Errorf("after expiry ListForTenant = %v, %v", numbers(got), err)
	}

	// No shared line and no own line: an empty, non-nil slice.
	if _, err := s.Assign(ctx, mustByNumber(t, s, pool, "30001").ID, "", false); err != nil {
		t.Fatal(err)
	}
	if got, err := lister.ListForTenant(ctx, pool, ids.NewString()); err != nil || got == nil || len(got) != 0 {
		t.Errorf("empty ListForTenant = %#v, %v", got, err)
	}
}

func mustByNumber(t *testing.T, s *Service, pool *pgxpool.Pool, number string) Line {
	t.Helper()
	l, err := s.ByNumber(context.Background(), pool, number)
	if err != nil {
		t.Fatalf("ByNumber %s: %v", number, err)
	}
	return l
}
