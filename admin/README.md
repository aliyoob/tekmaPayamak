# پنل ادمین تکما پیامک

Next.js (App Router) + TypeScript + Tailwind + shadcn/ui، راست‌به‌چپ و فارسی. مالک: session ادمین
(قواعد در `/CLAUDE.md`، تصمیم‌ها و درخواست‌ها در `/docs/handoff/admin.md`).

## اجرا

```sh
pnpm install
pnpm dev        # حالت آزمایشی (Mock): MSW در مرورگر، بدون بک‌اند، http://localhost:3000
pnpm dev:real   # حالت واقعی: /admin/v1 به ADMIN_API_ORIGIN (پیش‌فرض http://127.0.0.1:8081) فرستاده می‌شود
pnpm build      # build تولید در حالت واقعی (پیش‌فرض build)
pnpm start      # اجرای build؛ ADMIN_API_ORIGIN هنگام اجرا خوانده می‌شود
pnpm build:mock # فقط برای استقرار نمایشی: build در حالت آزمایشی (ALLOW_MOCK_BUILD=1)
```

در حالت آزمایشی، صفحه ورود حساب‌های نمونه را نشان می‌دهد (رمز همه `tekma-dev-pass`؛ ادمین جدید
`new@tekma.dev` رمز موقت `Temp-Pass-2026` دارد و پس از ورود باید آن را عوض کند). تأیید دومرحله‌ای (TOTP)
اختیاری است: حساب‌های نمونه فقط با رمز وارد می‌شوند، جز `finance@tekma.dev` که آن را روشن کرده و کد
می‌خواهد (هر شش رقمی به‌جز `000000`، که «کد نادرست» است). هر ادمین در «حساب من» (منوی نام ادمین در نوار
بالا، مسیر `/account`) آن را روشن یا خاموش می‌کند؛ اگر در تنظیمات «اجبار تأیید دومرحله‌ای برای همه ادمین‌ها»
روشن شود، حساب‌های بدون آن در ورود بعدی مرحله راه‌اندازی (کد QR) را می‌بینند و کسی نمی‌تواند آن را خاموش
کند. داده‌ها با بازخوانی صفحه به حالت اول برمی‌گردند.

حالت آزمایشی به Service Worker مرورگر نیاز دارد؛ اگر در دسترس نباشد (پنجره خصوصی، مرورگر جاسازی‌شده)
پنل به‌جای انتظار بی‌پایان، پیام خطا نشان می‌دهد.

متغیرها در `.env.example`:

- `NEXT_PUBLIC_API_MODE` (`mock` یا `real`) هنگام build ثابت می‌شود. اگر تنظیم نشود، `pnpm dev` و تست‌ها
  آزمایشی و `pnpm build` واقعی هستند؛ build تولید در حالت آزمایشی رد می‌شود مگر با `ALLOW_MOCK_BUILD=1`
  (`pnpm build:mock`)، تا پنل نمایشی با حساب‌های نمونه به اشتباه منتشر نشود.
- `ADMIN_API_ORIGIN` مقصد proxy در حالت واقعی است و **در هر درخواست** خوانده می‌شود
  (`src/app/admin/v1/[...path]/route.ts` و `src/server/admin-proxy.ts`)، نه هنگام build؛ پس یک build در
  هر محیطی با مقدار همان محیط کار می‌کند. در تولید اگر تنظیم نشده باشد پاسخ 503 برمی‌گردد.
- `ADMIN_API_TIMEOUT_MS` (پیش‌فرض ۷۰۰۰۰) مهلت هر درخواست proxy است و از مهلت نوشتن API مدیریت
  (۶۰ ثانیه) بیشتر است، پس پاسخ کند بک‌اند (مثلاً «بررسی اتصال» ارائه‌دهنده تا ۴۵ ثانیه) به پنل می‌رسد.

proxy سرآیندهای `X-Forwarded-For/-Proto/-Host` را می‌فرستد. در بک‌اند نشانی این سرور و TLS proxy جلوی آن
را در `ADMIN_TRUSTED_PROXIES` بگذارید تا محدودیت ورود، نشست‌ها و ممیزی IP واقعی کاربر را ببینند؛ TLS
proxy باید نشانی کاربر را به `X-Forwarded-For` اضافه کند (nginx: `$proxy_add_x_forwarded_for`)، چون
`next start` اگر خودش اولین نقطه باشد مقدار ارسالی کاربر را تغییر نمی‌دهد.

برای بک‌اند session دیگری، مثلاً integrator: `ADMIN_API_ORIGIN=http://127.0.0.1:8481 pnpm dev:real`. اولین ادمین با
`go run ./cmd/api create-admin -email … -name …` در `backend/` ساخته می‌شود (رمز موقت یک بار چاپ می‌شود).

## کلاینت API

`pnpm generate` با orval از قراردادهای `../backend/api/admin/{core,messaging,smpp,support,kyc}.yaml` می‌سازد:
توابع fetch، hookهای TanStack Query و handlerهای MSW، هر قرارداد در پوشه خودش
(`src/api/core`، `src/api/messaging`، `src/api/smpp`، `src/api/support`، `src/api/kyc`؛ دستی ویرایش نشود). همه درخواست‌ها از
`src/api/fetcher.ts` می‌گذرند (CSRF، خطای problem+json، نشست).

## بررسی پیش از commit

```sh
pnpm lint && pnpm typecheck && pnpm test && pnpm build
```

## ساختار

- `src/app` — مسیرها: `(auth)` ورود و تغییر رمز، `(app)` صفحه‌های داخل پنل
- `src/features/*` — هر بخش (حساب من و تأیید دومرحله‌ای، مشتریان، صف و پرونده احراز هویت (`kyc`)، پرداخت‌های آنلاین، خطوط، ارائه‌دهنده‌ها و اتصال‌های SMPP، کیف پول، تعرفه‌ها، الگوها،
  پیام‌ها و درخواست‌های ارسال و صف نامشخص، پیام‌های دریافتی، لیست سیاه و انصراف، قواعد محتوا، مسیریابی و
  مدارشکن‌ها، وب‌هوک‌ها، تیکت‌های مشتریان و درخواست‌های خط، ادمین‌ها، ممیزی، تنظیمات)
- `src/components` — `ui` (shadcn)، `common` (از جمله نمایشگر درون‌صفحه‌ای فایل‌ها: تصویر، PDF و ویدیو بدون دانلود خودکار)، `forms` (تاریخ شمسی، مبلغ تومانی، انتخاب مشتری)، `data-table`، `layout`
- `src/lib` — قالب‌بندی (ارقام فارسی، تومان، شمسی)، پیام‌های خطا، برچسب‌های فارسی (`labels.ts` برای
  core، `labels-messaging.ts` برای messaging و smpp، `labels-support.ts` برای support، `labels-kyc.ts` برای kyc)، PATCH
- `src/mocks` — بک‌اند آزمایشی MSW با داده‌های نمونه (`db.ts`؛ پیام‌ها، وب‌هوک‌ها و bindهای SMPP در
  `messaging-seed.ts`؛ تیکت‌ها و درخواست‌های خط در `support-seed.ts`؛ پرونده‌های احراز هویت و پرداخت‌های آنلاین در
  `kyc-seed.ts`، با تصویر نمونه کارت ملی و سلفی از `sample-image.ts`)
