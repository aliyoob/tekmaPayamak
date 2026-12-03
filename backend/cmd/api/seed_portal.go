package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/app"
	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/contacts"
	"tekmapayamak/internal/customers"
	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/provideraccounts"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/templates"
	"tekmapayamak/internal/tenant"
)

// The portal demo seed (`api seed-portal`, TEKMA_ENV dev/test only). Every
// step finds what an earlier run created (by name, number, national id or
// mobile) instead of creating it again; the demo users get new random
// passwords on every run, and the demo sandbox key is replaced.
const (
	// seedActorID attributes the seed's admin-side changes (price list,
	// template approval, line setup); it is no admin row.
	seedActorID = "5eed0000-0000-4000-8000-000000000001"

	seedNotifyNationalID = "14000000001"
	seedNotifyMobile     = "989120000200"
	seedNotifyLine       = "50002099"
	seedNotifyFunds      = money.Rial(50_000_000)

	seedOwnerMobile    = "989120000201"
	seedDemoNationalID = "14000000002"
	seedDemoFunds      = money.Rial(5_000_000)
	seedNewUserMobile  = "989120000202"

	seedTemplateTitle = "کد تأیید ورود"
	seedKeyName       = "کلید آزمایشی نمایشی"
	// seedOldKeyName is the key name of earlier seed runs (also replaced).
	seedOldKeyName = "demo sandbox"
	seedContacts   = 40
)

// seedSharedLines are the shared pool, one per class, routed to the seed
// provider account.
var seedSharedLines = []struct {
	number string
	class  lines.Class
}{
	{"50002000", lines.ClassService},
	{"50002001", lines.ClassAdvertising},
	{"50002002", lines.ClassOTP},
}

var seedGroups = []string{"مشتریان", "همکاران", "مشتریان ویژه"}

var seedNames = []string{"علی رضایی", "زهرا محمدی", "مهدی حسینی", "فاطمه کریمی", "رضا احمدی", "مریم موسوی", "حسین جعفری",
	"سارا قاسمی", "محمد کاظمی", "نرگس صادقی"}

// seedOptions configure a seed run.
type seedOptions struct {
	// PishgamSimURL routes the shared lines to a PishgamRayan simulator
	// account (token sim-token) instead of the fake provider.
	PishgamSimURL string
}

// seedResult is what a seed run made (secrets included: written only to
// the credentials file and printed once).
type seedResult struct {
	ProviderAccountID string
	NotifyTenantID    string
	DemoTenantID      string
	OwnerMobile       string
	OwnerPassword     string
	NewUserTenantID   string
	NewUserMobile     string
	NewUserPassword   string
	SandboxKey        string
}

// seedPortalCommand runs `api seed-portal [-pishgamsim URL] [-out FILE]`.
func seedPortalCommand(ctx context.Context, args []string, cfg config.Config, log *slog.Logger, stdout io.Writer) error {
	fs := flag.NewFlagSet("seed-portal", flag.ContinueOnError)
	sim := fs.String("pishgamsim", "", "route the demo lines to this PishgamRayan simulator base URL instead of the fake provider")
	out := fs.String("out", ".env.demo.local", "file the demo credentials are written to (gitignored)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := seedAllowed(cfg); err != nil {
		return err
	}
	a, err := app.New(ctx, app.ProcessAPI, cfg, log)
	if err != nil {
		return err
	}
	defer a.Close()
	res, err := seedPortal(ctx, a, seedOptions{PishgamSimURL: *sim})
	if err != nil {
		return err
	}
	if err := os.WriteFile(*out, []byte(res.envFile()), 0o600); err != nil {
		return fmt.Errorf("seed-portal: write %s: %w", *out, err)
	}
	fmt.Fprintf(stdout, "Portal demo seeded (credentials also in %s):\n\n%s\nPut NOTIFY_SYSTEM_TENANT_ID in .env and restart the API so one-time codes go out through messaging.\n",
		*out, res.envFile())
	return nil
}

// seedAllowed refuses every environment but dev and test.
func seedAllowed(cfg config.Config) error {
	if cfg.Env != config.EnvDev && cfg.Env != config.EnvTest {
		return fmt.Errorf("seed-portal: refused in TEKMA_ENV=%s (dev and test only)", cfg.Env)
	}
	return nil
}

