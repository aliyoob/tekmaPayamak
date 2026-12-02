# Customer portal build — working brief for parallel agents

This file is the shared brief for the agents building the customer portal on branch
`claude/customer-panel-1b4d0a` (worktree `/Users/alireza/Documents/GitHub/tekmaPayamak/.claude/worktrees/customer-panel-1b4d0a`).
It is temporary and is folded into `docs/handoff/portal.md` at the end.

## Read first

- `CLAUDE.md` (hard rules, conventions — they all apply), `docs/customer-panel-plan.md` (the product),
  `backend/api/portal/openapi.yaml` (the `/portal/v1` contract, already written).
- Foundation already on the branch (do not redo): `internal/customers/contract.go` (roles, permissions,
  `Principal`, `PrincipalFrom`, `SessionAuthenticator`), `internal/notify/contract.go` (`OTP`, `Notifier`,
  `Event`, `Kind`, `Nop`), `internal/portalapi` (gate, `server.go` helpers, `validate.go`, generated
  `portalgen`), tenant KYC levels (`tenant.Tenant.KYCLevel`, `tenant.KYCChecking`, `Record.LegalName`…,
  migration `20261203090100_tenant_kyc_levels.sql`), audit actor `customer` with `audit.Actor.TenantID` /
  `audit.Entry.TenantID`, iam permissions `kyc.review`, `kyc.export`, `support.manage`, config
  `PORTAL_ADDR`, `PORTAL_PUBLIC_URL` (`Cfg.PortalOrigin()`), `PAYMENT_GATEWAY`, `KYC_PROVIDER`.

## Ownership (never edit a file another agent owns; ask the orchestrator in your final report instead)

| Agent | Owns |
|---|---|
| identity | `internal/customers/**` (except `contract.go`: additive changes only), `internal/notify/**` (same), `internal/app/wire_customers.go`, `internal/portalapi/area_auth.go` + any `internal/portalapi/auth_*.go`, migrations `*_customers_*`, `*_notify_*`, the API call log (`internal/tenant/apilogs*.go`, migration `*_tenant_api_logs.sql`, the recording middleware in `internal/publicapi`), `audit` read helpers for the activity log (`internal/audit/list*.go`), new config fields for notify in `internal/platform/config` |
| kyc | `internal/kyc/**`, `internal/payments/**`, `internal/app/wire_kyc.go`, `internal/portalapi/area_kyc.go` + `internal/portalapi/{kyc,wallet}_*.go`, migrations `*_kyc_*`, `*_payments_*`, `backend/api/admin/kyc.yaml` (+ its generated package), tenant/billing helper methods the KYC and wallet flows need (`internal/tenant/kyc*.go`, `internal/billing/portal*.go`), the `KycStatus`/`Tenant.kycLevel` additions in `api/admin/core.yaml` and their adminapi mapping |
| messaging | `internal/contacts/**`, `internal/support/**`, line requests (`internal/lines/requests*.go`, migration `*_lines_line_requests.sql`), messaging changes for panel sends (`internal/messaging/panel*.go`, `quote*.go`, small edits in intake for the KYC level gate), `internal/app/wire_contacts.go`, `internal/portalapi/area_messaging.go` + `internal/portalapi/{messaging,contacts,support,lines,dashboard}_*.go`, migrations `*_contacts_*`, `*_support_*`, `backend/api/admin/support.yaml` (+ its generated package), templates helpers (`internal/templates/portal*.go`) |
| frontend agents | `portal/**`, `packages/**`, `pnpm-workspace.yaml`, root `package.json`/lockfile, `admin/**` only when told |
| orchestrator | everything else (`app.go`, `portalapi/{gate,server,portalapi,validate}.go`, `isolation_test.go`, systemtest, CLAUDE.md, docs) |

Shared files you may need to touch in tiny, additive ways (one line each): `go.mod`/`go.sum` (new deps are fine).
If you need anything else changed, write it in your final report; do not edit it.

## Backend rules for this build

- **Spec**: `backend/api/portal/openapi.yaml` is the contract the frontend is building against right now.
  You may make small additive fixes to the paths and schemas of *your* tags (and only those) when the
  implementation truly needs it; then regenerate with
  `cd backend/internal/portalapi/portalgen && go generate ./...` and list every spec change in your
  final report. Never rename or remove an operation, never change another tag's schemas.
- **Handlers**: replace the stubs in your `area_*.go` (you own the whole file, including the area
  struct and its constructor `new…Area(s *Server, a *app.App)`). Area constructors build services
  from the App (`a.DB`, `a.Box`, `a.Clock`, `a.Jobs`, `a.Cfg`, the contract fields, `a.Messaging()`,
  and the accessors your sibling agents add in their wire files — if a sibling's accessor does not
  exist yet, build what you need from the App infrastructure or use a nil-safe fallback; never edit
  their file). Read the principal with `principalFrom(ctx)` / `tenantOf(ctx)`; **every query is
  scoped by the active tenant**; an id of another account → 404 `not_found` (the orchestrator's
  isolation test calls every operation with a second account's ids). Map module errors to
  `*httpx.Error` with the codes documented in the spec. Use `reqInfoFrom(ctx)` for the client IP,
  user agent and response writer (cookies, Retry-After via `tooMany`, file downloads).
- **Audit** every customer mutation with `audit.Record` in the same transaction (the gate already put
  a `customer` actor with the tenant in ctx). Customer-visible activity is read by tenant_id.
- **Notifications**: modules report events through `notify.Notifier.Notify(ctx, tx, notify.Event{…})`
  inside their transaction (Persian `Title`, short `Body`, `Link` = portal path). Until the identity
  agent's notifier exists, accept a `notify.Notifier` dependency and pass `notify.Nop{}` in tests.
- **Jobs**: River, `InsertTx` inside the business transaction; register workers and periodic jobs
  unconditionally in your wire file, queues gated by `a.Process` (see `wire_messaging.go`).
- **Never** call a real KYC provider, payment gateway or SMS API; only fakes and simulators.
  Never log national codes, mobiles (use `logx.MaskMSISDN`), codes, tokens or secrets. National codes,
  birth dates, IBANs and raw provider responses are encrypted with `a.Box` (secretbox) and searched by
  a keyed hash.
- **Tests**: table-driven unit tests (no DB) plus integration tests with `dbtest.New(t)` for your
  packages, and handler tests for your area through the real router (`NewServer(app)` with a test
  App — see how `internal/adminapi/harness_test.go` builds one). Postgres is shared by every agent and
  has 100 connections: run integration tests **only for your own packages**, e.g.
  `TEST_DATABASE_URL='postgres://localhost:5432/postgres?sslmode=disable' go test -count=1 -p 2 ./internal/kyc/...`.
  Never run the whole `make test-integration` (the orchestrator does). `go build ./...` may fail
  while a sibling is mid-edit in another package: build and vet your own packages; if
  `internal/portalapi` fails because of another area's file, wait a minute and retry, never touch it.
- **Commits**: small Conventional Commits in your scope only. Other agents commit in the same
  worktree concurrently, so always commit with explicit paths and never `git add -A`/`git commit -a`:
  `git add <your paths> && git commit -m "…" -- <your paths>` (retry if `index.lock` exists; never
  delete the lock). Messages end with
  `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`. Never push, never switch branches,
  never stash, never rebase.
- Do not start long-running servers; if a test starts one, it must stop it.

## Final report (your last message)

1. Commits (hashes + one line each). 2. What is implemented, per spec operation of your tags.
3. What is deferred, each with a one-line reason. 4. Spec changes. 5. Requests for files you do not
own. 6. How to exercise your part locally (dev seed, fake scenarios).
