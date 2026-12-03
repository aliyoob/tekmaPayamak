package kycadmin

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/kyc"
	kycfake "tekmapayamak/internal/kyc/fake"
	"tekmapayamak/internal/notify"
	"tekmapayamak/internal/payments"
	payfake "tekmapayamak/internal/payments/fake"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/jobs"
	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/platform/secretbox"
)

// otpStub accepts 12345 for any challenge it started.
type otpStub struct{ mobiles map[string]string }

func (o *otpStub) Start(_ context.Context, _ notify.Purpose, msisdn, _ string, _ bool) (notify.Challenge, error) {
	id := ids.NewString()
	o.mobiles[id] = msisdn
	return notify.Challenge{ID: id, ExpiresIn: time.Minute, CodeLength: 5}, nil
}

func (o *otpStub) Verify(_ context.Context, id string, _ notify.Purpose, code string) (string, error) {
	if code != "12345" {
		return "", notify.ErrInvalidCode
	}
	return o.mobiles[id], nil
}

type adminEnv struct {
	t     *testing.T
	pool  *pgxpool.Pool
	kyc   *kyc.Service
	pay   *payments.Service
	gw    *payfake.Gateway
	base  string
	perms []iam.Permission
	admin string
}

func newAdminEnv(t *testing.T) *adminEnv {
	t.Helper()
	pool := dbtest.New(t)
	key, _ := secretbox.GenerateKey()
	box, _ := secretbox.Parse("k1:"+key, "k1")
	log := slog.New(slog.DiscardHandler)
	jc, err := jobs.NewInsertOnly(pool, log)
	if err != nil {
		t.Fatal(err)
	}
	clk := clock.System{}
	e := &adminEnv{t: t, pool: pool, perms: iam.PermissionsFor(iam.RoleSuperAdmin), admin: ids.NewString()}
	otp := &otpStub{mobiles: map[string]string{}}
	e.kyc = kyc.New(kyc.Deps{DB: pool, Box: box, Clock: clk, Log: log, Jobs: jc, Inquirer: kycfake.New(clk),
		OTP: func() notify.OTP { return otp }})
	e.gw = payfake.New(pool, clk, "http://portal.test")
	e.pay = payments.New(payments.Deps{DB: pool, Box: box, Clock: clk, Log: log, Gateway: e.gw, PortalOrigin: "http://portal.test",
		Buyer: func(ctx context.Context, q db.Querier, tenantID string) (payments.Party, error) {
			b, err := e.kyc.Buyer(ctx, q, tenantID)
			return payments.Party{Name: b.Name, NationalID: b.NationalID}, err
		}})
	srv := &Server{KYC: e.kyc, Payments: e.pay, DB: pool, Log: log}
	r := chi.NewRouter()
	r.Route("/admin/v1", func(r chi.Router) {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if e.perms == nil {
					next.ServeHTTP(w, r)
					return
				}
				ctx := iam.WithAdmin(r.Context(), iam.AdminPrincipal{ID: e.admin, Name: "Reviewer", Permissions: e.perms})
				ctx = audit.WithActor(ctx, audit.Actor{Type: audit.ActorAdmin, ID: e.admin, Name: "Reviewer"})
				next.ServeHTTP(w, r.WithContext(ctx))
			})
		})
		srv.Mount(r)
	})
	ts := httptest.NewServer(r)
	t.Cleanup(ts.Close)
	e.base = ts.URL + "/admin/v1"
	return e
}

type adminResp struct {
	status int
	header http.Header
	body   []byte
}

func (r adminResp) json(t *testing.T) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(r.body, &m); err != nil {
		t.Fatalf("decode %s: %v", r.body, err)
	}
	return m
}

func (r adminResp) code() string {
	var m map[string]any
	_ = json.Unmarshal(r.body, &m)
	c, _ := m["code"].(string)
	return c
}

func (e *adminEnv) do(method, path string, body any) adminResp {
	e.t.Helper()
	var rd io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, e.base+path, rd)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return adminResp{status: res.StatusCode, header: res.Header, body: b}
}

func (e *adminEnv) must(r adminResp, status int) map[string]any {
	e.t.Helper()
	if r.status != status {
		e.t.Fatalf("status %d, want %d: %s", r.status, status, r.body)
	}
	if len(r.body) == 0 || r.body[0] != '{' {
		return nil
	}
	return r.json(e.t)
}

