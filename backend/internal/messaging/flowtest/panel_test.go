package flowtest

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/messaging"
	"tekmapayamak/internal/messaging/devcore"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/routing"
	"tekmapayamak/internal/tenant"
)

// mobiles returns n distinct valid mobiles starting at 0912 + start.
func mobiles(start, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("0912%07d", start+i)
	}
	return out
}

func TestQuoteMatchesPanelSend(t *testing.T) {
	h := newHarness(t)
	if _, err := h.msg.AddBlacklist(h.ctx, h.pool, "09121111111", "complaint", "admin", ""); err != nil {
		t.Fatal(err)
	}
	body := strings.Repeat("سلام ", 20) // 100 runes: 2 UCS-2 parts
	recipients := []string{"09121111111", "09122222222", "+989122222222", "02112345678", "+14155550100", "abc",
		"09123333333", "09353333333"}
	in := messaging.SendInput{TenantID: h.tenant.ID, Live: true, Source: messaging.SourcePanel, Kind: messaging.KindSMS,
		Recipients: recipients, Body: body}
	q, err := h.msg.Quote(h.ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if n := h.count(`SELECT count(*) FROM message_requests`); n != 0 {
		t.Fatalf("quote wrote %d requests", n)
	}
	if q.Recipients != 3 || q.IssuesTotal != 5 || q.Parts != 6 || q.PartsPerMessage != 2 || q.Characters != 100 ||
		q.Sender != h.line.Number || q.LineClass != lines.ClassService || !q.Sufficient || q.Balance != credit {
		t.Fatalf("quote = %+v", q)
	}
	var reasons []string
	for _, is := range q.Issues {
		reasons = append(reasons, fmt.Sprintf("%d:%s", is.Index, is.Reason))
	}
	want := []string{"0:blacklisted", "2:duplicate", "3:landline", "4:foreign", "5:invalid"}
	if !slices.Equal(reasons, want) {
		t.Fatalf("issues = %v, want %v", reasons, want)
	}
	// devcore: 1000 net/part, 10% VAT, 40 levy/part.
	if q.Charge.Net != 6000 || q.Charge.VAT != 600 || q.Charge.Levy != 240 || q.Total() != 6840 {
		t.Fatalf("charge = %+v", q.Charge)
	}

	res, err := h.msg.SendPanel(h.ctx, messaging.PanelSend{TenantID: h.tenant.ID, UserID: "u1", Live: true,
		Kind: messaging.KindSMS, Recipients: recipients, Body: body})
	if err != nil {
		t.Fatal(err)
	}
	if res.TotalPrice != q.Total() || res.Accepted != q.Recipients || res.Rejected != q.IssuesTotal ||
		res.TotalParts != q.Parts || len(res.RequestIDs) != 1 {
		t.Fatalf("send = %+v, quote total %d", res, q.Total())
	}
	if tot := h.totals(h.tenant.ID); tot.Held != q.Total() {
		t.Fatalf("held = %d, want %d", tot.Held, q.Total())
	}
	r, _, err := h.msg.GetRequest(h.ctx, h.tenant.ID, res.RequestIDs[0])
	if err != nil || r.Source != messaging.SourcePanel || r.APIKeyID != "" || r.RejectedTotal != 5 {
		t.Fatalf("request = %+v, %v", r, err)
	}

	// Sandbox: free, sufficient, warned.
	in.Live = false
	q, err = h.msg.Quote(h.ctx, in)
	if err != nil || q.Total() != 0 || !q.Sufficient || !slices.Contains(q.Warnings, messaging.WarnSandbox) {
		t.Fatalf("sandbox quote = %+v, %v", q, err)
	}
}

func TestQuoteWarnings(t *testing.T) {
	h := newHarness(t)
	adv := h.newLine("30001", lines.ClassAdvertising, h.tenant.ID, h.acc1.ID)
	openAllDay(t, h, false)
	base := messaging.SendInput{TenantID: h.tenant.ID, Live: true, Source: messaging.SourcePanel, Kind: messaging.KindSMS,
		Sender: adv.Number, Recipients: []string{"09121234567"}}

	in := base
	in.Body = "تخفیف ویژه در example.ir"
	at := h.clk.Now().Add(2 * time.Hour)
	in.SendAt = &at
	q, err := h.msg.Quote(h.ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{messaging.WarnOptOutMissing, messaging.WarnLinks, messaging.WarnScheduled} {
		if !slices.Contains(q.Warnings, w) {
			t.Errorf("warnings %v lack %s", q.Warnings, w)
		}
	}
	in = base
	in.Body = "تخفیف ویژه\nلغو ۱۱"
	if q, err = h.msg.Quote(h.ctx, in); err != nil || len(q.Warnings) != 0 {
		t.Fatalf("warnings = %v, %v", q.Warnings, err)
	}

	// A wallet that covers the send once but not twice.
	poor := h.newTenant(devcore.TenantSpec{Name: "poor"})
	if err := db.WithTx(h.ctx, h.pool, func(tx pgx.Tx) error {
		_, err := h.core.Ledger.Hold(h.ctx, tx, billing.HoldRequest{TenantID: poor.ID, Amount: credit - 1500, Ref: "test:drain"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	l := h.newLine("50002", lines.ClassService, poor.ID, h.acc1.ID)
	in = messaging.SendInput{TenantID: poor.ID, Live: true, Source: messaging.SourcePanel, Kind: messaging.KindSMS,
		Sender: l.Number, Recipients: []string{"09121234567"}, Body: "hi"}
	q, err = h.msg.Quote(h.ctx, in)
	if err != nil || q.Total() != 1140 || !q.Sufficient || !slices.Contains(q.Warnings, messaging.WarnLowBalance) {
		t.Fatalf("low balance quote = %+v, %v", q, err)
	}
	in.Recipients = []string{"09121234567", "09121234568"}
	if q, err = h.msg.Quote(h.ctx, in); err != nil || q.Sufficient {
		t.Fatalf("insufficient quote = %+v, %v", q, err)
	}
}

func TestPanelSendSplitsLargeSends(t *testing.T) {
	h := newHarness(t)
	recipients := mobiles(0, messaging.MaxRecipients+3)
	// A number of the first part repeated in the second is skipped.
	recipients = append(recipients, recipients[10])
	ps := messaging.PanelSend{TenantID: h.tenant.ID, UserID: "user-1", Live: true, Kind: messaging.KindSMS,
		Recipients: recipients, Body: "hi", IdempotencyKey: "key-12345678", RequestHash: "h1"}
	res, err := h.msg.SendPanel(h.ctx, ps)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.RequestIDs) != 2 || res.Accepted != messaging.MaxRecipients+3 || res.Rejected != 1 || res.Replayed {
		t.Fatalf("result = %+v", res)
	}
	if n := h.count(`SELECT count(*) FROM messages`); n != messaging.MaxRecipients+3 {
		t.Fatalf("messages = %d", n)
	}
	if tot := h.totals(h.tenant.ID); tot.Held != res.TotalPrice || res.TotalPrice != money.Rial(1140*(messaging.MaxRecipients+3)) {
		t.Fatalf("held %d, total %d", tot.Held, res.TotalPrice)
	}

	// Replay by the same user: the same requests, nothing new.
	again, err := h.msg.SendPanel(h.ctx, ps)
	if err != nil || !again.Replayed || !slices.Equal(again.RequestIDs, res.RequestIDs) || again.Accepted != res.Accepted ||
		again.Rejected != res.Rejected || again.TotalPrice != res.TotalPrice {
		t.Fatalf("replay = %+v, %v", again, err)
	}
	// Another user's key is independent; a changed body with the same key
	// is refused.
	other := ps
	other.UserID, other.Recipients = "user-2", mobiles(20000, 2)
	if res2, err := h.msg.SendPanel(h.ctx, other); err != nil || res2.Replayed || len(res2.RequestIDs) != 1 {
		t.Fatalf("other user = %+v, %v", res2, err)
	}
	changed := ps
	changed.RequestHash = "h2"
	_, err = h.msg.SendPanel(h.ctx, changed)
	wantCode(t, err, http.StatusUnprocessableEntity, messaging.CodeIdempotencyReused)

	// All or nothing: a send larger than the wallet holds nothing.
	poor := h.newTenant(devcore.TenantSpec{Name: "poor"})
	h.newLine("50009", lines.ClassService, poor.ID, h.acc1.ID)
	big := messaging.PanelSend{TenantID: poor.ID, UserID: "u", Live: true, Kind: messaging.KindSMS,
		Recipients: mobiles(30000, 9000), Body: "hi"} // 9000 × 1140 > credit
	_, err = h.msg.SendPanel(h.ctx, big)
	wantCode(t, err, http.StatusPaymentRequired, messaging.CodeInsufficientFunds)
	if n := h.count(`SELECT count(*) FROM message_requests WHERE tenant_id = $1`, poor.ID); n != 0 {
		t.Fatalf("partial send left %d requests", n)
	}

	// P2P parts of MaxP2PMessages bodies.
	items := make([]messaging.P2PItem, messaging.MaxP2PMessages+1)
	for i, m := range mobiles(40000, len(items)) {
		items[i] = messaging.P2PItem{Recipient: m, Body: fmt.Sprintf("hi %d", i)}
	}
	p2p, err := h.msg.SendPanel(h.ctx, messaging.PanelSend{TenantID: h.tenant.ID, UserID: "u", Live: false,
		Kind: messaging.KindP2P, P2P: items})
	if err != nil || len(p2p.RequestIDs) != 2 || p2p.Accepted != len(items) || !p2p.Sandbox || p2p.TotalPrice != 0 {
		t.Fatalf("p2p = %+v, %v", p2p, err)
	}
}

func TestPanelSendRefusals(t *testing.T) {
	h := newHarness(t)
	// Every recipient refused → invalid_recipients, like Send.
	_, err := h.msg.SendPanel(h.ctx, messaging.PanelSend{TenantID: h.tenant.ID, UserID: "u", Live: true,
		Kind: messaging.KindSMS, Recipients: []string{"abc", "02112345678"}, Body: "hi"})
	wantCode(t, err, http.StatusUnprocessableEntity, messaging.CodeInvalidRecipients)

	// A pending account (KYC level 0) may simulate panel sends but not send
	// live; the Public API keeps refusing its sandbox keys.
	pending := h.newTenant(devcore.TenantSpec{Name: "new", Status: tenant.StatusPendingKYC, KYC: tenant.KYCNotSubmitted})
	h.newLine("50003", lines.ClassService, pending.ID, h.acc1.ID)
	ps := messaging.PanelSend{TenantID: pending.ID, UserID: "u", Kind: messaging.KindSMS,
		Recipients: []string{"09121234567"}, Body: "hi"}
	if res, err := h.msg.SendPanel(h.ctx, ps); err != nil || !res.Sandbox || res.Accepted != 1 {
		t.Fatalf("panel sandbox of a pending account = %+v, %v", res, err)
	}
	ps.Live = true
	_, err = h.msg.SendPanel(h.ctx, ps)
	wantCode(t, err, http.StatusForbidden, messaging.CodeTenantInactive)
	_, err = h.sandboxSend(messaging.SendInput{TenantID: pending.ID, Recipients: []string{"09121234567"}})
	wantCode(t, err, http.StatusForbidden, messaging.CodeTenantInactive)
}

// levelTenants reports a fixed KYC level for every tenant.
type levelTenants struct {
	tenant.Directory
	level int
}

func (l levelTenants) Get(ctx context.Context, q db.Querier, id string) (tenant.Tenant, error) {
	t, err := l.Directory.Get(ctx, q, id)
	t.KYCLevel = l.level
	return t, err
}

func TestKYCLevelGateOnAdvertisingLines(t *testing.T) {
	h := newHarness(t)
	adv := h.newLine("30001", lines.ClassAdvertising, h.tenant.ID, h.acc1.ID)
	openAllDay(t, h, false)
	level1 := messaging.New(messaging.Deps{DB: h.pool, Jobs: h.jobs, Clock: h.clk,
		Ledger: h.core.Ledger, Pricer: h.core.Pricer, Tenants: levelTenants{h.core.Tenants, 1}, Lines: h.core.Lines,
		Templates: h.core.Templates, Accounts: h.core.Accounts, Settings: h.core.Settings,
		Planner:  &routing.Planner{Accounts: h.core.Accounts, Templates: h.core.Templates, Circuits: h.circuits},
		Circuits: h.circuits, Providers: h.mgr, Placement: h.reg.Placement, Webhooks: h.hooks})
	in := messaging.SendInput{TenantID: h.tenant.ID, Live: true, Source: messaging.SourceAPI, Kind: messaging.KindSMS,
		Sender: adv.Number, Recipients: []string{"09121234567"}, Body: "تخفیف\nلغو۱۱"}

	// Level 1: live advertising refused (Public API and panel, send and
	// quote); service lines and sandbox traffic are fine.
	_, err := level1.Send(h.ctx, in)
	wantCode(t, err, http.StatusUnprocessableEntity, messaging.CodeKYCLevelRequired)
	_, err = level1.Quote(h.ctx, in)
	wantCode(t, err, http.StatusUnprocessableEntity, messaging.CodeKYCLevelRequired)
	_, err = level1.SendPanel(h.ctx, messaging.PanelSend{TenantID: h.tenant.ID, UserID: "u", Live: true,
		Kind: messaging.KindSMS, Sender: adv.Number, Recipients: in.Recipients, Body: in.Body})
	wantCode(t, err, http.StatusUnprocessableEntity, messaging.CodeKYCLevelRequired)
	sandbox := in
	sandbox.Live = false
	if _, err := level1.Send(h.ctx, sandbox); err != nil {
		t.Fatalf("sandbox advertising at level 1: %v", err)
	}
	service := in
	service.Sender = h.line.Number
	if _, err := level1.Send(h.ctx, service); err != nil {
		t.Fatalf("service line at level 1: %v", err)
	}
	// Level 2 (devcore's verified tenants): allowed.
	if _, err := h.msg.Send(h.ctx, in); err != nil {
		t.Fatalf("advertising at level 2: %v", err)
	}
}
