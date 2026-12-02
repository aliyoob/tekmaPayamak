# Customer portal frontend — design and working brief

Read `docs/handoff/portal-build-brief.md` first (ownership, commit rules, the contract). This file adds
the frontend rules. The user cares about design above everything else: **modern, beautiful, excellent
UX, very little text.** The product is «تکما پیامک» (Tekma Payamak), an Iranian SMS platform; UI text is
Persian, code is English.

## Visual reference (style only)

Reference screenshot (a payment dashboard): `/Users/alireza/Documents/GitHub/tekmaPayamak/.claude/design/ui-style-reference.webp`
(open it with the Read tool; it is untracked — never commit or copy it). Take the **style**, never the
brand: no foreign logo, name or assets. Our own logo mark is an original SVG (e.g. two overlapping
rounded speech bubbles in an indigo→violet gradient, or a rounded square with a stylized «ت» and a
signal wave) next to the wordmark «تکما پیامک».

What to carry over:
- **RTL layout**: fixed sidebar on the **right** (logo at top, collapse button), nav items = icon +
  short label; the active item is a **solid indigo/blue rounded pill with white text and icon**;
  inactive items are gray icon + dark label with a soft hover. At the bottom of the sidebar an
  **account switcher card**: avatar, account name (truncated), role badge (e.g. «مالک»), chevron that
  opens the account menu (switch account, profile, security, logout).
- **Thin top bar** on white with a hairline bottom border: on the left (RTL end) a **light/dark
  segmented toggle** (sun/moon, the active one a filled indigo square), a **notification bell** (dot
  when unread; popover list), and a **wallet balance pill** (small wallet icon, amount in toman with
  Persian digits, «تومان», chevron → quick top-up). On mobile: hamburger opens the sidebar as a drawer.
- **Canvas** very light gray (`#F6F7F9`-ish); content in **white cards**, large radius (16–20px),
  hairline borders (`#ECEEF2`), very soft shadow, generous padding (24px desktop, 16px mobile).
- **Page header card**: breadcrumb («خانه / …» muted, small), **bold title**, one short muted
  subtitle, primary actions on the **left** (RTL end) as rounded buttons (secondary = light gray
  fill with icon).
- **KPI cards** in a responsive row (4 → 2 → 1): title (muted, small), big number (bold, Persian
  digits, unit small after it), a **pastel rounded-square icon tile** in the corner (each card its own
  soft color: indigo, sky, green, orange — light tint background + saturated icon), a thin divider,
  then a footer row: «دیروز» label + a small rounded **comparison chip** (value or «-»; green up /
  red down) or a text link (e.g. «مشاهده صف …»).
- **Chart card**: title on the right, on the left a **segmented control** (e.g. «تعداد» / «مبلغ», the
  active segment solid indigo) and a **period select** (روزانه / هفتگی / ماهانه). Area or bar chart with
  indigo stroke + soft gradient fill, Persian digits on axes, Jalali dates, tooltip card.
- **Slim banners** for important states, full width above the page header: amber for warnings
  (e.g. «احراز هویت ناقص است — تکمیل احراز»), sky/indigo for info, red for errors; an icon circle at
  the start, one line of text, a **bold link-style action**, optional dismiss (×) remembered per
  session; a colored accent edge on the start side.
- Vazirmatn (self-hosted, copy `admin/src/app/fonts`), **Persian digits everywhere** (numbers, dates,
  money), **Jalali dates**, full **dark mode** (deep navy canvas, slightly lighter cards, hairline
  borders at ~8% white, indigo stays vivid), `prefers-reduced-motion` respected.

## UX rules

- **Few words.** Short labels; icons; tooltips and helper text only where they prevent a mistake.
  No paragraphs on screens. Empty states: one illustration-like icon, one line, one action.
- **Progressive disclosure**: wizards with a stepper for KYC, sending, top-up; one decision per step.
- **Inline validation** (react-hook-form + zod; Persian messages; the server's `errors[].field`
  mapped onto fields); disable submit while pending; never lose input on an error.
- **Skeleton loaders** shaped like the content (no spinners for page loads); optimistic updates
  where safe (mark notifications read, rename, toggles) with rollback on error; toasts (sonner) for
  results; confirm dialogs only for destructive or money actions.
- **Mobile-first responsive**: sidebar → drawer under `lg`; tables become stacked cards on small
  screens; sticky primary action on mobile wizards; no horizontal page scroll at 360px width.
- **Accessible**: keyboard reachable everything, visible focus ring, `aria-current="page"` on the
  active nav item, labelled icon buttons, dialog focus traps (Radix), contrast AA in both themes,
  `lang="fa" dir="rtl"`, numbers/phones/codes in `dir="ltr"` islands where needed.
- Money: API returns **rial**; show **toman** (÷10) with Persian digits and «تومان».
- Errors: map problem `code` → Persian message in one place (like `admin/src/lib/errors.ts`).

## Stack and structure