func (e *adminEnv) tenant(typ, mobile string) string {
	e.t.Helper()
	id := ids.NewString()
	if _, err := e.pool.Exec(context.Background(), `INSERT INTO tenants (id, name, type, contact_mobile, created_at, updated_at)
		VALUES ($1, 'حساب', $2, $3, now() - interval '400 days', now())`, id, typ, mobile); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *adminEnv) runChecks(tenantID string) {
	e.t.Helper()
	rows, _ := e.pool.Query(context.Background(), `SELECT id::text FROM kyc_subjects WHERE tenant_id = $1 AND status = 'checking'`, tenantID)
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(ids) == 0 {
		e.t.Fatalf("no checking subject (%v)", err)
	}
	for _, id := range ids {
		if err := e.kyc.RunCheck(context.Background(), id, false); err != nil {
			e.t.Fatal(err)
		}
	}
}

func (e *adminEnv) person(tenantID, code, birth string) {
	e.t.Helper()
	if _, err := e.kyc.SubmitPerson(context.Background(), kyc.PersonInput{TenantID: tenantID, UserID: ids.NewString(), NationalCode: code,
		BirthDate: birth, PostalCode: "1234567890", IP: "198.51.100.4"}); err != nil {
		e.t.Fatal(err)
	}
	e.runChecks(tenantID)
}

func (e *adminEnv) upload(tenantID string, types ...string) []kyc.Document {
	e.t.Helper()
	var out []kyc.Document
	for _, typ := range types {
		d, err := e.kyc.UploadDocument(context.Background(), tenantID, ids.NewString(), typ, kyc.File{Name: typ + ".jpg", Content: jpeg})
		if err != nil {
			e.t.Fatal(err)
		}
		out = append(out, d)
	}
	return out
}

var jpeg = []byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00")

