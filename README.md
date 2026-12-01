# تکما پیامک

پلتفرم ارسال پیامک (پنل پیامکی) با بک‌اند Go و پنل ادمین Next.js.

- پلن اجرایی: [docs/execution-plan.md](docs/execution-plan.md)
- تصمیم‌های فنی: [docs/adr/0001-foundation.md](docs/adr/0001-foundation.md)
- قواعد کار (برای تیم و sessionها): [CLAUDE.md](CLAUDE.md)
- گزارش مقایسه رقبا: [reports/](reports/)

## ساختار

```
backend/   Go: cmd/{api,worker,smpp-gateway,smscsim}، internal/<module>، migrations، api/ (OpenAPI)
admin/     پنل ادمین Next.js
docs/      پلن، ADRها، handoffها
```

## اجرای محلی (بدون Docker)

پیش‌نیاز: Go 1.27، PostgreSQL 14+ (Homebrew)، Node 22 و pnpm.

```bash
cd backend
make env        # ساخت .env با کلید رمزنگاری تازه
make db         # ساخت دیتابیس نام‌برده در DATABASE_URL
make migrate
make run-api    # Admin API روی 127.0.0.1:8081 و Public API روی :8080
```

تست‌ها:

```bash
make check
TEST_DATABASE_URL=postgres://localhost:5432/postgres?sslmode=disable make test-integration
```
