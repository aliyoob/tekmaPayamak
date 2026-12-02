package portalapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/platform/ids"
)

func TestWalletPaymentsAPI(t *testing.T) {
	env := newPortalEnv(t)
	c := kycLevel1(t, env, "09121000331", "individual", "0065432101")
	lvl0 := env.signup("09121000332", "بدون احراز", "individual")

	w := c.must(c.do(http.MethodGet, "/wallet", nil), http.StatusOK)
	if w["available"] != 0.0 || w["currency"] != "IRR" || w["topupMin"] != 100000.0 || w["lowBalance"] != true {
		t.Fatalf("wallet = %v", w)
	}
	pl := c.must(c.do(http.MethodGet, "/price-list", nil), http.StatusOK)
	if _, ok := pl["items"].([]any); !ok {
		t.Fatalf("price list = %v", pl)
	}
	// With a default list and a 10% VAT + 40 rial levy rate.
	ctx := context.Background()
	pricing := env.app.KYC().Pricing
	if _, err := pricing.CreatePriceList(ctx, "پایه", true, time.Time{}, []billing.Item{
		{Channel: billing.ChannelSMS, Operator: "any", Encoding: "any", LineClass: "any", Unit: 1000},
		{Channel: billing.ChannelVoiceTTS, Operator: "any", Encoding: "any", LineClass: "any", Unit: 2000},
	}, ids.NewString()); err != nil {
		t.Fatal(err)
	}
	if _, err := pricing.CreateTaxRate(ctx, time.Time{}, 1000, 40, "", ids.NewString()); err != nil {
		t.Fatal(err)
	}
	pl = c.must(c.do(http.MethodGet, "/price-list", nil), http.StatusOK)
	rows := map[string]map[string]any{}
	for _, it := range listOf(pl, "items") {
		rows[it["channel"].(string)] = it
	}
	if pl["name"] != "پایه" || pl["vatPercent"] != 10.0 || pl["levyPerPart"] != 40.0 ||
		rows["sms"]["unitNet"] != 1000.0 || rows["sms"]["unitVat"] != 100.0 || rows["sms"]["levy"] != 40.0 || rows["sms"]["unitTotal"] != 1140.0 ||
		rows["voice_tts"]["levy"] != 0.0 || rows["voice_tts"]["unitTotal"] != 2200.0 {
		t.Fatalf("price list = %v", pl)
	}

	if r := c.do(http.MethodPost, "/payments", map[string]any{"amount": 1_000_000}); r.status != 400 {
		t.Fatalf("no Idempotency-Key: %d %s", r.status, r.body)
	}
	if r := lvl0.do(http.MethodPost, "/payments", map[string]any{"amount": 1_000_000}, "Idempotency-Key", "pay-key-0001"); r.status != 409 ||
		r.code() != "kyc_required" {
		t.Fatalf("level 0 payment: %d %s", r.status, r.body)
	}
	if r := c.do(http.MethodPost, "/payments", map[string]any{"amount": 5_000}, "Idempotency-Key", "pay-key-0002"); r.status != 422 ||
		r.code() != "amount_out_of_range" {
		t.Fatalf("small payment: %d %s", r.status, r.body)
	}
	p := c.must(c.do(http.MethodPost, "/payments", map[string]any{"amount": 1_250_000}, "Idempotency-Key", "pay-key-0003"), http.StatusCreated)
	again := c.must(c.do(http.MethodPost, "/payments", map[string]any{"amount": 1_250_000}, "Idempotency-Key", "pay-key-0003"), http.StatusCreated)
	if p["status"] != "pending" || p["gateway"] != "fake" || p["id"] != again["id"] {
		t.Fatalf("payment = %v / replay %v", p, again)
	}
	if r := c.do(http.MethodPost, "/payments", map[string]any{"amount": 2_000_000}, "Idempotency-Key", "pay-key-0003"); r.status != 422 ||
		r.code() != "idempotency_key_reused" {
		t.Fatalf("reused key: %d %s", r.status, r.body)
	}
	id := p["id"].(string)

	// The gateway page (dev only), then the browser comes back and verifies.
	redirect := p["redirectUrl"].(string)
	status, hdr, page := kycFollow(t, c, redirect)
	if status != 200 || !strings.Contains(page, "۱۲۵٬۰۰۰ تومان") || !strings.Contains(page, "درگاه پرداخت آزمایشی تکما") ||
		!strings.HasPrefix(hdr.Get("Content-Type"), "text/html") {
		t.Fatalf("gateway page %d: %s", status, page)
	}
	status, hdr, _ = kycFollow(t, c, redirect+"/pay?result=paid")
	if status != http.StatusSeeOther || hdr.Get("Location") != env.app.Cfg.PortalOrigin()+"/wallet/payments/"+id+"/return?status=ok" {
		t.Fatalf("gateway redirect %d → %s", status, hdr.Get("Location"))
	}
	paid := c.must(c.do(http.MethodPost, "/payments/"+id+"/verify", nil), http.StatusOK)
	again = c.must(c.do(http.MethodPost, "/payments/"+id+"/verify", nil), http.StatusOK)
	if paid["status"] != "paid" || paid["refNumber"] == nil || paid["invoiceId"] == nil || paid["redirectUrl"] != nil || again["status"] != "paid" {
		t.Fatalf("verified = %v", paid)
	}
	if w := c.must(c.do(http.MethodGet, "/wallet", nil), http.StatusOK); w["available"] != 1250000.0 {
		t.Fatalf("wallet after payment = %v (credited once)", w)
	}
	ledger := listOf(c.must(c.do(http.MethodGet, "/wallet/ledger", nil), http.StatusOK), "items")
	if len(ledger) != 1 || ledger[0]["kind"] != "topup_online" || ledger[0]["ref"] != "payment:"+id || ledger[0]["account"] != "available" {
		t.Fatalf("ledger = %v", ledger)
	}
	if got := c.must(c.do(http.MethodGet, "/payments/"+id, nil), http.StatusOK); got["status"] != "paid" {
		t.Fatalf("get = %v", got)
	}
	if items := listOf(c.must(c.do(http.MethodGet, "/payments?limit=10", nil), http.StatusOK), "items"); len(items) != 1 || items[0]["id"] != id {
		t.Fatalf("payments = %v", items)
	}
	invID := paid["invoiceId"].(string)
	inv := c.must(c.do(http.MethodGet, "/invoices/"+invID, nil), http.StatusOK)
	buyer := inv["buyer"].(map[string]any)
	if inv["amount"] != 1250000.0 || inv["kind"] != "prepayment" || !strings.Contains(inv["number"].(string), "-") ||
		buyer["nationalId"] != "0065432101" || buyer["name"] == "" || inv["paymentId"] != id {
		t.Fatalf("invoice = %v", inv)
	}
	if items := listOf(c.must(c.do(http.MethodGet, "/invoices", nil), http.StatusOK), "items"); len(items) != 1 {
		t.Fatalf("invoices = %v", items)
	}

	// A canceled payment.
	p2 := c.must(c.do(http.MethodPost, "/payments", map[string]any{"amount": 300_000}, "Idempotency-Key", "pay-key-0004"), http.StatusCreated)
	if s, h, _ := kycFollow(t, c, p2["redirectUrl"].(string)+"/pay?result=canceled"); s != http.StatusSeeOther ||
		!strings.HasSuffix(h.Get("Location"), "status=canceled") {
		t.Fatalf("cancel redirect %d %s", s, h.Get("Location"))
	}
	if got := c.must(c.do(http.MethodPost, "/payments/"+p2["id"].(string)+"/verify", nil), http.StatusOK); got["status"] != "canceled" {
		t.Fatalf("canceled = %v", got)
	}

	// Another account: 404 for every id, nothing in its lists.
	for _, path := range []string{"/payments/" + id, "/invoices/" + invID} {
		if r := lvl0.do(http.MethodGet, path, nil); r.status != 404 {
			t.Fatalf("cross-account GET %s: %d", path, r.status)
		}
	}
	if r := lvl0.do(http.MethodPost, "/payments/"+id+"/verify", nil); r.status != 404 {
		t.Fatalf("cross-account verify: %d", r.status)
	}
	for _, path := range []string{"/payments", "/invoices", "/wallet/ledger", "/topups"} {
		r := lvl0.do(http.MethodGet, path, nil)
		if r.status != http.StatusOK {
			t.Fatalf("other account GET %s: %d %s", path, r.status, r.body)
		}
		mustContainNone(t, path, r.body, []string{id, invID})
	}
}

