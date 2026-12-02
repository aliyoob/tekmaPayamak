package systemtest

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/providers/pishgamrayan/pishgamsim"
	"tekmapayamak/internal/providers/smpp/smscsim"
)

// Portal journey constants.
const (
	journeyMobile    = "09124440001"
	journeyPassword  = "Anar-Shirin-1405!"
	journeyRecipient = "989121000001" // delivered by pishgamsim
	journeyTopUp     = 2_000_000      // rial
)

// TestPortalJourney is the customer portal end to end (plan §11 exit
// criteria): an operator configures a shared line and a tariff through the
// Admin API; a new customer signs up in the portal with an SMS code from
// the dev outbox, passes automatic KYC level 1 (kyc/fake, worked by
// cmd/worker), tops up online through the fake gateway, sends an SMS from
// the panel, and sees it DELIVERED by pishgamsim with the wallet charged
// exactly once and the notifications recorded.
func TestPortalJourney(t *testing.T) {
	if os.Getenv(dbtest.EnvVar) == "" {
		t.Skip(dbtest.EnvVar + " not set; skipping the full-system test")
	}
	began := time.Now()
	fastPolling(t)
	s := bootSystem(t, pishgamsim.Options{
		Progression: []pishgamsim.Step{{After: 0, Status: 35}, {After: time.Second, Status: 1}},
	}, smscsim.Config{Credentials: map[string]string{smscSystem: smscPass}})
	s.portalOperatorSetup()
	t.Logf("operator setup done after %s", time.Since(began).Round(time.Millisecond))

	c := s.newPortalClient()

	// Signup with the code the dev outbox recorded.
	ch := c.must(c.do(http.MethodPost, "/auth/otp", map[string]any{"mobile": journeyMobile, "purpose": "signup"}), http.StatusAccepted)
	code := s.portalOutboxCode(journeyMobile)
	me := c.must(c.do(http.MethodPost, "/auth/signup", map[string]any{"challengeId": ch["challengeId"], "code": code,
		"name": "نیلوفر احمدی", "password": journeyPassword, "accountType": "individual", "acceptTerms": true}), http.StatusCreated)
	c.remember(me)
	acc, _ := me["account"].(map[string]any)
	if acc == nil || acc["kycLevel"] != float64(0) || acc["status"] != "pending_kyc" || acc["canSend"] != false {
		t.Fatalf("account after signup = %v", acc)
	}

	// Before KYC: sandbox works, a real send and a payment are refused.
	sb := c.must(c.do(http.MethodPost, "/sms/send", map[string]any{"recipients": []string{journeyRecipient}, "body": "آزمایشی",
		"sandbox": true}, "Idempotency-Key", "journey-sandbox-1"), http.StatusCreated)
	if sb["sandbox"] != true {
		t.Fatalf("sandbox send = %v", sb)
	}
	if r := c.do(http.MethodPost, "/sms/send", map[string]any{"recipients": []string{journeyRecipient}, "body": "سلام"},
		"Idempotency-Key", "journey-live-0"); r.status != http.StatusConflict || r.code() != "kyc_required" {
		t.Fatalf("live send before KYC = %s", r)
	}
	if r := c.do(http.MethodPost, "/payments", map[string]any{"amount": journeyTopUp}, "Idempotency-Key", "journey-pay-0"); r.status != http.StatusConflict || r.code() != "kyc_required" {
		t.Fatalf("payment before KYC = %s", r)
	}

	// KYC level 1 (civil registry + Shahkar + postal code in the worker).
	c.must(c.do(http.MethodPost, "/kyc/postal-lookup", map[string]any{"postalCode": "1965843511"}), http.StatusOK)
	k := c.must(c.do(http.MethodPost, "/kyc/person", map[string]any{"nationalCode": "0012345679", "birthDate": "1370/06/21",
		"postalCode": "1965843511", "consent": true}), http.StatusAccepted)
	if k["status"] != "checking" && k["status"] != "verified" {
		t.Fatalf("KYC right after submit = %v", k["status"])
	}
	s.waitFor("KYC level 1", 60*time.Second, func() (bool, string) {
		r := c.do(http.MethodGet, "/kyc", nil)
		m := r.json()
		return m["level"] == float64(1) && m["status"] == "verified", r.String()
	})
	acct := c.must(c.do(http.MethodGet, "/account", nil), http.StatusOK)
	if acct["canSend"] != true || acct["status"] != "active" || acct["legalName"] == nil {
		t.Fatalf("account after KYC = %v", acct)
	}

	// Online top-up through the fake gateway page, verified twice.
	pay := c.must(c.do(http.MethodPost, "/payments", map[string]any{"amount": journeyTopUp}, "Idempotency-Key", "journey-pay-1"), http.StatusCreated)
	payID, _ := pay["id"].(string)
	again := c.must(c.do(http.MethodPost, "/payments", map[string]any{"amount": journeyTopUp}, "Idempotency-Key", "journey-pay-1"), http.StatusCreated)
	if again["id"] != payID {
		t.Fatalf("repeated Idempotency-Key made a second payment: %v vs %v", again["id"], payID)
	}
	redirect, _ := pay["redirectUrl"].(string)
	page := c.raw(http.MethodGet, redirect)
	link := regexp.MustCompile(`href="([^"]*result=paid[^"]*)"`).FindStringSubmatch(page.String())
	if page.status != http.StatusOK || link == nil {
		t.Fatalf("fake gateway page = %s", page)
	}
	back := c.raw(http.MethodGet, absURL(redirect, strings.ReplaceAll(link[1], "&amp;", "&")))
	if back.status != http.StatusSeeOther || !strings.Contains(back.header.Get("Location"), "/wallet/payments/"+payID+"/return") {
		t.Fatalf("gateway pay = %s, Location %q", back, back.header.Get("Location"))
	}
	for i := range 2 {
		v := c.must(c.do(http.MethodPost, "/payments/"+payID+"/verify", nil), http.StatusOK)
		if v["status"] != "paid" || v["invoiceId"] == nil || v["refNumber"] == nil {
			t.Fatalf("verify #%d = %v", i+1, v)
		}
	}
	w := c.must(c.do(http.MethodGet, "/wallet", nil), http.StatusOK)
	if num(w, "available") != journeyTopUp || num(w, "held") != 0 {
		t.Fatalf("wallet after the online top-up = %v", w)
	}
	inv := c.must(c.do(http.MethodGet, "/invoices", nil), http.StatusOK)
	if items := list(inv, "items"); len(items) != 1 || num(items[0], "amount") != journeyTopUp {
		t.Fatalf("invoices = %v", inv)
	}

	// Send from the panel; pishgamsim delivers it (DLR polled by the worker).
	q := c.must(c.do(http.MethodPost, "/sms/quote", map[string]any{"recipients": []string{"0912 100 0001", "09121000001"},
		"body": "سفارش شما ارسال شد"}), http.StatusOK)
	if q["recipients"] != float64(1) || num(q, "total") != perPart || q["sufficient"] != true {
		t.Fatalf("quote = %v", q)
	}
	sent := c.must(c.do(http.MethodPost, "/sms/send", map[string]any{"recipients": []string{"0912 100 0001"},
		"body": "سفارش شما ارسال شد"}, "Idempotency-Key", "journey-live-1"), http.StatusCreated)
	if sent["sandbox"] != false || sent["accepted"] != float64(1) || num(sent, "totalPrice") != perPart {
		t.Fatalf("send = %v", sent)
	}
	reqIDs, _ := sent["requestIds"].([]any)
	if len(reqIDs) != 1 {
		t.Fatalf("send request ids = %v", sent["requestIds"])
	}
	reqID, _ := reqIDs[0].(string)
	var msgID string
	s.waitFor("the panel message DELIVERED", 60*time.Second, func() (bool, string) {
		r := c.do(http.MethodGet, "/messages?requestId="+reqID, nil)
		items := list(r.json(), "items")
		if len(items) == 1 {
			msgID, _ = items[0]["id"].(string)
			return items[0]["status"] == "DELIVERED", r.String()
		}
		return false, r.String()
	})
	detail := c.must(c.do(http.MethodGet, "/messages/"+msgID, nil), http.StatusOK)
	var steps []string
	for _, e := range list(detail, "events") {
		to, _ := e["to"].(string)
		steps = append(steps, to)
	}
	if !slices.Contains(steps, "SUBMITTED") || steps[len(steps)-1] != "DELIVERED" || detail["recipient"] != journeyRecipient {
		t.Fatalf("message timeline = %v (detail %v)", steps, detail)
	}
	s.waitFor("the send charged once", 30*time.Second, func() (bool, string) {
		r := c.do(http.MethodGet, "/wallet", nil)
		m := r.json()
		return num(m, "available") == journeyTopUp-perPart && num(m, "held") == 0, r.String()
	})

	// The customer was told about KYC and the payment; the dashboard counts
	// the real send (not the sandbox one); the activity log names the user.
	var kinds []string
	for _, n := range list(c.must(c.do(http.MethodGet, "/notifications", nil), http.StatusOK), "items") {
		kind, _ := n["kind"].(string)
		kinds = append(kinds, kind)
	}
	for _, want := range []string{"kyc_verified", "payment_paid"} {
		if !slices.Contains(kinds, want) {
			t.Errorf("notifications %v lack %s", kinds, want)
		}
	}
	dash := c.must(c.do(http.MethodGet, "/dashboard", nil), http.StatusOK)
	today, _ := dash["today"].(map[string]any)
	if num(today, "sent") != 1 || num(today, "delivered") != 1 || num(today, "cost") != perPart {
		t.Errorf("dashboard today = %v", today)
	}
	act := c.must(c.do(http.MethodGet, "/account/activity?limit=200", nil), http.StatusOK)
	if !hasItem(act, "items", func(it map[string]any) bool {
		return it["actorType"] == "customer" && it["actorName"] == "نیلوفر احمدی"
	}) {
		t.Errorf("activity log has no entry of the customer: %v", act)
	}
	t.Logf("portal journey passed in %s", time.Since(began).Round(time.Millisecond))
}