func (r seedResult) envFile() string {
	var b strings.Builder
	b.WriteString("# Portal demo data from `go run ./cmd/api seed-portal` (dev/test only). Never commit this file.\n")
	fmt.Fprintf(&b, "NOTIFY_SYSTEM_TENANT_ID=%s\n", r.NotifyTenantID)
	fmt.Fprintf(&b, "DEMO_OWNER_MOBILE=0%s\nDEMO_OWNER_PASSWORD=%s\nDEMO_ACCOUNT_ID=%s\nDEMO_SANDBOX_API_KEY=%s\n",
		r.OwnerMobile[2:], r.OwnerPassword, r.DemoTenantID, r.SandboxKey)
	fmt.Fprintf(&b, "DEMO_NEW_USER_MOBILE=0%s\nDEMO_NEW_USER_PASSWORD=%s\n", r.NewUserMobile[2:], r.NewUserPassword)
	return b.String()
}

// seeder holds the services a seed run uses (built from the App like the
// Admin API builds its own).
type seeder struct {
	a         *app.App
	accounts  *provideraccounts.Service
	lines     *lines.Service
	pricing   *billing.Pricing
	ledger    *billing.PGLedger
	templates *templates.Service
	tenants   *tenant.Service
	users     *customers.Service
	contacts  *contacts.Service
}

// seedPortal creates (or finds) the demo data in a; see the package doc
// of the command.
func seedPortal(ctx context.Context, a *app.App, opts seedOptions) (seedResult, error) {
	cs, cts := a.Customers(), a.Contacts()
	if cs == nil || cts == nil || cts.Contacts == nil {
		return seedResult{}, errors.New("seed-portal: customers or contacts are not wired")
	}
	s := &seeder{
		a:         a,
		accounts:  provideraccounts.NewService(a.DB, a.Box, a.Clock, a.Providers.CheckConfig, a.Cfg.ProviderBaseURLAllowed),
		lines:     lines.NewService(a.DB, a.Clock),
		pricing:   billing.NewPricing(a.DB, a.Clock, cs.Tenants),
		ledger:    billing.NewLedger(a.Clock),
		templates: templates.NewService(a.DB, a.Clock),
		tenants:   cs.Tenants,
		users:     cs.Users,
		contacts:  cts.Contacts,
	}
	ctx = audit.WithActor(ctx, audit.Actor{Type: audit.ActorSystem, Name: "seed-portal"})
	var res seedResult
	var err error
	if res.ProviderAccountID, err = s.providerAccount(ctx, opts); err != nil {
		return res, err
	}
	for _, l := range seedSharedLines {
		if _, err := s.line(ctx, l.number, l.class, res.ProviderAccountID, ""); err != nil {
			return res, err
		}
	}
	if err := s.priceList(ctx); err != nil {
		return res, err
	}
	if res.NotifyTenantID, err = s.notifyTenant(ctx, res.ProviderAccountID); err != nil {
		return res, err
	}
	if err := s.demoCustomer(ctx, res.ProviderAccountID, &res); err != nil {
		return res, err
	}
	res.NewUserMobile = seedNewUserMobile
	if res.NewUserTenantID, res.NewUserPassword, err = s.user(ctx, seedNewUserMobile, "کاربر تازه", tenant.TypeIndividual, ""); err != nil {
		return res, err
	}
	return res, nil
}

// providerAccount finds or creates the seed provider account.
func (s *seeder) providerAccount(ctx context.Context, opts seedOptions) (string, error) {
	name, cfg, secret := "seed-fake", `{"kind":"fake","autoDeliver":true}`, ""
	if opts.PishgamSimURL != "" {
		raw, err := json.Marshal(map[string]string{"kind": string(providers.KindPishgamWS), "baseUrl": opts.PishgamSimURL})
		if err != nil {
			return "", err
		}
		name, cfg, secret = "seed-pishgamsim", string(raw), "sim-token"
	}
	list, err := s.accounts.List(ctx, s.a.DB, "", "")
	if err != nil {
		return "", err
	}
	for _, v := range list {
		if v.Name == name {
			return v.ID, nil
		}
	}
	v, err := s.accounts.Create(ctx, provideraccounts.CreateInput{Name: name, Config: json.RawMessage(cfg), Secret: secret})
	if err != nil {
		return "", fmt.Errorf("seed-portal: provider account: %w", err)
	}
	return v.ID, nil
}

