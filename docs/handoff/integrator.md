# Integrator notes for the parallel sessions

State of `main` before the five sessions start: the foundation was reviewed (48 confirmed
findings) and fixed, then two more fix rounds settled the runtime rules below (control
queue, background tasks, base URL allowlist, sandbox, SMPP segments, capability source).
Contracts, conventions and decisions are in `CLAUDE.md`,
`docs/adr/0001-foundation.md` and the doc comments of each `contract.go` /
`internal/providers/*.go`. Below is what each session should pick up first because the
foundation now expects it. Write requests back in your own `docs/handoff/<session>.md`.

## All sessions

- `make env session=<name>` (own database and port block), `make db`, `make migrate`.
- Migrations are applied out of order: reference only your own module's objects or objects
  already on `main`; no cross-module foreign keys (store the UUID).
- Resolve provider adapters only through `a.ProviderManager.Get` with a freshly loaded
  account; never `a.Providers.Build`.
- Call `a.AddWorkers` / `a.AddPeriodicJob` unconditionally; gate queues by `a.Process`.
- Every working process (`cmd/worker`, `cmd/smpp-gateway`) works `jobs.QueueControl`
  ("control"), declared by `StartWorkers`, so River starts with zero provider accounts.
  All working processes fetch from it: put only jobs there that may run in any of them.
- Work that must run inside each working process goes in `a.AddBackground(name, fn)`
  (registered unconditionally; starts after `StartWorkers`, never in `cmd/api`; ctx
  cancelled at shutdown before River stops; an error return restarts it with backoff, a
  nil return ends it). Pass bounded contexts to `a.RemoveQueue`; a remove that timed out
  is completed by the next `RemoveQueue` or `EnsureQueue`.
- `providers.Account.Config` is the `core.yaml` `ProviderConfig` object as stored,
  including `kind`; adapters accept `kind` and reject a value other than their `Kind()`
  (`providers.DecodeConfig` implements the shared rules) and register the same checks
  with `providers.WithConfigCheck`, which `Registry.CheckConfig` runs without building.
- Sandbox (`sk_test_`, `APIKeyPrincipal.Live == false`): no real provider call, no wallet
  hold/charge, no limit accounting, in every environment (`internal/tenant/contract.go`).
- Integration tests: `dbtest` pools are capped at 4 connections (`TEST_DB_MAX_CONNS`);
  `pool_*` parameters in `TEST_DATABASE_URL` are fine.
- Process manager stop grace: `WORKER_SOFT_STOP_TIMEOUT` + 40s (was + 25s).

## core

- `core.yaml` ↔ `iam` consistency test (operation `x-permission`, `Permission` enum vs
  `iam.AllPermissions()`, `RoleName.x-role-permissions` vs `iam.RolePermissions`) and the
  strict middleware mapping operation names to permissions (fail closed).
- Session middleware: CSRF, and 403 `password_change_required` while
  `mustChangePassword`; break-glass/bootstrap CLI (`api create-admin`,
  `api reset-admin-password`) — also the dev seed admin.
- Generate the server as described in `backend/api/admin/README.md` (adds
  `oapi-codegen/runtime` v1.9.1 and `oapi-codegen/nullable` v1.2.0 to `go.mod`).
- Fill `a.Settings` (`settings.Reader`) and the other contract fields in `wire_core.go`.
- `provideraccounts`: `Account.Version` from a config-change timestamp that `Record*`
  writes never touch; `/check` uses `HealthChecker`, `EgressIPReporter` or
  `AccountSummarizer`; SMPP accounts answer 409 `gateway_only` (`ErrWrongProcess`).
- Provider credit and line sync jobs (`providers.AccountInspector`) and
  `provider_balance_snapshots` (via `Store.RecordBalance`).
- Tenants: DB `CHECK (status <> 'active' OR kyc_status = 'verified')`; KYC document and
  top-up receipt storage (choose disk-behind-interface or bytea; tell the integrator if a
  `platform/blobstore` is wanted).
- Migrations for idempotency keys, `tax_rates`, `provider_costs`, price-list versions;
  `sender_lines` with `UNIQUE(number)` and `inbound`.
- A `billing/billingtest` conformance suite for `billing.Ledger` (ref idempotency, closed
  holds, `ErrRefConflict`) that both the real ledger and messaging's fake run. It must
  cover the `Hold` replay rule: only `TenantID` and `Amount` are compared; a replay with a
  different `ExpiresAt` returns the original hold id and keeps the original `ExpiresAt`.
- Base URL allowlist: `a.Cfg.ProviderBaseURLAllowed(baseUrl)` (config field
  `ProviderBaseURLAllowlist` from `PROVIDER_BASE_URL_ALLOWLIST`, validated at startup;
  `config.DefaultPishgamRayanBaseURL` is always allowed) → else 422 `base_url_not_allowed`.
  Config only checks literal hosts; DNS names are not resolved.
- Store provider account config exactly as the admin API sent it (with `kind`), after
  `a.Providers.CheckConfig(kind, config)` (422 `invalid_config`; it builds nothing, so
  SMPP configs are validated in `cmd/api` too — never validate by building an adapter).
  `Account.Version` comes from `configUpdatedAt`, never the row-wide `updatedAt`.
