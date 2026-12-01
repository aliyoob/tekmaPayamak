package app

import (
	"context"

	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/providers/pishgamrayan"
)

// wirePishgamRayan registers the PishgamRayan adapters in a.Providers with
// providers.PlacementAnyProcess: KindPishgamWS (SMS, OTP, DLR/inbound
// polling, account inspection, voice) and KindPishgamSmart (implements
// providers.Adapter and HealthChecker only; its typed SmartSMS client is
// for the future internal/smart module). Both register
// pishgamrayan.ParseConfig as their providers.ConfigCheck.
//
// The factories re-check an account's baseUrl against
// a.Cfg.ProviderBaseURLAllowed (core enforces it when an admin saves the
// account) and, in TEKMA_ENV dev and test, refuse the official endpoint so
// development never calls the real API: point accounts at cmd/pishgamsim
// (PISHGAMSIM_ADDR) instead.
//
// The adapters are stateless (no migrations, no closers). Periodic sync
// workers (voice file approval, SmartSMS request status) belong to the
// modules that own those records (voice, smart: unassigned in this
// phase) and are not registered here; provider credit and line sync are
// generic (providers.AccountInspector) and owned by core. Owner:
// pishgamrayan session.
func (a *App) wirePishgamRayan(ctx context.Context) error {
	_ = ctx
	pishgamrayan.Register(a.Providers, pishgamrayan.Options{
		AllowBaseURL:         a.Cfg.ProviderBaseURLAllowed,
		DenyOfficialEndpoint: a.Cfg.Env == config.EnvDev || a.Cfg.Env == config.EnvTest,
	})
	return nil
}