// line finds or creates an active SMS line routed to account: shared, or
// dedicated to tenantID.
func (s *seeder) line(ctx context.Context, number string, class lines.Class, account, tenantID string) (string, error) {
	if l, err := s.lines.ByNumber(ctx, s.a.DB, number); err == nil {
		return l.ID, nil
	} else if !errors.Is(err, lines.ErrNotFound) {
		return "", err
	}
	r, err := s.lines.Create(ctx, lines.CreateInput{Number: number, Type: lines.TypeSMS, Class: class,
		ProviderAccountIDs: []string{account}, Note: "portal demo seed"})
	if err != nil {
		return "", fmt.Errorf("seed-portal: line %s: %w", number, err)
	}
	if _, err := s.lines.Assign(ctx, r.ID, tenantID, tenantID == ""); err != nil {
		return "", fmt.Errorf("seed-portal: assign line %s: %w", number, err)
	}
	return r.ID, nil
}

// priceList creates the current tax rate (10% VAT, 40 rial levy per part)
// and a default price list when there is none.
func (s *seeder) priceList(ctx context.Context) error {
	id, err := s.pricing.CurrentTaxRateID(ctx, s.a.DB)
	if err != nil {
		return err
	}
	if id == "" {
		if _, err := s.pricing.CreateTaxRate(ctx, s.a.Clock.Now(), 1000, 40, "portal demo seed", seedActorID); err != nil {
			return fmt.Errorf("seed-portal: tax rate: %w", err)
		}
	}
	lists, _, err := s.pricing.ListPriceLists(ctx, s.a.DB, "", 1, "")
	if err != nil || len(lists) > 0 {
		return err
	}
	item := func(ch billing.Channel, class string, unit money.Rial) billing.Item {
		return billing.Item{Channel: ch, Operator: billing.Wildcard, Encoding: billing.Wildcard, LineClass: class, Unit: unit}
	}
	_, err = s.pricing.CreatePriceList(ctx, "تعرفه پایه", true, s.a.Clock.Now(), []billing.Item{
		item(billing.ChannelSMS, billing.Wildcard, 1_200),
		item(billing.ChannelSMS, string(lines.ClassAdvertising), 1_000),
		item(billing.ChannelOTP, billing.Wildcard, 1_500),
	}, seedActorID)
	if err != nil {
		return fmt.Errorf("seed-portal: price list: %w", err)
	}
	return nil
}

// findTenant returns the tenant with nationalID ("" when none).
func (s *seeder) findTenant(ctx context.Context, nationalID string) (string, error) {
	list, _, err := s.tenants.List(ctx, s.a.DB, tenant.Filter{Search: nationalID}, "", 10, "")
	if err != nil {
		return "", err
	}
	for _, r := range list {
		if r.NationalID == nationalID {
			return r.ID, nil
		}
	}
	return "", nil
}

// verify sets tenantID to KYC verified at level 2 (active) with its legal
// details, unless it already is.
func (s *seeder) verify(ctx context.Context, tenantID, legalName, economicCode string) error {
	now := s.a.Clock.Now().UTC()
	return db.WithTx(ctx, s.a.DB, func(tx pgx.Tx) error {
		cur, err := tenant.LockKYC(ctx, tx, tenantID)
		if err != nil {
			return err
		}
		if cur.KYCStatus == tenant.KYCVerified && cur.KYCLevel == 2 && cur.Status == tenant.StatusActive {
			return nil
		}
		verified, level := tenant.KYCVerified, 2
		before, after, err := tenant.ApplyKYC(ctx, tx, tenantID, tenant.KYCChange{Status: &verified, Level: &level,
			LegalName: &legalName, EconomicCode: &economicCode, ReviewedBy: seedActorID, Activate: true}, now)
		if err != nil {
			return fmt.Errorf("seed-portal: verify %s: %w", tenantID, err)
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "tenant.kyc_seed", EntityType: "tenant", EntityID: tenantID,
			TenantID: tenantID, Before: map[string]any{"kycStatus": before.KYCStatus, "kycLevel": before.KYCLevel, "status": before.Status},
			After: map[string]any{"kycStatus": after.KYCStatus, "kycLevel": after.KYCLevel, "status": after.Status}})
	})
}

