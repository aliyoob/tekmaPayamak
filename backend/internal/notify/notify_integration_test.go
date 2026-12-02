package notify

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/jobs"
)

// fakeSMS records sent SMS; err makes every send fail.
type fakeSMS struct {
	mu   sync.Mutex
	sent []string // "to|body"
	err  error
}

func (f *fakeSMS) SendSMS(_ context.Context, to, body, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, to+"|"+body)
	return nil
}

func (f *fakeSMS) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sent)
}

// fakeDir is a Directory with fixed members per tenant.
type fakeDir struct {
	members map[string][]Recipient // tenant → members
}

func (d fakeDir) Recipients(_ context.Context, _ db.Querier, tenantID, userID string, _ Kind) ([]Recipient, error) {
	var out []Recipient
	for _, r := range d.members[tenantID] {
		if userID == "" || r.UserID == userID {
			out = append(out, r)
		}
	}
	return out, nil
}

func (d fakeDir) Watchers(_ context.Context, _ db.Querier, _ Kind) ([]Watcher, error) {
	var out []Watcher
	for t, rs := range d.members {
		for _, r := range rs {
			out = append(out, Watcher{TenantID: t, Recipient: r})
		}
	}
	return out, nil
}

type testEnv struct {
	pool  *pgxpool.Pool
	clock *clock.Fake
	sms   *fakeSMS
	svc   *Service
}

func newTestEnv(t *testing.T, dev bool) *testEnv {
	t.Helper()
	pool := dbtest.New(t)
	jc, err := jobs.NewInsertOnly(pool, nil)
	if err != nil {
		t.Fatal(err)
	}
	clk := clock.NewFake(time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC))
	sms := &fakeSMS{}
	return &testEnv{pool: pool, clock: clk, sms: sms,
		svc: NewService(pool, jc, clk, nil, sms, Config{DevOutbox: dev, PortalOrigin: "http://portal.test/"})}
}

func (e *testEnv) tenant(t *testing.T) string {
	t.Helper()
	id := ids.NewString()
	if _, err := e.pool.Exec(context.Background(), `INSERT INTO tenants (id, name, type, contact_mobile, created_at, updated_at)
		VALUES ($1, 't', 'company', '989120000000', now(), now())`, id); err != nil {
		t.Fatal(err)
	}
	return id
}

