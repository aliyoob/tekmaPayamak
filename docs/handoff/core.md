# core session — handoff

Branch `claude/core-backend-d6f212`. Status: **done** — every operation of
`backend/api/admin/core.yaml` (74) is implemented and covered by an integration test
(`internal/adminapi/zz_coverage_test.go` fails if one is missing); `make check` and
`TEST_DATABASE_URL=postgres://localhost:5432/postgres?sslmode=disable make test-integration`
pass; `make env session=core && make db migrate run-api` runs and the login flow
(password → TOTP → `/auth/me`) was exercised with curl. No change to `core.yaml` and no
change to any existing exported contract signature.

## What is ready

| Module | Implementation | Contract field (wire_core.go) |
|---|---|---|
| `internal/iam` | `iam.Service`: admins (argon2id, PHC strings), roles, TOTP (RFC 6238, secret in secretbox), login challenges, sessions, lockout, temporary passwords, password history | — (used by adminapi and `cmd/api`) |
| `internal/audit` | `audit.Record` (append-only `audit_logs`, DB trigger refuses UPDATE/DELETE/TRUNCATE), `audit.List`, `audit.WithActor`/`ActorFrom`, secrets redacted by key name | — |
| `internal/settings` | `settings.Store` (Reader, 5 s cache), `settings.Load`, `Store.Save` | `a.Settings` |
| `internal/tenant` | `tenant.Service`: tenants, KYC documents (bytea), KYC review, API keys, `Directory` (`Get` with effective limits, constant-time `AuthenticateAPIKey`) | `a.Tenants` |
| `internal/lines` | `lines.Service`: inventory, assignment, `inbound`, provider sync, `Directory` | `a.Lines` |
| `internal/provideraccounts` | `provideraccounts.Service`: accounts (config as sent, with `kind`), secrets (secretbox), `Store` (`Get`, `ListActive`, `Record*`), balance snapshots, `Check`, `SyncBalances`, `Adapter` | `a.ProviderAccounts` |
| `internal/billing` | `PGLedger` (Ledger), `Pricing` (Pricer + price lists, tax rates, provider costs), `Wallet` (top-ups, adjustments, receipts, idempotency keys, ledger/hold views), jobs | `a.Ledger`, `a.Pricer` |
| `internal/billing/billingtest` | `Run(t, Harness)` conformance suite + `MemLedger` (in-memory reference ledger that passes it) | — |
| `internal/templates` | `templates.Service`: CRUD, review, provider refs, `Directory` | `a.Templates` |
| `internal/adminapi` | strict server generated into `adminapi/coreapi`, spec validation, auth/CSRF/RBAC gate, all handlers | — |
| `cmd/api` | `api create-admin`, `api reset-admin-password` | — |

Jobs registered in `wireCore` (unconditionally): `core.hold_expiry` (1 min, control
queue), `core.receipt_cleanup` (1 h, control queue), `core.provider_balance_sync`
(15 min, `jobs.QueueSync`, declared only in `ProcessWorker`).

## How to use it

```sh
cd backend
make env session=core && make db && make migrate
set -a; . ./.env; set +a; go run ./cmd/api create-admin -email you@example.com -name "Your Name"
make run-api        # Admin API on 127.0.0.1:8081/admin/v1
```

The temporary password is printed once. Login: `POST /auth/login` answers `next = done`
(cookie set, `me` with `csrfToken`) for an admin without TOTP → `POST /auth/password`
(forced change). Two-step verification is optional per admin (2026-12-02): an admin
turns it on from their account (`POST /auth/totp/setup` → `POST /auth/totp/confirm`) and
off with their password (`POST /auth/totp/disable`); then login answers `totp_verify` →
`POST /auth/totp/verify`. The `requireAdminTotp` setting (default off) makes it mandatory:
admins without it get `totp_enroll` → `POST /auth/totp/enroll` → `POST /auth/totp/verify`,
and nobody can turn it off. Break-glass: `api reset-admin-password -email … [-reset-totp]`.

