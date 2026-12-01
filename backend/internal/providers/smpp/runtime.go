package smpp

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/providers"
)

// Runtime is the smpp kind of one process: it registers the factory, keeps
// track of the adapters built in this process (only the smpp-gateway
// builds any) and runs the gateway's per-process loops: bind status
// persistence, admin rebind requests, retention cleanup, and the eager
// binder (see Binder).
type Runtime struct {
	store    Store
	opts     Options
	log      *slog.Logger
	clock    clock.Clock
	instance string

	mu   sync.Mutex
	live map[*Adapter]struct{}
}

// NewRuntime returns a Runtime persisting to store. A nil log discards.
func NewRuntime(store Store, log *slog.Logger, clk clock.Clock, opts Options) *Runtime {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if clk == nil {
		clk = clock.System{}
	}
	return &Runtime{
		store: store, opts: opts, log: log.With("provider", "smpp"), clock: clk,
		instance: instanceID(), live: map[*Adapter]struct{}{},
	}
}

// instanceID names this gateway process in persisted bind rows.
func instanceID() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		h = "unknown"
	}
	return fmt.Sprintf("%s:%d", h, os.Getpid())
}

// Instance returns this process's instance id.
func (rt *Runtime) Instance() string { return rt.instance }

// Store returns the runtime's store.
func (rt *Runtime) Store() Store { return rt.store }

// Register adds KindSMPP to r with PlacementGateway and the config check.
func (rt *Runtime) Register(r *providers.Registry) {
	r.Register(providers.KindSMPP, providers.PlacementGateway, rt.Factory, providers.WithConfigCheck(CheckConfig))
}

// Factory is the providers.Factory of KindSMPP: it parses the config,
// builds the adapter and starts its binds in the background.
func (rt *Runtime) Factory(acc providers.Account, deps providers.FactoryDeps) (providers.Adapter, error) {
	cfg, err := ParseConfig(acc.Config)
	if err != nil {
		return nil, err
	}
	a, err := New(acc, cfg, deps, rt.store, rt.opts)
	if err != nil {
		return nil, err
	}
	rt.mu.Lock()
	rt.live[a] = struct{}{}
	rt.mu.Unlock()
	a.onClose = rt.closed
	return a, nil
}

// closed persists the final state of a closed adapter and forgets it.
func (rt *Runtime) closed(a *Adapter) {
	rt.mu.Lock()
	delete(rt.live, a)
	rt.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := rt.store.SaveBindStatus(ctx, a.Statuses(rt.instance, rt.clock.Now())); err != nil {
		rt.log.Warn("smpp: saving final bind status", "account", a.accountID, "err", err)
	}
}

// Adapters returns the live adapters of this process, by account id.
func (rt *Runtime) Adapters() []*Adapter {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	out := make([]*Adapter, 0, len(rt.live))
	for a := range rt.live {
		out = append(out, a)
	}
	slices.SortFunc(out, func(x, y *Adapter) int { return strings.Compare(x.accountID, y.accountID) })
	return out
}

// adapter returns the live adapter of accountID, or nil.
func (rt *Runtime) adapter(accountID string) *Adapter {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	for a := range rt.live {
		if a.accountID == accountID {
			return a
		}
	}
	return nil
}

// Snapshot returns the bind status of every live adapter.
func (rt *Runtime) Snapshot() []BindStatus {
	now := rt.clock.Now()
	var rows []BindStatus
	for _, a := range rt.Adapters() {
		rows = append(rows, a.Statuses(rt.instance, now)...)
	}
	return rows
}

// StatusInterval is how often the gateway persists bind status; rows not
// updated for 3 intervals are reported stale by the admin API.
const StatusInterval = 5 * time.Second

