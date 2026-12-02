package flowtest

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/messaging"
	"tekmapayamak/internal/messaging/devcore"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/platform/jalali"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/settings"
	"tekmapayamak/internal/tenant"
)

func wantCode(t *testing.T, err error, status int, code string) {
	t.Helper()
	var he *httpx.Error
	if !errors.As(err, &he) || he.Status != status || he.Code != code {
		t.Fatalf("err = %v, want %d %s", err, status, code)
	}
}

func TestIntakeRejections(t *testing.T) {
	h := newHarness(t)
	t.Run("validation", func(t *testing.T) {
		_, err := h.trySend(messaging.SendInput{Recipients: []string{"09121111111"}, Body: strings.Repeat("س", 700)})
		wantCode(t, err, http.StatusUnprocessableEntity, messaging.CodeValidation)
		_, err = h.trySend(messaging.SendInput{Recipients: nil})
		wantCode(t, err, http.StatusUnprocessableEntity, messaging.CodeValidation)
	})
	t.Run("all recipients invalid", func(t *testing.T) {
		_, err := h.trySend(messaging.SendInput{Recipients: []string{"02112345678", "abc"}})
		wantCode(t, err, http.StatusUnprocessableEntity, messaging.CodeInvalidRecipients)
	})
	t.Run("unknown sender line", func(t *testing.T) {
		_, err := h.trySend(messaging.SendInput{Sender: "999", Recipients: []string{"09121111111"}})
		wantCode(t, err, http.StatusUnprocessableEntity, messaging.CodeLineNotAllowed)
	})
	t.Run("another tenant's line", func(t *testing.T) {
		other := h.newTenant(devcore.TenantSpec{Name: "other"})
		h.newLine("50009", lines.ClassService, other.ID, h.acc1.ID)
		_, err := h.trySend(messaging.SendInput{Sender: "50009", Recipients: []string{"09121111111"}})
		wantCode(t, err, http.StatusUnprocessableEntity, messaging.CodeLineNotAllowed)
	})
	t.Run("inactive tenant", func(t *testing.T) {
		tn := h.newTenant(devcore.TenantSpec{Name: "pending", Status: tenant.StatusPendingKYC, KYC: tenant.KYCPending})
		_, err := h.trySend(messaging.SendInput{TenantID: tn.ID, Recipients: []string{"09121111111"}})
		wantCode(t, err, http.StatusForbidden, messaging.CodeTenantInactive)
	})
	t.Run("no route", func(t *testing.T) {
		h.newLine("50010", lines.ClassService, h.tenant.ID)
		_, err := h.trySend(messaging.SendInput{Sender: "50010", Recipients: []string{"09121111111"}})
		wantCode(t, err, http.StatusUnprocessableEntity, messaging.CodeNoRoute)
	})
	t.Run("template checks", func(t *testing.T) {
		tpl := h.template("code {0}")
		_, err := h.trySend(messaging.SendInput{Kind: messaging.KindOTP, Recipients: []string{"09121111111"}, TemplateID: tpl})
		wantCode(t, err, http.StatusUnprocessableEntity, messaging.CodeTemplateParams)
		_, err = h.trySend(messaging.SendInput{Kind: messaging.KindOTP, Recipients: []string{"09121111111"},
			TemplateID: "01a23403-ff66-7b56-b91a-c5c84575c427", Params: []string{"1"}})
		wantCode(t, err, http.StatusUnprocessableEntity, messaging.CodeTemplateNotFound)
	})
	if n := h.count(`SELECT count(*) FROM message_requests`); n != 0 {
		t.Fatalf("rejected sends created %d requests", n)
	}
	if tot := h.totals(h.tenant.ID); tot.Held != 0 || tot.Available != credit {
		t.Fatalf("rejected sends moved money: %+v", tot)
	}
}

