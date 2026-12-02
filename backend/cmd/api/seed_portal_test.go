package main

import (
	"bytes"
	"context"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/app"
	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/contacts"
	"tekmapayamak/internal/customers"
	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/notify"
	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/secretbox"
	"tekmapayamak/internal/templates"
	"tekmapayamak/internal/tenant"
)

// seedTestKey is the secretbox key of every test App (two Apps on one
// database must share it).
var seedTestKey = func() string {
	k, err := secretbox.GenerateKey()
	if err != nil {
		panic(err)
	}
	return k
}()

func TestSeedAllowed(t *testing.T) {
	for env, ok := range map[config.Env]bool{config.EnvDev: true, config.EnvTest: true, config.EnvStaging: false, config.EnvProd: false} {
		if err := seedAllowed(config.Config{Env: env}); (err == nil) != ok {
			t.Errorf("%s: %v", env, err)
		}
	}
	var out bytes.Buffer
	if err := seedPortalCommand(context.Background(), nil, config.Config{Env: config.EnvProd}, slog.New(slog.DiscardHandler), &out); err == nil {
		t.Fatal("seed-portal ran in prod")
	}
}

func seedTestApp(t *testing.T) *app.App {
	t.Helper()
	return seedTestAppOn(t, dbtest.New(t), "")
}

