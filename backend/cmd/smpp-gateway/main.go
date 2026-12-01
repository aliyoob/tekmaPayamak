// Command smpp-gateway holds SMPP binds to operators/aggregators and works
// the submit queues of SMPP provider accounts (jobs.SubmitQueue(id)). It
// always works jobs.QueueControl too, so its River client starts with zero
// SMPP accounts and queues ensured later are worked without a restart.
// Binds open when messaging's reconciler (an app.AddBackground task, run
// once workers start) builds the adapters with ProviderManager.Get.
// Push DLR/MO reach messaging through the forwarding sink in
// app.ProviderDeps(). Its River client never leads (cmd/worker must run
// alongside it). Owner: smpp session.
//
// Shutdown is the same as cmd/worker: SIGINT/SIGTERM cancels the
// background tasks and starts a bounded soft stop of running jobs, then
// module closers run, then provider adapters (binds) close, then the pool
// closes. A second signal kills the process.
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
	log.Info("smpp-gateway running")
	<-ctx.Done()
	log.Info("smpp-gateway stopping")
	return nil
}
