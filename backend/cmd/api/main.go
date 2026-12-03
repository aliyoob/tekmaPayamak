// Command api serves the Admin API, the Public API and (when PORTAL_ADDR is
// set) the customer portal API.
//
// Usage:
//
//	api            serve both APIs (default)
//	api migrate    apply database migrations (goose + River)
//	api migrate-status
//	api genkey     print a new random secretbox key
//	api create-admin -email E -name N [-mobile M] [-roles super_admin,…]
//	               create an admin with a temporary password (printed once);
//	               the bootstrap for the first super admin and the dev seed
//	api reset-admin-password -email E [-reset-totp]
//	               break-glass: new temporary password (printed once),
//	               unlocks the account and revokes its sessions
//	api seed-portal [-pishgamsim URL] [-out .env.demo.local]
//	               dev/test only: idempotent customer portal demo data
//	               (provider account, shared lines, price list, the
//	               NOTIFY_SYSTEM_TENANT_ID account, a demo company at KYC
//	               level 2 and a fresh user); credentials go to the
//	               gitignored -out file and stdout
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"golang.org/x/sync/errgroup"

	"tekmapayamak/internal/adminapi"
	"tekmapayamak/internal/app"
	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/jalali"
	"tekmapayamak/internal/platform/logx"
	"tekmapayamak/internal/platform/migrate"
	"tekmapayamak/internal/platform/secretbox"
	"tekmapayamak/internal/platform/serve"
	"tekmapayamak/internal/portalapi"
	"tekmapayamak/internal/publicapi"
)

func main() {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	if cmd == "genkey" {
		k, err := secretbox.GenerateKey()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println(k)
		return
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "config:", err)
		os.Exit(2)
	}
	log := logx.New(cfg.LogLevel, cfg.LogFormat)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// After the first signal, restore default signal handling so a second
	// SIGINT/SIGTERM kills a shutdown that hangs.
	go func() {
		<-ctx.Done()
		stop()
	}()

	if err := run(ctx, cmd, cfg, log); err != nil {
		log.Error("api exited", "cmd", cmd, "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, cmd string, cfg config.Config, log *slog.Logger) error {
	switch cmd {
	case "migrate", "migrate-status":
		pool, err := db.Open(ctx, cfg.DatabaseURL)
		if err != nil {
			return err
		}
		defer pool.Close()
		if cmd == "migrate" {
			if err := migrate.Up(ctx, pool); err != nil {
				return err
			}
			log.Info("migrations applied")
			return nil
		}
		lines, err := migrate.Status(ctx, pool)
		for _, l := range lines {
			fmt.Println(l)
		}
		return err
	case "serve":
		return serveAPIs(ctx, cfg, log)
	case "create-admin", "reset-admin-password":
		return adminCommand(ctx, cmd, os.Args[2:], cfg, log)
	case "seed-portal":
		return seedPortalCommand(ctx, os.Args[2:], cfg, log, os.Stdout)
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}
}

func serveAPIs(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	if err := jalali.CheckTZ(); err != nil {
		log.Warn("timezone check failed", "err", err)
	}
	a, err := app.New(ctx, app.ProcessAPI, cfg, log)
	if err != nil {
		return err
	}
	// Runs after both servers returned: serve.HTTP cancels any request
	// still running after ShutdownTimeout, so the pool closes promptly.
	defer a.Close()

	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		return serve.HTTP(gctx, log, "admin", cfg.AdminAddr, adminapi.NewRouter(a), cfg.ShutdownTimeout)
	})
	g.Go(func() error {
		return serve.HTTP(gctx, log, "public", cfg.PublicAddr, publicapi.NewRouter(a), cfg.ShutdownTimeout)
	})
	if cfg.PortalAddr != "" {
		g.Go(func() error {
			return serve.HTTP(gctx, log, "portal", cfg.PortalAddr, portalapi.NewRouter(a), cfg.ShutdownTimeout)
		})
	} else {
		log.Info("PORTAL_ADDR is not set: the customer portal API is not served")
	}
	return g.Wait()
}
