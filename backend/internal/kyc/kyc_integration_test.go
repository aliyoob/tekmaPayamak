package kyc_test

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/kyc"
	"tekmapayamak/internal/kyc/fake"
	"tekmapayamak/internal/notify"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/jobs"
	"tekmapayamak/internal/platform/secretbox"
	"tekmapayamak/internal/tenant"
)

// recorder is a notify.Notifier keeping the events.
type recorder struct {
	mu     sync.Mutex
	events []notify.Event
}

func (r *recorder) Notify(_ context.Context, _ pgx.Tx, e notify.Event) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, e)
	return nil
}

func (r *recorder) kinds(tenantID string) []notify.Kind {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []notify.Kind
	for _, e := range r.events {
		if e.TenantID == tenantID {
			out = append(out, e.Kind)
		}
	}
	return out
}

// otpStub accepts code 12345 for the mobile it was started for.
type otpStub struct {
	mu      sync.Mutex
	started map[string]string
}

func (o *otpStub) Start(_ context.Context, purpose notify.Purpose, msisdn, _ string, _ bool) (notify.Challenge, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	id := ids.NewString()
	o.started[id] = string(purpose) + "|" + msisdn
	return notify.Challenge{ID: id, ExpiresIn: 2 * time.Minute, ResendIn: time.Minute, CodeLength: 5}, nil
}

func (o *otpStub) Verify(_ context.Context, id string, purpose notify.Purpose, code string) (string, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	v, ok := o.started[id]
	if !ok {
		return "", notify.ErrChallengeExpired
	}
	if code != "12345" {
		return "", notify.ErrInvalidCode
	}
	p, m, _ := cut(v)
	if p != string(purpose) {
		return "", notify.ErrChallengeExpired
	}
	delete(o.started, id)
	return m, nil
}

func cut(s string) (string, string, bool) {
	for i := range len(s) {
		if s[i] == '|' {
			return s[:i], s[i+1:], true
		}
	}
	return s, "", false
}

type env struct {
	t     *testing.T
	pool  *pgxpool.Pool
	svc   *kyc.Service
	fake  *fake.Provider
	notes *recorder
	otp   *otpStub
	clock *clock.Fake
}

func newEnv(t *testing.T, withInquirer bool) *env {
	t.Helper()
	pool := dbtest.New(t)
	key, _ := secretbox.GenerateKey()
	box, err := secretbox.Parse("k1:"+key, "k1")
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	jc, err := jobs.NewInsertOnly(pool, log)
	if err != nil {
		t.Fatal(err)
	}
	clk := clock.NewFake(time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC))
	e := &env{t: t, pool: pool, fake: fake.New(clk), notes: &recorder{}, otp: &otpStub{started: map[string]string{}}, clock: clk}
	var inq kyc.Inquirer
	if withInquirer {
		inq = e.fake
	}
	e.svc = kyc.New(kyc.Deps{DB: pool, Box: box, Clock: clk, Log: log, Jobs: jc, Inquirer: inq, Notifier: e.notes,
		OTP: func() notify.OTP { return e.otp }})
	return e
}

