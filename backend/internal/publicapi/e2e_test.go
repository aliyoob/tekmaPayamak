package publicapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"tekmapayamak/internal/app"
	"tekmapayamak/internal/dlr"
	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/secretbox"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/tenant"
	"tekmapayamak/internal/webhooks"
)

type hookRecorder struct {
	mu     sync.Mutex
	secret string
	events []map[string]any
	bad    int
}

func (h *hookRecorder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := webhooks.Verify(h.secret, r.Header.Get("webhook-id"), r.Header.Get("webhook-timestamp"),
		r.Header.Get("webhook-signature"), body, 5*time.Minute, time.Now()); err != nil {
		h.bad++
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	var ev map[string]any
	_ = json.Unmarshal(body, &ev)
	h.events = append(h.events, ev)
}

func (h *hookRecorder) statuses() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for _, ev := range h.events {
		if d, ok := ev["data"].(map[string]any); ok && ev["type"] == webhooks.EventMessageStatusChanged {
			out = append(out, d["status"].(string))
		}
	}
	return out
}

func e2eApp(t *testing.T) *app.App {
	t.Helper()
	pool := dbtest.New(t)
	u, err := url.Parse(os.Getenv(dbtest.EnvVar))
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + pool.Config().ConnConfig.Database
	q := u.Query()
	q.Set("pool_max_conns", "8")
	u.RawQuery = q.Encode()
	key, _ := secretbox.GenerateKey()
	cfg := config.Config{Env: config.EnvTest, DatabaseURL: u.String(), SecretboxKeys: "k1:" + key, SecretboxActiveKey: "k1",
		WorkerSoftStopTimeout: 5 * time.Second, ProviderHTTPTimeout: 2 * time.Second}
	a, err := app.New(context.Background(), app.ProcessWorker, cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	return a
}

type client struct {
	t    *testing.T
	base string
	key  string
}

func (c client) do(method, path string, body any, hdr map[string]string) (*http.Response, map[string]any) {
	c.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.base+path, rd)
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp, out
}

