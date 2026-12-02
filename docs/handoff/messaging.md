# Messaging session — handoff

## خلاصه (فارسی)

ماژول‌های messaging، routing، dlr، inbound، webhooks و publicapi ساخته و سیم‌کشی شدند و
تست واحد، تست یکپارچه و تست سرتاسری دارند. چون session هسته (core) کارش تمام نشد، برای
قراردادهای core (کیف پول، تعرفه، مشتری، خط، الگو، حساب Provider، تنظیمات) یک پیاده‌سازی
جایگزین روی Postgres در `internal/messaging/devcore` ساخته شد که **فقط در dev و test** و فقط
وقتی core فیلدی را خالی گذاشته باشد استفاده می‌شود. وقتی core merge شود، پیاده‌سازی واقعی
خودکار جای آن را می‌گیرد. همه تصمیم‌هایی که بدون پرسیدن گرفته شد در بخش «تصمیم‌ها» آمده است.

`make check` و `TEST_DATABASE_URL=postgres://localhost:5432/postgres?sslmode=disable make test-integration`
هر دو سبز هستند (با `-race` هم). یک بازبینی مستقل کد پول و چرخه عمر پیام ۵ اشکال پیدا کرد که همه رفع
شدند و تست رگرسیون دارند. باینری‌های واقعی هم در dev امتحان شدند (ارسال ← SUBMITTED ← DELIVERED، کسر درست از کیف پول).

**وضعیت پس از merge (integrator):** حالا پیام‌رسانی در همه محیط‌ها (dev، test، staging، prod) روی
ماژول‌های واقعی core اجرا می‌شود. جایگزینی خودکار با devcore حذف شد و اگر core یکی از فیلدهای قرارداد
را خالی بگذارد، `app.New` با خطایی که نام فیلدها را می‌گوید متوقف می‌شود. devcore فقط برای تست‌های
`flowtest` و `msgadmin` مانده و یک تست جلوی import شدنش در کد غیرتستی را می‌گیرد. تست‌های سرتاسری
`internal/publicapi` و `worker seed-dev` از سرویس‌های واقعی core استفاده می‌کنند، و مجموعه تست انطباق
کیف پول (`RunLedgerSuite`) روی دفتر کل واقعی هم سبز است. در این کار یک اشکال جدی core پیدا و رفع شد:
`provideraccounts.ListActive` بدون فیلتر نوع هیچ حسابی برنمی‌گرداند، پس صف ارسال هیچ حسابی ساخته نمی‌شد.

## What is built

| Area | Where | Notes |
|---|---|---|
| Schema | `migrations/20261202100000_messaging_init.sql`, `…100100_routing_init`, `…100200_dlr_init`, `…100300_inbound_init`, `…100400_webhooks_init` | No cross-module FKs (see "Post-merge FKs"). |
| Intake | `internal/messaging/intake.go`, `validate.go` | One transaction: tenant `CanSend`, line, template, `smsparts.Validate`, recipients (`msisdn.Normalize`, dedupe), blacklist/opt-out, content rules, link rule, schedule + advertising window (DEFERRED), routing, `Pricer.Quote`, daily limit, TPS pacing, `Ledger.Hold`, rows, timeline, River `InsertManyTx`. Idempotency-Key replay. |
| Lifecycle + billing | `lifecycle.go` | Every change through `providers.CanTransition`; billing per status (table below); webhook per customer-visible status. |
| Submit worker | `submit.go`, `decide.go`, `jobs.go` | Per-account queue; `ProviderManager.Get` with a freshly loaded account; chunks by live `Capabilities` (recipients, total parts, unique MSISDN); `SubmitRequest.Validate`; per-recipient outcomes; retry / defer / failover / AMBIGUOUS by `Error.Class`+`Scope`; breakers; DLR scheduling; `river.JobCompleteTx` in the last apply transaction. |
| Routing | `internal/routing` | `Planner` (line accounts → admin rule order → kind/status/template ref → breaker state), `RuleStore`, DB-backed `Circuits` mirrored to `RecordCircuit`. Never builds adapters. |
| Ops | `ops.go`, `reconciler.go` | `ApplyProviderStatus` (`Supersedes`), cancel, AMBIGUOUS resolution, sweeper, sandbox simulator, queue reconciler. |
| DLR | `internal/dlr` | Poller (plan §5.1 schedule, OTP faster), `NotFound`×3 → UNKNOWN, 72h → EXPIRED, push via `dlr.push` jobs. |
| Inbound | `internal/inbound` | Poller with 2-minute overlap and window splitting on `Truncated`, push intake, dedupe on `(line, ProviderRef)`, «لغو11» opt-out, `inbound.received` webhook. |
| Webhooks | `internal/webhooks` | Standard Webhooks (`webhook-id/timestamp/signature`, `whsec_` secrets encrypted with secretbox), retries ≈72h, replay, rotation, SSRF-safe client. |
| Public API | `api/public/openapi.yaml`, `internal/publicapi` (`publicgen` generated) | Bearer `sk_live_`/`sk_test_`, scopes, per-key rate limit, Idempotency-Key, problem+json, voice → 501. |
| Admin API | `api/admin/messaging.yaml`, `internal/messaging/msgadmin` (`msgadmingen` generated) | 32 operations, `x-permission` enforced by a strict middleware that fails closed; `spec_test.go` keeps spec, map and generated interface in sync. |
| Wiring | `internal/app/wire_messaging.go`, `cmd/worker` | See "Wiring". `worker seed-dev` creates demo data through the core services (dev only, re-runnable). |
| Test stand-ins | `internal/messaging/devcore` | Postgres-backed Ledger/Pricer/Tenants/Lines/Templates/ProviderAccounts/Settings used only by `flowtest` and `msgadmin` tests (`TestNoProductionImports` keeps it out of non-test code), plus `RunLedgerSuite` (ledger conformance suite, also run against `billing.PGLedger`). |