- `core.yaml` 0.3.0 (already in the spec, now implement it): `ProviderConfigFake` lists
  the fake's options (same keys as `fake.Config`); `Line.inbound` (column on
  `sender_lines`; default `true` for `sms`, `false` for `voice`, also for lines created
  by `syncProviderLines`; `true` on a voice line → 422 `validation_failed` — a rule the
  spec added, confirm or relax it); `ProviderAccount.configUpdatedAt`, `lastCheck`,
  `circuitChangedAt` (from `provideraccounts.Record`); `ProviderTestSendResult.errorScope`
  (`Error.EffectiveScope()`) and `status` (`MessageStatus`).
- Four-eyes: `decideTopup` / `decideAdjustment` → 409 `four_eyes_violation` when the
  approver is the requester or the approver's account was created or password-reset by
  the requester. Later: deliver temporary passwords out of band via notify.

## messaging

- Use `providers.CanTransition` for every status change (`Supersedes` only for provider
  reports); `smsparts.Validate` at intake before quote/Hold; `SubmitRequest.Validate`
  before `Submit`; one `RecipientResult.Outcome` per recipient drives billing.
- Insert submit jobs with `jobs.Priority*` (OTP = 1).
- Reconciler = `a.AddBackground("provider-accounts", …)`, registered unconditionally; it
  runs in each working process for that process's accounts (HTTP kinds in `ProcessWorker`,
  SMPP in `ProcessSMPPGateway`): `a.EnsureQueue` / `a.RemoveQueue` (bounded ctx),
  `a.ProviderManager.Invalidate` for disabled/deleted accounts, and in the gateway an
  eager `a.ProviderManager.Get` for every active SMPP account so binds open at boot (you
  own this part; the smpp adapter only opens binds when built).
- Routing never reads live `Capabilities`: it picks accounts from `Line.ProviderAccountIDs`,
  template provider refs and circuit state. The submit worker (in the adapter's process)
  chunks by the live adapter's `Capabilities`, calls `Validate`, and fails over to the
  next account on a `ScopeCapability` error. See `wire_messaging.go`.
- Sandbox keys (`Live == false`): simulate outcomes in-process like the fake, in every
  environment; no Hold/Capture, no limit counting, no provider call.
- Set `a.EventSink`; it receives one `StatusUpdate` per recipient (SMPP segments are
  aggregated by the adapter under the first segment's id). Inbound poller splits the
  window on `InboundPage.Truncated`.
- `messaging.yaml` is self-contained (copy `Problem`, `x-permission` from core's enum).

## pishgamrayan

- `Register` with `PlacementAnyProcess`; Smart adapter implements `providers.Adapter` only.
- `GetMessage` with `markAsRead=false` + deterministic `ProviderRef`; return `Truncated`.
- Map status codes to `Error.Class` + `Error.Scope` + `Error.Status` (table in
  `docs/execution-plan.md` §5.1); `blackListCount` → `SubmitResult.ProviderDropped`;
  deliveryStatus 34 → `StatusUpdate.NotFound`.
- Implement `EgressIPReporter` (GetIp) and/or `AccountSummarizer`
  (GetIpCreditPrivateNumberPhonebook).
- Voice landlines: send `msisdn.National(c)` (the `0` form) until PishgamRayan confirms the
  `98` form. Consider running the post-send part of `Submit` under
  `context.WithoutCancel` so a soft-stop cancel never turns an accepted batch AMBIGUOUS.
- Use `FactoryDeps.HTTPClient` unchanged; apply `timeoutSeconds` only as a per-request
  context deadline (effective timeout `min(timeoutSeconds, PROVIDER_HTTP_TIMEOUT)`). An
  omitted `baseUrl` means `config.DefaultPishgamRayanBaseURL`. Decode config with
  `providers.DecodeConfig` (accepts `kind`, rejects unknown keys; pre-fill the `core.yaml`
  defaults) and register the same parser with `providers.WithConfigCheck` for both kinds.
- `cmd/pishgamsim` listens on `PISHGAMSIM_ADDR`.

## smpp

- `Register` with `PlacementGateway`; open binds in the background after the factory
  returns, release them in `Close`; never ack a PDU when `FactoryDeps.Sink` errors.
- Persist bind state for `cmd/api` (`api/admin/smpp.yaml`, `a.AddAdminRoutes("smpp", …)`).
- Multi-segment messages: one `RecipientResult` per recipient, `ProviderRef` = the first
  segment's `message_id`; keep the segment→message mapping in your `*_smpp_*` tables and
  send the sink one aggregated `StatusUpdate` per recipient (any UNDELIVERED/EXPIRED/
  REJECTED segment wins; DELIVERED only when every segment is delivered).
- Fold segment DLRs with `providers.AggregateSegments` (the shared rule above).
- Binds open when messaging's reconciler calls `ProviderManager.Get` in the gateway; the
  gateway always works `jobs.QueueControl`, so it starts with zero SMPP accounts. Decode
  config with `providers.DecodeConfig` (accepts `kind`) and register the same parser with
  `providers.WithConfigCheck`: core validates SMPP configs in `cmd/api` through it.
- `cmd/smscsim` listens on `SMSCSIM_ADDR`; gateway metrics/status on `GATEWAY_METRICS_ADDR`.

## admin

- Build against specs merged into `main` with orval MSW mocks; `x-enum-varnames` give the
  permission keys; PATCH sends only dirty fields (explicit `null` to clear).
