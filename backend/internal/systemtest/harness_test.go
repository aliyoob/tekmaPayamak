package systemtest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/adminapi"
	"tekmapayamak/internal/app"
	"tekmapayamak/internal/dlr"
	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/inbound"
	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/secretbox"
	"tekmapayamak/internal/portalapi"
	"tekmapayamak/internal/providers/pishgamrayan/pishgamsim"
	"tekmapayamak/internal/providers/smpp/smscsim"
	"tekmapayamak/internal/publicapi"
	"tekmapayamak/internal/webhooks"
)

// Pool caps per process: the PostgreSQL server (max_connections 100) is
// shared with every other test package and session.
const (
	apiPoolConns     = 5
	workerPoolConns  = 8
	gatewayPoolConns = 5
)

// fastPolling shrinks the DLR and inbound polling intervals for the test
// (the mechanism is unchanged: River periodic job on the leader → poll
// worker → adapter → simulator). It must run before app.New, which reads
// the intervals while wiring.
func fastPolling(t *testing.T) {
	t.Helper()
	oldDLR, oldNormal, oldFast, oldInbound := dlr.PollInterval, dlr.NormalSchedule, dlr.FastSchedule, inbound.PollInterval
	dlr.PollInterval = time.Second
	dlr.NormalSchedule = []time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second, 30 * time.Second, time.Minute, 10 * time.Minute}
	dlr.FastSchedule = []time.Duration{time.Second, 3 * time.Second, 6 * time.Second, 15 * time.Second, time.Minute, 10 * time.Minute}
	inbound.PollInterval = 2 * time.Second
	t.Cleanup(func() {
		dlr.PollInterval, dlr.NormalSchedule, dlr.FastSchedule, inbound.PollInterval = oldDLR, oldNormal, oldFast, oldInbound
	})
}

// logCapture collects the text logs of every in-process component; the
// tail is printed when the test fails, and SYSTEMTEST_LOG=1 streams them.
type logCapture struct {
	mu   sync.Mutex
	buf  bytes.Buffer
	echo bool
}

func (l *logCapture) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.echo {
		_, _ = os.Stderr.Write(p)
	}
	return l.buf.Write(p)
}

func (l *logCapture) logger(component string) *slog.Logger {
	return slog.New(slog.NewTextHandler(l, &slog.HandlerOptions{Level: slog.LevelInfo})).With("component", component)
}

