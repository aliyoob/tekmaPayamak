package publicapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/png"
	"testing"

	"tekmapayamak/internal/app"
	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/provideraccounts"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/templates"
	"tekmapayamak/internal/tenant"
)

// coreFixture seeds data through the real core services that app.New
// wired into the App's contract fields, calling them the way the Admin API
// handlers do: two independent admins (a maker and a checker, so four-eyes
// decisions pass), an audit actor in the context, KYC by document upload
// and review, wallet funds by an approved top-up.
type coreFixture struct {
	t   *testing.T
	a   *app.App
	ctx context.Context // carries the maker as the audit actor

	tenants   *tenant.Service
	lines     *lines.Service
	accounts  *provideraccounts.Service
	templates *templates.Service
	pricing   *billing.Pricing
	wallet    *billing.Wallet
	iam       *iam.Service

	maker, checker string // admin ids
}

// impl returns the contract field's concrete core implementation.
func impl[T any](t *testing.T, field any, name string) T {
	t.Helper()
	v, ok := field.(T)
	if !ok {
		t.Fatalf("app.%s is %T, not the core implementation", name, field)
	}
	return v
}

func newCoreFixture(t *testing.T, a *app.App) *coreFixture {
	t.Helper()
	f := &coreFixture{
		t:         t,
		a:         a,
		tenants:   impl[*tenant.Service](t, a.Tenants, "Tenants"),
		lines:     impl[*lines.Service](t, a.Lines, "Lines"),
		accounts:  impl[*provideraccounts.Service](t, a.ProviderAccounts, "ProviderAccounts"),
		templates: impl[*templates.Service](t, a.Templates, "Templates"),
		pricing:   impl[*billing.Pricing](t, a.Pricer, "Pricer"),
		iam:       iam.NewService(a.DB, a.Box, a.Clock, a.Log, iam.Config{}),
	}
	f.wallet = billing.NewWallet(a.DB, a.Clock, impl[*billing.PGLedger](t, a.Ledger, "Ledger"))
	ctx := context.Background()
	for i, who := range []*string{&f.maker, &f.checker} {
		adm, _, err := f.iam.CreateAdmin(ctx, iam.CreateAdminInput{
			Name: []string{"e2e maker", "e2e checker"}[i], Email: []string{"maker@e2e.test", "checker@e2e.test"}[i],
			Roles: []iam.Role{iam.RoleSuperAdmin},
		}, "")
		if err != nil {
			t.Fatalf("create admin: %v", err)
		}
		*who = adm.ID
	}
	f.ctx = audit.WithActor(ctx, audit.Actor{Type: audit.ActorAdmin, ID: f.maker, Name: "e2e maker"})
	return f
}

// asChecker returns a context whose audit actor is the checker.
func (f *coreFixture) asChecker() context.Context {
	return audit.WithActor(context.Background(), audit.Actor{Type: audit.ActorAdmin, ID: f.checker, Name: "e2e checker"})
}

// fourEyes is the Admin API's four-eyes rule (adminapi.fourEyes).
func (f *coreFixture) fourEyes(ctx context.Context, q db.Querier, requester, decider string) error {
	if requester == decider {
		f.t.Fatalf("four-eyes: %s decides its own request", decider)
	}
	issued, err := f.iam.HasIssuedCredential(ctx, q, requester, decider)
	if err != nil {
		return err
	}
	if issued {
		f.t.Fatalf("four-eyes: %s issued %s's credentials", requester, decider)
	}
	return nil
}

// tariff creates the current tax rate (vatBP basis points, levy per part)
// and the default price list charging unitNet per part for SMS and OTP.
func (f *coreFixture) tariff(unitNet money.Rial, vatBP int, levy money.Rial) {
	f.t.Helper()
	if _, err := f.pricing.CreateTaxRate(f.ctx, f.a.Clock.Now(), vatBP, levy, "e2e", f.maker); err != nil {
		f.t.Fatalf("tax rate: %v", err)
	}
	items := []billing.Item{
		{Channel: billing.ChannelSMS, Operator: billing.Wildcard, Encoding: billing.Wildcard, LineClass: billing.Wildcard, Unit: unitNet},
		{Channel: billing.ChannelOTP, Operator: billing.Wildcard, Encoding: billing.Wildcard, LineClass: billing.Wildcard, Unit: unitNet},
	}
	pl, err := f.pricing.CreatePriceList(f.ctx, "e2e default", true, f.a.Clock.Now(), items, f.maker)
	if err != nil {
		f.t.Fatalf("price list: %v", err)
	}
	if !pl.IsDefault {
		f.t.Fatalf("price list %s is not the default", pl.ID)
	}
}

// kycDocument is a valid 1×1 PNG, as the Admin API's upload accepts.
func kycDocument(t *testing.T) (data []byte, sum string) {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(buf.Bytes())
	return buf.Bytes(), hex.EncodeToString(h[:])
}

