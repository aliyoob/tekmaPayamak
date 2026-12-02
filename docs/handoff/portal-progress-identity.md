# Portal build — identity agent progress

Status when the build paused (2026-12-02). Everything below is committed on
`claude/customer-panel-1b4d0a`; no uncommitted files of the identity scope remain.

## Done

**Modules**
- `internal/customers` (+ `migrations/20261203101500_customers_init.sql`): users (mobile unique, argon2id via
  `iam.HashPassword`, portal password policy `CheckPasswordStrength` min 8, optional TOTP encrypted with `a.Box`,
  5 failures → 15 min lock in the DB + in-memory throttle for unknown mobiles and per-IP like iam), memberships
  (one owner per account, unique partial index), invitations (7 days, pending/accepted/declined/revoked/expired),
  sessions (token SHA-256 only, CSRF token, 12h idle / 7-day remember idle / 30-day absolute, active account),
  TOTP login challenges, email verification tokens (24h). `Service` implements `customers.SessionAuthenticator`
  and `notify.Directory`. Every mutation audited (pre-session ones with a customer actor built in the service).
- `internal/notify` (+ `migrations/20261203101600_notify_init.sql`): `OTP` (5 digits, 2 min, 5 wrong → locked =
  `*RateLimitError`, 5/mobile/h, 20/IP/h, resend 60s, hashed codes, `send=false` never verifies), `Notifier`
  (notification per account for one user or a role audience; per-user reads; SMS/email deliveries as River jobs in
  the caller's tx honouring preferences), list/unread/mark read, preferences with low-balance threshold, hourly
  low-balance check (24h cooldown, only accounts with a `wallets` row), hourly cleanup, dev outbox.
- System SMS: `NOTIFY_SYSTEM_TENANT_ID` (config + `.env.example`; required in staging/prod when `PORTAL_ADDR` is
  set) → `messaging.Send` from that account (default line, live, source panel). Email has no transport: deliveries
  are `skipped` (dev/test: readable in the dev outbox).
- API call log: `internal/tenant/apilogs*.go` (+ `migrations/20261203101700_tenant_api_logs.sql`), batching writer
  fed by `internal/publicapi/apilog.go` (mounted after `authenticate` in `router.go`), 30-day retention job.
- `internal/audit/list_tenant.go`: `ListByTenant` for the activity log.
- `internal/app/wire_customers.go`: `CustomerServices{OTP, Notifier, Users, Notify, Tenants, APILogs, APILogStore}`;
  workers/periodic jobs unconditional, `notify` queue only in cmd/worker.

**Portal operations (all 44 of auth, account, team, notifications, developers)** — `internal/portalapi/area_auth.go`,
`auth_login.go`, `auth_self.go`, `auth_team.go`, `auth_developers.go`, `auth_notifications.go`; dev outbox
`GET /portal/v1/_dev/outbox?mobile=…|email=…` (dev/test only). Handler tests: `auth_login_test.go`,
`auth_team_test.go`, `auth_developers_test.go` (incl. cross-account 404s).

## Left to do

1. **Spec typo in the messaging tag blocks every portal handler test**: `SmsSendRequest.sendAt` description
   `Schedule (future, at most 30 days).` is an unquoted flow-mapping value with a comma → kin-openapi
   "extra sibling fields" when `NewServer` loads the spec. Owner: messaging agent (quote it, regenerate portalgen).
   I fixed the same bug in `Notification.link` (my tag). Until then my handler tests were run with a
   `go test -overlay` that swaps in a portalgen generated from a patched copy of the spec.
2. Request for the orchestrator: `tenant.Service.CreateTx(ctx, tx, in)` would make signup fully atomic; today the
   user row's tx is held open while `tenant.Service.Create` commits, and a failed signup closes the orphan tenant.
3. Not done / deferred: SMTP transport for email; WebOTP/autofill; `markNotificationsRead` is not audited (UI
   state); login alert "new device" = user agent never seen for the user; the 2FA "enforced by the owner for all
   members" option of plan §5 (no spec field yet); the CAPTCHA / progressive delay of plan §5 (only the hard limits).
4. Run the full `make check` / integration suite (only my packages were run).

## Gotchas

- Harness signup uses the password `Strong-Pass-1404!`; the dev outbox's first 5-digit run is the code.
- `startOtp` for the same mobile+purpose within 60s → 429; tests needing a registered mobile plus a signup code
  create the user through `a.Customers().Users.Signup` directly.
- Nullable required fields (`nullable.Nullable`) must be set explicitly (null or value); an unspecified one
  marshals as the zero value. Use `authNullStr`/`authNullTime`.
- Notify kinds → audience permission (`notify.Audience`) and → preference group (`notify.GroupOf`); money events
  share the `lowBalance` group; line requests and invitations are panel-only.
