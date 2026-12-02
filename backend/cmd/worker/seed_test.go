package main

import (
	"bytes"
	"context"
	"log/slog"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"testing"

	"tekmapayamak/internal/app"
	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/platform/secretbox"
	"tekmapayamak/internal/platform/smsparts"
	"tekmapayamak/internal/provideraccounts"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/tenant"
)

func seedConfig(t *testing.T, env config.Env) config.Config {
	t.Helper()
	pool := dbtest.New(t)
	u, err := url.Parse(os.Getenv(dbtest.EnvVar))
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + pool.Config().ConnConfig.Database
	q := u.Query()
	q.Set("pool_max_conns", "4")
	u.RawQuery = q.Encode()
	key, err := secretbox.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	return config.Config{Env: env, DatabaseURL: u.String(), SecretboxKeys: "k1:" + key, SecretboxActiveKey: "k1"}
}

// TestSeedDev runs seed-dev twice on a fresh database and checks what a
// developer relies on: the demo tenant may send through the shared line
// with both printed keys, it is priced and funded once, and a second run
// reuses the demo objects and issues new keys.
func TestSeedDev(t *testing.T) {
	if os.Getenv(dbtest.EnvVar) == "" {
		t.Skip(dbtest.EnvVar + " not set")
	}
	ctx := context.Background()
	if err := seedDev(ctx, config.Config{Env: config.EnvTest}, slog.New(slog.DiscardHandler), &bytes.Buffer{}); err == nil {
		t.Fatal("seed-dev must refuse to run outside TEKMA_ENV=dev")
	}

	cfg := seedConfig(t, config.EnvDev)
	log := slog.New(slog.DiscardHandler)
	var out bytes.Buffer
	if err := seedDev(ctx, cfg, log, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"live key " + tenant.LivePrefix, "test key " + tenant.TestPrefix, "line     " + seedLineNumber} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("output %q lacks %q", out.String(), want)
		}
	}

	a, err := app.New(ctx, app.ProcessAPI, cfg, log)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	// Runs two and three (seedDev wraps seed with app.New and printing).
	first, err := seed(ctx, a)
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	second, err := seed(ctx, a)
	if err != nil {
		t.Fatalf("third run: %v", err)
	}
	if first.TenantID != second.TenantID || first.AccountID != second.AccountID || first.Line != second.Line ||
		first.LiveKey == second.LiveKey || first.TestKey == second.TestKey {
		t.Fatalf("a re-run must reuse the demo objects and issue new keys: %+v vs %+v", first, second)
	}
	if !strings.Contains(out.String(), "tenant   "+first.TenantID) {
		t.Fatalf("runs disagree on the demo tenant: %q vs %s", out.String(), first.TenantID)
	}

	// Tenant: active with verified KYC, may send.
	tn, err := a.Tenants.Get(ctx, a.DB, first.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	if tn.Status != tenant.StatusActive || tn.KYCStatus != tenant.KYCVerified || !tn.CanSend() {
		t.Fatalf("demo tenant = %+v", tn)
	}
	// Keys: both authenticate for the demo tenant with every scope.
	for _, k := range []struct {
		raw  string
		live bool
	}{{first.LiveKey, true}, {first.TestKey, false}, {second.LiveKey, true}} {
		p, err := a.Tenants.AuthenticateAPIKey(ctx, k.raw, netip.MustParseAddr("127.0.0.1"))
		if err != nil || p.TenantID != first.TenantID || p.Live != k.live || !p.Has(tenant.ScopeSMSSend) || !p.Has(tenant.ScopeOTPSend) {
			t.Fatalf("key %q… = %+v, %v", k.raw[:12], p, err)
		}
	}
	// Wallet: credited once across three runs.
	if b, err := a.Ledger.Balance(ctx, a.DB, first.TenantID); err != nil || b.Available != seedCredit || b.Held != 0 {
		t.Fatalf("balance = %+v, %v; want %d available", b, err, seedCredit)
	}
	// Line: shared, active, served by the fake account; the tenant's
	// default service line.
	l, err := a.Lines.ResolveForTenant(ctx, a.DB, first.TenantID, seedLineNumber)
	if err != nil || !l.Shared || l.TenantID != "" || len(l.ProviderAccountIDs) != 1 || l.ProviderAccountIDs[0] != first.AccountID {
		t.Fatalf("line = %+v, %v", l, err)
	}
	if d, err := a.Lines.Default(ctx, a.DB, first.TenantID, lines.ClassService, lines.TypeSMS); err != nil || d.ID != l.ID {
		t.Fatalf("default service line = %+v, %v", d, err)
	}
	// Account: one active fake account.
	acc, err := a.ProviderAccounts.Get(ctx, a.DB, first.AccountID)
	if err != nil || acc.Kind != providers.KindFake || acc.Status != provideraccounts.StatusActive {
		t.Fatalf("account = %+v, %v", acc, err)
	}
	fakes, err := a.ProviderAccounts.ListActive(ctx, a.DB, providers.KindFake)
	if err != nil || len(fakes) != 1 {
		t.Fatalf("fake accounts = %d, %v", len(fakes), err)
	}
	// Pricing: the default list prices a one-part SMS (net + 10% VAT + levy).
	q, err := a.Pricer.Quote(ctx, a.DB, billing.QuoteRequest{TenantID: first.TenantID, Channel: billing.ChannelSMS,
		Operator: msisdn.OperatorMCI, Encoding: smsparts.GSM7, LineClass: lines.ClassService, Parts: 1})
	if err != nil {
		t.Fatal(err)
	}
	if want := (billing.Charge{Net: seedUnitNet, VAT: 100, Levy: seedLevyPerPart}); q.Charge != want {
		t.Fatalf("quote = %+v, want %+v", q.Charge, want)
	}
}
