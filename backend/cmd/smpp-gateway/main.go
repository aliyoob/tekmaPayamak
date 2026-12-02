// Command smpp-gateway holds SMPP binds to operators/aggregators and works
// the submit queues of SMPP provider accounts (jobs.SubmitQueue(id)) with
// messaging's generic submit worker. It always works jobs.QueueControl
// too, so its River client starts with zero SMPP accounts and queues
// ensured later are worked without a restart. Owner: smpp session.
//
// Once workers start, the smpp background loops (internal/app/wire_smpp.go)
// build the adapter of every active SMPP account with
// ProviderManager.Get — binds open at boot — declare their submit queues,
// persist bind status for the admin API every 5s and execute admin rebind
// requests. Push DLR/MO reach messaging through the forwarding sink in
// app.ProviderDeps(). Its River client never leads (cmd/worker must run
// alongside it).
//
// GATEWAY_METRICS_ADDR (optional; dev: 127.0.0.1:<prefix>83) serves
// /healthz, /status (JSON bind state and counters) and /metrics
// (Prometheus text). Bind it to a private address.
//
// Run exactly one gateway per set of SMPP accounts: binds are not leader-
// elected across gateway instances yet (docs/handoff/smpp.md).
//
// Shutdown is the same as cmd/worker: SIGINT/SIGTERM cancels the
// background tasks and starts a bounded soft stop of running jobs, then
// module closers run, then provider adapters close (each waits for its
// submits in flight, then unbinds), then the pool closes. A second signal
// kills the process.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"tekmapayamak/internal/app"
	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/platform/jalali"
	"tekmapayamak/internal/platform/logx"
	"tekmapayamak/internal/platform/serve"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "config:", err)
		os.Exit(2)
	}
	log := logx.New(cfg.LogLevel, cfg.LogFormat)
	if err := jalali.CheckTZ(); err != nil {
		log.Warn("timezone check failed", "err", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		stop()
	}()

	if err := run(ctx, cfg, log); err != nil {
		log.Error("smpp-gateway exited", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	a, err := app.New(ctx, app.ProcessSMPPGateway, cfg, log)
	if err != nil {
		return fmt.Errorf("init: %w", err)
	}
	defer a.Close()

	switch err := a.StartWorkers(ctx); {
	case errors.Is(err, app.ErrNoWorkers):
		// Only before any module registers workers (foundation state).
		log.Warn("no workers registered yet; idling until shutdown")
	case err != nil:
		return fmt.Errorf("start workers: %w", err)
	}

	// GATEWAY_METRICS_ADDR is this binary's reserved variable (CLAUDE.md,
	// Local dev); read here until platform/config carries it.
	metricsDone := make(chan error, 1)
	if addr := os.Getenv("GATEWAY_METRICS_ADDR"); addr != "" && a.SMPP() != nil {
		go func() {
			metricsDone <- serve.HTTP(ctx, log, "gateway-metrics", addr, a.SMPP().Handler(), 3*time.Second)
		}()
	} else {
		close(metricsDone)
	}

	log.Info("smpp-gateway running")
	select {
	case <-ctx.Done():
	case err := <-metricsDone:
		if err != nil {
			return err
		}
		<-ctx.Done()
	}
	log.Info("smpp-gateway stopping")
	return nil
}