## Wiring (`internal/app/wire_messaging.go`)

- **Real core only:** messaging requires every core contract field `wireCore` sets (`a.Ledger,
  a.Pricer, a.Tenants, a.Lines, a.Templates, a.ProviderAccounts, a.Settings`); if one is nil,
  `app.New` fails in every environment with an error naming the missing fields. The former
  dev/test devcore fallback was removed after the merge.
- `App.Messaging()` returns the messaging services of an App (`MessagingServices`); kept in a
  package map so `app.go` needs no new fields. `publicapi.NewRouter(a)` uses it.
- `a.EventSink = messagingSink`: `HandleStatus` → `dlr.push` job (queue `dlr`, idempotent,
  snoozed while the message is not SUBMITTED yet); `HandleInbound` → stored at once (dedupe).
- Workers (every process): `messaging.submit`, `messaging.sandbox`, `messaging.sweep`,
  `dlr.poll`, `dlr.push`, `inbound.poll`, `webhooks.deliver`. Periodic (leader only):
  `dlr.poll` (10s), `inbound.poll` (15s), `messaging.sweep` (1m), each unique while pending/running.
- Queues: `dlr`, `inbound`, `webhooks` only in `ProcessWorker`; `submit_<account>` by the
  reconciler; sandbox and sweep jobs use `control`.
- Reconciler `a.AddBackground("provider-accounts")`, every 10s: worker handles
  `PlacementAnyProcess` kinds, gateway handles `PlacementGateway` kinds (and calls
  `ProviderManager.Get` eagerly for each active account and after each Version change so SMPP
  binds open at boot); queue size = `MaxConcurrency` (default 4); disabled/deleted accounts →
  `RemoveQueue` (30s bound) + `Invalidate`.
- Admin routes: `a.AddAdminRoutes("messaging", admin.Mount)`.

## Decisions taken without asking (please review)

Intake
- Traffic class: OTP sends → `otp` (priority 1); advertising line → `bulk`; else `transactional`.
- Invalid, duplicate (sms/otp), blacklisted and opted-out recipients are reported in
  `rejected[]` and **not stored**; all rejected → 422 `invalid_recipients`. P2P keeps repeated
  numbers (the chunker separates them).
- Global blacklist applies to every class **except OTP**; tenant opt-outs apply to
  **advertising lines only**. Limits: 5000 recipients per sms request, 1000 per p2p, 1 per OTP,
  schedule ≤ 90 days ahead.
- Content rules: `block` → 422 `content_rejected`; `review` only sets `message_requests.flagged`
  (no moderation queue yet). Matching normalizes Persian/Arabic letters and digits.
  `BlockLinksOnAdvertising` rejects URLs/domains on advertising lines.
- Advertising window: checked at intake (→ DEFERRED with `sendAt` = next opening) **and again
  at claim time** (a queued bulk message outside the window is deferred again).
- Daily limit (`DailyMessageLimit`): counted per Tehran calendar day of intake, live only,
  canceled messages still count. `MaxTPS`: a per-tenant pacing slot (`tenant_send_pacing`)
  spreads submit jobs (100 messages each) of immediate live non-OTP sends and stamps each paced
  message's `not_before`; OTP and scheduled/deferred sends are not paced. A job claims messages
  whose `not_before` is at most 30s ahead (`ClaimSkew`, DB vs. app clock skew).