// fund credits amount to tenantID once (the ref makes a repeat a no-op).
func (s *seeder) fund(ctx context.Context, tenantID string, amount money.Rial) error {
	return db.WithTx(ctx, s.a.DB, func(tx pgx.Tx) error {
		_, err := s.ledger.Credit(ctx, tx, tenantID, billing.KindTopup, amount, "seed:portal:"+tenantID, "شارژ نمایشی")
		return err
	})
}

// notifyTenant finds or creates the internal account system SMS go out
// from: active, verified at level 2, funded, with its own service line.
func (s *seeder) notifyTenant(ctx context.Context, account string) (string, error) {
	id, err := s.findTenant(ctx, seedNotifyNationalID)
	if err != nil {
		return "", err
	}
	if id == "" {
		r, err := s.tenants.Create(ctx, tenant.CreateInput{Name: "تکما پیامک (پیامک‌های سیستمی)", Type: tenant.TypeCompany,
			NationalID: seedNotifyNationalID, ContactName: "سامانه", ContactMobile: seedNotifyMobile,
			Note: "internal account for system SMS (NOTIFY_SYSTEM_TENANT_ID)", CreatedBy: seedActorID})
		if err != nil {
			return "", fmt.Errorf("seed-portal: notify account: %w", err)
		}
		id = r.ID
	}
	if err := s.verify(ctx, id, "تکما پیامک", "411111111111"); err != nil {
		return "", err
	}
	if err := s.fund(ctx, id, seedNotifyFunds); err != nil {
		return "", err
	}
	if _, err := s.line(ctx, seedNotifyLine, lines.ClassService, account, id); err != nil {
		return "", err
	}
	return id, nil
}

// user signs a portal user up with a new random password, or gives an
// existing one a new password, and returns its owned account and password.
func (s *seeder) user(ctx context.Context, mobile, name string, typ tenant.Type, accountName string) (tenantID, password string, err error) {
	if password, err = iam.GenerateTemporaryPassword(); err != nil {
		return "", "", err
	}
	exists, err := s.users.MobileRegistered(ctx, mobile)
	if err != nil {
		return "", "", err
	}
	if exists {
		if err := s.users.ResetPassword(ctx, mobile, password); err != nil {
			return "", "", fmt.Errorf("seed-portal: reset password: %w", err)
		}
		uid, err := s.users.UserIDByMobile(ctx, s.a.DB, mobile)
		if err != nil {
			return "", "", err
		}
		ms, err := s.users.Memberships(ctx, s.a.DB, uid)
		if err != nil {
			return "", "", err
		}
		for _, m := range ms {
			if m.Role == customers.RoleOwner {
				return m.TenantID, password, nil
			}
		}
		return "", "", fmt.Errorf("seed-portal: user 0%s owns no account", mobile[2:])
	}
	sess, err := s.users.Signup(ctx, customers.SignupInput{Mobile: mobile, Name: name, Password: password, AccountType: typ,
		AccountName: accountName, UserAgent: "seed-portal"})
	if err != nil {
		return "", "", fmt.Errorf("seed-portal: signup 0%s: %w", mobile[2:], err)
	}
	if err := s.users.Logout(ctx, sess.ID); err != nil {
		return "", "", err
	}
	return sess.TenantID, password, nil
}

