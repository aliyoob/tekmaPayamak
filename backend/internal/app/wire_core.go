package app

import "context"

// wireCore wires core modules: iam, audit, tenant, lines, billing,
// templates, provideraccounts, settings. Owner: core session. Set the
// contract fields (a.Ledger, a.Pricer, a.Tenants, a.Lines, a.Templates,
// a.ProviderAccounts, a.Settings) and register admin routes via
// a.AddAdminRoutes("core", ...); per-route RBAC uses iam.RequirePermission.
// Provider adapters come from a.ProviderManager (admin "check" of an SMPP
// account gets providers.ErrWrongProcess outside the gateway and reads the
// bind state the gateway persists). Provider account config from the admin
// API is stored as sent (with "kind"), after a.Providers.CheckConfig (422
// invalid_config; works for gateway kinds too, it builds nothing) and
// a.Cfg.ProviderBaseURLAllowed for baseUrl (422 base_url_not_allowed). Periodic work (hold expiry, provider
// credit and line sync via providers.AccountInspector) goes through
// a.AddWorkers and a.AddPeriodicJob, called unconditionally (see the
// package doc).
func (a *App) wireCore(ctx context.Context) error {
	_ = ctx
	return nil
}
