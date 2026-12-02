# پلن اجرایی بک‌اند و پنل ادمین تکما پیامک (نسخه ۱)

> تاریخ: ۱۰ آذر ۱۴۰۵ · مبنا: «راهنمای وب‌سرویس ارسال پیامک پیشگام رایان» (API 2.3) و «راهنمای وب‌سرویس ارسال پیامک هوشمند پیشگام رایان» (API 2.8)، به‌علاوه گزارش [مقایسه پنل‌های پیامکی](../reports/مقایسه%20پنلهای%20پیامکی%20و%20نقشه%20ساخت.md).

---

## ۰. خلاصه و تصمیم‌های کلیدی

| موضوع | تصمیم |
|---|---|
| دامنه این پلن | **بک‌اند کامل** (هسته پیام، کیف پول، مسیریابی، اتصال‌ها، API عمومی) + **پنل ادمین** داخلی. پنل مشتری و سایت فروش در این پلن نیستند؛ ولی بک‌اند طوری ساخته می‌شود که پنل مشتری بعداً فقط یک کلاینت دیگر باشد. |
| اولین مسیر ارسال | **وب‌سرویس پیشگام رایان** (`https://smsapi.pishgamrayan.com`) برای پیامک عادی، OTP، صوتی و **ارسال هوشمند (مکان‌محور)**. |
| اتصال مستقیم اپراتور | **کانکتور SMPP** هم‌زمان ساخته می‌شود و پشت feature flag می‌ماند تا قرارداد اپراتور/تجمیع‌کننده بسته شود. هر دو مسیر پشت یک **لایه انتزاع Provider** قرار می‌گیرند و مسیریاب بین آن‌ها انتخاب و failover می‌کند. |
| زبان و معماری | **Go** با معماری **Modular Monolith**: یک کدبیس، چند باینری (`api`، `worker`، `smpp-gateway`). مرز ماژول‌ها از روز اول سفت است تا بعداً بشود هر کدام را جدا کرد. برای تیم کوچک، میکروسرویس از روز اول هزینه بی‌دلیل است. |
| داده و صف | PostgreSQL (منبع حقیقت + دفترکل) · **River روی Postgres برای همه صف‌ها در MVP** (به‌روزرسانی: [ADR 0001](adr/0001-foundation.md)؛ RabbitMQ و Redis گزینه مرحله مقیاس‌اند). |
| پنل ادمین | Next.js + TypeScript + shadcn/ui (RTL) + تقویم جلالی + نقشه برای ارسال هوشمند. |
| زمان تخمینی | حدود **۱۴ تا ۱۶ هفته** تا production با تیم ۷ تا ۹ نفره (جزئیات در بخش ۱۳). |

---

## ۱. دامنه

**در دامنه:**
- مدیریت مشتری (سازمان)، کاربران، کلید API، IP مجاز، سقف‌ها
- کیف پول با دفترکل دوطرفه، تعرفه‌ها، شارژ دستی، گزارش سود و زیان
- خطوط ارسال (سرشماره‌ها) و تخصیص به مشتری
- ارسال پیامک: تکی/گروهی، نظیربه‌نظیر (P2P)، زمان‌بندی‌شده، OTP با الگو
- پیام صوتی: TTS، فایل صوتی، OTP صوتی
- **ارسال هوشمند**: تعریف مخاطب روی نقشه/شهر/استان/فرودگاه، فیلتر سن/جنسیت/دستگاه، ارسال یکباره و دوره‌ای، باشگاه، لیست خاکستری، آمار مالی
- دریافت وضعیت تحویل (DLR) و پیام‌های ورودی (MO)
- مسیریابی بین Providerها با failover
- کانکتور SMPP مستقیم اپراتور
- API عمومی v1 برای مشتریان + webhook امضاشده
- پنل ادمین کامل + لاگ ممیزی

**خارج از دامنه (فاز بعد):** پنل مشتری (پلن جدا: [پنل کاربری مشتریان](customer-panel-plan.md))، سایت و صفحه قیمت، SDKها و افزونه‌ها، درگاه پرداخت آنلاین (فعلاً شارژ دستی با رسید)، سامانه مودیان، ClickHouse، کانال پیام‌رسان‌ها (بله و…).

---

## ۲. نکات کلیدی مستندات پیشگام رایان و اثرشان بر طراحی

| واقعیت در مستندات | پیامد طراحی |
|---|---|
| همه درخواست‌ها باید از **IP ایرانیِ ثبت‌شده و تأییدشده** ارسال شوند؛ تأیید IP و توکن **دستی** است (تماس با ۰۳۱-۳۴۰۴۹). IP خارجی و خصوصی پذیرفته نمی‌شود. | همه تماس‌ها با پیشگام از یک **egress با IP ثابت** خارج می‌شوند (NAT یا نود اختصاصی). برای HA، IP هر دو دیتاسنتر (یا یک IP Range) ثبت شود. محیط توسعه با **Mock Provider** کار می‌کند. ثبت IP و توکن **روز اول** شروع شود، چون مسیر بحرانی است. |
| احراز هویت با هدر `Authorization: <token>` (بدون Bearer). توکن باید مجوز «ارسال پیام» داشته باشد. | توکن‌ها **رمزنگاری‌شده** در جدول `provider_accounts` ذخیره می‌شوند. چند حساب/توکن پشتیبانی می‌شود (مثلاً حساب جدا برای OTP). |
| **هیچ webhook ندارد**. DLR فقط با `GetDelivery` / `GetMultipleSmsDeliveries` و پیام ورودی فقط با `GetMessage` (polling). | دو job دائمی: **DLR Poller** با زمان‌بندی نمایی و **Inbound Poller** برای هر خط. وضعیت‌ها را خودمان به مشتری **push** می‌کنیم (webhook ما). |
| `messageId` برای **کل بسته** برمی‌گردد و وضعیت با جفت `(messageId, recipientNumber)` پرسیده می‌شود. | هر گیرنده در جدول ما رکورد جدا دارد و به `provider_batch_id` + شماره نگاشت می‌شود. |
| حداکثر **۱۰۰ گیرنده** در هر درخواست؛ کد ۲۳: «تعداد گیرندگان × بخش‌های پیام بیشتر از ۱۰۰». | **Chunker** باید شرط `recipients × parts ≤ 100` را رعایت کند، نه فقط ۱۰۰ گیرنده. |
| **کلید idempotency ندارد.** | خطر ارسال تکراری هنگام timeout. سیاست: retry خودکار فقط برای خطاهای قبل از ارسال درخواست و کدهای خطای صریح. timeout بعد از ارسال = وضعیت `AMBIGUOUS` + هشدار؛ برای OTP به جای retry، مسیر جایگزین (صوتی/Provider دیگر). |
| کد موفقیت **در هر متد فرق دارد**: `0` عمومی، `1` ارسال تکی، `2` نظیربه‌نظیر، `32` OTP، `41` OTP صوتی، `50` آپلود صوت. | جدول نگاشت کد **به‌ازای هر متد** در آداپتور؛ هرگز «statusCode == 0 یعنی موفق» را عمومی فرض نکنیم. |
| در OTP صوتی، موفقیت `statusCode` کافی نیست؛ `sendVoiceOtpErrors` و `sendVoiceOtpAuthorizationErrors` هم باید صفر باشند. | آداپتور خطای چندلایه را بررسی و به خطای واحد ما ترجمه می‌کند. |
| تاریخ‌ها **رشته شمسی** با فرمت `YYYY/MM/DD HH:MM:SS` (به وقت تهران). | یک پکیج `jalali` مرکزی: ذخیره UTC در دیتابیس، تبدیل فقط در مرز آداپتور و UI. |
| شماره‌های تکراری و لیست سیاه **قبل از ارسال** حذف می‌شوند (`blackListCount`، `invalidInputs`). | فقط گیرندگانِ پذیرفته‌شده هزینه می‌شوند؛ بقیه **آزادسازی اعتبار**. |
| الگوی OTP باید در **پنل پیشگام** تعریف و توسط پشتیبانی **تأیید** شود؛ ما فقط `otpId` را صدا می‌زنیم. | ماژول Template: الگوی ما ← نگاشت به `otpId` هر Provider (ثبت دستی ادمین، بعد از تأیید پیشگام). |
| کدهای ۶ (لینک غیرمجاز)، ۵ و ۵۷ (کلمه فیلترشده)، ۱۲ و ۵۶ (خارج از بازه مجاز زمانی). | فیلتر محتوا و قانون بازه ارسال را **قبل از ارسال، سمت خودمان** اعمال کنیم؛ کدهای ۱۲ و ۵۶ یعنی «به‌تعویق‌انداختن تا بازه مجاز بعدی»، نه شکست. |
| `SendVoiceWithText`: زمان ارسال **حداقل ۲ دقیقه** بعد. فایل صوتی پیش از استفاده باید تأیید شود (`GetVoiceStatus`). | TTS «فوری» نداریم؛ UI و API این را نشان می‌دهند. job همگام‌سازی وضعیت تأیید فایل صوتی. |
| ارسال هوشمند **دو مرحله‌ای و ناهمگام** است: اول `SmartSmsRequest` (تعریف مخاطب) که برای هر اپراتور جدا ساخته می‌شود، بعد اجرای ارسال. مخاطبان **ناشناس**اند (فقط تعداد و قیمت). | ماشین حالت جدا برای Smart، polling تا آماده‌شدن، **پیش‌فاکتور** از روی `count × parts × price`، و تسویه مالی از `GetSmartSmsFinancialStatistics`. |
| enumها ناهمسان‌اند: جنسیت در Smart (`0` مرد، `1` زن)، در AddContact (`0` همه، `1` مرد، `2` زن)، در TTS (`1` مرد، `2` زن). اپراتور: `1` همراه اول، `2` ایرانسل، `3` رایتل. نوع خط: `1` پیامک، `4` صوتی. | enumهای داخلی خودمان + لایه نگاشت در آداپتور. |
| سقف نرخ (rate limit)، محیط تست و فایل Swagger **مستند نشده‌اند**. | سقف هم‌زمانی و QPS قابل تنظیم برای هر حساب، با مقدار محافظه‌کارانه. سؤال‌های بخش ۱۶ از پیشگام پرسیده شود. |

