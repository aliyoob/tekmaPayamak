// Package fake is the payment gateway simulator (PAYMENT_GATEWAY=fake,
// TEKMA_ENV dev or test only). Its state lives in the database
// (payment_fake_sessions), so the portal API process that serves the
// gateway page and the worker that reconciles see the same payments.
//
// The page is /portal/v1/_fake/gateway/{token} (Mount, by the portal
// API): a Persian page in our own neutral wording («درگاه پرداخت آزمایشی
// تکما», marked «شبیه‌ساز»; it never imitates a real gateway or Shaparak)
// with the amount in toman and three buttons, «پرداخت موفق», «انصراف» and
// «خطا» (plus a link for a payment whose settlement the bank delays). Each one records the outcome
// and redirects the browser to the payment's return URL,
// <PORTAL_PUBLIC_URL>/wallet/payments/{id}/return?status=ok|canceled|failed,
// where the portal calls verifyPayment.
//
// Gateway behaviour (like Zibal): Verify of a paid payment settles it and
// answers paid; verifying it again answers paid with AlreadyVerified; a
// delayed settlement answers pending until SettleAfter has passed; a
// payment the customer has not finished answers pending; canceled and
// failed answer so. Tests drive it with Complete and inject failures with
// FailNext.
package fake

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/payments"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/money"
)

// Name is the adapter name.
const Name = "fake"

// PagePath is the gateway page path under the portal origin.
const PagePath = "/portal/v1/_fake/gateway/"

// Outcome is what the customer does on the gateway page.
type Outcome string

const (
	OutcomePaid     Outcome = "paid"
	OutcomeCanceled Outcome = "canceled"
	OutcomeFailed   Outcome = "failed"
)

// ErrUnknownToken is returned for a token the simulator never issued.
var ErrUnknownToken = errors.New("fake gateway: unknown token")

// Session is the simulator's view of a payment.
type Session struct {
	Token       string
	PaymentID   string
	Amount      money.Rial
	CallbackURL string
	Status      string // created | paid | canceled | failed
	SettleAt    time.Time
	VerifyCount int
	RefNumber   string
	CardMasked  string
}

// Gateway is the simulator.
type Gateway struct {
	db     *pgxpool.Pool
	clock  clock.Clock
	origin string

	mu   sync.Mutex
	fail map[string]*failure // "create" | "verify" | "inquiry"
}

type failure struct {
	err   error
	times int
}

var (
	_ payments.Gateway  = (*Gateway)(nil)
	_ payments.Refunder = (*Gateway)(nil)
)

// New returns the simulator; portalOrigin builds its page URL.
func New(pool *pgxpool.Pool, clk clock.Clock, portalOrigin string) *Gateway {
	if clk == nil {
		clk = clock.System{}
	}
	return &Gateway{db: pool, clock: clk, origin: portalOrigin, fail: map[string]*failure{}}
}

// Name implements payments.Gateway.
func (g *Gateway) Name() string { return Name }

// FailNext makes the next times calls of op ("create", "verify",
// "inquiry") return err (use *payments.Error to choose the class).
func (g *Gateway) FailNext(op string, err error, times int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.fail[op] = &failure{err: err, times: times}
}

func (g *Gateway) failure(op string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if f := g.fail[op]; f != nil && f.times > 0 {
		f.times--
		return f.err
	}
	return nil
}

// Timeout is a temporary gateway error.
func Timeout() *payments.Error {
	return &payments.Error{Class: payments.ClassTemporary, Code: "fake.timeout", Message: "simulated timeout"}
}

