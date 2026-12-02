package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/riverqueue/river"

	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/jobs"
	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/provideraccounts"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/providers/smpp"
	"tekmapayamak/internal/providers/smpp/smscsim"
)

// smppAccounts is a provideraccounts.Store with fixed active accounts.
type smppAccounts struct{ recs []provideraccounts.Record }

func (s smppAccounts) Get(_ context.Context, _ db.Querier, id string) (provideraccounts.Record, error) {
	for _, r := range s.recs {
		if r.ID == id {
			return r, nil
		}
	}
	return provideraccounts.Record{}, provideraccounts.ErrNotFound
}

func (s smppAccounts) ListActive(_ context.Context, _ db.Querier, kinds ...providers.Kind) ([]provideraccounts.Record, error) {
	var out []provideraccounts.Record
	for _, r := range s.recs {
		for _, k := range kinds {
			if r.Kind == k {
				out = append(out, r)
			}
		}
	}
	return out, nil
}

func (smppAccounts) RecordBalance(context.Context, db.Querier, string, money.Rial, time.Time) error {
	return nil
}
func (smppAccounts) RecordCheck(context.Context, db.Querier, string, provideraccounts.CheckResult) error {
	return nil
}
func (smppAccounts) RecordCircuit(context.Context, db.Querier, string, provideraccounts.CircuitState, time.Time) error {
	return nil
}

type smppNoopArgs struct{}

func (smppNoopArgs) Kind() string { return "app_it_smpp_noop" }

type smppNoopWorker struct {
	river.WorkerDefaults[smppNoopArgs]
}

func (smppNoopWorker) Work(context.Context, *river.Job[smppNoopArgs]) error { return nil }

type nopSink struct{}

func (nopSink) HandleStatus(context.Context, string, providers.StatusUpdate) error { return nil }
func (nopSink) HandleInbound(context.Context, providers.InboundMessage) error      { return nil }

// TestSMPPGatewayWiring: in the gateway, the smpp background loops build
// the active SMPP account's adapter (binds open without any submit),
// declare its submit queue and persist bind status, which the admin route
// serves; Close unbinds.
func TestSMPPGatewayWiring(t *testing.T) {
	pool := dbtest.New(t)
	log := slog.New(slog.DiscardHandler)
	a := newApp(ProcessSMPPGateway, config.Config{WorkerSoftStopTimeout: 5 * time.Second}, log)
	a.DB = pool
	jc, err := jobs.NewInsertOnly(pool, log)
	if err != nil {
		t.Fatal(err)
	}
	a.Jobs = jc
	// As New does: providers close (unbind) before the pool.
	a.OnClose(func() { closePool(pool, log, poolCloseTimeout) })
	a.OnClose(a.closeProviders)
	defer a.Close()

	sim := smscsim.New(smscsim.Config{}, log)
	if err := sim.Start("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	defer sim.Close()
	host, portS, _ := net.SplitHostPort(sim.Addr())
	port, _ := strconv.Atoi(portS)
	cfg, _ := json.Marshal(map[string]any{"kind": "smpp", "host": host, "port": port, "systemId": "tekma", "binds": 2})
	accID := ids.NewString()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := a.wireSMPP(ctx); err != nil {
		t.Fatal(err)
	}
	if a.SMPP() == nil {
		t.Fatal("runtime not registered")
	}
	if err := a.Providers.CheckConfig(providers.KindSMPP, cfg); err != nil {
		t.Fatal(err)
	}
	a.ProviderAccounts = smppAccounts{recs: []provideraccounts.Record{{
		Account: providers.Account{ID: accID, Kind: providers.KindSMPP, Config: cfg, Secret: "pw", Version: "v1"},
		Status:  provideraccounts.StatusActive,
	}}}
	a.EventSink = nopSink{}
	if err := a.publishEventSink(); err != nil {
		t.Fatal(err)
	}
	a.AddWorkers(func(w *river.Workers) error { return river.AddWorkerSafely(w, smppNoopWorker{}) })
	if err := a.StartWorkers(ctx); err != nil {
		t.Fatal(err)
	}

	waitUntil(t, 10*time.Second, "binds opened at boot", func() bool { return sim.Binds("tekma")["trx"] == 2 })
	waitUntil(t, 5*time.Second, "submit queue declared", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		_, ok := a.queues[jobs.SubmitQueue(accID)]
		return ok
	})
	waitUntil(t, 10*time.Second, "bind status persisted", func() bool {
		rows, err := a.SMPP().Store().ListBindStatus(ctx, accID)
		return err == nil && len(rows) == 2 && rows[0].State == smpp.StateBound && rows[1].State == smpp.StateBound
	})

	// The admin route (served by cmd/api) reads the persisted state.
	r := chi.NewRouter()
	for _, m := range a.AdminMounts() {
		if m.Owner == "smpp" {
			m.Mount(r)
		}
	}
	req := httptest.NewRequest("GET", "/smpp/binds?accountId="+accID, nil)
	req = req.WithContext(iam.WithAdmin(req.Context(), iam.AdminPrincipal{ID: "a", Permissions: []iam.Permission{iam.PermProvidersRead}}))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || strings.Count(w.Body.String(), `"state":"bound"`) != 2 {
		t.Fatalf("admin binds: %d %s", w.Code, w.Body)
	}

	a.Close()
	waitUntil(t, 5*time.Second, "unbound on close", func() bool { return len(sim.Binds("tekma")) == 0 })
}

func waitUntil(t *testing.T, d time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
