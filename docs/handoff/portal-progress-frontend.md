# Customer portal — frontend foundation progress (paused)

Status of the frontend foundation agent when the build was paused. Brief:
`docs/handoff/portal-frontend-brief.md` (design/UX) and `docs/handoff/portal-build-brief.md`
(ownership, commit rules). Branch `claude/customer-panel-1b4d0a`.

## Commits

| Hash | What |
|---|---|
| `16f888f` | build: pnpm workspace (`admin`, `portal`, `packages/*`); admin's lockfile moved to the root with its importer renamed `.` → `admin` (admin importer and every resolved package verified identical); root `package.json` approves `esbuild` + `msw` build scripts |
| `6c7331e` | feat(ui): `@tekma/ui` design system (tokens, fonts, helpers, primitives, composed components, tests) |
| `bae6a4e` | feat(portal): app scaffold, proxy, orval client + MSW mocks, fetcher, errors, labels, stateful mock db |
| `fd94d85` | wip(portal): root layout, providers, session hooks, nav model, state banners (no pages yet) |

Checks at pause: `admin/` lint + typecheck + test + build pass after the workspace move.
`packages/ui`: typecheck, lint, 33 tests pass. `portal/`: typecheck, lint, 25 tests pass.
`portal` **`pnpm build` has not been run yet** (no pages exist; the font path below is untested).
No uncommitted files of mine; no dev server running.

## What exists

### Workspace
- Install from the repo root: `pnpm install`. Each app keeps its scripts (`cd portal && pnpm dev`).
- Exact versions copied from admin. `portal` does **not** depend on `radix-ui`, `sonner` or
  `next-themes` directly — it gets them through `@tekma/ui` (ESLint `no-restricted-imports` enforces
  it) so there is one instance of each.

### `packages/ui` (`@tekma/ui`, TypeScript source consumed via `transpilePackages`)
- `src/styles/index.css` (`@tekma/ui/styles.css`): light/dark CSS variables + Tailwind v4
  `@theme inline` (`bg-card`, `text-muted-foreground`, `bg-primary-soft`, pastel tones
  `bg-tone-{indigo,sky,green,orange,violet,rose,amber,slate}-soft text-tone-…`, `shadow-card`,
  `shadow-pop`, `shadow-primary`, `rounded-card`, `animate-fade-up`, `animate-shake`,
  `tabular-nums-fa`, `thin-scrollbar`), Radix data-state variants, reduced motion, `@source` of the
  package. Apps import `tailwindcss`, `tw-animate-css`, then `@tekma/ui/styles.css`.
- `fonts/Vazirmatn-Variable.woff2` (+ OFL). Portal layout loads it with `next/font/local` at
  `../../../packages/ui/fonts/…` (untested in a build — if Next refuses a path outside the app, copy
  the file to `portal/src/app/fonts/` like admin).
- Helpers (`@tekma/ui/format`, `@tekma/ui/jalali`, server-safe, tested): Persian/English digits,
  `formatNumber/CompactNumber/Percent`, `delta`, `formatToman/Rial`, `tomanToRial`, dates in Tehran
  (`formatDate/DateTime/Time/LongDate/DayMonth/IsoDay/Relative/Countdown`), `normalizeMobile`,
  `formatMobile`, `maskMobile`, `formatBytes`, `initials`; Jalali arithmetic (`toJalali`,
  `jalaliToGregorian`, `jalaliToDate` (Tehran midnight instant), `parseJalali`, `formatJalaliYmd`
  (API `YYYY/MM/DD`), `addJalaliDays`, month lengths, weekday). Hooks: `useCountdown`,
  `useMediaQuery`, `useDebouncedValue`.
- Primitives (RTL Radix, restyled): `Button` (variants default/secondary/outline/soft/ghost/
  destructive/destructive-soft/link, `loading`), `Spinner`, `Field` (label/description/error wired to
  the control through context) + `Label` + `FormError`, `Input` (`start`/`end` adornments),
  `Textarea`, `Select*`, `Dialog*` (bottom sheet on mobile), `Sheet*` (`side="start"`), `Popover*`,
  `Tooltip*` + `Hint`, `DropdownMenu*`, `Tabs*`, `Switch`, `Checkbox`, `RadioGroup`/`RadioGroupItem`/
  `RadioCard`, `Badge`, `Avatar` (initials, stable pastel), `Separator`, `Kbd`, `IconTile`,
  `Skeleton`/`SkeletonText`/`SkeletonCard`.