---

## ۳. معماری کلی

```mermaid
flowchart LR
  subgraph Clients
    ADM[پنل ادمین Next.js]
    CUS[مشتریان API]
  end
  subgraph Core["Go Modular Monolith"]
    API[cmd/api<br/>Admin API + Public API v1]
    WRK[cmd/worker<br/>send lanes, pollers, schedulers]
    GW[cmd/smpp-gateway<br/>SMPP binds]
  end
  PG[(PostgreSQL)]
  RD[(Redis)]
  MQ[[RabbitMQ]]
  EG{{Egress با IP ثابت ایرانی}}
  PR[وب‌سرویس پیشگام رایان<br/>SMS · OTP · Voice · Smart]
  OP[اپراتور / تجمیع‌کننده<br/>SMPP]
  WH[Webhook مشتری]

  ADM --> API
  CUS --> API
  API --> PG
  API --> RD
  API --> MQ
  MQ --> WRK
  MQ --> GW
  WRK --> PG
  WRK --> EG --> PR
  GW --> OP
  OP -- deliver_sm DLR/MO --> GW
  GW --> MQ
  WRK --> WH
```

**پروسه‌ها:**

| باینری | مسئولیت | مقیاس‌پذیری |
|---|---|---|
| `api` | Admin API (session-based)، Public API v1 (API key)، اعتبارسنجی، رزرو اعتبار، ثبت در outbox | stateless، افقی |
| `worker` | مصرف لین‌های ارسال، آداپتور HTTP پیشگام، DLR Poller، Inbound Poller، همگام‌سازی اعتبار/خطوط/صوت/Smart، webhook خروجی، زمان‌بند کمپین | افقی؛ jobها با قفل River تکراری اجرا نمی‌شوند |
| `smpp-gateway` | نگهداری bindهای SMPP، ارسال `submit_sm`، دریافت `deliver_sm` | stateful؛ هر connection روی یک نمونه (leader per bind) |

**الگوی Outbox:** ثبت پیام و رزرو اعتبار و رکورد outbox در **یک تراکنش Postgres**؛ یک relay، outbox را به RabbitMQ منتقل می‌کند. پیام هرگز بین دیتابیس و صف گم نمی‌شود.

**لین‌های صف (جدا از هم):** `otp` (اولویت بالا، TTL کوتاه)، `transactional`، `bulk`، `voice`، `smart`. صف‌ها برای هر route/provider جدا هستند تا کندی یک Provider بقیه را قفل نکند.

---

## ۴. پشته فناوری

| لایه | انتخاب | توضیح |
|---|---|---|
| زبان بک‌اند | Go 1.26+ | |
| HTTP | `chi` + `oapi-codegen` (spec-first) | قرارداد API در OpenAPI 3.0.3 (ADR 0001 بند ۸)، کد سرور و کلاینت تولید می‌شود |
| دیتابیس | PostgreSQL 17/18 + `pgx` + `sqlc` | SQL تایپ‌شده، بدون ORM سنگین |
| مایگریشن | `goose` | |
| صف | RabbitMQ 4 (quorum queues) + `amqp091-go` | |
| Job و زمان‌بندی | `riverqueue/river` روی Postgres | polling، retry و cron بدون سرویس اضافه |
| کش و محدودیت نرخ | Redis 7 (Sentinel) | token bucket با Lua |
| SMPP | `linxGnu/gosmpp` (TX/RX/TRX، windowing، auto-rebind) | |
| شبیه‌ساز SMSC | `smscsim` یا شبیه‌ساز داخلی روی `gosmpp` | برای تست بار و CI |
| تقویم جلالی | پکیج داخلی `platform/jalali` (پورت الگوریتم jalaali-js، بدون وابستگی) | `jalali.Tehran()` پس از پایان آخرین ساعت تابستانی (۱۴۰۱/۰۶/۳۱) همیشه +03:30 است، هرچه tzdata میزبان بگوید؛ tzdata به‌روز دیگر شرط درستی نیست |
| رمزنگاری secretها | AES-256-GCM با کلید از OpenBao/Vault | توکن Provider و رمز SMPP |
| مشاهده‌پذیری | OpenTelemetry + Prometheus + Grafana + Loki (+ Sentry self-hosted اختیاری) | |
| پنل ادمین | Next.js (App Router) + TS + Tailwind + **shadcn/ui RTL** + TanStack Query/Table + react-hook-form + zod + `orval` (کلاینت از OpenAPI) | |
| UI فارسی | فونت Vazirmatn (self-hosted)، `react-multi-date-picker` با تقویم شمسی | |
| نقشه (Smart) | Leaflet + `leaflet-draw` یا Geoman، با تایل نشان/Map.ir یا OSM self-hosted | رسم چندضلعی |
| نمودار | ECharts | |
| استقرار | Docker Compose (dev/staging) → Kubernetes سبک (k3s/RKE2) برای production | |
| زنجیره تأمین | Harbor (Docker mirror)، Athens (GOPROXY)، Nexus (npm) | |

---

## ۵. لایه اتصال (Provider Abstraction)

همه مسیرهای ارسال، پشت یک قرارداد واحد قرار می‌گیرند. هسته پیام هیچ‌وقت مستقیم با پیشگام یا SMPP حرف نمی‌زند.

> **قرارداد نهایی در کد است** (`backend/internal/providers`، خلاصه در ADR 0001 بند ۵). طرح زیر فقط نمای کلی است.

```go
package providers

type Adapter interface{ Kind() Kind } // هر آداپتور؛ بقیه interfaceها اختیاری‌اند

type SMSProvider interface {
    Adapter
    Capabilities() Capabilities // MaxRecipientsPerCall، MaxTotalParts (پیشگام: مجموع partها ≤ ۱۰۰)، ...
    Submit(ctx context.Context, req SubmitRequest) (SubmitResult, error) // یک RecipientResult.Outcome برای هر گیرنده
}
type DLRPuller interface{ PullDLR(ctx context.Context, q []DLRQuery) ([]StatusUpdate, error) }
type InboundPuller interface {
    // غیرمخرب و تکرارپذیر روی [from, to)؛ Truncated یعنی سقف صفحه پر شد و بازه باید نصف شود.
    PullInbound(ctx context.Context, line string, from, to time.Time) (InboundPage, error)
}
type AccountInspector interface{ /* موجودی و خطوط */ }
type HealthChecker interface{ /* فقط با پیکربندی ذخیره‌شده */ }
type VoiceProvider interface{ /* TTS، فایل صوتی، OTP صوتی؛ گیرنده می‌تواند شماره ثابت باشد */ }
type Closer interface{ Close(ctx context.Context) error } // bindهای SMPP و منابع ماندگار

// Registry.Register(kind, placement, factory): SMPP فقط در smpp-gateway (PlacementGateway).
// Manager (یکی در هر پروسه): Get(account) با cache به‌ازای حساب و بازسازی با تغییر Version.

// خطای واحد: Class = در طول زمان چه کنیم، Scope = چه چیزی خراب است.
type Error struct {
    Class   ErrorClass // permanent | transient | account_blocked | outside_window | rate_limited | ambiguous
    Scope   ErrorScope // request | recipient | sender_line | template | capability | account
    Status  Status     // وضعیت نهایی پیام‌ها برای خطای دائمی (مثلاً REJECTED_CONTENT)
    Code    string     // مثلاً "pishgam.66"
    Message string
    Retry   time.Duration
}
```