func TestInsufficientFundsAndDailyLimit(t *testing.T) {
	h := newHarness(t)
	poor, err := h.core.Tenants.CreateTenant(h.ctx, h.pool, devcore.TenantSpec{Name: "poor", DailyMessageLimit: 3})
	if err != nil {
		t.Fatal(err)
	}
	h.newLine("50020", lines.ClassService, poor.ID, h.acc1.ID)
	_, err = h.trySend(messaging.SendInput{TenantID: poor.ID, Recipients: []string{"09121111111"}})
	wantCode(t, err, http.StatusPaymentRequired, messaging.CodeInsufficientFunds)
	if err := h.core.Ledger.Credit(h.ctx, h.pool, poor.ID, credit); err != nil {
		t.Fatal(err)
	}
	h.send(messaging.SendInput{TenantID: poor.ID, Recipients: []string{"09121111111", "09122222222"}})
	_, err = h.trySend(messaging.SendInput{TenantID: poor.ID, Recipients: []string{"09123333333", "09124444444"}})
	wantCode(t, err, http.StatusTooManyRequests, messaging.CodeDailyLimit)
	// The refused call did not count; one more message still fits.
	h.send(messaging.SendInput{TenantID: poor.ID, Recipients: []string{"09123333333"}})
	// Sandbox traffic never counts against limits nor holds money.
	if _, err := h.sandboxSend(messaging.SendInput{TenantID: poor.ID, Recipients: []string{"09125555555", "09126666666"}}); err != nil {
		t.Fatal(err)
	}
}

func TestIdempotencyKey(t *testing.T) {
	h := newHarness(t)
	// message_requests.api_key_id references api_keys: use a key that exists.
	_, keyID, err := h.core.Tenants.CreateAPIKey(h.ctx, h.pool, h.tenant.ID, true, devcore.AllScopes(), nil)
	if err != nil {
		t.Fatal(err)
	}
	in := messaging.SendInput{APIKeyID: keyID, IdempotencyKey: "k-1", RequestHash: "h1",
		Recipients: []string{"09121111111"}}
	first := h.send(in)
	again := h.send(in)
	if !again.Replayed || again.RequestID != first.RequestID || again.Messages[0].ID != first.Messages[0].ID {
		t.Fatalf("replay = %+v", again)
	}
	in.RequestHash = "h2"
	_, err = h.trySend(in)
	wantCode(t, err, http.StatusUnprocessableEntity, messaging.CodeIdempotencyReused)
	if n := h.count(`SELECT count(*) FROM messages`); n != 1 {
		t.Fatalf("messages = %d", n)
	}
}

