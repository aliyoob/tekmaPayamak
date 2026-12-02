# admin session — handoff

Branch `claude/admin-panel-22dc48`, owns `admin/**` only.

## Integration on `main` (2026-12-02): messaging.yaml + smpp.yaml

### خلاصه (فارسی)

پس از ادغام شاخه‌ها، کلاینت و mockهای MSW از هر سه قرارداد (`core.yaml`، `messaging.yaml`،
`smpp.yaml`) ساخته می‌شوند و صفحه‌های جای‌نگهدار پیام‌ها با صفحه‌های واقعی جایگزین شدند: جست‌وجوی
پیام‌ها با فیلتر (گیرنده با ارقام فارسی، وضعیت، مشتری، ارائه‌دهنده، بازه شمسی) و جزئیات پیام با
تاریخچه وضعیت و کدهای خام ارائه‌دهنده؛ درخواست‌های ارسال با نوار پیشرفت و لغو پیام‌های ارسال‌نشده؛
صف پیام‌های نامشخص (AMBIGUOUS) با سه تصمیم؛ پیام‌های دریافتی؛ لیست سیاه و انصراف (لغو۱۱)؛ قواعد
محتوا؛ مسیریابی و مدارشکن‌ها؛ وب‌هوک‌ها (نشانی‌ها با کلید امضای یک‌بارنمایش، ارسال‌ها با ارسال
دوباره)؛ وضعیت bindهای SMPP و «اتصال دوباره» در صفحه حساب SMPP. داشبورد کارت «پیام‌های نامشخص»
دارد و صفحه مشتری زبانه‌های «پیام‌ها» و «وب‌هوک‌ها». همه چیز با مجوزها (RBAC) و خطاهای فارسی است.
پنل در حالت واقعی روی `cmd/api` با پایگاه‌داده تازه (پورت‌های integrator) آزموده شد: ورود، فعال‌سازی
TOTP، تغییر اجباری رمز، `/auth/me`، فهرست و ایجاد مشتری و همه صفحه‌های تازه از طریق proxy نکست؛
ناسازگاری‌ای در پنل پیدا نشد. `pnpm lint && pnpm typecheck && pnpm test && pnpm build` سبزند (۱۰۰ تست).

### What changed

- `orval.config.ts`: one output per spec (`src/api/{core,messaging,smpp}`); `pnpm generate`
  formats all three. Generated faker handlers of the new specs are registered after the
  stateful ones (`src/mocks/handlers/index.ts`).
- Pages (all behind `RequirePermission`, actions behind `Can`/`useCan`, server stays the
  authority):
  - `/messages` (`messages.read`): filters in the URL (`recipient` normalized from any
    Persian/Latin form, `status`, `tenantId`, `accountId`, `requestId`, Jalali `from`/`to`).
    `/messages/[id]`: details, price breakdown (toman, rial in the tooltip), charge state,
    failover order, timeline (`fromStatus → toStatus`, source label, `rawCode`, `detail`);
    OTP/template bodies (null) are explained, never shown.
  - `/message-requests` (+ `[id]`): stacked progress by phase (delivered / in flight /
    queued / AMBIGUOUS / failed / canceled), flags (sandbox, flagged by a `review` rule,
    scheduled, canceled), per-status counts linking to the filtered message search, the
    request's messages, cancel (`messages.manage`, enabled only while ACCEPTED/QUEUED/
    DEFERRED messages exist; 409 `not_cancelable` mapped).
  - `/ambiguous`: oldest first, polls every 30 s; resolve dialog (`failed` / `resend` /
    `sent`, each explained; duplicate warning on resend; optional note ≤ 1000) also on the
    message page; 409 `not_ambiguous` refreshes the views.
  - `/inbound`: line/tenant/date filters, `optout` keyword badge, shared lines labelled.
  - `/blacklist` (tabs: global blacklist, per-tenant opt-outs): exact-number search,
    add/remove with `moderation.review`; numbers validated and normalized client-side,
    server `errors[].code = invalid_number` lands on the field.
  - `/content-rules`: create/edit (PATCH = dirty fields only), inline enable switch,
    delete; an invalid regex lands on `pattern` both for `errors[]` and for a bare 422.
  - `/routing`: rules (ordered account picker reused from lines; "any" conditions are
    omitted on create and sent as `null` on update) and circuit breakers (manual close,
    polls every 15 s).
  - `/webhooks` (tabs by permission: endpoints need `tenants.read`, deliveries
    `messages.read`): create/edit/delete, rotate secret (one-time secret dialog with the
    Standard Webhooks signing note), deliveries with status filter, expandable payload,
    replay (`messages.manage`; 409 `endpoint_deleted` mapped). Tenant page tab too.
  - Provider account page, SMPP accounts: bind table (role, state, since, last error,
    window/in-flight, counters, last report; stale rows marked; "gateway not reporting"
    alert for active accounts), polls every 5 s, rebind with confirmation
    (`providers.manage`, 409 `not_smpp` mapped).
