package payments_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/notify"
	"tekmapayamak/internal/payments"
	"tekmapayamak/internal/payments/fake"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/platform/secretbox"
)

type notes struct {
	mu sync.Mutex
	ev []notify.Event
}

func (n *notes) Notify(_ context.Context, _ pgx.Tx, e notify.Event) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.ev = append(n.ev, e)
	return nil
}

func (n *notes) count(kind notify.Kind) int {
	n.mu.Lock()
	defer n.mu.Unlock()
	c := 0
	for _, e := range n.ev {
		if e.Kind == kind {
			c++
		}
	}
	return c
}

type env struct {
	t      *testing.T
	pool   *pgxpool.Pool
	svc    *payments.Service
	gw     *fake.Gateway
	clock  *clock.Fake
	notes  *notes
	ledger *billing.PGLedger
	wallet *billing.Wallet
}

const origin = "http://portal.test"

func newEnv(t *testing.T, withGateway bool) *env {
	t.Helper()
	pool := dbtest.New(t)
	key, _ := secretbox.GenerateKey()
	box, _ := secretbox.Parse("k1:"+key, "k1")
	clk := clock.NewFake(time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC))
	ledger := billing.NewLedger(clk)
	wallet := billing.NewWallet(pool, clk, ledger)
	e := &env{t: t, pool: pool, clock: clk, notes: &notes{}, ledger: ledger, wallet: wallet, gw: fake.New(pool, clk, origin)}
	var gw payments.Gateway
	if withGateway {
		gw = e.gw
	}
	e.svc = payments.New(payments.Deps{DB: pool, Box: box, Clock: clk, Log: slog.New(slog.DiscardHandler), Ledger: ledger, Wallet: wallet,
		Gateway: gw, Notifier: e.notes, PortalOrigin: origin,
		Buyer: func(ctx context.Context, q db.Querier, tenantID string) (payments.Party, error) {
			var name string
			err := q.QueryRow(ctx, `SELECT coalesce(legal_name, name) FROM tenants WHERE id = $1`, tenantID).Scan(&name)
			return payments.Party{Name: name, NationalID: "0012345679", Address: "تهران", PostalCode: "1234567890"}, err
		}})
	return e
}

// tenant creates an account; level 1 verified unless level is 0.
func (e *env) tenant(level int, age time.Duration) string {
	e.t.Helper()
	id := ids.NewString()
	kyc, status := "not_submitted", "pending_kyc"
	if level > 0 {
		kyc, status = "verified", "active"
	}
	created := e.clock.Now().Add(-age)
	if _, err := e.pool.Exec(context.Background(), `INSERT INTO tenants (id, name, type, contact_mobile, status, kyc_status, kyc_level,
			legal_name, created_at, updated_at)
		VALUES ($1, 'حساب', 'individual', '989121234567', $2, $3, $4, 'علی احمدی', $5, $5)`, id, status, kyc, level, created); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *env) balance(tid string) money.Rial {
	b, err := e.ledger.Balance(context.Background(), e.pool, tid)
	if err != nil {
		e.t.Fatal(err)
	}
	return b.Available
}

func (e *env) create(tid string, amount money.Rial, key string) payments.Payment {
	e.t.Helper()
	p, err := e.svc.Create(context.Background(), payments.CreateInput{TenantID: tid, UserID: ids.NewString(), Amount: amount, IdempotencyKey: key})
	if err != nil {
		e.t.Fatal(err)
	}
	return p
}

