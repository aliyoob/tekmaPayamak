package adminapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/app"
	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/secretbox"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/providers/fake"
	"tekmapayamak/internal/settings"
)

// coveredOps records every core.yaml operation an integration test called
// (see TestAllOperationsCovered).
var coveredOps sync.Map

// testEnv is one Admin API on a fresh database.
type testEnv struct {
	t     *testing.T
	app   *app.App
	srv   *Server
	http  *httptest.Server
	clock *clock.Fake
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	pool := dbtest.New(t)
	key, err := secretbox.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	box, err := secretbox.Parse("k1:"+key, "k1")
	if err != nil {
		t.Fatal(err)
	}
	clk := clock.NewFake(time.Now().UTC().Truncate(time.Second))
	log := slog.New(slog.DiscardHandler)
	reg := providers.NewRegistry()
	a := &app.App{
		Process: app.ProcessAPI,
		Cfg: config.Config{Env: config.EnvTest, ProviderHTTPTimeout: 5 * time.Second,
			ProviderBaseURLAllowlist: []string{"http://127.0.0.1:18084"}},
		Log:       log,
		DB:        pool,
		Box:       box,
		Clock:     clk,
		Providers: reg,
	}
	a.FakeProviders = fake.Register(reg)
	registerStubKinds(reg)
	a.ProviderManager = providers.NewManager(reg, providers.FactoryDeps{Log: log, Clock: clk}, false)
	srv, err := NewServer(a)
	if err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()
	rec := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if route, _ := srv.spec.find(r); route != nil {
			coveredOps.Store(goOpName(route.Operation.OperationID), true)
		}
		h.ServeHTTP(w, r)
	})
	ts := httptest.NewServer(rec)
	t.Cleanup(ts.Close)
	return &testEnv{t: t, app: a, srv: srv, http: ts, clock: clk}
}

// client is a browser-like client with a cookie jar and the CSRF token.
type client struct {
	env   *testEnv
	hc    *http.Client
	csrf  string
	admin map[string]any
}

func (e *testEnv) newClient() *client {
	jar, _ := cookiejar.New(nil)
	return &client{env: e, hc: &http.Client{Jar: jar}}
}

type resp struct {
	status int
	header http.Header
	body   []byte
}

func (r resp) json(t *testing.T) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(r.body, &m); err != nil {
		t.Fatalf("decode %s: %v", r.body, err)
	}
	return m
}

func (r resp) code(t *testing.T) string {
	t.Helper()
	m := r.json(t)
	c, _ := m["code"].(string)
	return c
}

