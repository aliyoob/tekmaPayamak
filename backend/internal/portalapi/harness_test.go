package portalapi

// Shared test harness of the portal API (owner: orchestrator). Area tests
// (auth_*_test.go, kyc_*_test.go, …) use it instead of their own, and
// prefix any extra helper with their area name to avoid clashes in this
// package.

import (
	"bytes"
	"context"
	"encoding/json"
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

	"tekmapayamak/internal/app"
	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/secretbox"
)

// coveredOps records every spec operation a test called through a
// portalEnv (the isolation test checks it covers them all).
var coveredOps sync.Map

// portalEnv is the portal API (with the whole cmd/api wiring) on a fresh
// database.
type portalEnv struct {
	t    *testing.T
	app  *app.App
	srv  *Server
	http *httptest.Server
	db   *pgxpool.Pool // the test's own pool, for fixtures and assertions
}

// newPortalEnv boots app.New(ProcessAPI) on a fresh test database with the
// fake KYC provider and payment gateway, and serves NewServer over HTTP.
// It skips the test when TEST_DATABASE_URL is unset.
func newPortalEnv(t *testing.T) *portalEnv {
	t.Helper()
	pool := dbtest.New(t)
	key, err := secretbox.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewUnstartedServer(nil)
	cfg := config.Config{
		Env:                   config.EnvTest,
		DatabaseURL:           testDatabaseURL(t, pool, 4),
		PublicAddr:            "127.0.0.1:0",
		AdminAddr:             "127.0.0.1:0",
		PortalAddr:            ts.Listener.Addr().String(),
		PortalPublicURL:       "http://" + ts.Listener.Addr().String(),
		PaymentGateway:        "fake",
		KYCProvider:           "fake",
		LogLevel:              "info",
		LogFormat:             "text",
		SecretboxKeys:         "k1:" + key,
		SecretboxActiveKey:    "k1",
		ShutdownTimeout:       5 * time.Second,
		ProviderHTTPTimeout:   5 * time.Second,
		WorkerSoftStopTimeout: 10 * time.Second,
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("config: %v", err)
	}
	log := slog.New(slog.DiscardHandler)
	if os.Getenv("PORTALAPI_TEST_LOG") != "" {
		log = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	a, err := app.New(context.Background(), app.ProcessAPI, cfg, log)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	t.Cleanup(a.Close)
	srv, err := NewServer(a)
	if err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()
	ts.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if route, _ := srv.spec.find(r); route != nil {
			coveredOps.Store(goOpName(route.Operation.OperationID), true)
		}
		h.ServeHTTP(w, r)
	})
	ts.Start()
	t.Cleanup(ts.Close)
	return &portalEnv{t: t, app: a, srv: srv, http: ts, db: pool}
}

// testDatabaseURL is TEST_DATABASE_URL pointed at pool's database.
func testDatabaseURL(t *testing.T, pool *pgxpool.Pool, maxConns int) string {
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

// portalClient is a browser-like client: cookie jar plus the CSRF token.
type portalClient struct {
	env  *portalEnv
	hc   *http.Client
	csrf string
	// me is the last Me returned by signup/login/getMe.
	me map[string]any
}

func (e *portalEnv) newClient() *portalClient {
	jar, _ := cookiejar.New(nil)
	return &portalClient{env: e, hc: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}}
}

// portalResp is a recorded response.
type portalResp struct {
	status int
	header http.Header
	body   []byte
}

func (r portalResp) json(t *testing.T) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(r.body, &m); err != nil {
		t.Fatalf("decode %q: %v", r.body, err)
	}
	return m
}

// code is the problem+json code ("" for a non-problem body).
func (r portalResp) code() string {
	var m map[string]any
	if json.Unmarshal(r.body, &m) != nil {
		return ""
	}
	c, _ := m["code"].(string)
	return c
}

// do sends a JSON request (body nil = none) to /portal/v1+path with the
// session cookie and, for non-GET requests, the CSRF token. Extra headers
// come in pairs: do(m, p, b, "Idempotency-Key", "k1").
func (c *portalClient) do(method, path string, body any, headers ...string) portalResp {
	c.env.t.Helper()
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			c.env.t.Fatal(err)
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, c.env.http.URL+basePath+path, rd)
	if err != nil {
		c.env.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.send(req, headers...)
}