// tail returns the last n lines.
func (l *logCapture) tail(n int) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	lines := strings.Split(strings.TrimRight(l.buf.String(), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// system is the whole platform running in this test process.
type system struct {
	t    *testing.T
	db   *pgxpool.Pool // the test's own connections, for ledger invariants
	logs *logCapture

	pishgam    *pishgamsim.Server
	pishgamURL string
	smsc       *smscsim.Server
	smscHost   string
	smscPort   int
	hooks      *hookReceiver // the customer's webhook endpoint
	hookURL    string

	api, worker, gateway *app.App
	adminURL, publicURL  string // base URLs including /admin/v1 and /v1
	portalURL            string // base URL including /portal/v1
}

// bootSystem starts the simulators (with the scenario's scripting) and the
// three processes on one fresh database, the way cmd/api, cmd/worker and
// cmd/smpp-gateway do.
func bootSystem(t *testing.T, pishgamOpts pishgamsim.Options, smscCfg smscsim.Config) *system {
	t.Helper()
	pool := dbtest.New(t)
	logs := &logCapture{echo: os.Getenv("SYSTEMTEST_LOG") != ""}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("tail of the process logs:\n%s", logs.tail(250))
		}
	})
	s := &system{t: t, db: pool, logs: logs}

	// Simulators: never the real PishgamRayan API or a real SMSC.
	pishgamOpts.Log = logs.logger("pishgamsim")
	s.pishgam = pishgamsim.New(pishgamOpts)
	psrv := httptest.NewServer(s.pishgam.Handler())
	t.Cleanup(psrv.Close)
	s.pishgamURL = psrv.URL
	s.smsc = smscsim.New(smscCfg, logs.logger("smscsim"))
	if err := s.smsc.Start("127.0.0.1:0"); err != nil {
		t.Fatalf("smscsim: %v", err)
	}
	t.Cleanup(func() { _ = s.smsc.Close() })
	host, port, _ := strings.Cut(s.smsc.Addr(), ":")
	s.smscHost = host
	s.smscPort, _ = strconv.Atoi(port)
	// The customer's webhook receiver outlives the processes (cleanups run
	// in reverse order), so late deliveries never hit a closed port.
	s.hooks = &hookReceiver{}
	hookSrv := httptest.NewServer(s.hooks)
	t.Cleanup(hookSrv.Close)
	s.hookURL = hookSrv.URL + "/tekma/hooks"

	// The API servers' listeners exist before the config, so ADMIN_ADDR and
	// PUBLIC_ADDR name the addresses actually served.
	adminSrv := httptest.NewUnstartedServer(nil)
	publicSrv := httptest.NewUnstartedServer(nil)
	portalSrv := httptest.NewUnstartedServer(nil)
	key, err := secretbox.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		Env:         config.EnvTest,
		DatabaseURL: databaseURL(t, pool, apiPoolConns),
		PublicAddr:  publicSrv.Listener.Addr().String(),
		AdminAddr:   adminSrv.Listener.Addr().String(),
		// The customer portal API with the fake KYC provider and payment
		// gateway; its public URL is the API itself (the fake gateway page
		// lives under /portal/v1/_fake/).
		PortalAddr:               portalSrv.Listener.Addr().String(),
		PortalPublicURL:          "http://" + portalSrv.Listener.Addr().String(),
		KYCProvider:              "fake",
		PaymentGateway:           "fake",
		LogLevel:                 "info",
		LogFormat:                "text",
		SecretboxKeys:            "k1:" + key,
		SecretboxActiveKey:       "k1",
		ShutdownTimeout:          5 * time.Second,
		ProviderHTTPTimeout:      10 * time.Second,
		ProviderBaseURLAllowlist: []string{s.pishgamURL},
		WorkerSoftStopTimeout:    15 * time.Second,
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("config: %v", err)
	}

	start := func(proc app.Process, conns int) *app.App {
		c := cfg
		c.DatabaseURL = databaseURL(t, pool, conns)
		a, err := app.New(context.Background(), proc, c, logs.logger(string(proc)))
		if err != nil {
			t.Fatalf("app.New(%s): %v", proc, err)
		}
		t.Cleanup(a.Close)
		return a
	}

	// cmd/api: both routers of one App.
	s.api = start(app.ProcessAPI, apiPoolConns)
	adminSrv.Config.Handler = adminapi.NewRouter(s.api)
	adminSrv.Start()
	t.Cleanup(adminSrv.Close)
	publicSrv.Config.Handler = publicapi.NewRouter(s.api)
	publicSrv.Start()
	t.Cleanup(publicSrv.Close)
	portalSrv.Config.Handler = portalapi.NewRouter(s.api)
	portalSrv.Start()
	t.Cleanup(portalSrv.Close)
	s.adminURL = adminSrv.URL + "/admin/v1"
	s.publicURL = publicSrv.URL + "/v1"
	s.portalURL = portalSrv.URL + "/portal/v1"

	// cmd/worker (River leader) and cmd/smpp-gateway. Cancelling wctx is
	// the SIGTERM of the mains; it runs before the Close cleanups.
	wctx, stop := context.WithCancel(context.Background())
	s.worker = start(app.ProcessWorker, workerPoolConns)
	s.gateway = start(app.ProcessSMPPGateway, gatewayPoolConns)
	t.Cleanup(stop)
	if err := s.worker.StartWorkers(wctx); err != nil {
		t.Fatalf("worker: start workers: %v", err)
	}
	if err := s.gateway.StartWorkers(wctx); err != nil {
		t.Fatalf("smpp-gateway: start workers: %v", err)
	}
	return s
}

// databaseURL is TEST_DATABASE_URL pointed at the test database with its
// own pool cap.
func databaseURL(t *testing.T, pool *pgxpool.Pool, maxConns int) string {
	t.Helper()
	u, err := url.Parse(os.Getenv(dbtest.EnvVar))
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + pool.Config().ConnConfig.Database
	q := u.Query()
	q.Set("pool_max_conns", strconv.Itoa(maxConns))
	u.RawQuery = q.Encode()
	return u.String()
}