// activeTenant creates a tenant and verifies its KYC (upload + approval),
// which activates it (tenant.CheckStatusChange).
func (f *coreFixture) activeTenant(name, mobile string) tenant.Record {
	f.t.Helper()
	r, err := f.tenants.Create(f.ctx, tenant.CreateInput{Name: name, Type: tenant.TypeCompany, ContactMobile: mobile, CreatedBy: f.maker})
	if err != nil {
		f.t.Fatalf("create tenant: %v", err)
	}
	if r.Status != tenant.StatusPendingKYC {
		f.t.Fatalf("new tenant status = %s", r.Status)
	}
	doc, sum := kycDocument(f.t)
	if _, err := f.tenants.UploadDocument(f.ctx, r.ID, tenant.UploadInput{Type: "company_registration", FileName: "registration.png",
		ContentType: "image/png", Content: doc, SHA256: sum, UploadedBy: f.maker}); err != nil {
		f.t.Fatalf("upload kyc: %v", err)
	}
	if r, err = f.tenants.ReviewKYC(f.asChecker(), r.ID, true, "", f.checker); err != nil {
		f.t.Fatalf("approve kyc: %v", err)
	}
	if r.Status != tenant.StatusActive || r.KYCStatus != tenant.KYCVerified {
		f.t.Fatalf("tenant after KYC approval = %s/%s", r.Status, r.KYCStatus)
	}
	return r
}

// topUp registers a top-up as the maker and approves it as the checker.
func (f *coreFixture) topUp(tenantID string, amount money.Rial) {
	f.t.Helper()
	tp, _, err := f.wallet.CreateTopup(f.ctx, billing.TopupInput{TenantID: tenantID, Amount: amount, Method: billing.MethodBankTransfer,
		Reference: "e2e-" + ids.NewString(), CreatedBy: f.maker},
		billing.IdemKey{AdminID: f.maker, Operation: "createTopup", Key: ids.NewString(), RequestHash: "e2e"})
	if err != nil {
		f.t.Fatalf("create top-up: %v", err)
	}
	tp, err = f.wallet.DecideTopup(f.asChecker(), tp.ID, true, "", f.checker, f.fourEyes)
	if err != nil || tp.Status != billing.ApprovalApproved {
		f.t.Fatalf("approve top-up = %+v, %v", tp, err)
	}
}

// apiKey issues a key and returns the full secret.
func (f *coreFixture) apiKey(tenantID string, live bool, scopes ...tenant.Scope) string {
	f.t.Helper()
	if len(scopes) == 0 {
		scopes = tenant.AllScopes
	}
	_, raw, err := f.tenants.CreateAPIKey(f.ctx, tenantID, tenant.APIKeyInput{Name: "e2e", Scopes: scopes, Live: live, CreatedBy: f.maker})
	if err != nil {
		f.t.Fatalf("create api key: %v", err)
	}
	return raw
}

// fakeAccount creates an active fake provider account (config as the
// Admin API stores it, with "kind") and returns it as routing loads it.
func (f *coreFixture) fakeAccount(name, config string) providers.Account {
	f.t.Helper()
	v, err := f.accounts.Create(f.ctx, provideraccounts.CreateInput{Name: name, Config: json.RawMessage(config)})
	if err != nil {
		f.t.Fatalf("create provider account: %v", err)
	}
	rec, err := f.a.ProviderAccounts.Get(f.ctx, f.a.DB, v.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	return rec.Account
}

// line creates an active SMS service line served by accounts (in order)
// and dedicates it to tenantID.
func (f *coreFixture) line(number, tenantID string, accounts ...providers.Account) lines.Record {
	f.t.Helper()
	accIDs := make([]string, len(accounts))
	for i, acc := range accounts {
		accIDs[i] = acc.ID
	}
	r, err := f.lines.Create(f.ctx, lines.CreateInput{Number: number, Type: lines.TypeSMS, Class: lines.ClassService, ProviderAccountIDs: accIDs})
	if err != nil {
		f.t.Fatalf("create line %s: %v", number, err)
	}
	if r, err = f.lines.Assign(f.ctx, r.ID, tenantID, false); err != nil {
		f.t.Fatalf("assign line %s: %v", number, err)
	}
	return r
}

// otpTemplate creates an OTP template for tenantID, approves it and
// registers its provider-side id on each account.
func (f *coreFixture) otpTemplate(tenantID, body string, refs map[string]string) templates.Record {
	f.t.Helper()
	r, err := f.templates.Create(f.ctx, tenantID, templates.KindOTP, "e2e", body, f.maker)
	if err != nil {
		f.t.Fatalf("create template: %v", err)
	}
	if r, err = f.templates.Decide(f.asChecker(), r.ID, true, "", f.checker); err != nil {
		f.t.Fatalf("approve template: %v", err)
	}
	for accountID, ext := range refs {
		if r, err = f.templates.SetProviderRef(f.ctx, r.ID, accountID, ext); err != nil {
			f.t.Fatalf("template provider ref: %v", err)
		}
	}
	return r
}