- Same stack as `admin/`: Next.js 16 App Router, React 19, TypeScript strict, Tailwind v4,
  shadcn/ui-style Radix components (RTL), TanStack Query + Table, react-hook-form + zod, sonner,
  next-themes, lucide-react, orval client + MSW mocks, vitest + Testing Library. Pin exact versions
  (copy admin's versions). Charts: a small dependency is fine (e.g. recharts) or hand-written SVG.
- **pnpm workspace** at the repo root: `pnpm-workspace.yaml` with `admin`, `portal`, `packages/*`.
  Preserve admin's exact resolved versions: move `admin/pnpm-lock.yaml` to the root and rename its
  importer `.` to `admin` before the first root `pnpm install`, so nothing in admin is re-resolved;
  then `admin/` checks (`pnpm lint && pnpm typecheck && pnpm test && pnpm build`) must still pass.
  Moving admin onto `packages/ui` is optional and not required in this build.
- `packages/ui` (`@tekma/ui`): design tokens (CSS variables + Tailwind theme, light/dark), fonts,
  formatting helpers (Persian digits, toman, Jalali date/time, relative time, mobile masking), and
  the components built once and reused everywhere: `AppShell` (sidebar, mobile drawer, top bar
  slots), `NavItem`, `AccountSwitcher`, `ThemeToggle`, `WalletPill`, `NotificationBell`,
  `PageHeader` (breadcrumb/title/subtitle/actions), `Card`, `KpiCard`, `Banner`, `SegmentedControl`,
  `EmptyState`, `Stepper`/`Wizard`, `DataTable` (TanStack, responsive card mode, skeleton rows,
  pagination with cursor), `StatusBadge`, `Money`, `Num`, `JalaliDate`, `OtpInput`, `PasswordField`
  (with strength meter), `CopyField`, `FileDrop`, `Skeleton`s, `ConfirmDialog`, and the Radix
  primitives (Button, Input, Select, Dialog, Sheet, Popover, DropdownMenu, Tooltip, Tabs, Switch,
  Checkbox, RadioGroup, Badge, Avatar, Separator, Textarea, Label, Field). Consumed by `portal/`
  through `transpilePackages`. Storybook is not needed; a `/__ui` dev-only gallery page in the portal
  is welcome.
- `portal/` (`@tekma/portal`, `next dev --port 3001`): `src/app/(auth)` (login, signup, reset,
  OTP), `src/app/(app)` (the shell + pages), `src/features/<area>/…`, `src/api/` (orval output from
  `../backend/api/portal/openapi.yaml`, `baseUrl: '/portal/v1'`, fetcher with CSRF like
  `admin/src/api/fetcher.ts`), `src/mocks/` (MSW: a stateful in-memory db + handlers, one file per
  area: `auth.ts`, `kyc.ts`, `wallet.ts`, `messaging.ts`, `contacts.ts`, `developers.ts`,
  `support.ts`, `team.ts`, `notifications.ts`, `dashboard.ts`, `lines.ts`), and the request-time
  proxy route `src/app/portal/v1/[...path]/route.ts` → `PORTAL_API_ORIGIN` (default
  `http://127.0.0.1:8587`) like `admin/src/server/admin-proxy.ts`. Modes: `pnpm dev` (mock, MSW in
  the browser), `pnpm dev:real` (proxy to the backend). Production builds refuse mock mode unless
  `ALLOW_MOCK_BUILD=1` (copy admin's guard).
- Routes (Persian nav labels in parentheses): `/` dashboard (پیشخوان), `/send` (ارسال پیامک),
  `/messages` (گزارش‌ها; tabs: پیام‌ها، درخواست‌ها، دریافتی), `/templates` (الگوها), `/contacts`
  (دفترچه تلفن), `/lines` (خطوط), `/wallet` (کیف پول; top-up, ledger, invoices, receipts),
  `/kyc` (احراز هویت), `/developers` (توسعه‌دهندگان; API keys, webhooks, logs, docs), `/team` (تیم),
  `/support` (پشتیبانی), `/notifications`, `/settings` (تنظیمات کاربری: profile, security —
  password, 2FA, sessions — notification preferences), `/wallet/payments/[id]/return` (gateway
  return page). Hide nav items the member's role lacks (`Me.permissions`).
- Banners in the shell: KYC incomplete (amber, «تکمیل احراز»), KYC in review (info), KYC rejected
  (red, «مشاهده دلیل»), email unverified («تأیید ایمیل»), low balance («افزایش موجودی»), sandbox-only
  hint on send pages before level 1. Driven by `Me` / dashboard alerts.

## Checks

`cd portal && pnpm lint && pnpm typecheck && pnpm test && pnpm build` and the same in `admin/`.
Write focused tests for formatting helpers, the fetcher, form schemas and key flows. If you can use a
browser tool, run `pnpm dev` on your assigned port and look at your pages in light/dark and at 375px
width; stop the dev server when done.
