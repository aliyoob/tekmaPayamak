package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/app"
	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/provideraccounts"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/tenant"
)

// Demo data of seed-dev. Everything is looked up by these natural keys
// first, so a second run reuses what the first created.
const (
	seedAccountName    = "fake (dev)"
	seedAccountConfig  = `{"kind":"fake","autoDeliver":true,"autoDeliverAfter":"5s"}`
	seedLineNumber     = "50004000"
	seedTenantName     = "شرکت نمونه (dev)"
	seedTenantNational = "00000000000"   // شناسه ملی; unique, so it identifies the demo tenant
	seedTenantMobile   = "989120000000"  // canonical form, as the Admin API stores it
	seedPriceListName  = "پیش‌فرض (dev)" // created only when no default price list exists
	seedUnitNet        = money.Rial(1000)
	seedVATBasisPoints = 1000 // 10%; created only when no tax rate is in effect
	seedLevyPerPart    = money.Rial(40)
	seedCredit         = money.Rial(10_000_000)
	// seedCreditRef makes the wallet credit happen once per tenant (a
	// ledger ref is unique per tenant and kind; a replay is a no-op).
	seedCreditRef = "seed-dev"
)

// seedActorID stands for the dev seed where core records an admin id that
// may not be NULL (tenant_kyc_documents.uploaded_by): the seed runs as
// the system actor, not as an admin.
var seedActorID = uuid.Nil.String()

// seedResult is what seed-dev reports. LiveKey and TestKey are the full
// secrets, shown once.
type seedResult struct {
	TenantID  string
	AccountID string
	Line      string
	LiveKey   string
	TestKey   string
	Balance   billing.Balance
}

// seedDev fills a dev database with demo data through the real core
// services (TEKMA_ENV=dev only), the way an admin would through the Admin
// API: a fake provider account that auto-delivers, a shared SMS service
// line 50004000 served by it, the current tax rate and a default price
// list when none exist, a demo tenant activated by a KYC review, a wallet
// credit of 10,000,000 rial and a live and a sandbox API key. It is
// re-runnable: existing demo objects are reused and the credit is applied
// once; every run issues a new pair of keys, printed once to w.
func seedDev(ctx context.Context, cfg config.Config, log *slog.Logger, w io.Writer) error {
	if cfg.Env != config.EnvDev {
		return errors.New("seed-dev runs only with TEKMA_ENV=dev")
	}
	a, err := app.New(ctx, app.ProcessWorker, cfg, log)
	if err != nil {
		return err
	}
	defer a.Close()
	res, err := seed(ctx, a)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "tenant   %s\nline     %s (shared, fake account %s)\nbalance  %d rial available\nlive key %s\ntest key %s\n",
		res.TenantID, res.Line, res.AccountID, res.Balance.Available, res.LiveKey, res.TestKey)
	return err
}

// seedServices are the core implementations behind the App's contract
// fields (wireCore sets them).
type seedServices struct {
	tenants  *tenant.Service
	lines    *lines.Service
	accounts *provideraccounts.Service
	pricing  *billing.Pricing
	ledger   *billing.PGLedger
}

func coreServices(a *app.App) (seedServices, error) {
	var s seedServices
	var ok [5]bool
	s.tenants, ok[0] = a.Tenants.(*tenant.Service)
	s.lines, ok[1] = a.Lines.(*lines.Service)
	s.accounts, ok[2] = a.ProviderAccounts.(*provideraccounts.Service)
	s.pricing, ok[3] = a.Pricer.(*billing.Pricing)
	s.ledger, ok[4] = a.Ledger.(*billing.PGLedger)
	for _, v := range ok {
		if !v {
			return seedServices{}, errors.New("seed-dev: the App's core contract fields are not the core implementations")
		}
	}
	return s, nil
}

