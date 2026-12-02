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

حالت آزمایشی به Service Worker مرورگر نیاز دارد؛ اگر در دسترس نباشد (پنجره خصوصی، مرورگر جاسازی‌شده)
پنل به‌جای انتظار بی‌پایان، پیام خطا نشان می‌دهد.

متغیرها در `.env.example`: `NEXT_PUBLIC_API_MODE` (`mock` یا `real`، هنگام build ثابت می‌شود) و
`ADMIN_API_ORIGIN` (مقصد proxy در حالت واقعی). برای بک‌اند session دیگری، مثلاً integrator:
`ADMIN_API_ORIGIN=http://127.0.0.1:8481 pnpm dev:real`. اولین ادمین با
`go run ./cmd/api create-admin -email … -name …` در `backend/` ساخته می‌شود (رمز موقت یک بار چاپ می‌شود).

## کلاینت API

`pnpm generate` با orval از سه قرارداد `../backend/api/admin/{core,messaging,smpp}.yaml` می‌سازد:
توابع fetch، hookهای TanStack Query و handlerهای MSW، هر قرارداد در پوشه خودش
(`src/api/core`، `src/api/messaging`، `src/api/smpp`؛ دستی ویرایش نشود). همه درخواست‌ها از
`src/api/fetcher.ts` می‌گذرند (CSRF، خطای problem+json، نشست).

## بررسی پیش از commit

```sh
pnpm lint && pnpm typecheck && pnpm test && pnpm build
```

## ساختار

- `src/app` — مسیرها: `(auth)` ورود و تغییر رمز، `(app)` صفحه‌های داخل پنل
- `src/features/*` — هر بخش (مشتریان، خطوط، ارائه‌دهنده‌ها و اتصال‌های SMPP، کیف پول، تعرفه‌ها، الگوها،
  پیام‌ها و درخواست‌های ارسال و صف نامشخص، پیام‌های دریافتی، لیست سیاه و انصراف، قواعد محتوا، مسیریابی و
  مدارشکن‌ها، وب‌هوک‌ها، ادمین‌ها، ممیزی، تنظیمات)
- `src/components` — `ui` (shadcn)، `common`، `forms` (تاریخ شمسی، مبلغ تومانی، انتخاب مشتری)، `data-table`، `layout`
- `src/lib` — قالب‌بندی (ارقام فارسی، تومان، شمسی)، پیام‌های خطا، برچسب‌های فارسی (`labels.ts` برای
  core، `labels-messaging.ts` برای messaging و smpp)، PATCH
- `src/mocks` — بک‌اند آزمایشی MSW با داده‌های نمونه (`db.ts`؛ پیام‌ها، وب‌هوک‌ها و bindهای SMPP در
  `messaging-seed.ts`)
