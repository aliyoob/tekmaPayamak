// Command smscsim is a local SMSC (SMPP 3.4 server) simulator for
// development, CI and load tests (internal/providers/smpp/smscsim). It
// never connects to a real SMSC and never delivers anything. Owner: smpp
// session.
//
// It listens on SMSCSIM_ADDR (dev: 127.0.0.1:<prefix>85; -addr overrides).
// Point an SMPP provider account at it, e.g.
//
//	{"kind":"smpp","host":"127.0.0.1","port":8385,"systemId":"tekma"}
//
// With -control ADDR it also serves an HTTP control API:
//
//	GET  /stats                      counters (JSON)
//	POST /mo?system=&from=&to=&text= inject an MO message (long texts are concatenated)
//	POST /drop                       drop every bind (tests reconnects)
//
// Behaviour flags: -latency/-jitter (submit_sm_resp delay), -tps
// (throttle above this rate per system_id), -throttle/-queuefull/-noresp
// (random share of submit_sm answered ESME_RTHROTTLED / ESME_RMSGQFUL / not
// at all), -dlr-delay/-dlr-jitter, -dlr-loss, -dlr-intermediate,
// -dlr-out-of-order, -dlr-format both|text|tlv, -dlr-decimal-id,
// -users sys:pass,… (empty accepts any bind).
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"tekmapayamak/internal/platform/logx"
	"tekmapayamak/internal/platform/serve"
	"tekmapayamak/internal/providers/smpp/smscsim"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "smscsim:", err)
		os.Exit(1)
	}
}

func run() error {
	defAddr := os.Getenv("SMSCSIM_ADDR")
	if defAddr == "" {
		defAddr = "127.0.0.1:2775"
	}
	var (
		addr         = flag.String("addr", defAddr, "SMPP listen address (default $SMSCSIM_ADDR)")
		control      = flag.String("control", "", "HTTP control listen address (empty = off)")
		users        = flag.String("users", "", "comma-separated system_id:password pairs (empty = accept any)")
		latency      = flag.Duration("latency", 0, "submit_sm_resp delay")
		jitter       = flag.Duration("jitter", 0, "extra random submit_sm_resp delay")
		tps          = flag.Int("tps", 0, "throttle above this many submit_sm/s per system_id (0 = off)")
		throttle     = flag.Float64("throttle", 0, "share of submit_sm answered ESME_RTHROTTLED")
		queueFull    = flag.Float64("queuefull", 0, "share of submit_sm answered ESME_RMSGQFUL")
		noResp       = flag.Float64("noresp", 0, "share of submit_sm left unanswered")
		dlrDelay     = flag.Duration("dlr-delay", 200*time.Millisecond, "receipt delay")
		dlrJitter    = flag.Duration("dlr-jitter", 0, "extra random receipt delay (reorders receipts)")
		dlrLoss      = flag.Float64("dlr-loss", 0, "share of receipts never sent")
		dlrInter     = flag.Bool("dlr-intermediate", false, "send ENROUTE before the final receipt")
		dlrOOO       = flag.Bool("dlr-out-of-order", false, "send the final receipt before the ENROUTE")
		dlrFormat    = flag.String("dlr-format", smscsim.DLRBoth, "receipt format: both|text|tlv")
		dlrDecimalID = flag.Bool("dlr-decimal-id", false, "decimal ids in receipt text (hex in submit_sm_resp)")
		logLevel     = flag.String("log-level", "info", "debug|info|warn|error")
	)
	flag.Parse()
	log := logx.New(*logLevel, "text")

	cfg := smscsim.Config{
		SubmitLatency: *latency, SubmitJitter: *jitter, MaxTPS: *tps,
		ThrottleProb: *throttle, QueueFullProb: *queueFull, NoResponseProb: *noResp,
		DLRDelay: *dlrDelay, DLRJitter: *dlrJitter, DLRLossProb: *dlrLoss,
		DLRIntermediate: *dlrInter, DLROutOfOrder: *dlrOOO, DLRFormat: *dlrFormat,
		DLRTextDecimalID: *dlrDecimalID,
	}
	if *users != "" {
		cfg.Credentials = map[string]string{}
		for _, u := range strings.Split(*users, ",") {
			sys, pw, ok := strings.Cut(strings.TrimSpace(u), ":")
			if !ok || sys == "" {
				return fmt.Errorf("-users: %q is not system_id:password", u)
			}
			cfg.Credentials[sys] = pw
		}
	}
	sim := smscsim.New(cfg, log)
	sim.RecordSubmits(false)
	if err := sim.Start(*addr); err != nil {
		return err
	}
	defer sim.Close()
	log.Info("smscsim listening", "addr", sim.Addr())

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *control != "" {
		go func() {
			if err := serve.HTTP(ctx, log, "smscsim-control", *control, controlHandler(sim, log), 2*time.Second); err != nil {
				log.Error("control server", "err", err)
				stop()
			}
		}()
	}
	<-ctx.Done()
	log.Info("smscsim stopping", "stats", fmt.Sprintf("%+v", sim.Stats()))
	return nil
}

func controlHandler(sim *smscsim.Server, log *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stats", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(sim.Stats())
	})
	mux.HandleFunc("POST /mo", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if err := r.ParseForm(); err == nil {
			for k, v := range r.PostForm {
				q[k] = v
			}
		}
		sys, from, to, text := q.Get("system"), q.Get("from"), q.Get("to"), q.Get("text")
		if sys == "" || from == "" || to == "" || text == "" {
			http.Error(w, "system, from, to and text are required", http.StatusBadRequest)
			return
		}
		sim.InjectMO(sys, from, to, text)
		log.Info("mo injected", logx.MSISDN("from", from), "to", to)
		w.WriteHeader(http.StatusAccepted)
	})
	mux.HandleFunc("POST /drop", func(w http.ResponseWriter, _ *http.Request) {
		sim.DropConnections()
		w.WriteHeader(http.StatusNoContent)
	})
	return mux
}