// upload sends a multipart request with one file part named file (plus
// string fields).
func (c *portalClient) upload(path, fileName, contentType string, content []byte, fields map[string]string) portalResp {
	c.env.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	h := make(map[string][]string)
	h["Content-Disposition"] = []string{`form-data; name="file"; filename="` + fileName + `"`}
	h["Content-Type"] = []string{contentType}
	part, err := mw.CreatePart(h)
	if err != nil {
		c.env.t.Fatal(err)
	}
	_, _ = part.Write(content)
	_ = mw.Close()
	req, err := http.NewRequest(http.MethodPost, c.env.http.URL+basePath+path, &buf)
	if err != nil {
		c.env.t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return c.send(req)
}

func (c *portalClient) send(req *http.Request, headers ...string) portalResp {
	c.env.t.Helper()
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	if req.Method != http.MethodGet && c.csrf != "" {
		req.Header.Set(CSRFHeader, c.csrf)
	}
	res, err := c.hc.Do(req)
	if err != nil {
		c.env.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return portalResp{status: res.StatusCode, header: res.Header, body: b}
}

// must fails the test unless the response has status want, and returns
// its JSON object (nil for an empty body).
func (c *portalClient) must(r portalResp, want int) map[string]any {
	c.env.t.Helper()
	if r.status != want {
		c.env.t.Fatalf("status %d, want %d: %s", r.status, want, r.body)
	}
	if len(bytes.TrimSpace(r.body)) == 0 {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(r.body, &m); err != nil {
		return nil
	}
	return m
}

// remember stores the Me of a login/signup answer and its CSRF token.
func (c *portalClient) remember(me map[string]any) {
	c.me = me
	if tok, _ := me["csrfToken"].(string); tok != "" {
		c.csrf = tok
	}
}

// outboxCode returns the latest one-time code the dev outbox holds for
// mobile (canonical or any input form), waiting briefly for it.
func (e *portalEnv) outboxCode(mobile string) string {
	e.t.Helper()
	c := e.newClient()
	deadline := time.Now().Add(5 * time.Second)
	for {
		r := c.do(http.MethodGet, "/_dev/outbox?mobile="+url.QueryEscape(mobile), nil)
		if r.status == http.StatusOK {
			for _, it := range listOf(r.json(e.t), "items") {
				if body, _ := it["body"].(string); body != "" {
					if code := firstDigits(body, 5); code != "" {
						return code
					}
				}
			}
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("no one-time code in the dev outbox for %s (status %d: %s)", mobile, r.status, r.body)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// signup creates a user and its account through the API (startOtp → dev
// outbox → signup) and returns the logged-in client.
func (e *portalEnv) signup(mobile, name, accountType string) *portalClient {
	e.t.Helper()
	c := e.newClient()
	ch := c.must(c.do(http.MethodPost, "/auth/otp", map[string]any{"mobile": mobile, "purpose": "signup"}), http.StatusAccepted)
	code := e.outboxCode(mobile)
	me := c.must(c.do(http.MethodPost, "/auth/signup", map[string]any{
		"challengeId": ch["challengeId"], "code": code, "name": name, "password": "Strong-Pass-1404!",
		"accountType": accountType, "acceptTerms": true,
	}), http.StatusCreated)
	c.remember(me)
	return c
}

// tenantID is the active account of a logged-in client.
func (c *portalClient) tenantID() string {
	acc, _ := c.me["account"].(map[string]any)
	id, _ := acc["id"].(string)
	return id
}

// listOf returns m[key] as a list of objects.
func listOf(m map[string]any, key string) []map[string]any {
	raw, _ := m[key].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, v := range raw {
		if o, ok := v.(map[string]any); ok {
			out = append(out, o)
		}
	}
	return out
}

// firstDigits returns the first run of exactly n ASCII or Persian digits
// in s.
func firstDigits(s string, n int) string {
	var run []rune
	flush := func() string {
		if len(run) == n {
			return string(run)
		}
		run = run[:0]
		return ""
	}
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			run = append(run, r)
		case r >= '۰' && r <= '۹':
			run = append(run, '0'+(r-'۰'))
		default:
			if c := flush(); c != "" {
				return c
			}
		}
	}
	return flush()
}

// mustContainNone fails when body contains any of needles (cross-tenant
// leak check).
func mustContainNone(t *testing.T, what string, body []byte, needles []string) {
	t.Helper()
	s := string(body)
	for _, n := range needles {
		if n != "" && strings.Contains(s, n) {
			t.Errorf("%s: response contains another account's value %q", what, n)
		}
	}
}