// seedTestAppOn builds the cmd/api App on pool's database, sending system
// SMS from notifyTenant when set.
func seedTestAppOn(t *testing.T, pool *pgxpool.Pool, notifyTenant string) *app.App {
	t.Helper()
	u, err := url.Parse(os.Getenv(dbtest.EnvVar))
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + pool.Config().ConnConfig.Database
	q := u.Query()
	q.Set("pool_max_conns", "4")
	u.RawQuery = q.Encode()
	cfg := config.Config{NotifySystemTenantID: notifyTenant, Env: config.EnvTest, DatabaseURL: u.String(), PublicAddr: ":0", AdminAddr: "127.0.0.1:0",
		LogLevel: "info", LogFormat: "text", SecretboxKeys: "k1:" + seedTestKey, SecretboxActiveKey: "k1",
		ShutdownTimeout: 5 * time.Second, ProviderHTTPTimeout: 5 * time.Second, WorkerSoftStopTimeout: 10 * time.Second}
	a, err := app.New(context.Background(), app.ProcessAPI, cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	return a
}

// Running the seed twice gives the same data (no duplicates, the credit
// once) and working credentials each time.
func TestSeedPortalIsIdempotent(t *testing.T) {
	pool := dbtest.New(t)
	a := seedTestAppOn(t, pool, "")
	ctx := context.Background()
	first, err := seedPortal(ctx, a, seedOptions{})
	if err != nil {
		t.Fatal(err)
	}
	second, err := seedPortal(ctx, a, seedOptions{})
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	if first.ProviderAccountID != second.ProviderAccountID || first.NotifyTenantID != second.NotifyTenantID ||
		first.DemoTenantID != second.DemoTenantID || first.NewUserTenantID != second.NewUserTenantID {
		t.Fatalf("ids changed: %+v vs %+v", first, second)
	}
	if first.OwnerPassword == second.OwnerPassword || first.SandboxKey == second.SandboxKey {
		t.Fatal("credentials not renewed on the second run")
	}

	cs, cts := a.Customers(), a.Contacts()
	// The new passwords work; the old ones do not.
	for _, c := range []struct{ mobile, pw string }{{second.OwnerMobile, second.OwnerPassword}, {second.NewUserMobile, second.NewUserPassword}} {
		if res, err := cs.Users.Login(ctx, c.mobile, c.pw, false, "", ""); err != nil || res.Next != customers.NextDone {
			t.Fatalf("login %s: %+v %v", c.mobile, res, err)
		}
	}
	if _, err := cs.Users.Login(ctx, first.OwnerMobile, first.OwnerPassword, false, "", ""); err == nil {
		t.Fatal("old password still works")
	}

	count := func(sql string, args ...any) int {
		t.Helper()
		var n int
		if err := a.DB.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return n
	}
	if n := count(`SELECT count(*) FROM provider_accounts`); n != 1 {
		t.Fatalf("provider accounts = %d", n)
	}
	if n := count(`SELECT count(*) FROM sender_lines WHERE shared AND status = 'active'`); n != 3 {
		t.Fatalf("shared lines = %d", n)
	}
	if n := count(`SELECT count(*) FROM sender_lines WHERE tenant_id = $1`, second.NotifyTenantID); n != 1 {
		t.Fatalf("notify lines = %d", n)
	}
	if n := count(`SELECT count(*) FROM price_lists WHERE is_default`); n != 1 {
		t.Fatalf("default price lists = %d", n)
	}
	if n := count(`SELECT count(*) FROM tax_rates`); n != 1 {
		t.Fatalf("tax rates = %d", n)
	}
	if n := count(`SELECT count(*) FROM customer_users`); n != 2 {
		t.Fatalf("users = %d", n)
	}

	for id, wantFunds := range map[string]int64{second.NotifyTenantID: int64(seedNotifyFunds), second.DemoTenantID: int64(seedDemoFunds)} {
		tn, err := a.Tenants.Get(ctx, a.DB, id)
		if err != nil || !tn.CanSend() || tn.KYCLevel != 2 {
			t.Fatalf("tenant %s = %+v %v", id, tn, err)
		}
		bal, err := a.Ledger.Balance(ctx, a.DB, id)
		if err != nil || int64(bal.Available) != wantFunds {
			t.Fatalf("balance of %s = %+v %v", id, bal, err)
		}
	}
	rec, err := cs.Tenants.GetRecord(ctx, a.DB, second.DemoTenantID)
	if err != nil || rec.NationalID != seedDemoNationalID || rec.LegalName == "" || rec.EconomicCode == "" || rec.Type != tenant.TypeCompany {
		t.Fatalf("demo account = %+v %v", rec, err)
	}
	fresh, err := a.Tenants.Get(ctx, a.DB, second.NewUserTenantID)
	if err != nil || fresh.KYCLevel != 0 || fresh.CanSend() {
		t.Fatalf("fresh account = %+v %v", fresh, err)
	}

	page, err := cts.Contacts.List(ctx, second.DemoTenantID, contacts.Filter{}, 200, "")
	if err != nil || page.Total != seedContacts {
		t.Fatalf("contacts = %d %v", page.Total, err)
	}
	groups, err := cts.Contacts.ListGroups(ctx, second.DemoTenantID)
	if err != nil || len(groups) != 3 {
		t.Fatalf("groups = %v %v", groups, err)
	}
	tpls, err := templates.NewService(a.DB, a.Clock).ListForPortal(ctx, a.DB, second.DemoTenantID)
	if err != nil || len(tpls) != 1 || tpls[0].Status != templates.StatusApproved || len(tpls[0].ProviderRefs) != 1 {
		t.Fatalf("templates = %+v %v", tpls, err)
	}
	keys, err := cs.Tenants.ListAPIKeys(ctx, a.DB, second.DemoTenantID)
	if err != nil {
		t.Fatal(err)
	}
	active := 0
	for _, k := range keys {
		if k.RevokedAt.IsZero() {
			active++
			if k.Live {
				t.Fatal("the demo key is live")
			}
		}
	}
	if active != 1 || !strings.HasPrefix(second.SandboxKey, tenant.TestPrefix) {
		t.Fatalf("active keys = %d, key %q", active, second.SandboxKey[:8])
	}

	// The demo account can price a send (default price list and tax rate).
	q, err := a.Pricer.Quote(ctx, a.DB, billing.QuoteRequest{TenantID: second.DemoTenantID, Channel: billing.ChannelSMS,
		LineClass: lines.ClassService, Parts: 1})
	if err != nil || q.Charge.Gross() <= 0 || q.Charge.VAT <= 0 || q.Charge.Levy != 40 {
		t.Fatalf("quote = %+v %v", q, err)
	}

	// The credentials file carries the notify account and the passwords.
	env := second.envFile()
	for _, want := range []string{"NOTIFY_SYSTEM_TENANT_ID=" + second.NotifyTenantID, "DEMO_OWNER_PASSWORD=" + second.OwnerPassword,
		"DEMO_OWNER_MOBILE=09120000201", "DEMO_NEW_USER_PASSWORD=" + second.NewUserPassword} {
		if !strings.Contains(env, want) {
			t.Errorf("env file lacks %q", want)
		}
	}

	// With NOTIFY_SYSTEM_TENANT_ID set, a one-time code goes out through
	// messaging from the seeded internal account.
	b := seedTestAppOn(t, pool, second.NotifyTenantID)
	if _, err := b.Customers().OTP.Start(ctx, notify.PurposeLogin, "09121239999", "", true); err != nil {
		t.Fatalf("system sms: %v", err)
	}
	if n := count(`SELECT count(*) FROM message_requests WHERE tenant_id = $1 AND live`, second.NotifyTenantID); n != 1 {
		t.Fatalf("system sms requests = %d", n)
	}
}
