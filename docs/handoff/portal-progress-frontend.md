# Customer portal — frontend foundation (done)

Work of the frontend foundation agent. Briefs: `docs/handoff/portal-frontend-brief.md` (design/UX),
`docs/handoff/portal-build-brief.md` (ownership, commits). Branch `claude/customer-panel-1b4d0a`.
The page agents (A: kyc, wallet, team, notifications, settings; B: send, messages, templates,
contacts, lines, developers, support) build their routes on top of this.

## Commits

| Hash | What |
|---|---|
| `16f888f` | pnpm workspace (`admin`, `portal`, `packages/*`); admin's lockfile moved to the root, importer renamed `.` → `admin` (every resolved version unchanged); `esbuild`/`msw` build scripts approved |
| `6c7331e` | `@tekma/ui` design system |
| `bae6a4e` | portal scaffold, `/portal/v1` proxy, orval client + MSW, fetcher, errors, labels, stateful mock db |
| `fd94d85` | root layout, providers, session hooks, nav model, state banners |
| `f0caa9f` | `distDir: process.env.PORTAL_DIST_DIR \|\| '.next'` (`.next-*` ignored) for parallel `next dev`/`build` |
| `2bae8a3` | spec repair transformer removed (spec fixed in `9f49051`), client regenerated |
| `66b5537` | Jalali calendar, date, date-time and range pickers in `@tekma/ui` |
| `dbe2c55` | signed-in shell (`PortalShell`) and route guard |
| `1b839e0` | login, signup, forgot password, verify email, welcome (invitations) |
| `3955703` | dashboard |
| `f982343`, `d65edd1` | visual fixes from the browser pass |
| `0fcf4e4` | `/__ui` gallery (development only) |
| `4a27cef` | tests: login/OTP/TOTP/signup flows in mock mode, nav, dashboard |

Checks (last run): `@tekma/ui` typecheck, lint, 38 tests pass; `portal` typecheck, lint and all
75 tests pass (including the page agents' tests at that time). Admin passed lint, typecheck, test
and build after the workspace move. **`portal` `pnpm build` was not run** (the orchestrator builds at the end; other agents
were building in parallel). The font path in `portal/src/app/layout.tsx`
(`../../../packages/ui/fonts/Vazirmatn-Variable.woff2`) is used by `next dev` fine; if `next build`
refuses it, copy the font to `portal/src/app/fonts/` like admin.

## What exists

### Routes (portal)
- `(auth)`: `/login` (mobile + password or one-time SMS code, remember me, authenticator step),
  `/signup` (3-step wizard: mobile → code → name/password/account type/terms), `/forgot-password`,
  `/verify-email?token=`, `/welcome` (pending invitations or «عضو هیچ حسابی نیستید»). Centered
  card on a soft gradient, logo on top, theme toggle in the corner. Mock mode shows the demo users
  (lazy chunk `src/mocks/demo.ts`); real mode under `next dev` shows «کد پیامک» from
  `/portal/v1/_dev/outbox` (hidden when it 404s).
- `(app)/layout.tsx`: route guard on `/auth/me` (401 → `/login?next=`, no account → `/welcome`,
  network error → retry), shell-shaped skeleton, `PortalShell`; `(app)/template.tsx` fades pages in.
- `/` dashboard: PageHeader (افزایش موجودی / ارسال پیامک), KPIs (موجودی، پیامک‌های امروز، نرخ
  تحویل، هزینه — «دیروز» chips), 30-day chart (تعداد/مبلغ, روزانه/هفتگی), delivery by operator,
  recent requests (row → `/messages?requestId=<id>`), getting-started checklist (hidden when done),
  pending invitations. Money cards and actions follow permissions.
- `/__ui`: every `@tekma/ui` component (404 in production).
- Root `not-found.tsx` and `error.tsx`.

### Shell (`src/features/shell`)
`PortalShell` (permission-filtered `NAV`, account switcher with switch + reset of the query cache,
settings/logout menu, `WalletPill` with `wallet.read`, `NotificationBell` with optimistic
mark-read, theme toggle — in the drawer on mobile), `ShellBanners` (KYC rejected/in review/
checking/level 0, low balance, email unverified; max 2), `notificationVisual` (icon + tone per
`NotificationKind`, reuse it on /notifications).

### `@tekma/ui` additions since the pause
`JalaliCalendar` (single/range, Saturday first, month/year dropdowns, RTL keys), `JalaliDatePicker`
(`JalaliDay`; API string `formatJalaliYmd`), `JalaliDateTimePicker` (`Date` instant in Tehran;
`toISOString()` for `sendAt`), `JalaliRangePicker` (presets; API from/to via
`jalaliRangeToInstants`), helpers `formatJalaliDay`, `compareJalali`, `jalaliKey`,
`sameJalaliDay`. `maskMobile` now uses `*` (the Persian zero is a dot). LTR inputs (`dir="ltr"`)
keep adornment padding on the right side; use `className="text-end"` for mobiles.

### Mock credentials
`09121234567` (owner, company, 30 days of traffic, unverified email, developer seat in a second
account, a pending invitation), `09129876543` (fresh, KYC level 0), `09351112233` (two-step on,
level 2 in review, low balance). Password `Tekma1234`; SMS code any 5 digits except `00000`;
authenticator any 6 digits except `000000`.

## Left for others / notes
- `/messages?requestId=<id>` is the link target of dashboard rows: pages B should honour it (or
  tell me another route).
- Run the visual pass again after the page agents land (light/dark, 1440/375); login, signup and
  dashboard were checked in the browser at both sizes and both themes.
- Optional polish: per-route `<title>` for the client auth pages (they use the default title).

## Conventions (unchanged)
- UI only from `@tekma/ui` (no direct `radix-ui`/`sonner`/`next-themes`; `toast`, `useTheme`
  re-exported). Inside `packages/ui`: relative imports, no `next/*` (links via `AppLink`).
- Money `Money`/`formatToman` (API rial), input toman → `tomanToRial`; dates `JalaliDate` / pickers;
  mobiles `normalizeMobile`, `MobileText masked`.
- Errors `errorMessage`, `applyFieldErrors`, `applyCodeToField`; inline-error mutations set
  `meta: { inlineErrors: true }`. Enum labels from `src/lib/labels.ts`.
- After a Me-returning call: `rememberSession(queryClient, me, { reset: accountChanged })`.
- Mock handlers: one file per area, `scoped()` by account, 404 for other accounts' ids, `strip()`.
- Parallel `next dev`: `PORTAL_DIST_DIR=.next-<you> pnpm dev --port <port>`.
- Run prettier only on your own files (`npx prettier --write <paths>`), commit with explicit paths.
- React Compiler lint rules are on (`static-components`, `set-state-in-effect`, `purity`,
  `incompatible-library`: use `useWatch` instead of `watch()`).