### ۵.۱ آداپتور وب‌سرویس پیشگام رایان (اولویت اول)

**نگاشت متدها:**

| قابلیت ما | Endpoint پیشگام | کد موفقیت | نکته پیاده‌سازی |
|---|---|---|---|
| ارسال یک متن به چند گیرنده | `POST /Messages/Send` | `1` | `messageBodies` یک عضو؛ chunk بر اساس `recipients×parts ≤ 100` |
| ارسال نظیربه‌نظیر | `POST /Messages/Send` | `2` | `messageBodies` و `recipientNumbers` هم‌طول (کد ۴ = ناهمخوانی) |
| OTP الگویی | `POST /Messages/SendOtp` | `32` | `otpId` + `parameters` |
| OTP الگویی با پارامتر متفاوت برای هر گیرنده | `POST /Messages/SendP2POtpSms` | `32` | `recipients[{recipientNumber, parameters}]` |
| وضعیت تحویل | `POST /Messages/GetMultipleSmsDeliveries` (ترجیحی)، `GetDelivery` | `0` | دسته‌های ۱۰۰تایی از `(messageId, recipientNumber)` |
| پیام ورودی | `POST /Messages/GetMessage` | `0` | بازه شمسی + خط + **`markAsRead=false`** (خواندن غیرمخرب)؛ حداکثر ۱۰۰ پیام در هر پاسخ ← `Truncated` |
| اعتبار حساب | `GET /Messages/GetCredit` | `0` | مبلغ به **ریال** |
| خطوط | `GET /Messages/PrivateNumberList` | `0` | `type`: ۱ پیامک، ۴ صوتی |
| خلاصه حساب (health check) | `GET /Messages/GetIpCreditPrivateNumberPhonebook` | `0` | IP، اعتبار و خطوط در یک تماس |
| بررسی IP خروجی | `GET /Messages/GetIp` | — | در صفحه «سلامت Provider» نمایش داده شود |
| TTS | `POST /Messages/SendVoiceWithText` | `1` | `sendDateTime` حداقل ۲ دقیقه بعد؛ `maxTryCount` و `minuteBetweenTries` |
| ارسال فایل صوتی | `POST /Messages/SendVoice` | `1` | `voiceId` تأییدشده |
| OTP صوتی | `POST /Messages/SendVoiceOtp` | `41` | بررسی `sendVoiceOtpErrors` و `sendVoiceOtpAuthorizationErrors`؛ کد ۴ تا ۸ رقمی |
| آپلود صوت | `POST /Messages/UploadVoiceMessage` | `50` | Base64 |
| وضعیت تأیید صوت | `POST /Messages/GetVoiceStatus` | `0` | `voiceStatus`: ۰ در انتظار، ۱ تأیید، ۲ رد، ۳ در انتظار تأیید تلفنی |
| گروه صدا | `CreateVoiceMessageGroup`، `GetVoiceMessageGroups` | `0` | |
| دفترچه تلفن پیشگام | `PhonebookList`، `AddContact` | `0` | **استفاده نمی‌کنیم**؛ مخاطبان در دیتابیس خودمان‌اند |

**طبقه‌بندی کدهای وضعیت پیشگام (برای تصمیم retry و failover):**

| کلاس | کدها | رفتار |
|---|---|---|
| موفق | ۰، ۱، ۲، ۳۲، ۴۱، ۵۰ (بسته به متد) | ثبت `provider_batch_id`، حرکت به `SUBMITTED` |
| خطای دائمی درخواست | ۴، ۵، ۶، ۷، ۲۲، ۲۴، ۲۶، ۲۹، ۳۰، ۳۱، ۳۷، ۴۲، ۴۳، ۴۴، ۴۷، ۴۸، ۴۹، ۵۱، ۵۲، ۵۳، ۵۵، ۵۷، ۶۱، ۶۵ | بدون retry؛ پیام `FAILED` + آزادسازی اعتبار. کد ۲۳ و ۲۶ یعنی باگ chunker ما (هشدار به تیم) |
| خارج از بازه زمانی | ۱۲، ۵۶ | `DEFERRED` تا ابتدای بازه مجاز بعدی |
| حساب یا پیکربندی مسدود | ۸ تا ۱۱، ۱۳ تا ۱۹، ۳۳، ۳۴، ۳۵، ۳۹، ۴۰، ۶۲، ۶۶ | **circuit breaker** روی آن حساب/خط + هشدار فوری به ادمین + failover به route بعدی. کد ۶۶ = اعتبار پیشگام تمام شده |
| موقت | ۲۰، ۲۱، ۲۵، ۲۷، ۳۶، ۳۸، ۴۵، ۴۶ | retry با backoff نمایی (حداکثر ۳ بار برای bulk؛ برای OTP مستقیم failover) |
| مبهم | timeout شبکه **بعد از** ارسال درخواست | `AMBIGUOUS`؛ بدون retry خودکار؛ صف بررسی در پنل ادمین |

**دامنه خطا (`providers.ErrorScope`)** تعیین می‌کند circuit چه چیزی باز شود و failover مجاز است یا نه: ۱۷ تا ۱۹ ← `sender_line` (فقط آن خط)؛ ۴۰ و ۶۲ ← `capability`؛ ۳۱، و ۲۹ وقتی چک پارامتر خودمان گذشته بود ← `template`؛ ۸ تا ۱۱، ۱۳ تا ۱۶، ۳۳ تا ۳۵، ۳۹ و ۶۶ ← `account`. خطای دائمی با scope درخواست یا گیرنده مستقل از route است و failover نمی‌شود. وضعیت نهایی خطاهای دائمی (`Error.Status`): ۵، ۶ و ۵۷ ← `REJECTED_CONTENT`؛ ۲۲ ← `REJECTED_BLACKLIST`؛ بقیه `FAILED` (و حساب مسدود `FAILED_PROVIDER`). نتیجه هر گیرنده با `RecipientResult.Outcome` گزارش می‌شود و حذف بی‌صدای پیشگام (`blackListCount`) در `SubmitResult.ProviderDropped` می‌آید.

**وضعیت تحویل پیشگام ← وضعیت واحد ما:**

| `deliveryStatus` | معنا | وضعیت ما | نهایی؟ |
|---|---|---|---|
| ۰ | نامشخص | `SUBMITTED` | خیر |
| ۳۵ | در صف ارسال | `QUEUED_AT_PROVIDER` | خیر |
| ۳ | ارسال‌شده به اپراتور | `SENT_TO_OPERATOR` | خیر |
| ۱ | رسیده به گوشی | `DELIVERED` | بله |
| ۲ | نرسیده به گوشی | `UNDELIVERED` | بله |
| ۱۴ | لیست سیاه | `REJECTED_BLACKLIST` | بله |
| ۱۵ | متن فیلترشده | `REJECTED_CONTENT` | بله |
| ۱۸ | کمبود اعتبار (پیشگام) | `FAILED_PROVIDER` | بله |
| ۲۶ | فرستنده نامعتبر | `REJECTED_SENDER` | بله |
| ۳۴ | شناسه یافت نشد | `StatusUpdate.NotFound` ← `UNKNOWN` (تصمیم ماژول dlr) | پس از ۳ تلاش |

**DLR Poller:** برای هر گیرنده غیرنهایی، پرسش در زمان‌های تقریبی ۱۵ ثانیه، ۱، ۳، ۱۰ و ۳۰ دقیقه، ۲، ۶، ۲۴ و ۴۸ ساعت بعد از ارسال؛ بعد از ۷۲ ساعت `EXPIRED`. درخواست‌ها در دسته‌های ۱۰۰تایی `GetMultipleSmsDeliveries`. OTPها با فاصله کوتاه‌تر پرسیده می‌شوند.

**Inbound Poller:** برای هر خط پیامکی فعال با `Inbound` (`lines.Directory.ListInbound`)، هر ۱۵ ثانیه با پنجره هم‌پوشان (`از آخرین زمان دیده‌شده منهای ۲ دقیقه` تا اکنون) و **`markAsRead=false`**، تا پیامی پیش از ذخیره در دیتابیس ما «خوانده‌شده» علامت نخورد. حذف تکراری با `ProviderRef` قطعی (hash روی خط، فرستنده، متن، زمان). اگر صفحه پر برگشت (`InboundPage.Truncated`)، بازه نصف و هر نیمه جدا پرسیده می‌شود. پیام «لغو۱۱» و کلیدواژه‌ها به ماژول Opt-out می‌رود.

