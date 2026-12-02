package contacts

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/messaging"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/ids"
)

type fixture struct {
	t    *testing.T
	ctx  context.Context
	pool *pgxpool.Pool
	svc  *Service
	msg  *messaging.Service
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	pool := dbtest.New(t)
	msg := messaging.New(messaging.Deps{DB: pool})
	clk := clock.NewFake(time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC))
	return &fixture{t: t, ctx: context.Background(), pool: pool, msg: msg,
		svc: &Service{DB: pool, Clock: clk, Lists: msg}}
}

func (f *fixture) tenant() string {
	f.t.Helper()
	id := ids.NewString()
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO tenants (id, name, type, contact_mobile, created_at, updated_at)
		VALUES ($1, 'acme', 'company', '989120000000', now(), now())`, id); err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *fixture) tick() { f.svc.Clock.(*clock.Fake).Advance(time.Second) }

func TestContactsCRUDAndSearch(t *testing.T) {
	f := newFixture(t)
	tn, other := f.tenant(), f.tenant()
	if _, err := f.svc.ReplaceFields(f.ctx, tn, []Field{{Key: "city", Label: "شهر"}}); err != nil {
		t.Fatal(err)
	}
	vip, err := f.svc.CreateGroup(f.ctx, tn, "VIP")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreateGroup(f.ctx, tn, " vip "); !errors.Is(err, ErrGroupExists) {
		t.Fatalf("duplicate group = %v", err)
	}
	otherGroup, err := f.svc.CreateGroup(f.ctx, other, "VIP") // names are per tenant
	if err != nil {
		t.Fatal(err)
	}

	ali, err := f.svc.Create(f.ctx, tn, Input{Mobile: "۰۹۱۲۱۲۳۴۵۶۷", Name: "علي", Fields: map[string]string{"city": "تهران"},
		GroupIDs: []string{vip.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if ali.MSISDN != "989121234567" || ali.Name != "علی" || ali.Fields["city"] != "تهران" || !slices.Equal(ali.GroupIDs, []string{vip.ID}) {
		t.Fatalf("created = %+v", ali)
	}
	for _, tt := range []struct {
		in   Input
		want string
	}{
		{Input{Mobile: "+98 912 123 4567"}, "exists"},
		{Input{Mobile: "02112345678"}, "invalid_mobile"},
		{Input{Mobile: "09121110000", Fields: map[string]string{"nope": "x"}}, "unknown_field"},
		{Input{Mobile: "09121110000", GroupIDs: []string{otherGroup.ID}}, "not_found"},
	} {
		_, err := f.svc.Create(f.ctx, tn, tt.in)
		var ie *InputError
		switch {
		case tt.want == "exists" && errors.Is(err, ErrContactExists):
		case tt.want == "not_found" && errors.Is(err, ErrNotFound):
		case errors.As(err, &ie) && ie.Code == tt.want:
		default:
			t.Errorf("Create(%+v) = %v, want %s", tt.in, err, tt.want)
		}
	}
	f.tick()
	sara, err := f.svc.Create(f.ctx, tn, Input{Mobile: "09351112233", Name: "سارا"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.msg.AddOptOut(f.ctx, f.pool, tn, "09351112233", "keyword"); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		f    Filter
		want []string
	}{
		{Filter{}, []string{sara.ID, ali.ID}},
		{Filter{Query: "علی"}, []string{ali.ID}},
		{Filter{Query: "علي"}, []string{ali.ID}}, // Arabic yeh
		{Filter{Query: "0935"}, []string{sara.ID}},
		{Filter{Query: "۱۲۳۴"}, []string{ali.ID}},
		{Filter{GroupID: vip.ID}, []string{ali.ID}},
		{Filter{GroupID: otherGroup.ID}, nil},
		{Filter{Query: "%"}, nil},
	} {
		p, err := f.svc.List(f.ctx, tn, tt.f, 50, "")
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, c := range p.Items {
			got = append(got, c.ID)
		}
		if !slices.Equal(got, tt.want) || p.Total != len(tt.want) {
			t.Errorf("List(%+v) = %v (total %d), want %v", tt.f, got, p.Total, tt.want)
		}
	}
	p, err := f.svc.List(f.ctx, tn, Filter{}, 1, "")
	if err != nil || len(p.Items) != 1 || p.Next == "" || !p.Items[0].OptedOut || p.Total != 2 {
		t.Fatalf("page 1 = %+v, %v", p, err)
	}
	p, err = f.svc.List(f.ctx, tn, Filter{}, 1, p.Next)
	if err != nil || len(p.Items) != 1 || p.Items[0].ID != ali.ID || p.Next != "" || p.Items[0].OptedOut {
		t.Fatalf("page 2 = %+v, %v", p, err)
	}

	// Tenant scoping.
	if _, err := f.svc.Get(f.ctx, other, ali.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get from another tenant = %v", err)
	}
	if _, err := f.svc.Update(f.ctx, other, ali.ID, Patch{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Update from another tenant = %v", err)
	}
	if err := f.svc.Delete(f.ctx, other, ali.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete from another tenant = %v", err)
	}
	if n, err := f.svc.DeleteMany(f.ctx, other, []string{ali.ID, sara.ID}); err != nil || n != 0 {
		t.Fatalf("DeleteMany from another tenant = %d, %v", n, err)
	}
	if _, err := f.svc.RenameGroup(f.ctx, other, vip.ID, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("RenameGroup from another tenant = %v", err)
	}

	// Patch: clear the name, replace fields and groups.
	empty, groups := "", []string{}
	upd, err := f.svc.Update(f.ctx, tn, ali.ID, Patch{Name: &empty, Fields: &map[string]string{}, GroupIDs: &groups})
	if err != nil || upd.Name != "" || len(upd.Fields) != 0 || len(upd.GroupIDs) != 0 {
		t.Fatalf("update = %+v, %v", upd, err)
	}
	gs, err := f.svc.ListGroups(f.ctx, tn)
	if err != nil || len(gs) != 1 || gs[0].Size != 0 {
		t.Fatalf("groups = %+v, %v", gs, err)
	}

	// Removing a field drops its values.
	city := map[string]string{"city": "قم"}
	if _, err := f.svc.Update(f.ctx, tn, sara.ID, Patch{Fields: &city}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ReplaceFields(f.ctx, tn, []Field{{Key: "code", Label: "کد"}}); err != nil {
		t.Fatal(err)
	}
	if c, _ := f.svc.Get(f.ctx, tn, sara.ID); len(c.Fields) != 0 {
		t.Fatalf("fields after removal = %v", c.Fields)
	}
	var ie *InputError
	if _, err := f.svc.ReplaceFields(f.ctx, tn, []Field{{Key: "name", Label: "x"}}); !errors.As(err, &ie) || ie.Code != "reserved_key" {
		t.Fatalf("reserved key = %v", err)
	}
	many := make([]Field, MaxFields+1)
	if _, err := f.svc.ReplaceFields(f.ctx, tn, many); !errors.As(err, &ie) || ie.Code != "too_many" {
		t.Fatalf("too many fields = %v", err)
	}

	// Deleting a group keeps its contacts; deleting contacts.
	if err := f.svc.DeleteGroup(f.ctx, tn, vip.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := f.svc.DeleteMany(f.ctx, tn, []string{ali.ID, sara.ID, "junk"}); err != nil || n != 2 {
		t.Fatalf("DeleteMany = %d, %v", n, err)
	}
	var audits int
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id = $1`, tn).Scan(&audits); err != nil || audits < 8 {
		t.Fatalf("audit entries = %d, %v", audits, err)
	}
}

