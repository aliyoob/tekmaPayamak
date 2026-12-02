# Integrator — post-merge status

## خلاصه (فارسی)

هر پنج شاخه (core، pishgamrayan، smpp، messaging، admin) در `main` merge شدند و دوره کار موازی تمام
شد؛ جدول مالکیت در `CLAUDE.md` از این پس اطلاعاتی است و ماژول‌های voice، smart، notify و reports
هنوز مالک ندارند (ADR 0001، تصمیم‌های ۱۴ تا ۱۸). در این دور integrator این‌ها را انجام داد:

- **کلیدهای خارجی بین ماژول‌ها** در مایگریشن `20261202120000_foundation_crossmodule_fks.sql` (۳۰ قید؛
  پیش‌فرض NO ACTION و CASCADE فقط برای وضعیت لحظه‌ای) با تست روی دیتابیس تازه، رفت و برگشت مایگریشن،
  و اصلاح تست‌هایی که ردیف مرجع نمی‌ساختند.
- **قرارداد Provider:** interface اختیاری `VoiceGroupManager` با نوع خنثای `VoiceGroup` (آداپتور پیشگام
  به آن منتقل شد) و مقایسه دقیق کلیدهای پیکربندی در `DecodeConfig` (`baseURL` دیگر به جای `baseUrl`
  پذیرفته نمی‌شود).
- **فهرست خطوط و الگوهای مشتری** (`lines.TenantLister`، `templates.TenantLister`) برای `GET /v1/lines`
  و `GET /v1/templates` در API عمومی.
- **Makefile:** `make run-pishgamsim` و `make run-smscsim`؛ `GATEWAY_METRICS_ADDR` در `platform/config`
  اعتبارسنجی می‌شود.
- **مستندات:** `CLAUDE.md` و ADR 0001 (پایان دوره موازی، FKها، devcore، رد آدرس رسمی پیشگام در dev/test،
  پیگیری proxy مورد اعتماد).

درخواستی که انجام نشده با دلیلش در جدول زیر آمده است.

## Request status

Every request in `docs/handoff/{core,pishgamrayan,smpp,messaging,admin}.md` addressed to
the integrator or to another owner, as of 2026-12-02. "This round" means the post-merge
integration round on `main` (several passes ran at once: integrator, messaging, core,
admin).

### core.md

| # | Request | Status |
|---|---|---|
| C1 | Post-merge FKs: `tenants.price_list_id`, `sender_lines.tenant_id`, `templates.tenant_id`, `template_provider_refs.provider_account_id`, `topups`/`adjustments`/`wallets`/`holds`/`ledger_transactions.tenant_id`, `provider_costs.provider_account_id` | **Done** — `migrations/20261202120000_foundation_crossmodule_fks.sql` (also `ledger_entries.tenant_id`, `refunds.tenant_id`), checked by `platform/migrate` `TestCrossModuleForeignKeys`. |
| C1b | `sender_lines.provider_account_ids` (`uuid[]`): FK integrity needs a join table | **Deferred** — the ordered array is the routing preference list; core already rejects unknown account ids on write (422) and accounts are never hard-deleted. A `sender_line_accounts(line_id, account_id, position)` table is worth it only if accounts ever become deletable. |
| C2 | Trusted proxy config (`ADMIN_TRUSTED_PROXIES`) so `adminapi.clientIP` can use `X-Forwarded-For` | **Done (review fixes)** — `Cfg.AdminTrustedProxies`, `httpx.ClientIP` (rightmost untrusted entry), used by `adminapi`; see "Review fixes". |
| C3 | Out-of-band temporary passwords need `internal/notify` | **Deferred** — `notify` has no owner yet (sprint 5+); temporary passwords stay one-time in the API response. |
| C4 | `platform/blobstore` only if files should leave Postgres | **Deferred (not needed)** — KYC documents and receipts (≤ 10 MiB, `bytea`) are fine at current volume; revisit with storage growth or backups size. |

### messaging.md

