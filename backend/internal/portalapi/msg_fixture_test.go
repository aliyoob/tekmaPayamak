package portalapi

// Fixtures of the messaging area's handler tests (owner: messaging agent):
// core data seeded through the real core services of the test App.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/provideraccounts"
	"tekmapayamak/internal/settings"
	"tekmapayamak/internal/templates"
)

// msgUnitNet is the test tariff: 100 rial net per part, 10% VAT and 40
// rial levy per part, so one single-part message costs 150 rial.
const (
	msgUnitNet  = money.Rial(100)
	msgPerPart  = money.Rial(150)
	msgCredit   = money.Rial(10_000_000)
	msgReviewer = "01a23808-62ee-714f-86a8-bf57a36bbc7c"
)

type msgFixture struct {
	t       *testing.T
	env     *portalEnv
	ctx     context.Context
	account string // fake provider account id
}

func msgImpl[T any](t *testing.T, field any) T {
	t.Helper()
	v, ok := field.(T)
	if !ok {
		t.Fatalf("core field is %T", field)
	}
	return v
}

// newMsgFixture seeds the tariff, an always-open advertising window and a
// fake provider account.
func newMsgFixture(env *portalEnv) *msgFixture {
	t := env.t
	t.Helper()
	f := &msgFixture{t: t, env: env, ctx: context.Background()}
	a := env.app
	pricing := msgImpl[*billing.Pricing](t, a.Pricer)
	now := a.Clock.Now()
	if _, err := pricing.CreateTaxRate(f.ctx, now, 1000, 40, "test", ""); err != nil {
		t.Fatalf("tax rate: %v", err)
	}
	items := []billing.Item{
		{Channel: billing.ChannelSMS, Operator: billing.Wildcard, Encoding: billing.Wildcard, LineClass: billing.Wildcard, Unit: msgUnitNet},
		{Channel: billing.ChannelOTP, Operator: billing.Wildcard, Encoding: billing.Wildcard, LineClass: billing.Wildcard, Unit: msgUnitNet},
	}
	if _, err := pricing.CreatePriceList(f.ctx, "test", true, now, items, ""); err != nil {
		t.Fatalf("price list: %v", err)
	}
	store := msgImpl[*settings.Store](t, a.Settings)
	st, err := store.Get(f.ctx, a.DB)
	if err != nil {
		t.Fatal(err)
	}
	st.AdvertisingWindow = settings.Window{Start: 0, End: settings.MinutesPerDay}
	if err := db.WithTx(f.ctx, a.DB, func(tx pgx.Tx) error { return store.Save(f.ctx, tx, st, "") }); err != nil {
		t.Fatalf("settings: %v", err)
	}
	accounts := msgImpl[*provideraccounts.Service](t, a.ProviderAccounts)
	v, err := accounts.Create(f.ctx, provideraccounts.CreateInput{Name: "fake", Config: json.RawMessage(`{"kind":"fake"}`)})
	if err != nil {
		t.Fatalf("provider account: %v", err)
	}
	f.account = v.ID
	return f
}

// verify marks the account KYC-verified at level and active.
func (f *msgFixture) verify(tenantID string, level int) {
	f.t.Helper()
	if _, err := f.env.db.Exec(f.ctx, `UPDATE tenants SET kyc_status = 'verified', kyc_level = $2, status = 'active',
		updated_at = now() WHERE id = $1`, tenantID, level); err != nil {
		f.t.Fatalf("verify tenant: %v", err)
	}
}

// credit tops the wallet up by amount.
func (f *msgFixture) credit(tenantID string, amount money.Rial) {
	f.t.Helper()
	ledger := msgImpl[*billing.PGLedger](f.t, f.env.app.Ledger)
	if err := db.WithTx(f.ctx, f.env.db, func(tx pgx.Tx) error {
		_, err := ledger.Credit(f.ctx, tx, tenantID, billing.KindTopup, amount, "topup:"+ids.NewString(), "test")
		return err
	}); err != nil {
		f.t.Fatalf("credit: %v", err)
	}
}

// line creates an active SMS line of class served by the fake account and
// dedicates it to tenantID.
func (f *msgFixture) line(number, tenantID string, class lines.Class) lines.Record {
	f.t.Helper()
	ls := msgImpl[*lines.Service](f.t, f.env.app.Lines)
	r, err := ls.Create(f.ctx, lines.CreateInput{Number: number, Type: lines.TypeSMS, Class: class, ProviderAccountIDs: []string{f.account}})
	if err != nil {
		f.t.Fatalf("create line: %v", err)
	}
	if r, err = ls.Assign(f.ctx, r.ID, tenantID, false); err != nil {
		f.t.Fatalf("assign line: %v", err)
	}
	return r
}

// approveTemplate approves a customer's template as an admin would.
func (f *msgFixture) approveTemplate(id string) {
	f.t.Helper()
	ts := msgImpl[*templates.Service](f.t, f.env.app.Templates)
	if _, err := ts.Decide(f.ctx, id, true, "", msgReviewer); err != nil {
		f.t.Fatalf("approve template: %v", err)
	}
}

// msgMobiles returns n distinct mobiles.
func msgMobiles(start, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("0912%07d", start+i)
	}
	return out
}

// msgSend posts an SMS send with a fresh Idempotency-Key.
func (c *portalClient) msgSend(body map[string]any) portalResp {
	c.env.t.Helper()
	return c.do(http.MethodPost, "/sms/send", body, "Idempotency-Key", ids.NewString())
}

// msgID returns m[key] as a string (fails when absent).
func msgID(t *testing.T, m map[string]any, key string) string {
	t.Helper()
	s, ok := m[key].(string)
	if !ok || s == "" {
		t.Fatalf("%s missing in %v", key, m)
	}
	return s
}

// msgFirstRequestID is the first request id of a send result.
func msgFirstRequestID(t *testing.T, res map[string]any) string {
	t.Helper()
	ids, _ := res["requestIds"].([]any)
	if len(ids) == 0 {
		t.Fatalf("no requestIds in %v", res)
	}
	return ids[0].(string)
}

// msgStatus fails unless r has status and (when code != "") problem code.
func msgStatus(t *testing.T, what string, r portalResp, status int, code string) {
	t.Helper()
	if r.status != status || (code != "" && r.code() != code) {
		t.Fatalf("%s: %d %s, want %d %s", what, r.status, strings.TrimSpace(string(r.body)), status, code)
	}
}

func msgJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
