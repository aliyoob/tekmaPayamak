# MeliPayamak (ملی پیامک) competitor profile

Research date: 2026-12-01 (10 Azar 1405). All prices are in Toman unless noted. "Direct probe" means my own HTTP/DNS check on 2026-12-01 against the URL named; those are first-hand observations, not third-party claims. Persian dates converted roughly: Aban 1405 ≈ Oct/Nov 2026, Azar 1405 ≈ Nov/Dec 2026.

## 1. Product catalog (what MeliPayamak sells, including 2025–2026 additions)

### Takeaway
MeliPayamak is a broad, SMB-oriented SMS platform. It sells bulk/advertising SMS, OTP and transactional SMS (pattern/shared service line), voice SMS and text-to-speech calls, number-bank targeting, BTS (cell tower) and LBS "live" SMS, bulk messages via the Bale (بله) messenger, international SMS, dedicated lines, a white-label reseller program and an affiliate program. It has no email product and no native mobile app (only a PWA). The newest visible additions are the Bale channel, a REST "Console" API with API keys (blog post Oct 2026), and an SDK refresh in Nov 2026.

### Cited Findings
- The main navigation lists امکانات (/features/), تعرفه ها (/price/), خطوط اختصاصی (/line/), خط خدماتی (/khadamati/), ارسال انبوه (/send/), نمایندگی (/reseller/), افزونه‌های پیامکی (/lab/), همکاری در فروش (/affiliate/), وب سرویس و API (/webservice/), مستندات وب سرویس (/api/), the "(REST API) کنسول ملی پیامک" page and پیامک پترن (خدماتی). Sign-up is at sign.melipayamak.com and login at login.melipayamak.com — [Homepage](https://www.melipayamak.com/)
- The homepage claims "بیش از 80 امکان پیامکی", up to 5 million SMS per send (stated as tested), 99.9% uptime and 98% satisfaction, and offers new accounts free line allocation and gift credit — [Homepage](https://www.melipayamak.com/)
- OTP/verification is sold as "پیامک کد تایید", "ارسال پیامک OTP" and "پیامک پترن خدماتی" — [Homepage](https://www.melipayamak.com/)
- The price list includes these channels: operator SMS lines (1000, 9000, 2000, 3000, 50001/50009, 50002/50004, 021, 998, 9999), BTS, live SMS (LBS), bulk messages on Bale, international SMS (from 0.1 USD), voice SMS (per 30-second pulse) and the shared service line (خط خدماتی اشتراکی) — [Price page](https://www.melipayamak.com/price/)
- The features page lists "بله و پیامک" (Bale bot/بازوی بله), "ارسال پیامک زنده به رهگذران" (LBS/LBA), "ارسال به دکل‌های ایرانسل" (Irancell towers), "ارسال پیامک از روی نقشه" (map-based targeting), sending by city/district/postal code, age/gender, and guilds/jobs, plus voice SMS — [Features](https://www.melipayamak.com/features/)
- Changelog milestones: voice SMS module (Khordad 1397, ≈ 2018); PWA for Android/iOS (Mehr 1401, ≈ 2022); BTS module for reseller sub-users (Azar 1402); 998 lines from Shatel (Khordad 1403); a shared line for advertising SMS (Azar 1403); live SMS from cell towers on MCI, Irancell and Rightel via operator 50003 (Bahman 1403, ≈ early 2025) — [Updates](https://www.melipayamak.com/updates/)
- The Console (REST API) blog post is dated 3 Aban 1405 (≈ 25 Oct 2026). It describes simple, advanced, multiple and pattern sends, scheduling, enabling or disabling OTP, delivery status, inbox, credit and price lookups — [Console blog](https://www.melipayamak.com/blog/posts/melipayamak-console/)
- The voice API surface covers TTS sends (SendSpeechText), voice OTP (SendVoiceOtp), combined SMS + speech, scheduled SMS + speech, bulk TTS, bulk voice-file sends and voice file upload — [PHP SDK SmsRest.php](https://github.com/Melipayamak/melipayamak-php)
- "Smart SMS" (SendSmartSms / SendMultipleSmartSms with `fromSupportOne` and `fromSupportTwo`) sends through a primary line with fallback lines — [PHP SDK](https://github.com/Melipayamak/melipayamak-php); [API index](https://www.melipayamak.com/api/)
- The homepage fetch found no email or messenger product other than Bale, and no native mobile app. The service is described as fully web-based — [Homepage](https://www.melipayamak.com/)
- The reseller program sells white-label panels on the reseller's own domain or subdomain (see section 9) — [Reseller](https://www.melipayamak.com/reseller/)
- The about page lists partner sites: Novin (digital marketing agency), Portal (website builder), Didogram (social media marketing) and Novin VoIP (text-to-speech telephony) — [About](https://www.melipayamak.com/about/)

### Inferences
- The product strategy is "SMS plus targeting data": number banks, BTS/LBS and map targeting are central to the advertising pitch, while OTP is a secondary but growing line (the pattern blog and Console launched in late 2026).
- Bale is the only messenger channel. That fits Iranian regulation (domestic messengers), and MeliPayamak prices it about 2x operator SMS.
- Voice is likely delivered through the Novin VoIP partner (inference from the about page; not confirmed).

### Gaps
- No public evidence of WhatsApp/Telegram, RCS, email or a true omnichannel API.
- No native app in Google Play/Bazaar/Myket was found. The PWA is the only confirmed mobile channel.
- Exact launch dates for Bale and LBS products in 1404–1405 are missing, because the updates page stops at 1403 (see section 2).

## 2. Web panel features

### Takeaway
The panel is feature-rich in classic Iranian "SMS marketing toolbox" terms: phonebook, auto-join and auto-unsubscribe, occasion and birthday SMS, polls, quizzes, contests, auto-reply, number banks, map and BTS targeting, scheduling and recurring sends, smart sends and reports. Security features were added late (2FA, allowed IPs, API keys). There is no documented webhook or DLR push.

### Cited Findings
- Customer acquisition features: تبلیغات پیامکی؛ ارسال از روی نقشه؛ ارسال پیامک زنده به رهگذران؛ بله و پیامک؛ ارسال به شهر، منطقه و کد پستی؛ ارسال هدفمند به سن، جنسیت؛ ارسال به اصناف و مشاغل؛ ارسال به دکل‌های ایرانسل — [Features](https://www.melipayamak.com/features/)
- Retention features: دفترچه تلفن with grouping; عضویت خودکار در دفترچه تلفن; پیامک مناسبت و یادآوری; پاسخ خودکار بر اساس دریافتی; لغو خودکار عضویت; یادآوری زمان‌دار — [Features](https://www.melipayamak.com/features/)
- Engagement features: نظرسنجی و قرعه کشی؛ تایید کد محصول و قرعه کشی؛ آزمون ساز پیامکی؛ مسابقه پیامکی؛ ارسال خودکار کد؛ بررسی هوشمند پیامک‌های دریافتی؛ ارسال کارت ویزیت؛ پیامک هوشمند با نام مشتری؛ ارسال متناظر؛ پیامک سر رسید؛ ارسال زمان‌بندی؛ پیامک صوتی؛ لیست ویژه؛ امتیاز دهی به مخاطب. The page says there are "more than 20 other features" — [Features](https://www.melipayamak.com/features/)
- Staff/sub-account seats ("ایجاد همکار") are shown as 5, 15 and unlimited across the plans. Plans are differentiated by "feature coverage" of 40%, 60%, 80% and 100% — [Price page](https://www.melipayamak.com/price/)
- The API surface implies these panel capabilities: contacts and groups with events (birthdays), merge groups, contact existence checks, branches/regional bulk ("ارسال منطقه‌ای"), recurring "usance" sends (AddUsance, AddNewUsance), schedule management, inbox management, filters, blacklists and tickets — [API index](https://www.melipayamak.com/api/)
- Security and operations changes:
  - 2FA via SMS or Google Authenticator became mandatory for the reseller panel (Ordibehesht 1403, ≈ May 2024)
  - user 2FA was "optimized" and a developer menu added (Mordad 1402)
  - 2FA display bugs fixed (Shahrivar 1403)
  - the reseller panel shows users' first and last login IP (Aban 1403)
  - the reseller panel can view users' web service history and web service error logs (Dey 1403)
  - automatic renewal added (Mordad 1402)

  — [Updates](https://www.melipayamak.com/updates/)
- The panel UI moved to Bootstrap 5 and became responsive in Shahrivar 1401. Bootstrap, Popper and JS were upgraded in Shahrivar 1403 — [Updates](https://www.melipayamak.com/updates/)
- An "allowed IP" must be configured for API use (error -109). IPs are blocked after failed API attempts (-108). An API key must be used instead of the panel password (-110). The API key is free and found in panel settings (staff comment) — [Error list blog, 26 Aban 1405](https://www.melipayamak.com/blog/posts/list-of-message-webservice-errors/)
- The Console has a failed-request log showing request type, HTTP method, requester IP, error and time — [Console blog](https://www.melipayamak.com/blog/posts/melipayamak-console/)
- Delivery reporting is pull-only. The GetDelivery2 doc says nothing about callbacks or webhooks — [GetDelivery2](https://www.melipayamak.com/api/getdelivery2/)
- The login page contains OTP-related markup (direct probe of [login.melipayamak.com/MyLogin.aspx](https://login.melipayamak.com/MyLogin.aspx)).
- Links in SMS from operator lines 50002, 50004 and 3000 are restricted because of phishing (Aban 1403) — [Updates](https://www.melipayamak.com/updates/)

### Inferences
- The feature set is wide but old-style (rules and modules rather than a visual journey builder). "Feature coverage %" per tier suggests modules are toggled per plan.
- The IP allow-list and API-key requirement appear to be recent hardening, likely in 1404–1405. The error codes appear in docs from Aban 1405, but no changelog entry dates them.
- No secretary (منشی) module was found under that name. "پاسخ خودکار بر اساس دریافتی" and "بررسی هوشمند پیامک‌های دریافتی" cover similar keyword auto-reply needs.

### Gaps
- No webhook or HTTP-forwarding of inbound SMS or DLRs was found in public docs. A panel-only "URL forwarding" feature may exist but is undocumented.
- No screenshots or detailed docs of Excel import, the report UI or sub-user permission granularity were reviewed. Help-center pages were not fetched in depth.
- The updates page has **no entries for 1404 or 1405**, so 2025–2026 panel changes are undocumented — [Updates](https://www.melipayamak.com/updates/)

## 3. API: protocols, endpoints, auth, methods, limits, errors

### Takeaway
MeliPayamak exposes four API surfaces on a legacy .NET platform:
1. SOAP ASMX web services (the most complete set; about 126 documented methods).
2. ASMX HTTP-GET with credentials in the query string.
3. A form-POST "REST" API at rest.payamak-panel.com that returns `{Value, RetStatus, StrRetStatus}`.
4. A newer Console REST API (2026) at console.melipayamak.com/api that puts the API key in the URL path.

There are no webhooks, no documented rate limits, no SMPP and no idempotency keys. Error semantics are overloaded integer codes. Compared with Twilio-style APIs this is far behind, but the breadth of methods (users/reseller, contacts, voice, smart SMS, bulk/regional) is large.

### Cited Findings
**Base URLs and protocols**
- SOAP endpoint: `https://api.payamak-panel.com/post/send.asmx` (WSDL `?wsdl`). The SendSms method allows at most 100 recipients per call — [SendSms doc](https://www.melipayamak.com/api/sendsms/)
- HTTP GET variant: `api.payamak-panel.com/post/Send.asmx/SendSimpleSMS2?username=&password=&to=&from=&text=&isflash=`. The REST sample posts to `https://rest.payamak-panel.com/api/SendSMS/SendSMS` — [SendSimpleSMS2 doc](https://www.melipayamak.com/api/sendsimplesms2/)
- The SDK uses these SOAP services: `send.asmx` (templated `%s.asmx`), `Actions.asmx`, `contacts.asmx`, `newbulks.asmx`, `SharedService.asmx` and `blacklist.asmx`. Several are hard-coded as **http://** (plaintext) — [PHP SDK src](https://github.com/Melipayamak/melipayamak-php)
- REST paths on `https://rest.payamak-panel.com/api/{Controller}/{Method}`, all POST with form-encoded bodies:
  - **SendSMS/**: SendSMS, SendMultipleSMS, SendOTP, SendSchedule, GetSchedule, BaseServiceNumber, BaseServiceNumberSchedule, GetDeliveries, GetDeliveries2, GetNewDeliveries, GetMessages, GetInboxCount, GetCredit, GetCredit2, GetBasePrice, GetSmsPrice, GetUserNumbers
  - **Smartsms/**: Send, SendMultiple, GetDeliveries, GetDeliveries2
  - **ShareService/**: AddBody, EditBody, DeleteBody, GetBodies
  - **Voice/**: SendSpeechText, SendVoiceOtp, SendSMSWithSpeechText, SendSMSWithSpeechTextBySchduleDate, GetSendSpeechTextStatus(es), GetSendSMSWithSpeechTextStatus, SendBulkSpeechText, SendBulkVoiceSMS, UploadVoiceFile, UploadVoiceFileByte

  — [PHP SDK SmsRest.php](https://github.com/Melipayamak/melipayamak-php)
- Direct probe: `GET https://rest.payamak-panel.com/api/SendSMS/GetCredit` returns HTTP 405 `{"Message":"The requested resource does not support http method 'GET'."}`. A POST with bad credentials returns `{"Value":"","RetStatus":0,"StrRetStatus":"UserNameAndPasswordFailed"}` with HTTP 200. The response headers include HSTS preload, CSP, X-Frame-Options and nosniff — [rest.payamak-panel.com](https://rest.payamak-panel.com/api/SendSMS/GetCredit)
- Console API, extracted from the Angular bundle (direct probe): base `https://console.melipayamak.com/api`. Endpoints:
  - `api/send/{simple|advanced|multiple|otp|schedule|shared}/{apiKey}`
  - `api/receive/{credit|inboxcount|messages|price|status}/{apiKey}`

  The API key is part of the URL path — [console.melipayamak.com](https://console.melipayamak.com/)
- Console sign-in uses a username (received by SMS) plus an API key from panel settings plus a verification code. Sample code covers PHP, C#, Java, Node.js and Python. The minimum plan for API access is Economy — [Console blog](https://www.melipayamak.com/blog/posts/melipayamak-console/)
- The docs index says sample code exists in 14 languages — [API index](https://www.melipayamak.com/api/)

**Method families documented (counts from the docs index)**
- Send 19: SendSimpleSMS(2), SendSms(2), SendWithDomain, SendOtp, GetDelivery(2/offline), GetDeliveries2/3, GetMultiDelivery(2), GetMessages, GetCredit, GetPrice, GetInboxCount, GetReceptionsRecId, GetSmsQueueDeliveries
- Pattern/BaseNumber 9: SendByBaseNumber, SendByBaseNumber2/3/4, AddPattern, GetPatterns, SharedServiceBodyEdit, AddScheduleSendByBaseNumber2, BlackListAdd
- Receive 8, Voice 7, Schedule 5 (AddSchedule, AddMultipleSchedule, AddUsance, GetScheduleStatus, RemoveSchedule) and Contacts 15
- Actions/bulk/regional 16 (branches, AddBulk, GetBulkStatus, SendMultipleSMS, …)
- **Users/reseller 38**: AddUser variants, ChangeUserCredit, ChangeExpDate, ChangeUserStatus, GetUserTransactions, tickets (AddTicket, ResponseTicket, …), provinces and cities
- Smart SMS 4, NewBulks 1 (SendSmsToContact) and REST share-service 4

Total ≈ 126 methods — [API index](https://www.melipayamak.com/api/)

**Auth**
- Historically username plus panel password. Now code -110 says "use ApiKey instead of password" (the key goes in the `password` field), and -109 says "an allowed IP must be set" — [SendSms doc](https://www.melipayamak.com/api/sendsms/); [Error list](https://www.melipayamak.com/blog/posts/list-of-message-webservice-errors/)

**Error codes (send)** — [Error list, 26 Aban 1405](https://www.melipayamak.com/blog/posts/list-of-message-webservice-errors/)

| Code | Meaning |
|---|---|
| positive recId | Success |
| -110 | Must use the API key |
| -109 | Allowed IP must be set |
| -108 | IP blocked |
| -1 | Unknown |
| 0 | Bad credentials |
| 1 | OK |
| 2 | Insufficient credit |
| 3 | Daily limit |
| 4 | Volume limit |
| 5 | Invalid sender |
| 6 | Updating |
| 7 | Filtered word |
| 8 | Below the minimum count |
| 9 | Public lines not allowed via the web service |
| 10 | Panel inactive |
| 11 | Recipient on the blacklist |
| 12 | KYC documents incomplete |
| 14 | Link not allowed |
| 15 | Missing "لغو11" opt-out suffix |
| 16 | Recipient not found |
| 17 | Empty text |
| 18 | Invalid number |
| 35 | Recipient on the operator blacklist (REST only) |

**Pattern error codes**: -111 invalid IP, -10 link/IP/email in a variable, -7, -6 malformed pattern, -5 variable count mismatch, -4 pattern not approved, -3, -2 one mobile per request, -1 pattern access disabled, and 19 hourly limit — [Error list](https://www.melipayamak.com/blog/posts/list-of-message-webservice-errors/)

**DLR status codes** — [GetDelivery2](https://www.melipayamak.com/api/getdelivery2/)

| Code | Meaning |
|---|---|
| 0 | Sent to operator |
| 1 | Delivered to handset |
| 2 | Not delivered |
| 3 | Telecom error |
| 5 | Unknown |
| 8 | Received by operator |
| 16 | Not received by operator |
| 100 | Processing error |

The doc mentions no callbacks or webhooks.

**Limits**
- SendSms allows 100 recipients per call — [SendSms doc](https://www.melipayamak.com/api/sendsms/)
- Pattern/OTP sends take one recipient per request (code -2; staff comment), so bulk OTP needs a loop — [Pattern blog](https://www.melipayamak.com/blog/posts/sms-with-pattern-mode/)
- Daily, volume and hourly limits exist (codes 3, 4 and 19) but are not quantified — [Error list](https://www.melipayamak.com/blog/posts/list-of-message-webservice-errors/)

**Pattern syntax**: variables are `{0} {1} {2}`. A pattern cannot end with a variable. Links are allowed only as a fixed base URL plus a variable slug. Plugin format is `TemplateID@var1;var2##shared@`. Approval goes from "منتظر تأیید" to "تأیید شده" with no stated SLA. Published 27 Aban 1405 — [Pattern blog](https://www.melipayamak.com/blog/posts/sms-with-pattern-mode/)

**Infrastructure note**: the Tir 1403 changelog tells developers to use `api.payamak-panel.com` instead of IP 37.228.138.118 (Asiatech datacenter added). HTTPS on the REST service only arrived in Bahman 1395 — [Updates](https://www.melipayamak.com/updates/)

### Inferences
**API design vs Twilio-style modern standards**
- **Resource modelling:** RPC-style verbs (`SendSMS/SendSMS`, `GetDeliveries2`, `SendByBaseNumber4`) with numbered versions instead of resources and versioned paths.
- **HTTP semantics:** errors come back inside HTTP 200 as overloaded integers, where `1` can mean success in one method and a valid recId in another.
- **Missing platform features:**
  - no idempotency keys
  - no pagination standard
  - no OpenAPI spec
  - no status callbacks or webhooks
  - no inbound SMS webhooks
  - no documented rate-limit headers
- **Auth:** credentials go in the body, or in the query string on HTTP GET. The 2026 Console puts the API key in the URL path, where proxies and server logs capture it. An `Authorization: Bearer` header would be the modern approach.
- **Bulk OTP:** one recipient per call.
- **Strength of the legacy surface:** it is extremely broad (reseller and user management, ticketing, voice and regional bulk via API), which competitors focused only on developers often lack.
- **Platform roots:** the four parallel API surfaces (SOAP, HTTP-GET, REST at payamak-panel, Console REST) indicate accumulated legacy rather than a single designed platform. The SOAP ASMX layer is .NET Framework-era technology.

### Gaps
- No SMPP offering was found in any doc. I found no rate limits per second or minute.
- No public OpenAPI or Postman collection for the Console was found. Console JSON response shapes were not captured (it requires login).
- I did not confirm whether the IP allow-list is mandatory for all accounts or opt-in. The docs are ambiguous: an FAQ says to register an IP "if you've restricted API access."

## 4. SDKs and packages (official and community), with maintenance signals

### Takeaway
MeliPayamak has an unusually wide official SDK and sample footprint: GitHub org [Melipayamak](https://github.com/Melipayamak), created 2018-01-05, with 24 public repos and about 14 languages. However, most are thin wrappers over SOAP, unchanged from 2018–2020 until a refresh burst in Nov 2026. Download volumes are modest: PHP is about 7k a month on Packagist, npm about 11k a year and PyPI about 1.1k a month. The SDKs have quality and security issues, including TLS verification disabled in PHP and an outdated, vulnerable `soap` dependency in Node.

### Cited Findings
- GitHub org repos, with stars and last push (direct GitHub API query, 2026-12-01) — [GitHub org](https://github.com/Melipayamak)

| Repo | Stars | Forks | Last push |
|---|---|---|---|
| melipayamak-python | 37 | 8 | 2026-11-10 |
| melipayamak-php | 32 | 8 | 2026-11-29 |
| melipayamak-laravel | 25 | 1 | 2026-11-15 |
| melipayamak-node | 24 | 9 | 2026-11-29 |
| melipayamak-Csharp | 10 | — | 2026-11-29 |
| melipayamak-Asp.net-MVC | 10 | — | 2026-11-29 |
| Webservices | 8 | — | 2026-11-29 (first commit 2018-01-09) |
| melipayamak-Go-golang | 8 | — | 2026-11-29 |

  - Kotlin-Android 6, Java-EE-Android 6, Lua 6, Ruby 5, Asp.net-WebForm 5, Java-web 5
  - Yii2 4, Swift-iOS 4, Objective-C 4, VB.net 4, Scala-Web 4, Perl 4
  - Google-Sheets 3 and Google-Calendar 2 (Apps Script, last push 2025-10-08)
  - Asp.net-Core 2, melipayamak-Java 0
- Nov 2026 refresh commits:
  - PHP: "branching rest api endpoints" and "rest ws: new methods (sync/async)" (2026-11-14)
  - Python: "rest: adding new methods for both sync / async", "users ws: new methods" and "+pypi configuration" (2026-11-10)
  - Node: npm package name and version bumps (2026-11-15)
  - Laravel: composer.json updates (2026-11-15; the previous change was 2019-12-23)
  - LICENSE files added to many repos (2026-11-29)

  — [melipayamak-php commits](https://github.com/Melipayamak/melipayamak-php/commits); [melipayamak-python](https://github.com/Melipayamak/melipayamak-python); [melipayamak-node](https://github.com/Melipayamak/melipayamak-node); [melipayamak-laravel](https://github.com/Melipayamak/melipayamak-laravel)
- **Packagist** (2026-12-01):
  - `melipayamak/php`: 128,519 total, 6,966 monthly, 32 favers, created 2018-01-05. The readme pins `melipayamak/php:2.0.5` and requires `php >=5.4.0` — [Packagist](https://packagist.org/packages/melipayamak/php); [composer.json](https://github.com/Melipayamak/melipayamak-php/blob/master/composer.json)
  - `melipayamak/laravel`: 34,610 total, 1,007 monthly — [Packagist](https://packagist.org/packages/melipayamak/laravel)
  - `melipayamak/yii2`: 616 total, 0 monthly — [Packagist](https://packagist.org/packages/melipayamak/yii2)
  - Community packages: `masoudi/melipayamak` (785), `parsidev/melipayamak` (131) and `parsidev/melipayamak-console` (8). `tzsk/sms` (337,807 downloads) is a multi-provider package that includes MeliPayamak — [Packagist search](https://packagist.org/search/?q=melipayamak)
- **npm** `melipayamak`:
  - Versions: 2.0.1 and 2.0.2 published 2026-11-15; before that 1.0.5 on 2020-06-04.
  - Downloads: 10,927 in the year to 2026-11-29.
  - Dependency: `soap ^0.23.0`. An open issue from 2023-05-26 says it "Depends on vulnerable versions of soap", and a 2020 TypeScript-support issue is also open.

  — [npm](https://www.npmjs.com/package/melipayamak); [package.json](https://github.com/Melipayamak/melipayamak-node/blob/master/package.json); [issues](https://github.com/Melipayamak/melipayamak-node/issues)
- **Community npm packages**: `melipayamak-api-ts` 2.0.3 (2024), `n8n-nodes-melipayamak` 0.1.5 (2025-07-17), `melipayamak-2` 2.0.2 (2026-10-23) and `node-melipayamak` — [npm search](https://www.npmjs.com/search?q=melipayamak)
- **PyPI** `melipayamak` 1.0.1 (releases 0.1.0, 1.0.0, 1.0.1): 1,112 downloads last month. It depends on `zeep` (SOAP) and `requests`, with async via `zeep[async]` and `aiohttp`. A 2023-12-18 issue asks "Why not to have a library for Console.melipayamak?" — [PyPI](https://pypi.org/project/melipayamak/); [pypistats](https://pypistats.org/packages/melipayamak); [repo](https://github.com/Melipayamak/melipayamak-python)
- **NuGet**:
  - `Melipayamak` 2.1.7: 1,738 downloads, owner "Melipayamak" — [NuGet](https://www.nuget.org/packages/Melipayamak)
  - `Melipayamak.RestClient` 1.0.0 (2019-07-30): 10,152 downloads, owner "triggergroup", by the same author as the official SDKs (Amirhossein Mehrvarzi, info@trigger.ir) — [NuGet](https://www.nuget.org/packages/Melipayamak.RestClient); [composer.json authors](https://github.com/Melipayamak/melipayamak-php/blob/master/composer.json)
  - Third-party `RedmentCore.Communication.Sms.MeliPayamak`: 3,589 downloads.
- **PHP SDK client families**: sms (rest/soap, sync/async), ticket, branch (bulk), users, contacts, SharedService, NewBulks and BlackListAdd — [PHP SDK readme](https://github.com/Melipayamak/melipayamak-php)
- **PHP SDK security issue**: `SmsRest.php` sets `CURLOPT_SSL_VERIFYPEER=false` and `CURLOPT_SSL_VERIFYHOST=false`, and several SOAP WSDL constants use `http://api.payamak-panel.com/...` — [SmsRest.php](https://github.com/Melipayamak/melipayamak-php/blob/master/src/SmsRest.php)
- **Open PHP issues**: "Call to undefined method Melipayamak\\SmsSoap::getSharedServiceBody()" (2025-06-17) and a PR "Use the shared service client in the pattern examples" (2026-11-26) — [issues](https://github.com/Melipayamak/melipayamak-php/issues)

### Inferences
- The SDKs are generated or hand-copied wrappers, mostly maintained by one external developer (Trigger / A. Mehrvarzi). The Nov 2026 burst looks like a catch-up to support REST and Console methods and fix packaging (PyPI, npm name), not an ongoing engineering cadence.
- Real adoption is concentrated in PHP and Laravel (WordPress/WooCommerce merchants). Other-language repos are sample code with single-digit stars.
- No official TypeScript types, Go module or Java Maven artifact were found. The Go, Java and Swift repos are sample code, not packages.

### Gaps
- No Maven Central, RubyGems or Go-module publication was confirmed (not checked exhaustively).
- I did not check whether the Nov 2026 SDK releases support the Console API-key endpoints or only the legacy REST.

## 5. Plugins and integrations

### Takeaway
MeliPayamak's integration catalog (/lab/) lists about 90 items, overwhelmingly WordPress, WooCommerce and Digits plugins built by third parties, plus legacy CMS modules (Joomla, PrestaShop 1.4–1.6, OpenCart, Magento, Drupal, PHP-Nuke, MyBB…), WHMCS, Spotplayer and n8n. The official WordPress.org plugin is stale (2018). The breadth comes from the Iranian plugin ecosystem supporting MeliPayamak as a default gateway.

### Cited Findings
- **Integration catalog (/lab/)**: about 90 items in categories for login/OTP, marketing/WooCommerce, forms, ticketing, booking, other CMS/billing and WordPress user panels. Highlights:
  - **Login/OTP:** Digits plus five Digits add-ons, Voorodak, Mobits, Pinova, OTINO, Mofa SMS, Ramzak, AniCode, JAY Login.
  - **WooCommerce marketing:** "Melipayamak Scheduled SMS" (labeled exclusive), Persian WooCommerce SMS ("Our suggestion"), the Novin plugins (abandoned cart, birthday, track order, referral), shipping plugins.
  - **Forms and booking:** Gravity Forms, Elementor, CF7 and WPForms; Bookly, Booknetic, Nobatplus.
  - **Ticketing:** TicketChi, Nirweb, Ticketino.
  - **Other software:** WHMCS notification and phone verification (exclusive), Spotplayer (exclusive), n8n.
  - **Legacy CMS modules:** Joomla 2.5/3, PrestaShop 1.4–1.6, OpenCart, Magento, Drupal, PHP-Nuke, DataLife Engine, MyBB, TomatoCart, Sharetronix.

  No desktop software, Android app, Excel add-in, Moodle, accounting or named CRM integration was listed — [Lab/plugins](https://www.melipayamak.com/lab/)
- The FAQ says MeliPayamak itself developed the free Digits, Gravity Forms SMS, Elementor SMS, Contact Form 7 and Spotplayer SMS plugins — [Lab/plugins](https://www.melipayamak.com/lab/)
- **WordPress.org**: the official `melipayamak` plugin has 200+ active installs, a 94 rating from 6 reviews, and was **last updated 2018-10-29**. `wp-sms` by VeronaLabs (7,000+ installs, last updated 2026-11-20) supports MeliPayamak. `jay-login-register` has 100 installs and `ez-login` 500 — [WordPress.org melipayamak](https://wordpress.org/plugins/melipayamak/); [wp-sms](https://wordpress.org/plugins/wp-sms/) (data from the WordPress.org plugins API, 2026-12-01)
- The changelog notes a DIGITS plugin update to 8.4.3 (Mehr 1403) — [Updates](https://www.melipayamak.com/updates/)
- Google Sheets and Google Calendar Apps Script integrations exist on GitHub — [GitHub org](https://github.com/Melipayamak)
- The homepage mentions CRM integration and marketing automation generically — [Homepage](https://www.melipayamak.com/)

### Inferences
- The moat is distribution: being the preset gateway in dozens of Persian WordPress plugins (Digits, Persian WooCommerce SMS, WP SMS) makes switching costly for merchants. A new entrant must get into these plugins' provider lists early.
- The weaknesses are the lack of native CRM, ERP and accounting connectors (Didar, Hamkaran, Sepidar) and of Zapier-style automation beyond n8n.

### Gaps
- No install counts are available for most Iranian plugins, which are sold via Zhaket/Rtl-theme, not WordPress.org.
- No Didar CRM, Vtiger, Moodle or Excel add-in integration was found. Absence is not proof that none exists.

## 6. Pricing (as of 2026-12-01 / 10 Azar 1405)

### Takeaway
MeliPayamak uses an annual panel fee in four tiers (189k / 359k / 649k / 1.49M Toman after heavy "discounts"), with per-SMS tariffs that fall by tier. Persian SMS costs about 161–305 Toman depending on line and tier, plus 10% VAT and 40 rials per SMS. Operator tariffs rose 20% in Tir 1405 and 40% in Aban 1405. Reseller packages cost 2–2.5M Toman with a 149 Toman per-SMS buy price.

### Cited Findings
- **Panel tiers** (one-year validity) — [Price page](https://www.melipayamak.com/price/)

| Tier | Price (struck-through list price) | Dedicated lines | Gift credit | Feature coverage | SMS rate on 998 line |
|---|---|---|---|---|---|
| اقتصادی | 189,000 | 1 | 20,000 | 40% | 225 |
| شرکتی | 359,000 (449,000) | 1 | 35,000 | 60% | 204 |
| تجاری | 649,000 (1,069,000) | 2 | 80,000 | 80% | 182 |
| حرفه‌ای | 1,490,000 (3,200,000) | 2 random + 1 selectable 1000 line | 150,000 | 100% | 161 |
| نمایندگی + سایت | 2,500,000 (3,500,000) | — | 200,000 | — | 149 |

- **Per-SMS tariffs** (Persian, 70 characters), in the order Economy / Business / Commercial / Professional:

| Line type | Econ. | Bus. | Com. | Pro. |
|---|---|---|---|---|
| 1000 and 9000 | 263 | 238 | 213 | 188 |
| 2000, 3000, 50001/9, 50002/4, 021 | 273 | 247 | 221 | 195 |
| 998 | 225 | 204 | 182 | 161 |
| 9999 | 305 | 276 | 247 | 218 |
| BTS | 236 | 214 | 191 | 169 |
| Live SMS (LBS) | 1,195 | 1,082 | 969 | 857 |
| Bale bulk message | 486 | 440 | 394 | 348 |
| Voice SMS (per 30-second pulse) | 465 | 421 | 377 | 333 |
| Shared service line (pattern/OTP) | 313 | 284 | 254 | 224 |
| International | from 0.1 USD | | | |

  10% VAT plus 40 rials per SMS are added. Panel prices include VAT — [Price page](https://www.melipayamak.com/price/)
- **Dedicated line purchase** (starting prices):

| Line | Starting price |
|---|---|
| 1000 (6–14 digits) | 120,000 |
| 3000 | 50,000 |
| 50001/50009 | 100,000 |
| 50002/50004 | 20,000 |
| 021/026 | 100,000 |
| 9000 (8 digits) | 2,500,000 |
| 9999 (10 digits) | 600,000 |
| 998 (10 digits) | 2,500,000 |
| 217000 | 600,000 |
| 2000 | price on inquiry |

  Gift lines are 14-digit 5000 and 3000 lines plus a selectable 1000 line — [Price page](https://www.melipayamak.com/price/)
- **Renewal and terms**: renewal is 20% off. Senders of more than 1M SMS a year are exempt from the annual fee. There are no lifetime panels and a 30-day refund guarantee applies — [Price page](https://www.melipayamak.com/price/); [Homepage](https://www.melipayamak.com/)
- **Tariff rises**: blog posts on the price page reference a 40% operator SMS tariff rise in Aban 1405 and a 20% rise in Tir 1405 — [Price page](https://www.melipayamak.com/price/)
- **Service-line page tariffs** ("from"): fixed lines 170, 998 149, 1000 174, 2000 182, 3000 181, 5000 172, 9000 174, 9999 202 — [Khadamati](https://www.melipayamak.com/khadamati/). These differ from the main price table (for example, 998 is 161 at the Pro tier), probably because the service page shows reseller or lowest-tier-after-discount figures. This conflict is unresolved.
- **Reseller packages**:
  - "Reseller" costs 2M (list price 2.8M) and "Reseller + Site" 2.5M (list price 3.5M), payable 50% upfront and the rest after one month.
  - The buy price is 149/SMS on the 998 line and 174 on 1000/9000. English SMS costs 4.5 times the Persian rate. Volume discounts start above 1M SMS a month.
  - Dedicated lines are discounted 10–20%.
  - Selling a sub-reseller license gives MeliPayamak 50% of that fee.
  - The page's example: an end-user price of 226 gives a 77 Toman/SMS margin.

  — [Reseller](https://www.melipayamak.com/reseller/)

### Inferences
- The "discounts" of 20–54% look permanent anchoring rather than true promotions. The page currently runs a Shab-e-Yalda campaign of "up to 50% off."
- OTP via the shared service line (224–313 Toman) costs more than advertising SMS on 998 lines. This is a pricing gap an OTP-focused entrant could attack, for example with cheaper per-OTP pricing and no annual fee.
- The annual fee combined with tiered per-SMS rates locks SMBs into higher tiers. Developer-only users still need at least the Economy plan for API access.

### Gaps
- English SMS pricing is not on the main price page; only the reseller page gives the 4.5x rule.
- No separate published OTP pricing appears for the Console "OTP enable" feature, and no per-pattern fee was found.
- Rightel/MCI/Irancell-specific price differences are not itemized; the tables are by line prefix, not operator.

## 7. Technology stack (confirmed evidence vs inference)

### Takeaway
MeliPayamak's surfaces run on different stacks:
- **Core panel and APIs:** a legacy Microsoft stack — ASP.NET WebForms (`MyLogin.aspx`, `__VIEWSTATE`), ASMX SOAP and ASP.NET Web API, behind blank `Server` headers, on Iranian datacenters (Asiatech).
- **Console:** Angular 18 on IIS 10.
- **Sign-up/ordering:** Laravel.
- **Marketing site:** WordPress (WPBakery + WP Rocket) on LiteSpeed.

### Cited Findings (direct probes on 2026-12-01 unless another source is named)
- **www.melipayamak.com** (185.120.222.167):
  - `server: LiteSpeed`
  - HTML contains `wp-content/themes/melipayamak`, the plugins `js_composer` (WPBakery), `wp-rocket` (generator "WP Rocket 3.20.2"), `seo-box` and `html5-audio-player`
  - generator "Powered by WPBakery Page Builder"
  - trackers: Google Tag Manager/gtag, Microsoft Clarity, Crisp chat

  — [www.melipayamak.com](https://www.melipayamak.com/)
- **login.melipayamak.com** (46.245.77.195):
  - redirects 302 to `/MyLogin.aspx?ReturnUrl=%2f` with `x-powered-by: ASP.NET`
  - page includes `__VIEWSTATE`, `WebResource.axd`, jQuery 3.2.1 and 3.3.1, Bootstrap, jquery-confirm and jquery.tmpl

  This is ASP.NET WebForms — [login.melipayamak.com](https://login.melipayamak.com/)
- **rest.payamak-panel.com and api.payamak-panel.com** (both 46.245.77.196):
  - ASP.NET Web API-style 405 error JSON; ASMX SOAP (`/post/send.asmx`, which redirects to `/Error.htm` on a bare GET)
  - blank `server:` header; HSTS preload, CSP, nosniff

  — [rest.payamak-panel.com](https://rest.payamak-panel.com/api/SendSMS/GetCredit); [api.payamak-panel.com](https://api.payamak-panel.com/post/send.asmx)
- **console.melipayamak.com** (85.198.11.3):
  - `server: Microsoft-IIS/10.0`
  - Angular SPA (`ng-version` "18.0.6" in `main-ZV2EE5AI.js`, `data-critters-container`, esbuild-hashed bundles)
  - Bootstrap 5 CSS variables
  - API base `https://console.melipayamak.com/api`

  — [console.melipayamak.com](https://console.melipayamak.com/)
- **sign.melipayamak.com** (79.127.127.20): sets a `laravel_session` cookie, so it is Laravel (PHP) — [sign.melipayamak.com](https://sign.melipayamak.com/)
- **Datacenter and IP history**: Asiatech datacenter added (Tir 1403). The old API IP 37.228.138.118 and the reseller A-record IP 37.228.138.115 were replaced by `api.payamak-panel.com` and a CNAME to `panel.payamak-panel.com` — [Updates](https://www.melipayamak.com/updates/)
- **Changelog stack hints**: panel template moved to Bootstrap 5 (1401), Bootstrap/Popper/JS upgraded (1403), console software and hardware upgraded (Bahman 1403), database optimization (Farvardin 1403) — [Updates](https://www.melipayamak.com/updates/)
- **SDK authorship**: SDKs are authored by "Melipayamak Team", "Ara Code It" and Amirhossein Mehrvarzi (trigger.ir), so SDK work is partly outsourced — [composer.json](https://github.com/Melipayamak/melipayamak-php/blob/master/composer.json)

### Inferences
- The core platform (payamak-panel.com) is very likely a .NET Framework 4.x monolith on Windows/IIS, given ASMX + WebForms + Web API 2 error text. Its database is likely SQL Server, but that is unconfirmed: there is no direct evidence of the DB.
- The newer surfaces (Angular 18 console, Laravel ordering) show incremental modernization at the edges, while the core remains legacy.
- The blank `server` header on the API hosts suggests a reverse proxy or header stripping in front of IIS.

### Gaps
- No job postings were found (a Jobinja search returned nothing relevant), so team stack, languages and DB cannot be confirmed from hiring data.
- CDN or anti-DDoS provider: no ArvanCloud or Cloudflare markers were seen in the homepage HTML. Hosting ASNs for the 46.245.77.x, 85.198.11.x and 185.120.222.x IPs were not resolved.

## 8. Company facts, scale, licenses, support, documentation quality

### Takeaway
MeliPayamak claims 15+ years of operation, 500,000+ subscribers and 10M+ SMS a day, with roughly 45–50 named staff in Tehran. The site does not publish its legal entity name, registration ID or a CRA license. Its only trust marks are Enamad (ID 239187) and a "Nasr" logo. Documentation is extensive (126 method pages, a 14-language sample-code claim) but fragmented and partly outdated.

### Cited Findings
- **Scale claims**: "+500,000" subscribers, "+10,000,000" SMS a day, "+300" indirect jobs, "+15" years; the founders "more than 15 years ago" — [About](https://www.melipayamak.com/about/)
- **Team**: Mostafa Rezaei is named "مدیر ملی پیامک و معاون اجرایی مدیرعامل". The CEO is not named. Team pages list about 45–50 staff — [About](https://www.melipayamak.com/about/)
- **Address and contact**: Tehran, فاطمی غربی، کوچه خزان، پلاک 2، طبقه 4. Phones are 021-63404 and 021-67498900; email info@melipayamak.com — [Homepage](https://www.melipayamak.com/); [About](https://www.melipayamak.com/about/)
- **Trust marks**: an Enamad seal (ID 239187) and a "Nasr" logo. No legal name is stated — [Homepage](https://www.melipayamak.com/)
- **Support hours**: phone support is Sat–Wed 08:00–22:00 with shorter Thu/Fri/holiday hours, plus ticketing — [API index](https://www.melipayamak.com/api/). The homepage claims "24/7" support, which conflicts with those posted hours — [Homepage](https://www.melipayamak.com/)
- **Other channels**: social channels on Telegram, Bale, Instagram, Aparat, LinkedIn and X; Crisp live chat on the site — [Homepage](https://www.melipayamak.com/); [Telegram](https://t.me/s/melipayamak)
- **Operator outage notices**: the Telegram channel posts operator disruptions, such as an MCI disruption where only 9000 and 998 lines were working, 3000-line delays and 9999 outages. It also once posted that phone support was suspended due to a power outage — [Telegram](https://t.me/s/melipayamak?before=1576)
- **Upstream aggregators**: service lines are routed through 998 (Shatel Mobile), fixed lines (Asanak), 1000 (Rahyab Rayaneh Gostar), 2000 (Atiepardaz), 3000 (Magfa), 50001 (Rahyab Payam Gostaran), 50004 (Armaghan Rah Talaei), 9000 (Asiatech) and 9999 (Samantel) — [Khadamati](https://www.melipayamak.com/khadamati/)
- **Regulation**: service-line conversion requires a commitment letter, a promissory note (سفته), a notarized signature and 100 consenting numbers, and takes 2 weeks to 6 months. Monthly unsubscribe notices are mandatory. Lines starting 3000 needed Shahkar identity verification (Mordad 1403) — [Khadamati](https://www.melipayamak.com/khadamati/); [Updates](https://www.melipayamak.com/updates/)
- **Documentation structure**: per-method pages at `/api/<slug>/` (about 126 methods), separate PDF docs for user management, phonebook, scheduled sends and regional sends, a Console page, a pattern guide and an error-code blog post (Aban 1405) — [API index](https://www.melipayamak.com/api/); [Features](https://www.melipayamak.com/features/)

### Inferences
- MeliPayamak is a reseller or aggregator-of-aggregators: it buys capacity from licensed SMS providers (Magfa, Asiatech, Rahyab, Shatel and others) rather than holding a primary CRA SMS license itself. This is inferred from the per-line operator list.
- The "15+ years" claim places its founding around 1389–1390 (≈ 2010–2011). Farapayamak's operator dates from 1386 (2007); see section 9.
- **Documentation quality**:
  - **Breadth:** high.
  - **Consistency:** low. Error codes appear as -110 on one page and 110 on another. REST endpoint names differ from documented method names (SendSimpleSMS2 vs `SendSMS/SendSMS`). Error codes live in a blog post rather than the reference.
  - **Machine-readable specs:** none — no OpenAPI and no changelog for 1404–1405.

### Gaps
- The legal entity name, national ID and registration date were not found on the site. The CRA permit status is unknown.
- The 500k subscribers and 10M SMS/day figures are self-reported and unverified.
- Independent review data is thin: searches surfaced mainly MeliPayamak's own pages and a Virgool comparison post, which could not be fetched (DNS failure).

## 9. Relationship to sister brands and white-label resellers (Farapayamak, payamak-panel.com)

### Takeaway
MeliPayamak's core panel and APIs live on the generic platform domain payamak-panel.com: login.melipayamak.com, payamak-panel.com, panel.payamak-panel.com and **panel.farapayamak.ir** all resolve to the same IP (46.245.77.195) and serve the same ASP.NET `/MyLogin.aspx` app. Farapayamak, operated by "شرکت دانش بنیان فراداده" since 1386, therefore runs on the same platform as MeliPayamak. All MeliPayamak resellers are white-labeled onto it through a CNAME to panel.payamak-panel.com. Which entity owns the platform is not publicly confirmed.

### Cited Findings
- Direct DNS and HTTP probes (2026-12-01):
  - `login.melipayamak.com`, `payamak-panel.com`, `www.payamak-panel.com`, `panel.payamak-panel.com` and `panel.farapayamak.ir` all resolve to **46.245.77.195**
  - `panel.farapayamak.ir` returns `302 /MyLogin.aspx?ReturnUrl=%2f` with `x-powered-by: ASP.NET`, identical to login.melipayamak.com
  - `rest.payamak-panel.com` and `api.payamak-panel.com` resolve to 46.245.77.196
  - `farapayamak.ir` (its WordPress marketing site, on Apache) resolves to 185.141.215.138

  — [panel.farapayamak.ir](https://panel.farapayamak.ir/); [login.melipayamak.com](https://login.melipayamak.com/); [payamak-panel.com](https://payamak-panel.com/)
- Farapayamak's site describes itself as a product of "شرکت دانش بنیان فراداده" that began operating in 1386 and links to panel.farapayamak.ir — [Farapayamak](https://farapayamak.ir/)
- A Virgool post (search snippet) says "فراپیامک اولین محصول نرم افزاری شرکت دانش بنیان فراداده است". A web search found no page explicitly linking "ملی پیامک" and "فراداده" — [Virgool snippet via search](https://virgool.io/@mroff.page1/%D8%A8%D9%87%D8%AA%D8%B1%DB%8C%D9%86-%D9%BE%D9%86%D9%84-%D9%BE%DB%8C%D8%A7%D9%85%DA%A9%DB%8C-%DA%86%DB%8C%D8%B3%D8%AA-%D9%85%D9%82%D8%B1%D9%88%D9%86-%D8%A8%D9%87-%D8%B5%D8%B1%D9%81%D9%87-%D8%A8%D8%A7-%D8%A8%D8%A7%D9%86%DA%A9-%D8%B4%D9%85%D8%A7%D8%B1%D9%87-%D8%B9%D8%A7%D9%84%DB%8C-txvdyj8ot31v)
- Reseller subdomains must use a CNAME to `panel.payamak-panel.com` instead of an A record to 37.228.138.115 (Khordad 1403) — [Updates](https://www.melipayamak.com/updates/)
- The reseller panel is shown under the reseller's brand: "هیچ نامی از ملی پیامک در آن وجود ندارد". The page's example subdomain is panel.textpayamak.ir. Resellers can sell sub-reseller licenses — [Reseller](https://www.melipayamak.com/reseller/)
- MeliPayamak's about page lists partners Novin, Portal, Didogram and Novin VoIP as "accompanying" sites, not subsidiaries — [About](https://www.melipayamak.com/about/)

### Inferences
- **High confidence:** Farapayamak and MeliPayamak share one hosted platform (same IP, same ASP.NET app, same payamak-panel.com API family).
- **Ownership:** Two readings fit the evidence: (a) both brands belong to the same group, possibly Faradadeh, or (b) one operates as a top-tier reseller of the other's platform.
- **Unconfirmed: which brand is the platform owner.** Faradadeh's 1386 start is earlier than MeliPayamak's "15+ years", which weakly suggests Faradadeh or Farapayamak built payamak-panel.com.
- Any Iranian SMS brand whose panel CNAMEs to panel.payamak-panel.com, or whose API docs point to `rest.payamak-panel.com` / `api.payamak-panel.com`, is effectively a MeliPayamak-platform reseller. The ecosystem is therefore larger than the MeliPayamak brand alone.

### Gaps
- No registry (rrk.ir) lookup or official statement ties MeliPayamak's legal entity to Faradadeh.
- I did not check Farapayamak's API docs for `payamak-panel.com` hosts. Its /webservice/ page HTML did not expose the API host.
- The full list of white-label resellers (for example, via reverse DNS or CNAME enumeration to panel.payamak-panel.com) was not compiled.

## 10. Strengths and weaknesses (evidence-based)

### Takeaway
MeliPayamak's advantages are breadth: features, targeting data, line inventory, reseller channel and plugin distribution, with claimed scale of 500k users and 10M SMS a day. Its disadvantages are a legacy .NET API with weak modern-API ergonomics and security hygiene, no webhooks, opaque limits, stale changelog and SDKs, an annual-fee pricing model, and relatively expensive OTP.

### Cited Findings
**Strengths**
- **Very broad feature set**: 80+ claimed features, including number banks by region, job, age, gender and postal code, map, BTS and LBS targeting, quizzes, contests, polls and auto-reply — [Homepage](https://www.melipayamak.com/); [Features](https://www.melipayamak.com/features/)
- **Broad API**: about 126 methods, including reseller and user management (38 methods), ticketing, voice/TTS, voice OTP and smart fallback sends — [API index](https://www.melipayamak.com/api/)
- **Large line inventory and routing**: nine-plus line types across about nine upstream aggregators, plus an international route — [Price page](https://www.melipayamak.com/price/); [Khadamati](https://www.melipayamak.com/khadamati/)
- **Mature reseller program**: white-label panels on custom domains, own payment gateway, own pricing, unlimited sub-users, sub-resellers and 2FA — [Reseller](https://www.melipayamak.com/reseller/); [Updates](https://www.melipayamak.com/updates/)
- **Plugin distribution**: about 90 integrations, the default gateway in many Persian WP and WooCommerce plugins, and support in WP SMS (7,000+ installs) — [Lab](https://www.melipayamak.com/lab/); [wp-sms](https://wordpress.org/plugins/wp-sms/)
- **Most-used Iranian PHP SMS SDK by downloads**: `melipayamak/php` has about 128.5k total downloads and about 7k monthly — [Packagist](https://packagist.org/packages/melipayamak/php)
- **Security hardening**: API keys, IP allow-list, IP blocking after failed attempts, 2FA (SMS/Google Authenticator) and HSTS on the API — [Error list](https://www.melipayamak.com/blog/posts/list-of-message-webservice-errors/); [Updates](https://www.melipayamak.com/updates/)
- **Refund guarantee**: 30 days, plus refunds of undelivered-to-network messages on all lines — [Homepage](https://www.melipayamak.com/); [Khadamati](https://www.melipayamak.com/khadamati/)

**Weaknesses**
- **No webhooks**: no DLR or inbound-SMS webhooks are documented; delivery is pull-only via GetDelivery* — [GetDelivery2](https://www.melipayamak.com/api/getdelivery2/)
- **Credentials in URLs and bodies**: the API key sits in the URL path on the Console API, and username/password go in query strings on the HTTP-GET API — [console bundle](https://console.melipayamak.com/); [SendSimpleSMS2](https://www.melipayamak.com/api/sendsimplesms2/)
- **SDK security**: the PHP SDK disables TLS verification and uses http:// for several SOAP endpoints. The Node SDK depends on a vulnerable `soap` version (open issue since 2023) — [SmsRest.php](https://github.com/Melipayamak/melipayamak-php/blob/master/src/SmsRest.php); [node issues](https://github.com/Melipayamak/melipayamak-node/issues)
- **Opaque limits**: daily, volume and hourly limits exist but are not quantified. Pattern/OTP accepts one recipient per request — [Error list](https://www.melipayamak.com/blog/posts/list-of-message-webservice-errors/); [Pattern blog](https://www.melipayamak.com/blog/posts/sms-with-pattern-mode/)
- **Fragmented API surface**: SOAP, HTTP-GET, payamak-panel REST and Console REST coexist, with inconsistent naming and codes (110 vs -110) and methods numbered 2/3/4 — [API index](https://www.melipayamak.com/api/); [SendSimpleSMS2](https://www.melipayamak.com/api/sendsimplesms2/)
- **Stale assets**:
  - the changelog has no 1404–1405 entries
  - the official WordPress.org plugin was last updated in 2018
  - the SDKs were untouched from about 2020 until Nov 2026

  — [Updates](https://www.melipayamak.com/updates/); [WP plugin](https://wordpress.org/plugins/melipayamak/); [GitHub](https://github.com/Melipayamak)
- **Pricing friction**: the annual panel fee is required even for API-only use (minimum Economy). Shared service-line OTP costs 224–313 Toman, against 161–225 for 998 advertising SMS. The "discount" anchoring is aggressive — [Price page](https://www.melipayamak.com/price/); [Console blog](https://www.melipayamak.com/blog/posts/melipayamak-console/)
- **Slow onboarding**: service-line conversion takes 2 weeks to 6 months and needs a promissory note and a notarized signature. Pattern approval has no stated SLA — [Khadamati](https://www.melipayamak.com/khadamati/); [Pattern blog](https://www.melipayamak.com/blog/posts/sms-with-pattern-mode/)
- **Upstream reliability**: the company itself announces outages and delays on specific lines and operators, and phone support has had outages — [Telegram](https://t.me/s/melipayamak?before=1576)
- **Inconsistent support claims**: the site says "24/7", but posted phone hours are Sat–Wed 8–22 — [Homepage](https://www.melipayamak.com/); [API index](https://www.melipayamak.com/api/)

### Inferences
**Opportunities for a new entrant (tekmaPayamak)**
1. A developer-first OTP/transactional API that MeliPayamak lacks:
   - Bearer-token auth
   - webhooks for DLR and inbound SMS
   - idempotency keys
   - batch OTP
   - an OpenAPI spec
   - published rate limits
   - typed SDKs with TLS verification on
2. Usage-based pricing with no annual panel fee, and cheaper per-OTP rates.
3. Transparent SLAs for pattern approval and a live status page; MeliPayamak relies on Telegram notices.
4. Modern integrations (CRM, ERP and accounting connectors, n8n, Zapier-like automation).
5. Early placement in Digits, Persian WooCommerce SMS and WP SMS provider lists, because that distribution is MeliPayamak's moat.

**Hard to match quickly**: line inventory across about nine aggregators, number-bank and BTS/LBS targeting data, the 500k-user base and the reseller network.

### Gaps
- No systematic third-party user reviews were found (Persian forums, Google Maps reviews, Trustpilot-like sites), so complaint frequency cannot be quantified.
- Delivery-rate and latency benchmarks against competitors (Kavenegar, Faraz SMS, SMS.ir) were not found.