func (e *env) tenant(typ tenant.Type, mobile string) string {
	e.t.Helper()
	id := ids.NewString()
	if _, err := e.pool.Exec(context.Background(), `INSERT INTO tenants (id, name, type, contact_mobile, created_at, updated_at)
		VALUES ($1, 'حساب آزمایشی', $2, $3, $4, $4)`, id, string(typ), mobile, e.clock.Now()); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *env) record(id string) tenant.Record {
	e.t.Helper()
	r, err := tenant.ReadRecord(context.Background(), e.pool, id)
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

// pendingSubjects returns the ids of the subjects waiting for checks.
func (e *env) checking(tenantID string) []string {
	e.t.Helper()
	rows, err := e.pool.Query(context.Background(), `SELECT id::text FROM kyc_subjects WHERE tenant_id = $1 AND status = 'checking'`, tenantID)
	if err != nil {
		e.t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		e.t.Fatal(err)
	}
	return out
}

// runChecks runs the checks of every waiting subject (as the kyc.check job).
func (e *env) runChecks(tenantID string) {
	e.t.Helper()
	ids := e.checking(tenantID)
	if len(ids) == 0 {
		e.t.Fatal("no subject is checking")
	}
	for _, id := range ids {
		if err := e.svc.RunCheck(context.Background(), id, false); err != nil {
			e.t.Fatalf("RunCheck: %v", err)
		}
	}
}

func (e *env) state(tenantID string) kyc.State {
	e.t.Helper()
	st, err := e.svc.State(context.Background(), tenantID)
	if err != nil {
		e.t.Fatal(err)
	}
	return st
}

func (e *env) jobCount(tenantID string) int {
	var n int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM river_job WHERE kind = 'kyc.check' AND args->>'subjectId' IN
		(SELECT id::text FROM kyc_subjects WHERE tenant_id = $1)`, tenantID).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func person(tenantID, code, birth string) kyc.PersonInput {
	return kyc.PersonInput{TenantID: tenantID, UserID: ids.NewString(), NationalCode: code, BirthDate: birth, PostalCode: "1234567890",
		IP: "198.51.100.7", UserAgent: "test"}
}

var jpeg = []byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00")

func stepStatus(st kyc.State, key kyc.StepKey, level int) kyc.StepStatus {
	for _, s := range st.Steps {
		if s.Key == key && s.Level == level {
			return s.Status
		}
	}
	return ""
}

func TestPersonFlowPass(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	tid := e.tenant(tenant.TypeIndividual, "989121234567")

	// Validation before anything is stored.
	for _, tc := range []struct {
		in   kyc.PersonInput
		want error
	}{
		{person(tid, "0012345678", "1370/05/20"), kyc.ErrInvalidNationalCode},
		{person(tid, "0012345679", "1370/13/20"), kyc.ErrInvalidBirthDate},
		{person(tid, "0012345679", "1395/05/20"), kyc.ErrUnderAge},
	} {
		if _, err := e.svc.SubmitPerson(ctx, tc.in); !errors.Is(err, tc.want) {
			t.Errorf("SubmitPerson = %v, want %v", err, tc.want)
		}
	}

	st, err := e.svc.SubmitPerson(ctx, person(tid, "۰۰۱۲۳۴۵۶۷۹", "1370/05/20"))
	if err != nil {
		t.Fatal(err)
	}
	if st.Status != tenant.KYCChecking || st.AttemptsLeft != 2 || st.Person == nil || st.Person.NationalCodeMasked != "00******79" {
		t.Fatalf("after submit: %+v", st)
	}
	if stepStatus(st, kyc.StepIdentity, 1) != kyc.StepWaiting {
		t.Errorf("identity step = %s", stepStatus(st, kyc.StepIdentity, 1))
	}
	if n := e.jobCount(tid); n != 1 {
		t.Fatalf("kyc.check jobs = %d", n)
	}
	if _, err := e.svc.SubmitPerson(ctx, person(tid, "0012345679", "1370/05/20")); !errors.Is(err, kyc.ErrInProgress) {
		t.Fatalf("second submit while checking = %v", err)
	}
	// The national code is never stored in clear.
	var leaks int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM kyc_subjects WHERE national_code_enc LIKE '%0012345679%'
		OR national_code_hash = '0012345679'`).Scan(&leaks); err != nil || leaks != 0 {
		t.Fatalf("clear national code stored (%d, %v)", leaks, err)
	}

	e.runChecks(tid)
	r := e.record(tid)
	if r.KYCStatus != tenant.KYCVerified || r.KYCLevel != 1 || r.Status != tenant.StatusActive || r.LegalName == "" ||
		r.PostalCode != "1234567890" || r.RegisteredAddress == "" {
		t.Fatalf("tenant after checks: %+v", r)
	}
	st = e.state(tid)
	if st.Person.FullName != r.LegalName || st.Address == nil || st.Address.Province == "" {
		t.Errorf("state person/address: %+v %+v", st.Person, st.Address)
	}
	if !slices.Contains(e.notes.kinds(tid), notify.KindKYCVerified) {
		t.Errorf("notifications = %v", e.notes.kinds(tid))
	}
	// Checks were recorded with their simulated cost; a repeated run is a no-op.
	var n, cost int64
	if err := e.pool.QueryRow(ctx, `SELECT count(*), sum(cost) FROM kyc_checks WHERE tenant_id = $1`, tid).Scan(&n, &cost); err != nil || n != 3 || cost != 57_000 {
		t.Fatalf("checks = %d cost %d (%v)", n, cost, err)
	}
	ids := e.checking(tid)
	if len(ids) != 0 {
		t.Fatalf("still checking: %v", ids)
	}
	if _, err := e.svc.SubmitPerson(ctx, person(tid, "0012345679", "1370/05/20")); !errors.Is(err, kyc.ErrAlreadyVerified) {
		t.Fatalf("submit after verified = %v", err)
	}
	var actions []string
	rows, _ := e.pool.Query(ctx, `SELECT action FROM audit_logs WHERE tenant_id = $1 ORDER BY created_at, id`, tid)
	actions, _ = pgx.CollectRows(rows, pgx.RowTo[string])
	if !slices.Contains(actions, "kyc.person_submit") || !slices.Contains(actions, "kyc.person_result") {
		t.Errorf("audit = %v", actions)
	}

	// Buyer identity for invoices carries the verified national code.
	b, err := e.svc.Buyer(ctx, e.pool, tid)
	if err != nil || b.NationalID != "0012345679" || b.Name != r.LegalName || b.PostalCode != "1234567890" {
		t.Fatalf("buyer = %+v, %v", b, err)
	}
}