// portalOperatorSetup is the operator side the journey needs: a super admin,
// the tariff, a PishgamRayan account on the simulator and a shared service
// line in the pool every customer may send from.
func (s *system) portalOperatorSetup() {
	t := s.t
	t.Helper()
	svc := iam.NewService(s.api.DB, s.api.Box, s.api.Clock, s.api.Log, iam.Config{})
	bootCtx := audit.WithActor(context.Background(), audit.Actor{Type: audit.ActorSystem, Name: "cli:create-admin"})
	_, temp, err := svc.CreateAdmin(bootCtx, iam.CreateAdminInput{Name: "مدیر ارشد", Email: "root@tekma.test",
		Roles: []iam.Role{iam.RoleSuperAdmin}}, "")
	if err != nil {
		t.Fatalf("create first admin: %v", err)
	}
	root := s.newAdminClient("root")
	root.login("root@tekma.test", temp.Password, false)
	root.must(root.do(http.MethodPost, "/auth/password", map[string]any{"currentPassword": temp.Password, "newPassword": "Bahar-Narenj-1405#x"}), http.StatusNoContent)

	root.must(root.do(http.MethodPost, "/tax-rates", map[string]any{"vatBasisPoints": vatBP, "levyPerPart": levy}), http.StatusCreated)
	items := []map[string]any{}
	for _, ch := range []string{"sms", "otp"} {
		items = append(items, map[string]any{"channel": ch, "operator": "any", "encoding": "any", "lineClass": "any", "unitNet": unitNet})
	}
	root.must(root.do(http.MethodPost, "/price-lists", map[string]any{"name": "تعرفه پایه", "isDefault": true, "items": items}), http.StatusCreated)

	pa := root.must(root.do(http.MethodPost, "/provider-accounts", map[string]any{"name": "پیشگام رایان",
		"config": map[string]any{"kind": "pishgamrayan_ws", "baseUrl": s.pishgamURL, "timeoutSeconds": 10},
		"secret": pishgamsim.DefaultToken, "maxConcurrency": 2}), http.StatusCreated)
	accID, _ := pa["id"].(string)
	l := root.must(root.do(http.MethodPost, "/lines", map[string]any{"number": linePishgam, "type": "sms", "class": "service",
		"providerAccountIds": []string{accID}, "inbound": true}), http.StatusCreated)
	lineID, _ := l["id"].(string)
	a := root.must(root.do(http.MethodPut, "/lines/"+lineID+"/assignment", map[string]any{"tenantId": nil, "shared": true}), http.StatusOK)
	if a["shared"] != true || a["status"] != "active" {
		t.Fatalf("shared line = %v", a)
	}
}