**Jobهای همگام‌سازی:** اعتبار پیشگام هر ۵ دقیقه (هشدار زیر آستانه)، خطوط روزانه، وضعیت تأیید فایل‌های صوتی هر ۱۰ دقیقه، و آشتی هزینه روزانه (هزینه برآوردی ما در برابر کاهش واقعی اعتبار پیشگام).

### ۵.۲ آداپتور ارسال هوشمند پیشگام رایان

**گردش کار:**

```mermaid
sequenceDiagram
  participant A as پنل ادمین
  participant B as بک‌اند
  participant P as Smart API پیشگام
  A->>B: رسم چندضلعی / انتخاب شهر، استان یا فرودگاه + فیلترها
  B->>P: CheckPolygonCells (اعتبار منطقه برای هر اپراتور)
  B->>P: Create*SmartSmsRequest
  P-->>B: smartSmsRequestId + نتیجه هر اپراتور
  loop تا آماده‌شدن
    B->>P: RefreshSmartSmsRequest / GetSmartSmsRequestById
  end
  B-->>A: تعداد مخاطب و قیمت هر اپراتور ← پیش‌فاکتور
  A->>B: تأیید و ارسال (متن، خط، زمان)
  B->>B: رزرو اعتبار
  B->>P: SendSimpleSmartSms (برای هر اپراتور)
  P-->>B: scheduledMessageId
  loop آمار
    B->>P: GetSmartOutboxMessageAggregatedStatistics / GetSmartSmsFinancialStatistics
  end
  B->>B: تسویه: کسر purePrice، آزادسازی refundedPrice
```

**نگاشت قابلیت‌ها:**

| گروه | Endpointها | استفاده در محصول |
|---|---|---|
| داده پایه | `GetProvinces`، `GetCities?ProvinceId`، `GetAirports`، `GetDeviceBrands`، `GetDeviceTypes` | همگام‌سازی روزانه در جداول lookup؛ dropdownهای پنل |
| اعتبارسنجی منطقه | `CheckPolygonCells` | قبل از ساخت درخواست؛ نمایش «منطقه برای همراه اول معتبر، برای ایرانسل نامعتبر» |
| تعریف مخاطب یکباره | `CreateSimpleSmartSmsRequest` | چندضلعی + بازه زمانی (حداکثر ۱۱ ساعت) + سن (۱۸ به بالا) + جنسیت + نوع و برند دستگاه + استان سکونت + وضعیت سکونت + حداکثر ۳ پیش‌شماره ۴ تا ۸ رقمی با ۹۸ |
| خوشامدگویی | `CreateWelcomeSmartSmsRequest`، `...WithCellList`، `CreateWelcomeCitySmartSmsRequest`، `CreateWelcomeProvinceSmartSmsRequest`، `CreateWelcomeAirportSmartSmsRequest` | نیازمند `campaignId` (لیست خاکستری) و `grayListExpireDate` |
| باشگاه | `CreateClubSmartSmsRequest` (`ExistInClub` یا `NotExistInClub`)، `CreateSmartSmsClub`، `AddNumbersToSmartSmsClub` (حداکثر ۱۰۰ شماره در هر تماس)، `DeleteSmartSmsClub`، `GetCurrentOrganizationSmartSmsClubs` | ارسال فقط به اعضا یا به همه جز اعضا |
| لیست خاکستری | `CreateSmartSmsCampaign`، `DeleteSmartSmsCampaign`، `GetCurrentOrganizationSmartSmsCampaigns`، `GetSmartSmsCampaignCreateStatus` | جلوگیری از پیام تکراری به کسی که دوباره وارد منطقه می‌شود |
| دوره‌ای | `CreatePeriodicSmartSmsRequest`، `SendPercentagePeriodicSmartSms`، `SendCountPeriodicSmartSms`، `UpdatePercentagePeriodicSmartSms`، `UpdateCountPeriodicSmartSms`، `UpdatePeriodicSmartSmsRequestActivation` | کمپین قطره‌ای: دوره ۱۰ دقیقه تا ۱۱ ساعت، ساعت شروع و پایان روزانه، سقف کل و سقف روزانه، `continueSendIfAnyOperatorHaveError` |
| وضعیت و جزئیات | `RefreshSmartSmsRequest`، `GetSmartSmsRequestById`، `GetCurrentOrganizationSmartSmsRequests`، `DeleteSmartSmsRequest` | |
| اجرا | `SendSimpleSmartSms` (`recipients: [{id, fromIndex, count}]`) | امکان ارسال به بخشی از مخاطبان (مثلاً ۵۰۰ نفر اول) برای A/B test |
| آمار | `GetPeriodicSmartSmsStatistics`، `GetSmartSmsRequestDailyStatistics`، `GetSmartOutboxMessageAggregatedStatistics` | داشبورد کمپین به تفکیک اپراتور |
| مالی | `GetSmartSmsFinancialStatistics` (`totalPrice`، `refundedPrice`، `purePrice`) | تسویه نهایی کیف پول مشتری |
| خطوط Smart | `GetSmartSmsPrivateNumbersByOperator` | جزئیاتش در مستند نیامده؛ از پیشگام Swagger گرفته شود |

**وضعیت درخواست هوشمند:** ۰ تکمیل‌شده، ۱ در انتظار، ۲ ناموفق، ۳ غیرمجاز، ۴ منقضی، ۵ در حال اجرا، ۶ متوقف، ۷ بخشی تکمیل، ۸ تمام‌شده.
**وضعیت تحویل گیرندگان Smart:** ۱ رسیده، ۲ نرسیده، ۳ ارسال‌شده به مخابرات، ۴ نرسیده به مخابرات، ۵ لیست سیاه، ۶ خط نامعتبر.

**مدل مالی Smart:** چون گیرندگان ناشناس‌اند، پیش‌فاکتور = `Σ(count_اپراتور × parts × persianPrice|englishPrice) × ضریب حاشیه ما`. هنگام ارسال همین مبلغ **رزرو** می‌شود. بعد از پایان، از روی `purePrice` کسر نهایی و از روی `refundedPrice` آزادسازی انجام می‌شود.

### ۵.۳ کانکتور SMPP مستقیم اپراتور

کانکتور به‌صورت پروسه جدا (`smpp-gateway`) پیاده می‌شود و از دید هسته، فقط یک Provider دیگر با `PushDLR=true` است.

**قابلیت‌ها:**

| قابلیت | جزئیات |
|---|---|
| مدیریت bind | TRX یا جفت TX+RX؛ چند bind برای هر حساب؛ `enquire_link` دوره‌ای؛ rebind خودکار با backoff و jitter؛ leader election برای هر bind تا دو نمونه هم‌زمان bind نکنند |
| کنترل نرخ | سقف TPS برای هر bind و هر حساب (token bucket)؛ window ناهمگام (مثلاً ۱۰ تا ۵۰ PDU در پرواز)؛ واکنش به `ESME_RTHROTTLED (0x58)` و `ESME_RMSGQFUL (0x14)` با کاهش نرخ |
| کدگذاری | GSM-7 (`data_coding=0`) برای لاتین، UCS-2 (`data_coding=8`) برای فارسی؛ تشخیص خودکار |
| پیام بلند | concatenation با UDH (ref 8 یا 16 بیتی) یا SAR TLV یا `message_payload`، قابل تنظیم برای هر اپراتور |
| آدرس‌دهی | `source_addr_ton/npi` و `dest_addr_ton/npi` قابل تنظیم؛ نرمال‌سازی شماره به `98…` |
| DLR | `registered_delivery=1`؛ تجزیه `receipted_message_id` و `message_state` TLV یا متن `id:… stat:DELIVRD err:…`؛ نگاشت `DELIVRD/UNDELIV/EXPIRED/REJECTD/UNKNOWN` به وضعیت واحد |
| نگاشت شناسه | `submit_sm_resp.message_id` ← شناسه پیام ما؛ در Redis (مسیر داغ) و Postgres (ماندگار) |
| پیام ورودی (MO) | `deliver_sm` بدون DLR ← ماژول Inbound |
| زمان‌بندی و اعتبار | `schedule_delivery_time` و `validity_period` (برای OTP کوتاه، مثلاً ۵ دقیقه) |
| امنیت شبکه | IP خروجی ثابت (اپراتورها allowlist می‌کنند)؛ اتصال از VPN یا خط اختصاصی در صورت الزام اپراتور |
| مشاهده‌پذیری | وضعیت هر bind، TPS لحظه‌ای، window پر، تأخیر `submit_sm_resp`، نرخ DLR، آخرین خطا (Prometheus + صفحه ادمین) |
| تست | شبیه‌ساز SMSC در CI با تزریق تأخیر، throttle، گم‌شدن DLR و DLR خارج از ترتیب؛ هدف: ۵۰۰ TPS پایدار روی شبیه‌ساز |