func TestImportUpsertExportAndExpand(t *testing.T) {
	f := newFixture(t)
	tn, other := f.tenant(), f.tenant()
	if _, err := f.svc.ReplaceFields(f.ctx, tn, []Field{{Key: "city", Label: "شهر"}}); err != nil {
		t.Fatal(err)
	}
	g, err := f.svc.CreateGroup(f.ctx, tn, "مشتریان")
	if err != nil {
		t.Fatal(err)
	}
	existing, err := f.svc.Create(f.ctx, tn, Input{Mobile: "09121234567", Name: "قدیمی", Fields: map[string]string{"city": "قم"}})
	if err != nil {
		t.Fatal(err)
	}
	f.tick()
	csvFile := "موبایل,نام,شهر\n09121234567,علی,تهران\n09121234568,,\n09121234568,تکراری,\nabc,x,\n"
	rep, err := f.svc.Import(f.ctx, tn, ImportInput{FileName: "a.csv", Data: []byte(csvFile), GroupID: g.ID})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Rows != 4 || rep.Created != 1 || rep.Updated != 1 || rep.Duplicates != 1 || rep.Invalid != 1 || len(rep.Issues) != 1 {
		t.Fatalf("report = %+v", rep)
	}
	c, err := f.svc.Get(f.ctx, tn, existing.ID)
	if err != nil || c.Name != "علی" || c.Fields["city"] != "تهران" || !slices.Equal(c.GroupIDs, []string{g.ID}) {
		t.Fatalf("upserted = %+v, %v", c, err)
	}
	// Re-import with an empty name keeps the stored one.
	if _, err := f.svc.Import(f.ctx, tn, ImportInput{FileName: "b.csv", Data: []byte("mobile,name\n09121234567,\n")}); err != nil {
		t.Fatal(err)
	}
	if c, _ := f.svc.Get(f.ctx, tn, existing.ID); c.Name != "علی" {
		t.Fatalf("name after empty import = %q", c.Name)
	}
	if _, err := f.svc.Import(f.ctx, other, ImportInput{FileName: "a.csv", Data: []byte(csvFile), GroupID: g.ID}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("import into another tenant's group = %v", err)
	}
	if _, err := f.svc.Import(f.ctx, tn, ImportInput{FileName: "a.csv", Data: []byte("name\nx\n")}); !errors.Is(err, ErrNoMobileColumn) {
		t.Fatalf("no mobile column = %v", err)
	}
	if _, err := f.msg.AddBlacklist(f.ctx, f.pool, "09121234568", "x", "admin", ""); err != nil {
		t.Fatal(err)
	}

	// Export, and the export imports back unchanged.
	var buf bytes.Buffer
	if err := f.svc.Export(f.ctx, tn, "", &buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.HasPrefix(out, "\xef\xbb\xbfموبایل,نام,شهر,گروه‌ها,انصراف\n") ||
		!strings.Contains(out, "989121234567,علی,تهران,مشتریان,خیر") || !strings.Contains(out, "989121234568,,,مشتریان,بله") {
		t.Fatalf("export = %q", out)
	}
	rep, err = f.svc.Import(f.ctx, tn, ImportInput{FileName: "export.csv", Data: buf.Bytes()})
	if err != nil || rep.Updated != 2 || rep.Created != 0 || rep.Invalid != 0 {
		t.Fatalf("re-import = %+v, %v", rep, err)
	}
	buf.Reset()
	if err := f.svc.Export(f.ctx, other, g.ID, &buf); !errors.Is(err, ErrNotFound) {
		t.Fatalf("export another tenant's group = %v", err)
	}

	// Expand: each contact once, oldest first, bounded.
	g2, _ := f.svc.CreateGroup(f.ctx, tn, "دوم")
	if _, err := f.svc.Update(f.ctx, tn, existing.ID, Patch{GroupIDs: &[]string{g.ID, g2.ID}}); err != nil {
		t.Fatal(err)
	}
	a, err := f.svc.Expand(f.ctx, f.pool, tn, []string{g.ID, g2.ID}, 10)
	if err != nil || len(a.Recipients) != 2 || a.Truncated || a.Recipients[0].MSISDN != "989121234567" ||
		a.Recipients[0].Fields["city"] != "تهران" || !a.FieldKeys["city"] {
		t.Fatalf("expand = %+v, %v", a, err)
	}
	if a, err = f.svc.Expand(f.ctx, f.pool, tn, []string{g.ID}, 1); err != nil || !a.Truncated || len(a.Recipients) != 1 {
		t.Fatalf("bounded expand = %+v, %v", a, err)
	}
	if _, err := f.svc.Expand(f.ctx, f.pool, other, []string{g.ID}, 10); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expand another tenant's group = %v", err)
	}
}
