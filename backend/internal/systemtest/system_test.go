package systemtest

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/linxGnu/gosmpp/data"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/providers/pishgamrayan/pishgamsim"
	"tekmapayamak/internal/providers/smpp/smscsim"
	"tekmapayamak/internal/webhooks"
)

// Tariff of the scenario: 1000 rial net per part + 10% VAT + 40 rial levy
// per part = 1140 rial gross per part, for SMS and OTP alike.
const (
	unitNet    = 1000
	vatBP      = 1000
	levy       = 40
	perPart    = 1140
	topUpRial  = 1_000_000
	smscSystem = "tekma"
	smscPass   = "smpp-secret"
)

// Lines of the scenario. The PishgamRayan ones exist in pishgamsim's
// default account (it refuses unknown senders with code 17).
const (
	linePishgam   = "5000123321123" // service, inbound, PishgamRayan
	lineOTP       = "50004000"      // otp class, PishgamRayan (the tenant's default OTP line)
	lineSMPP      = "3000555"       // service, inbound, SMPP
	lineAdvertSMP = "3000666"       // advertising, SMPP
)

// Recipients with a scripted fate.
const (
	pDelivered   = "989121000001" // PishgamRayan: delivered (DLR polled)
	pBlacklisted = "989121000002" // PishgamRayan: on the provider's blacklist → REJECTED_BLACKLIST
	pUndelivered = "989121000003" // PishgamRayan: final deliveryStatus 2 → UNDELIVERED
	ourBlacklist = "989127777777" // our global blacklist (admin API) → rejected at intake

	sDelivered   = "989122000001" // SMPP: DELIVRD receipt (pushed)
	sInvalid     = "989122000002" // SMPP: submit_sm refused ESME_RINVDSTADR → REJECTED_INVALID
	sUndelivered = "989122000003" // SMPP: UNDELIV receipt → UNDELIVERED

	p2pOne      = "989123000001"
	p2pTwo      = "989123000002"
	p2pFiltered = "989123000003" // text with a word pishgamsim filters → invalidInputs → REJECTED_INVALID

	otpRecipient     = "989124000001"
	lostAnswer       = "989121000009" // PishgamRayan answers 504 after taking the Send → AMBIGUOUS
	afterRebind      = "989122000004" // SMPP send after an admin rebind
	sandboxRecipient = "989126000001"

	moSender    = "989121112233" // MO on the PishgamRayan line (polled)
	optOutPhone = "989125556677" // «لغو11» on the SMPP line (pushed)
	advertOK    = "989125000001"
)

// TestFullSystem drives the whole platform: an operator configures it
// through the Admin API, a customer uses it through the Public API, and
// the worker and the SMPP gateway move every message through the
// simulators to a final status, with the money, timelines, inbound,
// opt-out and webhooks checked on the way. It ends with operator
// controls (AMBIGUOUS resolution, rebind, suspension, account disable)
// that must reach the other processes.
func TestFullSystem(t *testing.T) {
	if os.Getenv(dbtest.EnvVar) == "" {
		t.Skip(dbtest.EnvVar + " not set; skipping the full-system test")
	}
	began := time.Now()
	fastPolling(t)
	s := bootSystem(t, pishgamsim.Options{
		// Queued, then sent to the operator, then the final status: the
		// first DLR polls (2s, 5s) see the intermediate status, so the
		// timelines show the whole progression.
		Progression: []pishgamsim.Step{{After: 0, Status: 35}, {After: time.Second, Status: 3}, {After: 6 * time.Second, Status: 1}},
	}, smscsim.Config{
		Credentials:  map[string]string{smscSystem: smscPass},
		DLRDelay:     300 * time.Millisecond,
		SubmitStatus: map[string]data.CommandStatusType{sInvalid: data.ESME_RINVDSTADR},
		FinalStat:    map[string]string{sUndelivered: "UNDELIV"},
	})
	s.pishgam.Blacklist(pBlacklisted)
	s.pishgam.ScriptNumber(pUndelivered, 2)

	op := s.operatorSetup()
	t.Logf("operator setup done after %s", time.Since(began).Round(time.Millisecond))
	s.customerTraffic(op)
	s.operatorControls(op)
	t.Logf("full system scenario passed in %s", time.Since(began).Round(time.Millisecond))
}

// operator is what the operator set up for the customer.
type operator struct {
	root, finance        *adminClient
	tenantID             string
	pishgamAcc, smppAcc  string
	otpTemplateID        string
	liveKey, sandboxKey  string
	hooks                *hookReceiver
	webhookEndpointID    string
	pishgamCreditAtStart float64
}