- Composed: `UIProvider` (next-themes, Radix RTL, tooltips, `link` component, `Toaster`),
  `LinkProvider`/`AppLink` (the package never imports Next), `Logo`/`LogoMark` (original SVG),
  `AppShell` (fixed right sidebar, collapse remembered in localStorage, mobile drawer, top bar slots,
  banners slot, skip link, `<main id="main">`), `NavItem` (active indigo pill, `aria-current`,
  tooltip when collapsed), `NavSection`, `AccountSwitcher`, `ThemeToggle`, `WalletPill`,
  `NotificationBell`, `PageHeader`, `Card*`, `KpiCard` + `DeltaChip`, `Banner` (tones, action,
  session-remembered dismiss), `SegmentedControl`, `EmptyState`, `Stepper` + `useWizard` +
  `WizardFooter`, `DataTable` (TanStack, skeleton rows, card mode under `md`, cursor pagination via
  `useCursorPagination`), `StatusBadge`, `Money`/`Num`/`JalaliDate`/`MobileText`/`Code`, `OtpInput`
  (single real input under boxes: paste, autofill, Persian digits), `PasswordField` +
  `passwordStrength`, `CopyField` + `useCopy`, `FileDrop`, `ConfirmDialog`, `AreaChart` (SVG, RTL
  time axis, tooltip, keyboard), `ChartLegend`, `BarList`.

### `portal/` (`@tekma/portal`, `next dev --port 3001`)
- `next.config.ts` (transpilePackages, turbopack root = repo root, mock production build guard),
  `src/lib/api-mode.ts` + `config.ts` (`IS_MOCK`, `IS_DEV`).
- Proxy `src/server/portal-proxy.ts` + route `src/app/portal/v1/[...path]/route.ts` →
  `PORTAL_API_ORIGIN` (dev default `http://127.0.0.1:8587`), tests incl. multipart, CSV, forwarded
  headers.
- orval: `orval.config.ts` → `src/api/generated/<tag>/<tag>.ts` (+ `.msw.ts`), models in
  `src/api/generated/model`. Regenerate: `cd portal && pnpm generate`. The config's transformer
  repairs two spec descriptions broken by an unquoted comma in a YAML flow mapping
  (`SmsSendRequest.sendAt`, `Notification.link`) — **request to the spec owner: quote those
  descriptions**, then the transformer becomes a no-op.
- `src/api/fetcher.ts`: CSRF header on mutations, one refresh-and-retry on `csrf_failed`,
  `ApiError` (code, fieldErrors, retryAfter), `onSessionProblem` (`unauthorized` outside
  pre-session paths, `no_account`). Tested.
- `src/lib/errors.ts` (Persian message per problem code, `applyFieldErrors`, `applyCodeToField`),
  `src/lib/labels.ts` (roles, permissions, statuses with StatusBadge tones, operators, …).