- Default sender: OTP → tenant's default `otp` line, else `service`; sms/p2p → `service`.
- Idempotency-Key is stored on `message_requests` (unique per API key, **no 24h expiry**), so
  the key and the request commit atomically; replay returns the stored response with
  `Idempotency-Replayed: true`; different body → 422 `idempotency_key_reused`.
- OTP: the rendered text (with the code) and params are stored in `message_requests`; the admin
  API never returns OTP bodies. Scrubbing them after a final status is a follow-up.

Money (refs are per message, so a polled and a pushed DLR can never charge twice)
- Hold: `message_request:<id>`, amount = Σ gross, `ExpiresAt` zero (may cover AMBIGUOUS).
- SUBMITTED (accepted) / QUEUED_AT_PROVIDER / SENT_TO_OPERATOR / DELIVERED → `Capture(msg:<id>)`.
- `OutcomePendingDLR` (provider dropped someone) → stays held until the DLR.
- UNDELIVERED / EXPIRED / UNKNOWN → capture, or with `RefundUndelivered` release / `Refund(msg:<id>:refund)`.
- Rejections, FAILED, FAILED_PROVIDER, CANCELED → `Release(msg:<id>)` / refund if captured.
- AMBIGUOUS → nothing until a provider report or an operator decision: `failed` (FAILED +
  release), `resend` (QUEUED, hold kept), `sent` (SUBMITTED + capture, polling resumes). DLR
  expiry never touches AMBIGUOUS. Sandbox (`sk_test_`) never touches the ledger.
- A capture on a hold that closed early → `charge_state = uncollected` + error log (reconcile).

Submit / routing
- Same-route retries for transient/rate-limited errors: at most 3 (backoff 10s·2ⁿ, ≤10m,
  `RetryAfter` wins); OTP fails over at once (and retries on the same route only when no other
  route is left). Ambiguous: no automatic retry unless `Capabilities.Idempotent`; an OTP fails
  over to the next route (plan §2) and stays AMBIGUOUS only when none is left.
- Failover candidate order: healthy accounts, then (OTP) accounts without the template ref that
  send the rendered text, then accounts with an open breaker. No candidate left → the error's
  final status (FAILED before a submit started; for a per-recipient rejection the provider's own
  status).
- Breakers (`routing_circuits`): account-blocked → 5 min; permanent route-scoped
  (sender_line/template/capability) → 30 min; 5 consecutive transient account failures → 1 min.
  Open past `open_until` = half-open (traffic allowed; success closes). `routing_circuits` is the
  only source routing reads; `provideraccounts` `Circuit` is a mirror for the panel. A breaker opened
  by a call is not closed by recipients accepted in the same call. Deleted/disabled accounts fail
  over without a breaker. Admin can reset a breaker.
- Routing rules may only reorder (or with `exclusive`, restrict) a line's accounts; weights are
  not implemented (ordered preference only).
- Sweeper: SUBMITTING > 10 min → AMBIGUOUS (`messaging.stuck_submitting`); waiting messages
  > 30 min past their time (`not_before`, else last status change) → new jobs of ≤100, or failover
  when their account is unusable.

DLR / inbound / webhooks
- Poll schedule after submit: 15s, 1m, 3m, 10m, 30m, 2h, 6h, 24h, 48h (OTP: 5s, 15s, 30s, 1m,
  2m, 5m, 10m, 30m, then as normal); EXPIRED at 72h; push providers and providers without DLR get
  expiry-only rows.
- Inbound: first poll looks back 1h, then from the cursor minus 2 minutes (at most 24h); a
  truncated page is halved down to 1s. «لغو11»/«لغو ۱۱»/STOP opts the sender out of the line's
  tenant; on a shared line, of the tenant that last sent to that number from it (30 days).
  Pushes to unknown lines or lines without `inbound` are dropped.
- Webhook events: `message.status_changed` for every status except ACCEPTED/QUEUED/SUBMITTING;
  `inbound.received` for MO on a tenant's line. Envelope `{type, timestamp, data}`. Dev/test allow
  http and private targets (`AllowPrivate`); staging/prod require https and public IPs.

Public / admin API
- Rate limit per API key in process: 20 req/s, burst 40 (`RateLimit-*` headers, 429 + `Retry-After`).
  Client IP = TCP peer (no `X-Forwarded-For` trust yet). Body limit 1 MiB. The generated decoder
  ignores unknown JSON fields (unlike `httpx.DecodeJSON`).
- `/v1/lines`, `/v1/templates` type-assert the optional contract extensions `lines.TenantLister` /
  `templates.TenantLister` (core implements both); 501 when a directory lacks them.
  `/v1/voice/*` and `channel=voice` → 501 `not_implemented`.
- Admin permissions: reads `messages.read`; cancel/resolve/replay `messages.manage`;
  blacklist/opt-outs/content rules `moderation.review`; routing `providers.read`/`providers.manage`;
  webhook endpoints `tenants.read`/`tenants.write`.