// operatorSetup configures the platform through the Admin API only, after
// the bootstrap of the first super admin (the service call cmd/api
// create-admin makes).
func (s *system) operatorSetup() *operator {
	t := s.t
	t.Helper()
	op := &operator{}

	// First super admin: cmd/api create-admin.
	svc := iam.NewService(s.api.DB, s.api.Box, s.api.Clock, s.api.Log, iam.Config{})
	bootCtx := audit.WithActor(context.Background(), audit.Actor{Type: audit.ActorSystem, Name: "cli:create-admin"})
	_, rootTemp, err := svc.CreateAdmin(bootCtx, iam.CreateAdminInput{Name: "مدیر ارشد", Email: "root@tekma.test",
		Roles: []iam.Role{iam.RoleSuperAdmin}}, "")
	if err != nil {
		t.Fatalf("create first admin: %v", err)
	}

	// Login with the temporary password alone (two-step verification is
	// optional by default); the password must be changed before anything
	// else works (core routes and mounted ones).
	op.root = s.newAdminClient("root")
	op.root.login("root@tekma.test", rootTemp.Password, false)
	for _, path := range []string{"/tenants", "/messages", "/smpp/binds"} {
		if r := op.root.do(http.MethodGet, path, nil); r.status != http.StatusForbidden || r.code() != "password_change_required" {
			t.Fatalf("GET %s before the password change = %s", path, r)
		}
	}
	csrf := op.root.csrf
	op.root.csrf = ""
	if r := op.root.do(http.MethodPost, "/auth/password", map[string]any{"currentPassword": rootTemp.Password, "newPassword": "Bahar-Narenj-1405#x"}); r.status != http.StatusForbidden || r.code() != "csrf_failed" {
		t.Fatalf("password change without CSRF token = %s", r)
	}
	op.root.csrf = csrf
	op.root.must(op.root.do(http.MethodPost, "/auth/password", map[string]any{"currentPassword": rootTemp.Password, "newPassword": "Bahar-Narenj-1405#x"}), http.StatusNoContent)
	me := op.root.must(op.root.do(http.MethodGet, "/auth/me", nil), http.StatusOK)
	if adm, _ := me["admin"].(map[string]any); adm == nil || adm["id"] != op.root.id {
		t.Fatalf("auth/me = %v", me)
	}
	// Root makes two-step verification mandatory: the admins created below
	// enroll TOTP at their first login.
	st := op.root.must(op.root.do(http.MethodGet, "/settings", nil), http.StatusOK)
	st["requireAdminTotp"] = true
	if put := op.root.must(op.root.do(http.MethodPut, "/settings", st), http.StatusOK); put["requireAdminTotp"] != true {
		t.Fatalf("settings with requireAdminTotp = %v", put)
	}

	// Second admin (finance) for four-eyes: created by root, own login.
	created := op.root.must(op.root.do(http.MethodPost, "/admins", map[string]any{"name": "کارشناس مالی", "email": "finance@tekma.test",
		"roles": []string{"finance"}}), http.StatusCreated)
	op.finance = s.newAdminClient("finance")
	finTemp, _ := created["temporaryPassword"].(string)
	op.finance.login("finance@tekma.test", finTemp, true)
	op.finance.must(op.finance.do(http.MethodPost, "/auth/password", map[string]any{"currentPassword": finTemp, "newPassword": "Kooh-Damavand-5610@y"}), http.StatusNoContent)
	if r := op.finance.do(http.MethodPost, "/provider-accounts", map[string]any{"name": "x", "config": map[string]any{"kind": "fake"}}); r.status != http.StatusForbidden || r.code() != "forbidden" {
		t.Fatalf("finance creating a provider account = %s", r)
	}

	// Tenant, KYC document, approval (which activates it).
	tn := op.root.must(op.root.do(http.MethodPost, "/tenants", map[string]any{"name": "فروشگاه آنلاین نمونه", "type": "company",
		"nationalId": "10101234567", "contactName": "سارا محمدی", "contactMobile": "0912 123 4567", "contactEmail": "ops@shop.test"}), http.StatusCreated)
	op.tenantID, _ = tn["id"].(string)
	if tn["status"] != "pending_kyc" || tn["contactMobile"] != "989121234567" {
		t.Fatalf("new tenant = %v", tn)
	}
	op.root.must(op.root.upload("/tenants/"+op.tenantID+"/kyc/documents", "registration.png", pngDocument(t),
		map[string]string{"type": "company_registration", "note": "روزنامه رسمی"}), http.StatusCreated)
	tn = op.root.must(op.root.do(http.MethodPost, "/tenants/"+op.tenantID+"/kyc/decision", map[string]any{"decision": "approve", "note": "مدارک کامل است"}), http.StatusOK)
	if tn["kycStatus"] != "verified" || tn["status"] != "active" {
		t.Fatalf("tenant after KYC approval = %v", tn)
	}

	// Tariff (finance): tax rate and the default price list.
	op.finance.must(op.finance.do(http.MethodPost, "/tax-rates", map[string]any{"vatBasisPoints": vatBP, "levyPerPart": levy, "note": "مالیات بر ارزش افزوده ۱۴۰۵"}), http.StatusCreated)
	items := []map[string]any{}
	for _, ch := range []string{"sms", "otp"} {
		items = append(items, map[string]any{"channel": ch, "operator": "any", "encoding": "any", "lineClass": "any", "unitNet": unitNet})
	}
	pl := op.finance.must(op.finance.do(http.MethodPost, "/price-lists", map[string]any{"name": "تعرفه پایه", "isDefault": true, "items": items}), http.StatusCreated)
	if pl["isDefault"] != true {
		t.Fatalf("price list = %v", pl)
	}

	// Top-up: finance registers it and may not approve it; neither may root,
	// which created finance's account (it held finance's temporary
	// password). An approver provisioned independently (cmd/api
	// create-admin, no issuer) approves.
	tp := op.finance.must(op.finance.do(http.MethodPost, "/topups", map[string]any{"tenantId": op.tenantID, "amount": topUpRial,
		"method": "bank_transfer", "reference": "TRK-140509-0001", "note": "واریز اولیه"}, "Idempotency-Key", "topup-system-1"), http.StatusCreated)
	tpID, _ := tp["id"].(string)
	if r := op.finance.do(http.MethodPost, "/topups/"+tpID+"/decision", map[string]any{"decision": "approve"}); r.status != http.StatusConflict || r.code() != "four_eyes_violation" {
		t.Fatalf("self-approved top-up = %s", r)
	}
	if r := op.root.do(http.MethodPost, "/topups/"+tpID+"/decision", map[string]any{"decision": "approve"}); r.status != http.StatusConflict || r.code() != "four_eyes_violation" {
		t.Fatalf("top-up approved by the admin who created the requester = %s", r)
	}
	_, approverTemp, err := svc.CreateAdmin(bootCtx, iam.CreateAdminInput{Name: "تأییدکننده مالی", Email: "approver@tekma.test",
		Roles: []iam.Role{iam.RoleFinance}}, "")
	if err != nil {
		t.Fatalf("create the independent approver: %v", err)
	}
	approver := s.newAdminClient("approver")
	approver.login("approver@tekma.test", approverTemp.Password, true)
	approver.must(approver.do(http.MethodPost, "/auth/password", map[string]any{"currentPassword": approverTemp.Password, "newPassword": "Golestan-Kakh-7712!z"}), http.StatusNoContent)
	tp = approver.must(approver.do(http.MethodPost, "/topups/"+tpID+"/decision", map[string]any{"decision": "approve", "note": "تطبیق با صورتحساب بانک"}), http.StatusOK)
	if tp["status"] != "approved" || tp["ledgerTransactionId"] == nil {
		t.Fatalf("approved top-up = %v", tp)
	}
	w := op.root.must(op.root.do(http.MethodGet, "/tenants/"+op.tenantID+"/wallet", nil), http.StatusOK)
	if num(w, "available") != topUpRial || num(w, "held") != 0 {
		t.Fatalf("wallet after top-up = %v", w)
	}

	// Provider accounts: PishgamRayan on the simulator (only allowlisted
	// base URLs), SMPP on the SMSC simulator.
	if r := op.root.do(http.MethodPost, "/provider-accounts", map[string]any{"name": "پیشگام ناشناس",
		"config": map[string]any{"kind": "pishgamrayan_ws", "baseUrl": "http://127.0.0.1:1"}, "secret": "x"}); r.status != http.StatusUnprocessableEntity || r.code() != "base_url_not_allowed" {
		t.Fatalf("non-allowlisted base URL = %s", r)
	}
	pa := op.root.must(op.root.do(http.MethodPost, "/provider-accounts", map[string]any{"name": "پیشگام رایان",
		"config": map[string]any{"kind": "pishgamrayan_ws", "baseUrl": s.pishgamURL, "timeoutSeconds": 10},
		"secret": pishgamsim.DefaultToken, "maxConcurrency": 2}), http.StatusCreated)
	op.pishgamAcc, _ = pa["id"].(string)
	chk := op.root.must(op.root.do(http.MethodPost, "/provider-accounts/"+op.pishgamAcc+"/check", nil), http.StatusOK)
	if chk["ok"] != true || chk["balance"] == nil || !hasItem(chk, "lines", func(it map[string]any) bool { return it["number"] == linePishgam }) {
		t.Fatalf("PishgamRayan account check = %v", chk)
	}
	op.pishgamCreditAtStart = float64(s.pishgam.Credit())
	sa := op.root.must(op.root.do(http.MethodPost, "/provider-accounts", map[string]any{"name": "SMSC مستقیم",
		"config": map[string]any{"kind": "smpp", "host": s.smscHost, "port": s.smscPort, "systemId": smscSystem, "tps": 100},
		"secret": smscPass}), http.StatusCreated)
	op.smppAcc, _ = sa["id"].(string)
	if r := op.root.do(http.MethodPost, "/provider-accounts/"+op.smppAcc+"/check", nil); r.status != http.StatusConflict || r.code() != "gateway_only" {
		t.Fatalf("SMPP check in cmd/api = %s", r)
	}

	// Lines, each dedicated to the tenant.
	line := func(number, class, account string, inbound bool) {
		l := op.root.must(op.root.do(http.MethodPost, "/lines", map[string]any{"number": number, "type": "sms", "class": class,
			"providerAccountIds": []string{account}, "inbound": inbound}), http.StatusCreated)
		id, _ := l["id"].(string)
		a := op.root.must(op.root.do(http.MethodPut, "/lines/"+id+"/assignment", map[string]any{"tenantId": op.tenantID, "shared": false}), http.StatusOK)
		if a["tenantId"] != op.tenantID || a["status"] != "active" {
			t.Fatalf("line %s after assignment = %v", number, a)
		}
	}
	line(linePishgam, "service", op.pishgamAcc, true)
	line(lineOTP, "otp", op.pishgamAcc, false)
	line(lineSMPP, "service", op.smppAcc, true)
	line(lineAdvertSMP, "advertising", op.smppAcc, false)

	// OTP template: created, approved, mapped to PishgamRayan's otpId 1026
	// ("کد تایید: {0}" in pishgamsim).
	tpl := op.root.must(op.root.do(http.MethodPost, "/templates", map[string]any{"tenantId": op.tenantID, "kind": "otp",
		"title": "کد ورود", "body": "کد تایید: {0}"}), http.StatusCreated)
	op.otpTemplateID, _ = tpl["id"].(string)
	op.root.must(op.root.do(http.MethodPost, "/templates/"+op.otpTemplateID+"/decision", map[string]any{"decision": "approve"}), http.StatusOK)
	op.root.must(op.root.do(http.MethodPut, "/templates/"+op.otpTemplateID+"/provider-refs/"+op.pishgamAcc, map[string]any{"externalId": "1026"}), http.StatusOK)

	// API keys: live and sandbox.
	allScopes := []string{"sms:send", "otp:send", "messages:read", "inbound:read", "account:read"}
	k := op.root.must(op.root.do(http.MethodPost, "/tenants/"+op.tenantID+"/api-keys", map[string]any{"name": "سرور فروشگاه", "scopes": allScopes}), http.StatusCreated)
	op.liveKey, _ = k["secret"].(string)
	k = op.root.must(op.root.do(http.MethodPost, "/tenants/"+op.tenantID+"/api-keys", map[string]any{"name": "محیط آزمایشی", "scopes": allScopes, "live": false}), http.StatusCreated)
	op.sandboxKey, _ = k["secret"].(string)
	if !strings.HasPrefix(op.liveKey, "sk_live_") || !strings.HasPrefix(op.sandboxKey, "sk_test_") {
		t.Fatalf("api keys: live %q…, sandbox %q…", op.liveKey[:min(8, len(op.liveKey))], op.sandboxKey[:min(8, len(op.sandboxKey))])
	}

	// The customer's webhook endpoint (signature verified on receipt).
	op.hooks = s.hooks
	ep := op.root.must(op.root.do(http.MethodPost, "/webhook-endpoints", map[string]any{"tenantId": op.tenantID, "url": s.hookURL,
		"events": []string{webhooks.EventMessageStatusChanged, webhooks.EventInboundReceived}, "description": "سرور فروشگاه"}), http.StatusCreated)
	secret, _ := ep["secret"].(string)
	op.hooks.setSecret(secret)
	op.webhookEndpointID, _ = ep["endpoint"].(map[string]any)["id"].(string)

	// Our global blacklist.
	op.root.must(op.root.do(http.MethodPost, "/blacklist", map[string]any{"msisdn": "0912 777 7777", "reason": "درخواست مشترک"}), http.StatusCreated)

	// The gateway binds the new SMPP account on its own (reconciler +
	// binder); the bind status reaches cmd/api through the database.
	s.waitFor("the SMPP bind", 60*time.Second, func() (bool, string) {
		r := op.root.do(http.MethodGet, "/smpp/binds?accountId="+op.smppAcc, nil)
		return hasItem(r.json(), "items", func(it map[string]any) bool { return it["state"] == "bound" && it["stale"] == false }), r.String()
	})
	if b := s.smsc.Binds(smscSystem); len(b) == 0 {
		t.Fatalf("smscsim sees no bind of %s", smscSystem)
	}
	return op
}
