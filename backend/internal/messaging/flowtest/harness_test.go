package flowtest

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"tekmapayamak/internal/dlr"
	"tekmapayamak/internal/inbound"
	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/messaging"
	"tekmapayamak/internal/messaging/devcore"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/jobs"
	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/platform/secretbox"
	"tekmapayamak/internal/provideraccounts"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/providers/fake"
	"tekmapayamak/internal/routing"
	"tekmapayamak/internal/templates"
	"tekmapayamak/internal/tenant"
	"tekmapayamak/internal/webhooks"
)

type harness struct {
	t        *testing.T
	ctx      context.Context
	pool     *pgxpool.Pool
	clk      *clock.Fake
	core     *devcore.Core
	jobs     *jobs.Client
	reg      *providers.Registry
	fakes    *fake.Instances
	mgr      *providers.Manager
	msg      *messaging.Service
	dlr      *dlr.Service
	inb      *inbound.Service
	hooks    *webhooks.Service
	circuits *routing.Circuits

	tenant tenant.Tenant
	line   lines.Line
	acc1   provideraccounts.Record
	acc2   provideraccounts.Record
}

const credit = money.Rial(10_000_000)

func newHarness(t *testing.T) *harness {
	t.Helper()
	pool := dbtest.New(t)
	ctx := context.Background()
	if err := devcore.Setup(ctx, pool); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	clk := clock.NewFake(time.Now())
	jc, err := jobs.NewInsertOnly(pool, log)
	if err != nil {
		t.Fatal(err)
	}
	key, _ := secretbox.GenerateKey()
	box, err := secretbox.Parse("k1:"+key, "k1")
	if err != nil {
		t.Fatal(err)
	}
	reg := providers.NewRegistry()
	fakes := fake.Register(reg)
	mgr := providers.NewManager(reg, providers.FactoryDeps{Log: log, Clock: clk}, false)
	core := devcore.New(pool)
	circuits := routing.NewCircuits(core.Accounts, clk, log)
	hooks := &webhooks.Service{DB: pool, Box: box, Jobs: jc, Log: log, Clock: clk, AllowPrivate: true}
	msg := messaging.New(messaging.Deps{DB: pool, Jobs: jc, Log: log, Clock: clk,
		Ledger: core.Ledger, Pricer: core.Pricer, Tenants: core.Tenants, Lines: core.Lines, Templates: core.Templates,
		Accounts: core.Accounts, Settings: core.Settings,
		Planner:  &routing.Planner{Accounts: core.Accounts, Templates: core.Templates, Circuits: circuits},
		Circuits: circuits, Providers: mgr, Placement: reg.Placement, Webhooks: hooks})
	d := &dlr.Service{DB: pool, Jobs: jc, Messages: msg, Accounts: core.Accounts, Providers: mgr,
		Placement: reg.Placement, Log: log, Clock: clk}
	msg.DLR = d
	inb := &inbound.Service{DB: pool, Lines: core.Lines, Accounts: core.Accounts, Providers: mgr,
		Placement: reg.Placement, Messages: msg, Webhooks: hooks, Log: log, Clock: clk}

	h := &harness{t: t, ctx: ctx, pool: pool, clk: clk, core: core, jobs: jc, reg: reg, fakes: fakes, mgr: mgr,
		msg: msg, dlr: d, inb: inb, hooks: hooks, circuits: circuits}
	h.tenant = h.newTenant(devcore.TenantSpec{Name: "acme"})
	h.acc1 = h.newAccount("fake-1")
	h.acc2 = h.newAccount("fake-2")
	h.line = h.newLine("50001", lines.ClassService, h.tenant.ID, h.acc1.ID, h.acc2.ID)
	return h
}

