package devcore

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/provideraccounts"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/settings"
	"tekmapayamak/internal/templates"
	"tekmapayamak/internal/tenant"
)

func TestCountParams(t *testing.T) {
	for body, want := range map[string]int{
		"no params":            0,
		"code {0}":             1,
		"{0} and {1}":          2,
		"{2} only":             3,
		"{1}{0}{1} {x} {} {0}": 2,
	} {
		if got := countParams(body); got != want {
			t.Errorf("countParams(%q) = %d, want %d", body, got, want)
		}
	}
}

func TestIPAllowed(t *testing.T) {
	ip := netip.MustParseAddr("10.1.2.3")
	for _, tc := range []struct {
		allowed []string
		ip      netip.Addr
		want    bool
	}{
		{nil, ip, true},
		{[]string{"10.1.2.3"}, ip, true},
		{[]string{"10.1.0.0/16"}, ip, true},
		{[]string{"10.1.0.0/16"}, netip.MustParseAddr("::ffff:10.1.9.9"), true},
		{[]string{"192.168.0.1", "10.2.0.0/16"}, ip, false},
		{[]string{"10.1.2.3"}, netip.Addr{}, false},
	} {
		if got := ipAllowed(tc.allowed, tc.ip); got != tc.want {
			t.Errorf("ipAllowed(%v, %v) = %v, want %v", tc.allowed, tc.ip, got, tc.want)
		}
	}
}