func TestPersonFlowShahkarMismatchManualReview(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	tid := e.tenant(tenant.TypeIndividual, "989121234567")
	if _, err := e.svc.SubmitPerson(ctx, person(tid, "0023456787", "1370/05/13")); err != nil {
		t.Fatal(err)
	}
	e.runChecks(tid)
	st := e.state(tid)
	if st.Status != tenant.KYCPending || st.Rejection != kyc.ReasonShahkarMismatch || st.Level != 0 {
		t.Fatalf("state = %+v", st)
	}
	if stepStatus(st, kyc.StepIdentity, 1) != kyc.StepFailed || stepStatus(st, kyc.StepDocuments, 1) != kyc.StepCurrent {
		t.Fatalf("steps = %+v", st.Steps)
	}
	var inc *kyc.IncompleteError
	if _, err := e.svc.SubmitReview(ctx, tid, ""); !errors.As(err, &inc) || !slices.Contains(inc.Missing, "documents.selfie") {
		t.Fatalf("submit without documents = %v", err)
	}
	card, err := e.svc.UploadDocument(ctx, tid, ids.NewString(), kyc.DocNationalCard, kyc.File{Name: "card.jpg", Content: jpeg})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.UploadDocument(ctx, tid, ids.NewString(), kyc.DocSelfie, kyc.File{Name: "selfie.jpg", Content: jpeg}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.UploadDocument(ctx, tid, ids.NewString(), kyc.DocOther, kyc.File{Name: "x.html", Content: []byte("<html>")}); !errors.Is(err, kyc.ErrUnsupportedFile) {
		t.Fatalf("html upload = %v", err)
	}
	st, err = e.svc.SubmitReview(ctx, tid, "")
	if err != nil {
		t.Fatal(err)
	}
	if stepStatus(st, kyc.StepReview, 1) != kyc.StepWaiting {
		t.Fatalf("review step = %+v", st.Steps)
	}
	if _, err := e.svc.SubmitReview(ctx, tid, ""); !errors.Is(err, kyc.ErrInReview) {
		t.Fatalf("second submit = %v", err)
	}
	if err := e.svc.DeleteDocument(ctx, tid, card.ID); !errors.Is(err, kyc.ErrDocumentLocked) {
		t.Fatalf("delete in review = %v", err)
	}

	// The case is in the admin queue.
	cases, _, err := e.svc.ListCases(ctx, kyc.CaseFilter{}, 50, "")
	if err != nil || len(cases) != 1 || cases[0].TenantID != tid || !cases[0].ReviewRequested || cases[0].ReviewLevel != 1 {
		t.Fatalf("queue = %+v, %v", cases, err)
	}
	full, err := e.svc.Case(ctx, tid)
	if err != nil || full.Person == nil || full.Person.NationalCode != "0023456787" || len(full.Checks) != 3 || len(full.Documents) != 2 {
		t.Fatalf("case = %+v, %v", full, err)
	}

	res, err := e.svc.Decide(ctx, kyc.Decision{TenantID: tid, AdminID: ids.NewString(), AdminName: "Reviewer", Approve: true, Level: 1})
	if err != nil || res.Level != 1 || res.Status != tenant.KYCVerified {
		t.Fatalf("approve = %+v, %v", res, err)
	}
	r := e.record(tid)
	if r.KYCLevel != 1 || r.Status != tenant.StatusActive || r.LegalName == "" || r.KYCReviewedBy == "" {
		t.Fatalf("tenant = %+v", r)
	}
	if _, err := e.svc.Decide(ctx, kyc.Decision{TenantID: tid, AdminID: ids.NewString(), Approve: true, Level: 1}); !errors.Is(err, kyc.ErrNothingToDecide) {
		t.Fatalf("approve twice = %v", err)
	}
}

func TestPersonFlowRejectAttemptsAndCache(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	tid := e.tenant(tenant.TypeIndividual, "989121234567")
	if _, err := e.svc.SubmitPerson(ctx, person(tid, "0034567895", "1370/05/14")); err != nil {
		t.Fatal(err)
	}
	e.runChecks(tid)
	st := e.state(tid)
	if st.Status != tenant.KYCRejected || st.Rejection != kyc.ReasonDeceased || stepStatus(st, kyc.StepIdentity, 1) != kyc.StepFailed {
		t.Fatalf("state = %+v", st)
	}
	if !slices.Contains(e.notes.kinds(tid), notify.KindKYCRejected) {
		t.Error("no rejection notification")
	}
	calls := e.fake.Calls(kyc.CheckCivilRegistry)
	// Same input again: the registry answer comes from the cache.
	if _, err := e.svc.SubmitPerson(ctx, person(tid, "0034567895", "1370/05/14")); err != nil {
		t.Fatal(err)
	}
	e.runChecks(tid)
	if got := e.fake.Calls(kyc.CheckCivilRegistry); got != calls {
		t.Errorf("registry calls %d → %d: cache not used", calls, got)
	}
	var cached int
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM kyc_checks WHERE tenant_id = $1 AND cached_from IS NOT NULL`, tid).Scan(&cached)
	if cached == 0 {
		t.Error("no cached check recorded")
	}
	if _, err := e.svc.SubmitPerson(ctx, person(tid, "0034567895", "1370/05/17")); err != nil {
		t.Fatal(err)
	}
	e.runChecks(tid)
	if st := e.state(tid); st.AttemptsLeft != 0 || st.Rejection != kyc.ReasonIdentityMismatch {
		t.Fatal("attempts left after 3")
	}
	var le *kyc.LimitError
	if _, err := e.svc.SubmitPerson(ctx, person(tid, "0034567895", "1370/05/20")); !errors.As(err, &le) || le.Code != kyc.CodeAttemptsExceeded || le.RetryAfter <= 0 {
		t.Fatalf("fourth attempt = %v", err)
	}
	// The same national code from another account is limited too.
	other := e.tenant(tenant.TypeIndividual, "989121234568")
	if _, err := e.svc.SubmitPerson(ctx, person(other, "0034567895", "1370/05/20")); !errors.As(err, &le) {
		t.Fatalf("other account, same code = %v", err)
	}
	e.clock.Advance(25 * time.Hour)
	if _, err := e.svc.SubmitPerson(ctx, person(other, "0034567895", "1370/05/20")); err != nil {
		t.Fatalf("after a day: %v", err)
	}
}

func TestPersonFlowTemporaryError(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	tid := e.tenant(tenant.TypeIndividual, "989121234567")
	if _, err := e.svc.SubmitPerson(ctx, person(tid, "0045678901", "1370/05/15")); err != nil {
		t.Fatal(err)
	}
	id := e.checking(tid)[0]
	err := e.svc.RunCheck(ctx, id, false)
	var ke *kyc.Error
	if !errors.As(err, &ke) || !ke.Temporary() {
		t.Fatalf("RunCheck = %v, want a temporary error", err)
	}
	if st := e.state(tid); st.Status != tenant.KYCChecking {
		t.Fatalf("status after a timeout = %s (never reject on a provider error)", st.Status)
	}
	if err := e.svc.RunCheck(ctx, id, true); err != nil {
		t.Fatalf("final attempt: %v", err)
	}
	st := e.state(tid)
	if st.Status != tenant.KYCPending || st.Rejection != kyc.ReasonProviderUnavailable {
		t.Fatalf("after the last attempt: %+v", st)
	}

	// Day 16: the first call times out, the retry passes.
	t2 := e.tenant(tenant.TypeIndividual, "989121234569")
	if _, err := e.svc.SubmitPerson(ctx, person(t2, "0065432101", "1370/05/16")); err != nil {
		t.Fatal(err)
	}
	id = e.checking(t2)[0]
	if err := e.svc.RunCheck(ctx, id, false); err == nil {
		t.Fatal("first attempt passed")
	}
	if err := e.svc.RunCheck(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	if r := e.record(t2); r.KYCLevel != 1 {
		t.Fatalf("after retry: %+v", r)
	}
}

func TestNoInquirerGoesToManualReview(t *testing.T) {
	e := newEnv(t, false)
	ctx := context.Background()
	tid := e.tenant(tenant.TypeIndividual, "989121234567")
	st, err := e.svc.SubmitPerson(ctx, person(tid, "0012345679", "1370/05/20"))
	if err != nil {
		t.Fatal(err)
	}
	if st.Status != tenant.KYCPending || e.jobCount(tid) != 0 {
		t.Fatalf("state = %+v", st)
	}
	if _, err := e.svc.LookupPostal(ctx, tid, "1234567890"); !errors.Is(err, kyc.ErrInquiryUnavailable) {
		t.Fatalf("postal = %v", err)
	}
	for _, typ := range []string{kyc.DocNationalCard, kyc.DocSelfie} {
		if _, err := e.svc.UploadDocument(ctx, tid, ids.NewString(), typ, kyc.File{Name: "f.jpg", Content: jpeg}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.svc.SubmitReview(ctx, tid, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Decide(ctx, kyc.Decision{TenantID: tid, AdminID: ids.NewString(), Approve: true, Level: 1}); !errors.Is(err, kyc.ErrLegalNameRequired) {
		t.Fatalf("approve without a name = %v", err)
	}
	if _, err := e.svc.Decide(ctx, kyc.Decision{TenantID: tid, AdminID: ids.NewString(), Approve: true, Level: 1, LegalName: "مریم احمدی"}); err != nil {
		t.Fatal(err)
	}
	if r := e.record(tid); r.LegalName != "مریم احمدی" || r.KYCLevel != 1 {
		t.Fatalf("tenant = %+v", r)
	}
	if _, err := e.svc.StartLiveness(ctx, tid, ""); !errors.Is(err, kyc.ErrLivenessUnavailable) {
		t.Fatalf("liveness without provider = %v", err)
	}
}

func verifyLevel1(t *testing.T, e *env, typ tenant.Type, mobile, code string) string {
	t.Helper()
	tid := e.tenant(typ, mobile)
	if _, err := e.svc.SubmitPerson(context.Background(), person(tid, code, "1370/05/20")); err != nil {
		t.Fatal(err)
	}
	e.runChecks(tid)
	if r := e.record(tid); r.KYCLevel != 1 {
		t.Fatalf("level 1 failed: %+v", r)
	}
	return tid
}

func (e *env) signCommitment(tid string) kyc.State {
	e.t.Helper()
	ctx := context.Background()
	ch, err := e.svc.StartCommitment(ctx, tid, "198.51.100.7")
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.svc.AcceptCommitment(ctx, kyc.CommitmentInput{TenantID: tid, ChallengeID: ch.ID, Code: "00000"}); !errors.Is(err, notify.ErrInvalidCode) {
		e.t.Fatalf("wrong code = %v", err)
	}
	st, err := e.svc.AcceptCommitment(ctx, kyc.CommitmentInput{TenantID: tid, ChallengeID: ch.ID, Code: "12345", IP: "198.51.100.7"})
	if err != nil {
		e.t.Fatal(err)
	}
	return st
}

func TestLivenessAndCommitmentLevel2(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	tid := e.tenant(tenant.TypeIndividual, "989121234567")
	if _, err := e.svc.StartLiveness(ctx, tid, ""); !errors.Is(err, kyc.ErrLevel1Required) {
		t.Fatalf("liveness at level 0 = %v", err)
	}
	if _, err := e.svc.StartCommitment(ctx, tid, ""); !errors.Is(err, kyc.ErrLevel1Required) {
		t.Fatalf("commitment at level 0 = %v", err)
	}
	tid = verifyLevel1(t, e, tenant.TypeIndividual, "989121234570", "1234567891")

	sess, err := e.svc.StartLiveness(ctx, tid, "")
	if err != nil || sess.Status != kyc.SessionStarted || sess.Phrase == "" {
		t.Fatalf("start = %+v, %v", sess, err)
	}
	if _, err := e.svc.CompleteLiveness(ctx, tid, sess.ID, kyc.File{Content: []byte("%PDF-1.4")}); !errors.Is(err, kyc.ErrUnsupportedFile) {
		t.Fatalf("pdf as liveness = %v", err)
	}
	other := e.tenant(tenant.TypeIndividual, "989121234571")
	if _, err := e.svc.CompleteLiveness(ctx, other, sess.ID, kyc.File{Content: jpeg}); !errors.Is(err, kyc.ErrNotFound) {
		t.Fatalf("another account's session = %v", err)
	}
	done, err := e.svc.CompleteLiveness(ctx, tid, sess.ID, kyc.File{Name: "v.webm", Content: []byte("\x1a\x45\xdf\xa3\x9f\x42\x86\x81\x01webm")})
	if err != nil || done.Status != kyc.SessionPassed {
		t.Fatalf("complete = %+v, %v", done, err)
	}
	if _, err := e.svc.CompleteLiveness(ctx, tid, sess.ID, kyc.File{Content: jpeg}); !errors.Is(err, kyc.ErrLivenessCompleted) {
		t.Fatalf("complete twice = %v", err)
	}
	if r := e.record(tid); r.KYCLevel != 1 {
		t.Fatal("level 2 before the commitment")
	}
	c, err := e.svc.Commitment(ctx, tid)
	if err != nil || c.Version != kyc.CommitmentVersion || c.Text == "" || !c.SignedAt.IsZero() {
		t.Fatalf("commitment = %+v, %v", c, err)
	}
	st := e.signCommitment(tid)
	if st.Level != 2 || !st.CommitmentSigned || !st.LivenessPassed {
		t.Fatalf("after commitment: %+v", st)
	}
	if _, err := e.svc.StartCommitment(ctx, tid, ""); !errors.Is(err, kyc.ErrCommitmentSigned) {
		t.Fatalf("sign twice = %v", err)
	}
	var consents int
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM kyc_consents WHERE tenant_id = $1 AND kind = 'commitment' AND otp_challenge_id IS NOT NULL`, tid).Scan(&consents)
	if consents != 1 {
		t.Errorf("commitment consents = %d", consents)
	}

	// Expired session → 410.
	t3 := verifyLevel1(t, e, tenant.TypeIndividual, "989121234572", "0087654326")
	s3, err := e.svc.StartLiveness(ctx, t3, "")
	if err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(11 * time.Minute)
	if _, err := e.svc.CompleteLiveness(ctx, t3, s3.ID, kyc.File{Content: jpeg}); !errors.Is(err, kyc.ErrLivenessExpired) {
		t.Fatalf("expired session = %v", err)
	}
}