**پیکربندی هر اتصال (در پنل ادمین):** host، port، `system_id`، password (رمزنگاری‌شده)، `system_type`، نوع bind، تعداد bind، TPS، اندازه window، فاصله `enquire_link`، TON/NPI، روش concatenation، IP خروجی، اپراتورهای تحت پوشش، فعال/غیرفعال.

> ارسال هوشمند مکان‌محور از راه SMPP ممکن نیست؛ برای Smart مستقیم با اپراتور، قرارداد و API جدا لازم است. تا آن زمان Smart فقط از پیشگام می‌آید.

### ۵.۴ مسیریابی و failover

- **قانون مسیریابی** (اولویت‌دار، قابل ویرایش در پنل): شرط روی مشتری، کلاس ترافیک (`otp`، `transactional`، `bulk`، `voice`، `smart`)، اپراتور مقصد (از روی پیش‌شماره؛ با هشدار ترابرد شماره)، خط ارسال ← فهرست مرتب routeها با وزن.
- **failover خودکار:** وقتی circuit breaker یک route باز است (خطای حساب، کد ۶۶، قطعی، نرخ خطای بالا) پیام به route بعدی می‌رود؛ برای OTP زنجیره پیش‌فرض: پیشگام پیامکی ← SMPP ← OTP صوتی.
- **قید خط:** بعضی خطوط فقط روی یک Provider معتبرند؛ مسیریاب فقط routeهایی را انتخاب می‌کند که خط درخواستی را دارند.
- **سلامت route:** نرخ موفقیت submit، نرخ DLR تحویل‌شده در ۱۵ دقیقه اخیر و تأخیر p95، روی داشبورد و در منطق انتخاب.

---

## ۶. ماژول‌های بک‌اند

| ماژول | مسئولیت‌ها |
|---|---|
| `iam` | کاربران ادمین، نقش‌ها و مجوزها (RBAC)، ورود با 2FA (TOTP)، session، قفل پس از تلاش ناموفق |
| `audit` | لاگ ممیزی تغییرناپذیر برای هر عمل ادمین (چه کسی، چه چیزی، قبل و بعد، IP) |
| `tenant` | سازمان مشتری، کاربران مشتری، وضعیت KYC، سقف‌ها (روزانه، TPS)، IP مجاز، کلید API با scope |
| `billing` | دفترکل دوطرفه، کیف پول، رزرو/کسر/آزادسازی، شارژ دستی با رسید، تعرفه‌ها، VAT و عوارض، گزارش سود و زیان |
| `lines` | موجودی سرشماره‌ها، نوع (پیامک/صوتی)، کلاس (تبلیغاتی/خدماتی/OTP)، Provider مالک، تخصیص به مشتری، همگام‌سازی از Provider |
| `templates` | الگوهای OTP و متنی، گردش تأیید، نگاشت به `otpId` هر Provider |
| `messaging` | پذیرش درخواست، نرمال‌سازی شماره، شمارش part، لیست سیاه و opt-out، فیلتر محتوا، بازه ارسال مجاز، زمان‌بندی، chunking، ماشین حالت پیام |
| `routing` | قوانین مسیریابی، circuit breaker، failover، سلامت route |
| `providers/pishgamrayan` | آداپتور وب‌سرویس + Smart، نگاشت کدها، تبدیل جلالی |
| `providers/smpp` | کلاینت gateway، پیکربندی اتصال‌ها |
| `providers/fake` | Provider جعلی با سناریوهای قابل تنظیم برای توسعه و تست (یک نمونه به‌ازای هر حساب) |
| `dlr` | DLR Poller، مصرف DLR از SMPP، به‌روزرسانی وضعیت، اثر مالی |
| `inbound` | Inbound Poller، مصرف MO از SMPP، صندوق ورودی، کلیدواژه و «لغو۱۱» |
| `voice` | TTS، فایل صوتی، OTP صوتی، گروه صدا، همگام‌سازی تأیید فایل |
| `smart` | lookupها، سازنده مخاطب، پیش‌فاکتور، ارسال یکباره و دوره‌ای، باشگاه، لیست خاکستری، آمار، تسویه مالی |
| `webhooks` | ارسال رویدادها به مشتری با امضای HMAC (مشخصه Standard Webhooks)، retry تا ۷۲ ساعت، replay از پنل |
| `publicapi` | API عمومی v1، idempotency، rate limit |
| `reports` | گزارش تحویل، مالی و خطا (Postgres با جداول خلاصه؛ ClickHouse بعداً) |
| `notify` | هشدار به ادمین (پیامک، ایمیل، بله/تلگرام) برای کمبود اعتبار Provider، قطعی و افت نرخ تحویل |

---

## ۷. مدل داده (جداول اصلی)

| جدول | ستون‌های کلیدی |
|---|---|
| `admin_users`, `roles`, `role_permissions`, `admin_sessions` | ایمیل/موبایل، hash رمز (argon2id)، secret TOTP رمزشده، نقش |
| `audit_logs` | actor، action، entity، before/after (JSONB)، ip، created_at |
| `tenants` | نام، نوع (حقیقی/حقوقی)، کد ملی/شناسه ملی، وضعیت KYC، وضعیت، کلاس تعرفه، سقف روزانه |
| `tenant_users` | برای پنل مشتری آینده |
| `api_keys` | tenant، پیشوند، hash، scopeها، IPهای مجاز، آخرین استفاده، منقضی |
| `provider_accounts` | نوع (`pishgamrayan_ws`، `pishgamrayan_smart`، `smpp`، `fake`)، base_url، توکن رمزشده، تنظیمات JSONB (تایپ‌شده به‌ازای نوع در `core.yaml`)، QPS، هم‌زمانی، وضعیت circuit (نوشتن: routing با `RecordCircuit`؛ خواندن: core)، زمان تغییر پیکربندی برای `Account.Version` |
| `smpp_connections` | provider_account، host، port، system_id، رمز رمزشده، bind_type، binds، tps، window، TON/NPI، concat_mode |
| `sender_lines` | شماره (**UNIQUE**)، نوع (sms/voice)، کلاس، provider_account، tenant (اختیاری)، وضعیت، `inbound` (boolean)، اپراتورهای پشتیبانی |
| `templates` | tenant، نوع (otp/text)، متن با `{0}`، وضعیت تأیید، دلیل رد |
| `template_provider_refs` | template، provider_account، `external_id` (مثلاً `otpId` پیشگام) |
| `message_requests` | tenant، کانال، کلاس ترافیک، خط، متن یا template، زمان ارسال، منبع (api/panel)، idempotency_key، مبلغ رزرو، وضعیت |
| `messages` (پارتیشن ماهانه) | request، گیرنده، اپراتور، encoding، parts، route، `provider_batch_id`، `provider_msg_id`، وضعیت، کد خطا، هزینه ما و قیمت مشتری، زمان‌ها |
| `message_events` (پارتیشن ماهانه) | message، از وضعیت، به وضعیت، کد خام Provider، زمان (برای timeline) |
| `dlr_poll_queue` | message، تعداد تلاش، زمان تلاش بعدی |
| `inbound_messages` | خط، فرستنده، متن، زمان دریافت، tenant، hash یکتا |
| `blacklist_global`, `optouts` | شماره، منبع (لغو۱۱، دستی، اپراتور)، tenant (برای opt-out مشتری) |
| `content_rules` | الگو/کلمه، اقدام (block/review)، دامنه |
| `routing_rules`, `routes` | شرط‌ها (JSONB)، اولویت، فهرست provider_accountها با وزن |
| `ledger_accounts`, `ledger_transactions`, `ledger_entries` | دفترکل دوطرفه؛ مجموع هر تراکنش صفر؛ مبالغ int64 به **ریال** |
| `holds` | رزروهای باز (request، مبلغ، وضعیت: open/captured/released) |
| `price_lists`, `price_items` | کانال، اپراتور، encoding، کلاس خط، قیمت هر part، تاریخ اعتبار، override مشتری |
| `provider_costs` | قیمت خرید هر part از هر Provider (برای حاشیه سود) |
| `topups` | مبلغ، روش، تصویر رسید، تأییدکننده، وضعیت |
| `voice_files`, `voice_groups` | provider_ref، وضعیت تأیید، فایل در object storage |
| `smart_requests` | tenant، نوع (simple/welcome/club/city/province/airport/periodic)، فیلترها (JSONB)، چندضلعی‌ها (GeoJSON)، `external_id`، وضعیت، نتایج هر اپراتور |
| `smart_request_segments` | smart_request، اپراتور، `recipient_id`، count، persianPrice، englishPrice |
| `smart_sends` | smart_request، اپراتور، متن، خط، `scheduledMessageId`، مبلغ رزرو، آمار، totalPrice، refundedPrice، purePrice |
| `smart_campaigns`, `smart_clubs`, `smart_club_numbers` | لیست خاکستری و باشگاه، `external_id` |
| `smart_lookups` | استان، شهر، فرودگاه، برند و نوع دستگاه |
| `webhook_endpoints`, `webhook_deliveries` | URL، secret، رویدادها، تلاش‌ها، پاسخ |
| `outbox` | رویدادهای در انتظار انتشار به RabbitMQ |
| `provider_balance_snapshots` | اعتبار هر حساب Provider در طول زمان |