- Nav: groups «ارسال و دریافت» and «انطباق و محتوا»; `NavItem.anyPermission` for pages
  whose tabs need different permissions (webhooks).
- `src/lib/labels-messaging.ts` (Persian labels typed as `Record<Enum, …>` for every
  messaging/smpp enum, phases, tones) and new problem codes in `src/lib/errors.ts`.
- Mock backend: `src/mocks/messaging-seed.ts` (deterministic, seeded after the core data
  so core values do not shift; a second, active SMPP account with tx/rx binds) and
  stateful handlers `src/mocks/handlers/{messaging,smpp}.ts` with the real error codes.
- `MockGate` shows a Persian error instead of spinning forever when the MSW service
  worker cannot start; `next.config.ts` sets `agentRules: false` (`next dev` no longer
  writes an `AGENTS.md` into `admin/`).
- Tests: 34 new (messages search/detail/timeline, AMBIGUOUS resolve + `not_ambiguous`,
  cancel, compliance forms and field errors, content-rule regex errors, routing bodies and
  circuit reset, webhook create/secret/`invalid_url`/rotate/replay, tab visibility by
  permission, SMPP binds/stale/rebind, nav RBAC).

### Real-mode verification (cmd/api, fresh database, integrator ports)

`cmd/api` on `ADMIN_ADDR=127.0.0.1:8481` / `PUBLIC_ADDR=127.0.0.1:8480` with a new
database, `api migrate`, `api create-admin`; the panel with `pnpm dev:real` style
(`ADMIN_API_ORIGIN=http://127.0.0.1:8481`). Through the Next proxy (curl and the in-app
browser): login → `totp_enroll` → enroll → verify (cookie `tekma_admin_session`,
`Path=/admin/v1`, `HttpOnly`, `SameSite=Strict` passes through the rewrite) → 403
`password_change_required` before the change → `POST /auth/password` 204 → `/auth/me` →
list tenants → create tenant 201; a mutation without `X-CSRF-Token` → 403 `csrf_failed`.
Every messaging/smpp list, plus blacklist/opt-out add/remove, content rules, routing rule
create/PATCH with `null`, circuit reset, webhook create/patch/rotate, SMPP rebind (202 and
409 `not_smpp`), request cancel and delivery replay from the UI against sandbox traffic
sent through the Public API. No client/proxy/cookie/CSRF mismatch was found in the panel.

### Backend findings (not fixed here; for messaging / core)

1. **Times not in UTC.** Several messaging admin responses carry the server's local offset
   instead of UTC (spec: RFC 3339 UTC), e.g. `BlacklistEntry.createdAt`
   `2026-12-02T03:59:57.58998+03:30`, `Optout.createdAt`, `AdminMessageRequest.createdAt`
   and `RoutingRule.createdAt` in the PATCH response (the create response is UTC). Looks like
   `timestamptz` values scanned into `time.Time` and serialized without `.UTC()`. The panel
   parses both, but clients comparing strings would break.
2. **`AdminMessageRequest.recipients`** counts the submitted recipients including the
   rejected ones (5 recipients, 1 `invalid_number`, 4 messages → `recipients: 5,
   rejected: 1`); the spec says "Messages created". The panel uses the sum of
   `statusCounts` for progress.
3. **Invalid regex content rule** → 422 `validation_failed` without `errors[]` (only
   `detail`); the spec promises `errors[].field = pattern`. The panel maps it anyway.
   **Fixed:** `errors[0] = {field: pattern, code: invalid_regex}`.
4. **Query parameters are not validated** on messaging lists: `status=BOGUS`,
   `limit=500` (max 200) and `from=2026-12-01` (not a date-time) answer 200 instead of
   400 `invalid_request`. **Fixed** for `limit` and `status` (400 `invalid_request` naming
   the parameter); a plain date in `from`/`to` is still read as midnight UTC.