### For other sessions

- **Admin routes of other modules** (`a.AddAdminRoutes`): mounted inside a group that
  requires a valid session and a completed password change; the gate also enforces CSRF
  on every non-GET request and puts `iam.WithAdmin` and `audit.WithActor` in the context.
  Do RBAC with `iam.RequirePermission`; write audit entries with `audit.Record(ctx, tx,
  now, audit.Entry{…})` (the actor comes from the context).
- **messaging**: run `billingtest.Run` against your fake ledger, or use
  `billingtest.NewMemLedger()` directly (it ignores the tx argument). For the exact
  purchase cost after routing use `(*billing.Pricing).ProviderCost(ctx, q, accountID,
  req)`; `Quote.Cost` is the cheapest matching provider cost because routing is not
  known at quote time. `templates.Directory.ProviderRef` returns `ErrNoProviderRef`.
- **pishgamrayan / smpp**: until your `Register(… WithConfigCheck(…))` is merged,
  `createProviderAccount` for your kind answers 422 `unknown_kind` on this branch (tests
  use stub registrations). `/check` uses `AccountSummarizer`, else `HealthChecker` +
  `EgressIPReporter` + `AccountInspector`; errors are reported with `providers.Error.Code`
  and `Message` (keep them admin-safe). SMPP accounts answer 409 `gateway_only`.
- **admin panel**: cookie `tekma_admin_session` has `Path=/admin/v1`, `HttpOnly`,
  `SameSite=Strict` (`Secure` in staging/prod only), so the panel must reach the API on
  the same site (e.g. a Next.js rewrite of `/admin/v1/*` to `127.0.0.1:8081`).
  Validation errors: unknown field → 400 `invalid_json` (`errors[].code =
  unknown_field`), wrong JSON type → 400 `invalid_type`, constraint → 422
  `validation_failed` with `errors[].field` as a dotted path (`items.1.unitNet`).

## Decisions made without asking (please review)

1. **Plain pgx, no sqlc** in the core modules: almost every query has optional filters,
   keyset cursors or three-state PATCH columns.
2. **Request validation with kin-openapi** against the embedded spec (`embedded-spec:
   true` added to `coreapi/oapi-codegen.yaml`, otherwise exactly the README config).
   Every object schema of a JSON request body is closed (`additionalProperties: false`
   injected at load), because the generated decoder ignores unknown fields.
3. **adminapi builds its own service instances** from `App` infrastructure (`DB`, `Box`,
   `Clock`, `Providers`, `ProviderManager`) instead of reading the contract fields, so it
   works without `wireCore` in tests. Both instances read the same tables; the only
   in-memory state is the settings cache (5 s) and the login/test-send throttles.
4. **`Account.Version`** = `provider_accounts.config_version` (a counter incremented
   together with `config_updated_at` on config, secret or status change), so two edits
   in the same microsecond still differ. `Record*` never touch either.
5. **Files** (KYC documents, top-up receipts, ≤ 10 MiB) are stored as `bytea` in the
   module's own table (`tenant_kyc_documents`, `billing_files`); content type is sniffed
   from the bytes. A `platform/blobstore` can replace this later behind the services.
6. **API keys**: `sk_live_` / `sk_test_` + 12-char lookup + 32-char secret (base32,
   160 bits); `api_keys.prefix` = `sk_live_<lookup>`; only SHA-256 of the full key is
   stored; `last_used_at` is written at most once a minute.
7. **Sessions**: idle timeout 2 h, absolute 12 h; logout needs the CSRF header. Client IP
   is the TCP peer: `X-Forwarded-For` is **not** trusted (see requests below).
8. **Lockout**: 5 consecutive failures (wrong password or wrong TOTP code) lock the
   account for 15 min (`status = locked`, visible in the admin list; an admin unlocks with
   `status: active`). In-memory throttles also limit an identifier (5 per 15 min, also
   for unknown identifiers, so 429 does not reveal accounts) and an IP (30 per 15 min).
   A challenge allows 5 wrong codes, lives 5 min, and each TOTP code works once.