---

## ۸. چرخه عمر پیام و اثر مالی

```
مسیر اصلی:
ACCEPTED → (DEFERRED) → QUEUED → SUBMITTING → SUBMITTED → QUEUED_AT_PROVIDER → SENT_TO_OPERATOR → DELIVERED

پیش از ارسال:   ACCEPTED/DEFERRED/QUEUED → CANCELED (لغو کاربر) یا FAILED (رد خودمان: route نیست، اعتبارسنجی)
                QUEUED → DEFERRED (خارج از بازه مجاز)
نتیجه ارسال:    SUBMITTING → SUBMITTED | QUEUED (retry یا failover) | DEFERRED (کد ۱۲/۵۶) | AMBIGUOUS
                           | FAILED | REJECTED_BLACKLIST/CONTENT/SENDER | FAILED_PROVIDER
گزارش Provider: SUBMITTED/QUEUED_AT_PROVIDER/SENT_TO_OPERATOR → DELIVERED | UNDELIVERED | EXPIRED | UNKNOWN
                و REJECTED_* / FAILED_PROVIDER (گزارش دیرهنگام رد هم مجاز است)
AMBIGUOUS:      → هر گزارش Provider، یا تصمیم اپراتور: FAILED (ارسال نشده) / QUEUED (ارسال دوباره)؛ هرگز CANCELED
```

جدول دقیق انتقال‌ها `providers.CanTransition` است و وضعیت‌های نهایی تغییر نمی‌کنند. `Supersedes` فقط برای گزارش‌های Provider است و پیش از `SUBMITTED` گزارش را نمی‌پذیرد (DLR زودرس باید دوباره تلاش شود، نه دور ریخته شود).

| رویداد | اثر مالی |
|---|---|
| `ACCEPTED` | **رزرو** مبلغ کل (کیف پول ← رزرو)؛ اگر موجودی کافی نیست، درخواست رد می‌شود |
| `SUBMITTED` | **کسر** برای گیرندگانِ پذیرفته‌شده (رزرو ← درآمد، به‌علاوه VAT و عوارض در حساب‌های جدا) |
| حذف‌شده توسط Provider (`blackListCount`، `invalidInputs`)، `FAILED`، `CANCELED`، `REJECTED_*`، `FAILED_PROVIDER` | **آزادسازی** رزرو یا برگشت وجه |
| `UNDELIVERED`، `EXPIRED`، `UNKNOWN` | کسر باقی می‌ماند (رویه رایج بازار)؛ با `RefundUndelivered` برای هر مشتری برگشت داده می‌شود |
| `AMBIGUOUS` | رزرو باز می‌ماند تا ادمین تصمیم بگیرد (hold بدون انقضا؛ عملیات دفترکل با ref تکرارپذیر است) |
| Smart | رزرو از پیش‌فاکتور، کسر `purePrice`، آزادسازی `refundedPrice` |

**شمارش part:** GSM-7 (۱۶۰ و ۱۵۳ برای چندبخشی)، UCS-2 (۷۰ و ۶۷). سقف محصول ۱۰ part است (`smsparts.MaxParts`؛ ۶۷۰ نویسه فارسی یا ۱۵۳۰ GSM-7) و هر ورودی پیش از قیمت‌گذاری و رزرو با `smsparts.Validate` چک می‌شود. قیمت‌گذاری با شمارش خودمان؛ هر روز با کسر واقعی اعتبار Provider آشتی داده می‌شود.

---

## ۹. APIها

### Admin API (`/admin/v1`)
- احراز هویت: session کوکی HttpOnly + CSRF token + 2FA (اختیاری برای هر ادمین، با تنظیم `requireAdminTotp` برای همه اجباری می‌شود)؛ هر endpoint با permission مشخص.
- منابع: `auth`، `admins`، `roles`، `tenants`، `tenants/{id}/api-keys`، `wallets`، `topups`، `ledger`، `price-lists`، `provider-accounts`، `smpp-connections`، `routes`، `lines`، `templates`، `messages`، `message-requests`، `inbound`، `blacklist`، `optouts`، `content-rules`، `moderation`، `voice/files`، `voice/sends`، `smart/*`، `webhooks`، `reports/*`، `audit-logs`، `settings`.
- ارسال از پنل ادمین (به نام یک مشتری یا حساب داخلی) از همان مسیر هسته Public API عبور می‌کند.

### Public API v1 (`/v1`) برای مشتریان

| Endpoint | کار |
|---|---|
| `POST /v1/sms` | یک متن به یک یا چند گیرنده (اختیاری: `send_at`) |
| `POST /v1/sms/p2p` | متن متفاوت برای هر گیرنده |
| `POST /v1/otp` | ارسال OTP با الگو (`template_id`، `params`)؛ گزینه `channel: sms|voice|auto` |
| `POST /v1/voice/tts` | پیام صوتی متنی |
| `POST /v1/voice/otp` | OTP صوتی |
| `GET /v1/messages/{id}` و `GET /v1/messages` | وضعیت و جست‌وجو |
| `DELETE /v1/message-requests/{id}` | لغو ارسال زمان‌بندی‌شده |
| `GET /v1/inbound` | پیام‌های ورودی |
| `GET /v1/balance`، `GET /v1/lines`، `GET /v1/templates` | اطلاعات حساب |
| Webhookها | `message.status_changed`، `inbound.received`، `smart.send_completed` |

قواعد: `Authorization: Bearer sk_live_…` (کلید هرگز در URL نیست)، فقط HTTPS، هدر `Idempotency-Key`، هدرهای `RateLimit-*`، خطاهای ساخت‌یافته با کد پایدار (پیام فارسی و انگلیسی)، `X-Request-Id`، spec کامل OpenAPI 3.0.3 (ADR 0001 بند ۸).

---

## ۱۰. پنل ادمین