func TestTenants(t *testing.T) {
	pool := newPool(t)
	ctx := context.Background()
	c := New(pool)

	tn, err := c.Tenants.CreateTenant(ctx, pool, TenantSpec{Name: "acme", RefundUndelivered: true})
	if err != nil {
		t.Fatal(err)
	}
	if !tn.CanSend() || tn.DailyMessageLimit != 50_000 || tn.MaxTPS != 50 || !tn.RefundUndelivered {
		t.Fatalf("created tenant = %+v", tn)
	}
	got, err := c.Tenants.Get(ctx, pool, tn.ID)
	if err != nil || got != tn {
		t.Fatalf("Get = %+v, %v; want %+v", got, err, tn)
	}
	for _, id := range []string{ids.NewString(), "nope"} {
		if _, err := c.Tenants.Get(ctx, pool, id); !errors.Is(err, tenant.ErrNotFound) {
			t.Fatalf("Get(%q) = %v", id, err)
		}
	}
	if _, err := c.Tenants.CreateTenant(ctx, pool, TenantSpec{Status: tenant.StatusActive, KYC: tenant.KYCPending}); !errors.Is(err, tenant.ErrKYCRequired) {
		t.Fatalf("CreateTenant active without KYC = %v", err)
	}
	pending, err := c.Tenants.CreateTenant(ctx, pool, TenantSpec{Status: tenant.StatusPendingKYC, KYC: tenant.KYCNotSubmitted})
	if err != nil || pending.CanSend() {
		t.Fatalf("pending tenant = %+v, %v", pending, err)
	}
	tn.Status = tenant.StatusSuspended
	if err := c.Tenants.UpdateTenant(ctx, pool, tn); err != nil {
		t.Fatal(err)
	}
	if got, _ := c.Tenants.Get(ctx, pool, tn.ID); got.Status != tenant.StatusSuspended || got.CanSend() {
		t.Fatalf("after update = %+v", got)
	}

	// API keys.
	raw, keyID, err := c.Tenants.CreateAPIKey(ctx, pool, tn.ID, true, []tenant.Scope{tenant.ScopeSMSSend}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(raw, "sk_live_") {
		t.Fatalf("raw key %q", raw[:8])
	}
	ip := netip.MustParseAddr("203.0.113.7")
	p, err := c.Tenants.AuthenticateAPIKey(ctx, raw, ip)
	if err != nil {
		t.Fatal(err)
	}
	if p.TenantID != tn.ID || p.KeyID != keyID || !p.Live || !p.Has(tenant.ScopeSMSSend) || p.Has(tenant.ScopeRead) {
		t.Fatalf("principal = %+v", p)
	}
	testRaw, _, err := c.Tenants.CreateAPIKey(ctx, pool, tn.ID, false, AllScopes(), []string{"203.0.113.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	if p, err := c.Tenants.AuthenticateAPIKey(ctx, testRaw, ip); err != nil || p.Live || len(p.Scopes) != len(AllScopes()) {
		t.Fatalf("sandbox principal = %+v, %v", p, err)
	}
	if _, err := c.Tenants.AuthenticateAPIKey(ctx, testRaw, netip.MustParseAddr("198.51.100.1")); !errors.Is(err, tenant.ErrIPNotAllowed) {
		t.Fatalf("key from a foreign IP = %v", err)
	}
	for name, k := range map[string]string{
		"empty":         "",
		"no prefix":     strings.TrimPrefix(raw, "sk_live_"),
		"wrong env":     "sk_test_" + strings.TrimPrefix(raw, "sk_live_"),
		"tampered":      raw[:len(raw)-1] + flip(raw[len(raw)-1]),
		"short":         raw[:20],
		"unknown":       "sk_live_" + strings.Repeat("ab", 32),
		"wrong charset": "sk_live_" + strings.Repeat("z", 64),
	} {
		if _, err := c.Tenants.AuthenticateAPIKey(ctx, k, ip); !errors.Is(err, tenant.ErrInvalidAPIKey) {
			t.Errorf("%s: AuthenticateAPIKey = %v, want ErrInvalidAPIKey", name, err)
		}
	}
	if err := c.Tenants.RevokeAPIKey(ctx, pool, keyID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Tenants.AuthenticateAPIKey(ctx, raw, ip); !errors.Is(err, tenant.ErrInvalidAPIKey) {
		t.Fatalf("revoked key = %v", err)
	}
	expRaw, expID, err := c.Tenants.CreateAPIKey(ctx, pool, tn.ID, true, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE devcore_api_keys SET expires_at = now() - interval '1 second' WHERE id = $1`, expID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Tenants.AuthenticateAPIKey(ctx, expRaw, ip); !errors.Is(err, tenant.ErrInvalidAPIKey) {
		t.Fatalf("expired key = %v", err)
	}
	if _, _, err := c.Tenants.CreateAPIKey(ctx, pool, tn.ID, true, nil, []string{"not-an-ip"}); err == nil {
		t.Fatal("CreateAPIKey accepted a bad allowlist entry")
	}
}

func flip(b byte) string {
	if b == 'a' {
		return "b"
	}
	return "a"
}

func TestLines(t *testing.T) {
	pool := newPool(t)
	ctx := context.Background()
	var l Lines
	tenantA, tenantB := ids.NewString(), ids.NewString()
	acc1, acc2 := ids.NewString(), ids.NewString()

	own, err := l.CreateLine(ctx, pool, lines.Line{Number: "3000200", TenantID: tenantA, Class: lines.ClassOTP,
		ProviderAccountIDs: []string{acc2, acc1}})
	if err != nil {
		t.Fatal(err)
	}
	if own.ID == "" || !own.Inbound || own.Type != lines.TypeSMS || own.Status != lines.StatusActive {
		t.Fatalf("created line = %+v", own)
	}
	shared, err := l.CreateLine(ctx, pool, lines.Line{Number: "1000100", Shared: true, Class: lines.ClassOTP,
		ProviderAccountIDs: []string{acc1}})
	if err != nil {
		t.Fatal(err)
	}
	voice, err := l.CreateLine(ctx, pool, lines.Line{Number: "2000100", TenantID: tenantA, Type: lines.TypeVoice,
		ProviderAccountIDs: []string{acc1}})
	if err != nil || voice.Inbound {
		t.Fatalf("voice line = %+v, %v", voice, err)
	}
	inactive, err := l.CreateLine(ctx, pool, lines.Line{Number: "3000300", TenantID: tenantA, Status: lines.StatusInactive,
		ProviderAccountIDs: []string{acc1}})
	if err != nil {
		t.Fatal(err)
	}

	if got, err := l.ResolveForTenant(ctx, pool, tenantA, own.Number); err != nil || !slices.Equal(got.ProviderAccountIDs, []string{acc2, acc1}) {
		t.Fatalf("ResolveForTenant own = %+v, %v", got, err)
	}
	if _, err := l.ResolveForTenant(ctx, pool, tenantB, shared.Number); err != nil {
		t.Fatalf("ResolveForTenant shared = %v", err)
	}
	for _, tc := range []struct {
		tenant, number string
		want           error
	}{
		{tenantB, own.Number, lines.ErrNotAllowed},
		{tenantA, "999", lines.ErrNotFound},
		{tenantA, inactive.Number, lines.ErrLineInactive},
	} {
		if _, err := l.ResolveForTenant(ctx, pool, tc.tenant, tc.number); !errors.Is(err, tc.want) {
			t.Errorf("ResolveForTenant(%s) = %v, want %v", tc.number, err, tc.want)
		}
	}

	if got, err := l.Default(ctx, pool, tenantA, lines.ClassOTP, lines.TypeSMS); err != nil || got.ID != own.ID {
		t.Fatalf("Default own = %+v, %v", got, err)
	}
	if got, err := l.Default(ctx, pool, tenantB, lines.ClassOTP, lines.TypeSMS); err != nil || got.ID != shared.ID {
		t.Fatalf("Default shared = %+v, %v", got, err)
	}
	if _, err := l.Default(ctx, pool, tenantB, lines.ClassAdvertising, lines.TypeSMS); !errors.Is(err, lines.ErrNotFound) {
		t.Fatalf("Default none = %v", err)
	}
	if got, err := l.ByNumber(ctx, pool, inactive.Number); err != nil || got.Status != lines.StatusInactive {
		t.Fatalf("ByNumber = %+v, %v", got, err)
	}
	if _, err := l.ByNumber(ctx, pool, "nope"); !errors.Is(err, lines.ErrNotFound) {
		t.Fatalf("ByNumber unknown = %v", err)
	}

	numbers := func(ls []lines.Line) []string {
		out := []string{}
		for _, x := range ls {
			out = append(out, x.Number)
		}
		return out
	}
	in, err := l.ListInbound(ctx, pool, acc1)
	if err != nil || !slices.Equal(numbers(in), []string{shared.Number, own.Number}) {
		t.Fatalf("ListInbound(acc1) = %v, %v", numbers(in), err)
	}
	own.Inbound = false
	if err := l.UpdateLine(ctx, pool, own); err != nil {
		t.Fatal(err)
	}
	if in, err := l.ListInbound(ctx, pool, acc1); err != nil || !slices.Equal(numbers(in), []string{shared.Number}) {
		t.Fatalf("ListInbound after update = %v, %v", numbers(in), err)
	}
	if in, err := l.ListInbound(ctx, pool, ids.NewString()); err != nil || in == nil || len(in) != 0 {
		t.Fatalf("ListInbound none = %v, %v", in, err)
	}
	all, err := l.ListForTenant(ctx, pool, tenantA)
	if err != nil || !slices.Equal(numbers(all), []string{shared.Number, voice.Number, own.Number}) {
		t.Fatalf("ListForTenant = %v, %v", numbers(all), err)
	}
	if _, err := l.CreateLine(ctx, pool, lines.Line{Number: own.Number}); err == nil {
		t.Fatal("duplicate number accepted")
	}
	if err := l.UpdateLine(ctx, pool, lines.Line{ID: ids.NewString(), Number: "x"}); !errors.Is(err, lines.ErrNotFound) {
		t.Fatalf("UpdateLine unknown = %v", err)
	}
}

func TestTemplates(t *testing.T) {
	pool := newPool(t)
	ctx := context.Background()
	var tp Templates
	tenantA, acc := ids.NewString(), ids.NewString()
	tpl, err := tp.CreateTemplate(ctx, pool, templates.Template{TenantID: tenantA, Body: "کد شما {0} است ({1})"})
	if err != nil {
		t.Fatal(err)
	}
	if tpl.ParamCount != 2 || tpl.Status != templates.StatusApproved || tpl.Kind != templates.KindOTP {
		t.Fatalf("created template = %+v", tpl)
	}
	if got, err := tp.Get(ctx, pool, tenantA, tpl.ID); err != nil || got != tpl {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	if _, err := tp.Get(ctx, pool, ids.NewString(), tpl.ID); !errors.Is(err, templates.ErrNotFound) {
		t.Fatalf("Get other tenant = %v", err)
	}
	if err := tpl.CheckParams([]string{"1234", "x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := tp.ProviderRef(ctx, pool, tpl.ID, acc); !errors.Is(err, templates.ErrNoProviderRef) {
		t.Fatalf("ProviderRef unset = %v", err)
	}
	if err := tp.SetProviderRef(ctx, pool, tpl.ID, acc, "otp-1"); err != nil {
		t.Fatal(err)
	}
	if err := tp.SetProviderRef(ctx, pool, tpl.ID, acc, "otp-2"); err != nil {
		t.Fatal(err)
	}
	if ref, err := tp.ProviderRef(ctx, pool, tpl.ID, acc); err != nil || ref != "otp-2" {
		t.Fatalf("ProviderRef = %q, %v", ref, err)
	}
	pend, err := tp.CreateTemplate(ctx, pool, templates.Template{TenantID: tenantA, Body: "hi", Kind: templates.KindText, Status: templates.StatusPending})
	if err != nil {
		t.Fatal(err)
	}
	list, err := tp.ListForTenant(ctx, pool, tenantA)
	if err != nil || len(list) != 2 || list[0].ID != tpl.ID || list[1].ID != pend.ID {
		t.Fatalf("ListForTenant = %+v, %v", list, err)
	}
	if list, err := tp.ListForTenant(ctx, pool, ids.NewString()); err != nil || list == nil || len(list) != 0 {
		t.Fatalf("ListForTenant empty = %v, %v", list, err)
	}
}

func TestProviderAccounts(t *testing.T) {
	pool := newPool(t)
	ctx := context.Background()
	var s ProviderAccounts
	rec, err := s.CreateAccount(ctx, pool, AccountSpec{Kind: providers.KindFake, Name: "b-fake",
		Config: json.RawMessage(`{"kind":"fake","autoDeliver":true}`), Secret: "tok", MaxConcurrency: 3})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Status != provideraccounts.StatusActive || rec.Secret != "tok" || rec.MaxConcurrency != 3 || rec.Version == "" || rec.Circuit != "" {
		t.Fatalf("created = %+v", rec)
	}
	var cfg map[string]any
	if err := json.Unmarshal(rec.Config, &cfg); err != nil || cfg["kind"] != "fake" || cfg["autoDeliver"] != true {
		t.Fatalf("config = %s, %v", rec.Config, err)
	}
	other, err := s.CreateAccount(ctx, pool, AccountSpec{ID: ids.NewString(), Kind: providers.KindSMPP, Name: "a-smpp"})
	if err != nil || other.Config != nil {
		t.Fatalf("second account = %+v, %v", other, err)
	}

	// Runtime state never changes the Version; only newer observations stick.
	now := time.Now().UTC().Truncate(time.Microsecond)
	if err := s.RecordBalance(ctx, pool, rec.ID, 5_000, now); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordBalance(ctx, pool, rec.ID, 1, now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordCircuit(ctx, pool, rec.ID, provideraccounts.CircuitOpen, now); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordCircuit(ctx, pool, rec.ID, provideraccounts.CircuitClosed, now); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordCheck(ctx, pool, rec.ID, provideraccounts.CheckResult{At: now, OK: false, Error: "timeout", EgressIP: "1.2.3.4"}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, pool, rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != rec.Version || got.LastBalance != 5_000 || !got.LastBalanceAt.Equal(now) ||
		got.Circuit != provideraccounts.CircuitOpen || !got.CircuitChangedAt.Equal(now) ||
		got.LastCheck.Error != "timeout" || got.LastCheck.EgressIP != "1.2.3.4" || !got.LastCheck.At.Equal(now) {
		t.Fatalf("after Record* = %+v", got)
	}
	if err := s.RecordCircuit(ctx, pool, rec.ID, "bogus", now.Add(time.Second)); err == nil {
		t.Fatal("RecordCircuit accepted an invalid state")
	}
	for _, err := range []error{
		s.RecordBalance(ctx, pool, "missing", 1, now),
		s.RecordCheck(ctx, pool, "missing", provideraccounts.CheckResult{At: now}),
		s.RecordCircuit(ctx, pool, "missing", provideraccounts.CircuitOpen, now),
		s.SetStatus(ctx, pool, "missing", provideraccounts.StatusDisabled),
	} {
		if !errors.Is(err, provideraccounts.ErrNotFound) {
			t.Errorf("missing account: %v", err)
		}
	}
	if _, err := s.Get(ctx, pool, "missing"); !errors.Is(err, provideraccounts.ErrNotFound) {
		t.Fatalf("Get missing = %v", err)
	}

	// Configuration changes move the Version forward, even in one statement burst.
	if err := s.UpdateConfig(ctx, pool, rec.ID, json.RawMessage(`{"kind":"fake"}`)); err != nil {
		t.Fatal(err)
	}
	v2, _ := s.Get(ctx, pool, rec.ID)
	if err := s.UpdateSecret(ctx, pool, rec.ID, "tok2"); err != nil {
		t.Fatal(err)
	}
	v3, _ := s.Get(ctx, pool, rec.ID)
	if v2.Version == rec.Version || v3.Version == v2.Version || v3.Secret != "tok2" {
		t.Fatalf("versions %s → %s → %s", rec.Version, v2.Version, v3.Version)
	}

	list, err := s.ListActive(ctx, pool)
	if err != nil || len(list) != 2 || list[0].Name != "a-smpp" || list[1].Name != "b-fake" {
		t.Fatalf("ListActive = %+v, %v", list, err)
	}
	if list, err := s.ListActive(ctx, pool, providers.KindFake, providers.KindPishgamWS); err != nil || len(list) != 1 || list[0].ID != rec.ID {
		t.Fatalf("ListActive(fake) = %+v, %v", list, err)
	}
	if err := s.SetStatus(ctx, pool, rec.ID, provideraccounts.StatusDisabled); err != nil {
		t.Fatal(err)
	}
	if list, err := s.ListActive(ctx, pool, providers.KindFake); err != nil || len(list) != 0 {
		t.Fatalf("ListActive after disable = %+v, %v", list, err)
	}
	if v4, _ := s.Get(ctx, pool, rec.ID); v4.Version == v3.Version || v4.Status != provideraccounts.StatusDisabled {
		t.Fatalf("disabled = %+v", v4)
	}
}

func TestSettings(t *testing.T) {
	pool := newPool(t)
	ctx := context.Background()
	var s Settings
	got, err := s.Get(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	def := settings.Defaults()
	if got.AdvertisingWindow != def.AdvertisingWindow || got.DefaultDailyMessageLimit != def.DefaultDailyMessageLimit ||
		got.DefaultMaxTPS != def.DefaultMaxTPS || got.BlockLinksOnAdvertising || len(got.AlertMobiles) != 0 {
		t.Fatalf("defaults = %+v", got)
	}
	want := settings.Settings{
		AdvertisingWindow:        settings.Window{Start: 9 * 60, End: 21 * 60},
		DefaultDailyMessageLimit: 10,
		DefaultMaxTPS:            5,
		BlockLinksOnAdvertising:  true,
		AlertMobiles:             []string{"989121234567"},
	}
	if err := s.Put(ctx, pool, want); err != nil {
		t.Fatal(err)
	}
	got, err = s.Get(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if got.AdvertisingWindow != want.AdvertisingWindow || got.DefaultDailyMessageLimit != 10 || got.DefaultMaxTPS != 5 ||
		!got.BlockLinksOnAdvertising || !slices.Equal(got.AlertMobiles, want.AlertMobiles) {
		t.Fatalf("after Put = %+v", got)
	}
	// A partially saved table: missing keys fall back to the defaults.
	if _, err := pool.Exec(ctx, `DELETE FROM app_settings WHERE key = $1`, settings.KeyDefaultMaxTPS); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(ctx, pool); err != nil || got.DefaultMaxTPS != def.DefaultMaxTPS || got.DefaultDailyMessageLimit != 10 {
		t.Fatalf("partial = %+v, %v", got, err)
	}
	if err := s.Put(ctx, pool, settings.Settings{}); !errors.Is(err, settings.ErrInvalid) {
		t.Fatalf("Put invalid = %v", err)
	}
}