func TestBlacklistOptOutAndContent(t *testing.T) {
	h := newHarness(t)
	adv := h.newLine("30001", lines.ClassAdvertising, h.tenant.ID, h.acc1.ID)
	openAllDay(t, h, false)
	if _, err := h.msg.AddBlacklist(h.ctx, h.pool, "09121111111", "complaint", "admin", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := h.msg.AddOptOut(h.ctx, h.pool, h.tenant.ID, "09122222222", "keyword"); err != nil {
		t.Fatal(err)
	}
	res := h.send(messaging.SendInput{Sender: adv.Number, Recipients: []string{"09121111111", "09122222222", "09123333333"}})
	if res.Accepted != 1 || len(res.Rejected) != 2 || res.Rejected[0].Reason != messaging.ReasonBlacklisted ||
		res.Rejected[1].Reason != messaging.ReasonOptedOut {
		t.Fatalf("advertising result = %+v", res)
	}
	// Opt-outs only apply to advertising; the blacklist to all but OTP.
	res = h.send(messaging.SendInput{Recipients: []string{"09121111111", "09122222222"}})
	if res.Accepted != 1 || res.Rejected[0].Reason != messaging.ReasonBlacklisted {
		t.Fatalf("service result = %+v", res)
	}
	tpl := h.template("code {0}")
	res = h.send(messaging.SendInput{Kind: messaging.KindOTP, Recipients: []string{"09121111111"}, TemplateID: tpl, Params: []string{"1"}})
	if res.Accepted != 1 {
		t.Fatalf("otp to a blacklisted number = %+v", res)
	}

	// Content rules.
	if _, err := h.msg.CreateContentRule(h.ctx, h.pool, messaging.ContentRule{Name: "casino", Pattern: "کازینو",
		Match: messaging.MatchKeyword, Action: messaging.ActionBlock, Scope: messaging.ScopeAll, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	_, err := h.trySend(messaging.SendInput{Recipients: []string{"09124444444"}, Body: "بهترین كازينو"}) // Arabic kaf/yeh
	wantCode(t, err, http.StatusUnprocessableEntity, messaging.CodeContentRejected)
	if _, err := h.msg.CreateContentRule(h.ctx, h.pool, messaging.ContentRule{Name: "loan", Pattern: `وام\s*فوری`,
		Match: messaging.MatchRegex, Action: messaging.ActionReview, Scope: messaging.ScopeAll, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	res = h.send(messaging.SendInput{Recipients: []string{"09124444444"}, Body: "وام فوری"})
	if r, _, err := h.msg.GetRequest(h.ctx, "", res.RequestID); err != nil || !r.Flagged {
		t.Fatalf("review rule must flag: %v", err)
	}
	// Links on advertising lines when the setting says so.
	openAllDay(t, h, true)
	_, err = h.trySend(messaging.SendInput{Sender: adv.Number, Recipients: []string{"09124444444"}, Body: "تخفیف در example.ir"})
	wantCode(t, err, http.StatusUnprocessableEntity, messaging.CodeContentRejected)
	h.send(messaging.SendInput{Recipients: []string{"09124444444"}, Body: "رسید: example.ir"}) // service line: fine
}

// openAllDay sets an always-open advertising window.
func openAllDay(t *testing.T, h *harness, blockLinks bool) {
	t.Helper()
	s := settings.Defaults()
	s.AdvertisingWindow = settings.Window{Start: 0, End: settings.MinutesPerDay}
	s.BlockLinksOnAdvertising = blockLinks
	if err := h.core.Settings.Put(h.ctx, h.pool, s); err != nil {
		t.Fatal(err)
	}
}

func TestAdvertisingWindowDefers(t *testing.T) {
	h := newHarness(t)
	adv := h.newLine("30001", lines.ClassAdvertising, h.tenant.ID, h.acc1.ID)
	// A one-hour window starting two hours from now (Tehran).
	lt := h.clk.Now().In(jalali.Tehran())
	start := (lt.Hour()*60 + lt.Minute() + 120) % settings.MinutesPerDay
	s := settings.Defaults()
	s.AdvertisingWindow = settings.Window{Start: start, End: (start + 60) % settings.MinutesPerDay}
	if err := h.core.Settings.Put(h.ctx, h.pool, s); err != nil {
		t.Fatal(err)
	}
	res := h.send(messaging.SendInput{Sender: adv.Number, Recipients: []string{"09121111111"}})
	if res.Status != "deferred" || res.SendAt == nil {
		t.Fatalf("result = %+v", res)
	}
	wantStatus(t, h.statuses(res), providers.StatusDeferred)
	h.drain() // job is scheduled for the window: nothing happens yet
	wantStatus(t, h.statuses(res), providers.StatusDeferred)
	h.clk.Set(res.SendAt.Add(time.Minute))
	h.drain()
	wantStatus(t, h.statuses(res), providers.StatusSubmitted)
}

func TestScheduleAndCancel(t *testing.T) {
	h := newHarness(t)
	at := h.clk.Now().Add(time.Hour)
	res := h.send(messaging.SendInput{Recipients: []string{"09121111111", "09122222222"}, SendAt: &at})
	if res.Status != "scheduled" {
		t.Fatalf("status = %s", res.Status)
	}
	wantStatus(t, h.statuses(res), providers.StatusAccepted, providers.StatusAccepted)
	other := h.newTenant(devcore.TenantSpec{Name: "other"})
	if _, err := h.msg.CancelRequest(h.ctx, other.ID, res.RequestID, ""); !errors.Is(err, messaging.ErrNotFound) {
		t.Fatalf("foreign cancel = %v", err)
	}
	n, err := h.msg.CancelRequest(h.ctx, h.tenant.ID, res.RequestID, "api:k")
	if err != nil || n != 2 {
		t.Fatalf("cancel = %d, %v", n, err)
	}
	wantStatus(t, h.statuses(res), providers.StatusCanceled, providers.StatusCanceled)
	if tot := h.totals(h.tenant.ID); tot.Held != 0 || tot.Available != credit {
		t.Fatalf("totals = %+v", tot)
	}
	_, err = h.msg.CancelRequest(h.ctx, h.tenant.ID, res.RequestID, "")
	wantCode(t, err, http.StatusConflict, messaging.CodeNotCancelable)
	// The scheduled job finds nothing to send.
	h.clk.Advance(2 * time.Hour)
	h.drain()
	if len(h.fake(h.acc1).SubmittedRequests()) != 0 {
		t.Fatal("canceled messages were submitted")
	}
}

func TestSandbox(t *testing.T) {
	h := newHarness(t)
	res, err := h.sandboxSend(messaging.SendInput{Recipients: []string{"09121111111"}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Sandbox || h.message(res.Messages[0].ID).AccountID != "" {
		t.Fatalf("sandbox result = %+v", res)
	}
	// Sandbox prices are 0 (the default price list does price this send).
	if m := h.message(res.Messages[0].ID); res.TotalPrice != 0 || res.Messages[0].Price != 0 || m.Price.Gross() != 0 || m.Cost != 0 {
		t.Fatalf("sandbox priced: total %d, message %d, stored %+v cost %d", res.TotalPrice, res.Messages[0].Price, m.Price, m.Cost)
	}
	h.drain()
	wantStatus(t, h.statuses(res), providers.StatusDelivered)
	if tot := h.totals(h.tenant.ID); tot.Held != 0 || tot.Available != credit || tot.Revenue != 0 {
		t.Fatalf("sandbox moved money: %+v", tot)
	}
	if len(h.fake(h.acc1).SubmittedRequests())+len(h.fake(h.acc2).SubmittedRequests()) != 0 {
		t.Fatal("sandbox called a provider")
	}
	if n := h.count(`SELECT count(*) FROM tenant_daily_usage`); n != 0 {
		t.Fatalf("sandbox counted against limits: %d", n)
	}
}

func TestDLRNotFoundUnknownExpiryAndRefund(t *testing.T) {
	h := newHarness(t)
	refunding, err := h.core.Tenants.CreateTenant(h.ctx, h.pool, devcore.TenantSpec{Name: "refund", RefundUndelivered: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.core.Ledger.Credit(h.ctx, h.pool, refunding.ID, credit); err != nil {
		t.Fatal(err)
	}
	h.newLine("50030", lines.ClassService, refunding.ID, h.acc1.ID)

	res := h.send(messaging.SendInput{Recipients: []string{"09121111111", "09122222222"}})
	resR := h.send(messaging.SendInput{TenantID: refunding.ID, Recipients: []string{"09123333333"}})
	h.drain()
	f := h.fake(h.acc1)
	m0, mR := h.message(res.Messages[0].ID), h.message(resR.Messages[0].ID)
	f.MarkNotFound(m0.BatchRef, m0.MSISDN)
	f.SetStatus(mR.BatchRef, mR.MSISDN, providers.StatusUndelivered)
	for range 3 {
		h.pollDLR(30 * time.Minute)
	}
	if st := h.message(m0.ID).Status; st != providers.StatusUnknown {
		t.Fatalf("not found ×3 = %s", st)
	}
	if st := h.message(mR.ID).Status; st != providers.StatusUndelivered {
		t.Fatalf("undelivered = %s", st)
	}
	if tot := h.totals(refunding.ID); tot.Revenue != 0 || tot.Available != credit {
		t.Fatalf("RefundUndelivered tenant must be refunded: %+v", tot)
	}
	// The default tenant keeps UNKNOWN charged; the silent one expires.
	h.pollDLR(73 * time.Hour)
	if st := h.message(res.Messages[1].ID).Status; st != providers.StatusExpired {
		t.Fatalf("expired = %s", st)
	}
	if tot := h.totals(h.tenant.ID); tot.Revenue != 2000 || tot.Held != 0 {
		t.Fatalf("totals = %+v", tot)
	}
	if n := h.count(`SELECT count(*) FROM dlr_polls`); n != 0 {
		t.Fatalf("polls left = %d", n)
	}
}

func TestSweep(t *testing.T) {
	h := newHarness(t)
	res := h.send(messaging.SendInput{Recipients: []string{"09121111111", "09122222222"}})
	// Simulate a worker that died mid-call, and a lost job.
	if _, err := h.pool.Exec(h.ctx, `UPDATE messages SET status = 'SUBMITTING', status_at = $2 WHERE id = $1`,
		res.Messages[0].ID, h.clk.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.pool.Exec(h.ctx, `UPDATE river_job SET state = 'discarded', finalized_at = now()`); err != nil {
		t.Fatal(err)
	}
	h.clk.Advance(time.Hour)
	if err := h.msg.Sweep(h.ctx); err != nil {
		t.Fatal(err)
	}
	h.drain()
	wantStatus(t, h.statuses(res), providers.StatusAmbiguous, providers.StatusSubmitted)

	// Queued on an account that got disabled: fail over.
	res2 := h.send(messaging.SendInput{Recipients: []string{"09123333333"}})
	if _, err := h.pool.Exec(h.ctx, `UPDATE river_job SET state = 'discarded', finalized_at = now() WHERE state <> 'completed'`); err != nil {
		t.Fatal(err)
	}
	if err := h.core.Accounts.SetStatus(h.ctx, h.pool, h.acc1.ID, "disabled"); err != nil {
		t.Fatal(err)
	}
	h.clk.Advance(time.Hour)
	if err := h.msg.Sweep(h.ctx); err != nil {
		t.Fatal(err)
	}
	h.drain()
	if m := h.message(res2.Messages[0].ID); m.Status != providers.StatusSubmitted || m.AccountID != h.acc2.ID {
		t.Fatalf("failed over = %s on %s", m.Status, m.AccountID)
	}
}