| صفحه | قابلیت‌ها | اسپرینت |
|---|---|---|
| ورود | رمز (+ TOTP اگر ادمین فعالش کرده یا تنظیمات اجباری کرده)، فعال/غیرفعال‌کردن 2FA در حساب من، بازیابی، قفل پس از تلاش ناموفق | ۱ |
| داشبورد | ارسال امروز، نرخ تحویل به تفکیک Provider و اپراتور، عمق صف‌ها، اعتبار پیشگام، هشدارهای باز، درآمد و هزینه امروز | ۳ |
| مشتریان | فهرست و جست‌وجو، ایجاد، پروفایل، KYC (بارگذاری مدارک و تأیید)، کاربران، کلیدهای API، IPهای مجاز، سقف‌ها، تعرفه اختصاصی، خطوط تخصیص‌یافته، تعلیق و فعال‌سازی | ۱ |
| کیف پول و مالی | موجودی و رزروها، شارژ دستی با رسید (دو مرحله: ثبت و تأیید)، اصلاحیه، دفترکل هر مشتری، گزارش سود و زیان | ۲ |
| تعرفه‌ها | فهرست قیمت به تفکیک کانال، اپراتور، زبان و کلاس خط؛ نسخه و تاریخ اعتبار؛ override مشتری؛ قیمت خرید از Provider | ۲ |
| خطوط | موجودی، همگام‌سازی از پیشگام، کلاس، Provider مالک، تخصیص به مشتری، وضعیت | ۱ و ۲ |
| Providerها | حساب‌ها (پیشگام وب‌سرویس، پیشگام Smart، SMPP، Mock)، توکن (فقط نوشتنی)، QPS، وضعیت circuit، اعتبار و نمودار آن، IP خروجی (`GetIp`)، **ارسال آزمایشی** | ۲ |
| اتصال‌های SMPP | پیکربندی، وضعیت زنده هر bind، TPS، window، خطاها، rebind دستی، فعال/غیرفعال | ۶ (ترک موازی) |
| مسیریابی | ویرایشگر قوانین (شرط ← routeها با وزن)، شبیه‌ساز «این پیام از کجا می‌رود؟»، وضعیت circuit breakerها | ۶ |
| پیام‌ها | جست‌وجو با فیلتر (مشتری، گیرنده، خط، وضعیت، بازه شمسی)، جزئیات با **timeline** کامل (کدهای خام Provider)، لغو زمان‌بندی‌شده، ارسال مجدد، خروجی Excel | ۳ |
| درخواست‌های گروهی | پیشرفت، تعداد هر وضعیت، توقف و ادامه | ۳ |
| صف AMBIGUOUS | تصمیم ادمین: کسر یا آزادسازی | ۳ |
| الگوها | صف تأیید، ثبت `otpId` پیشگام، دلیل رد | ۴ |
| بازبینی محتوا | پیام‌ها و کمپین‌های پرچم‌خورده، قوانین کلمه و لینک | ۴ |
| لیست سیاه و opt-out | سراسری و مشتری، import و export، تاریخچه | ۴ |
| صندوق ورودی | پیام‌های ورودی هر خط، تخصیص به مشتری | ۳ |
| صوتی | آپلود فایل، وضعیت تأیید، گروه‌ها، ارسال TTS و فایل، گزارش | ۵ |
| ارسال هوشمند | **نقشه** برای رسم چندضلعی، انتخاب شهر/استان/فرودگاه، فیلترها، اعتبارسنجی اپراتور، پیش‌فاکتور، ارسال، کمپین دوره‌ای (درصدی و تعدادی)، باشگاه‌ها، لیست‌های خاکستری، آمار روزانه و مالی | ۵ و ۶ |
| گزارش‌ها | تحویل به تفکیک اپراتور و Provider، دلایل خطا، درآمد، هزینه و حاشیه، مشتریان برتر | ۴ |
| Webhookها | endpointهای مشتری، تلاش‌ها، replay | ۴ |
| تنظیمات | ادمین‌ها و نقش‌ها، بازه مجاز ارسال تبلیغاتی، سقف‌های پیش‌فرض، کانال‌های هشدار | ۱ و ۴ |
| لاگ ممیزی | جست‌وجو و فیلتر | ۱ |

**نقش‌های پیشنهادی:** مدیر کل، مالی، پشتیبانی، بازبین محتوا و انطباق، عملیات فنی (Provider و مسیریابی)، فقط‌خواندنی.

---

## ۱۱. امنیت و انطباق

- secretها (توکن پیشگام، رمز SMPP، TOTP) با AES-256-GCM رمزنگاری می‌شوند و در UI فقط نوشتنی‌اند.
- کلید API فقط به‌صورت hash ذخیره می‌شود؛ پیشوند قابل شناسایی (`sk_live_`، `sk_test_`) برای اسکن نشت.
- 2FA برای هر ادمین اختیاری است و از «حساب من» فعال می‌شود؛ با تنظیم سیستمی `requireAdminTotp` برای همه اجباری می‌شود (توصیه برای محیط تولید). عملیات حساس (شارژ، تغییر تعرفه، تغییر توکن) با تأیید دوم یا نقش جدا.
- لاگ ممیزی برای همه تغییرات؛ لاگ‌ها شماره موبایل را mask می‌کنند.
- KYC مشتری قبل از اولین ارسال واقعی (هم‌راستا با الزام احراز هویت سرشماره‌ها و طرح شهریور ۱۴۰۵).
- بازه ارسال تبلیغاتی، فیلتر کلمه و لینک، و لیست سیاه **قبل از** ارسال به Provider اعمال می‌شوند.
- ضدتقلب پایه برای OTP: سقف به‌ازای هر شماره و هر IP، مسدودسازی پیش‌شماره‌های بین‌المللی به‌صورت پیش‌فرض.
- بررسی امنیتی بر اساس OWASP ASVS سطح ۲ پیش از راه‌اندازی.

---

## ۱۲. زیرساخت و استقرار

| محیط | ترکیب |
|---|---|
| Dev | Docker Compose: Postgres، Redis، RabbitMQ، Mailpit، شبیه‌ساز SMSC، **Mock Provider**. بدون تماس واقعی با پیشگام |
| Staging | سرور ایرانی با **IP ثابت ثبت‌شده در پیشگام** (توکن جدا)؛ ارسال واقعی فقط به شماره‌های تیم (allowlist) |
| Production | دو نود اپلیکیشن + Postgres با Patroni (primary/replica) + RabbitMQ سه‌نودی + Redis Sentinel؛ egress با IP ثابت؛ پشتیبان‌گیری با `pgBackRest` و تمرین بازیابی ماهانه |

- **CI/CD:** GitLab CE یا GitHub با runner داخلی؛ lint (`golangci-lint`)، تست واحد، تست یکپارچه با testcontainers، تست قرارداد OpenAPI، build ایمیج و انتشار در Harbor.
- **مشاهده‌پذیری:** متریک هر Provider (نرخ موفقیت submit، کدهای خطا، تأخیر، نرخ DLR)، عمق صف‌ها، طول `dlr_poll_queue`، اعتبار پیشگام؛ هشدار روی افت نرخ تحویل، باز شدن circuit و اعتبار زیر آستانه.

---

## ۱۳. فازبندی اجرایی

فرض تیم: ۳ بک‌اند Go، ۱ مهندس تلکام/SMPP، ۲ فرانت‌اند، ۱ DevOps پاره‌وقت، ۱ QA، ۱ مدیر محصول. اسپرینت‌ها دوهفته‌ای‌اند.

| اسپرینت | هفته | بک‌اند | پنل ادمین | معیار پذیرش |
|---|---|---|---|---|
| **۰: راه‌اندازی** | ۰–۱ | ریپو، CI، Docker Compose، اسکلت سه باینری، پکیج `jalali`، Mock Provider، اسکلت OpenAPI، مایگریشن پایه | اسکلت Next.js با RTL، layout، سیستم طراحی، صفحه ورود | `make dev` کل سیستم را بالا می‌آورد؛ ثبت IP و توکن پیشگام **شروع شده** |
| **۱: پایه** | ۱–۲ | `iam` (RBAC، TOTP، session)، `audit`، `tenant`، `api_keys`، `lines` | ورود با 2FA، مدیریت ادمین‌ها و نقش‌ها، مشتریان (CRUD و جزئیات)، خطوط، لاگ ممیزی | ادمین با 2FA وارد می‌شود، مشتری می‌سازد، کلید API صادر می‌کند؛ همه اعمال در لاگ ممیزی |
| **۲: پول و اولین ارسال** | ۳–۴ | دفترکل و رزرو، تعرفه‌ها، هسته `messaging` (نرمال‌سازی، part، chunking)، outbox، لین ارسال، **آداپتور پیشگام: Send، P2P، SendOtp، SendP2POtpSms** با نگاشت کامل کدها | کیف پول، شارژ دستی، تعرفه‌ها، Providerها، ارسال آزمایشی | ارسال واقعی از staging به شماره تیم؛ کسر درست از کیف پول؛ تست واحد برای همه کدهای وضعیت پیشگام |
| **۳: وضعیت و ورودی** | ۵–۶ | DLR Poller، Inbound Poller، همگام‌سازی اعتبار و خطوط، ماشین حالت و اثر مالی، صف AMBIGUOUS، آشتی روزانه | داشبورد، جست‌وجوی پیام‌ها با timeline، درخواست‌های گروهی، صندوق ورودی، سلامت Provider | ۹۹٪ پیام‌ها در ۲۴ ساعت به وضعیت نهایی می‌رسند؛ آشتی روزانه اختلافی کمتر از ۰٫۵٪ نشان می‌دهد |
| **۴: API عمومی و انطباق** | ۷–۸ | Public API v1، idempotency، rate limit، webhook امضاشده، زمان‌بندی و لغو، بازه مجاز ارسال، فیلتر محتوا، لیست سیاه و «لغو۱۱»، الگوها، گزارش‌ها v1 | الگوها، بازبینی محتوا، لیست سیاه، webhookها، گزارش‌ها، تنظیمات | یک مشتری آزمایشی از API ارسال می‌کند و webhook وضعیت می‌گیرد؛ پیام لینک‌دار برای خط غیرمجاز قبل از Provider رد می‌شود |
| **۵: صوتی و Smart (۱)** | ۹–۱۰ | ماژول `voice` (TTS، فایل، OTP صوتی، آپلود و همگام‌سازی تأیید)، Smart: lookupها، `CheckPolygonCells`، ساخت درخواست (simple، شهر، استان، فرودگاه، welcome)، refresh، پیش‌فاکتور | صفحه صوتی، سازنده مخاطب Smart روی نقشه، پیش‌فاکتور | OTP صوتی واقعی دریافت می‌شود؛ یک درخواست Smart تا وضعیت «تکمیل» و پیش‌فاکتور درست پیش می‌رود |
| **۶: Smart (۲) و مسیریابی** | ۱۱–۱۲ | Smart: `SendSimpleSmartSms`، دوره‌ای (درصدی/تعدادی)، فعال‌سازی، باشگاه، لیست خاکستری، آمار و تسویه مالی؛ موتور مسیریابی، circuit breaker، failover | ارسال و کمپین Smart، باشگاه و لیست خاکستری، آمار؛ ویرایشگر مسیریابی | کمپین Smart واقعی ارسال و تسویه می‌شود؛ با قطع مصنوعی پیشگام، OTP به route بعدی می‌رود |
| **ترک موازی SMPP** | ۳–۱۲ | شبیه‌ساز SMSC، `smpp-gateway` (bind، submit، UDH، UCS-2، DLR، MO، throttle)، ادغام به‌عنوان Provider | صفحه اتصال‌های SMPP | ۵۰۰ TPS پایدار روی شبیه‌ساز بدون گم‌شدن DLR؛ پشت feature flag تا قرارداد اپراتور |
| **۷: سخت‌سازی و راه‌اندازی** | ۱۳–۱۴ | تست بار، تست آشوب (قطعی و timeout Provider)، بررسی امنیتی، پشتیبان و بازیابی، هشدارها، runbookها | رفع اشکال UAT | راه‌اندازی production با پیشگام؛ SMPP آماده فعال‌سازی |