func (e *env) token(p payments.Payment) string {
	e.t.Helper()
	s, err := e.gw.SessionOf(context.Background(), p.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	return s.Token
}

func TestCreateRules(t *testing.T) {
	ctx := context.Background()
	off := newEnv(t, false)
	tid := off.tenant(1, 365*24*time.Hour)
	if _, err := off.svc.Create(ctx, payments.CreateInput{TenantID: tid, Amount: 1_000_000, IdempotencyKey: "k-123456"}); !errors.Is(err, payments.ErrGatewayUnavailable) {
		t.Fatalf("no gateway = %v", err)
	}

	e := newEnv(t, true)
	old := e.tenant(1, 365*24*time.Hour)
	lvl0 := e.tenant(0, 365*24*time.Hour)
	young := e.tenant(1, 24*time.Hour)
	for _, tc := range []struct {
		tid    string
		amount money.Rial
		want   error
	}{
		{lvl0, 1_000_000, payments.ErrKYCRequired},
		{old, 99_999, payments.ErrAmountOutOfRange},
		{old, 500_000_001, payments.ErrAmountOutOfRange},
		{young, 5_000_001, payments.ErrDailyLimit},
	} {
		if _, err := e.svc.Create(ctx, payments.CreateInput{TenantID: tc.tid, Amount: tc.amount, IdempotencyKey: ids.NewString()}); !errors.Is(err, tc.want) {
			t.Errorf("amount %d: %v, want %v", tc.amount, err, tc.want)
		}
	}
	// The cap counts today's pending and paid payments of a new account.
	e.create(young, 3_000_000, "young-1")
	if _, err := e.svc.Create(ctx, payments.CreateInput{TenantID: young, Amount: 2_500_000, IdempotencyKey: "young-2"}); !errors.Is(err, payments.ErrDailyLimit) {
		t.Fatalf("over the cap = %v", err)
	}
	e.create(old, 50_000_000, "old-1")

	// Idempotency: the same key returns the same payment; another amount is refused.
	p1 := e.create(old, 1_000_000, "same-key-1")
	if !strings.HasPrefix(p1.RedirectURL, origin+fake.PagePath) || p1.Status != payments.PaymentPending || p1.Gateway != "fake" {
		t.Fatalf("payment = %+v", p1)
	}
	p2 := e.create(old, 1_000_000, "same-key-1")
	if p2.ID != p1.ID {
		t.Fatalf("replay created another payment: %s %s", p1.ID, p2.ID)
	}
	if _, err := e.svc.Create(ctx, payments.CreateInput{TenantID: old, Amount: 2_000_000, IdempotencyKey: "same-key-1"}); !errors.Is(err, payments.ErrIdempotencyReused) {
		t.Fatalf("reused key = %v", err)
	}
	// Another account's payment is not found.
	if _, err := e.svc.Get(ctx, young, p1.ID); !errors.Is(err, payments.ErrNotFound) {
		t.Fatalf("cross-tenant get = %v", err)
	}
	if _, err := e.svc.Verify(ctx, young, p1.ID); !errors.Is(err, payments.ErrNotFound) {
		t.Fatalf("cross-tenant verify = %v", err)
	}
	// The gateway refusing to start: 502 and a failed payment.
	e.gw.FailNext("create", fake.Timeout(), 1)
	var ge *payments.GatewayError
	if _, err := e.svc.Create(ctx, payments.CreateInput{TenantID: old, Amount: 1_000_000, IdempotencyKey: "gw-down"}); !errors.As(err, &ge) {
		t.Fatalf("gateway down = %v", err)
	}
	// Rate limit: 10 creations an hour.
	for i := 0; ; i++ {
		_, err := e.svc.Create(ctx, payments.CreateInput{TenantID: old, Amount: 100_000, IdempotencyKey: ids.NewString()})
		var le *payments.LimitError
		if errors.As(err, &le) {
			if i == 0 || le.RetryAfter <= 0 {
				t.Fatalf("limited at %d: %v", i, err)
			}
			break
		}
		if err != nil || i > 10 {
			t.Fatalf("create %d: %v", i, err)
		}
	}
}

func TestPaySuccessCreditsOnceWithInvoice(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	tid := e.tenant(1, 365*24*time.Hour)
	p := e.create(tid, 1_250_000, "pay-1")

	// Before the customer pays, verify leaves it pending.
	got, err := e.svc.Verify(ctx, tid, p.ID)
	if err != nil || got.Status != payments.PaymentPending {
		t.Fatalf("verify before paying = %+v, %v", got, err)
	}
	if _, err := e.gw.Complete(ctx, e.token(p), fake.OutcomePaid, 0); err != nil {
		t.Fatal(err)
	}
	// Concurrent verifies (browser return + reconciliation) credit once.
	var wg sync.WaitGroup
	errs := make(chan error, 6)
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := e.svc.Verify(ctx, tid, p.ID)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent verify: %v", err)
		}
	}
	got, err = e.svc.Verify(ctx, tid, p.ID)
	if err != nil || got.Status != payments.PaymentPaid || got.RefNumber == "" || got.CardMasked == "" || got.InvoiceID == "" ||
		got.PaidAt.IsZero() || got.RedirectURL != "" {
		t.Fatalf("paid payment = %+v, %v", got, err)
	}
	if b := e.balance(tid); b != 1_250_000 {
		t.Fatalf("balance = %d, want 1250000 (credited once)", b)
	}
	var n int
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM ledger_transactions WHERE tenant_id = $1 AND kind = 'topup_online' AND ref = $2`,
		tid, "payment:"+p.ID).Scan(&n)
	if n != 1 {
		t.Fatalf("topup_online transactions = %d", n)
	}
	if e.notes.count(notify.KindPaymentPaid) != 1 {
		t.Errorf("payment_paid notifications = %d", e.notes.count(notify.KindPaymentPaid))
	}
	entries, _, err := e.wallet.ListEntries(ctx, e.pool, tid, time.Time{}, time.Time{}, 10, "")
	if err != nil || len(entries) != 1 || entries[0].Kind != billing.KindTopupOnline || entries[0].Amount != 1_250_000 {
		t.Fatalf("ledger entries = %+v, %v", entries, err)
	}

	inv, err := e.svc.GetInvoice(ctx, tid, got.InvoiceID)
	if err != nil || inv.Amount != 1_250_000 || inv.Number != "1405-000001" || inv.Buyer.Name != "علی احمدی" ||
		inv.Buyer.NationalID != "0012345679" || inv.Seller.Name == "" || inv.PaymentID != p.ID || inv.RefNumber != got.RefNumber {
		t.Fatalf("invoice = %+v, %v", inv, err)
	}
	var clear int
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM invoices WHERE buyer_national_id_enc LIKE '%0012345679%'`).Scan(&clear)
	if clear != 0 {
		t.Fatal("buyer national code stored in clear")
	}
	other := e.tenant(1, 365*24*time.Hour)
	if _, err := e.svc.GetInvoice(ctx, other, inv.ID); !errors.Is(err, payments.ErrNotFound) {
		t.Fatalf("cross-tenant invoice = %v", err)
	}
	// A second paid payment gets the next number.
	p2 := e.create(tid, 200_000, "pay-2")
	_, _ = e.gw.Complete(ctx, e.token(p2), fake.OutcomePaid, 0)
	got2, err := e.svc.Verify(ctx, tid, p2.ID)
	if err != nil {
		t.Fatal(err)
	}
	inv2, _ := e.svc.GetInvoice(ctx, tid, got2.InvoiceID)
	if inv2.Number != "1405-000002" {
		t.Fatalf("second invoice number = %s", inv2.Number)
	}
	list, _, err := e.svc.ListInvoices(ctx, tid, 10, "")
	if err != nil || len(list) != 2 || list[0].ID != inv2.ID {
		t.Fatalf("invoices = %+v, %v", list, err)
	}

	// The ledger rejects the same ref with another amount.
	err = db.WithTx(ctx, e.pool, func(tx pgx.Tx) error {
		_, err := e.ledger.CreditOnline(ctx, tx, tid, 1, "payment:"+p.ID, "")
		return err
	})
	if !errors.Is(err, billing.ErrRefConflict) {
		t.Fatalf("ref conflict = %v", err)
	}
}