func waitFor(t *testing.T, what string, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func TestEndToEnd(t *testing.T) {
	if os.Getenv(dbtest.EnvVar) == "" {
		t.Skip(dbtest.EnvVar + " not set")
	}
	oldSched, oldFast := dlr.NormalSchedule, dlr.FastSchedule
	dlr.NormalSchedule, dlr.FastSchedule = []time.Duration{0}, []time.Duration{0}
	t.Cleanup(func() { dlr.NormalSchedule, dlr.FastSchedule = oldSched, oldFast })

	ctx := context.Background()
	a := e2eApp(t)
	svc := a.Messaging()
	if svc == nil {
		t.Fatal("messaging not wired")
	}
	core := newCoreFixture(t, a)
	core.tariff(1000, 1000, 40) // 1000 net + 10% VAT + 40 levy = 1140 per part
	tn := core.activeTenant("e2e", "09120000001")
	core.topUp(tn.ID, 1_000_000)
	liveKey := core.apiKey(tn.ID, true)
	testKey := core.apiKey(tn.ID, false)
	readOnly := core.apiKey(tn.ID, true, tenant.ScopeRead)
	acc := core.fakeAccount("fake", `{"kind":"fake","autoDeliver":true}`)
	core.line("50004000", tn.ID, acc)
	otp := core.otpTemplate(tn.ID, "کد ورود شما: {0}", map[string]string{acc.ID: "otp-1001"})
	rec := &hookRecorder{}
	hookSrv := httptest.NewServer(rec)
	defer hookSrv.Close()
	_, secret, err := svc.Webhooks.CreateEndpoint(ctx, webhooks.EndpointInput{TenantID: tn.ID, URL: hookSrv.URL + "/hooks",
		Events: []string{webhooks.EventMessageStatusChanged, webhooks.EventInboundReceived}, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	rec.secret = secret

	wctx, stop := context.WithCancel(ctx)
	defer stop()
	if err := a.StartWorkers(wctx); err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(NewRouter(a))
	defer api.Close()
	c := client{t: t, base: api.URL, key: liveKey}

	// Send, then replay with the same Idempotency-Key.
	body := map[string]any{"recipients": []string{"09121111111", "09351111111", "bad"}, "body": "سلام از تکما"}
	resp, out := c.do(http.MethodPost, "/v1/sms", body, map[string]string{"Idempotency-Key": "order-1"})
	if resp.StatusCode != http.StatusAccepted || out["accepted"].(float64) != 2 {
		t.Fatalf("send = %d %v", resp.StatusCode, out)
	}
	if resp.Header.Get("RateLimit-Limit") == "" {
		t.Fatal("RateLimit headers missing")
	}
	resp2, out2 := c.do(http.MethodPost, "/v1/sms", body, map[string]string{"Idempotency-Key": "order-1"})
	if resp2.Header.Get("Idempotency-Replayed") != "true" || out2["requestId"] != out["requestId"] {
		t.Fatalf("replay = %v %v", resp2.Header, out2)
	}
	msgID := out["messages"].([]any)[0].(map[string]any)["id"].(string)
	price := out["totalPrice"].(float64)
	if price != 2*1140 {
		t.Fatalf("totalPrice = %v, want 2 × 1140 from the default price list and tax rate", price)
	}

	// River submits through the fake; DLR polling delivers.
	waitFor(t, "DELIVERED", 30*time.Second, func() bool {
		_ = svc.DLR.PollOnce(ctx)
		_, m := c.do(http.MethodGet, "/v1/messages/"+msgID, nil, nil)
		return m["status"] == "DELIVERED"
	})
	waitFor(t, "signed DELIVERED webhooks", 30*time.Second, func() bool {
		n := 0
		for _, s := range rec.statuses() {
			if s == "DELIVERED" {
				n++
			}
		}
		return n == 2
	})
	if rec.bad != 0 {
		t.Fatalf("%d webhooks failed signature verification", rec.bad)
	}
	_, bal := c.do(http.MethodGet, "/v1/balance", nil, nil)
	if bal["available"].(float64) != 1_000_000-price || bal["held"].(float64) != 0 {
		t.Fatalf("balance = %v (price %v)", bal, price)
	}
	_, list := c.do(http.MethodGet, "/v1/messages?requestId="+out["requestId"].(string)+"&limit=1", nil, nil)
	if len(list["items"].([]any)) != 1 || list["nextCursor"] == nil {
		t.Fatalf("list page = %v", list)
	}
	// Query parameters outside the spec are refused (400), not clamped.
	for _, path := range []string{"/v1/messages?limit=0", "/v1/messages?limit=201", "/v1/messages?status=BOGUS"} {
		if resp, prob := c.do(http.MethodGet, path, nil, nil); resp.StatusCode != http.StatusBadRequest || prob["code"] != "invalid_request" {
			t.Fatalf("%s: %d %v", path, resp.StatusCode, prob)
		}
	}
	_, reqv := c.do(http.MethodGet, "/v1/message-requests/"+out["requestId"].(string), nil, nil)
	if counts := reqv["statusCounts"].(map[string]any); counts["DELIVERED"].(float64) != 2 ||
		reqv["recipients"] != float64(2) || reqv["rejected"] != float64(1) { // recipients = messages created
		t.Fatalf("request progress = %v", reqv)
	}
	checkListing(t, c, "/v1/lines", func(it map[string]any) bool {
		return it["number"] == "50004000" && it["shared"] == false
	})
	checkListing(t, c, "/v1/templates", func(it map[string]any) bool {
		return it["id"] == otp.ID && it["status"] == "approved" && it["paramCount"] == float64(1)
	})

	// OTP with an approved template: sent with the provider-side template
	// id registered on the account, delivered, charged like one SMS part.
	resp, out = c.do(http.MethodPost, "/v1/otp", map[string]any{"templateId": otp.ID, "recipient": "09123333333",
		"params": []string{"12345"}}, nil)
	if resp.StatusCode != http.StatusAccepted || out["accepted"].(float64) != 1 || out["totalPrice"].(float64) != 1140 {
		t.Fatalf("otp send = %d %v", resp.StatusCode, out)
	}
	otpID := out["messages"].([]any)[0].(map[string]any)["id"].(string)
	waitFor(t, "OTP DELIVERED", 30*time.Second, func() bool {
		_ = svc.DLR.PollOnce(ctx)
		_, m := c.do(http.MethodGet, "/v1/messages/"+otpID, nil, nil)
		return m["status"] == "DELIVERED"
	})
	fp, _ := a.FakeProviders.Get(acc.ID)
	var sentOTP bool
	for _, r := range fp.SubmittedRequests() {
		if r.TemplateRef == "otp-1001" && len(r.Params) == 1 && r.Params[0] == "12345" {
			sentOTP = true
		}
	}
	if !sentOTP {
		t.Fatalf("OTP not submitted with the template's provider ref: %+v", fp.SubmittedRequests())
	}
	_, bal = c.do(http.MethodGet, "/v1/balance", nil, nil)
	if bal["available"].(float64) != 1_000_000-price-1140 || bal["held"].(float64) != 0 {
		t.Fatalf("balance after OTP = %v", bal)
	}

	// Sandbox key: simulated in-process, no money.
	sb := client{t: t, base: api.URL, key: testKey}
	resp, out = sb.do(http.MethodPost, "/v1/sms", map[string]any{"recipients": []string{"09122222222"}, "body": "test"}, nil)
	if resp.StatusCode != http.StatusAccepted || out["sandbox"] != true || out["totalPrice"] != float64(0) {
		t.Fatalf("sandbox send = %d %v (sandbox prices are 0)", resp.StatusCode, out)
	}
	sbID := out["messages"].([]any)[0].(map[string]any)["id"].(string)
	waitFor(t, "sandbox DELIVERED", 30*time.Second, func() bool {
		_, m := sb.do(http.MethodGet, "/v1/messages/"+sbID, nil, nil)
		return m["status"] == "DELIVERED"
	})
	_, bal2 := c.do(http.MethodGet, "/v1/balance", nil, nil)
	if bal2["available"] != bal["available"] {
		t.Fatalf("sandbox moved money: %v → %v", bal, bal2)
	}

	// Each key sees only its own mode's traffic: a sandbox key handed to
	// dev/CI code can neither read nor cancel live traffic.
	if resp, p := sb.do(http.MethodGet, "/v1/messages/"+msgID, nil, nil); resp.StatusCode != 404 || p["code"] != "not_found" {
		t.Fatalf("sandbox key reads a live message = %d %v", resp.StatusCode, p)
	}
	if resp, _ := c.do(http.MethodGet, "/v1/messages/"+sbID, nil, nil); resp.StatusCode != 404 {
		t.Fatalf("live key reads a sandbox message = %d", resp.StatusCode)
	}
	if resp, _ := sb.do(http.MethodGet, "/v1/message-requests/"+out2["requestId"].(string), nil, nil); resp.StatusCode != 404 {
		t.Fatalf("sandbox key reads a live request = %d", resp.StatusCode)
	}
	_, sbList := sb.do(http.MethodGet, "/v1/messages", nil, nil)
	if items := sbList["items"].([]any); len(items) != 1 || items[0].(map[string]any)["id"] != sbID {
		t.Fatalf("sandbox key lists = %v", sbList)
	}
	_, liveList := c.do(http.MethodGet, "/v1/messages?limit=100", nil, nil)
	for _, it := range liveList["items"].([]any) {
		if it.(map[string]any)["sandbox"] == true {
			t.Fatalf("live key lists a sandbox message: %v", it)
		}
	}
	if resp, p := sb.do(http.MethodGet, "/v1/inbound", nil, nil); resp.StatusCode != 200 || len(p["items"].([]any)) != 0 {
		t.Fatalf("sandbox inbound = %d %v", resp.StatusCode, p)
	}
	later := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	resp, sched := c.do(http.MethodPost, "/v1/sms", map[string]any{"recipients": []string{"09124444444"}, "body": "بعدا",
		"sendAt": later}, nil)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("scheduled send = %d %v", resp.StatusCode, sched)
	}
	schedID := sched["requestId"].(string)
	if resp, _ := sb.do(http.MethodDelete, "/v1/message-requests/"+schedID, nil, nil); resp.StatusCode != 404 {
		t.Fatalf("sandbox key cancels a live campaign = %d", resp.StatusCode)
	}
	if resp, p := c.do(http.MethodDelete, "/v1/message-requests/"+schedID, nil, nil); resp.StatusCode != 200 || p["canceled"] != float64(1) {
		t.Fatalf("live cancel = %d %v", resp.StatusCode, p)
	}
	var actorType, actorID string
	if err := a.DB.QueryRow(ctx, `SELECT actor_type, actor_id FROM audit_logs WHERE action = 'message_request.cancel' AND entity_id = $1`,
		schedID).Scan(&actorType, &actorID); err != nil {
		t.Fatalf("cancel audit: %v", err)
	}
	if actorType != "api_key" || actorID == "" {
		t.Fatalf("cancel audited as %s %q, want the API key", actorType, actorID)
	}

	// Errors.
	if resp, p := c.do(http.MethodPost, "/v1/voice/tts", map[string]any{"recipients": []string{"09121111111"}, "text": "x"}, nil); resp.StatusCode != 501 || p["code"] != "not_implemented" {
		t.Fatalf("voice = %d %v", resp.StatusCode, p)
	}
	ro := client{t: t, base: api.URL, key: readOnly}
	if resp, p := ro.do(http.MethodPost, "/v1/sms", body, nil); resp.StatusCode != 403 || p["code"] != "insufficient_scope" {
		t.Fatalf("scope = %d %v", resp.StatusCode, p)
	}
	if resp, _ := (client{t: t, base: api.URL, key: "sk_live_nope"}).do(http.MethodGet, "/v1/balance", nil, nil); resp.StatusCode != 401 {
		t.Fatalf("bad key = %d", resp.StatusCode)
	}
	if resp, p := c.do(http.MethodPost, "/v1/sms", map[string]any{"recipients": []string{"09121111111"}, "body": strings.Repeat("ک", 800)}, nil); resp.StatusCode != 422 || p["code"] != "validation_failed" {
		t.Fatalf("long body = %d %v", resp.StatusCode, p)
	}
	if resp, p := c.do(http.MethodDelete, "/v1/message-requests/"+out2["requestId"].(string), nil, nil); resp.StatusCode != 409 || p["code"] != "not_cancelable" {
		t.Fatalf("cancel delivered = %d %v", resp.StatusCode, p)
	}

	// Admin routes (mounted the way adminapi does, with a test session).
	admin := chi.NewRouter()
	perms := []iam.Permission{iam.PermMessagesRead}
	admin.Route("/admin/v1", func(r chi.Router) {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Test-Admin") != "" {
					r = r.WithContext(iam.WithAdmin(r.Context(), iam.AdminPrincipal{ID: "adm", Permissions: perms}))
				}
				next.ServeHTTP(w, r)
			})
		})
		for _, m := range a.AdminMounts() {
			m.Mount(r)
		}
	})
	adm := httptest.NewServer(admin)
	defer adm.Close()
	get := func(path string, asAdmin bool) (int, map[string]any) {
		req, _ := http.NewRequest(http.MethodGet, adm.URL+path, nil)
		if asAdmin {
			req.Header.Set("X-Test-Admin", "1")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var m map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&m)
		return resp.StatusCode, m
	}
	if code, _ := get("/admin/v1/messages/"+msgID, false); code != 401 {
		t.Fatalf("admin without session = %d", code)
	}
	code, detail := get("/admin/v1/messages/"+msgID, true)
	if code != 200 || len(detail["events"].([]any)) < 5 || detail["body"] != "سلام از تکما" {
		t.Fatalf("admin detail = %d %v", code, detail)
	}
	if code, _ := get("/admin/v1/routing-rules", true); code != 403 {
		t.Fatalf("missing permission = %d", code)
	}
	if code, list := get("/admin/v1/webhook-deliveries?tenantId="+tn.ID, true); code != 200 || len(list["items"].([]any)) == 0 {
		t.Fatalf("deliveries = %d %v", code, list)
	}
}