---

## ۱۴. تیم و نقش‌ها

| نقش | تعداد | تمرکز |
|---|---|---|
| Tech Lead / معمار Go | ۱ (از بین بک‌اندها) | spec، معماری، بازبینی کد، تصمیم‌های پرریسک |
| بک‌اند Go | ۳ | iam/tenant/billing · messaging/providers/dlr · voice/smart/publicapi |
| مهندس تلکام/SMPP | ۱ | `smpp-gateway`، شبیه‌ساز، ارتباط فنی با اپراتور |
| فرانت‌اند Next.js | ۲ | پنل ادمین؛ یک نفر روی نقشه و Smart |
| DevOps | ۱ (پاره‌وقت) | زیرساخت، egress، mirrorها، مشاهده‌پذیری، پشتیبان |
| QA | ۱ | تست یکپارچه، تست قرارداد، سناریوهای Provider |
| مدیر محصول | ۱ | اولویت‌ها، UAT، ارتباط با پیشگام و الزامات قانونی |

---

## ۱۵. ریسک‌ها

| ریسک | اثر | کاهش |
|---|---|---|
| تأخیر در تأیید IP و توکن پیشگام | توقف کل ارسال واقعی | شروع از روز اول؛ توسعه روی Mock Provider |
| ارسال تکراری (پیشگام idempotency ندارد) | هزینه و نارضایتی | سیاست AMBIGUOUS؛ retry فقط روی کدهای صریح؛ timeoutهای دقیق |
| نبود webhook و بار polling | تأخیر وضعیت، فشار روی API پیشگام | backoff نمایی، دسته‌های ۱۰۰تایی، سقف QPS؛ درخواست webhook از پیشگام |
| rate limit نامعلوم | خطا در اوج بار | سقف قابل تنظیم و محافظه‌کارانه؛ پرسیدن از پیشگام |
| وابستگی کامل به یک Provider | قطعی کامل سرویس | لایه Provider، SMPP، OTP صوتی، و جذب Provider دوم |
| مستند Smart ناقص است (ارجاع به Swagger) | دوباره‌کاری | گرفتن Swagger قبل از اسپرینت ۵ |
| اشکالات تقویم و منطقه زمانی | ارسال در زمان اشتباه | پکیج `jalali` متمرکز با تست جامع؛ ذخیره UTC |
| تغییر مقررات (احراز هویت سرشماره، تفکیک ترافیک) | تغییر اجباری در محصول | کلاس ترافیک و KYC در مدل داده از ابتدا |
| ترابرد شماره (اپراتور واقعی ≠ پیش‌شماره) | قیمت‌گذاری اشتباه برای هر اپراتور | قیمت یکسان بین اپراتورها در شروع یا آشتی بعدی |

---

## ۱۶. اقدامات فوری (همین هفته)

**با پیشگام رایان:**
1. ثبت IP عمومی سرورهای staging و production در `sms.pishgamrayan.com` ← «کاربران» ← «آی‌پی‌های امن» با گزینه «استفاده برای ساخت توکن»، و تماس با ۰۳۱-۳۴۰۴۹ برای تأیید.
2. ساخت توکن با مجوز «ارسال پیام» و پیگیری تأیید آن.
3. تعریف الگوهای OTP اولیه در پنل پیشگام و گرفتن `otpId` تأییدشده.
4. پرسیدن این سؤال‌ها:
   - سقف نرخ (QPS و هم‌زمانی) برای هر توکن چقدر است؟
   - فایل **Swagger/OpenAPI** کامل هر دو سرویس (مستند Smart به آن ارجاع داده است).
   - محیط تست یا sandbox دارید؟
   - آیا webhook یا callback برای DLR و پیام ورودی دارید یا در برنامه است؟
   - وضعیت تحویل تا چند روز قابل پرسش است؟
   - حداکثر تعداد `messageBodies` در ارسال نظیربه‌نظیر و حداکثر آیتم در `GetMultipleSmsDeliveries`؟
   - تعرفه هر part به تفکیک اپراتور، زبان و نوع خط، و تعرفه Smart و صوتی؟
   - روند تأیید محتوای Smart و معنای وضعیت «غیرمجاز» (۳)؟
   - مستند `GetSmartSmsPrivateNumbersByOperator`؟
   - امکان چند توکن و چند IP برای HA بین دو دیتاسنتر؟
   - آیا ارسال به شماره‌های لیست سیاه یا تکراری هزینه دارد؟
   - کد ۲۳ ارسال P2P و OTP را چطور می‌شمارد: مجموع partهای همه گیرندگان یا تعداد گیرنده × بیشترین part؟
   - برای شماره‌ای که پیش از ارسال حذف شده (لیست سیاه، تکراری)، `GetDelivery` کد ۱۴ برمی‌گرداند یا ۳۴؟
   - `GetMessage` با `markAsRead=false`: آیا پیام‌ها دوباره برمی‌گردند، ترتیبشان چیست، سقف ۱۰۰ چطور صفحه‌بندی می‌شود و دقت `dateTimeReceive` چقدر است؟
   - آیا `GetDelivery` شناسه پیام‌های صوتی را هم می‌پذیرد؟
   - متدهای صوتی شماره ثابت را به شکل `98…` می‌پذیرند یا فقط شکل ملی `0…`؟
   - قالب دقیق `dateTimeReceive` و `statisticsDateTime` چیست؟

**داخلی:**
1. تهیه دو سرور ایرانی با IP ثابت (staging و production).
2. راه‌اندازی mirrorها (Harbor، Athens، Nexus).
3. ساخت ریپو با ساختار زیر و اسپرینت ۰.

---

## ۱۷. ساختار ریپو

```
tekmaPayamak/
├── backend/
│   ├── cmd/
│   │   ├── api/
│   │   ├── worker/
│   │   ├── smpp-gateway/
│   │   └── smscsim/            # فقط dev و CI
│   ├── internal/
│   │   ├── platform/           # config, db, log, otel, rabbit, redis, crypto, jalali
│   │   ├── iam/  audit/  tenant/  billing/  lines/  templates/
│   │   ├── messaging/  routing/  dlr/  inbound/  voice/  smart/
│   │   ├── webhooks/  publicapi/  adminapi/  reports/  notify/
│   │   └── providers/
│   │       ├── provider.go     # interfaceها و خطای واحد
│   │       ├── pishgamrayan/   # client, sms, otp, voice, smart, codes, dlr, inbound
│   │       ├── smpp/
│   │       └── fake/
│   ├── migrations/
│   ├── queries/                # sqlc
│   └── api/                    # admin.openapi.yaml, public.openapi.yaml
├── admin/                      # Next.js
├── deploy/
│   ├── compose/
│   └── k8s/
├── docs/
└── reports/
```