// lastCode returns the code of the latest SMS sent.
func (e *testEnv) lastCode(t *testing.T) string {
	t.Helper()
	e.sms.mu.Lock()
	defer e.sms.mu.Unlock()
	if len(e.sms.sent) == 0 {
		t.Fatal("no sms")
	}
	_, last, _ := strings.Cut(e.sms.sent[len(e.sms.sent)-1], "|")
	for i := range len(last) - CodeLength + 1 {
		if c := last[i : i+CodeLength]; isDigits(c) {
			return c
		}
	}
	t.Fatalf("no code in %q", last)
	return ""
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func TestOTPLimits(t *testing.T) {
	e := newTestEnv(t, false)
	ctx := context.Background()
	const m = "989121230001"
	start := func(p Purpose, mobile, ip string) error {
		_, err := e.svc.Start(ctx, p, mobile, ip, true)
		return err
	}
	var rl *RateLimitError
	if err := start(PurposeSignup, "0912 123 0001", "1.1.1.1"); err != nil {
		t.Fatal(err)
	}
	// Resend: once per minute per mobile and purpose.
	if err := start(PurposeSignup, m, "1.1.1.1"); !errors.As(err, &rl) || rl.RetryAfter != time.Minute {
		t.Fatalf("resend: %v", err)
	}
	for _, p := range []Purpose{PurposeLogin, PurposeReset, PurposeCommitment} {
		if err := start(p, m, "1.1.1.1"); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
	}
	e.clock.Advance(61 * time.Second)
	if err := start(PurposeSignup, m, "1.1.1.1"); err != nil {
		t.Fatalf("fifth code: %v", err)
	}
	e.clock.Advance(61 * time.Second)
	// Five codes per mobile per hour.
	if err := start(PurposeLogin, m, "1.1.1.1"); !errors.As(err, &rl) || rl.RetryAfter != time.Hour-122*time.Second {
		t.Fatalf("sixth code: %v", err)
	}
	e.clock.Advance(time.Hour)
	if err := start(PurposeLogin, m, "1.1.1.1"); err != nil {
		t.Fatalf("after an hour: %v", err)
	}
	// Twenty per IP per hour, unsent ones included.
	for i := range 20 {
		mobile := "98912124" + string(rune('0'+i/10)) + string(rune('0'+i%10)) + "00"
		if _, err := e.svc.Start(ctx, PurposeLogin, mobile, "2.2.2.2", i%2 == 0); err != nil {
			t.Fatalf("ip code %d: %v", i, err)
		}
	}
	if err := start(PurposeLogin, "989121249999", "2.2.2.2"); !errors.As(err, &rl) {
		t.Fatalf("21st code from one IP: %v", err)
	}
	if err := start(PurposeLogin, "989121249999", "3.3.3.3"); err != nil {
		t.Fatalf("another IP: %v", err)
	}
	if err := start(PurposeLogin, "02188776655", ""); !errors.Is(err, ErrInvalidMobile) {
		t.Fatalf("landline: %v", err)
	}
}

func TestOTPVerify(t *testing.T) {
	e := newTestEnv(t, true)
	ctx := context.Background()
	ch, err := e.svc.Start(ctx, PurposeLogin, "989121230010", "", true)
	if err != nil {
		t.Fatal(err)
	}
	code := e.lastCode(t)
	wrong := "00000"
	if code == wrong {
		wrong = "11111"
	}
	if _, err := e.svc.Verify(ctx, ch.ID, PurposeReset, code); !errors.Is(err, ErrChallengeExpired) {
		t.Fatalf("other purpose: %v", err)
	}
	if _, err := e.svc.Verify(ctx, ch.ID, PurposeLogin, wrong); !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("wrong: %v", err)
	}
	if got, err := e.svc.Verify(ctx, ch.ID, PurposeLogin, code); err != nil || got != "989121230010" {
		t.Fatalf("verify = %q %v", got, err)
	}
	if _, err := e.svc.Verify(ctx, ch.ID, PurposeLogin, code); !errors.Is(err, ErrChallengeExpired) {
		t.Fatalf("consumed: %v", err)
	}
	// The dev outbox holds the code in dev/test.
	items, err := e.svc.DevOutbox(ctx, "989121230010", 10)
	if err != nil || len(items) != 1 || items[0].Channel != "sms" {
		t.Fatalf("outbox = %v %v", items, err)
	}

	// Expiry after two minutes.
	ch, _ = e.svc.Start(ctx, PurposeReset, "989121230010", "", true)
	code = e.lastCode(t)
	e.clock.Advance(2 * time.Minute)
	if _, err := e.svc.Verify(ctx, ch.ID, PurposeReset, code); !errors.Is(err, ErrChallengeExpired) {
		t.Fatalf("expired: %v", err)
	}

	// Five wrong codes lock the challenge.
	ch, _ = e.svc.Start(ctx, PurposeSignup, "989121230011", "", true)
	code = e.lastCode(t)
	for range 5 {
		if _, err := e.svc.Verify(ctx, ch.ID, PurposeSignup, wrong); !errors.Is(err, ErrInvalidCode) {
			t.Fatalf("wrong: %v", err)
		}
	}
	var rl *RateLimitError
	if _, err := e.svc.Verify(ctx, ch.ID, PurposeSignup, code); !errors.As(err, &rl) {
		t.Fatalf("locked: %v", err)
	}

	// A challenge started with send = false never verifies, and sends
	// nothing (not even to the outbox).
	before := e.sms.count()
	ch, err = e.svc.Start(ctx, PurposeLogin, "989121230012", "", false)
	if err != nil || e.sms.count() != before {
		t.Fatalf("unsent: %v, sms %d → %d", err, before, e.sms.count())
	}
	for _, c := range []string{"00000", "12345", "99999"} {
		if _, err := e.svc.Verify(ctx, ch.ID, PurposeLogin, c); !errors.Is(err, ErrInvalidCode) {
			t.Fatalf("unsent challenge: %v", err)
		}
	}
	if items, _ := e.svc.DevOutbox(ctx, "989121230012", 10); len(items) != 0 {
		t.Fatalf("outbox of an unsent code = %v", items)
	}
	if _, err := e.svc.Verify(ctx, "not-a-uuid", PurposeLogin, "12345"); !errors.Is(err, ErrChallengeExpired) {
		t.Fatalf("bad id: %v", err)
	}
}