func TestAdminKYCRoutes(t *testing.T) {
	e := newAdminEnv(t)
	ctx := context.Background()
	tid := e.tenant("individual", "989121234501")
	e.person(tid, "0012345679", "1370/05/13") // Shahkar mismatch → pending
	docs := e.upload(tid, kyc.DocNationalCard, kyc.DocSelfie)
	if _, err := e.kyc.SubmitReview(ctx, tid, ""); err != nil {
		t.Fatal(err)
	}

	// Authorization: no admin → 401; missing permission → 403.
	perms := e.perms
	e.perms = nil
	if r := e.do(http.MethodGet, "/kyc/cases", nil); r.status != 401 {
		t.Fatalf("no admin: %d", r.status)
	}
	e.perms = []iam.Permission{iam.PermTenantsRead}
	if r := e.do(http.MethodGet, "/kyc/cases", nil); r.status != 403 || r.code() != "forbidden" {
		t.Fatalf("without tenants.kyc: %d %s", r.status, r.body)
	}
	e.perms = []iam.Permission{iam.PermTenantsKYC}
	if r := e.do(http.MethodPost, "/kyc/cases/"+tid+"/decision", map[string]any{"decision": "approve", "level": 1}); r.status != 403 {
		t.Fatalf("decide without kyc.review: %d", r.status)
	}
	if r := e.do(http.MethodGet, "/kyc/cases/"+tid+"/export", nil); r.status != 403 {
		t.Fatalf("export without kyc.export: %d", r.status)
	}
	e.perms = perms

	// Queue and case.
	page := e.must(e.do(http.MethodGet, "/kyc/cases", nil), 200)
	items := page["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("queue = %v", page)
	}
	sum := items[0].(map[string]any)
	if sum["tenantId"] != tid || sum["kycStatus"] != "pending" || sum["reviewRequested"] != true || sum["reviewLevel"] != 1.0 ||
		sum["reason"] != nil && sum["reason"] != "shahkar_mismatch" {
		t.Fatalf("summary = %v", sum)
	}
	if r := e.do(http.MethodGet, "/kyc/cases?status=verified", nil); len(r.json(t)["items"].([]any)) != 0 {
		t.Fatalf("verified filter = %s", r.body)
	}
	if r := e.do(http.MethodGet, "/kyc/cases?status=bogus", nil); r.status != 400 {
		t.Fatalf("bad filter: %d", r.status)
	}
	c := e.must(e.do(http.MethodGet, "/kyc/cases/"+tid, nil), 200)
	p := c["person"].(map[string]any)
	if p["nationalCode"] != "0012345679" || p["birthDate"] != "1370/05/13" || len(c["checks"].([]any)) != 3 ||
		len(c["documents"].([]any)) != 2 || len(c["consents"].([]any)) != 1 || len(c["history"].([]any)) == 0 {
		t.Fatalf("case = %v", c)
	}
	if r := e.do(http.MethodGet, "/kyc/cases/"+ids.NewString(), nil); r.status != 404 {
		t.Fatalf("unknown case: %d", r.status)
	}

	// Document viewer: inline, its own type, never sniffed.
	r := e.do(http.MethodGet, "/kyc/cases/"+tid+"/documents/"+docs[0].ID+"/content", nil)
	if r.status != 200 || r.header.Get("Content-Type") != "image/jpeg" || !strings.HasPrefix(r.header.Get("Content-Disposition"), "inline") ||
		r.header.Get("X-Content-Type-Options") != "nosniff" || !bytes.Equal(r.body, jpeg) {
		t.Fatalf("content %d %v", r.status, r.header)
	}
	other := e.tenant("individual", "989121234502")
	if r := e.do(http.MethodGet, "/kyc/cases/"+other+"/documents/"+docs[0].ID+"/content", nil); r.status != 404 {
		t.Fatalf("document of another account: %d", r.status)
	}

	// Document review.
	if r := e.do(http.MethodPost, "/kyc/cases/"+tid+"/documents/"+docs[0].ID+"/review", map[string]any{"decision": "reject"}); r.status != 422 {
		t.Fatalf("reject without reason: %d %s", r.status, r.body)
	}
	d := e.must(e.do(http.MethodPost, "/kyc/cases/"+tid+"/documents/"+docs[0].ID+"/review", map[string]any{"decision": "accept"}), 200)
	if d["status"] != "accepted" {
		t.Fatalf("accepted = %v", d)
	}
	if r := e.do(http.MethodPost, "/kyc/cases/"+tid+"/documents/"+docs[0].ID+"/review", map[string]any{"decision": "accept"}); r.status != 409 ||
		r.code() != "already_decided" {
		t.Fatalf("review twice: %d %s", r.status, r.body)
	}

	// Decision.
	if r := e.do(http.MethodPost, "/kyc/cases/"+tid+"/decision", map[string]any{"decision": "approve"}); r.status != 422 {
		t.Fatalf("approve without level: %d", r.status)
	}
	if r := e.do(http.MethodPost, "/kyc/cases/"+tid+"/decision", map[string]any{"decision": "approve", "level": 2}); r.status != 409 ||
		r.code() != "kyc_incomplete" || !strings.Contains(string(r.body), "commitment") {
		t.Fatalf("level 2 without commitment: %d %s", r.status, r.body)
	}
	res := e.must(e.do(http.MethodPost, "/kyc/cases/"+tid+"/decision", map[string]any{"decision": "approve", "level": 1, "note": "مدارک خوانا"}), 200)
	if res["kycLevel"] != 1.0 || res["kycStatus"] != "verified" || res["awaitingSecondApproval"] != false {
		t.Fatalf("approve = %v", res)
	}
	if r := e.do(http.MethodPost, "/kyc/cases/"+tid+"/decision", map[string]any{"decision": "approve", "level": 1}); r.status != 409 ||
		r.code() != "invalid_kyc_transition" {
		t.Fatalf("approve twice: %d %s", r.status, r.body)
	}
	exp := e.must(e.do(http.MethodGet, "/kyc/cases/"+tid+"/export", nil), 200)
	if exp["case"].(map[string]any)["person"].(map[string]any)["nationalCode"] != "0012345679" || exp["sending"] == nil {
		t.Fatalf("export = %v", exp)
	}
	var views int
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id = $1 AND action IN ('kyc.case_view', 'kyc.document_view',
		'kyc.export')`, tid).Scan(&views)
	if views != 3 {
		t.Errorf("audited views = %d", views)
	}

	// Reject another case.
	rej := e.tenant("individual", "989121234503")
	e.person(rej, "0023456787", "1370/05/13")
	if r := e.do(http.MethodPost, "/kyc/cases/"+rej+"/decision", map[string]any{"decision": "reject"}); r.status != 422 {
		t.Fatalf("reject without reason: %d", r.status)
	}
	res = e.must(e.do(http.MethodPost, "/kyc/cases/"+rej+"/decision", map[string]any{"decision": "reject", "reason": "name_mismatch"}), 200)
	if res["kycStatus"] != "rejected" {
		t.Fatalf("reject = %v", res)
	}
}

func TestAdminCompanyFourEyesAndPayments(t *testing.T) {
	e := newAdminEnv(t)
	ctx := context.Background()
	co := e.tenant("company", "989121234511")
	e.person(co, "0034567895", "1370/05/20")
	if _, err := e.kyc.SubmitCompany(ctx, kyc.CompanyInput{TenantID: co, NationalID: "10100000137"}); err != nil {
		t.Fatal(err)
	}
	e.runChecks(co) // not a signatory
	ch, err := e.kyc.StartCommitment(ctx, co, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.kyc.AcceptCommitment(ctx, kyc.CommitmentInput{TenantID: co, ChallengeID: ch.ID, Code: "12345"}); err != nil {
		t.Fatal(err)
	}
	e.upload(co, kyc.DocNationalCard, kyc.DocSelfie, kyc.DocOfficialGazette, kyc.DocLetterheadIntroduction)
	if _, err := e.kyc.SubmitReview(ctx, co, ""); err != nil {
		t.Fatal(err)
	}
	if r := e.do(http.MethodGet, "/kyc/cases?status=in_review&accountType=company", nil); len(r.json(t)["items"].([]any)) != 1 {
		t.Fatalf("in review = %s", r.body)
	}
	res := e.must(e.do(http.MethodPost, "/kyc/cases/"+co+"/decision", map[string]any{"decision": "approve", "level": 2}), 200)
	if res["awaitingSecondApproval"] != true || res["kycLevel"] != 1.0 {
		t.Fatalf("first approval = %v", res)
	}
	if r := e.do(http.MethodPost, "/kyc/cases/"+co+"/decision", map[string]any{"decision": "approve", "level": 2}); r.status != 409 ||
		r.code() != "four_eyes_violation" {
		t.Fatalf("same admin twice: %d %s", r.status, r.body)
	}
	sum := e.must(e.do(http.MethodGet, "/kyc/cases/"+co, nil), 200)["summary"].(map[string]any)
	if sum["firstApprovalBy"] != e.admin {
		t.Fatalf("firstApprovalBy = %v", sum["firstApprovalBy"])
	}
	e.admin = ids.NewString()
	res = e.must(e.do(http.MethodPost, "/kyc/cases/"+co+"/decision", map[string]any{"decision": "approve", "level": 2}), 200)
	if res["awaitingSecondApproval"] != false || res["kycLevel"] != 2.0 {
		t.Fatalf("second approval = %v", res)
	}

	// Liveness recording of a level-1 account.
	ind := e.tenant("individual", "989121234512")
	e.person(ind, "0045678901", "1370/05/20")
	sess, err := e.kyc.StartLiveness(ctx, ind, "")
	if err != nil {
		t.Fatal(err)
	}
	webm := []byte("\x1a\x45\xdf\xa3\x9f\x42\x86\x81\x01webm")
	if _, err := e.kyc.CompleteLiveness(ctx, ind, sess.ID, kyc.File{Content: webm}); err != nil {
		t.Fatal(err)
	}
	r := e.do(http.MethodGet, "/kyc/cases/"+ind+"/liveness/"+sess.ID+"/media", nil)
	if r.status != 200 || r.header.Get("Content-Type") != "video/webm" || !bytes.Equal(r.body, webm) {
		t.Fatalf("liveness media %d %v", r.status, r.header)
	}
	if r := e.do(http.MethodGet, "/kyc/cases/"+co+"/liveness/"+sess.ID+"/media", nil); r.status != 404 {
		t.Fatalf("media of another account: %d", r.status)
	}

	// Online payments.
	p, err := e.pay.Create(ctx, payments.CreateInput{TenantID: ind, Amount: money.Rial(1_000_000), IdempotencyKey: "admin-pay-1"})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := e.gw.SessionOf(ctx, p.ID)
	if _, err := e.gw.Complete(ctx, s.Token, payfake.OutcomePaid, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pay.Verify(ctx, ind, p.ID); err != nil {
		t.Fatal(err)
	}
	list := e.must(e.do(http.MethodGet, "/online-payments?tenantId="+ind+"&status=paid", nil), 200)
	if items := list["items"].([]any); len(items) != 1 || items[0].(map[string]any)["invoiceId"] == nil {
		t.Fatalf("payments = %v", list)
	}
	got := e.must(e.do(http.MethodGet, "/online-payments/"+p.ID, nil), 200)
	if got["status"] != "paid" || got["tenantId"] != ind || got["amount"] != 1000000.0 {
		t.Fatalf("payment = %v", got)
	}
	if r := e.do(http.MethodGet, "/online-payments/"+ids.NewString(), nil); r.status != 404 {
		t.Fatalf("unknown payment: %d", r.status)
	}
	e.perms = []iam.Permission{iam.PermTenantsKYC}
	if r := e.do(http.MethodGet, "/online-payments", nil); r.status != 403 {
		t.Fatalf("payments without wallet.read: %d", r.status)
	}
}