5. (core, minor) A request the browser aborts (navigation) is logged at ERROR as
   `internal: context canceled` (`/auth/me`).
   **Fixed:** `httpx.WriteError` writes 499 without a body and logs at debug level when
   the request's context was cancelled by the client.
6. (confirm) In `TEKMA_ENV=dev` a webhook URL `http://127.0.0.1:9/x` is accepted (http and
   loopback); the spec only relaxes private/loopback hosts in dev, not `https`.

### Requests

- **messaging / reports:** a stats endpoint (today's sends, delivery rate per provider and
  operator, queue depth, revenue/cost) for the dashboard traffic section.
- **messaging:** an admin search by `clientRef` on `/message-requests`, and `tenantName` /
  account names on list items (the panel resolves names per row, cached).

## خلاصه (فارسی)

پنل ادمین در `admin/` ساخته شد: Next.js 16 (App Router) + TypeScript strict + Tailwind 4 +
shadcn/ui (Radix، راست‌به‌چپ)، فونت وزیرمتن روی خود پروژه، تاریخ شمسی به وقت تهران با
تقویم شمسی، ارقام فارسی، مبالغ به تومان (API ریال است). کلاینت API و mockهای MSW با orval از
`backend/api/admin/core.yaml` ساخته می‌شوند. پیش‌فرض حالت آزمایشی (Mock) است و بدون بک‌اند
کار می‌کند؛ حالت واقعی `/admin/v1` را به `http://127.0.0.1:8081` می‌فرستد.
`pnpm lint && pnpm typecheck && pnpm test && pnpm build` همه سبزند (۶۶ تست).

## How to run

```sh
cd admin
pnpm install
pnpm dev            # mock mode (MSW in the browser), http://localhost:3000
pnpm dev:real       # NEXT_PUBLIC_API_MODE=real, proxies /admin/v1 → ADMIN_API_ORIGIN (default http://127.0.0.1:8081)
pnpm generate       # orval: src/api/core from ../backend/api/admin/core.yaml (+ prettier)
pnpm lint && pnpm typecheck && pnpm test && pnpm build
```

Mock logins (shown on the login page in mock mode only): `admin@tekma.dev`,
`finance@…`, `support@…`, `compliance@…`, `ops@…`, `readonly@…` with password
`tekma-dev-pass`; `new@tekma.dev` / `Temp-Pass-2026` walks through TOTP enrollment and the
forced password change. Any 6-digit TOTP code works except `000000` (→ `invalid_code`).
Mock data is seeded deterministically and resets on reload; the mock session survives
reloads (sessionStorage).