// portalClient is a browser-like client of the portal API.
type portalClient struct {
	s    *system
	hc   *http.Client
	csrf string
}

func (s *system) newPortalClient() *portalClient {
	jar, _ := cookiejar.New(nil)
	return &portalClient{s: s, hc: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}}
}

func (c *portalClient) do(method, path string, body any, hdr ...string) reply {
	c.s.t.Helper()
	req, err := http.NewRequest(method, c.s.portalURL+path, jsonBody(c.s.t, body))
	if err != nil {
		c.s.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	if method != http.MethodGet && c.csrf != "" {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	return send(c.s.t, c.hc, req)
}

// raw requests an absolute URL with the session (the fake gateway page).
func (c *portalClient) raw(method, abs string) reply {
	c.s.t.Helper()
	req, err := http.NewRequest(method, abs, nil)
	if err != nil {
		c.s.t.Fatal(err)
	}
	return send(c.s.t, c.hc, req)
}

func (c *portalClient) must(r reply, want int) map[string]any {
	c.s.t.Helper()
	if r.status != want {
		c.s.t.Fatalf("portal: got %s, want %d", r, want)
	}
	return r.json()
}

func (c *portalClient) remember(me map[string]any) {
	if tok, _ := me["csrfToken"].(string); tok != "" {
		c.csrf = tok
	}
}

// portalOutboxCode reads the latest 5-digit code sent to mobile from the
// dev outbox (TEKMA_ENV test).
func (s *system) portalOutboxCode(mobile string) string {
	s.t.Helper()
	c := s.newPortalClient()
	five := regexp.MustCompile(`(?:^|\D)(\d{5})(?:\D|$)`)
	var code string
	s.waitFor("the signup code in the dev outbox", 10*time.Second, func() (bool, string) {
		r := c.do(http.MethodGet, "/_dev/outbox?mobile="+url.QueryEscape(mobile), nil)
		for _, it := range list(r.json(), "items") {
			body, _ := it["body"].(string)
			if m := five.FindStringSubmatch(latinDigits(body)); m != nil {
				code = m[1]
				return true, ""
			}
		}
		return false, r.String()
	})
	return code
}

func latinDigits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '۰' && r <= '۹' {
			return '0' + (r - '۰')
		}
		return r
	}, s)
}

// absURL resolves ref against base.
func absURL(base, ref string) string {
	b, err := url.Parse(base)
	if err != nil {
		return ref
	}
	r, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	return b.ResolveReference(r).String()
}
