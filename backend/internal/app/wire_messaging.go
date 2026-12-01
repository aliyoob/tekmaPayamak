package app

import "context"

// wireMessaging wires messaging, routing, dlr, inbound, webhooks and the
// Public API services. Owner: messaging session. It:
//   - sets a.EventSink (adapters reach it through the forwarding sink in
//     a.ProviderDeps(), published when New returns, so wiring order does
//     not matter). The sink gets one StatusUpdate per recipient: an SMPP
//     adapter aggregates the DLRs of a multi-segment message itself and
//     reports it under the recipient's primary ProviderRef (the first
//     segment's message_id), see providers.EventSink;
//   - registers workers via a.AddWorkers and periodic jobs (DLR/inbound
//     pollers) via a.AddPeriodicJob, unconditionally in every process;
//   - declares queues gated by a.Process: fixed queues (dlr, inbound,
//     webhooks, …) and HTTP-provider submit queues in ProcessWorker, SMPP
//     submit queues in ProcessSMPPGateway (jobs.SubmitQueue(accountID)).
//     jobs.QueueControl is declared by StartWorkers in both, so their River
//     clients start even with zero accounts of their kind;
//   - registers the reconciler with a.AddBackground, unconditionally. It
//     runs in every working process (never in cmd/api) for the accounts
//     that process works: HTTP-provider kinds in ProcessWorker, gateway
//     kinds (SMPP) in ProcessSMPPGateway. It keeps submit queues in line
//     with the provider accounts via a.EnsureQueue / a.RemoveQueue (bounded
//     contexts derived from the task's ctx), calls
//     a.ProviderManager.Invalidate for disabled/deleted accounts, and in
//     the gateway calls a.ProviderManager.Get for every active SMPP account
//     at start and after each change, so binds open at boot and follow
//     edits (the SMPP adapter only opens binds when it is built);
//   - routes without live Capabilities. Routing (which may run at intake
//     in cmd/api) picks provider accounts only from the line
//     (lines.Line.ProviderAccountIDs), the template's provider refs
//     (templates.Directory.ProviderRef) and circuit state, so it can plan
//     SMPP routes and OTP failover although SMPP adapters exist only in
//     the gateway (Manager.Get returns providers.ErrWrongProcess
//     elsewhere);
//   - chunks in the submit worker, which runs in the process where the
//     adapter lives (cmd/worker for HTTP accounts, cmd/smpp-gateway for
//     SMPP): it gets the adapter from a.ProviderManager.Get, splits by the
//     live adapter's Capabilities (MaxRecipientsPerCall, MaxTotalParts) and
//     calls SubmitRequest.Validate; a providers.ScopeCapability error (e.g.
//     CodeUnsupportedKind) fails over to the next account of the route;
//   - handles sandbox traffic (tenant.APIKeyPrincipal.Live == false) in
//     every environment without any provider call, wallet hold or limit
//     accounting: outcomes are simulated in-process (see the tenant
//     contract);
//   - resolves adapters only through a.ProviderManager.Get with a freshly
//     loaded providers.Account (never a.Providers.Build);
//   - registers admin routes via a.AddAdminRoutes("messaging", ...).
func (a *App) wireMessaging(ctx context.Context) error {
	_ = ctx
	return nil
}