// demoCustomer seeds the demo company: its owner, KYC level 2 with legal
// details, funds, a phone book, an approved OTP template and a sandbox key.
func (s *seeder) demoCustomer(ctx context.Context, account string, res *seedResult) error {
	res.OwnerMobile = seedOwnerMobile
	tid, pw, err := s.user(ctx, seedOwnerMobile, "مدیر نمونه", tenant.TypeCompany, "شرکت نمونه تکما")
	if err != nil {
		return err
	}
	res.DemoTenantID, res.OwnerPassword = tid, pw
	rec, err := s.tenants.GetRecord(ctx, s.a.DB, tid)
	if err != nil {
		return err
	}
	if rec.NationalID == "" {
		if _, err := s.tenants.Update(ctx, tid, tenant.Patch{NationalID: tenant.Optional[string]{Set: true, Value: seedDemoNationalID}}); err != nil {
			return fmt.Errorf("seed-portal: demo national id: %w", err)
		}
	}
	if err := s.verify(ctx, tid, "شرکت نمونه تکما (سهامی خاص)", "411234567890"); err != nil {
		return err
	}
	if err := s.fund(ctx, tid, seedDemoFunds); err != nil {
		return err
	}
	if err := s.phoneBook(ctx, tid); err != nil {
		return err
	}
	if err := s.template(ctx, tid, account); err != nil {
		return err
	}
	res.SandboxKey, err = s.sandboxKey(ctx, tid)
	return err
}

// phoneBook creates the demo groups and seedContacts contacts spread over
// them (existing ones are kept).
func (s *seeder) phoneBook(ctx context.Context, tenantID string) error {
	groups, err := s.contacts.ListGroups(ctx, tenantID)
	if err != nil {
		return err
	}
	byName := map[string]string{}
	for _, g := range groups {
		byName[g.Name] = g.ID
	}
	for _, name := range seedGroups {
		if byName[name] != "" {
			continue
		}
		g, err := s.contacts.CreateGroup(ctx, tenantID, name)
		if err != nil {
			return fmt.Errorf("seed-portal: group %s: %w", name, err)
		}
		byName[name] = g.ID
	}
	for i := range seedContacts {
		_, err := s.contacts.Create(ctx, tenantID, contacts.Input{
			Mobile:   fmt.Sprintf("9891234510%02d", i),
			Name:     seedNames[i%len(seedNames)],
			GroupIDs: []string{byName[seedGroups[i%len(seedGroups)]]},
		})
		if err != nil && !errors.Is(err, contacts.ErrContactExists) {
			return fmt.Errorf("seed-portal: contact %d: %w", i, err)
		}
	}
	return nil
}

// template creates and approves the demo OTP template, with its id on the
// seed provider account.
func (s *seeder) template(ctx context.Context, tenantID, account string) error {
	list, err := s.templates.ListForPortal(ctx, s.a.DB, tenantID)
	if err != nil {
		return err
	}
	var rec templates.Record
	for _, r := range list {
		if r.Title == seedTemplateTitle {
			rec = r
		}
	}
	if rec.ID == "" {
		if rec, err = s.templates.Create(ctx, tenantID, templates.KindOTP, seedTemplateTitle,
			"کد تأیید شما در فروشگاه نمونه: {0}", seedActorID); err != nil {
			return fmt.Errorf("seed-portal: template: %w", err)
		}
	}
	if rec.Status == templates.StatusPending {
		if rec, err = s.templates.Decide(ctx, rec.ID, true, "", seedActorID); err != nil {
			return fmt.Errorf("seed-portal: approve template: %w", err)
		}
	}
	for _, ref := range rec.ProviderRefs {
		if ref.ProviderAccountID == account {
			return nil
		}
	}
	if _, err := s.templates.SetProviderRef(ctx, rec.ID, account, "seed-otp-1"); err != nil {
		return fmt.Errorf("seed-portal: template provider ref: %w", err)
	}
	return nil
}

// sandboxKey replaces the demo sandbox key (its secret is only known when
// it is created) and returns the new secret.
func (s *seeder) sandboxKey(ctx context.Context, tenantID string) (string, error) {
	keys, err := s.tenants.ListAPIKeys(ctx, s.a.DB, tenantID)
	if err != nil {
		return "", err
	}
	for _, k := range keys {
		if (k.Name == seedKeyName || k.Name == seedOldKeyName) && k.RevokedAt.IsZero() {
			if err := s.tenants.RevokeAPIKey(ctx, k.ID); err != nil {
				return "", err
			}
		}
	}
	_, secret, err := s.tenants.CreateAPIKey(ctx, tenantID, tenant.APIKeyInput{Name: seedKeyName,
		Scopes:    []tenant.Scope{tenant.ScopeSMSSend, tenant.ScopeOTPSend, tenant.ScopeRead, tenant.ScopeInbound, tenant.ScopeAccount},
		CreatedBy: seedActorID})
	return secret, err
}