## Requests to other owners

- **core — optional list methods:** done after the merge as `lines.TenantLister` and
  `templates.TenantLister` (`ListForTenant`); publicapi type-asserts those contract interfaces and
  the end-to-end test checks both listings.
- **core — ledger conformance:** done after the merge: `billing.PGLedger` passes
  `devcore.RunLedgerSuite` (`internal/billing/devcore_suite_test.go`) besides core's own
  `billingtest` suite; no contract difference was found. Messaging relies on: per-(hold, kind) ref
  scope, auto-close when captures + releases reach the amount, `Release` on a closed hold →
  `ErrHoldClosed` (tolerated).
- **core — `RecordCircuit` on an unknown account** returns `ErrNotFound`; routing ignores it.
- **integrator — post-merge FKs:** `message_requests.tenant_id → tenants`, `.api_key_id → api_keys`,
  `.line_id → sender_lines`, `.template_id → templates`; `messages.tenant_id → tenants`,
  `.account_id → provider_accounts`; `dlr_polls.message_id → messages (ON DELETE CASCADE)`,
  `.account_id → provider_accounts`; `inbound_messages.account_id → provider_accounts`,
  `.tenant_id → tenants`; `optouts.tenant_id`, `webhook_endpoints.tenant_id → tenants`;
  `routing_circuits.account_id → provider_accounts`. (`messages.request_id` already has its FK.)
- **integrator / core — admin session:** `adminapi` must mount `AdminMounts()` inside the session
  middleware that calls `iam.WithAdmin`; until then every messaging admin route answers 401.
- **integrator — proxy config:** a config field for trusted proxies (e.g.
  `PUBLIC_TRUSTED_PROXIES`) so the Public API can read the client IP from `X-Forwarded-For` for
  key IP allowlists. Messaging does not serve `WORKER_METRICS_ADDR`.
- **pishgamrayan / smpp:** set `StatusUpdate.MessageID` whenever known (push adapters always);
  set `InboundMessage.AccountID` (inbound falls back to the line's first account, else rejects).
- **admin session:** `api/admin/messaging.yaml` and `api/public/openapi.yaml` are ready for orval.

## Not done / known limits

- Monthly partitioning of `messages` / `message_events` (plan §7).
- Moderation queue for `review` content rules (flag only); admin-panel sending (the service
  supports `Source = panel`, no endpoint yet); `smart.send_completed` webhook; voice (501).
- Per-account `MaxQPS` is enforced per process (provider calls per second, `messaging/qps.go`);
  `MaxConcurrency` sizes the submit queue and an edit resizes it (integrator review fixes).
- Alerts (notify) for AMBIGUOUS, opened breakers and provider drops are log lines only.
- Rate limiting and breaker caches are per process (Redis later, ADR 0001 §3).
- OTP codes are stored in plain text (scrub after final status — follow-up).

## Running and testing

```sh
cd backend
make env session=messaging && make db && make migrate
set -a; . ./.env; set +a; go run ./cmd/worker seed-dev   # dev only, prints demo API keys
make run-api      # Public API on PUBLIC_ADDR (8180), admin on 8181
make run-worker   # River leader + submit/DLR/inbound/webhooks
```

Tests: unit (`internal/messaging`, `routing`, `dlr`, `publicapi`, `webhooks`), flow tests
driving River jobs with a fake clock (`internal/messaging/flowtest`: intake rules, ledger
effects, failover, AMBIGUOUS, retries, chunking, templates, DLR poll/push/expiry/UNKNOWN, sweep,
inbound, reconciler), and end-to-end tests through `app.New` + River + HTTP on the **real core
modules** (`internal/publicapi/e2e_test.go`; data seeded through the core services the way the
Admin API does — tenant KYC upload and approval, four-eyes top-up, tax rate and default price list,
API keys, fake provider accounts, lines, an approved OTP template with a provider ref: send →
submit → fake → DLR → signed webhook with ledger checks, idempotency replay, OTP by template,
sandbox, scopes, `/v1/lines` and `/v1/templates`, failover and AMBIGUOUS resolved through the
admin API).

`worker seed-dev` (dev only) uses the core services: a fake provider account `fake (dev)` that
auto-delivers after 5s, the shared SMS service line `50004000` it serves, the current tax rate
(10% VAT, 40 rial levy per part) and a default price list (1000 rial per part for SMS and OTP)
when none exist, the demo tenant (national id `00000000000`, activated by a KYC document upload
and approval), a one-time wallet credit of 10,000,000 rial (ledger ref `seed-dev`) and a new live
and sandbox API key on every run, printed once. Re-running reuses the existing demo objects.