| # | Request | Status |
|---|---|---|
| M1 | Optional `ListForTenant` on `lines.Directory` / `templates.Directory` | **Done** — `lines.TenantLister` and `templates.TenantLister` in the contracts, implemented by `lines.Service` (the lines `ResolveForTenant` accepts: dedicated + shared, active, not expired; by number) and `templates.Service` (every status, oldest first); integration tests in `internal/lines` and `internal/templates`. `publicapi`'s local interfaces match them, so `/v1/lines` and `/v1/templates` no longer answer 501. |
| M2 | Run `devcore.RunLedgerSuite` against the real `billing.Ledger` | **Done this round** (messaging pass, `internal/billing/devcore_suite_test.go`). The suite now inserts a `tenants` row for every tenant id it uses, so it passes with the FKs. |
| M3 | `RecordCircuit` on an unknown account returns `ErrNotFound`; routing ignores it | **No change needed** — with `routing_circuits.account_id → provider_accounts` an unknown account cannot get a breaker row either. |
| M4 | Post-merge FKs: `message_requests` (tenant, api key, line, template), `messages` (tenant, account), `dlr_polls` (message CASCADE, account), `inbound_messages` (account, tenant), `optouts`, `webhook_endpoints`, `routing_circuits` | **Done** — all of them, plus `webhook_deliveries.tenant_id`, `routing_rules.tenant_id`, `tenant_daily_usage`/`tenant_send_pacing` (CASCADE) and `inbound_cursors.account_id` (CASCADE). |
| M5 | `adminapi` must mount `AdminMounts()` inside the session middleware (`iam.WithAdmin`) | **Done by core** — `adminapi/router.go` mounts other modules' routes behind session, password-change, CSRF and audit context. |
| M6 | Trusted proxies for the Public API (`PUBLIC_TRUSTED_PROXIES`) | **Done (review fixes)** — `Cfg.PublicTrustedProxies`, used by `publicapi` authentication (key IP allowlists). |
| M7 | Adapters set `StatusUpdate.MessageID` and `InboundMessage.AccountID` | **Done** — SMPP always sets both; the PishgamRayan adapter echoes `DLRQuery.MessageID` and sets `AccountID` on every pulled MO. |
| M8 | `messaging.yaml` / `api/public/openapi.yaml` ready for orval | **In progress this round** (admin pass, see A7). |

### pishgamrayan.md

| # | Request | Status |
|---|---|---|
| P1 | `make run-pishgamsim` + mention in `CLAUDE.md` | **Done** — plus `make run-smscsim`; flags through `PISHGAMSIM_FLAGS` / `SMSCSIM_FLAGS`. |
| P2 | Assign the voice-approval and SmartSMS sync workers | **Deferred** — they need the voice/smart modules' tables; noted on the unassigned row of the ownership table. |
| P3 | Optional `VoiceGroupManager` with a neutral `VoiceGroup` | **Done** — `providers.VoiceGroup{Ref, Title}`, `providers.VoiceGroupManager`; `WSAdapter.VoiceGroups` returns the neutral type (compile-time assertion, simulator test through the interface). |
| P4 | SmartSMS access for `internal/smart` (import `pishgamrayan.SmartAPI` vs a `providers.SmartProvider`) | **Deferred** — no consumer yet; decided with the smart module's owner. Until then nothing outside the adapter uses `SmartAPI`. |
| P5 | `DecodeConfig` accepts keys that differ only by case | **Done** — keys must match the json names exactly; the error names the key and suggests the right spelling (`unknown field "baseURL" (keys are case-sensitive: did you mean "baseUrl"?)`). |
| P6 | Document that dev/test factories refuse the official endpoint and re-check the allowlist | **Done** — `CLAUDE.md` (Base URLs) and ADR 0001 §17. |

### smpp.md