// Create implements payments.Gateway.
func (g *Gateway) Create(ctx context.Context, req payments.CreateRequest) (payments.Created, error) {
	if err := g.failure("create"); err != nil {
		return payments.Created{}, err
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return payments.Created{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	now := g.clock.Now().UTC()
	if _, err := g.db.Exec(ctx, `INSERT INTO payment_fake_sessions (token, payment_id, amount, callback_url, status, created_at, updated_at)
		VALUES ($1, $2, $3, $4, 'created', $5, $5)`, token, req.PaymentID, int64(req.Amount), req.CallbackURL, now); err != nil {
		return payments.Created{}, &payments.Error{Class: payments.ClassTemporary, Code: "fake.db", Err: err}
	}
	return payments.Created{Token: token, RedirectURL: g.origin + PagePath + token}, nil
}

const sessionCols = `token, payment_id::text, amount, callback_url, status, settle_at, verify_count, coalesce(ref_number, ''), coalesce(card_masked, '')`

func scanSession(row pgx.Row) (Session, error) {
	var s Session
	var amount int64
	var settle *time.Time
	if err := row.Scan(&s.Token, &s.PaymentID, &amount, &s.CallbackURL, &s.Status, &settle, &s.VerifyCount, &s.RefNumber, &s.CardMasked); err != nil {
		if db.IsNotFound(err) {
			return Session{}, ErrUnknownToken
		}
		return Session{}, err
	}
	s.Amount = money.Rial(amount)
	if settle != nil {
		s.SettleAt = settle.UTC()
	}
	return s, nil
}

// Session returns the simulator's state of a token.
func (g *Gateway) Session(ctx context.Context, token string) (Session, error) {
	return scanSession(g.db.QueryRow(ctx, `SELECT `+sessionCols+` FROM payment_fake_sessions WHERE token = $1`, token))
}

// SessionOf returns the session of a payment id (tests).
func (g *Gateway) SessionOf(ctx context.Context, paymentID string) (Session, error) {
	return scanSession(g.db.QueryRow(ctx, `SELECT `+sessionCols+` FROM payment_fake_sessions WHERE payment_id = $1`, paymentID))
}

// Complete records what the customer did on the page. For OutcomePaid,
// settleAfter > 0 simulates a bank that settles later (Verify answers
// pending until then). Completing a session twice keeps the first outcome.
func (g *Gateway) Complete(ctx context.Context, token string, o Outcome, settleAfter time.Duration) (Session, error) {
	now := g.clock.Now().UTC()
	var settle any
	if o == OutcomePaid && settleAfter > 0 {
		settle = now.Add(settleAfter)
	}
	ref, card := "", ""
	if o == OutcomePaid {
		ref, card = randomDigits(12), "603799******"+randomDigits(4)
	}
	if _, err := g.db.Exec(ctx, `UPDATE payment_fake_sessions SET status = $2, settle_at = $3, ref_number = $4, card_masked = $5, updated_at = $6
		WHERE token = $1 AND status = 'created'`, token, string(o), settle, nullStr(ref), nullStr(card), now); err != nil {
		return Session{}, err
	}
	return g.Session(ctx, token)
}

func (g *Gateway) result(s Session, now time.Time) payments.Result {
	switch s.Status {
	case "paid":
		if !s.SettleAt.IsZero() && now.Before(s.SettleAt) {
			return payments.Result{Status: payments.StatusPending}
		}
		return payments.Result{Status: payments.StatusPaid, Amount: s.Amount, RefNumber: s.RefNumber, CardMasked: s.CardMasked,
			AlreadyVerified: s.VerifyCount > 0}
	case "canceled":
		return payments.Result{Status: payments.StatusCanceled, FailureCode: "canceled_by_user"}
	case "failed":
		return payments.Result{Status: payments.StatusFailed, FailureCode: "bank_declined"}
	}
	return payments.Result{Status: payments.StatusPending}
}

// Verify implements payments.Gateway.
func (g *Gateway) Verify(ctx context.Context, req payments.VerifyRequest) (payments.Result, error) {
	if err := g.failure("verify"); err != nil {
		return payments.Result{}, err
	}
	now := g.clock.Now().UTC()
	var out payments.Result
	err := db.WithTx(ctx, g.db, func(tx pgx.Tx) error {
		s, err := scanSession(tx.QueryRow(ctx, `SELECT `+sessionCols+` FROM payment_fake_sessions WHERE token = $1 FOR UPDATE`, req.Token))
		if err != nil {
			return err
		}
		if req.Amount != 0 && req.Amount != s.Amount {
			return &payments.Error{Class: payments.ClassPermanent, Code: "fake.amount_mismatch"}
		}
		out = g.result(s, now)
		if out.Status == payments.StatusPaid {
			_, err = tx.Exec(ctx, `UPDATE payment_fake_sessions SET verify_count = verify_count + 1, updated_at = $2 WHERE token = $1`,
				req.Token, now)
		}
		return err
	})
	if errors.Is(err, ErrUnknownToken) {
		return payments.Result{}, &payments.Error{Class: payments.ClassPermanent, Code: "fake.unknown_token", Err: err}
	}
	return out, err
}

// Inquiry implements payments.Gateway.
func (g *Gateway) Inquiry(ctx context.Context, token string) (payments.Result, error) {
	if err := g.failure("inquiry"); err != nil {
		return payments.Result{}, err
	}
	s, err := g.Session(ctx, token)
	if errors.Is(err, ErrUnknownToken) {
		return payments.Result{}, &payments.Error{Class: payments.ClassPermanent, Code: "fake.unknown_token", Err: err}
	}
	if err != nil {
		return payments.Result{}, err
	}
	r := g.result(s, g.clock.Now().UTC())
	r.AlreadyVerified = s.VerifyCount > 0
	return r, nil
}

// Refund implements payments.Refunder (records nothing but checks the
// payment was verified).
func (g *Gateway) Refund(ctx context.Context, token string, amount money.Rial) error {
	s, err := g.Session(ctx, token)
	if err != nil {
		return &payments.Error{Class: payments.ClassPermanent, Code: "fake.unknown_token", Err: err}
	}
	if s.Status != "paid" || s.VerifyCount == 0 || amount > s.Amount {
		return &payments.Error{Class: payments.ClassPermanent, Code: "fake.not_refundable"}
	}
	return nil
}

func randomDigits(n int) string {
	b := make([]byte, n)
	for i := range b {
		d, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			b[i] = '5'
			continue
		}
		b[i] = byte('0' + d.Int64())
	}
	return string(b)
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// String describes a session (debugging; no secrets).
func (s Session) String() string {
	return fmt.Sprintf("fake payment %s: %s %d rial", s.PaymentID, s.Status, s.Amount)
}