Real mode against core: run core's `cmd/api` on 8081 (`make run-api` with the core
session's `.env`), bootstrap an admin with `go run ./cmd/api create-admin …`, then
`pnpm dev:real`. Cookies stay first-party because the browser only talks to :3000
(core sets `tekma_admin_session` with `Path=/admin/v1`, `SameSite=Strict`, which the
proxy preserves). Production: `pnpm build` builds real mode by default (a mock build is
refused unless `ALLOW_MOCK_BUILD=1`, `pnpm build:mock`); `ADMIN_API_ORIGIN` is read at
request time by `src/app/admin/v1/[...path]/route.ts` (`src/server/admin-proxy.ts`), so set
it in the `next start` environment, not at build time (503 `admin_api_not_configured`
without it). The proxy forwards `X-Forwarded-For`; list this server and the TLS proxy in
front of it in the backend's `ADMIN_TRUSTED_PROXIES`. Proxy timeout:
`ADMIN_API_TIMEOUT_MS` (70s, above the Admin API's 60s write timeout).

## What is built

- Auth: password → TOTP enroll (QR via `qrcode.react` + base32 secret) or verify; Persian
  digits accepted in codes; `challenge_expired` returns to the password step;
  `mustChangePassword` → forced `/change-password` (also reachable from the user menu);
  safe `?next=` redirect (same-origin paths only).
- Session layer (`src/api/fetcher.ts`): one fetch mutator for every orval function;
  `X-CSRF-Token` on every non-GET once a session exists (token from `/auth/me` or
  `/auth/totp/verify`); problem+json → `ApiError` (status, stable `code`, field errors,
  `Retry-After`); 401 `unauthorized` → back to login (with a toast only if a session
  existed); 403 `password_change_required` → change-password page; a CSRF failure refreshes
  the token from `/auth/me` and retries once.
- Errors: `src/lib/errors.ts` maps every code in core.yaml (and core's implementation) to
  Persian; field errors (`errors[].field` JSON paths) land on the matching react-hook-form
  field, unmatched ones are listed in the form alert; request id is shown for support.
- RBAC: navigation, buttons and pages are gated by `Me.permissions` (`useCan`,
  `<Can>`, `<RequirePermission>`); the server stays the authority.
- Pages (plan §10, sprints 1–2): dashboard (work queues: pending KYC, top-ups,
  adjustments, templates; provider health); tenants (search/filters in the URL, create,
  detail tabs: profile PATCH, KYC upload/download/delete/approve/reject/revoke, API keys
  with one-time secret + edit + revoke, wallet balance/ledger (Jalali date range)/holds/
  top-ups/adjustments, lines, templates, audit history; status change with reason, active
  disabled until KYC verified); lines (filters, create, edit incl. inbound flag and ordered
  provider accounts, assignment dedicated/shared/none, sync from provider with dry-run
  preview); provider accounts (list, typed config form per kind, write-only secret,
  secret-on-endpoint-change rule, enable/disable, check with egress IP/latency/balance/
  lines, test send to team numbers with status/errorClass/errorScope, balance chart,
  purchase-cost versions, linked lines; gateway-only kinds disable check/test/sync);
  top-ups and adjustments (create with `Idempotency-Key` per opened form, receipt upload,
  approve/reject with required note, four-eyes hint + server error); price lists
  (versions, effective/next, history, new version prefilled from the latest, make
  default, rename, gross price preview with the current VAT/levy) and tax rates; templates
  (review queue, placeholders highlighted, decide, provider refs); admins (create with
  one-time temporary password, edit, unlock, reset TOTP, reset password; self-changes
  blocked) and the roles × permissions matrix; audit log (action/entity/actor/Jalali date
  filters, before/after diff); settings (advertising window in Tehran time with a plain
  description, default limits, link blocking, alert mobiles; full PUT).
- Placeholders, clearly marked «به‌زودی»: smart SMS, voice, reports (and the traffic
  section of the dashboard). Messages were a placeholder until the integration above.
- PATCH bodies carry only `dirtyFields`; clearing a nullable field sends `null`
  (`src/lib/patch.ts`).
- Accessibility: labels on every control, `aria-invalid` + `role=alert` errors, skip link,
  keyboard-usable Radix primitives with `DirectionProvider dir="rtl"`, focus rings,
  `aria-live` for async results, table captions, LTR islands for numbers/ids.
- Responsive: sidebar on ≥1024px, sheet menu below; tables scroll and drop columns.
- Tests (vitest + Testing Library + MSW node, 66 tests): fetcher/CSRF, login (verify,
  enroll, wrong code, wrong password, safe next), forced password change, tenants (list,
  URL filter, create normalization + duplicate, PATCH only dirty + null, KYC guard),
  API keys (one-time secret), wallet (four-eyes UI + server error, idempotency key, toman →
  rial, debit sign), providers (config model per kind, endpoint-change secret,
  base_url_not_allowed, check/egress IP, gateway-only), settings, admins/roles, RBAC nav,
  formatting and error mapping.

## Decisions (made without asking, per the brief)

- Versions: Next 16.4.6, React 19.3, TypeScript 5.9 (7.x skipped: typescript-eslint and
  Next type-checking support), ESLint 9 (eslint-config-next's plugins do not declare
  ESLint 10 yet), MSW 2.15 (orval 8 generates MSW 2 handlers), TanStack Table 8 (v9 API
  differs), react-day-picker 9.14 (v10 removed the `react-day-picker/persian` calendar the
  Jalali picker uses), zod 4, orval 8.51.
- shadcn/ui `radix-nova` style with `rtl: true` (logical classes), components vendored in
  `src/components/ui` (only their English sr-only strings were localized); the theme
  variables and shadcn's custom variants live in `src/app/globals.css` /
  `shadcn-variants.css` (no runtime `shadcn` dependency).
- Vazirmatn variable font copied from the `vazirmatn` package into
  `src/app/fonts/` (OFL text alongside) and loaded with `next/font/local`.
- Dates: `Intl` with `fa-IR-u-ca-persian` and `Asia/Tehran` for display; picked days and
  times map to instants with the fixed +03:30 offset (same rule as `jalali.Tehran()`).
  Day ranges send `from` = day start and `to` = next day start (exclusive).
- Money: admins type toman (one decimal allowed = whole rial); the API gets integer rial;
  rial is shown in tooltips/helper text.
- Mock backend: stateful MSW handlers (`src/mocks/`) enforce session, CSRF,
  `x-permission`, `password_change_required`, four-eyes (incl. created-by/reset-by),
  idempotency keys, KYC transitions, endpoint-change secret, base URL allowlist, PATCH
  semantics, cursor pagination. orval's generated faker handlers stay registered after
  them as a fallback for operations added to the spec later.
- Cursor pagination is a «قبلی/بعدی» pager (stack of cursors); list filters live in the
  query string so filtered lists can be shared.
- Price "gross" preview assumes VAT on the net price plus the per-part levy for SMS-like
  channels (not voice); it is display-only.
- No Playwright: it needs a browser download outside the project. The UI was checked in
  the in-app browser (desktop, mobile 375px, light and dark).

## Requests for other owners (spec changes)

For **core** (`backend/api/admin/core.yaml`):

1. Document the CSRF failure: core answers 403 `csrf_failed`, but core.yaml's Forbidden
   response lists only `forbidden` / `password_change_required`. The panel already
   handles `csrf_failed` (refresh token, retry once).
2. Names next to ids, so finance/compliance roles (no `admins.read`) see who did what and
   lists avoid N+1 `getTenant` calls: `createdByName` / `decidedByName` on `Topup` and
   `Adjustment`, `reviewedByName` on `Template` and `Tenant.kycReviewedBy`,
   `createdByName` on `PriceListVersion` / `TaxRate` / `ProviderCostVersion`, and
   `tenantName` on `Line`, `Topup`, `Adjustment`, `Template` (or `?ids=` on
   `listTenants`). Until then the panel shows the short id or calls `getTenant` per row
   (cached).
3. Counts for the dashboard queues (pending KYC, top-ups, adjustments, templates): the
   panel lists up to 200 items and shows `200+`. A `GET /dashboard/summary` (or `total` on
   list responses) would be cheaper — belongs with the sprint 3 dashboard.
4. `listAuditLogs.action`: say whether it is an exact match or a prefix (`tenant.` for
   all tenant actions). The mock treats it as a prefix.
5. Say which channels the per-part levy (`TaxRate.levyPerPart`) applies to (voice?), so
   the panel's gross-price preview matches `billing.Pricer`.
6. Optional: an `inline` variant of `downloadKycDocument` (Content-Disposition) for
   in-browser preview; today the panel downloads the file.

For the **integrator**:

- `messaging.yaml` (messaging branch) and `smpp.yaml` (smpp branch) are not on `main`
  yet, so messages/bulk/inbound/AMBIGUOUS pages and the SMPP bind status page are
  placeholders. When merged, add one orval output per file (as the README suggests):

  ```ts
  messaging: { input: { target: '../backend/api/admin/messaging.yaml' },
    output: { ...same as core, target: './src/api/messaging/endpoints.ts', schemas: './src/api/messaging/model' } },
  smpp: { input: { target: '../backend/api/admin/smpp.yaml' },
    output: { ...same as core, target: './src/api/smpp/endpoints.ts', schemas: './src/api/smpp/model' } },
  ```

  then `pnpm generate` and build the pages behind the existing nav entries
  (`/messages`, `/providers/[id]` bind panel for SMPP).
- `.claude/launch.json` in the worktree root (dev-server preview config) is not committed.

## Not done / follow-ups

- Sprint 3+ pages still open: dashboard traffic/revenue (needs a stats endpoint), a
  moderation queue for `review`-flagged requests (no endpoint yet), sending from the panel
  (no admin send endpoint yet), reports, voice, smart. Messages, requests, inbound,
  AMBIGUOUS, routing, SMPP binds, blacklist/opt-outs, content rules and webhooks are done
  (see "Integration on `main`" above).
- KYC document preview inline (download only), receipt preview opens in a new tab.
- No end-to-end browser tests (Playwright) in CI.