// RunStatusWriter persists the bind status of the live adapters every
// StatusInterval until ctx ends (an AddBackground task of the gateway).
func (rt *Runtime) RunStatusWriter(ctx context.Context) error {
	t := time.NewTicker(StatusInterval)
	defer t.Stop()
	for {
		if rows := rt.Snapshot(); len(rows) > 0 {
			wctx, cancel := context.WithTimeout(ctx, StatusInterval)
			if err := rt.store.SaveBindStatus(wctx, rows); err != nil && ctx.Err() == nil {
				rt.log.Warn("smpp: saving bind status", "err", err)
			}
			cancel()
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

// RunRebindPoller executes admin rebind requests for the accounts bound in
// this process (polling every 2s) until ctx ends.
func (rt *Runtime) RunRebindPoller(ctx context.Context) error {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
		reqs, err := rt.store.PendingRebinds(ctx)
		if err != nil {
			if ctx.Err() == nil {
				rt.log.Warn("smpp: reading rebind requests", "err", err)
			}
			continue
		}
		for _, r := range reqs {
			a := rt.adapter(r.AccountID)
			if a == nil {
				continue // not bound here; Cleanup expires it
			}
			rt.log.Info("smpp: rebind requested", "account", r.AccountID, "by", r.RequestedBy)
			a.Rebind()
			if err := rt.store.DoneRebind(ctx, r); err != nil && ctx.Err() == nil {
				rt.log.Warn("smpp: completing rebind request", "err", err)
			}
		}
	}
}

// Retention of the adapter's own tables.
const (
	// MappingRetention keeps segment mappings for receipts that arrive
	// late (validity periods are at most a few days).
	MappingRetention = 7 * 24 * time.Hour
	// MOPartRetention drops parts of concatenated MO messages that never
	// completed, and stale rebind requests.
	MOPartRetention = 24 * time.Hour
)

// RunCleanup applies the retention hourly until ctx ends.
func (rt *Runtime) RunCleanup(ctx context.Context) error {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		now := rt.clock.Now()
		cctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		if err := rt.store.Cleanup(cctx, now.Add(-MappingRetention), now.Add(-MOPartRetention)); err != nil && ctx.Err() == nil {
			rt.log.Warn("smpp: retention cleanup", "err", err)
		}
		cancel()
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

// Handler serves the gateway's status and metrics (GATEWAY_METRICS_ADDR):
//
//	GET /healthz  — 200 "ok"
//	GET /status   — JSON: instance, bind rows and account counters
//	GET /metrics  — Prometheus text format
func (rt *Runtime) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, _ *http.Request) {
		type account struct {
			AccountID string           `json:"accountId"`
			Name      string           `json:"name"`
			Host      string           `json:"host"`
			BindType  string           `json:"bindType"`
			TPS       int              `json:"tps"`
			RateNow   float64          `json:"rateNow"`
			Counters  map[string]int64 `json:"counters"`
		}
		out := struct {
			Instance string       `json:"instance"`
			Accounts []account    `json:"accounts"`
			Binds    []BindStatus `json:"binds"`
		}{Instance: rt.instance, Binds: rt.Snapshot()}
		for _, a := range rt.Adapters() {
			out.Accounts = append(out.Accounts, account{
				AccountID: a.accountID, Name: a.name, Host: a.cfg.Host, BindType: a.cfg.BindType,
				TPS: a.cfg.TPS, RateNow: a.rate.current(), Counters: a.metrics.snapshot(),
			})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		rt.writeMetrics(w)
	})
	return mux
}

func (m *adapterMetrics) snapshot() map[string]int64 {
	return map[string]int64{
		"calls":             m.Calls.Load(),
		"recipients_ok":     m.RecipientsOK.Load(),
		"recipients_retry":  m.RecipientsRetry.Load(),
		"recipients_reject": m.RecipientsReject.Load(),
		"recipients_ambig":  m.RecipientsAmbig.Load(),
		"receipts_applied":  m.ReceiptsApplied.Load(),
		"receipts_unknown":  m.ReceiptsUnknown.Load(),
		"receipts_nomatch":  m.ReceiptsNoMatch.Load(),
		"status_reported":   m.StatusReported.Load(),
		"inbound_reported":  m.InboundReported.Load(),
		"sink_errors":       m.SinkErrors.Load(),
		"store_errors":      m.StoreErrors.Load(),
		"deliver_busy":      m.DeliverBusy.Load(),
	}
}

// Metrics returns the account counters (tests, load reports).
func (a *Adapter) Metrics() map[string]int64 { return a.metrics.snapshot() }

func (rt *Runtime) writeMetrics(w http.ResponseWriter) {
	var b strings.Builder
	states := []string{StateConnecting, StateBound, StateBackoff, StateClosed}
	b.WriteString("# HELP smpp_bind_state 1 for the bind's current state.\n# TYPE smpp_bind_state gauge\n")
	rows := rt.Snapshot()
	for _, r := range rows {
		for _, s := range states {
			v := 0
			if r.State == s {
				v = 1
			}
			fmt.Fprintf(&b, "smpp_bind_state{account=%q,role=%q,bind=\"%d\",state=%q} %d\n", r.AccountID, r.Role, r.Index, s, v)
		}
	}
	gauge := func(name, help string, f func(BindStatus) int64, typ string) {
		fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, typ)
		for _, r := range rows {
			fmt.Fprintf(&b, "%s{account=%q,role=%q,bind=\"%d\"} %d\n", name, r.AccountID, r.Role, r.Index, f(r))
		}
	}
	gauge("smpp_window_in_flight", "submit_sm awaiting submit_sm_resp.", func(r BindStatus) int64 { return int64(r.InFlight) }, "gauge")
	gauge("smpp_submit_sm_total", "submit_sm written.", func(r BindStatus) int64 { return r.Submitted }, "counter")
	gauge("smpp_submit_sm_accepted_total", "submit_sm_resp ESME_ROK.", func(r BindStatus) int64 { return r.Accepted }, "counter")
	gauge("smpp_submit_sm_refused_total", "submit_sm_resp with an error status.", func(r BindStatus) int64 { return r.Refused }, "counter")
	gauge("smpp_submit_sm_throttled_total", "ESME_RTHROTTLED / ESME_RMSGQFUL.", func(r BindStatus) int64 { return r.Throttled }, "counter")
	gauge("smpp_submit_sm_no_response_total", "submit_sm without submit_sm_resp.", func(r BindStatus) int64 { return r.NoResponse }, "counter")
	gauge("smpp_receipts_total", "Delivery receipts received.", func(r BindStatus) int64 { return r.Receipts }, "counter")
	gauge("smpp_mo_total", "MO deliver_sm received.", func(r BindStatus) int64 { return r.MO }, "counter")
	gauge("smpp_binds_total", "Successful binds.", func(r BindStatus) int64 { return r.Binds }, "counter")
	gauge("smpp_bind_errors_total", "Failed binds and dropped connections.", func(r BindStatus) int64 { return r.BindErrors }, "counter")
	b.WriteString("# HELP smpp_account_events_total Account-level adapter counters.\n# TYPE smpp_account_events_total counter\n")
	for _, a := range rt.Adapters() {
		snap := a.metrics.snapshot()
		keys := make([]string, 0, len(snap))
		for k := range snap {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, "smpp_account_events_total{account=%q,event=%q} %d\n", a.accountID, k, snap[k])
		}
		fmt.Fprintf(&b, "smpp_rate_limit{account=%q} %g\n", a.accountID, a.rate.current())
	}
	_, _ = w.Write([]byte(b.String()))
}
