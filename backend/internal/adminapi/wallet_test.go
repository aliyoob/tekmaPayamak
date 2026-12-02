package adminapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/platform/db"
)

func TestTopupsAndAdjustments(t *testing.T) {
	e := newTestEnv(t)
	root := e.bootstrapAdmin("root@example.com")
	// fin's account is created by root through the API: root issued its
	// temporary password, so fin may never approve root's requests.
	created := root.mustStatus(root.do("POST", "/admins", map[string]any{"name": "Fin", "email": "fin@example.com", "roles": []string{"finance"}}), 201)
	fin := e.loginAndSetPassword(created["admin"].(map[string]any)["id"].(string), "fin@example.com", created["temporaryPassword"].(string))
	fin2 := e.bootstrapAdmin("fin2@example.com", iam.RoleFinance)
	tn := root.mustStatus(root.do("POST", "/tenants", map[string]any{"name": "Wallet Co", "type": "company", "contactMobile": "09121234567"}), 201)
	tid := tn["id"].(string)

	w := root.mustStatus(root.do("GET", "/tenants/"+tid+"/wallet", nil), 200)
	if w["available"].(float64) != 0 || w["held"].(float64) != 0 || w["currency"] != "IRR" {
		t.Fatalf("empty wallet: %v", w)
	}
	if r := root.do("GET", "/tenants/01900000-0000-7000-8000-000000000000/wallet", nil); r.status != 404 {
		t.Fatalf("unknown tenant wallet: %d", r.status)
	}

	rc := fin.mustStatus(fin.upload("/topup-receipts", "receipt.png", pngBytes, nil), 201)
	if rc["contentType"] != "image/png" || rc["sha256"] == "" {
		t.Fatalf("receipt: %v", rc)
	}
	body := map[string]any{"tenantId": tid, "amount": 5_000_000, "method": "bank_transfer", "reference": "TRK-1", "receiptFileId": rc["id"], "note": "march"}
	if r := fin.do("POST", "/topups", body); r.status != 400 || r.code(t) != "invalid_request" {
		t.Fatalf("missing key: %d %s", r.status, r.body)
	}
	if r := fin.do("POST", "/topups", map[string]any{"tenantId": tid, "amount": 100, "method": "pos"}, "Idempotency-Key", "key-00001"); r.status != 422 || r.code(t) != "reference_required" {
		t.Fatalf("no reference: %d %s", r.status, r.body)
	}
	if r := fin.do("POST", "/topups", map[string]any{"tenantId": "01900000-0000-7000-8000-000000000000", "amount": 100, "method": "cash"}, "Idempotency-Key", "key-00002"); r.status != 404 {
		t.Fatalf("unknown tenant: %d %s", r.status, r.body)
	}
	tp := fin.mustStatus(fin.do("POST", "/topups", body, "Idempotency-Key", "key-topup-1"), 201)
	if tp["status"] != "pending" || tp["hasReceipt"] != true || tp["createdBy"] != fin.id || tp["decidedAt"] != nil {
		t.Fatalf("topup: %v", tp)
	}
	again := fin.mustStatus(fin.do("POST", "/topups", body, "Idempotency-Key", "key-topup-1"), 201)
	if again["id"] != tp["id"] || again["createdAt"] != tp["createdAt"] {
		t.Fatalf("idempotent replay: %v vs %v", again, tp)
	}
	changed := map[string]any{"tenantId": tid, "amount": 6_000_000, "method": "bank_transfer", "reference": "TRK-1"}
	if r := fin.do("POST", "/topups", changed, "Idempotency-Key", "key-topup-1"); r.status != 422 || r.code(t) != "idempotency_key_reused" {
		t.Fatalf("reused key: %d %s", r.status, r.body)
	}
	if r := fin.do("POST", "/topups", map[string]any{"tenantId": tid, "amount": 1, "method": "bank_transfer", "reference": "TRK-1"}, "Idempotency-Key", "key-topup-2"); r.status != 409 || r.code(t) != "duplicate_reference" {
		t.Fatalf("dup reference: %d %s", r.status, r.body)
	}
	if r := fin.do("POST", "/topups", map[string]any{"tenantId": tid, "amount": 1, "method": "cash", "receiptFileId": rc["id"]}, "Idempotency-Key", "key-topup-3"); r.status != 422 {
		t.Fatalf("receipt reuse: %d %s", r.status, r.body)
	}
	tpid := tp["id"].(string)

	// Four-eyes.
	if r := fin.do("POST", "/topups/"+tpid+"/decision", map[string]any{"decision": "approve"}); r.status != 409 || r.code(t) != "four_eyes_violation" {
		t.Fatalf("self approve: %d %s", r.status, r.body)
	}
	rootTopup := root.mustStatus(root.do("POST", "/topups", map[string]any{"tenantId": tid, "amount": 1000, "method": "cash"}, "Idempotency-Key", "root-topup-1"), 201)
	if r := fin.do("POST", "/topups/"+rootTopup["id"].(string)+"/decision", map[string]any{"decision": "reject", "note": "not mine"}); r.status != 409 || r.code(t) != "four_eyes_violation" {
		t.Fatalf("issuer exclusion: %d %s", r.status, r.body)
	}
	// root created fin's account (it held fin's temporary password), so it
	// may not decide fin's requests either.
	if r := root.do("POST", "/topups/"+tpid+"/decision", map[string]any{"decision": "approve"}); r.status != 409 || r.code(t) != "four_eyes_violation" {
		t.Fatalf("creator approves the created admin's request: %d %s", r.status, r.body)
	}
	if r := fin2.do("POST", "/topups/"+tpid+"/decision", map[string]any{"decision": "reject"}); r.status != 422 || r.code(t) != "note_required" {
		t.Fatalf("reject without note: %d %s", r.status, r.body)
	}
	dec := fin2.mustStatus(fin2.do("POST", "/topups/"+tpid+"/decision", map[string]any{"decision": "approve", "note": "checked"}), 200)
	if dec["status"] != "approved" || dec["decidedBy"] != fin2.id || dec["ledgerTransactionId"] == nil {
		t.Fatalf("approved: %v", dec)
	}
	if r := fin2.do("POST", "/topups/"+tpid+"/decision", map[string]any{"decision": "approve"}); r.status != 409 || r.code(t) != "already_decided" {
		t.Fatalf("decide twice: %d %s", r.status, r.body)
	}
	fin2.mustStatus(fin2.do("POST", "/topups/"+rootTopup["id"].(string)+"/decision", map[string]any{"decision": "reject", "note": "duplicate entry"}), 200)

	w = root.mustStatus(root.do("GET", "/tenants/"+tid+"/wallet", nil), 200)
	if w["available"].(float64) != 5_000_000 {
		t.Fatalf("wallet after top-up: %v", w)
	}
	got := root.mustStatus(root.do("GET", "/topups/"+tpid, nil), 200)
	if got["status"] != "approved" {
		t.Fatalf("get topup: %v", got)
	}
	dl := root.do("GET", "/topups/"+tpid+"/receipt", nil)
	if dl.status != 200 || dl.header.Get("Content-Type") != "image/png" || !bytes.Equal(dl.body, pngBytes) {
		t.Fatalf("receipt download: %d %v", dl.status, dl.header)
	}
	if r := root.do("GET", "/topups/"+rootTopup["id"].(string)+"/receipt", nil); r.status != 404 {
		t.Fatalf("no receipt: %d", r.status)
	}
	pending := root.mustStatus(root.do("GET", "/topups?status=pending&tenantId="+tid, nil), 200)
	if len(pending["items"].([]any)) != 0 {
		t.Fatalf("pending queue: %v", pending)
	}
	all := root.mustStatus(root.do("GET", "/topups?limit=1", nil), 200)
	if len(all["items"].([]any)) != 1 || all["nextCursor"] == nil {
		t.Fatalf("topups page: %v", all)
	}

	// Adjustments.
	if r := fin.do("POST", "/adjustments", map[string]any{"tenantId": tid, "amount": 0, "reason": "nothing"}, "Idempotency-Key", "adj-00000"); r.status != 422 || r.code(t) != "invalid_amount" {
		t.Fatalf("zero: %d %s", r.status, r.body)
	}
	if r := fin.do("POST", "/adjustments", map[string]any{"tenantId": tid, "amount": 10, "reason": "abc"}, "Idempotency-Key", "adj-00001"); r.status != 422 {
		t.Fatalf("short reason: %d %s", r.status, r.body)
	}
	debit := fin.mustStatus(fin.do("POST", "/adjustments", map[string]any{"tenantId": tid, "amount": -9_000_000, "reason": "chargeback from bank"}, "Idempotency-Key", "adj-debit-1"), 201)
	if r := fin2.do("POST", "/adjustments/"+debit["id"].(string)+"/decision", map[string]any{"decision": "approve"}); r.status != 422 || r.code(t) != "insufficient_funds" {
		t.Fatalf("overdraw: %d %s", r.status, r.body)
	}
	still := root.mustStatus(root.do("GET", "/adjustments/"+debit["id"].(string), nil), 200)
	if still["status"] != "pending" {
		t.Fatalf("debit not pending: %v", still)
	}
	fin2.mustStatus(fin2.do("POST", "/adjustments/"+debit["id"].(string)+"/decision", map[string]any{"decision": "reject", "note": "wrong amount"}), 200)
	small := fin.mustStatus(fin.do("POST", "/adjustments", map[string]any{"tenantId": tid, "amount": -1_000_000, "reason": "chargeback from bank"}, "Idempotency-Key", "adj-debit-2"), 201)
	if r := fin.do("POST", "/adjustments/"+small["id"].(string)+"/decision", map[string]any{"decision": "approve"}); r.status != 409 || r.code(t) != "four_eyes_violation" {
		t.Fatalf("self approve adj: %d %s", r.status, r.body)
	}
	fin2.mustStatus(fin2.do("POST", "/adjustments/"+small["id"].(string)+"/decision", map[string]any{"decision": "approve"}), 200)
	credit := fin.mustStatus(fin.do("POST", "/adjustments", map[string]any{"tenantId": tid, "amount": 250_000, "reason": "goodwill credit"}, "Idempotency-Key", "adj-credit-1"), 201)
	replay := fin.mustStatus(fin.do("POST", "/adjustments", map[string]any{"tenantId": tid, "amount": 250_000, "reason": "goodwill credit"}, "Idempotency-Key", "adj-credit-1"), 201)
	if replay["id"] != credit["id"] {
		t.Fatal("adjustment replay created a new request")
	}
	fin2.mustStatus(fin2.do("POST", "/adjustments/"+credit["id"].(string)+"/decision", map[string]any{"decision": "approve"}), 200)
	w = root.mustStatus(root.do("GET", "/tenants/"+tid+"/wallet", nil), 200)
	if w["available"].(float64) != 4_250_000 {
		t.Fatalf("wallet after adjustments: %v", w)
	}
	adjs := root.mustStatus(root.do("GET", "/adjustments?tenantId="+tid+"&status=approved", nil), 200)
	if len(adjs["items"].([]any)) != 2 {
		t.Fatalf("adjustments: %v", adjs)
	}

	// A hold from messaging shows up in the wallet views.
	ctx := context.Background()
	if err := db.WithTx(ctx, e.app.DB, func(tx pgx.Tx) error {
		_, err := e.srv.core.ledger.Hold(ctx, tx, billing.HoldRequest{TenantID: tid, Amount: 250_000, Ref: "message_request:1", ExpiresAt: e.clock.Now().Add(time.Hour)})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	holds := root.mustStatus(root.do("GET", "/tenants/"+tid+"/holds?status=open", nil), 200)
	h := holds["items"].([]any)[0].(map[string]any)
	if h["amount"].(float64) != 250_000 || h["remaining"].(float64) != 250_000 || h["status"] != "open" || h["expiresAt"] == nil {
		t.Fatalf("holds: %v", holds)
	}
	entries := root.mustStatus(root.do("GET", "/tenants/"+tid+"/ledger-entries?limit=3", nil), 200)
	items := entries["items"].([]any)
	if len(items) != 3 || entries["nextCursor"] == nil {
		t.Fatalf("entries: %v", entries)
	}
	kinds := map[string]bool{}
	for {
		for _, it := range items {
			kinds[it.(map[string]any)["kind"].(string)] = true
		}
		if entries["nextCursor"] == nil {
			break
		}
		entries = root.mustStatus(root.do("GET", "/tenants/"+tid+"/ledger-entries?limit=3&cursor="+pathEsc(entries["nextCursor"].(string)), nil), 200)
		items = entries["items"].([]any)
	}
	for _, k := range []string{"topup", "adjustment", "hold"} {
		if !kinds[k] {
			t.Errorf("ledger entries lack kind %s: %v", k, kinds)
		}
	}
	// Read-only admins see wallets but cannot move money.
	ro := e.bootstrapAdmin("ro@example.com", iam.RoleReadOnly)
	ro.mustStatus(ro.do("GET", "/tenants/"+tid+"/wallet", nil), 200)
	if r := ro.do("POST", "/adjustments", map[string]any{"tenantId": tid, "amount": 5, "reason": "sneaky credit"}, "Idempotency-Key", "ro-adj-01"); r.status != 403 {
		t.Fatalf("read-only adjust: %d", r.status)
	}
}

func TestPriceListsAPI(t *testing.T) {
	e := newTestEnv(t)
	root := e.bootstrapAdmin("root@example.com")
	items := []map[string]any{
		{"channel": "sms", "operator": "any", "encoding": "any", "lineClass": "any", "unitNet": 200},
		{"channel": "otp", "operator": "mci", "encoding": "any", "lineClass": "otp", "unitNet": 250},
	}
	if r := root.do("POST", "/price-lists", map[string]any{"name": "Base", "items": append(items, items[0])}); r.status != 422 || r.code(t) != "duplicate_price_item" {
		t.Fatalf("dup item: %d %s", r.status, r.body)
	}
	if r := root.do("POST", "/price-lists", map[string]any{"name": "Base", "items": items, "effectiveFrom": "2020-01-01T00:00:00Z"}); r.status != 422 || r.code(t) != "effective_from_in_past" {
		t.Fatalf("past: %d %s", r.status, r.body)
	}
	if r := root.do("POST", "/price-lists", map[string]any{"name": "Base", "items": []map[string]any{{"channel": "fax", "operator": "any", "encoding": "any", "lineClass": "any", "unitNet": 1}}}); r.status != 422 {
		t.Fatalf("bad channel: %d", r.status)
	}
	base := root.mustStatus(root.do("POST", "/price-lists", map[string]any{"name": "Base", "items": items}), 201)
	if base["isDefault"] != true || base["effective"].(map[string]any)["version"].(float64) != 1 {
		t.Fatalf("base: %v", base)
	}
	vip := root.mustStatus(root.do("POST", "/price-lists", map[string]any{"name": "VIP", "items": items, "effectiveFrom": e.clock.Now().Add(time.Hour).Format(time.RFC3339)}), 201)
	if vip["isDefault"] != false || vip["effective"] != nil || vip["next"] == nil {
		t.Fatalf("vip: %v", vip)
	}
	if r := root.do("POST", "/price-lists", map[string]any{"name": "VIP", "items": items}); r.status != 409 {
		t.Fatalf("dup name: %d", r.status)
	}
	list := root.mustStatus(root.do("GET", "/price-lists", nil), 200)
	first := list["items"].([]any)[0].(map[string]any)
	second := list["items"].([]any)[1].(map[string]any)
	if first["name"] != "Base" || first["effectiveVersion"].(float64) != 1 || second["effectiveVersion"] != nil || second["nextEffectiveFrom"] == nil {
		t.Fatalf("list: %v", list)
	}
	p1 := root.mustStatus(root.do("GET", "/price-lists?limit=1&q=", nil), 200)
	p2 := root.mustStatus(root.do("GET", "/price-lists?limit=1&cursor="+pathEsc(p1["nextCursor"].(string)), nil), 200)
	if p2["items"].([]any)[0].(map[string]any)["name"] != "VIP" || p2["nextCursor"] != nil {
		t.Fatalf("paging: %v", p2)
	}
	atLater := root.mustStatus(root.do("GET", "/price-lists/"+vip["id"].(string)+"?at="+pathEsc(e.clock.Now().Add(2*time.Hour).Format(time.RFC3339)), nil), 200)
	if atLater["effective"] == nil || atLater["next"] != nil {
		t.Fatalf("at: %v", atLater)
	}
	if r := root.do("PATCH", "/price-lists/"+base["id"].(string), map[string]any{"isDefault": false}); r.status != 409 || r.code(t) != "default_required" {
		t.Fatalf("undefault: %d %s", r.status, r.body)
	}
	upd := root.mustStatus(root.do("PATCH", "/price-lists/"+vip["id"].(string), map[string]any{"isDefault": true, "name": "VIP Gold"}), 200)
	if upd["isDefault"] != true || upd["name"] != "VIP Gold" {
		t.Fatalf("update: %v", upd)
	}
	v2 := root.mustStatus(root.do("POST", "/price-lists/"+base["id"].(string)+"/versions", map[string]any{"items": items[:1], "note": "simpler"}), 201)
	if v2["version"].(float64) != 2 || v2["createdBy"] != root.id {
		t.Fatalf("v2: %v", v2)
	}
	vers := root.mustStatus(root.do("GET", "/price-lists/"+base["id"].(string)+"/versions?limit=1", nil), 200)
	if vers["items"].([]any)[0].(map[string]any)["version"].(float64) != 2 || vers["nextCursor"] == nil {
		t.Fatalf("versions: %v", vers)
	}
	vers2 := root.mustStatus(root.do("GET", "/price-lists/"+base["id"].(string)+"/versions?cursor="+pathEsc(vers["nextCursor"].(string)), nil), 200)
	if len(vers2["items"].([]any)) != 1 {
		t.Fatalf("versions page 2: %v", vers2)
	}
	if r := root.do("GET", "/price-lists/01900000-0000-7000-8000-000000000000", nil); r.status != 404 {
		t.Fatalf("unknown list: %d", r.status)
	}

	// Tenants may reference price lists.
	if r := root.do("POST", "/tenants", map[string]any{"name": "Tx", "type": "company", "contactMobile": "09121234567", "priceListId": "01900000-0000-7000-8000-000000000000"}); r.status != 422 {
		t.Fatalf("unknown price list on tenant: %d", r.status)
	}
	tn := root.mustStatus(root.do("POST", "/tenants", map[string]any{"name": "Tx", "type": "company", "contactMobile": "09121234567", "priceListId": base["id"]}), 201)
	if tn["priceListId"] != base["id"] {
		t.Fatalf("tenant price list: %v", tn)
	}
	cleared := root.mustStatus(root.do("PATCH", "/tenants/"+tn["id"].(string), map[string]any{"priceListId": nil}), 200)
	if cleared["priceListId"] != nil {
		t.Fatalf("cleared: %v", cleared)
	}

	// Tax rates.
	tr := root.mustStatus(root.do("POST", "/tax-rates", map[string]any{"vatBasisPoints": 1000, "levyPerPart": 40, "note": "budget law 1405"}), 201)
	if tr["current"] != true || tr["vatBasisPoints"].(float64) != 1000 {
		t.Fatalf("tax: %v", tr)
	}
	root.mustStatus(root.do("POST", "/tax-rates", map[string]any{"vatBasisPoints": 1200, "levyPerPart": 50, "effectiveFrom": e.clock.Now().Add(48 * time.Hour).Format(time.RFC3339)}), 201)
	if r := root.do("POST", "/tax-rates", map[string]any{"vatBasisPoints": 20000, "levyPerPart": 0}); r.status != 422 {
		t.Fatalf("vat > 100%%: %d", r.status)
	}
	rates := root.mustStatus(root.do("GET", "/tax-rates?limit=1", nil), 200)
	if r0 := rates["items"].([]any)[0].(map[string]any); r0["vatBasisPoints"].(float64) != 1200 || r0["current"] != false || rates["nextCursor"] == nil {
		t.Fatalf("rates: %v", rates)
	}
	rates2 := root.mustStatus(root.do("GET", "/tax-rates?cursor="+pathEsc(rates["nextCursor"].(string)), nil), 200)
	if r1 := rates2["items"].([]any)[0].(map[string]any); r1["current"] != true {
		t.Fatalf("rates page 2: %v", rates2)
	}

	// Provider cost versions.
	fk := root.mustStatus(root.do("POST", "/provider-accounts", map[string]any{"name": "Fake", "config": map[string]any{"kind": "fake"}}), 201)
	costItems := []map[string]any{{"channel": "sms", "operator": "any", "encoding": "any", "lineClass": "any", "unitCost": 120}}
	cv := root.mustStatus(root.do("POST", "/provider-accounts/"+fk["id"].(string)+"/cost-versions", map[string]any{"items": costItems}), 201)
	if cv["version"].(float64) != 1 || cv["items"].([]any)[0].(map[string]any)["unitCost"].(float64) != 120 {
		t.Fatalf("cost: %v", cv)
	}
	root.mustStatus(root.do("POST", "/provider-accounts/"+fk["id"].(string)+"/cost-versions", map[string]any{"items": costItems, "note": "v2"}), 201)
	cvs := root.mustStatus(root.do("GET", "/provider-accounts/"+fk["id"].(string)+"/cost-versions", nil), 200)
	if len(cvs["items"].([]any)) != 2 {
		t.Fatalf("costs: %v", cvs)
	}
	if r := root.do("GET", "/provider-accounts/01900000-0000-7000-8000-000000000000/cost-versions", nil); r.status != 404 {
		t.Fatalf("unknown account costs: %d", r.status)
	}
	// The Pricer sees all of it. Without an override the default list
	// (VIP Gold) applies, which has no version in effect yet.
	pricer := e.srv.core.pricing
	qr := billing.QuoteRequest{TenantID: tn["id"].(string), Channel: billing.ChannelSMS, Parts: 2}
	if _, err := pricer.Quote(context.Background(), e.app.DB, qr); !errors.Is(err, billing.ErrNoPrice) {
		t.Fatalf("default list not yet effective: %v", err)
	}
	root.mustStatus(root.do("PATCH", "/tenants/"+tn["id"].(string), map[string]any{"priceListId": base["id"]}), 200)
	q, err := pricer.Quote(context.Background(), e.app.DB, qr)
	if err != nil || q.Charge.Net != 400 || q.Charge.VAT != 40 || q.Charge.Levy != 80 || q.Cost != 240 || q.PriceListID != base["id"] {
		t.Fatalf("quote: %+v %v", q, err)
	}
}

// TestFourEyesIndependence: an admin who issued (created or reset) another
// admin's credentials held its temporary password and could control that
// account, so the two may never form the four eyes — in either direction,
// through a common issuer, or through a chain of issuers.
func TestFourEyesIndependence(t *testing.T) {
	e := newTestEnv(t)
	root := e.bootstrapAdmin("root@example.com")
	create := func(by *adminUser, email string, role iam.Role) *adminUser {
		t.Helper()
		c := by.mustStatus(by.do("POST", "/admins", map[string]any{"name": email, "email": email, "roles": []string{string(role)}}), 201)
		return e.loginAndSetPassword(c["admin"].(map[string]any)["id"].(string), email, c["temporaryPassword"].(string))
	}
	puppetA := create(root, "puppet-a@example.com", iam.RoleSuperAdmin)
	puppetB := create(root, "puppet-b@example.com", iam.RoleFinance)
	grandchild := create(puppetA, "grandchild@example.com", iam.RoleFinance)
	independent := e.bootstrapAdmin("independent@example.com", iam.RoleFinance)
	tn := root.mustStatus(root.do("POST", "/tenants", map[string]any{"name": "Four Eyes Co", "type": "company", "contactMobile": "09121234567"}), 201)
	tid := tn["id"].(string)

	n := 0
	topup := func(by *adminUser) string {
		t.Helper()
		n++
		tp := by.mustStatus(by.do("POST", "/topups", map[string]any{"tenantId": tid, "amount": 9_000_000, "method": "cash"},
			"Idempotency-Key", fmt.Sprintf("four-eyes-%d", n)), 201)
		return tp["id"].(string)
	}
	refused := func(by *adminUser, id, what string) {
		t.Helper()
		r := by.do("POST", "/topups/"+id+"/decision", map[string]any{"decision": "approve"})
		if r.status != 409 || r.code(t) != "four_eyes_violation" {
			t.Fatalf("%s: %d %s", what, r.status, r.body)
		}
	}
	// The puppet requests, its creator approves.
	byPuppet := topup(puppetA)
	refused(root, byPuppet, "creator approves")
	// Two puppets of one creator.
	refused(puppetB, byPuppet, "sibling approves")
	// A chain: root → puppetA → grandchild.
	byRoot := topup(root)
	refused(puppetA, byRoot, "created admin approves its creator")
	refused(grandchild, byRoot, "grandchild approves")
	refused(grandchild, byPuppet, "child approves its creator")
	// Adjustments follow the same rule.
	adj := puppetB.mustStatus(puppetB.do("POST", "/adjustments", map[string]any{"tenantId": tid, "amount": 1_000_000, "reason": "goodwill credit"},
		"Idempotency-Key", "four-eyes-adj"), 201)
	if r := root.do("POST", "/adjustments/"+adj["id"].(string)+"/decision", map[string]any{"decision": "approve"}); r.status != 409 || r.code(t) != "four_eyes_violation" {
		t.Fatalf("creator approves adjustment: %d %s", r.status, r.body)
	}
	if w := root.mustStatus(root.do("GET", "/tenants/"+tid+"/wallet", nil), 200); w["available"].(float64) != 0 {
		t.Fatalf("wallet credited without independent approval: %v", w)
	}
	// An admin provisioned independently (CLI, no issuer) may decide.
	independent.mustStatus(independent.do("POST", "/topups/"+byPuppet+"/decision", map[string]any{"decision": "approve"}), 200)
	independent.mustStatus(independent.do("POST", "/adjustments/"+adj["id"].(string)+"/decision", map[string]any{"decision": "approve"}), 200)

	// A password reset links the two admins as well, in both directions.
	reset := root.mustStatus(root.do("POST", "/admins/"+independent.id+"/reset-password", nil), 200)
	temp := reset["temporaryPassword"].(string)
	again := e.newClient()
	again.login(independent.email, temp, independent.totp) // TOTP stays enrolled
	again.mustStatus(again.do("POST", "/auth/password", map[string]any{"currentPassword": temp, "newPassword": "An0ther-str0ng-pass"}), 204)
	independent = &adminUser{client: again, id: independent.id, email: independent.email, password: "An0ther-str0ng-pass", totp: independent.totp}
	byIndependent := topup(independent)
	refused(root, byIndependent, "resetter approves")
	refused(independent, byRoot, "reset admin approves the resetter")
	refused(puppetB, byIndependent, "admin reset by a common issuer approves")
}
