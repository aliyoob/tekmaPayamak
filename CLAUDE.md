# tekmaPayamak — engineering conventions

Iranian SMS platform (پنل پیامکی): Go backend + Next.js admin panel.
Read first: `docs/execution-plan.md` (what we build), `docs/adr/0001-foundation.md`
(how and why). The user writes in Persian: user-facing text (admin UI, docs for the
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
- Stay inside the paths your session owns (table below). If you need a change elsewhere,
  do not edit it — write the request in `docs/handoff/<your-session>.md` and work around
  it locally (adapter/fake in your own package) until the integrator applies it.

## Ownership (parallel sessions, one git branch/worktree each)

| Session | Owns |
|---|---|
| integrator (main) | `CLAUDE.md`, `docs/adr/**`, `docs/execution-plan.md`, `backend/internal/platform/**`, `backend/internal/providers/*.go` (provider contract, incl. `manager.go`), `backend/internal/providers/fake/**`, `backend/internal/app/app.go` (+ its tests, `imports_test.go`), `backend/migrations/embed.go`, migrations `*_foundation_*` (frozen), `backend/api/admin/README.md`, `backend/Makefile`, `backend/.env.example` |
| core | `internal/{iam,audit,tenant,lines,billing,templates,provideraccounts,settings,adminapi}/**` (incl. their `contract.go`: `iam/contract.go`, `settings/**`), `internal/app/wire_core.go`, `cmd/api/**`, `api/admin/core.yaml`, migrations `*_{iam,audit,tenant,lines,billing,templates,provideraccounts,settings}_*` |
| pishgamrayan | `internal/providers/pishgamrayan/**`, `cmd/pishgamsim/**`, `internal/app/wire_pishgamrayan.go`, `api/admin/pishgamrayan.yaml` (only if it needs admin endpoints), migrations `*_pishgamrayan_*` |
| smpp | `internal/providers/smpp/**`, `cmd/smpp-gateway/**`, `cmd/smscsim/**`, `internal/app/wire_smpp.go`, `api/admin/smpp.yaml` (bind status, rebind), migrations `*_smpp_*` |
| messaging | `internal/{messaging,routing,dlr,inbound,webhooks,publicapi}/**`, `cmd/worker/**`, `internal/app/wire_messaging.go`, `api/public/**`, `api/admin/messaging.yaml`, migrations `*_{messaging,routing,dlr,inbound,webhooks}_*` |
| admin | `admin/**` |
| unassigned (sprint 5+) | `internal/{voice,smart,notify,reports}/**` — nobody edits them in this phase; the integrator assigns an owner before work starts |

Everyone may add Go dependencies (`go.mod`/`go.sum` conflicts are resolved at merge with
`go mod tidy`) and write their own `docs/handoff/<session>.md`.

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
- **Import rule** (enforced by `internal/app/imports_test.go`): modules under `internal/`
  never import `internal/app`, `internal/adminapi` or `internal/publicapi`. Only those edge
  packages and `cmd/*` import `app`, and `app` never imports them. Admin authorization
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
  window). Local dev/tests use `providers/fake` (`a.FakeProviders` in dev/test; account
  config such as `{"kind":"fake","autoDeliver":true}`).
  - `Account.Config` is the `core.yaml` `ProviderConfig` object exactly as stored,
    **including `kind`**: adapters accept `kind` and reject a value other than their
    `Kind()`, reject unknown keys and apply the `core.yaml` defaults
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
    allows only it) decides 422 `base_url_not_allowed`.
- **Database:** PostgreSQL (local Homebrew 14 in dev; SQL must work on 14+). `pgx/v5` pool,
  queries with `sqlc` (one `sqlc.yaml` per module, schema = `../../migrations`), or plain
  pgx for dynamic queries. Transactions via `db.WithTx`; module methods that participate in
  cross-module atomic work take a `pgx.Tx` / `db.Querier`.
- **Migrations:** goose, `backend/migrations/YYYYMMDDHHMMSS_<module>_<desc>.sql`
  (`make new-migration name=<module>_<desc>`; `<module>` is a directory under `internal/` or
  `internal/providers/`, enforced by a test). They are **applied out of order on purpose**
  (branches merge in any order; goose runs with out-of-order allowed and a Postgres session
  lock). So a migration may reference only its own module's objects or objects already on
  `main`, and there are **no cross-module foreign keys** during the parallel phase: store the
  referenced UUID; the integrator adds FKs in post-merge migrations. Never edit a migration
  after it is merged.
- IDs: UUIDv7 (`platform/ids`). Money: `money.Rial` (int64 rial) — never floats.
  Times: `timestamptz`, UTC in Go (`platform/clock`). Jalali only at edges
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
  would), never holds or charges the wallet and does not count them against limits.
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
    next call) from messaging's reconciler.
  - **Per-process loops** (the reconciler; eager SMPP binds in the gateway) use
    `a.AddBackground(name, fn)`, registered unconditionally: they run in `cmd/worker` and
    `cmd/smpp-gateway` once workers start (never in `cmd/api`), get a ctx cancelled at
    shutdown, and are restarted after an error. River periodic jobs cannot do this (only
    the leader enqueues them, into one queue).
  - `cmd/worker` is the River leader and must run alongside `cmd/smpp-gateway`.
  - Shutdown: after SIGTERM running jobs get `WORKER_SOFT_STOP_TIMEOUT` (45s, must exceed
    `PROVIDER_HTTP_TIMEOUT` 30s) before their context is cancelled; jobs must honour ctx.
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
  interfaces.
- **Definition of done:** `make check` passes (gofmt, vet, unit tests) and
  `TEST_DATABASE_URL=postgres://localhost:5432/postgres?sslmode=disable make test-integration`
  passes.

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
- Per-session isolation. Every port is `<prefix><offset>`; the variable names are reserved
  even for binaries that do not exist yet:

| Session | Database | Prefix | `PUBLIC_ADDR` +80 | `ADMIN_ADDR` +81 | `WORKER_METRICS_ADDR` +82 | `GATEWAY_METRICS_ADDR` +83 | `PISHGAMSIM_ADDR` +84 | `SMSCSIM_ADDR` +85 |
|---|---|---|---|---|---|---|---|---|
| core | `tekma_core_dev` | 80 | 8080 | 8081 | 8082 | 8083 | 8084 | 8085 |
| messaging | `tekma_msg_dev` | 81 | 8180 | 8181 | 8182 | 8183 | 8184 | 8185 |
| pishgamrayan | `tekma_pishgam_dev` | 82 | 8280 | 8281 | 8282 | 8283 | 8284 | 8285 |
| smpp | `tekma_smpp_dev` | 83 | 8380 | 8381 | 8382 | 8383 | 8384 | 8385 |
| integrator | `tekma_int_dev` | 84 | 8480 | 8481 | 8482 | 8483 | 8484 | 8485 |
| admin | — | — | `next dev` on 3000; `/admin/v1` → MSW mocks, or core's 8081 when it runs | | | | | |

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
