package billing_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/platform/smsparts"
	"tekmapayamak/internal/tenant"
)

func TestValidateItems(t *testing.T) {
	ok := []billing.Item{{Channel: billing.ChannelSMS, Operator: "any", Encoding: "any", LineClass: "any", Unit: 100}}
	if _, err := billing.ValidateItems(ok); err != nil {
		t.Fatal(err)
	}
	if i, err := billing.ValidateItems(append(ok, ok[0])); !errors.Is(err, billing.ErrDuplicatePriceItem) || i != 1 {
		t.Fatalf("dup: %d %v", i, err)
	}
	bad := []billing.Item{{Channel: "fax", Operator: "any", Encoding: "any", LineClass: "any"}}
	if _, err := billing.ValidateItems(bad); !errors.Is(err, billing.ErrInvalidPriceItem) {
		t.Fatalf("bad channel: %v", err)
	}
}

func TestPricerQuote(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	clk := clock.NewFake(time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC))
	tn := tenant.Tenant{ID: ids.NewString(), Status: tenant.StatusActive, KYCStatus: tenant.KYCVerified}
	p := billing.NewPricing(pool, clk, fixedTenant{t: tn})
	admin := ids.NewString()

	req := billing.QuoteRequest{TenantID: tn.ID, Channel: billing.ChannelSMS, Operator: msisdn.OperatorMCI,
		Encoding: smsparts.UCS2, Parts: 3, LineClass: lines.ClassAdvertising}
	if _, err := p.Quote(ctx, pool, req); !errors.Is(err, billing.ErrNoPrice) {
		t.Fatalf("no lists: %v", err)
	}
	items := []billing.Item{
		{Channel: billing.ChannelSMS, Operator: "any", Encoding: "any", LineClass: "any", Unit: 200},
		{Channel: billing.ChannelSMS, Operator: "mci", Encoding: "any", LineClass: "any", Unit: 180},
		{Channel: billing.ChannelSMS, Operator: "any", Encoding: "ucs2", LineClass: "advertising", Unit: 190},
		{Channel: billing.ChannelVoiceTTS, Operator: "any", Encoding: "any", LineClass: "any", Unit: 1000},
	}
	// The first list becomes the default even without isDefault.
	pl, err := p.CreatePriceList(ctx, "Base", false, time.Time{}, items, admin)
	if err != nil || !pl.IsDefault || pl.Effective == nil || pl.Effective.Version != 1 {
		t.Fatalf("create: %+v %v", pl, err)
	}
	q, err := p.Quote(ctx, pool, req)
	if err != nil {
		t.Fatal(err)
	}
	// The operator row (weight 4) beats class+encoding (2+1); no tax yet.
	if q.UnitNet != 180 || q.Charge.Net != 540 || q.Charge.VAT != 0 || q.Charge.Levy != 0 || q.PriceListID != pl.ID {
		t.Fatalf("quote: %+v", q)
	}
	if _, err := p.CreateTaxRate(ctx, time.Time{}, 1000, 40, "VAT 10%", admin); err != nil {
		t.Fatal(err)
	}
	q, _ = p.Quote(ctx, pool, req)
	if q.Charge.Net != 540 || q.Charge.VAT != 54 || q.Charge.Levy != 120 || q.Charge.Gross() != 714 {
		t.Fatalf("taxed quote: %+v", q.Charge)
	}
	// Voice: no levy.
	v, _ := p.Quote(ctx, pool, billing.QuoteRequest{TenantID: tn.ID, Channel: billing.ChannelVoiceTTS, Parts: 2})
	if v.Charge.Net != 2000 || v.Charge.Levy != 0 || v.Charge.VAT != 200 {
		t.Fatalf("voice: %+v", v.Charge)
	}
	if _, err := p.Quote(ctx, pool, billing.QuoteRequest{TenantID: tn.ID, Channel: billing.ChannelOTP, Parts: 1}); !errors.Is(err, billing.ErrNoPrice) {
		t.Fatalf("otp: %v", err)
	}
	// Effective dating: a scheduled version applies from its time; ties → higher version.
	if _, err := p.CreateVersion(ctx, pl.ID, clk.Now().Add(-time.Hour), items, "", admin); !errors.Is(err, billing.ErrEffectiveFromInPast) {
		t.Fatalf("past: %v", err)
	}
	at := clk.Now().Add(24 * time.Hour)
	cheap := []billing.Item{{Channel: billing.ChannelSMS, Operator: "any", Encoding: "any", LineClass: "any", Unit: 150}}
	if _, err := p.CreateVersion(ctx, pl.ID, at, cheap, "v2", admin); err != nil {
		t.Fatal(err)
	}
	fix := []billing.Item{{Channel: billing.ChannelSMS, Operator: "any", Encoding: "any", LineClass: "any", Unit: 160}}
	v3, err := p.CreateVersion(ctx, pl.ID, at, fix, "correct v2", admin)
	if err != nil || v3.Version != 3 {
		t.Fatalf("v3: %+v %v", v3, err)
	}
	q, _ = p.Quote(ctx, pool, req)
	if q.UnitNet != 180 {
		t.Fatalf("before schedule: %d", q.UnitNet)
	}
	req.At = at
	q, _ = p.Quote(ctx, pool, req)
	if q.UnitNet != 160 {
		t.Fatalf("at schedule (tie → v3): %d", q.UnitNet)
	}
	got, _ := p.GetPriceList(ctx, pool, pl.ID, time.Time{})
	if got.Effective.Version != 1 || got.Next == nil || got.Next.Version != 3 {
		t.Fatalf("effective/next: %+v / %+v", got.Effective, got.Next)
	}

	// Provider costs: cheapest matching account.
	acc1, acc2 := newAccountRow(t, pool), newAccountRow(t, pool)
	if _, err := p.CreateCostVersion(ctx, acc1, time.Time{}, []billing.Item{{Channel: billing.ChannelSMS, Operator: "any", Encoding: "any", LineClass: "any", Unit: 90}}, "", admin); err != nil {
		t.Fatal(err)
	}
	if _, err := p.CreateCostVersion(ctx, acc2, time.Time{}, []billing.Item{{Channel: billing.ChannelSMS, Operator: "mci", Encoding: "any", LineClass: "any", Unit: 70}}, "", admin); err != nil {
		t.Fatal(err)
	}
	req.At = time.Time{}
	q, _ = p.Quote(ctx, pool, req)
	if q.Cost != 210 {
		t.Fatalf("cost %d, want 3 × 70", q.Cost)
	}
	if c, err := p.ProviderCost(ctx, pool, acc1, req); err != nil || c != 270 {
		t.Fatalf("provider cost: %d %v", c, err)
	}
	// Tenant override list.
	other, err := p.CreatePriceList(ctx, "VIP", false, time.Time{}, cheap, admin)
	if err != nil || other.IsDefault {
		t.Fatalf("vip: %+v %v", other, err)
	}
	tn.PriceListID = other.ID
	p2 := billing.NewPricing(pool, clk, fixedTenant{t: tn})
	q, _ = p2.Quote(ctx, pool, req)
	if q.UnitNet != 150 || q.PriceListID != other.ID {
		t.Fatalf("override: %+v", q)
	}
	if _, err := p.UpdatePriceList(ctx, pl.ID, nil, ptr(false)); !errors.Is(err, billing.ErrDefaultRequired) {
		t.Fatalf("undefault: %v", err)
	}
	upd, err := p.UpdatePriceList(ctx, other.ID, nil, ptr(true))
	if err != nil || !upd.IsDefault {
		t.Fatalf("make default: %+v %v", upd, err)
	}
	if again, _ := p.GetPriceList(ctx, pool, pl.ID, time.Time{}); again.IsDefault {
		t.Fatal("two defaults")
	}
	if _, err := p.CreatePriceList(ctx, "VIP", false, time.Time{}, cheap, admin); !errors.Is(err, billing.ErrPriceListExists) {
		t.Fatalf("dup name: %v", err)
	}
}

func ptr[T any](v T) *T { return &v }