func seed(ctx context.Context, a *app.App) (seedResult, error) {
	s, err := coreServices(a)
	if err != nil {
		return seedResult{}, err
	}
	ctx = audit.WithActor(ctx, audit.Actor{Type: audit.ActorSystem, Name: "worker seed-dev"})

	acc, err := seedAccount(ctx, a, s)
	if err != nil {
		return seedResult{}, fmt.Errorf("provider account: %w", err)
	}
	line, err := seedLine(ctx, a, s, acc)
	if err != nil {
		return seedResult{}, fmt.Errorf("line: %w", err)
	}
	if err := seedTariff(ctx, a, s); err != nil {
		return seedResult{}, fmt.Errorf("tariff: %w", err)
	}
	tn, err := seedTenant(ctx, a, s)
	if err != nil {
		return seedResult{}, fmt.Errorf("tenant: %w", err)
	}
	if err := db.WithTx(ctx, a.DB, func(tx pgx.Tx) error {
		_, err := s.ledger.Credit(ctx, tx, tn.ID, billing.KindTopup, seedCredit, seedCreditRef, "dev seed credit")
		return err
	}); err != nil {
		return seedResult{}, fmt.Errorf("wallet credit: %w", err)
	}
	res := seedResult{TenantID: tn.ID, AccountID: acc.ID, Line: line.Number}
	for _, k := range []struct {
		live bool
		name string
		out  *string
	}{{true, "demo live (seed-dev)", &res.LiveKey}, {false, "demo sandbox (seed-dev)", &res.TestKey}} {
		if _, *k.out, err = s.tenants.CreateAPIKey(ctx, tn.ID, tenant.APIKeyInput{Name: k.name, Scopes: tenant.AllScopes, Live: k.live}); err != nil {
			return seedResult{}, fmt.Errorf("api key: %w", err)
		}
	}
	if res.Balance, err = a.Ledger.Balance(ctx, a.DB, tn.ID); err != nil {
		return seedResult{}, err
	}
	return res, nil
}

// seedAccount returns the fake account named seedAccountName, creating it
// when missing (the fake kind is registered in dev and test only).
func seedAccount(ctx context.Context, a *app.App, s seedServices) (provideraccounts.Record, error) {
	views, err := s.accounts.List(ctx, a.DB, providers.KindFake, "")
	if err != nil {
		return provideraccounts.Record{}, err
	}
	id := ""
	for _, v := range views {
		if v.Name == seedAccountName {
			id = v.ID
		}
	}
	if id == "" {
		v, err := s.accounts.Create(ctx, provideraccounts.CreateInput{Name: seedAccountName, Config: json.RawMessage(seedAccountConfig)})
		if err != nil {
			return provideraccounts.Record{}, err
		}
		id = v.ID
	}
	rec, err := s.accounts.Get(ctx, a.DB, id)
	if err != nil {
		return provideraccounts.Record{}, err
	}
	if rec.Status != provideraccounts.StatusActive {
		return provideraccounts.Record{}, fmt.Errorf("account %q (%s) is %s; activate it in the admin panel", seedAccountName, id, rec.Status)
	}
	return rec, nil
}

// seedLine returns the shared line seedLineNumber, creating it (served by
// acc) when missing. An existing unassigned line is shared; one dedicated
// to a tenant is left alone and reported.
func seedLine(ctx context.Context, a *app.App, s seedServices, acc provideraccounts.Record) (lines.Line, error) {
	l, err := s.lines.ByNumber(ctx, a.DB, seedLineNumber)
	if errors.Is(err, lines.ErrNotFound) {
		r, err := s.lines.Create(ctx, lines.CreateInput{Number: seedLineNumber, Type: lines.TypeSMS, Class: lines.ClassService,
			ProviderAccountIDs: []string{acc.ID}, Note: "dev seed"})
		if err != nil {
			return lines.Line{}, err
		}
		l = r.Line
	} else if err != nil {
		return lines.Line{}, err
	}
	switch {
	case l.TenantID != "":
		return lines.Line{}, fmt.Errorf("line %s is dedicated to tenant %s; seed-dev needs it shared", l.Number, l.TenantID)
	case !l.Shared:
		r, err := s.lines.Assign(ctx, l.ID, "", true)
		if err != nil {
			return lines.Line{}, err
		}
		l = r.Line
	}
	if l.Status != lines.StatusActive {
		return lines.Line{}, fmt.Errorf("line %s is %s; activate it in the admin panel", l.Number, l.Status)
	}
	return l, nil
}