func TestCancelFailureDelayAndReconcile(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	tid := e.tenant(1, 365*24*time.Hour)

	canceled := e.create(tid, 300_000, "c-1")
	_, _ = e.gw.Complete(ctx, e.token(canceled), fake.OutcomeCanceled, 0)
	if p, err := e.svc.Verify(ctx, tid, canceled.ID); err != nil || p.Status != payments.PaymentCanceled || p.FailureCode == "" {
		t.Fatalf("canceled = %+v, %v", p, err)
	}
	failed := e.create(tid, 300_000, "f-1")
	_, _ = e.gw.Complete(ctx, e.token(failed), fake.OutcomeFailed, 0)
	if p, _ := e.svc.Verify(ctx, tid, failed.ID); p.Status != payments.PaymentFailed {
		t.Fatalf("failed = %+v", p)
	}

	// Delayed settlement: pending until the bank settles; reconciliation finishes it.
	delayed := e.create(tid, 400_000, "d-1")
	_, _ = e.gw.Complete(ctx, e.token(delayed), fake.OutcomePaid, 5*time.Minute)
	if p, _ := e.svc.Verify(ctx, tid, delayed.ID); p.Status != payments.PaymentPending {
		t.Fatalf("delayed = %+v", p)
	}
	// Temporary gateway failure: 502, still pending.
	e.gw.FailNext("verify", fake.Timeout(), 1)
	var ge *payments.GatewayError
	if _, err := e.svc.Verify(ctx, tid, delayed.ID); !errors.As(err, &ge) {
		t.Fatalf("verify timeout = %v", err)
	}
	// Abandoned: the customer closed the browser on the gateway page.
	abandoned := e.create(tid, 500_000, "a-1")
	// Paid but the browser never came back.
	lost := e.create(tid, 600_000, "l-1")
	_, _ = e.gw.Complete(ctx, e.token(lost), fake.OutcomePaid, 0)

	e.clock.Advance(6 * time.Minute)
	if _, err := e.svc.Reconcile(ctx, 100); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		p    payments.Payment
		want string
	}{{delayed, payments.PaymentPaid}, {lost, payments.PaymentPaid}, {abandoned, payments.PaymentPending}} {
		if p, _ := e.svc.Get(ctx, tid, c.p.ID); p.Status != c.want {
			t.Errorf("%s after reconcile = %s, want %s", c.p.ID, p.Status, c.want)
		}
	}
	if b := e.balance(tid); b != 1_000_000 {
		t.Fatalf("balance = %d, want 1000000", b)
	}
	e.clock.Advance(30 * time.Minute)
	if _, err := e.svc.Reconcile(ctx, 100); err != nil {
		t.Fatal(err)
	}
	if p, _ := e.svc.Get(ctx, tid, abandoned.ID); p.Status != payments.PaymentExpired {
		t.Fatalf("abandoned after 30m = %s", p.Status)
	}
	// Paying after expiry does not credit.
	_, _ = e.gw.Complete(ctx, e.token(abandoned), fake.OutcomePaid, 0)
	if p, _ := e.svc.Verify(ctx, tid, abandoned.ID); p.Status != payments.PaymentExpired {
		t.Fatalf("verify after expiry = %s", p.Status)
	}
	if b := e.balance(tid); b != 1_000_000 {
		t.Fatalf("balance after expiry = %d", b)
	}
	list, _, err := e.svc.List(ctx, payments.PaymentFilter{TenantID: tid}, 3, "")
	if err != nil || len(list) != 3 {
		t.Fatalf("list = %d, %v", len(list), err)
	}
}