func TestEndToEndFailoverAndAmbiguous(t *testing.T) {
	if os.Getenv(dbtest.EnvVar) == "" {
		t.Skip(dbtest.EnvVar + " not set")
	}
	ctx := context.Background()
	a := e2eApp(t)
	svc := a.Messaging()
	core := newCoreFixture(t, a)
	core.tariff(1000, 1000, 40) // 1140 per part
	tn := core.activeTenant("e2e", "09120000002")
	core.topUp(tn.ID, 1_000_000)
	key := core.apiKey(tn.ID, true)
	acc1, acc2, acc3 := core.fakeAccount("blocked", `{"kind":"fake"}`), core.fakeAccount("ok", `{"kind":"fake"}`),
		core.fakeAccount("timeout", `{"kind":"fake"}`)
	core.line("5001", tn.ID, acc1, acc2)
	core.line("5003", tn.ID, acc3)
	script := func(acc providers.Account, err *providers.Error) {
		if _, gerr := a.ProviderManager.Get(acc); gerr != nil {
			t.Fatal(gerr)
		}
		p, _ := a.FakeProviders.Get(acc.ID)
		p.SetSubmitFunc(func(context.Context, providers.SubmitRequest) (providers.SubmitResult, error) {
			return providers.SubmitResult{}, err
		})
	}
	script(acc1, &providers.Error{Class: providers.ClassAccountBlocked, Scope: providers.ScopeAccount, Code: "fake.66"})
	script(acc3, &providers.Error{Class: providers.ClassAmbiguous, Scope: providers.ScopeAccount, Code: "fake.timeout"})

	wctx, stop := context.WithCancel(ctx)
	defer stop()
	if err := a.StartWorkers(wctx); err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(NewRouter(a))
	defer api.Close()
	c := client{t: t, base: api.URL, key: key}

	_, sent := c.do(http.MethodPost, "/v1/sms", map[string]any{"sender": "5001", "recipients": []string{"09121111111"}, "body": "x"}, nil)
	fo := sent["messages"].([]any)[0].(map[string]any)["id"].(string)
	_, amb := c.do(http.MethodPost, "/v1/sms", map[string]any{"sender": "5003", "recipients": []string{"09122222222"}, "body": "y"}, nil)
	ambID := amb["messages"].([]any)[0].(map[string]any)["id"].(string)

	waitFor(t, "failover to SUBMITTED", 30*time.Second, func() bool {
		m, err := svc.Messages.GetMessage(ctx, "", fo)
		return err == nil && m.Status == providers.StatusSubmitted && m.AccountID == acc2.ID
	})
	waitFor(t, "AMBIGUOUS", 30*time.Second, func() bool {
		_, m := c.do(http.MethodGet, "/v1/messages/"+ambID, nil, nil)
		return m["status"] == "AMBIGUOUS"
	})
	_, bal := c.do(http.MethodGet, "/v1/balance", nil, nil)
	if bal["held"].(float64) != 1140 {
		t.Fatalf("AMBIGUOUS must keep its reservation: %v", bal)
	}

	// Operator decides "not sent" through the admin API.
	admin := chi.NewRouter()
	admin.Route("/admin/v1", func(r chi.Router) {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r.WithContext(iam.WithAdmin(r.Context(), iam.AdminPrincipal{ID: "ops",
					Permissions: iam.RolePermissions[iam.RoleOperations]})))
			})
		})
		for _, m := range a.AdminMounts() {
			m.Mount(r)
		}
	})
	adm := httptest.NewServer(admin)
	defer adm.Close()
	resp, err := http.Post(adm.URL+"/admin/v1/messages/"+ambID+"/resolve", "application/json",
		strings.NewReader(`{"decision":"failed","note":"absent from provider report"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("resolve = %d", resp.StatusCode)
	}
	_, bal = c.do(http.MethodGet, "/v1/balance", nil, nil)
	if bal["held"].(float64) != 0 || bal["available"].(float64) != 1_000_000-1140 {
		t.Fatalf("after resolve: %v", bal)
	}
	resp, err = http.Get(adm.URL + "/admin/v1/routing/circuits")
	if err != nil {
		t.Fatal(err)
	}
	var circuits map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&circuits)
	resp.Body.Close()
	items := circuits["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["state"] != "open" || items[0].(map[string]any)["accountId"] != acc1.ID {
		t.Fatalf("circuits = %v", circuits)
	}
}

// checkListing checks a tenant listing (GET /v1/lines, /v1/templates,
// served through the core directories' lines.TenantLister /
// templates.TenantLister): exactly one item, matching want.
func checkListing(t *testing.T, c client, path string, want func(item map[string]any) bool) {
	t.Helper()
	resp, body := c.do(http.MethodGet, path, nil, nil)
	items, _ := body["items"].([]any)
	if resp.StatusCode != http.StatusOK || len(items) != 1 || !want(items[0].(map[string]any)) {
		t.Fatalf("%s = %d %v", path, resp.StatusCode, body)
	}
}