func (c *client) do(method, path string, body any, hdr ...string) resp {
	c.env.t.Helper()
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		rd = strings.NewReader(b)
	case []byte:
		rd = bytes.NewReader(b)
	default:
		raw, err := json.Marshal(b)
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
	if c.csrf != "" {
		req.Header.Set(CSRFHeader, c.csrf)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	return c.send(req)
}

func (c *client) send(req *http.Request) resp {
	c.env.t.Helper()
	res, err := c.hc.Do(req)
	if err != nil {
		c.env.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return resp{status: res.StatusCode, header: res.Header, body: b}
}

// upload posts a multipart form with one file and extra fields.
func (c *client) upload(path, fileName string, content []byte, fields map[string]string) resp {
	c.env.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	fw, _ := mw.CreateFormFile("file", fileName)
	_, _ = fw.Write(content)
	_ = mw.Close()
	req, _ := http.NewRequest(http.MethodPost, c.env.http.URL+basePath+path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if c.csrf != "" {
		req.Header.Set(CSRFHeader, c.csrf)
	}
	return c.send(req)
}

func (c *client) mustStatus(r resp, want int) map[string]any {
	c.env.t.Helper()
	if r.status != want {
		c.env.t.Fatalf("status %d, want %d: %s", r.status, want, r.body)
	}
	if len(r.body) == 0 {
		return nil
	}
	var m map[string]any
	_ = json.Unmarshal(r.body, &m)
	return m
}

// login runs password → TOTP when the account needs it (enrolling when
// required by settings) and stores the CSRF token. It returns the TOTP
// secret ("" when the admin has no TOTP).
func (c *client) login(identifier, password, totpSecret string) string {
	t := c.env.t
	t.Helper()
	ch := c.mustStatus(c.do("POST", "/auth/login", map[string]any{"identifier": identifier, "password": password}), 200)
	if ch["next"] == "done" {
		me := ch["me"].(map[string]any)
		c.csrf = me["csrfToken"].(string)
		c.admin = me["admin"].(map[string]any)
		return ""
	}
	id := ch["challengeId"].(string)
	if ch["next"] == "totp_enroll" {
		en := c.mustStatus(c.do("POST", "/auth/totp/enroll", map[string]any{"challengeId": id}), 200)
		totpSecret = en["secret"].(string)
	}
	// Each code works once: move to a fresh step.
	c.env.clock.Advance(31 * time.Second)
	code, err := iam.TOTPCode(totpSecret, iam.TOTPStep(c.env.clock.Now()))
	if err != nil {
		t.Fatal(err)
	}
	me := c.mustStatus(c.do("POST", "/auth/totp/verify", map[string]any{"challengeId": id, "code": code}), 200)
	c.csrf = me["csrfToken"].(string)
	c.admin = me["admin"].(map[string]any)
	return totpSecret
}

// adminUser is a logged-in admin client with its credentials.
type adminUser struct {
	*client
	id, email, password, totp string
}

// bootstrapAdmin creates an admin with roles directly through iam, logs in,
// changes the temporary password and returns the ready client.
func (e *testEnv) bootstrapAdmin(email string, roles ...iam.Role) *adminUser {
	e.t.Helper()
	if len(roles) == 0 {
		roles = []iam.Role{iam.RoleSuperAdmin}
	}
	a, tp, err := e.srv.iam.CreateAdmin(context.Background(), iam.CreateAdminInput{Name: "Admin " + email, Email: email, Roles: roles}, "")
	if err != nil {
		e.t.Fatal(err)
	}
	return e.loginAndSetPassword(a.ID, email, tp.Password)
}

func (e *testEnv) loginAndSetPassword(id, email, temp string) *adminUser {
	e.t.Helper()
	c := e.newClient()
	secret := c.login(email, temp, "")
	pw := "Str0ng-pass-" + strings.ReplaceAll(id[:8], "-", "")
	c.mustStatus(c.do("POST", "/auth/password", map[string]any{"currentPassword": temp, "newPassword": pw}), 204)
	return &adminUser{client: c, id: id, email: email, password: pw, totp: secret}
}

// pathEsc escapes a path segment.
func pathEsc(s string) string { return url.PathEscape(s) }

// stubAdapter stands in for the PishgamRayan and SMPP adapters, which other
// sessions own: it only lets core's config handling and placement rules be
// tested.
type stubAdapter struct{ kind providers.Kind }

func (a stubAdapter) Kind() providers.Kind { return a.kind }

// registerStubKinds registers pishgamrayan_ws (any process, checks
// baseUrl/timeoutSeconds keys) and smpp (gateway only).
func registerStubKinds(reg *providers.Registry) {
	type pishgamCfg struct {
		BaseURL        string `json:"baseUrl,omitempty"`
		TimeoutSeconds int    `json:"timeoutSeconds,omitempty"`
	}
	type smppCfg struct {
		Host       string `json:"host"`
		Port       int    `json:"port,omitempty"`
		SystemID   string `json:"systemId"`
		SystemType string `json:"systemType,omitempty"`
		BindType   string `json:"bindType,omitempty"`
		Binds      int    `json:"binds,omitempty"`
	}
	pcheck := func(raw json.RawMessage) error {
		var c pishgamCfg
		if err := providers.DecodeConfig(raw, providers.KindPishgamWS, &c); err != nil {
			return err
		}
		if c.TimeoutSeconds < 0 || c.TimeoutSeconds > 60 {
			return errors.New("timeoutSeconds must be 1..60")
		}
		return nil
	}
	reg.Register(providers.KindPishgamWS, providers.PlacementAnyProcess,
		func(acc providers.Account, _ providers.FactoryDeps) (providers.Adapter, error) {
			return stubAdapter{kind: providers.KindPishgamWS}, pcheck(acc.Config)
		}, providers.WithConfigCheck(pcheck))
	scheck := func(raw json.RawMessage) error {
		var c smppCfg
		return providers.DecodeConfig(raw, providers.KindSMPP, &c)
	}
	reg.Register(providers.KindSMPP, providers.PlacementGateway,
		func(providers.Account, providers.FactoryDeps) (providers.Adapter, error) {
			return stubAdapter{kind: providers.KindSMPP}, nil
		}, providers.WithConfigCheck(scheck))
}

// requireTOTP turns the requireAdminTotp setting on or off directly in the
// database (no admin needed).
func (e *testEnv) requireTOTP(on bool) {
	e.t.Helper()
	ctx := context.Background()
	err := db.WithTx(ctx, e.app.DB, func(tx pgx.Tx) error {
		st, err := settings.Load(ctx, tx)
		if err != nil {
			return err
		}
		st.RequireAdminTOTP = on
		return settings.NewStore(e.clock).Save(ctx, tx, st, "")
	})
	if err != nil {
		e.t.Fatal(err)
	}
}

// enableOwnTOTP turns two-step verification on for the logged-in client
// through /auth/totp/setup and /auth/totp/confirm and returns the secret.
func (c *client) enableOwnTOTP() string {
	c.env.t.Helper()
	en := c.mustStatus(c.do("POST", "/auth/totp/setup", nil), 200)
	secret := en["secret"].(string)
	c.env.clock.Advance(31 * time.Second)
	code, err := iam.TOTPCode(secret, iam.TOTPStep(c.env.clock.Now()))
	if err != nil {
		c.env.t.Fatal(err)
	}
	c.mustStatus(c.do("POST", "/auth/totp/confirm", map[string]any{"code": code}), 204)
	return secret
}
