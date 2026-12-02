package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"tekmapayamak/internal/app"
	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/messaging/devcore"
	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/providers"
)

// seedDev creates demo data in the devcore stand-ins (dev only, while core
// has not wired the contracts): a verified tenant with 10,000,000 rial, a
// live and a sandbox API key, a fake provider account that auto-delivers
// and a service line 50004000. It prints the keys once.
func seedDev(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	if cfg.Env != config.EnvDev {
		return errors.New("seed-dev runs only with TEKMA_ENV=dev")
	}
	a, err := app.New(ctx, app.ProcessWorker, cfg, log)
	if err != nil {
		return err
	}
	defer a.Close()
	svc := a.Messaging()
	if svc == nil || svc.DevCore == nil {
		return errors.New("core contracts are wired: create tenants and accounts through the admin API instead")
	}
	core := svc.DevCore
	tn, err := core.Tenants.CreateTenant(ctx, a.DB, devcore.TenantSpec{Name: "demo"})
	if err != nil {
		return err
	}
	if err := core.Ledger.Credit(ctx, a.DB, tn.ID, 10_000_000); err != nil {
		return err
	}
	live, _, err := core.Tenants.CreateAPIKey(ctx, a.DB, tn.ID, true, devcore.AllScopes(), nil)
	if err != nil {
		return err
	}
	test, _, err := core.Tenants.CreateAPIKey(ctx, a.DB, tn.ID, false, devcore.AllScopes(), nil)
	if err != nil {
		return err
	}
	acc, err := core.Accounts.CreateAccount(ctx, a.DB, devcore.AccountSpec{Kind: providers.KindFake, Name: "fake (dev)",
		Config: json.RawMessage(`{"kind":"fake","autoDeliver":true,"autoDeliverAfter":"5s"}`)})
	if err != nil {
		return err
	}
	line, err := core.Lines.CreateLine(ctx, a.DB, lines.Line{Number: "50004000", Type: lines.TypeSMS, Class: lines.ClassService,
		Status: lines.StatusActive, TenantID: tn.ID, ProviderAccountIDs: []string{acc.ID}})
	if err != nil {
		return err
	}
	fmt.Printf("tenant   %s\nline     %s (fake account %s)\nlive key %s\ntest key %s\n", tn.ID, line.Number, acc.ID, live, test)
	return nil
}