9. **Passwords**: 12–128 characters, two of letters/digits/symbols, 6+ distinct
   characters, not a well-known password, not containing the email name; the last 5
   hashes and the current one are refused (`password_reused`). Temporary passwords
   (16 chars) expire after 72 h.
10. **Pricing**: VAT = net × rate (half away from zero); the per-part levy applies to
    `sms`, `otp`, `smart` only; with no tax rate row VAT and levy are 0 (an admin must
    create the current rate, e.g. 1000 bp). Most specific price row wins with weights
    operator 4, line class 2, encoding 1. `effectiveFrom` up to 1 minute in the past is
    accepted and clamped to now (clock skew); older → `effective_from_in_past`. The first
    price list created becomes the default even without `isDefault`, so a default always
    exists once any list exists.
11. **Four-eyes**: `admin_credential_issuers` records the creator (`createAdmin`) and
    every resetter (`resetAdminPassword`); the check runs after the request row is locked.
    CLI-created/reset admins have no issuer.
12. **Idempotency-Key**: table `admin_idempotency_keys` (billing); the key row is
    inserted in the same transaction as the top-up/adjustment, so concurrent duplicates
    wait and then replay the stored response; request identity = SHA-256 of the decoded
    body.
13. **Line rules**: `inbound: true` on a voice line → 422 (kept the spec rule); unknown
    `providerAccountIds` → 422 field errors; unknown tenant in `assignLine` → 404. Line
    inventory sync is only the admin operation (no periodic job): it creates `inactive`
    lines that an admin activates.
14. **Hold expiry job** does not use `river.JobCompleteTx`: each hold is released in its
    own transaction with ref `expiry`, so a rerun is a no-op.
15. **Test sends**: 5 per minute per admin; recipient must normalize to a number in
    `settings.alertMobiles`; without `sender` the first active SMS line linked to the
    account (by number) is used.
16. `updateAdmin` with `roles` equal to the current ones on oneself is a no-op (only a
    real change → 409 `self_change_forbidden`).

## Requests for the integrator

- **Post-merge foreign keys** (stored as plain UUIDs during the parallel phase):
  `tenants.price_list_id → price_lists`, `api_keys`/`tenant_kyc_documents` already
  reference `tenants`; `sender_lines.tenant_id → tenants`; `templates.tenant_id →
  tenants`; `template_provider_refs.provider_account_id → provider_accounts`;
  `topups.tenant_id`, `adjustments.tenant_id`, `wallets.tenant_id`, `holds.tenant_id`,
  `ledger_transactions.tenant_id → tenants`; `provider_costs.provider_account_id →
  provider_accounts`. `sender_lines.provider_account_ids` is a `uuid[]` (ordered); if FK
  integrity is wanted there, a join table is needed.
- **Trusted proxy**: if the Admin API runs behind a reverse proxy, add a config field
  (e.g. `ADMIN_TRUSTED_PROXIES`) so `adminapi.clientIP` can use `X-Forwarded-For`;
  until then audit logs and login throttles see the proxy's IP.
- **Out-of-band temporary passwords** (planned in core.yaml) need `internal/notify`.
- `platform/blobstore` only if file storage should leave Postgres (see decision 5).

## Spec / contract changes

- `core.yaml`: none.
- Existing `contract.go` files: unchanged. New exported API lives in new files
  (`service.go`, `apikeys.go`, `ledger.go`, `pricing.go`, `topups.go`, `jobs.go`,
  `check.go`, `store.go`); `lines.Class/Type/Status.Valid` were added as methods there.

## Not done / follow-ups

- Admin panel integration against a running core API was not tested from the browser
  (the panel builds against MSW mocks); the cookie/proxy note above applies.
- No periodic health probe (`RecordCheck` is written only by the admin check action).
- No load test of the ledger beyond the concurrency test (20 parallel holds).