// seedTariff creates the current tax rate and a default price list (SMS
// and OTP at seedUnitNet per part) unless they already exist.
func seedTariff(ctx context.Context, a *app.App, s seedServices) error {
	rate, err := s.pricing.CurrentTaxRateID(ctx, a.DB)
	if err != nil {
		return err
	}
	if rate == "" {
		if _, err := s.pricing.CreateTaxRate(ctx, a.Clock.Now(), seedVATBasisPoints, seedLevyPerPart, "dev seed", ""); err != nil {
			return err
		}
	}
	lists, _, err := s.pricing.ListPriceLists(ctx, a.DB, "", 1, "")
	if err != nil {
		return err
	}
	if len(lists) > 0 && lists[0].IsDefault {
		return nil
	}
	wc := billing.Wildcard
	items := []billing.Item{
		{Channel: billing.ChannelSMS, Operator: wc, Encoding: wc, LineClass: wc, Unit: seedUnitNet},
		{Channel: billing.ChannelOTP, Operator: wc, Encoding: wc, LineClass: wc, Unit: seedUnitNet},
	}
	_, err = s.pricing.CreatePriceList(ctx, seedPriceListName, true, a.Clock.Now(), items, "")
	return err
}

// seedTenant returns the demo tenant (by national id), creating it and
// taking it through KYC — document upload, approval, which activates it
// — as far as needed.
func seedTenant(ctx context.Context, a *app.App, s seedServices) (tenant.Record, error) {
	t, err := findTenant(ctx, a, s)
	if errors.Is(err, tenant.ErrNotFound) {
		t, err = s.tenants.Create(ctx, tenant.CreateInput{Name: seedTenantName, Type: tenant.TypeCompany,
			NationalID: seedTenantNational, ContactMobile: seedTenantMobile, Note: "dev seed"})
	}
	if err != nil {
		return tenant.Record{}, err
	}
	if t.KYCStatus == tenant.KYCNotSubmitted || t.KYCStatus == tenant.KYCRejected {
		doc, sum, err := kycDocument()
		if err != nil {
			return tenant.Record{}, err
		}
		if _, err := s.tenants.UploadDocument(ctx, t.ID, tenant.UploadInput{Type: "company_registration", FileName: "registration.png",
			ContentType: "image/png", Content: doc, SHA256: sum, Note: "dev seed", UploadedBy: seedActorID}); err != nil {
			return tenant.Record{}, err
		}
		t.KYCStatus = tenant.KYCPending
	}
	if t.KYCStatus == tenant.KYCPending {
		if t, err = s.tenants.ReviewKYC(ctx, t.ID, true, "dev seed", ""); err != nil {
			return tenant.Record{}, err
		}
	}
	if t.Status != tenant.StatusActive {
		if t, err = s.tenants.SetStatus(ctx, t.ID, tenant.StatusActive, "dev seed"); err != nil {
			return tenant.Record{}, err
		}
	}
	return t, nil
}

func findTenant(ctx context.Context, a *app.App, s seedServices) (tenant.Record, error) {
	recs, _, err := s.tenants.List(ctx, a.DB, tenant.Filter{Search: seedTenantNational}, "", 50, "")
	if err != nil {
		return tenant.Record{}, err
	}
	for _, r := range recs {
		if r.NationalID == seedTenantNational {
			return r, nil
		}
	}
	return tenant.Record{}, tenant.ErrNotFound
}

// kycDocument is a 1×1 PNG: a file the Admin API's upload would accept.
func kycDocument() ([]byte, string, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(buf.Bytes())
	return buf.Bytes(), hex.EncodeToString(sum[:]), nil
}