| # | Request | Status |
|---|---|---|
| S1 | `GATEWAY_METRICS_ADDR` in `platform/config` | **Done** — `Cfg.GatewayMetricsAddr` (optional, `host:port`, validated by `Load`). `cmd/smpp-gateway` now reads `a.Cfg.GatewayMetricsAddr`. |
| S2 | An `App.SMPP` field instead of the package-level map in `wire_smpp.go` | **Deferred** — behaviour-neutral refactor of `app.go` + `wire_smpp.go`; do it the next time `app.go` changes. |
| S3 | `StartWorkers` returns `ErrNoWorkers` while no module registers a worker | **No change needed** — messaging registers workers unconditionally, so every working process starts River. |
| S4 | New `go.mod` dependencies (`gosmpp`, `x/time`, oapi runtime/nullable, `yaml.v3`) | **Merged** — `go build ./...` and the suites pass. |
| S5 | Process manager stop grace (`WORKER_SOFT_STOP_TIMEOUT` + 40s) | **No change needed** — unchanged in `CLAUDE.md` / ADR §12. |
| S6 | Leader election for binds across gateway instances | **Deferred** — run exactly one `cmd/smpp-gateway`; needed before a second gateway instance. |

### admin.md

| # | Request | Status |
|---|---|---|
| A1 | `core.yaml`: document 403 `csrf_failed` | **Open (core)** — the panel already handles it (refresh token, retry once). |
| A2 | `core.yaml`: names next to ids (`createdByName`, `tenantName`, …) or `?ids=` on `listTenants` | **Open (core)** — the panel shows short ids or cached `getTenant` lookups meanwhile. |
| A3 | Dashboard counts (`GET /dashboard/summary` or `total`) | **Deferred** — with the sprint 3 dashboard. |
| A4 | `listAuditLogs.action`: exact match or prefix | **Open (core)** — the mock treats it as a prefix. |
| A5 | Which channels `TaxRate.levyPerPart` applies to | **Answered by core's implementation** (`docs/handoff/core.md` decision 10: `sms`, `otp`, `smart`); still to be written into `core.yaml`. |
| A6 | Inline variant of `downloadKycDocument` | **Deferred** — optional; download works. |
| A7 | orval outputs for `messaging.yaml` and `smpp.yaml` | **In progress this round** (admin pass: `admin/orval.config.ts`, `admin/src/api/{messaging,smpp}`). |
| A8 | `.claude/launch.json` is not committed | **No change needed** — local preview config. |

## Follow-ups created by this round

- **messaging — unknown tenant ids in admin writes.** `AddOptout`, `CreateWebhookEndpoint`
  and routing rules with a `tenantId` that does not exist used to store an orphan; with the
  FKs they failed with SQLSTATE 23503, which `msgadmin.mapErr` turned into a 500.
  **Done:** `msgadmin.mapErr` maps a violation of a `*_tenant_id_fkey` / `*_account_id_fkey`
  constraint (`db.ForeignKeyViolation`) to 422 `validation_failed` with
  `errors[0] = {field: tenantId, code: unknown_tenant}` (or `accountId` / `unknown_account`);
  other FK violations stay 500 (they are bugs). Asserted in `msgadmin` `TestAdminEndpoints`.
- **messaging — devcore.** Its `Create*` helpers now insert inert shadow rows into the real
  core tables (`devcore/shadow.go`) so `flowtest` and `msgadmin` tests satisfy the FKs; move
  those tests to the real core services and delete devcore.
- **Dev databases.** `tekma_msg_dev` holds a message and a request created through devcore
  (tenant ids not in `tenants`): `make migrate` fails on the FK migration there; drop and
  recreate it. `tekma_core_dev` has no orphans.
- `cmd/smpp-gateway` → `a.Cfg.GatewayMetricsAddr` (S1).

## Verification (this round)

- Fresh database: all migrations up, the 30 FKs present with the intended ON DELETE, an
  orphan refused, a message delete cascading to its DLR poll, a tenant with history not
  deletable, the FK migration rolled back alone and re-applied
  (`internal/platform/migrate`, `TestCrossModuleForeignKeys`).