func (h *harness) newTenant(spec devcore.TenantSpec) tenant.Tenant {
	h.t.Helper()
	tn, err := h.core.Tenants.CreateTenant(h.ctx, h.pool, spec)
	if err != nil {
		h.t.Fatal(err)
	}
	if err := h.core.Ledger.Credit(h.ctx, h.pool, tn.ID, credit); err != nil {
		h.t.Fatal(err)
	}
	return tn
}

func (h *harness) newAccount(name string) provideraccounts.Record {
	h.t.Helper()
	rec, err := h.core.Accounts.CreateAccount(h.ctx, h.pool, devcore.AccountSpec{Kind: providers.KindFake, Name: name,
		Config: json.RawMessage(`{"kind":"fake"}`)})
	if err != nil {
		h.t.Fatal(err)
	}
	return rec
}

func (h *harness) newLine(number string, class lines.Class, tenantID string, accounts ...string) lines.Line {
	h.t.Helper()
	l, err := h.core.Lines.CreateLine(h.ctx, h.pool, lines.Line{Number: number, Type: lines.TypeSMS, Class: class,
		Status: lines.StatusActive, TenantID: tenantID, Shared: tenantID == "", ProviderAccountIDs: accounts})
	if err != nil {
		h.t.Fatal(err)
	}
	return l
}

// template creates an approved OTP template of the tenant.
func (h *harness) template(body string) string {
	h.t.Helper()
	tpl, err := h.core.Templates.CreateTemplate(h.ctx, h.pool, templates.Template{TenantID: h.tenant.ID,
		Kind: templates.KindOTP, Body: body, Status: templates.StatusApproved})
	if err != nil {
		h.t.Fatal(err)
	}
	return tpl.ID
}

// fake returns the fake instance of an account (building it if needed).
func (h *harness) fake(acc provideraccounts.Record) *fake.Provider {
	h.t.Helper()
	if _, err := h.mgr.Get(acc.Account); err != nil {
		h.t.Fatal(err)
	}
	p, ok := h.fakes.Get(acc.ID)
	if !ok {
		h.t.Fatal("fake not built")
	}
	return p
}

func (h *harness) send(in messaging.SendInput) messaging.SendResult {
	h.t.Helper()
	res, err := h.trySend(in)
	if err != nil {
		h.t.Fatalf("Send: %v", err)
	}
	return res
}

// trySend sends live traffic; sandboxSend sends with a sandbox key.
func (h *harness) trySend(in messaging.SendInput) (messaging.SendResult, error) {
	in.Live = true
	return h.sendAs(in)
}

func (h *harness) sandboxSend(in messaging.SendInput) (messaging.SendResult, error) {
	in.Live = false
	return h.sendAs(in)
}

func (h *harness) sendAs(in messaging.SendInput) (messaging.SendResult, error) {
	if in.TenantID == "" {
		in.TenantID = h.tenant.ID
	}
	if in.Kind == "" {
		in.Kind = messaging.KindSMS
	}
	if in.Source == "" {
		in.Source = messaging.SourceAPI
	}
	if in.Kind == messaging.KindSMS && in.Body == "" {
		in.Body = "Hello"
	}
	return h.msg.Send(h.ctx, in)
}