func TestWalletTopupsAPI(t *testing.T) {
	env := newPortalEnv(t)
	c := env.signup("09121000341", "واریز کارت", "individual")
	other := env.signup("09121000342", "دیگری", "individual")

	if r := c.upload("/topups/receipts", "r.html", "text/html", []byte("<html>"), nil); r.status != 422 || r.code() != "unsupported_file" {
		t.Fatalf("html receipt: %d %s", r.status, r.body)
	}
	f := c.must(c.upload("/topups/receipts", "receipt.jpg", "image/jpeg", kycJPEG, nil), http.StatusCreated)
	if f["contentType"] != "image/jpeg" || f["fileName"] != "receipt.jpg" {
		t.Fatalf("receipt = %v", f)
	}
	paidAt := time.Now().UTC().Add(-3 * time.Hour).Truncate(time.Second).Format(time.RFC3339)
	body := map[string]any{"amount": 2_000_000, "reference": "TRX-445566", "paidAt": paidAt, "receiptFileId": f["id"]}
	if r := other.do(http.MethodPost, "/topups", body, "Idempotency-Key", "topup-key-01"); r.status != 422 {
		t.Fatalf("other account's receipt: %d %s", r.status, r.body)
	}
	tp := c.must(c.do(http.MethodPost, "/topups", body, "Idempotency-Key", "topup-key-01"), http.StatusCreated)
	again := c.must(c.do(http.MethodPost, "/topups", body, "Idempotency-Key", "topup-key-01"), http.StatusCreated)
	if tp["status"] != "pending" || tp["reference"] != "TRX-445566" || tp["paidAt"] != paidAt || again["id"] != tp["id"] {
		t.Fatalf("topup = %v / %v", tp, again)
	}
	f2 := c.must(c.upload("/topups/receipts", "r2.pdf", "application/pdf", []byte("%PDF-1.4\n"), nil), http.StatusCreated)
	dup := map[string]any{"amount": 1_000_000, "reference": "TRX-445566", "paidAt": paidAt, "receiptFileId": f2["id"]}
	if r := c.do(http.MethodPost, "/topups", dup, "Idempotency-Key", "topup-key-02"); r.status != 409 || r.code() != "duplicate_reference" {
		t.Fatalf("duplicate reference: %d %s", r.status, r.body)
	}
	future := map[string]any{"amount": 1_000_000, "reference": "TRX-999", "paidAt": time.Now().UTC().Add(2 * time.Hour).Format(time.RFC3339),
		"receiptFileId": f2["id"]}
	if r := c.do(http.MethodPost, "/topups", future, "Idempotency-Key", "topup-key-03"); r.status != 422 {
		t.Fatalf("future paidAt: %d %s", r.status, r.body)
	}
	items := listOf(c.must(c.do(http.MethodGet, "/topups", nil), http.StatusOK), "items")
	if len(items) != 1 || items[0]["id"] != tp["id"] {
		t.Fatalf("topups = %v", items)
	}
	mustContainNone(t, "other's topups", other.do(http.MethodGet, "/topups", nil).body, []string{tp["id"].(string)})
	// Online payment disabled for level 0; bank transfers are not.
	if r := c.do(http.MethodPost, "/payments", map[string]any{"amount": 1_000_000}, "Idempotency-Key", "pay-key-1001"); r.status != 409 {
		t.Fatalf("level 0 payment: %d %s", r.status, r.body)
	}
}
