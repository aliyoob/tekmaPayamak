// Command worker runs background jobs: HTTP-provider submits, DLR and
// inbound polling, provider sync, outbound webhooks, scheduled campaigns.
// Its River client is the cluster leader (maintenance, periodic jobs), so
// it must run wherever cmd/smpp-gateway runs. It always works
// jobs.QueueControl besides the queues wiring declares, and runs the
// app.AddBackground tasks (messaging's reconciler for HTTP-provider
// accounts) once workers start. Owner: messaging session.
//
// Shutdown: SIGINT/SIGTERM cancels the background tasks and starts River's
// soft stop. Running jobs get up to WORKER_SOFT_STOP_TIMEOUT (default 45s)
// to finish before their contexts are cancelled; the whole stop is bounded
// (see app.StartWorkers). Give the process manager a stop grace period of
// at least WORKER_SOFT_STOP_TIMEOUT + 40s. A second signal kills the
// process.
//
// "worker seed-dev" (TEKMA_ENV=dev only) fills a development database with
// demo data through the core services and prints a live and a sandbox API
// key once; see seedDev.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"tekmapayamak/internal/app"
	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/platform/jalali"
	"tekmapayamak/internal/platform/logx"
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
	// After the first signal, restore default signal handling so a second
	// SIGINT/SIGTERM kills a shutdown that hangs.
	go func() {
		<-ctx.Done()
		stop()
	}()

	if len(os.Args) > 1 && os.Args[1] == "seed-dev" {
		if err := seedDev(ctx, cfg, log, os.Stdout); err != nil {
			log.Error("seed-dev failed", "err", err)
			os.Exit(1)
		}
		return
	}
	if err := run(ctx, cfg, log); err != nil {
		log.Error("worker exited", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	a, err := app.New(ctx, app.ProcessWorker, cfg, log)
	if err != nil {
		return fmt.Errorf("init: %w", err)
	}
	defer a.Close() // stops River (soft stop, bounded), then module closers, then the pool

	// ctx is the signal context: cancelling it begins River's soft stop.
	switch err := a.StartWorkers(ctx); {
	case errors.Is(err, app.ErrNoWorkers):
		// Only before any module registers workers (foundation state).
		log.Warn("no workers registered yet; idling until shutdown")
	case err != nil:
		return fmt.Errorf("start workers: %w", err)
	}
	log.Info("worker running", "soft_stop_timeout", cfg.WorkerSoftStopTimeout)
	<-ctx.Done()
	log.Info("worker stopping")
	return nil
}