- `TEST_DATABASE_URL=postgres://localhost:5432/postgres?sslmode=disable go test -count=1 ./...`
  green across the tree (with the other passes' work in the same checkout).
- `make run-pishgamsim` / `make run-smscsim` started on the integrator block (8484, 8485,
  control 8486), answered, and were stopped.

## Full-system test (`backend/internal/systemtest`)

### خلاصه (فارسی)

یک تست سرتاسری خودکار برای کل سامانه اضافه شد (`TestFullSystem`). این تست سیم‌کشی واقعی هر سه
باینری (`cmd/api` با هر دو router، `cmd/worker` و `cmd/smpp-gateway`) را در یک پروسه روی یک دیتابیس
بالا می‌آورد، شبیه‌ساز پیشگام رایان (pishgamsim) و شبیه‌ساز SMSC (smscsim) را کنارش اجرا می‌کند و
مثل یک اپراتور واقعی فقط از راه Admin API و مثل یک مشتری فقط از راه Public API کار می‌کند. هیچ
درخواستی به پیشگام رایان واقعی یا SMSC واقعی نمی‌رود. تست بدون `TEST_DATABASE_URL` رد می‌شود و
با `make test-integration` اجرا می‌شود (حدود یک دقیقه).

این تست سه اشکال واقعی پیدا کرد که رفع شد:

۱. **قیمت در sandbox:** ارسال با کلید `sk_test_` قیمت واقعی را برمی‌گرداند (مثلاً `totalPrice: 1140`)،
   در حالی که قرارداد API عمومی می‌گوید قیمت‌های sandbox صفر است. حالا قیمت و هزینه پیام‌های
   sandbox صفر ذخیره و گزارش می‌شود.
۲. **شمارش `recipients`:** در `GET /v1/message-requests/{id}` و `GET /admin/v1/message-requests/{id}`
   عدد `recipients` گیرندگان ردشده را هم می‌شمرد؛ قرارداد می‌گوید «پیام‌های ساخته‌شده». حالا
   `recipients` تعداد پیام‌های ساخته‌شده است و `rejected` جداگانه می‌آید.
۳. **منطقه زمانی:** زمان‌هایی که ماژول‌های پیام‌رسانی از دیتابیس می‌خواندند با منطقه زمانی سرور
   (`+03:30` روی سرور تهران) برمی‌گشت و زمان‌های core با `Z`؛ یعنی خروجی API به تنظیم سرور بستگی
   داشت. حالا هر pool (`db.Open` و `dbtest.New`) مقدارهای `timestamptz` را به UTC می‌خواند.
   این‌ها همان یافته‌های ۱ و ۲ پنل ادمین در `docs/handoff/admin.md` بودند.

### What it drives

Operator, Admin API only (after the first super admin, which `cmd/api create-admin` makes
with a service call):

- password + TOTP login (enrollment), `password_change_required` on core and mounted
  routes before the forced password change, `csrf_failed` without the token;
- a finance admin created by root (four-eyes: it may not approve its own top-up, root does);
  RBAC (finance may not create provider accounts);
- tenant → KYC document upload → approval (activates it); tax rate + default price list;
  top-up (Idempotency-Key) approved by the other admin;
- provider accounts: `pishgamrayan_ws` on pishgamsim (allowlisted `baseUrl`, a
  non-allowlisted one → 422 `base_url_not_allowed`, live `check` through the sim) and
  `smpp` on smscsim (`check` in cmd/api → 409 `gateway_only`); four lines (service+inbound
  and otp on PishgamRayan, service+inbound and advertising on SMPP); an OTP template
  approved and mapped to the sim's otpId 1026; live and sandbox API keys; a webhook
  endpoint; our global blacklist.

Customer, Public API only:

- broadcast on PishgamRayan with intake rejections (duplicate, invalid, blacklisted),
  Idempotency-Key replay and reuse (422); a two-part UCS-2 broadcast over SMPP; P2P;
  OTP by template from the default OTP line; a sandbox send (free, never reaches the SMSC);
- outcomes scripted in the simulators: delivered, provider blacklist → REJECTED_BLACKLIST,
  undelivered, filtered text → REJECTED_INVALID at submit, `ESME_RINVDSTADR` →
  REJECTED_INVALID, `UNDELIV` receipt; DLRs polled from PishgamRayan (with the intermediate
  SENT_TO_OPERATOR) and pushed over the SMPP bind;
- inbound polled from pishgamsim and an SMPP MO «لغو11» → opt-out; the next advertising
  send rejects the number (`opted_out`), is scheduled, canceled, its hold released;
- a lost answer (504 after the Send) → AMBIGUOUS, money held, resolved `failed` by the
  operator (event names the operator; a second resolution → 409);
- an admin SMPP rebind, then a send over the new bind; suspended tenant → 403
  `tenant_inactive`; disabled SMPP account → 422 `no_route` and the gateway unbinds.

Checked: final status of every message, timelines (sources `submit`, `dlr.poll`,
`dlr.push`, `operator`), every hold's captured/released amounts and closure, wallet
(public and admin), ledger entries, double entry per transaction and the revenue / VAT /
levy split from the books, request and message views in both APIs (UTC times), admin
inbound / opt-out / ambiguous / circuits / blacklist / SMPP bind views and audit log,
what reached each simulator (calls, otpId, credit spent, segments and UDH, receipts, MO),
signed webhooks (no internal statuses, sandbox flag, delivery list, replay with the same
`webhook-id`).

Test-only tuning: `dlr.PollInterval` 1s, DLR schedules starting at 2s / 1s, inbound poll
2s (set before `app.New`); pishgamsim's progression reaches the final status after 6s.
Pools: api 5, worker 8, gateway 5 connections. `SYSTEMTEST_LOG=1` streams the logs; on
failure the tail is printed.

### Bugs found and fixed

| # | Bug | Fix |
|---|---|---|
| B1 | Sandbox sends reported and stored real prices (`totalPrice`, `messages[].price`, `GET /v1/messages/{id}.price`) although the public spec says sandbox prices are 0. | `messaging` intake zeroes the charge and cost of sandbox messages after quoting; `flowtest` `TestSandbox` and the publicapi e2e test assert it. |
| B2 | `recipients` on public and admin message requests counted rejected recipients (spec: "Messages created"). | `messaging.Request.Created()` (= recipients − rejected) used by `publicapi` and `msgadmin`; asserted by the publicapi e2e test and the system test. |
| B3 | Times read from PostgreSQL were in the host's zone (`+03:30` on a Tehran host) in messaging's admin and public responses, while core answered UTC. | `db.UTCTimes` (registered by `db.Open` and `dbtest.New`) scans `timestamptz` and arrays of it as UTC; `platform/db` `TestTimesScanInUTC`. |

From the admin findings (messaging), **done** afterwards: a content rule validation error
is a `messaging.ContentRuleError` and answers 422 with `errors[0].field` (`pattern` /
`invalid_regex` for a bad regex); list query parameters outside the specs answer 400
`invalid_request` naming the parameter — `limit` outside 1..200 (`messaging.PageOf`, used by
`msgadmin` and `publicapi`) and an unknown `status` enum value. A date without a time in
`from`/`to` is still accepted as midnight UTC (oapi-codegen's binder).

Verification: `make check` and
`TEST_DATABASE_URL=postgres://localhost:5432/postgres?sslmode=disable make test-integration`
green; `TestFullSystem` passed 3 runs in a row (about 50s each) and once with `-race`.

The per-session pick-up notes written before the parallel phase are in git history; their
rules live in `CLAUDE.md` and ADR 0001.

## Review fixes

### خلاصه (فارسی)

یک بازبینی امنیتی و عملیاتی پس از merge، ۱۷ یافته داشت که همه رفع شدند و تست رگرسیون دارند:

- **قاعده چهارچشم** حالا دوطرفه است: سازنده حساب یا بازنشانی‌کننده رمز یک ادمین، و دو ادمینی که یک نفر
  صادرشان کرده (حتی از راه زنجیره)، نمی‌توانند درخواست شارژ/اصلاح یکدیگر را تأیید کنند. ادمین مستقل با
  `cmd/api create-admin` ساخته می‌شود.
- **ورود ادمین پشت proxy پنل:** `ADMIN_TRUSTED_PROXIES` و `PUBLIC_TRUSTED_PROXIES` اضافه شدند و
  محدودیت هر IP دیگر هیچ‌وقت ادمینی را که خطا نکرده قفل نمی‌کند. قفل حساب فقط از پایگاه داده خوانده
  می‌شود، پس `reset-admin-password` بلافاصله قفل را باز می‌کند. حدس رمز فعلی در «تغییر رمز» هم شمرده
  می‌شود و پس از ۵ بار حساب قفل و نشست‌ها باطل می‌شوند.
- **ممیزی:** همه عملیات تغییر‌دهنده messaging، وب‌هوک‌ها، مسیریابی و rebind SMPP در `audit_logs` با
  عامل ثبت می‌شوند؛ شماره تلفن در مسیر درخواست‌ها در log پوشانده می‌شود.
- **ارسال:** پیام‌های صف‌شده مشتری تعلیق‌شده ارسال و کسر نمی‌شوند (FAILED، رزرو آزاد)؛ OTP نامشخص
  (AMBIGUOUS) فوراً از مسیر دیگر می‌رود؛ کلید مدارشکن قابلیت برای OTP متنی درست شد؛ پیام‌های حساب
  غیرفعال‌شده ظرف یک دقیقه به حساب بعدی می‌روند؛ هنگام خاموش شدن، کار ارسال پیش از فراخوانی بعدی
  متوقف می‌شود؛ `maxQps` اعمال و تغییر `maxConcurrency` بدون راه‌اندازی مجدد اعمال می‌شود.
- **API عمومی:** کلید sandbox فقط ترافیک sandbox را می‌بیند و لغو می‌کند و پیام دریافتی نمی‌بیند.
- **پنل:** مقصد `ADMIN_API_ORIGIN` هنگام اجرا خوانده می‌شود (route handler به‌جای rewrite)، build
  پیش‌فرض حالت واقعی است و build آزمایشی بدون `ALLOW_MOCK_BUILD=1` رد می‌شود؛ مهلت proxy ۷۰ ثانیه.
- **پیکربندی:** `TEKMA_ENV` اجباری شد و محیط مؤثر هنگام شروع log می‌شود.

### Findings and fixes

| Finding | Fix | Tests |
|---|---|---|
| Four-eyes one-directional | `iam.CredentialLinkBetween`: same admin, either issued the other (create/reset), common issuer, also transitively (recursive CTE on `admin_credential_issuers`); `adminapi.fourEyes` names the link in `detail`; `core.yaml` texts | `adminapi.TestFourEyesIndependence`, `TestTopupsAndAdjustments`, systemtest (root refused, CLI approver approves) |
| Per-IP login limiter global behind the panel proxy (×2) | `ADMIN_TRUSTED_PROXIES` / `PUBLIC_TRUSTED_PROXIES` (`platform/config`), `httpx.ClientIP`; `iam.ipGate` refuses an IP over its budget only for identifiers that failed recently (DB `failed_logins` for accounts) | `TestLoginThrottleBehindOneAddress`, `TestTrustedProxyClientIP`, `httpx.TestClientIP`, `publicapi.TestAuthenticateClientIP`, config tests |
| Break-glass reset did not unlock | DB is the source of truth for accounts; the in-memory identifier limiter only covers unknown identifiers | `TestBreakGlassResetUnlocks` (reset by a second `iam.Service`, like the CLI), `TestLoginLockoutAndRateLimit` |
| ChangePassword unthrottled | wrong current password → `recordFailure`; at `MaxFailedLogins` lock + revoke all sessions + 429 | `TestChangePasswordIsThrottled` |
| Mounted admin mutations unaudited | `audit.Record` in the same tx: msgadmin (blacklist, opt-outs, content/routing rules, circuit reset), `messaging.CancelRequest`/`ResolveAmbiguous`, webhooks (create/update/delete/rotate/replay, now transactional), `smpp.PGStore.RequestRebind`; Public API sets an `api_key` actor | `msgadmin.TestAdminEndpoints` (15 actions, actor, no secret), `publicapi.TestEndToEnd` (cancel actor), systemtest (rebind) |
| Phone numbers in access logs | `httpx.LogPath` masks path segments with ≥ 8 digits (UUIDs kept) in AccessLog, Recoverer, WriteError, DecodeJSON | `TestLogPath`, `TestAccessLogMasksPhoneNumbers` |
| Sandbox keys act on live traffic | `MessageFilter.Live`, `CancelRequestFor`, live check on get message/request, empty inbound for test keys; public spec text | `publicapi.TestEndToEnd` |
| Suspended tenant's queued traffic sent | `claim` (and the sandbox worker) load the tenant in the claim tx; `!CanSend()` → FAILED `messaging.tenant_inactive`, hold released; `resend` of AMBIGUOUS refused 409 `tenant_inactive` | `flowtest.TestSuspendedTenantTrafficIsNotSubmitted` |
| OTP AMBIGUOUS parked | `decideAmbiguous`: OTP fails over (refs kept in the timeline); no route left → AMBIGUOUS (never FAILED), DLR poll scheduled | `decide_test`, `flowtest.TestOTPAmbiguousFailsOver` |
| Capability breaker key mismatch | `routing.candidateKind` (template send without ref = broadcast); `failBeforeSubmit` uses `shape()` | `routing.TestCandidateKind`, `flowtest.TestRenderedOTPCapabilityBreaker` |
| Disabled account strands messages | `messaging.reroute` job (`control`, unique per account): reconciler on removal + sweep for every inactive account with waiting messages; batches until done, keeps scheduled times, deletes the queue's leftover jobs | `flowtest.TestDisabledAccountReroutedAtOnce`, `TestReconciler` |
| Soft stop cuts multi-call jobs | `App.ShuttingDown()`; submit worker snoozes before each further chunk | `flowtest.TestSubmitStopsBetweenChunksOnShutdown`, app shutdown test |
| `maxQps` ignored, `maxConcurrency` edits ignored | per-account `rate.Limiter` before each call (`messaging/qps.go`); `jobs.SubmitWorkers` shared by reconciler and binder; `App.EnsureQueue` resizes | `TestQPSLimiters`, `TestSubmitWorkers`, app resize test |
| Panel origin fixed at build; mock default build | `src/app/admin/v1/[...path]/route.ts` + `src/server/admin-proxy.ts` (origin per request, streamed body, Set-Cookie, XFF); build defaults to real, mock build needs `ALLOW_MOCK_BUILD=1` (`pnpm build:mock`) | `admin-proxy.test.ts`, `api-mode.test.ts`; `next start` smoke test with a runtime origin |
| Proxy timeout below check budget | proxy timeout 70s (`ADMIN_API_TIMEOUT_MS`) > WriteTimeout 60s > `checkTimeout` 45s (documented in `check.go`) | proxy timeout test |
| Unset `TEKMA_ENV` = dev | required by `config.Load`/`Validate`; `app.New` logs the environment (and warns in dev/test) | config tests |

Deployment notes: set `TEKMA_ENV`; list the admin panel's Next server and its TLS proxy in
`ADMIN_TRUSTED_PROXIES` (the TLS proxy must append the client to `X-Forwarded-For`), the
Public API's load balancer in `PUBLIC_TRUSTED_PROXIES`; set `ADMIN_API_ORIGIN` at runtime for
`next start`; provision the second approver with `cmd/api create-admin`.