// drain runs due submit, sandbox and dlr.push jobs until none is left.
func (h *harness) drain() {
	h.t.Helper()
	for range 100 {
		rows, err := h.pool.Query(h.ctx, `SELECT id, kind, args FROM river_job
			WHERE state IN ('available', 'scheduled', 'retryable') AND kind = ANY($1) AND scheduled_at <= $2
			ORDER BY priority, scheduled_at, id`, []string{"messaging.submit", "messaging.sandbox", "messaging.reroute", "dlr.push"}, h.clk.Now().Add(time.Second))
		if err != nil {
			h.t.Fatal(err)
		}
		type jobRow struct {
			id   int64
			kind string
			args []byte
		}
		var due []jobRow
		for rows.Next() {
			var j jobRow
			if err := rows.Scan(&j.id, &j.kind, &j.args); err != nil {
				h.t.Fatal(err)
			}
			due = append(due, j)
		}
		rows.Close()
		if len(due) == 0 {
			return
		}
		for _, j := range due {
			row := &rivertype.JobRow{ID: j.id, Kind: j.kind, EncodedArgs: j.args, State: rivertype.JobStateRunning}
			var werr error
			switch j.kind {
			case "messaging.submit":
				var a messaging.SubmitArgs
				_ = json.Unmarshal(j.args, &a)
				werr = (&messaging.SubmitWorker{S: h.msg}).Work(h.ctx, &river.Job[messaging.SubmitArgs]{JobRow: row, Args: a})
			case "messaging.sandbox":
				var a messaging.SandboxArgs
				_ = json.Unmarshal(j.args, &a)
				werr = (&messaging.SandboxWorker{S: h.msg}).Work(h.ctx, &river.Job[messaging.SandboxArgs]{JobRow: row, Args: a})
			case "messaging.reroute":
				var a messaging.RerouteArgs
				_ = json.Unmarshal(j.args, &a)
				werr = (&messaging.RerouteWorker{S: h.msg}).Work(h.ctx, &river.Job[messaging.RerouteArgs]{JobRow: row, Args: a})
			case "dlr.push":
				werr = h.runPush(j.args, row)
			}
			state := "completed"
			var snooze *river.JobSnoozeError
			if errors.As(werr, &snooze) {
				state = "scheduled"
			} else if werr != nil {
				h.t.Fatalf("job %s: %v", j.kind, werr)
			}
			if state == "completed" {
				_, err = h.pool.Exec(h.ctx, `UPDATE river_job SET state = 'completed', finalized_at = now() WHERE id = $1`, j.id)
			} else {
				_, err = h.pool.Exec(h.ctx, `UPDATE river_job SET state = 'scheduled', scheduled_at = $2 WHERE id = $1`,
					j.id, h.clk.Now().Add(time.Hour))
			}
			if err != nil {
				h.t.Fatal(err)
			}
		}
	}
	h.t.Fatal("drain: jobs keep coming")
}

func (h *harness) runPush(args []byte, _ *rivertype.JobRow) error {
	var a dlr.PushArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return err
	}
	return h.dlr.ApplyPush(h.ctx, a)
}

// message reloads a message.
func (h *harness) message(id string) *messaging.Message {
	h.t.Helper()
	m, err := h.msg.GetMessage(h.ctx, "", id)
	if err != nil {
		h.t.Fatal(err)
	}
	return m
}

func (h *harness) statuses(res messaging.SendResult) []providers.Status {
	h.t.Helper()
	out := make([]providers.Status, len(res.Messages))
	for i, m := range res.Messages {
		out[i] = h.message(m.ID).Status
	}
	return out
}

func (h *harness) totals(tenantID string) devcore.Totals {
	h.t.Helper()
	tot, err := h.core.Ledger.Totals(h.ctx, h.pool, tenantID)
	if err != nil {
		h.t.Fatal(err)
	}
	return tot
}

func (h *harness) count(sql string, args ...any) int {
	h.t.Helper()
	var n int
	if err := h.pool.QueryRow(h.ctx, sql, args...).Scan(&n); err != nil {
		h.t.Fatal(err)
	}
	return n
}

// pollDLR advances the clock and runs one DLR poll.
func (h *harness) pollDLR(advance time.Duration) {
	h.t.Helper()
	h.clk.Advance(advance)
	if err := h.dlr.PollOnce(h.ctx); err != nil {
		h.t.Fatal(err)
	}
}

func wantStatus(t *testing.T, got []providers.Status, want ...providers.Status) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("statuses = %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("statuses = %v, want %v", got, want)
		}
	}
}

func gross(res messaging.SendResult) money.Rial { return res.TotalPrice }

func eventCount(h *harness, eventType string) int {
	return h.count(`SELECT count(*) FROM webhook_deliveries WHERE event_type = $1`, eventType)
}
