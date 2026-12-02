# پنل ادمین تکما پیامک

Next.js (App Router) + TypeScript + Tailwind + shadcn/ui، راست‌به‌چپ و فارسی. مالک: session ادمین
(قواعد در `/CLAUDE.md`، تصمیم‌ها و درخواست‌ها در `/docs/handoff/admin.md`).

## اجرا

```sh
pnpm install
pnpm dev        # حالت آزمایشی (Mock): MSW در مرورگر، بدون بک‌اند، http://localhost:3000
pnpm dev:real   # حالت واقعی: /admin/v1 به ADMIN_API_ORIGIN (پیش‌فرض http://127.0.0.1:8081) فرستاده می‌شود
```

در حالت آزمایشی، صفحه ورود حساب‌های نمونه را نشان می‌دهد (رمز همه `tekma-dev-pass`؛ کد TOTP هر
شش رقمی به‌جز `000000`). داده‌ها با بازخوانی صفحه به حالت اول برمی‌گردند.

متغیرها در `.env.example`: `NEXT_PUBLIC_API_MODE` (`mock` یا `real`، هنگام build ثابت می‌شود) و
`ADMIN_API_ORIGIN` (مقصد proxy در حالت واقعی).

## کلاینت API

`pnpm generate` با orval از `../backend/api/admin/core.yaml` می‌سازد: توابع fetch، hookهای
TanStack Query و handlerهای MSW در `src/api/core` (دستی ویرایش نشود). همه درخواست‌ها از
`src/api/fetcher.ts` می‌گذرند (CSRF، خطای problem+json، نشست).

## بررسی پیش از commit

```sh
pnpm lint && pnpm typecheck && pnpm test && pnpm build
```

## ساختار

- `src/app` — مسیرها: `(auth)` ورود و تغییر رمز، `(app)` صفحه‌های داخل پنل
- `src/features/*` — هر بخش (مشتریان، خطوط، ارائه‌دهنده‌ها، کیف پول، تعرفه‌ها، الگوها، ادمین‌ها، ممیزی، تنظیمات)
- `src/components` — `ui` (shadcn)، `common`، `forms` (تاریخ شمسی، مبلغ تومانی، انتخاب مشتری)، `data-table`، `layout`
- `src/lib` — قالب‌بندی (ارقام فارسی، تومان، شمسی)، پیام‌های خطا، برچسب‌های فارسی، PATCH
- `src/mocks` — بک‌اند آزمایشی MSW با داده‌های نمونه
