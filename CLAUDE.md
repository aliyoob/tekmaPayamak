# tekmaPayamak — engineering conventions

Iranian SMS platform (پنل پیامکی): Go backend + Next.js admin panel.
Read first: `docs/execution-plan.md` (what we build), `docs/adr/0001-foundation.md`
(how and why); the customer panel (`portal/`, `/portal/v1`, with KYC) is planned in
`docs/customer-panel-plan.md` and its state is in `docs/handoff/portal.md`. The user writes in Persian: user-facing text (admin UI, docs for the
user, PR descriptions' summary) is Persian; code, identifiers and comments are English.

## Hard rules

- **No Docker** on this machine. Do not install Docker or Docker-based tooling.
  Do not install other global software (brew, global npm) without asking the user.
  Go tools run via `go tool …` (declared in `backend/go.mod`); frontend deps via pnpm in `admin/`.
- **Never send real SMS / never call the real PishgamRayan API** from dev or tests.
  It requires a whitelisted Iranian server IP and costs money. Use `providers/fake`
  or the PishgamRayan simulator (`cmd/pishgamsim`, owned by the pishgamrayan session).
- Never log full phone numbers, tokens, passwords, API keys or TOTP secrets. Use
  `logx.MSISDN` / `logx.MaskMSISDN` (they mask digits only, so any phone-like string —
  raw, formatted, landline — is safe). Secrets at rest go through `platform/secretbox`.
- When several sessions work at the same time, each stays inside the paths it was given
  (by default its row in the table below). If you need a change elsewhere, do not edit
  it — write the request in `docs/handoff/<your-session>.md` and work around it locally
  (adapter/fake in your own package) until the integrator applies it.

## Ownership

The parallel-branch phase ended on 2026-12-02: all five branches are merged into `main`
and the integrator applied the handoff requests (status table in
`docs/handoff/integrator.md`). The table below is now **informational**: it says who
knows a module best and whom to notify about a change. A session working alone on `main`
may edit across modules; contract and spec rules below still apply. A new parallel phase
starts with the integrator assigning paths again.

| Session | Owns |
|---|---|
| integrator (main) | `CLAUDE.md`, `docs/adr/**`, `docs/execution-plan.md`, `backend/internal/platform/**`, `backend/internal/providers/*.go` (provider contract, incl. `manager.go`), `backend/internal/providers/fake/**`, `backend/internal/app/app.go` (+ its tests, `imports_test.go`), `backend/migrations/embed.go`, migrations `*_foundation_*` (frozen), `backend/api/admin/README.md`, `backend/Makefile`, `backend/.env.example` |
| core | `internal/{iam,audit,tenant,lines,billing,templates,provideraccounts,settings,adminapi}/**` (incl. their `contract.go`: `iam/contract.go`, `settings/**`), `internal/app/wire_core.go`, `cmd/api/**`, `api/admin/core.yaml`, migrations `*_{iam,audit,tenant,lines,billing,templates,provideraccounts,settings}_*` |
| pishgamrayan | `internal/providers/pishgamrayan/**`, `cmd/pishgamsim/**`, `internal/app/wire_pishgamrayan.go`, `api/admin/pishgamrayan.yaml` (only if it needs admin endpoints), migrations `*_pishgamrayan_*` |
| smpp | `internal/providers/smpp/**`, `cmd/smpp-gateway/**`, `cmd/smscsim/**`, `internal/app/wire_smpp.go`, `api/admin/smpp.yaml` (bind status, rebind), migrations `*_smpp_*` |
| messaging | `internal/{messaging,routing,dlr,inbound,webhooks,publicapi}/**`, `cmd/worker/**`, `internal/app/wire_messaging.go`, `api/public/**`, `api/admin/messaging.yaml`, migrations `*_{messaging,routing,dlr,inbound,webhooks}_*` |
| admin | `admin/**` |
| portal | `portal/**`, `packages/**`, `pnpm-workspace.yaml`, `internal/{customers,notify,kyc,payments,contacts,support,portalapi}/**`, `internal/app/wire_{customers,kyc,contacts}.go`, `api/portal/**`, `api/admin/{kyc,support}.yaml`, migrations `*_{customers,notify,kyc,payments,contacts,support}_*` |
| unassigned (sprint 5+) | `internal/{voice,smart,reports}/**` — no owner yet; the integrator assigns one before work starts (voice file approval and SmartSMS status sync workers belong to voice/smart, see `docs/handoff/pishgamrayan.md`) |

Everyone may add Go dependencies (`go.mod`/`go.sum` conflicts are resolved at merge with
`go mod tidy`) and write their own `docs/handoff/<session>.md`.

Open follow-ups the integrator tracks (details in `docs/handoff/integrator.md`):
**devcore** — `internal/messaging/devcore` (Postgres stand-ins of the core
contracts in `devcore_*` tables) is test-only: wiring uses the real core modules in
every environment, and messaging's flow tests and ledger suite still run on it; its
`Create*` helpers also insert inert shadow rows into the real core tables so the
cross-module foreign keys hold. New tests use the real core services; devcore is
deleted once the flow tests move to them.

Contract files (`*/contract.go`, `internal/providers/*.go`): the owner may make **additive**
changes (new methods on new optional interfaces, new fields, new constants). Changing or
removing existing exported API needs an entry in `docs/handoff/<session>.md` first.
New environment variables are fields in `platform/config` (integrator): request them by
handoff. Binaries a session owns (`cmd/pishgamsim`, `cmd/smscsim`) read their own reserved
variable (table under "Local dev") in `main`.

The foundation migration `20261201000000_foundation_settings.sql` is frozen; core seeds or
overrides defaults with its own `*_settings_*` migration. `app_settings` key names and JSON
shapes are fixed by the `settings.Key*` constants.

### Admin API specs (`backend/api/admin/`, rules in its `README.md`)

- `core.yaml` (core) owns the shared shapes: the `Permission` enum (= `iam.Perm*` values),
  `RoleName`, `Problem`, and the per-kind provider account config (`ProviderConfigPishgamWS`,
  `ProviderConfigPishgamSmart`, `ProviderConfigSMPP`, `ProviderConfigFake`). Adapters must
  accept exactly those config keys; a key change starts in `core.yaml` (handoff to core).
- `messaging.yaml`, `smpp.yaml`, `pishgamrayan.yaml` are self-contained for code generation:
  they copy the `Problem` schema and use `x-permission` values from core's `Permission` enum.
  Their routes are mounted with `a.AddAdminRoutes("<owner>", …)` and served by `cmd/api`, so
  gateway-only state (SMPP binds) is read from what `cmd/smpp-gateway` persists.
- The admin session builds against the specs merged into `main` plus orval MSW mocks; it
  never needs another session's server running.

## Backend (Go, `backend/`)

- Go 1.27, module `tekmapayamak`. Modular monolith: binaries `cmd/api` (Admin API on
  `ADMIN_ADDR` + Public API on `PUBLIC_ADDR`), `cmd/worker`, `cmd/smpp-gateway`.
- **Composition root** `internal/app`. Each owner wires only in its own `wire_<owner>.go`;
  expose services via `App` fields typed by `contract.go` interfaces (`a.Ledger`, `a.Pricer`,
  `a.Tenants`, `a.Lines`, `a.Templates`, `a.ProviderAccounts`, `a.Settings` — core;
  `a.EventSink` — messaging); contribute admin routes with `a.AddAdminRoutes(owner, …)`.
  Optional contract extensions are type-asserted: `lines.TenantLister` /
  `templates.TenantLister` (`ListForTenant`, used by `GET /v1/lines` and `/v1/templates`).
- **Import rule** (enforced by `internal/app/imports_test.go`): modules under `internal/`
  never import `internal/app`, `internal/adminapi`, `internal/publicapi` or
  `internal/portalapi`. Only those edge packages and `cmd/*` import `app`, and `app` never
  imports them. Admin authorization
  lives in `internal/iam/contract.go` (`iam.Permission` constants, `iam.RolePermissions`,
  `iam.RequirePermission(p)`, `iam.AdminFrom`/`WithAdmin`); the Public API principal in
  `internal/tenant/contract.go` (`tenant.APIKeyFrom`/`WithAPIKey`).
- **Providers.** Adapters register in `a.Providers` with
  `Registry.Register(kind, placement, factory)`: `KindSMPP` → `providers.PlacementGateway`,
  everything else → `PlacementAnyProcess`. Factories return a `providers.Adapter` (plus the
  optional interfaces it supports), never block on network I/O, and release long-lived
  resources in `Close` (`providers.Closer`). Modules obtain adapters **only** through
  `a.ProviderManager.Get(account)` with a freshly loaded account — never `Registry.Build` —
  and call `a.ProviderManager.Invalidate(id)` for disabled/deleted accounts. Gateway-only
  kinds return `providers.ErrWrongProcess` outside `cmd/smpp-gateway`. `Account.Version`
  changes on configuration edits only, never on runtime-state writes (balance, check,
  circuit). Push events go to `FactoryDeps.Sink`, a forwarding proxy that returns
  `app.ErrEventSinkNotWired` until `app.New` returns: never acknowledge a PDU on a sink error.
  Contract essentials (doc comments in `internal/providers` are authoritative):
  `SubmitRequest.Validate(caps)` before `Submit` (`MaxTotalParts`, MSISDNs unique per
  request); one `RecipientResult.Outcome` per recipient; `Error` = `Class` (what to do over
  time) + `Scope` (what is broken), `RouteIndependent()`, `FinalStatus()`;
  `providers.CanTransition` is the one message lifecycle table (`Supersedes` only for
  provider reports); `PullInbound` is non-destructive and sets `Truncated` (split the
  window); voice groups through the optional `providers.VoiceGroupManager` (neutral
  `providers.VoiceGroup{Ref, Title}`). Local dev/tests use `providers/fake`
  (`a.FakeProviders` in dev/test; account config such as
  `{"kind":"fake","autoDeliver":true}`) or the simulators (`make run-pishgamsim`,
  `make run-smscsim`).
  - `Account.Config` is the `core.yaml` `ProviderConfig` object exactly as stored,
    **including `kind`**: adapters accept `kind` and reject a value other than their
    `Kind()`, reject unknown keys — keys match exactly, case included (`baseURL` is not
    `baseUrl`) — and apply the `core.yaml` defaults
    (`providers.DecodeConfig` does the shared part). Register the same checks with
    `providers.WithConfigCheck`: core validates admin input with
    `a.Providers.CheckConfig` (builds nothing, so it works for SMPP in `cmd/api`).
  - **Capabilities:** routing picks accounts only from lines (`Line.ProviderAccountIDs`),
    template provider refs and circuit state — never live `Capabilities` (SMPP adapters
    exist only in the gateway). The submit worker, which runs where the adapter lives,
    chunks by the live adapter's `Capabilities` and calls `Validate`; a `ScopeCapability`
    error fails over to the next account.
  - **SMPP segments:** one `RecipientResult` per recipient whatever the segment count,
    `ProviderRef` = the first segment's id; the adapter maps segments in its own
    `*_smpp_*` tables and sends the sink one aggregated `StatusUpdate` per recipient
    (any UNDELIVERED/EXPIRED/REJECTED segment wins; DELIVERED only when all are;
    `providers.AggregateSegments` implements the rule).
  - **HTTP timeout:** adapters use `FactoryDeps.HTTPClient` unchanged; an account's
    `timeoutSeconds` is only a per-request context deadline, so the effective timeout is
    `min(timeoutSeconds, PROVIDER_HTTP_TIMEOUT)`.
  - **Base URLs:** `Cfg.ProviderBaseURLAllowed(url)` (from `PROVIDER_BASE_URL_ALLOWLIST`;
    the official `config.DefaultPishgamRayanBaseURL` is always allowed, an empty list
    allows only it) decides 422 `base_url_not_allowed`. The PishgamRayan factories check
    it again when they build an adapter, and in `TEKMA_ENV` `dev` and `test` they refuse
    the official endpoint outright (`pishgamrayan.Options.DenyOfficialEndpoint`), so no
    dev or test process can reach the real API: point accounts at your pishgamsim.
- **Database:** PostgreSQL (local Homebrew 14 in dev; SQL must work on 14+). `pgx/v5` pool,
  queries with `sqlc` (one `sqlc.yaml` per module, schema = `../../migrations`), or plain
  pgx for dynamic queries. Transactions via `db.WithTx`; module methods that participate in
  cross-module atomic work take a `pgx.Tx` / `db.Querier`.
- **Migrations:** goose, `backend/migrations/YYYYMMDDHHMMSS_<module>_<desc>.sql`
  (`make new-migration name=<module>_<desc>`; `<module>` is a directory under `internal/` or
  `internal/providers/`, enforced by a test). They are **applied out of order on purpose**
  (branches merge in any order; goose runs with out-of-order allowed and a Postgres session
  lock). So a migration may reference only its own module's objects or objects already on
  `main`. Never edit a migration after it is merged.
  **Cross-module foreign keys** exist since the post-merge migration
  `20261202120000_foundation_crossmodule_fks.sql` (every `tenant_id` → `tenants`, provider
  account ids → `provider_accounts`, `message_requests` → `api_keys`/`sender_lines`/
  `templates`, `dlr_polls.message_id` → `messages`; the file lists what is left out and
  why). NO ACTION by default (referenced rows are retired by status, never hard-deleted);
  CASCADE only for runtime state (DLR polls, circuits, inbound cursors, pacing, daily
  usage). A new migration may add a foreign key to a table already on `main`; during a
  parallel phase, store the UUID and let the integrator add it. Tests create referenced
  rows first (a `tenants` / `provider_accounts` row before a wallet, message, cost or
  webhook endpoint that points at it).
- IDs: UUIDv7 (`platform/ids`). Money: `money.Rial` (int64 rial) — never floats.
  Times: `timestamptz`, UTC in Go (`platform/clock`; pools from `db.Open` / `dbtest.New`
  scan `timestamptz` as UTC, so API output never depends on the host's zone). Jalali only at edges
  (`platform/jalali`; `jalali.Tehran()` is fixed +03:30 since 2022-09-21 whatever the host
  tzdata says; `Parse` is strict, years 1300–1500).
- **Phones:** SMS recipients are canonical `989XXXXXXXXX` via `msisdn.Normalize` (mobile only;
  `ErrLandline`/`ErrForeign` wrap `ErrInvalid`). Voice recipients may be landlines: use
  `msisdn.NormalizeDestination` (landline canonical form `98` + area code + subscriber,
  e.g. `983131234567`).
- **SMS bodies:** `smsparts.Validate` at every intake (`MaxParts` = 10) before quote/Hold;
  `Count`/`Split` are unbounded helpers.
- **Money movement:** every mutating `billing.Ledger` call carries a ref; repeating it with
  the same arguments returns the original result, different arguments → `ErrRefConflict`
  (a `Hold` replay compares only `TenantID` and `Amount`; its `ExpiresAt` is ignored and
  the original hold kept).
  Capture/Release on a closed hold → `ErrHoldClosed`. Holds that may cover AMBIGUOUS
  messages use a zero `ExpiresAt`. Workers that move money complete with
  `river.JobCompleteTx` in the same transaction.
- **Tenants and settings:** `Tenant.RefundUndelivered` (false = stays charged, the
  default); `KYCStatus`; becoming active requires KYC `verified` (`tenant.CheckStatusChange`,
  code `kyc_required`); senders check `Tenant.CanSend()`. System settings (advertising
  window in Tehran minutes, default limits, alert mobiles) come from `a.Settings`
  (`settings.Reader`).
- **Sandbox:** `sk_test_` keys (`APIKeyPrincipal.Live == false`) never reach a real
  provider in any environment: messaging simulates the outcome in-process (as the fake
  would), never holds or charges the wallet and does not count them against limits. A
  key reads, lists and cancels only the traffic of its own mode (`MessageFilter.Live`,
  `CancelRequestFor`); a sandbox key's inbound list is empty.
- **Environment and client IP:** `TEKMA_ENV` is required (no default; every binary logs
  it at startup). The client IP is `httpx.ClientIP(r, trusted)`: the TCP peer, or the
  rightmost untrusted `X-Forwarded-For` entry when the peer is listed in
  `ADMIN_TRUSTED_PROXIES` / `PUBLIC_TRUSTED_PROXIES` (`Cfg.AdminTrustedProxies` /
  `PublicTrustedProxies`). The admin panel always proxies `/admin/v1` (its Next server, at
  request time from `ADMIN_API_ORIGIN`), so deployments list it and the TLS proxy in front.
  Request paths are logged through `httpx.LogPath` (phone numbers in paths masked).
- **Audit:** every admin mutation writes `audit.Record` in the transaction that makes the
  change (actor from ctx, set by the Admin API gate for mounted routes too; the Public API
  sets an `api_key` actor). Mounted modules record their own entries (messaging lists,
  rules, circuits, cancel/resolve; webhooks; SMPP rebind).
- **Four-eyes** (`iam.CredentialLinkBetween`): the decider of a top-up/adjustment must be
  independent of the requester — neither issued the other's credentials (createAdmin,
  resetAdminPassword) nor did one admin issue both, also through chains. CLI-created admins
  have no issuer. Login throttling: the database (`failed_logins`, `locked_until`) is the
  source of truth for existing accounts; the in-memory counters only cover unknown
  identifiers and per-IP failures, which never block an account without failures.
- **Jobs:** River on Postgres (`platform/jobs`). Enqueue with `InsertTx` inside the business
  transaction (this is our outbox). `a.Jobs` is insert-only in every process and safe to
  capture during wiring.
  - Call `a.AddWorkers` and `a.AddPeriodicJob` (stable `PeriodicJobOpts.ID`)
    **unconditionally** in every process; gate only `a.AddQueue` / `a.EnsureQueue` by
    `a.Process`. `StartWorkers` always adds `jobs.QueueControl` ("control"), so every
    working process starts River even with zero provider accounts. Every working process
    fetches from it: register only jobs that may run in any of them.
  - Submit queues are per provider account (`jobs.SubmitQueue(id)`); OTP and bulk share one
    and are ordered by `jobs.Priority*` (OTP = 1). Accounts created/disabled at runtime:
    `a.EnsureQueue` / `a.RemoveQueue` (bounded ctx; a timed-out remove is finished by the
    next call) from messaging's reconciler, sized by `jobs.SubmitWorkers(MaxConcurrency)`
    (`EnsureQueue` resizes a queue whose size changed). A disabled or deleted account's
    waiting messages are rerouted at once (`messaging.reroute` job on `control`, from the
    reconciler and the minute sweep). `MaxQPS` paces provider calls per account in the
    process that works its queue.
  - **Per-process loops** (the reconciler; eager SMPP binds in the gateway) use
    `a.AddBackground(name, fn)`, registered unconditionally: they run in `cmd/worker` and
    `cmd/smpp-gateway` once workers start (never in `cmd/api`), get a ctx cancelled at
    shutdown, and are restarted after an error. River periodic jobs cannot do this (only
    the leader enqueues them, into one queue).
  - `cmd/worker` is the River leader and must run alongside `cmd/smpp-gateway`.
  - Shutdown: after SIGTERM running jobs get `WORKER_SOFT_STOP_TIMEOUT` (45s, must exceed
    `PROVIDER_HTTP_TIMEOUT` 30s) before their context is cancelled; jobs must honour ctx.
    That covers one provider call: a job making several checks `a.ShuttingDown()` before
    each further call and snoozes instead (messaging's submit worker does).
    Close order: background loops → River stop → module closers (`a.OnClose`) → provider
    adapters (`ProviderManager.CloseAll`) → database pool, each bounded; the process
    manager's stop grace must be at least `WORKER_SOFT_STOP_TIMEOUT` + 40s.
- **HTTP:** chi with `httpx.StandardMiddleware(log)`; spec-first OpenAPI 3.0.3 in
  `backend/api/**` with `oapi-codegen` strict server (`nullable-type: true`: PATCH is
  absent / `null` / value). Errors: `httpx.Error` → RFC 9457 problem+json with a stable
  `code`; wire generated code with `httpx.RequestErrorHandler` / `ResponseErrorHandler`.
  Cursor pagination `{items, nextCursor}`.
- Logging: `log/slog` passed explicitly; no globals; no `fmt.Println` in services.
- **Tests:** table-driven; unit tests need no DB. Integration tests use `dbtest.New(t)`
  (creates and drops a random database; skipped unless `TEST_DATABASE_URL` is set; each
  pool is capped at 4 connections, `TEST_DB_MAX_CONNS` overrides).
  `make test` / `make check` unset `TEST_DATABASE_URL` (unit only);
  `make test-integration` runs everything. Use `providers/fake` and fakes of contract
  interfaces. `internal/systemtest` is the full-system test: `cmd/api`, `cmd/worker` and
  `cmd/smpp-gateway` wiring in one process with pishgamsim and smscsim, driven through
  the Admin and Public APIs; extend it when a change crosses modules or processes.
- **Definition of done:** `make check` passes (gofmt, vet, unit tests) and
  `TEST_DATABASE_URL=postgres://localhost:5432/postgres?sslmode=disable make test-integration`
  passes.

## Customer portal (`portal/`, `/portal/v1`)

- Spec `backend/api/portal/openapi.yaml` → `internal/portalapi/portalgen` (oapi-codegen) and
  `portal/src/api` (orval + MSW). Served by `cmd/api` on `PORTAL_ADDR`; session cookie
  `tekma_portal_session` + `X-CSRF-Token`, separate from admin auth (`internal/customers`).
- Authorization comes from the spec: `security: []` public, no `x-permission` = any session,
  `x-permission: session` = a session with an active account, otherwise a
  `customers.Permission` the member's role must hold. Every handler scopes by
  `customers.PrincipalFrom(ctx).TenantID`; `internal/portalapi/isolation_test.go` checks
  every operation against a second account.
- Customer actions are audited with actor type `customer` and the account's `tenant_id`.
- Identity inquiries (`KYC_PROVIDER`) and payment gateways (`PAYMENT_GATEWAY`) are adapters
  like SMS providers; dev/test use only `kyc/fake` and `payments/fake` (refused in
  staging/prod). Never call a real inquiry provider or gateway from dev or tests.
- Frontend: pnpm workspace (`pnpm-workspace.yaml`: `admin`, `portal`, `packages/*`); shared
  design system `packages/ui`. Definition of done for `portal/`: the same
  `pnpm lint && pnpm typecheck && pnpm test && pnpm build`.

## Admin panel (`admin/`)

Next.js (App Router) + TypeScript + Tailwind + shadcn/ui in RTL (`dir="rtl"`, `lang="fa"`),
Vazirmatn (self-hosted), Jalali dates, TanStack Query/Table, react-hook-form + zod.
API client generated with orval from `backend/api/admin/*.yaml` (+ MSW mocks for offline
work). Definition of done: `pnpm lint && pnpm typecheck && pnpm test && pnpm build`.

## Local dev without Docker

- Postgres 14 runs via Homebrew on `localhost:5432` (user = OS user, no password).
- `cd backend && make env session=<your session> && make db && make migrate && make run-api`
  (`make run-worker`, `make run-gateway` for the other binaries). `make env` writes `.env`
  with your session's database and port block; `make db` creates that database on
  `DATABASE_URL`'s server.
- Simulators instead of real upstreams: `make run-pishgamsim` (PishgamRayan web service +
  SmartSMS on `PISHGAMSIM_ADDR`, token `sim-token`; extra flags via
  `PISHGAMSIM_FLAGS='-credit 5000 -block-links'`, scripting under `/__sim/`) and
  `make run-smscsim` (SMPP on `SMSCSIM_ADDR`, HTTP control API for MO injection and
  disconnects on `SMSCSIM_CONTROL_ADDR` = prefix + 86; flags via `SMSCSIM_FLAGS`). Account
  configs: `{"kind":"pishgamrayan_ws","baseUrl":"http://127.0.0.1:<PP>84"}`,
  `{"kind":"smpp","host":"127.0.0.1","port":<PP>85,"systemId":"tekma"}`.
- Per-session isolation. Every port is `<prefix><offset>`; the variable names are reserved
  even for binaries that do not exist yet:

| Session | Database | Prefix | `PUBLIC_ADDR` +80 | `ADMIN_ADDR` +81 | `WORKER_METRICS_ADDR` +82 | `GATEWAY_METRICS_ADDR` +83 | `PISHGAMSIM_ADDR` +84 | `SMSCSIM_ADDR` +85 | `SMSCSIM_CONTROL_ADDR` +86 | `PORTAL_ADDR` +87 |
|---|---|---|---|---|---|---|---|---|---|---|
| core | `tekma_core_dev` | 80 | 8080 | 8081 | 8082 | 8083 | 8084 | 8085 | 8086 | 8087 |
| messaging | `tekma_msg_dev` | 81 | 8180 | 8181 | 8182 | 8183 | 8184 | 8185 | 8186 | 8187 |
| pishgamrayan | `tekma_pishgam_dev` | 82 | 8280 | 8281 | 8282 | 8283 | 8284 | 8285 | 8286 | 8287 |
| smpp | `tekma_smpp_dev` | 83 | 8380 | 8381 | 8382 | 8383 | 8384 | 8385 | 8386 | 8387 |
| integrator | `tekma_int_dev` | 84 | 8480 | 8481 | 8482 | 8483 | 8484 | 8485 | 8486 | 8487 |
| portal | `tekma_portal_dev` | 85 | 8580 | 8581 | 8582 | 8583 | 8584 | 8585 | 8586 | 8587 |
| admin | — | — | `next dev` on 3000; `/admin/v1` → MSW mocks, or core's 8081 when it runs | | | | | | | |
| portal web | — | — | `next dev` on 3001; `/portal/v1` → MSW mocks, or `PORTAL_ADDR` (8587 for the portal session) | | | | | | | |

- `GATEWAY_METRICS_ADDR` is validated by `platform/config` (`Cfg.GatewayMetricsAddr`,
  optional); `WORKER_METRICS_ADDR` is reserved but not served yet.
- A dev database created before the cross-module foreign keys and filled through the old
  devcore wiring (`tekma_msg_dev`) fails `make migrate` on the FK migration (orphaned
  ids): drop and recreate it (`dropdb <name> && make db migrate`).

- `PROVIDER_BASE_URL_ALLOWLIST` (`Cfg.ProviderBaseURLAllowlist`, used by core for provider
  accounts) lists the PishgamRayan base URLs an admin may configure besides the official
  one; in dev it is your session's pishgamsim.
- Postgres `max_connections` is 100 for all sessions together and each pool opens up to
  max(4, CPUs) connections. On `too many clients`, stop idle servers and append
  `&pool_max_conns=5` to `DATABASE_URL`.

Stop any server you start before finishing.

## Git

Work on your session's branch (in its worktree). Small commits, Conventional Commit
style (`feat(billing): …`), ending with the attribution lines the system gives you.
Never push, never merge other branches, never rewrite `main`.