func TestCompanyFlowSignatoryAndFourEyes(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	ind := verifyLevel1(t, e, tenant.TypeIndividual, "989121234580", "0098765434")
	if _, err := e.svc.SubmitCompany(ctx, kyc.CompanyInput{TenantID: ind, NationalID: "10100000141"}); !errors.Is(err, kyc.ErrNotCompanyAccount) {
		t.Fatalf("company on an individual account = %v", err)
	}
	fresh := e.tenant(tenant.TypeCompany, "989121234581")
	if _, err := e.svc.SubmitCompany(ctx, kyc.CompanyInput{TenantID: fresh, NationalID: "10100000141"}); !errors.Is(err, kyc.ErrLevel1Required) {
		t.Fatalf("company before level 1 = %v", err)
	}

	// Active company, the representative signs: automatic level 2.
	co := verifyLevel1(t, e, tenant.TypeCompany, "989121234582", "0012345679")
	if _, err := e.svc.SubmitCompany(ctx, kyc.CompanyInput{TenantID: co, NationalID: "10100000142"}); !errors.Is(err, kyc.ErrInvalidCompanyID) {
		t.Fatalf("bad company id = %v", err)
	}
	st, err := e.svc.SubmitCompany(ctx, kyc.CompanyInput{TenantID: co, NationalID: "10100000141", IP: "198.51.100.9"})
	if err != nil || stepStatus(st, kyc.StepCompany, 2) != kyc.StepWaiting {
		t.Fatalf("submit company = %+v, %v", st, err)
	}
	e.runChecks(co)
	st = e.state(co)
	if st.Company == nil || st.Company.Status != kyc.CompanyActive || st.Company.SignatoryMatch == nil || !*st.Company.SignatoryMatch {
		t.Fatalf("company = %+v", st.Company)
	}
	r := e.record(co)
	if r.LegalName != st.Company.Name || r.EconomicCode == "" || r.RegisteredAddress == "" {
		t.Fatalf("tenant invoice data = %+v", r)
	}
	sess, _ := e.svc.StartLiveness(ctx, co, "")
	if _, err := e.svc.CompleteLiveness(ctx, co, sess.ID, kyc.File{Content: jpeg}); err != nil {
		t.Fatal(err)
	}
	if st := e.signCommitment(co); st.Level != 2 {
		t.Fatalf("company level = %d", st.Level)
	}
	b, _ := e.svc.Buyer(ctx, e.pool, co)
	if b.NationalID != "10100000141" || b.Name != r.LegalName {
		t.Fatalf("company buyer = %+v", b)
	}

	// Dissolved company: rejected, the account stays at level 1.
	dis := verifyLevel1(t, e, tenant.TypeCompany, "989121234583", "0023456787")
	if _, err := e.svc.SubmitCompany(ctx, kyc.CompanyInput{TenantID: dis, NationalID: "10100000160"}); err != nil {
		t.Fatal(err)
	}
	e.runChecks(dis)
	st = e.state(dis)
	if st.Rejection != kyc.ReasonCompanyInactive || stepStatus(st, kyc.StepCompany, 2) != kyc.StepFailed || st.Level != 1 {
		t.Fatalf("dissolved = %+v", st)
	}

	// Not a signatory: gazette and introduction letter, then two admins.
	ns := verifyLevel1(t, e, tenant.TypeCompany, "989121234584", "0034567895")
	if _, err := e.svc.SubmitCompany(ctx, kyc.CompanyInput{TenantID: ns, NationalID: "10100000137"}); err != nil {
		t.Fatal(err)
	}
	e.runChecks(ns)
	st = e.state(ns)
	if st.Company.SignatoryMatch == nil || *st.Company.SignatoryMatch {
		t.Fatalf("signatory = %v", st.Company.SignatoryMatch)
	}
	e.signCommitment(ns)
	var inc *kyc.IncompleteError
	if _, err := e.svc.SubmitReview(ctx, ns, ""); !errors.As(err, &inc) || !slices.Contains(inc.Missing, "documents.official_gazette") {
		t.Fatalf("submit without gazette = %v", err)
	}
	for _, typ := range []string{kyc.DocNationalCard, kyc.DocSelfie, kyc.DocOfficialGazette, kyc.DocLetterheadIntroduction} {
		if _, err := e.svc.UploadDocument(ctx, ns, ids.NewString(), typ, kyc.File{Name: typ + ".jpg", Content: jpeg}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.svc.SubmitReview(ctx, ns, ""); err != nil {
		t.Fatal(err)
	}
	a1, a2 := ids.NewString(), ids.NewString()
	res, err := e.svc.Decide(ctx, kyc.Decision{TenantID: ns, AdminID: a1, AdminName: "A", Approve: true, Level: 2})
	if err != nil || !res.AwaitingSecondApproval {
		t.Fatalf("first approval = %+v, %v", res, err)
	}
	var fe *kyc.FourEyesError
	if _, err := e.svc.Decide(ctx, kyc.Decision{TenantID: ns, AdminID: a1, Approve: true, Level: 2}); !errors.As(err, &fe) {
		t.Fatalf("same admin twice = %v", err)
	}
	res, err = e.svc.Decide(ctx, kyc.Decision{TenantID: ns, AdminID: a2, AdminName: "B", Approve: true, Level: 2})
	if err != nil || res.AwaitingSecondApproval || res.Level != 2 {
		t.Fatalf("second approval = %+v, %v", res, err)
	}
	full, err := e.svc.Case(ctx, ns)
	if err != nil || len(full.Reviews) != 2 || full.Company == nil || full.Company.NationalID != "10100000137" {
		t.Fatalf("case reviews = %+v, %v", full.Reviews, err)
	}
}

func TestAdminRejectDocumentsAndFlags(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	// Two accounts with the same national code: shared_national_code.
	t1 := e.tenant(tenant.TypeIndividual, "989121234590")
	t2 := e.tenant(tenant.TypeIndividual, "989121234591")
	for _, tid := range []string{t1, t2} {
		if _, err := e.svc.SubmitPerson(ctx, person(tid, "0045678901", "1370/05/13")); err != nil {
			t.Fatal(err)
		}
		e.runChecks(tid)
	}
	cases, _, err := e.svc.ListCases(ctx, kyc.CaseFilter{Flag: kyc.FlagSharedNationalCode}, 10, "")
	if err != nil || len(cases) != 2 {
		t.Fatalf("flagged = %+v, %v", cases, err)
	}
	doc, err := e.svc.UploadDocument(ctx, t1, ids.NewString(), kyc.DocNationalCard, kyc.File{Name: "c.jpg", Content: jpeg})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ReviewDocument(ctx, t1, doc.ID, false, "", ids.NewString()); !errors.Is(err, kyc.ErrInvalidDecision) {
		t.Fatalf("reject without reason = %v", err)
	}
	if _, err := e.svc.ReviewDocument(ctx, t2, doc.ID, true, "", ids.NewString()); !errors.Is(err, kyc.ErrNotFound) {
		t.Fatalf("another account's document = %v", err)
	}
	d, err := e.svc.ReviewDocument(ctx, t1, doc.ID, false, kyc.ReasonDocumentUnreadable, ids.NewString())
	if err != nil || d.Status != tenant.DocumentRejected || d.Reason != kyc.ReasonDocumentUnreadable {
		t.Fatalf("reject doc = %+v, %v", d, err)
	}
	if st := e.state(t1); stepStatus(st, kyc.StepDocuments, 1) != kyc.StepFailed {
		t.Fatalf("documents step = %+v", st.Steps)
	}
	_, content, err := e.svc.DocumentContent(ctx, t1, doc.ID)
	if err != nil || string(content) != string(jpeg) {
		t.Fatalf("content = %v", err)
	}
	res, err := e.svc.Decide(ctx, kyc.Decision{TenantID: t1, AdminID: ids.NewString(), Reason: kyc.ReasonNameMismatch, Note: "نام کارت متفاوت است"})
	if err != nil || res.Status != tenant.KYCRejected {
		t.Fatalf("reject = %+v, %v", res, err)
	}
	if st := e.state(t1); st.Rejection != kyc.ReasonNameMismatch {
		t.Fatalf("rejection = %s", st.Rejection)
	}
	exp, err := e.svc.Export(ctx, t1)
	if err != nil || exp.Person == nil || exp.Person.NationalCode != "0045678901" || exp.GeneratedAt.IsZero() {
		t.Fatalf("export = %+v, %v", exp, err)
	}
	var views int
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id = $1 AND action IN ('kyc.export', 'kyc.document_view')`, t1).Scan(&views)
	if views != 2 {
		t.Errorf("audited views = %d", views)
	}
	if _, err := e.svc.Decide(ctx, kyc.Decision{TenantID: t1, Approve: true, Level: 3}); !errors.Is(err, kyc.ErrInvalidDecision) {
		t.Fatalf("level 3 = %v", err)
	}
	_ = db.WithTx
}

func TestPostalLookup(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	tid := e.tenant(tenant.TypeIndividual, "989121234567")
	a, err := e.svc.LookupPostal(ctx, tid, "۱۲۳۴۵۶۷۸۹۰")
	if err != nil || a.PostalCode != "1234567890" || a.City == "" {
		t.Fatalf("lookup = %+v, %v", a, err)
	}
	if _, err := e.svc.LookupPostal(ctx, tid, "0123456789"); !errors.Is(err, kyc.ErrPostalInvalid) {
		t.Fatalf("invalid = %v", err)
	}
	e.fake.FailNext(kyc.CheckPostal, fake.Timeout(), 1)
	var pe *kyc.ProviderError
	if _, err := e.svc.LookupPostal(ctx, tid, "1234567891"); !errors.As(err, &pe) {
		t.Fatalf("timeout = %v", err)
	}
	for range 17 {
		if _, err := e.svc.LookupPostal(ctx, tid, "1234567890"); err != nil {
			t.Fatal(err)
		}
	}
	var le *kyc.LimitError
	if _, err := e.svc.LookupPostal(ctx, tid, "1234567890"); !errors.As(err, &le) || le.Code != kyc.CodeRateLimited {
		t.Fatalf("21st lookup = %v", err)
	}
}