// waitFor polls cond until it reports true; on timeout the test fails
// with cond's last description of the state.
func (s *system) waitFor(what string, timeout time.Duration, cond func() (bool, string)) {
	s.t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		ok, state := cond()
		if ok {
			return
		}
		if time.Now().After(deadline) {
			s.t.Fatalf("timed out after %s waiting for %s; last state: %s", timeout, what, state)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// ---- HTTP

// reply is one HTTP response.
type reply struct {
	status int
	header http.Header
	body   []byte
}

func (r reply) json() map[string]any {
	var m map[string]any
	_ = json.Unmarshal(r.body, &m)
	return m
}

// code is the problem+json code ("" for other bodies).
func (r reply) code() string {
	c, _ := r.json()["code"].(string)
	return c
}

func (r reply) String() string { return fmt.Sprintf("%d %s", r.status, bytes.TrimSpace(r.body)) }

// send performs req and reads the whole response.
func send(t *testing.T, hc *http.Client, req *http.Request) reply {
	t.Helper()
	res, err := hc.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", req.Method, req.URL.Path, err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("%s %s: read body: %v", req.Method, req.URL.Path, err)
	}
	return reply{status: res.StatusCode, header: res.Header, body: b}
}

// jsonBody encodes v (nil → no body).
func jsonBody(t *testing.T, v any) io.Reader {
	t.Helper()
	if v == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(b)
}

// adminClient is a browser-like Admin API session: cookie jar, CSRF token.
type adminClient struct {
	s     *system
	label string
	hc    *http.Client
	csrf  string
	id    string // admin id once logged in
}

func (s *system) newAdminClient(label string) *adminClient {
	jar, err := cookiejar.New(nil)
	if err != nil {
		s.t.Fatal(err)
	}
	return &adminClient{s: s, label: label, hc: &http.Client{Jar: jar, Timeout: 30 * time.Second}}
}

// do calls the Admin API; hdr holds extra header name/value pairs.
func (c *adminClient) do(method, path string, body any, hdr ...string) reply {
	c.s.t.Helper()
	req, err := http.NewRequest(method, c.s.adminURL+path, jsonBody(c.s.t, body))
	if err != nil {
		c.s.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.csrf != "" {
		req.Header.Set(adminapi.CSRFHeader, c.csrf)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	return send(c.s.t, c.hc, req)
}

// must fails the test unless r has status want, and returns its JSON body.
func (c *adminClient) must(r reply, want int) map[string]any {
	c.s.t.Helper()
	if r.status != want {
		c.s.t.Fatalf("[%s] status %d, want %d: %s", c.label, r.status, want, r.body)
	}
	return r.json()
}

// upload posts a multipart form with one file and extra fields.
func (c *adminClient) upload(path, fileName string, content []byte, fields map[string]string) reply {
	c.s.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	fw, err := mw.CreateFormFile("file", fileName)
	if err != nil {
		c.s.t.Fatal(err)
	}
	_, _ = fw.Write(content)
	_ = mw.Close()
	req, err := http.NewRequest(http.MethodPost, c.s.adminURL+path, &buf)
	if err != nil {
		c.s.t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if c.csrf != "" {
		req.Header.Set(adminapi.CSRFHeader, c.csrf)
	}
	return send(c.s.t, c.hc, req)
}

// login runs a first login for an admin without TOTP: password only by
// default, or password → TOTP enrollment → verification when the
// requireAdminTotp setting is on (wantEnroll). It keeps the session cookie
// and the CSRF token and returns the enrolled TOTP secret ("" without).
func (c *adminClient) login(email, password string, wantEnroll bool) string {
	t := c.s.t
	t.Helper()
	ch := c.must(c.do(http.MethodPost, "/auth/login", map[string]any{"identifier": email, "password": password}), http.StatusOK)
	want := "done"
	if wantEnroll {
		want = "totp_enroll"
	}
	if ch["next"] != want {
		t.Fatalf("[%s] first login: next = %v, want %s", c.label, ch["next"], want)
	}
	var (
		me     map[string]any
		secret string
	)
	if wantEnroll {
		cid, _ := ch["challengeId"].(string)
		en := c.must(c.do(http.MethodPost, "/auth/totp/enroll", map[string]any{"challengeId": cid}), http.StatusOK)
		secret, _ = en["secret"].(string)
		if secret == "" {
			t.Fatalf("[%s] enrollment without a secret: %v", c.label, en)
		}
		code, err := iam.TOTPCode(secret, iam.TOTPStep(time.Now()))
		if err != nil {
			t.Fatal(err)
		}
		me = c.must(c.do(http.MethodPost, "/auth/totp/verify", map[string]any{"challengeId": cid, "code": code}), http.StatusOK)
	} else {
		me, _ = ch["me"].(map[string]any)
	}
	c.csrf, _ = me["csrfToken"].(string)
	adm, _ := me["admin"].(map[string]any)
	c.id, _ = adm["id"].(string)
	if c.csrf == "" || c.id == "" {
		t.Fatalf("[%s] login answer without session data: %v", c.label, me)
	}
	return secret
}

// publicClient calls the Public API with one API key. A 429 is retried
// after Retry-After, as a well-behaved customer does.
type publicClient struct {
	s   *system
	key string
}

func (c publicClient) do(method, path string, body any, hdr ...string) reply {
	c.s.t.Helper()
	var raw []byte
	if body != nil {
		var err error
		if raw, err = json.Marshal(body); err != nil {
			c.s.t.Fatal(err)
		}
	}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequest(method, c.s.publicURL+path, bytes.NewReader(raw))
		if err != nil {
			c.s.t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+c.key)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		r := send(c.s.t, http.DefaultClient, req)
		if r.status != http.StatusTooManyRequests || r.code() != "rate_limited" || attempt == 5 {
			return r
		}
		wait, _ := strconv.Atoi(r.header.Get("Retry-After"))
		time.Sleep(time.Duration(max(wait, 1)) * time.Second)
	}
}

func (c publicClient) must(r reply, want int) map[string]any {
	c.s.t.Helper()
	if r.status != want {
		c.s.t.Fatalf("[public] status %d, want %d: %s", r.status, want, r.body)
	}
	return r.json()
}

// ---- webhooks

// hookEvent is one verified webhook delivery.
type hookEvent struct {
	ID   string // webhook-id (stable across retries)
	Type string
	Data map[string]any
}

// hookReceiver is the customer's webhook endpoint: it verifies every
// Standard Webhooks signature with the endpoint secret.
type hookReceiver struct {
	mu     sync.Mutex
	secret string
	events []hookEvent
	seen   map[string]int // deliveries per webhook-id
	bad    []string
}

func (h *hookReceiver) setSecret(s string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.secret = s
}

func (h *hookReceiver) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	h.mu.Lock()
	defer h.mu.Unlock()
	id := r.Header.Get("webhook-id")
	if err := webhooks.Verify(h.secret, id, r.Header.Get("webhook-timestamp"), r.Header.Get("webhook-signature"),
		body, 5*time.Minute, time.Now()); err != nil {
		h.bad = append(h.bad, fmt.Sprintf("%s: %v", id, err))
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var env struct {
		Type string         `json:"type"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		h.bad = append(h.bad, fmt.Sprintf("%s: body: %v", id, err))
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if h.seen == nil {
		h.seen = map[string]int{}
	}
	h.seen[id]++
	if h.seen[id] == 1 { // retries and replays repeat the id
		h.events = append(h.events, hookEvent{ID: id, Type: env.Type, Data: env.Data})
	}
	w.WriteHeader(http.StatusNoContent)
}

// snapshot returns the verified events and the rejected deliveries.
func (h *hookReceiver) snapshot() ([]hookEvent, []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]hookEvent(nil), h.events...), append([]string(nil), h.bad...)
}

// deliveries returns how many times the event with webhook-id id arrived.
func (h *hookReceiver) deliveries(id string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.seen[id]
}

// statuses returns the message.status_changed statuses received per
// message id, in arrival order.
func (h *hookReceiver) statuses() map[string][]string {
	evs, _ := h.snapshot()
	out := map[string][]string{}
	for _, ev := range evs {
		if ev.Type != webhooks.EventMessageStatusChanged {
			continue
		}
		id, _ := ev.Data["messageId"].(string)
		st, _ := ev.Data["status"].(string)
		out[id] = append(out[id], st)
	}
	return out
}