- Mocks: `src/mocks/db.ts` (state + `DEMO` users), `seed.ts` (deterministic Persian data relative to
  now: 30 days of traffic, sample messages with events, inbound with لغو۱۱, ledger, payments,
  invoices, receipts, templates, lines, line request, 140 contacts in 4 groups, API keys, webhook +
  deliveries, API logs, tickets, notifications, activity, KYC docs), `http.ts` (`route()` with
  session/CSRF/active account/permission checks, `publicRoute`, `problem`, `paginate`),
  `handlers/*.ts` one per area + `index.ts` (stateful first, orval faker fallback).
  Complete: auth (all /auth/*), account, dashboard, wallet, notifications. Read-only/minimal (marked
  `TODO(<area> agent)`): kyc (GET only), messaging (lists/details), contacts (list/groups/fields),
  developers (lists), support (list/detail), team (lists), lines (lists).
- Mock credentials: `09121234567` (owner, company, 30 days of traffic, unverified email, also a
  developer seat in a second account, one pending invitation), `09129876543` (fresh signup, level 0),
  `09351112233` (two-step on, level 2 in review, low balance). Password `Tekma1234` for all; SMS code:
  any 5 digits except `00000`; authenticator: any 6 digits except `000000`.
- `src/app`: root `layout.tsx`, `providers.tsx` (UIProvider with next/link, React Query with error
  toasts unless `meta.inlineErrors`, MSW gate, session watcher), `globals.css`, `icon.svg`.
- `src/features/auth/session.ts` (`useMe`, `useCan`, `rememberSession(qc, me, {reset})`,
  `forgetSession`, `safeNext`), `src/features/shell/nav.ts` (`NAV`, `visibleNav`, `activeHref`),
  `src/features/shell/banners.tsx` (`ShellBanners`).

## What is left (from the brief)

1. **Shell wiring** `src/features/shell/portal-shell.tsx`: `AppShell` with `visibleNav(me.permissions)`
   + `activeHref(usePathname())`, `AccountSwitcher` (accounts from `me.accounts`, `switchAccount` →
   `rememberSession(qc, me, { reset: true })`, menu: settings, logout), top bar `WalletPill`
   (`useGetWallet`, only with `wallet.read`), `NotificationBell` (`useListNotifications({limit: 6})`,
   optimistic `markNotificationsRead`, navigate on click), `ThemeToggle` (drawerExtra on mobile),
   `<ShellBanners me={me} />`; a route guard (`(app)/layout.tsx`, client) using `useMe`: loading →
   shell-shaped skeleton, 401 → `/login?next=`, `me.account === null` → `/welcome`; subtle
   `(app)/template.tsx` with `animate-fade-up`.
2. **Auth pages** under `src/app/(auth)/` (centered card on a soft gradient, logo on top, little
   text): login (mobile + password, «ورود با کد یکبارمصرف» switch, remember me), OTP step with
   `OtpInput` + `useCountdown(resendInSeconds)`, TOTP step, signup wizard (mobile → code → name +
   password + individual/company (+ company name) + terms, `Stepper`), forgot password, `/verify-email?token=`,
   `/welcome` (pending `me.invitations` accept/decline, or «عضو هیچ حسابی نیستید» + logout). Mock-mode
   login hint (credentials above). Real-mode dev helper «کد پیامک»: `GET /portal/v1/_dev/outbox?mobile=…`
   returns `{items:[{channel,to,subject?,body,createdAt}]}` newest first; take the first 5-digit run of
   the body; hide it on 404.
3. **Dashboard** `/`: PageHeader («پیشخوان», actions «افزایش موجودی» secondary + «ارسال پیامک»
   primary), KPI row (`KpiCard`: موجودی کیف پول (indigo), پیامک‌های امروز (sky), نرخ تحویل امروز
   (green), هزینه امروز (orange, `goodDirection: 'down'`)), chart card (`SegmentedControl` تعداد/مبلغ
   + period select روزانه/هفتگی/ماهانه over `dashboard.series`, `AreaChart` with `formatIsoDay`),
   operators card (`BarList` from `byOperator`, `operatorLabel`), recent requests (`DataTable`),
   getting-started checklist (KYC → top-up → API key / first send; hidden when done), invitations card
   for pending `me.invitations`, skeletons and empty states. `getDashboard` mock is complete.
4. **Placeholders** for `/send`, `/messages`, `/templates`, `/contacts`, `/lines`, `/wallet`,
   `/wallet/payments/[id]/return`, `/kyc`, `/developers`, `/team`, `/support`, `/notifications`,
   `/settings`: `PageHeader` + `EmptyState` «به‌زودی». Dev-only `/__ui` gallery (folder must be
   `%5F%5Fui` or similar: folders starting with `_` are private in the App Router).
5. Tests still to write: auth flow in mock mode (login → OTP → dashboard), shell nav filtering.
6. Run `cd portal && pnpm lint && pnpm typecheck && pnpm test && pnpm build` and admin's checks;
   look at login/signup/dashboard in light/dark at 1440px and 375px with `pnpm dev`.
7. Optional: a Jalali date picker in `@tekma/ui` (built on `src/lib/jalali.ts`) for /send
   scheduling and /messages filters.

## Conventions for whoever resumes

- Import UI from `@tekma/ui` only (never `radix-ui`/`sonner`/`next-themes` in the portal); `toast`
  and `useTheme` are re-exported there. Inside `packages/ui`: relative imports only, no `next/*`
  (links go through `AppLink`); ESLint enforces both.
- Money from the API is rial: show `<Money rial={…} />` / `formatToman`; input toman →
  `tomanToRial`. Dates: `<JalaliDate value format="date|datetime|relative" />`; API Jalali strings via
  `formatJalaliYmd`. Mobiles: `normalizeMobile` for validation, `<MobileText masked />` in lists.
- Persian text for API errors only via `errorMessage(error)`; field errors via `applyFieldErrors`;
  forms that show errors inline pass `meta: { inlineErrors: true }` to the mutation.
- Labels for enums from `src/lib/labels.ts`; add missing ones there.
- After any Me-returning call: `rememberSession(queryClient, me, { reset: accountChanged })`.
- Mock handlers: one file per area; filter by `account.id` (`scoped`), return 404 for other ids,
  `strip()` the `accountId` before responding; put new seed data in `seed.ts`.
- `pnpm generate` after spec changes; never edit `src/api/generated`.
- Prettier `printWidth: 160`; run `npx prettier --write` on touched files before committing.
- Lint gotcha: React Compiler rules (`react-hooks/static-components`, `set-state-in-effect`) are on.