func TestFakeGatewayPage(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	tid := e.tenant(1, 365*24*time.Hour)
	p := e.create(tid, 1_250_000, "page-1")
	r := chi.NewRouter()
	r.Route("/portal/v1", func(r chi.Router) { e.gw.Mount(r) })
	srv := httptest.NewServer(r)
	defer srv.Close()
	hc := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	path := strings.TrimPrefix(p.RedirectURL, origin)
	res, err := hc.Get(srv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	body := make([]byte, 1<<16)
	n, _ := res.Body.Read(body)
	res.Body.Close()
	page := string(body[:n])
	if res.StatusCode != 200 || !strings.Contains(page, "۱۲۵٬۰۰۰ تومان") || !strings.Contains(page, "پرداخت موفق") ||
		!strings.Contains(page, `dir="rtl"`) || res.Header.Get("Content-Security-Policy") == "" {
		t.Fatalf("page %d: %s", res.StatusCode, page)
	}
	res, err = hc.Get(srv.URL + path + "/pay?result=paid")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	want := origin + "/wallet/payments/" + p.ID + "/return?status=ok"
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != want {
		t.Fatalf("redirect %d → %s, want %s", res.StatusCode, res.Header.Get("Location"), want)
	}
	if got, _ := e.svc.Verify(ctx, tid, p.ID); got.Status != payments.PaymentPaid {
		t.Fatalf("after page payment: %+v", got)
	}
	res, _ = hc.Get(srv.URL + fake.PagePath + "nope")
	res.Body.Close()
	if res.StatusCode != 404 {
		t.Fatalf("unknown token = %d", res.StatusCode)
	}
}

var jpeg = []byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00")

func TestCustomerTopups(t *testing.T) {
	e := newEnv(t, false)
	ctx := context.Background()
	tid := e.tenant(0, 24*time.Hour)
	other := e.tenant(0, 24*time.Hour)
	user := ids.NewString()
	if _, err := e.svc.UploadReceipt(ctx, tid, user, "r.html", []byte("<html>")); !errors.Is(err, payments.ErrUnsupportedFile) {
		t.Fatalf("html receipt = %v", err)
	}
	f, err := e.svc.UploadReceipt(ctx, tid, user, "receipt.jpg", jpeg)
	if err != nil || f.ContentType != "image/jpeg" {
		t.Fatalf("upload = %+v, %v", f, err)
	}
	paidAt := e.clock.Now().Add(-2 * time.Hour)
	in := payments.TopupInput{TenantID: tid, UserID: user, Amount: 2_000_000, Reference: "TRX-778899", PaidAt: paidAt,
		ReceiptFileID: f.ID, IdempotencyKey: "topup-1"}
	// Another account cannot attach this receipt.
	bad := in
	bad.TenantID, bad.IdempotencyKey = other, "x-1"
	if _, err := e.svc.CreateTopup(ctx, bad); !errors.Is(err, payments.ErrReceiptNotFound) {
		t.Fatalf("other account's receipt = %v", err)
	}
	tp, err := e.svc.CreateTopup(ctx, in)
	if err != nil || tp.Status != "pending" || !tp.PaidAt.Equal(paidAt) || tp.Reference != "TRX-778899" {
		t.Fatalf("topup = %+v, %v", tp, err)
	}
	again, err := e.svc.CreateTopup(ctx, in)
	if err != nil || again.ID != tp.ID {
		t.Fatalf("replay = %+v, %v", again, err)
	}
	changed := in
	changed.Amount = 3_000_000
	if _, err := e.svc.CreateTopup(ctx, changed); !errors.Is(err, payments.ErrIdempotencyReused) {
		t.Fatalf("reused key = %v", err)
	}
	f2, _ := e.svc.UploadReceipt(ctx, tid, user, "r2.png", []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"))
	dup := in
	dup.ReceiptFileID, dup.IdempotencyKey = f2.ID, "topup-2"
	if _, err := e.svc.CreateTopup(ctx, dup); !errors.Is(err, billing.ErrDuplicateReference) {
		t.Fatalf("duplicate reference = %v", err)
	}
	future := in
	future.PaidAt, future.IdempotencyKey = e.clock.Now().Add(time.Hour), "topup-3"
	if _, err := e.svc.CreateTopup(ctx, future); !errors.Is(err, payments.ErrInvalidInput) {
		t.Fatalf("future paidAt = %v", err)
	}

	// An admin decides it in the existing four-eyes flow: the customer is
	// the requester, so any admin may decide.
	admin := ids.NewString()
	fourEyes := func(_ context.Context, _ db.Querier, requester, decider string) error {
		if requester == decider {
			return errors.New("same person")
		}
		return nil
	}
	if _, err := e.wallet.DecideTopup(ctx, tp.ID, true, "", admin, fourEyes); err != nil {
		t.Fatal(err)
	}
	if b := e.balance(tid); b != 2_000_000 {
		t.Fatalf("balance = %d", b)
	}
	list, _, err := e.svc.ListTopups(ctx, tid, 10, "")
	if err != nil || len(list) != 1 || list[0].Status != "approved" || !list[0].PaidAt.Equal(paidAt) {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if l, _, _ := e.svc.ListTopups(ctx, other, 10, ""); len(l) != 0 {
		t.Fatalf("other account sees %d top-ups", len(l))
	}
}