func TestOTPSendFailureDropsTheChallenge(t *testing.T) {
	e := newTestEnv(t, false)
	ctx := context.Background()
	e.sms.err = errors.New("messaging down")
	if _, err := e.svc.Start(ctx, PurposeLogin, "989121230020", "", true); err == nil {
		t.Fatal("start with a failing sender")
	}
	var n int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM notify_otp_challenges`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("challenges left = %d %v", n, err)
	}
	e.sms.err = nil
	if _, err := e.svc.Start(ctx, PurposeLogin, "989121230020", "", true); err != nil {
		t.Fatalf("retry right away: %v", err)
	}
	// Without a sender outside dev/test no code can be sent.
	none := NewService(e.pool, nil, e.clock, nil, nil, Config{})
	if _, err := none.Start(ctx, PurposeLogin, "989121230021", "", true); !errors.Is(err, ErrNoSMSSender) {
		t.Fatalf("no sender: %v", err)
	}
}

func TestNotifyDeliveriesAndReads(t *testing.T) {
	e := newTestEnv(t, true)
	ctx := context.Background()
	tid := e.tenant(t)
	u1, u2 := ids.NewString(), ids.NewString()
	e.svc.SetDirectory(fakeDir{members: map[string][]Recipient{
		tid: {{UserID: u1, Mobile: "989121230030", Email: "a@b.ir"}, {UserID: u2, Mobile: "989121230031"}},
	}})
	// u2 wants no KYC SMS.
	if _, err := e.svc.SetPreferences(ctx, u2, tid, Preferences{Channels: map[Group]Channels{GroupKYC: {}}, LowBalanceThreshold: 5}); err != nil {
		t.Fatal(err)
	}
	notify := func(ev Event) {
		t.Helper()
		if err := db.WithTx(ctx, e.pool, func(tx pgx.Tx) error { return e.svc.Notify(ctx, tx, ev) }); err != nil {
			t.Fatal(err)
		}
	}
	notify(Event{TenantID: tid, Kind: KindKYCVerified, Title: "تأیید شد", Body: "سطح ۱", Link: "/kyc"})
	notify(Event{TenantID: tid, Kind: KindLineRequestUpdated, Title: "خط"}) // panel only
	notify(Event{TenantID: tid, UserID: u2, Kind: KindTicketAnswered, Title: "پاسخ"})

	type row struct{ channel, to, status string }
	rows, err := e.pool.Query(ctx, `SELECT channel, recipient, status FROM notify_deliveries ORDER BY recipient, channel`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		err := r.Scan(&x.channel, &x.to, &x.status)
		return x, err
	})
	if err != nil {
		t.Fatal(err)
	}
	// KYC: u1 by SMS and email; u2 none (prefs). Ticket: u2 email only by
	// default, but u2 has no verified email.
	want := []row{{"sms", "989121230030", "pending"}, {"email", "a@b.ir", "pending"}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("deliveries = %v", got)
	}
	var jobsN int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = 'notify.deliver' AND queue = 'notify'`).Scan(&jobsN); err != nil || jobsN != 2 {
		t.Fatalf("jobs = %d %v", jobsN, err)
	}
	// A rolled-back transaction leaves nothing.
	_ = db.WithTx(ctx, e.pool, func(tx pgx.Tx) error {
		_ = e.svc.Notify(ctx, tx, Event{TenantID: tid, Kind: KindKYCRejected, Title: "x"})
		return errors.New("rollback")
	})
	if err := db.WithTx(ctx, e.pool, func(tx pgx.Tx) error {
		return e.svc.Notify(ctx, tx, Event{TenantID: tid, Kind: "nope", Title: "x"})
	}); !errors.Is(err, ErrInvalidEvent) {
		t.Fatalf("unknown kind: %v", err)
	}

	// Reads: u1 (owner-like) sees the account-wide ones it may see.
	v1 := Viewer{UserID: u1, TenantID: tid, Permissions: []string{"kyc.manage", "lines.request"}}
	v2 := Viewer{UserID: u2, TenantID: tid, Permissions: []string{"support.use"}}
	items, _, unread, err := e.svc.List(ctx, v1, false, 10, "")
	if err != nil || len(items) != 2 || unread != 2 {
		t.Fatalf("u1 = %v %d %v", items, unread, err)
	}
	items, _, unread, _ = e.svc.List(ctx, v2, false, 10, "")
	if len(items) != 1 || items[0].Kind != KindTicketAnswered || unread != 1 {
		t.Fatalf("u2 = %v %d", items, unread)
	}
	page, next, _, _ := e.svc.List(ctx, v1, false, 1, "")
	page2, next2, _, _ := e.svc.List(ctx, v1, false, 1, next)
	if len(page) != 1 || next == "" || len(page2) != 1 || next2 != "" || page[0].ID == page2[0].ID {
		t.Fatalf("paging %v %q %v %q", page, next, page2, next2)
	}
	if err := e.svc.MarkRead(ctx, v1, []string{page[0].ID, items[0].ID}); err != nil { // u2's id is ignored
		t.Fatal(err)
	}
	if _, _, unread, _ := e.svc.List(ctx, v2, false, 10, ""); unread != 1 {
		t.Fatalf("u2 unread after u1 read = %d", unread)
	}
	if _, _, unread, _ := e.svc.List(ctx, v1, true, 10, ""); unread != 1 {
		t.Fatalf("u1 unread = %d", unread)
	}
	if err := e.svc.MarkRead(ctx, v1, nil); err != nil {
		t.Fatal(err)
	}
	if items, _, unread, _ := e.svc.List(ctx, v1, true, 10, ""); unread != 0 || len(items) != 0 {
		t.Fatalf("after read all: %v %d", items, unread)
	}

	// The delivery job: SMS through the sender, email skipped.
	w := &DeliverWorker{S: e.svc}
	ids, err := pgx.CollectRows(must(e.pool.Query(ctx, `SELECT id::text FROM notify_deliveries ORDER BY channel`)), pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if err := w.Work(ctx, deliverJob(id, 1)); err != nil {
			t.Fatal(err)
		}
	}
	var sent, skipped int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status = 'sent'), count(*) FILTER (WHERE status = 'skipped')
		FROM notify_deliveries`).Scan(&sent, &skipped); err != nil || sent != 1 || skipped != 1 {
		t.Fatalf("sent %d skipped %d %v", sent, skipped, err)
	}
	if e.sms.count() != 1 {
		t.Fatalf("sms sent = %d", e.sms.count())
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func deliverJob(id string, attempt int) *river.Job[DeliverArgs] {
	return &river.Job[DeliverArgs]{JobRow: &rivertype.JobRow{Attempt: attempt, MaxAttempts: MaxDeliveryAttempts}, Args: DeliverArgs{DeliveryID: id}}
}

func TestDeliverFailures(t *testing.T) {
	e := newTestEnv(t, false)
	ctx := context.Background()
	queue := func(to string) string {
		t.Helper()
		if err := db.WithTx(ctx, e.pool, func(tx pgx.Tx) error { return e.svc.QueueSMS(ctx, tx, to, "سلام") }); err != nil {
			t.Fatal(err)
		}
		var id string
		if err := e.pool.QueryRow(ctx, `SELECT id::text FROM notify_deliveries WHERE recipient = $1`, to).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	status := func(id string) string {
		var s string
		_ = e.pool.QueryRow(ctx, `SELECT status FROM notify_deliveries WHERE id = $1`, id).Scan(&s)
		return s
	}
	w := &DeliverWorker{S: e.svc}
	// A transient error is retried; the last attempt fails for good.
	e.sms.err = errors.New("timeout")
	id := queue("989121230040")
	if err := w.Work(ctx, deliverJob(id, 1)); err == nil || status(id) != "pending" {
		t.Fatalf("transient: %v %s", err, status(id))
	}
	if err := w.Work(ctx, deliverJob(id, MaxDeliveryAttempts)); err == nil || status(id) != "failed" {
		t.Fatalf("last attempt: %v %s", err, status(id))
	}
	// A refusal (4xx) fails at once.
	e.sms.err = &httpx.Error{Status: http.StatusForbidden, Code: "tenant_inactive"}
	id = queue("989121230041")
	if err := w.Work(ctx, deliverJob(id, 1)); err == nil || status(id) != "failed" {
		t.Fatalf("refused: %v %s", err, status(id))
	}
	// A finished delivery is not sent again.
	e.sms.err = nil
	if err := w.Work(ctx, deliverJob(id, 2)); err != nil || e.sms.count() != 0 {
		t.Fatalf("redelivery: %v %d", err, e.sms.count())
	}
}

func TestLowBalance(t *testing.T) {
	e := newTestEnv(t, true)
	ctx := context.Background()
	funded, empty, never := e.tenant(t), e.tenant(t), e.tenant(t)
	payer, rich := ids.NewString(), ids.NewString()
	e.svc.SetDirectory(fakeDir{members: map[string][]Recipient{
		funded: {{UserID: payer, Mobile: "989121230050"}, {UserID: rich, Mobile: "989121230051"}},
		empty:  {{UserID: ids.NewString(), Mobile: "989121230052"}},
		never:  {{UserID: ids.NewString(), Mobile: "989121230053"}},
	}})
	// funded: 50,000 rial left; empty: 5M rial; never: no wallet row.
	for _, w := range []struct {
		t string
		a int64
	}{{funded, 50_000}, {empty, 5_000_000}} {
		if _, err := e.pool.Exec(ctx, `INSERT INTO wallets (tenant_id, available, held, updated_at) VALUES ($1, $2, 0, now())`, w.t, w.a); err != nil {
			t.Fatal(err)
		}
	}
	// rich only wants alerts below 10,000 rial.
	if _, err := e.svc.SetPreferences(ctx, rich, funded, Preferences{LowBalanceThreshold: 10_000}); err != nil {
		t.Fatal(err)
	}
	n, err := e.svc.CheckLowBalances(ctx)
	if err != nil || n != 1 {
		t.Fatalf("alerted = %d %v", n, err)
	}
	var notes int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE kind = 'low_balance' AND tenant_id = $1 AND user_id = $2`,
		funded, payer).Scan(&notes); err != nil || notes != 1 {
		t.Fatalf("notifications = %d %v", notes, err)
	}
	// Once a day at most.
	if n, _ := e.svc.CheckLowBalances(ctx); n != 0 {
		t.Fatalf("second run alerted %d", n)
	}
	e.clock.Advance(24*time.Hour + time.Second)
	if n, _ := e.svc.CheckLowBalances(ctx); n != 1 {
		t.Fatalf("next day alerted %d", n)
	}
}

func TestCleanup(t *testing.T) {
	e := newTestEnv(t, true)
	ctx := context.Background()
	if _, err := e.svc.Start(ctx, PurposeLogin, "989121230060", "", true); err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(8 * 24 * time.Hour)
	if err := e.svc.Cleanup(ctx); err != nil {
		t.Fatal(err)
	}
	var challenges, outbox int
	if err := e.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM notify_otp_challenges), (SELECT count(*) FROM notify_dev_outbox)`).
		Scan(&challenges, &outbox); err != nil || challenges != 0 || outbox != 0 {
		t.Fatalf("left %d challenges, %d outbox entries (%v)", challenges, outbox, err)
	}
}
