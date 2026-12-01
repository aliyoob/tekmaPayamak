# Kavenegar (کاوه‌نگار): competitor profile

Research date: 2026-12-01 (1405/09/10). Unless a finding says otherwise, every kavenegar.com page, API probe, console bundle and package-registry figure was fetched on that date. Wayback snapshots are labelled with their own dates. "Console bundle" means the production JavaScript chunks served by https://console.kavenegar.com/membership/signup, downloaded and grepped on 2026-12-01. Route names come from that code. What a route does is inferred from its name unless a public page confirms it.

## 1. Product catalog: what does Kavenegar sell, and what is new in 2025–2026?

### Takeaway
Kavenegar presents itself as a developer-first CPaaS ("سرویسی برای توسعه دهندگان"). Its core is an SMS REST/SOAP API with dedicated lines on the 1000/2000/3000/9000/998 prefixes. Around that it sells:
- template-based OTP ("Lookup"/Verify) with SMS-to-voice fallback;
- TTS voice calls;
- international SMS to 148 countries;
- a reseller/white-label layer;
- an SMS lottery system;
- web push.

New in 2025–2026: "domestic messenger" lines (پیام‌رسان داخلی) that can carry images and video, template management over the API, line blocklist APIs, voice campaigns, smart campaigns, a link shortener, location-based SMS (LBS) tariffs, and a webhook manager.

### Cited Findings
- The homepage nav lists three service families: SMS service (سرویس پیامک), web push (سرویس وب پوش) and verification/OTP (سرویس اعتبار سنجی). It also links tariffs for "Standard / Advanced / Super-Advanced" plans and dedicated-number pricing, captioned "رهیاب، آتیه، مگفا، آسانک" (the upstream line providers). — [kavenegar.com](https://kavenegar.com/)
- Verification/OTP service: templates are defined once in the panel and then called through Lookup with receptor + token. Kavenegar picks "the best domestic or foreign prefix" on its own. It promises delivery in under 1 minute. It sends through its own *service* (خدماتی) lines, so the message reaches the roughly 70% of Iranian subscribers who block advertising SMS. If all SMS routes fail, it falls back to an automatic voice call. It covers 148 countries and can verify landlines by TTS voice. — [kavenegar.com/sms/verification](https://kavenegar.com/sms/verification)
- Voice-call service (تماس صوتی): TTS through the `maketts` method, billed per second for connected calls only. Busy or no-answer calls are retried within 50 seconds. It works with landlines and returns delivery receipts. — [kavenegar.com/services/call](https://kavenegar.com/services/call)
- Web push service:
  - PWA support, a customizable soft prompt, and Chrome, Safari, Firefox, Opera and Edge.
  - Geolocation-targeted pushes.
  - An event-driven SDK for Next.js, Vue and Angular.
  - A campaign manager with CTA buttons and CTR reports.
  - Free "up to 1000 recipients".
  - [kavenegar.com/services/webpush](https://kavenegar.com/services/webpush)
- International SMS reaches 148 countries, and dedicated lines can be bought in Europe and America. The FAQ says 146 countries, an internal inconsistency. — [kavenegar.com](https://kavenegar.com/); [FAQ](https://kavenegar.com/%D8%B3%D9%88%D8%A7%D9%84%D8%A7%D8%AA_%D9%85%D8%AA%D8%AF%D8%A7%D9%88%D9%84.html)
- SMS lottery and festival system (سامانه قرعه‌کشی):
  - Generates unguessable codes and exports them to Excel for printing.
  - Processes inbound codes, assigns a serial row number, and is built to satisfy IRIB and prosecutor-supervision rules.
  - Includes a smart poll module, loyalty scoring, and city/province/postal-code targeting.
  - Can run on a dedicated server.
  - Named clients: Kalleh, Mihan, Dorna/Dragee, Kourosh Mall, Filmnet, Rooz ice cream, Khatereh rice, Iran Knauf.
  - [kavenegar.com/lottery-by-sms.html](https://kavenegar.com/lottery-by-sms.html)
- Custom SMS modules: the lottery system, a warranty-registration-by-SMS app, and CMS plugins. — [kavenegar.com/sms-send-module.html](https://kavenegar.com/sms-send-module.html)
- Reseller / white label (نمایندگی، مدیریت مشتریان):
  - Unlimited sub-users, each with its own API key, lines and tariff.
  - The panel runs on the reseller's own domain with their logo, with no Kavenegar branding.
  - The payment callback can point to the reseller's URL.
  - Stepped or fixed charge structures and per-user expiry/licence fees.
  - 10–20% discount on line purchases, with margin credited to the reseller on each customer top-up.
  - [kavenegar.com/solutions/customers](https://kavenegar.com/solutions/customers)
- New domestic-messenger channel:
  - The REST docs define "خطوط پیام رسان داخلی" (domestic messenger lines). Text can run to 4,000 characters, against 1,800 on other lines.
  - A `mediaid` parameter on send/sendarray accepts media uploaded through the new Media API: jpeg/gif up to 10 MB, mp4 up to 20 MB and 60 s.
  - Media unused for 30 days is auto-deleted, and media must pass a review status before use.
  - [kavenegar.com/rest.html](https://kavenegar.com/rest.html)
- The console bundle contains routes for:
  - messenger lines: `/lines/local-messenger`, `/lines/local-messenger/wizard`, and tariffs `/finance/general-tariff/localmessenger` and `/finance/general-tariff/lbs` (location-based SMS);
  - campaigns: `/voice-campaign/create`, `/smart-campaigns/create`;
  - push: `/push-hub`, `/pushnotification/campaign/...`;
  - links: `/advanced-facilities/shortener-link`, `/shortenersubdomain`.
  - Source: console.kavenegar.com JS bundle ([console](https://console.kavenegar.com/membership/signup))
- Kavenegar Call, an in-app calling SDK for Android, iOS and JS, existed. The GitHub repos `call-android-sample`, `call-ios-sdk`, `call-js-sample` and `call-test-web-app` were last pushed 2019–2021. — [github.com/kavenegar](https://github.com/kavenegar)
- Sister product: Netnegar (نت‌نگار), an uptime-monitoring service that alerts by SMS or voice when you have no internet. It is linked from the homepage footer and brands status.kavenegar.com. — [kavenegar.com](https://kavenegar.com/); [netnegar.io](https://netnegar.io)
- Changelog in the REST docs: `CountPostalCode` and `SendByPostalCode` were removed from the API. Postal-code sending survives only in the panel (`/sends/postal-code`). — [kavenegar.com/rest.html](https://kavenegar.com/rest.html); console bundle

### Inferences
- The upstream providers named in the nav (Rahyab, Atieh, Magfa, Asanak) suggest Kavenegar aggregates several licensed operators/"سرشماره" holders rather than owning an operator license. Mapping each prefix to a provider is not confirmed.
- Kavenegar is spreading from SMS-only into omnichannel: messenger + media, push, voice campaigns, LBS. A startup should expect "messenger lines with media" to become table stakes.
- SMPP is never mentioned on any public page, in the docs, or in the console bundle (0 hits). It is probably not offered to the public.

### Gaps
- The docs never name which domestic messengers the messenger lines use (Bale, Eitaa, Rubika, Soroush, iGap).
- Short codes (e.g., 4–6 digit operator short codes) and email: no evidence either is offered.
- No product-level launch dates for messenger lines, LBS or smart campaigns. These are only visible as new docs sections (marked "جدید") and console routes.

## 2. Web panel (console.kavenegar.com) features

### Takeaway
The console is a modern Next.js app. Route names show a broad panel:
- sending: fast, group, Excel, area/city/postal-code, international, periodic, test;
- contacts: groups plus a "number bank" (smsbank);
- inbox/outbox archives and rich reports;
- auto-reply "answer line" (منشی), duplicate shield, anti-bombard protection, link shortener;
- webhooks with logs and API error logs;
- verification templates;
- security: 2FA by SMS and third-party authenticator apps, MFA recovery, IP whitelist, login SMS alerts;
- departments and access levels, an audit log;
- a full reseller back-office with tariffs, profit reports and white-label domain verification;
- push and voice campaigns, KYC flows, tickets.

### Cited Findings
- Sending routes: `/sends/fast`, `/sends/group`, `/sends/excel`, `/sends/area`, `/sends/city`, `/sends/postal-code`, `/sends/international`, `/sends/periodic`, `/sends/test`, `/send/voice`, `/send/voice/preview`, `/voice-campaign/create`, `/smart-campaigns/create`. — console bundle ([console.kavenegar.com](https://console.kavenegar.com/membership/signup))
- Contacts and number bank: `/contact-management/groups`, `/contact-management/groups/subscribe`, `/contact-management/smsbank`, `/contact-management/smsbank/subscribe`, `/smsbanks`, plus the env var `NEXT_PUBLIC_MAXIMUM_BATCH_NUMBER_ADD_IN_CONTACTS`. — console bundle
- Messages: `/messages/sent`, `/messages/received`, and `/archived` variants of both. — console bundle
- Reports:
  - `/reports/aggregate`, `/reports/detail` broken down by cashback, receptor operator, sender line, send method and text language;
  - `/reports/group`, `/reports/inbox`, `/reports/outbox`, `/reports/monthly`, `/reports/periodic`, `/reports/statistics/daily|monthly`;
  - tag reports;
  - refund reports (`/send-report/refund`);
  - shortener click-trails "by state" (`/download/report/shortener/clicktrails-by-state`).
  - UI strings: "the report period cannot exceed 10 days"; "report file unavailable after 3 months".
  - Source: console bundle
- Advanced facilities:
  - `/advanced-facilities/answer-line`: auto-reply line with `/answerline/contact-group` and `/answerline/dry-run`;
  - `/advanced-facilities/duplicate-detector`, with UI copy "5% saving on duplicate SMS and calls with Kavenegar's Repeat Shield (سپر تکرار)";
  - `/advanced-facilities/sms-bombard` and `/bombard-protection`;
  - `/advanced-facilities/notification-center` (`/notifcenter/users/channels`);
  - `/advanced-facilities/templates`;
  - `/advanced-facilities/web-engage-report`.
  - Source: console bundle
- The pricing page lists an "SMS secretary with structure, keyword and action definitions" (منشی پیامکی با قابلیت تعریف ساختار و کلیدواژه و عملیات). This is keyword auto-reply. — [kavenegar.com/pricing.html](https://kavenegar.com/pricing.html)
- Developer area: `/developers/web-hooks`, `/developers/web-hooks/create`, `/developers/web-hooks/logs`, `/developers/web-services`, `/developers/web-services/issues`, `/developers/extensions`. UI copy: "configure and customize webhooks to learn quickly and precisely about send status and received messages". — console bundle
- The REST docs say per-line Status Callback URL and Receive Callback URL settings exist, with GET or POST, configured under line settings. — [kavenegar.com/rest.html](https://kavenegar.com/rest.html); [FAQ](https://kavenegar.com/%D8%B3%D9%88%D8%A7%D9%84%D8%A7%D8%AA_%D9%85%D8%AA%D8%AF%D8%A7%D9%88%D9%84.html)
- Security routes: `/setting/2fa/sms/activate`, `/setting/2fa/third-party/activate` (an authenticator app), `/membership/mfa-setup`, `/membership/mfa-recovery`, `/membership/two-step-verification`, `/setting/ip-whitelist`, `/setting/security/ip-whitelist`, `/setting/login/sms-alert/activate`, `/setting/login-security`. Signup uses Google reCAPTCHA. Password rules require at least 8 characters, upper- and lowercase, and a special character. — console bundle
- The REST docs say Select, SelectOutbox, LatestOutbox and international sending require an IP to be registered under security settings (error 407). — [kavenegar.com/rest.html](https://kavenegar.com/rest.html)
- Organisation features: departments with access levels ("امکان تعریف و مدیریت دپارتمان‌های مختلف با سطوح دسترسی"), `/useractivity` with `/useractivity/details`, `/permissions`. The pricing page lists "مدیریت دپارتمان‌ها و تعیین سطح دسترسی". — console bundle; [pricing](https://kavenegar.com/pricing.html)
- Tapsi's customer-experience manager is quoted praising "multiple users with configurable access levels". — [kavenegar.com](https://kavenegar.com/)
- Reseller back-office:
  - customers: `/customers/create`, `/customers/list`;
  - tariffs: `/customers/tariff/add-per-cp`, `/customers/tariff/add-based-on-plan`, `/customers/tariff/setdefault`;
  - white label: `/customers/domain-verifing`, `/customers/parential-domain`;
  - security: `/customers/ipsec/limitations`, `/customers/security-settings`;
  - reports: `/customers/reports/profit/export`, `/resellerprofit/profit/excel`;
  - support and money: `/customers/tickets`, `/customers/transactions`.
  - UI copy: "login to your account is only possible from the domain shown".
  - Source: console bundle
- Lines and KYC:
  - lines: `/lines/buy/available-by-filter`, `/lines/unassigned`, `/lines/insert-link` (link-in-message permission), `/lines/authenticate-person`;
  - KYC: `/account/authenticate-person/otp/submit`, `/account/convert_zipcode_to_address`, `/account/generate-docs`;
  - guides: `/support/guide/convert-line` (convert to service line).
  - UI copy: "to buy more than one dedicated line you must upgrade your plan"; "more than 3 lines in reserved state, cannot buy a new line".
  - Source: console bundle
- Verification templates: `/verification`, `/verification/create`, `/verification/history`, `/verification/v2`. — console bundle
- Finance: `/finance/invoices`, `/finance/pre-invoices`, `/payment/offline`, `/finance/chargeback-report`, `/purchase/subscription`, `/purchase/credit-charge`, `/purchase/buy-line`, `/finance/general-tariff/sms|voice|localmessenger|lbs`. — console bundle
- Misc: `/speed-probe`, `/support/tickets/create`, `/support/news`, a navigation guide, and `/account/service/trial-premium`. UI copy: "free activation of a trial Advanced service". — console bundle
- Pricing-page plan matrix rows: REST and SOAP; receive callback; status callback; backup line on outage; international lines; priority sending; verification + 148 countries; voice; API request log; groups and smart Excel sending; free CMS modules; SMS secretary; multiple dedicated lines; auto-resend of undelivered SMS (1 retry); reseller with custom domain; departments; support (office hours vs full-time). — [kavenegar.com/pricing.html](https://kavenegar.com/pricing.html)

### Inferences
- "smsbank" = بانک شماره, a database of numbers targeted by region or job. Area, city and postal-code sends plus the LBS tariff point to geo-targeted bulk via operator databases.
- The panel is enterprise-oriented: departments, audit log, MFA, IP allowlists, white-label. It is weaker on SMB marketing gimmicks. No birthday/occasion or contest routes were found in the initial bundle.
- Route names are evidence that a feature exists, not of how good it is.

### Gaps
- Birthday/occasion SMS, polls/contests (outside the bespoke lottery product), and keyword-based contests in the self-serve panel: not confirmed. Only the initial JS chunks were inspected, and lazy-loaded chunks may hold more.
- No public screenshots or UX review of the console were found.

## 3. API: protocols, endpoints, auth, limits, error codes, DLRs, and design quality

### Takeaway
- Protocols: REST v1 (JSON or XML by URL suffix) plus a legacy SOAP endpoint (ASMX). No SMPP.
- Auth: the API key sits in the URL path.
- Surface: broad. Send, sendarray, three status variants, select/outbox, cancel, inbox (with paging), blocklist CRUD, Lookup/Verify, template CRUD, TTS, account info/config, media, plus a separate reseller "client" API.
- Strengths: idempotency through `localid`, a debug mode, API request logs, webhooks for DLR and inbound.
- Design: dated against Twilio-style standards. The key is in the URL, plain HTTP is still served, GET is allowed for state changes, HTTP codes are overloaded with business meanings, messages are Persian-only, there are no documented rate-limit numbers or headers, and retention/query windows are very short.

### Cited Findings
- Endpoint pattern: `https://api.kavenegar.com/v1/{API-KEY}/{Scope}/{MethodName}.{json|xml}`. Auth is "توسط رشته API-KEY" (by the API-KEY string). GET or POST are both accepted. — [kavenegar.com/rest.html](https://kavenegar.com/rest.html)
- Probe on 2026-12-01: `http://api.kavenegar.com/v1/TESTKEY/utils/getdate.json` over plain HTTP returned an application-level `403` JSON response with no redirect to HTTPS, so cleartext requests reach the app. HTTPS responses carry no `Server` header and no rate-limit headers. `getdate` returned a Jalali `datetime` ("1405/09/10 01:21:40 ب.ظ"), while the docs example shows Gregorian. — live probe of [api.kavenegar.com](https://api.kavenegar.com/v1/0/utils/getdate.json)
- Response envelope: `{"return":{"status":200,"message":"تایید شد"},"entries":...}`. The status also goes into the HTTP status code. Paged methods add `metadata` with string-typed counts (e.g. `"totalcount":"2"`). — [kavenegar.com/rest.html](https://kavenegar.com/rest.html)

**SMS methods** ([kavenegar.com/rest.html](https://kavenegar.com/rest.html)):

| Method | Endpoint | Parameters | Limits and notes |
|---|---|---|---|
| send | `sms/send.json` | `receptor` (comma list), `message`, `sender`, `date` (unix, for scheduling), `type` (flash etc., 3000 lines only), `localid`, `hide`, `tag`, `policy` (named "send flow"), `mediaid` | Max 200 receptors per call |
| sendarray | `sms/sendarray.json` | JSON arrays of receptor/sender/message | POST only, max 200 |
| status | `sms/status.json` | `messageid` | Max 500 IDs; only the last 48 h, after which status=100 |
| statuslocalmessageid | `sms/statuslocalmessageid.json` | `localid` | Only the last 12 h |
| statusbyreceptor | `sms/statusbyreceptor.json` | receptor | Max 1-day window |
| select | `sms/select.json` | `messageid` | Needs IP whitelisting |
| selectoutbox | `sms/selectoutbox.json` | date range | 1-day window, start no older than about 3–4 days, max 500 rows, "pagination coming soon"; needs IP whitelisting |
| latestoutbox | `sms/latestoutbox.json` | `pagesize` | Max 500; needs IP whitelisting |
| countoutbox | `sms/countoutbox.json` | dates, `status` | — |
| cancel | `sms/cancel.json` | `messageid` | Scheduled messages only; max 500; refunded |
| receive | `sms/receive.json` | `linenumber`, `isread` | 100 per call |
| inboxpaged | `sms/inboxpaged.json` | `linenumber`, `isread`, dates, page | 200 per page, 2-day window |
| countinbox | `sms/countinbox.json` | dates, line, `isread` | Up to 60 days back |

**Other method families:**

| Family | Endpoints | Details |
|---|---|---|
| Blocklist | `line/blocked/list.json`, `line/blocked/add.json`, `line/blocked/exists.json`, `line/blocked/remove.json` | Remove uses HTTP DELETE, 50 per call. Numbers blocked by the operator ("لغو ۱۱") cannot be removed. Block reasons: API / panel / cancel-11 / admin. — [rest.html](https://kavenegar.com/rest.html) |
| Lookup (OTP) | `verify/lookup.json` | `receptor`, `token`, `token2`, `token3`, `token10` (up to 5 spaces), `token20` (up to 8 spaces), `template`, `type=sms\|call`, `tag`. Tokens max 100 characters. Requires the Advanced service (error 426). Lookup messages "have the highest priority and none are filtered". A landline receptor auto-switches to a call, and call mode needs a numeric token. Template-related errors: 424, 428, 431, 432. — [rest.html](https://kavenegar.com/rest.html) |
| Template management (new) | `verify/templatelist`, `clonetemplate`, `addtemplate`, `updatetemplate`, `gettemplate`, `deletetemplate` | Fields: `sourceType` (website/app), `sendMethod` (SMS/voice), `fallBackMethod` (system/SMS/voice/disabled), primary and secondary line, `switchTTL` 1–5, `approvalStatus` (Rejected/PendingReview/Approved). Resellers can act on sub-accounts through `apiKey`/`localId`. — [rest.html](https://kavenegar.com/rest.html) |
| Voice | `call/maketts.json` | `receptor`, `message`, `date`, `localid`, `repeat` (0–5 retries every 3 min, "currently disabled"), `tag` — [rest.html](https://kavenegar.com/rest.html) |
| Account | `account/info.json`, `account/config.json` | Info returns `remaincredit` in rial, `expiredate`, and `type` master/child. Config takes `apilogs` (justfaults/enabled/disabled), `debugmode` (sends nothing; messages get "canceled" status), `defaultsender`, `mincreditalarm`, `resendfailed`. Config is settable through GET. — [rest.html](https://kavenegar.com/rest.html) |
| Media (new) | `media/upload` (multipart POST), `media/list`, `media/get`, `media/delete` | Error codes 800–813, e.g. 813 "no media on non-messenger lines". — [rest.html](https://kavenegar.com/rest.html) |
| Reseller "client" API | `/v1/{MasterAPI-KEY}/client/add`, `update`, `fetch`, `fetchbylocalid`, `chargecredit`, `setstatus`, `renewkey`, `list` | Documented as REST only, "for high-transaction customers". The doc's examples use `http://`. — [kavenegar.com/customers.html](https://kavenegar.com/customers.html) |
| Utility | `utils/getdate.json` | Server time — [rest.html](https://kavenegar.com/rest.html) |

- SOAP: `http://api.kavenegar.com/soap/v1.asmx?WSDL`. Live WSDL operations: SendSimple, SendArray, GetStatus, Receive and RemainCredit, each in a `ByApikey` and a `ByLoginInfo` (username/password) variant. The WSDL uses Microsoft schema namespaces. — [kavenegar.com/soap.html](https://kavenegar.com/soap.html); [WSDL](https://api.kavenegar.com/soap/v1.asmx?WSDL)
- Message-length rules: one part is 140 bytes, which the docs equate to 70 Persian characters or "140 Latin characters". The docs give 67 Persian or 153 Latin characters per part in multipart messages. The single-part Latin figure is internally inconsistent: GSM-7 allows 160, and 153 per part implies 160. Maximum total 1,800 characters (4,000 on messenger lines). The docs say "Persian SMS are cheaper than Latin". — [kavenegar.com/rest.html](https://kavenegar.com/rest.html)
- Return codes:

  | Code | Meaning |
  |---|---|
  | 400 | Incomplete parameters |
  | 401 | Account disabled |
  | 402 | Operation failed |
  | 403 | Invalid API key |
  | 404 | Unknown method |
  | 405 | Wrong GET/POST |
  | 406 | Empty required parameter |
  | 407 | Access denied / IP not set |
  | 409 | Server busy, retry |
  | 411 | Invalid receptor |
  | 412 | Invalid sender |
  | 413 | Empty or too-long message |
  | 414 | Too many records |
  | 415 | — |
  | 416 | Source IP does not match settings |
  | 417 | Bad date |
  | 418 | Insufficient credit |
  | 419 | Array length mismatch |
  | 420 | Links in text restricted |
  | 422 | Bad characters |
  | 424 | Template not found |
  | 426 | Requires Advanced |
  | 427 | Line requires access |
  | 428 | Call not possible |
  | 429 | IP restricted |
  | 431 | Bad token structure |
  | 432 | Token param missing |
  | 451 | Too many calls in time window, IP restricted |
  | 501 | Test SMS only to account owner |
  | 607 | Bad tag |

  Source: [rest.html](https://kavenegar.com/rest.html)
- Delivery statuses: 1 queued, 2 scheduled, 4/5 sent to telecom, 6 failed, 10 delivered, 11 undelivered, 13 canceled (refunded), 14 blocked by recipient (refunded), 100 invalid ID. — [rest.html](https://kavenegar.com/rest.html)
- Cancel/undelivery reason codes include 30–32, a "Repeat shield" rule at account, line or template level, and 33, an "attack shield". — [rest.html](https://kavenegar.com/rest.html)
- Duplicate protection: `localid` makes a send idempotent. If the localid already exists, no new record is created and the old record is returned. This is presented as the fix for 408 timeout retries. — [kavenegar.com/webservice-solutions.html](https://kavenegar.com/webservice-solutions.html)
- Rate limits are not numerically documented. Only 429 and 451 exist ("فراخوانی بیش از حد در بازه زمانی مشخص IP محدود شده", i.e. too many calls in a set window, IP restricted). The docs encourage multi-threaded calls to raise throughput ("Per Request" limits only). — [rest.html](https://kavenegar.com/rest.html)
- A marketing page claims "HTTP Basic Auth and SSL", but the REST docs authenticate only by the key in the URL path. — [webservice-solutions.html](https://kavenegar.com/webservice-solutions.html) contradicted by [rest.html](https://kavenegar.com/rest.html)
- The FAQ says the API key does not expire but is invalidated when regenerated. Multiple API keys with different per-SMS tariffs can exist, and child keys can be disabled through the API. — [FAQ](https://kavenegar.com/%D8%B3%D9%88%D8%A7%D9%84%D8%A7%D8%AA_%D9%85%D8%AA%D8%AF%D8%A7%D9%88%D9%84.html)

### Inferences
API design quality compared with modern standards such as Twilio:
- **Key in URL path, and HTTP accepted.** Keys leak into proxy, server and browser logs. Twilio uses HTTP Basic or API-key headers over TLS only.
- **GET allowed for sends and config writes.** This is non-idempotent, cache-unsafe and CSRF-prone.
- **HTTP status codes overloaded with business errors** (418 for credit, 409 for busy). Persian-only error text and type mistakes in the docs (`message` typed "Integer") hurt international and SDK ergonomics.
- **Single v1 version for 10+ years.** Changes are additive or break in place (e.g. pagesize lowered from 500 to 200, postal-code methods removed), with no versioned deprecation path.
- **Short look-back windows** (48 h status, 12 h localid, 1-day outbox window), so integrators must use webhooks or store everything themselves.

Real positives:
- localid idempotency;
- debug mode;
- request logs;
- template CRUD over API (with fallback settings);
- blocklist management;
- reseller sub-account API;
- XML or JSON.

A newcomer could differentiate with:
- header-based auth with scoped keys;
- an OpenAPI spec;
- signed webhooks;
- documented rate-limit headers;
- cursor pagination;
- English errors with stable string codes;
- longer DLR retention;
- SMPP for aggregators.

### Gaps
- Webhook payload format, signing or verification, and retry policy are not publicly documented. Only the URL plus GET/POST setting is described.
- No OpenAPI/Swagger spec is published (none found). Actual throughput (TPS) limits are not published.

## 4. SDKs and packages: languages, registries, adoption, maintenance

### Takeaway
Kavenegar has the widest official SDK footprint among Iranian SMS providers that this research saw: 54 GitHub repos covering PHP, Laravel, Python, Node, Go, C#/.NET, Java, Ruby, C++, Elixir, Delphi, VB and Yii2.

Adoption is real: PHP about 718k Packagist installs, Laravel about 398k, NuGet about 343k across the two main packages, npm about 88k a year, PyPI about 10.6k a month.

Maintenance is uneven. A v2 refresh landed in 2026 for PHP, .NET and Java. Python has not had a PyPI release since 2018, Node's last release was in 2022, Go has no tags, Ruby is unpublished, and most repos carry no license.

### Cited Findings
- The GitHub org has 54 repos, one of them archived. Stars and last push by repo:

  | Repo | Stars | Last push |
  |---|---|---|
  | kavenegar-python | 128 | 2025-11-10 |
  | kavenegar-laravel | 86 | 2024-03-26 |
  | kavenegar-php | 68 | 2026-10-13 |
  | kavenegar-node | 65 | 2022-03-12 |
  | kavenegar-go | 58 | 2024-02-05 |
  | kavenegar-dotnet | 34 | 2026-09-07 |
  | kavenegar-java | 14 | 2026-10-11 |
  | kavenegar-laravel-notification | 11 | 2019-03-01 |
  | Kavenegar.Core (C#) | 6 | 2023-05-17 |
  | kavenegar-ruby | 2 | 2019-12-08 |
  | kavenegar-cpp | — | 2019 |
  | kavenegar-elixir | — | 2016 |
  | kavenegar-delphi | — | 2022 |
  | kavenegar-vb6 | — | 2017 |
  | kavenegar-yii2 | — | 2016 |

  Source: [GitHub API, org kavenegar](https://api.github.com/orgs/kavenegar/repos); [github.com/kavenegar](https://github.com/kavenegar)
- Open issues: PHP 15, Laravel 13, Python 7, .NET 6, Node 4, Java 4. Only Laravel declares a license (MIT). — GitHub API ([kavenegar-php](https://github.com/kavenegar/kavenegar-php), [kavenegar-laravel](https://github.com/kavenegar/kavenegar-laravel))
- PHP `kavenegar/php`: 717,878 total downloads, 20,881 per month, latest v2.1.0 (2026-10-13). The v2 README advertises DTO request objects (`SendRequest`, `TemplateDto`) and compatibility "down to PHP 5.4". — [packagist.org/packages/kavenegar/php](https://packagist.org/packages/kavenegar/php); [kavenegar-php README](https://github.com/kavenegar/kavenegar-php)
- Laravel `kavenegar/laravel`: 397,835 total, 12,303 per month, v1.3.8 (2024-03-26, Laravel 11 support). `kavenegar/laravel-notification`: 41,482 total, last updated 2019. — [Packagist laravel](https://packagist.org/packages/kavenegar/laravel); [laravel-notification](https://packagist.org/packages/kavenegar/laravel-notification)
- Community PHP alternatives exist, e.g. `tzsk/sms` (337,807 downloads, multi-gateway). — [Packagist search](https://packagist.org/search/?q=kavenegar)
- npm `kavenegar`: latest 1.1.4, registry last modified 2022-06-19. 13,430 downloads in the month to 2026-11-29 and 88,139 in the year. — [npmjs.com/package/kavenegar](https://www.npmjs.com/package/kavenegar); npm downloads API
- PyPI `kavenegar`: latest 1.1.2, released 2018-05-04. 10,604 downloads last month (pypistats). The GitHub repo merged a "session manager" PR on 2025-11-10 that has not been published to PyPI. — [pypi.org/project/kavenegar](https://pypi.org/project/kavenegar/); [pypistats](https://pypistats.org/packages/kavenegar)
- NuGet: `Kavenegar` 2.0.1 (154,960 downloads) and `KavenegarDotNetCore` 1.0.7 (187,737 downloads). Several unofficial forks exist, and neither main package is marked verified. — [nuget.org/packages/Kavenegar](https://www.nuget.org/packages/Kavenegar)
- `kavenegar-dotnet` commits in August–September 2026: "refactor Send methods to use SendRequest object", "add XML documentation comments and API exceptions", "add README.nuget.md". — [github.com/kavenegar/kavenegar-dotnet](https://github.com/kavenegar/kavenegar-dotnet)
- Java: "Release version 2" on 2026-10-11, distributed through JitPack (`com.github.kavenegar:kavenegar-java:v2.0.0`). No Maven Central artifact was found. — [kavenegar-java README](https://github.com/kavenegar/kavenegar-java)
- Go: module pseudo-version `v0.0.0-20240205151018-77039f51467d`, with no semver tags. — [proxy.golang.org](https://proxy.golang.org/github.com/kavenegar/kavenegar-go/@latest)
- Ruby: no `kavenegar` gem on RubyGems (404), even though a repo exists. — [rubygems.org](https://rubygems.org/gems/kavenegar)
- The SDK page offers tabs for C#, .NET Core, PHP, Java, Delphi, curl, Node, Python, Go, Ruby, Laravel and Yii. SDKs raise `ApiException` (an API error) or `HttpException` (a connectivity error). — [kavenegar.com/sdk.html](https://kavenegar.com/sdk.html)
- Community packages on npm:

  | Package | Version | Date |
  |---|---|---|
  | `n8n-nodes-kavenegar` | 0.1.0 | 2025-09-18 |
  | `@theyahia/kavenegar-mcp` (an MCP server) | 1.0.1 | 2026-04-01 |
  | `kavenegar-novu-sms` (Novu provider) | 0.17.0 | — |
  | `@types/kavenegar` | — | — |
  | `kavenegar-ts` | — | — |
  | NestJS wrappers | — | — |
  | Cordova call plugins | — | — |

  Source: [npm search "kavenegar"](https://www.npmjs.com/search?q=kavenegar)

### Inferences
- The SDK moat is mostly historical: high cumulative downloads and a long tail of languages. The 2026 v2 refresh (DTOs, typed exceptions, template support) shows renewed investment, but only for PHP, .NET and Java.
- Python and Node users are on code unchanged for years, which is an opening for a competitor with first-class TypeScript and Python SDKs.
- Missing licenses on most official repos are a legal grey area for corporate adopters.

### Gaps
- Maven Central and the GitHub issue contents (complaint themes) could not be checked in depth: the GitHub API rate limit was hit, and the Maven search returned nothing.

## 5. Plugins and integrations

### Takeaway
Official plugins: WordPress, WooCommerce, Digits, Gravity Forms, OpenCart, PrestaShop, Magento, and Joomla (mentioned). They are distributed from Kavenegar's site and GitHub, not from wordpress.org, and the GitHub sources are mostly 2017–2021.

The wider ecosystem relies on third-party plugins:
- WP SMS by VeronaLabs (7,000+ installs);
- "OTP Login With Phone Number" (1,000+ installs);
- Odoo, Netdata, Zabbix, n8n and Novu connectors;
- an MCP server.

The console also shows a WebEngage integration.

### Cited Findings
- The extensions page lists Gravity Forms, WooCommerce, Digits, WordPress, OpenCart (v2.0.3.1, download), PrestaShop (download) and Magento (download). The intro mentions Joomla. — [kavenegar.com/sms/extension](https://kavenegar.com/sms/extension)
- The plugin repos are stale: `kavenegar-wordpress` (2017-03), `kavenegar-woocommerce` (2018-04), `kavenegar-opencart` (2018-07), `kavenegar-prestashop` (2018-04), `kavenegar-magento` (2018-05), `GravityForms` (2021-02). — [github.com/kavenegar](https://github.com/kavenegar)
- A wordpress.org directory search for "kavenegar" (2026-12-01) returns no Kavenegar-authored plugin. The top results are third-party:
  - `wp-sms` "WSMS (formerly WP SMS)": 7,000+ active installs, rating 82/100 from 107 ratings, updated 2026-11-20;
  - `login-with-phone-number`: 1,000+ installs, rating 98/100 from 81 ratings;
  - several small Iranian OTP-login plugins.
  - Source: [wordpress.org plugins API](https://api.wordpress.org/plugins/info/1.2/?action=query_plugins&request[search]=kavenegar); [WP SMS](https://wordpress.org/plugins/wp-sms/); [Login with phone number](https://wordpress.org/plugins/login-with-phone-number/)
- Solutions page: integration with Netdata, Zabbix, PRTG, Netnegar uptime, SharePoint, Dynamics CRM, RFID attendance, weather stations and accounting software. — [kavenegar.com/sms-solution.html](https://kavenegar.com/sms-solution.html)
- Netdata ships a native Kavenegar notification method. — [learn.netdata.cloud](https://learn.netdata.cloud/docs/alerting/notifications/agent-dispatched-notifications/kavenegar)
- A community Zabbix script exists. — [github.com/netmanir/Kavenegar-PHP-Zabbix-SMS](https://github.com/netmanir/Kavenegar-PHP-Zabbix-SMS)
- A paid Odoo 16 module "kavenegar_sms" is sold by a third party. — [apps.odoo.com](https://apps.odoo.com/apps/modules/16.0/kavenegar_sms)
- n8n community node `n8n-nodes-kavenegar` (2025-09-18) and an MCP server `@theyahia/kavenegar-mcp` (2026-04-01). — [npm](https://www.npmjs.com/package/n8n-nodes-kavenegar); [npm](https://www.npmjs.com/package/@theyahia/kavenegar-mcp)
- WebEngage: the console has `/advanced-facilities/web-engage-report` and `/webengage/report`, with permission scopes `WebEngage:READ` and `WebEngage:WRITE`. — console bundle

### Inferences
- Kavenegar under-invests in first-party CMS plugins. Integration depth comes from the API being the de facto Iranian default inside third-party multi-gateway plugins. A startup can win SMB e-commerce with a maintained, wordpress.org-listed WooCommerce/Digits-class plugin.
- The WebEngage tie-in suggests an enterprise marketing-automation channel partnership.

### Gaps
- No install counts exist for Kavenegar's self-hosted plugin downloads. No Zapier app was found. No official n8n node exists (only a community one).

## 6. Pricing: per-message, lines, plans, OTP and voice

### Takeaway
Pricing has two layers: an annual service plan and prepaid credit. Per-SMS rates are not public anymore; they sit in the logged-in console under `/finance/general-tariff/*`.

Plans as of 2026-12-01:

| Plan | Annual price | Notes |
|---|---|---|
| Standard | Free | No OTP |
| Advanced | 600,000 toman | Required for OTP/Lookup |
| Super-Advanced | 1,200,000 toman | — |
| VIP | Negotiated | — |

Plan prices doubled between May 2025 and July 2026. Dedicated lines range from 650,000 rial (a 14-digit 1000 line) to 2.6 billion rial (a 9000x0x0 vanity line). The last public per-SMS table (May 2019) showed 12–16.8 toman per SMS by prefix and plan.

### Cited Findings
- Current plan prices (2026-12-01): Standard free, with office-hours support and 50,000 rial of free credit. Advanced 600,000 toman a year, with full-time support and a 30-day money-back guarantee. Super-Advanced 1,200,000 toman a year. VIP "requires negotiation". Each plan includes "one week of Advanced free". — [kavenegar.com/pricing.html](https://kavenegar.com/pricing.html)
- Same page, inconsistent copy: the FAQ says Advanced and Super-Advanced carry a "10-day" no-questions refund, against 30 days in the plan cards. — [kavenegar.com/pricing.html](https://kavenegar.com/pricing.html)
- The FAQ also says:
  - OTP is only active on Advanced and Super-Advanced;
  - if you send more than 500 SMS a day, Super-Advanced saves "100%" annually;
  - the plans differ mainly in "the cost of SMS and voice calls";
  - filtered and canceled SMS, and failed, busy or no-answer calls, are refunded;
  - upgrades are prorated.
  - Source: [kavenegar.com/pricing.html](https://kavenegar.com/pricing.html)
- Plan price history (Wayback):

  | Snapshot | Advanced (toman/yr) | Super-Advanced (toman/yr) |
  |---|---|---|
  | 2019-05-27 | 150,000 | 300,000 |
  | 2022 through 2025-05-20 | 300,000 | 600,000 |
  | 2026-07-19 | 600,000 | 1,200,000 |

  Source: [Wayback 2019-05-27](https://web.archive.org/web/20190527153657/https://kavenegar.com/pricing.html); [Wayback 2025-05-20](https://web.archive.org/web/20250520134340/https://kavenegar.com/pricing.html); [Wayback 2026-07-19](https://web.archive.org/web/20260719033338/https://kavenegar.com/pricing.html)
- Last public per-SMS tariff (Wayback 2019-05-27), toman per SMS for Standard / Advanced / Super-Advanced:

  | Prefix | Standard | Advanced | Super-Advanced |
  |---|---|---|---|
  | 1000 and 3000 | 14 | 13 | 12 |
  | 2000 | 16.8 | 15.6 | 14.4 |
  | 021 | 12.8 | 11.9 | 11 |
  | 5000 | 13 | 12 | 11 |

  The same snapshot gave 5,000 rial of free credit (now 50,000) and 3 free shared lines for testing. — [Wayback 2019-05-27](https://web.archive.org/web/20190527153657/https://kavenegar.com/pricing.html)
- Line purchase prices (rial, 2026-12-01). For the 1000 prefix, custom / non-custom:

  | 1000 line length | Custom | Non-custom |
  |---|---|---|
  | 6-digit | Negotiable | Negotiable |
  | 7-digit | 585,000,000 | Negotiable |
  | 8-digit | From 84,500,000 | 32,500,000 |
  | 9-digit | 19,500,000 | 9,750,000 (printed "۹,۷۵۰۰,۰۰۰") |
  | 10-digit | 13,000,000 | 6,500,000 |
  | 11-digit | 5,850,000 | 3,250,000 |
  | 12-digit | 4,550,000 | 2,600,000 |
  | 13-digit | 2,600,000 | 845,000 |
  | 14-digit | 1,300,000 | 650,000 |

  Other prefixes:
  - **2000:** round numbers need an inquiry. Non-round: 8-digit 40,000,000; 9-digit 25,000,000; 10-digit 9,000,000; 11-digit 4,000,000; 12-digit 3,000,000.
  - **3000 (30008077…):** 10-digit 2,500,000; 12-digit 2,000,000; 14-digit 1,000,000.
  - **9000:** xyza 13,000,000; xyxz 60,000,000; xxyz 220,000,000; xxxy 550,000,000; x0x0 2,625,000,000.
  - **998:** 998200xyz from 4,500,000; 9981801xyz and 9981800xyz from 15,000,000; 9981600xyz from 24,000,000; 9981000xyz from 140,000,000; 99811000xy from 130,000,000.

  Source: [kavenegar.com/pricing.html](https://kavenegar.com/pricing.html)
- Line economics (2026-12-01):
  - 1000 and 3000 lines are a one-time payment. 2000 lines renew yearly at 70% of the purchase price. The 2022–2024 snapshots said 60%.
  - 1000 lines: the same send price for MCI, Irancell and Rightel; refunds on filtered and canceled messages; the fastest prefix.
  - 2000 lines: "more expensive tariff", "non-uniform price across MCI, Irancell and Rightel", refunds on *undelivered* messages ("Deliver Base").
  - 3000 lines: uniform price; "very fast receive".
  - Only legal entities can convert a line from advertising to service.
  - Source: [kavenegar.com/pricing.html](https://kavenegar.com/pricing.html); [Wayback 2022/2024](https://web.archive.org/web/20240614215253/https://kavenegar.com/pricing.html)
- Voice is billed per second, for connected calls only. — [kavenegar.com/services/call](https://kavenegar.com/services/call)
- Credit never expires, and receiving SMS on a dedicated line is free. — [FAQ](https://kavenegar.com/%D8%B3%D9%88%D8%A7%D9%84%D8%A7%D8%AA_%D9%85%D8%AA%D8%AF%D8%A7%D9%88%D9%84.html)
- Web push is free up to 1,000 recipients. — [kavenegar.com/services/webpush](https://kavenegar.com/services/webpush)
- Formal invoices are available on request. — [pricing](https://kavenegar.com/pricing.html)
- Offline payment, pre-invoices and subscriptions are in the console. — console bundle
- Market context: a competitor blog (Melipayamak) reports operator SMS tariff hikes of 30% effective 23 Azar 1404 (December 2025, CRA) and 40% effective 1 Aban 1405 (about 22 October 2026). Its own search-result title says "45% in Shahrivar 1405", a conflicting figure. — [melipayamak.com/blog/posts/sms-cost-increased](https://www.melipayamak.com/blog/posts/sms-cost-increased/)

### Inferences
- Hiding per-SMS prices behind login, plus a mandatory annual fee for OTP, is a friction point a startup can attack with transparent public per-message pricing and pay-as-you-go OTP.
- Doubling the plan price in 2025–2026 tracks Iranian inflation and the operator tariff hikes. Kavenegar's current per-SMS prices are certainly far above the 2019 figures of 12–16.8 toman, but exact current numbers are unknown.
- The 2019 table and the "Deliver Base" note show prices varied by prefix and plan tier, and 2000 lines had operator-specific pricing.

### Gaps
- No current (2026) per-message prices by operator (MCI/Irancell/Rightel) or by language (Persian vs English), and no OTP or voice per-unit rates. Neither public pages nor third-party articles found publish them, so they need a logged-in console check.
- No enterprise/VIP price points and no postpaid terms are published.

## 7. Technology stack: confirmed evidence vs inference

### Takeaway
**Confirmed:**
- Backend: .NET. ASMX/WCF SOAP plus job ads for ASP.NET Core, C#, EF Core and SQL Server, with Redis, Elasticsearch and RabbitMQ.
- Infrastructure: Docker, Kubernetes, Terraform/Bicep and GitLab CI.
- VoIP: Asterisk/SIP.
- Console: Next.js 16 on React.
- Marketing site: legacy jQuery, Bootstrap and Materialize.
- Hosting: their own IP block ("Kaveh Alborz") inside Afranet (AS25184) in Tehran. The status page sits on Cloudflare.

**Inferred:** a Fortinet WAF or load balancer in front (from the `cookiesession1` cookie). There is no evidence of ArvanCloud.

### Cited Findings
- HTTP headers, 2026-12-01:
  - **kavenegar.com:** no `Server` or `X-Powered-By`; `strict-transport-security: max-age=31536000; includeSubDomains`; cookies `SERVER_USED=<hex>` and `cookiesession1=<hex>; HttpOnly` (1-year expiry).
  - **console.kavenegar.com:** `X-Powered-By: Next.js`, `X-Frame-Options: SAMEORIGIN`, the same `cookiesession1` cookie.
  - **status.kavenegar.com:** `server: cloudflare`, `x-powered-by: Next.js`, `x-nextjs-cache: HIT`.
  - Source: live probes of [kavenegar.com](https://kavenegar.com/), [console.kavenegar.com](https://console.kavenegar.com/membership/signup), [status.kavenegar.com](https://status.kavenegar.com/)
- Marketing-site front end: `/js/jquery.min.js`, `bootstrap.min.js` + `bootstrap-rtl.min.css`, `materialize.min.js`, `owl.carousel.min.js`, `feather.min.js`, `site.js`, with GUID-style cache-busters (`?v=1957cfe0-…`). — [kavenegar.com](https://kavenegar.com/) page source
- Console front end (from the bundle):
  - Next.js "16.3.0" with Turbopack chunk names and CSP nonces;
  - libraries: React, Emotion, Radix UI references, Tailwind references, axios, yup, nuqs, libphonenumber-js, jalaali date libraries, react-multi-date-picker;
  - observability and analytics: Sentry (331 references), Microsoft Clarity, Google Tag Manager/gtag, Google reCAPTCHA;
  - asset host `cdn.kavenegar.com`.
  - Source: console bundle ([console.kavenegar.com](https://console.kavenegar.com/membership/signup))
- API backend: the SOAP endpoint is `soap/v1.asmx` (the ASP.NET ASMX convention), and the WSDL declares Microsoft `schemas.microsoft.com/ws/...` namespaces. — [WSDL](https://api.kavenegar.com/soap/v1.asmx?WSDL)
- IP and ASN (observed connection IPs; ASN lookup via ip-api.com):

  | Host | IP | Organisation / ASN |
  |---|---|---|
  | api.kavenegar.com | 46.102.138.125 | "Kaveh Alborz", AS25184 Afranet, Tehran |
  | console.kavenegar.com | 46.102.138.126 | Same block |
  | kavenegar.com | 93.113.236.241 | "Setareh Aseman Kian", AS25184 Afranet |
  | status.kavenegar.com | 104.26.0.136 | Cloudflare AS13335 |

  Source: [ip-api 46.102.138.125](http://ip-api.com/json/46.102.138.125); [ip-api 93.113.236.241](http://ip-api.com/json/93.113.236.241)
- Job ad, Senior Back-End: .NET Core, ASP.NET Core, C#, EF Core, SQL Server (T-SQL), Redis, Elasticsearch, RabbitMQ, Docker, Kubernetes, Terraform, Bicep, GitLab CI, Swagger/OpenAPI, Linux, and AI tools (ChatGPT, Copilot, internal LLMs). The company skills field also lists Node.js and PHP. — [jobinja.ir/1482465](https://jobinja.ir/1482465)
- Job ad, Senior VoIP & Telecom: Asterisk, SIP/PJSIP, SIP trunks, RTP/SDP, codecs, DTMF, NAT, sngrep, Wireshark, tcpdump. Preferred: Asterisk ARI/AMI, Kamailio, OpenSIPS, FreeSWITCH, SBC, WebRTC, Redis, RabbitMQ/Kafka. — [jobinja.ir/1505617](https://jobinja.ir/1505617)
- Job ad, Principal Software Engineer: SQL Server, C#/.NET, .NET Core, Entity Framework, CI, TDD. — [jobinja principal](https://jobinja.ir/companies/kavenegar-1/jobs/C2RP/%D8%A7%D8%B3%D8%AA%D8%AE%D8%AF%D8%A7%D9%85-principal-software-engineer-%D8%AF%D8%B1-%DA%A9%D8%A7%D9%88%D9%87-%D9%86%DA%AF%D8%A7%D8%B1)
- Jobinja's company page lists open roles as of about November 2026: Senior AI Engineer, Technical Product Lead, Identity Verification Specialist. Past roles include DevOps and Senior DevOps, DBA (SQL Server HA per search snippet), BI Developer, Senior React/Front-End, Java Developer, ASP.NET MVC developer, QA, Senior Infrastructure & Network Engineer, and Product Designer. Headcount band: 51–200. — [jobinja.ir/companies/kavenegar-1/jobs](https://jobinja.ir/companies/kavenegar-1/jobs)

### Inferences
- `cookiesession1` is the session-persistence cookie typically set by Fortinet FortiWeb/FortiGate/FortiADC. `SERVER_USED` looks like a load-balancer stickiness cookie. Both point to an on-prem appliance WAF/LB, which is an inference.
- The marketing site's GUID cache-buster and the ASMX endpoint fit a classic ASP.NET MVC origin for the marketing site and API v1. Newer services run on .NET Core in Kubernetes.
- "Bicep" in a job ad hints at Azure IaC familiarity, but the production IPs are Iranian (Afranet). Treat Azure use as unconfirmed.
- The VoIP stack (Asterisk/Kamailio) powers voice OTP and TTS calls. The "Senior AI Engineer" opening (2026) suggests AI features coming (e.g., content moderation or smart campaigns).

### Gaps
- No engineering blog or conference talks were found. The DB topology, queueing design for operator connections, and throughput figures are unknown.
- No ArvanCloud CDN evidence was found. The main site and API are served directly from Afranet IPs.

## 8. Company facts, scale claims, customers, SLA, support, documentation

### Takeaway
- Operator: Padidavaran Kaveh Alborz (پدیدآوران کاوه البرز), formed 1389 (2010–11) and registered 1390 (2011–12).
- Location: Vanak, Tehran. Headcount: 51–200.
- Scale claim: "more than 20,000 customers over 7 years". This is stale marketing copy, probably about 2018.
- Logo wall: Snapp, Snappfood, Snapp Market, Digikala, Tapsi, Alibaba, Zarinpal, Filimo, Jobinja, Alopeyk, Sepidar, CSDI, the Football Federation and others.
- Claims: 99% SLA, 24/7 support, OTP delivered in under 1 minute, 98% delivery.

### Cited Findings
- The About page says the company was founded in 1389 and officially registered in 1390. It also says "not much time has passed since this collection was formed", which reads as old copy. — [kavenegar.com/support/about](https://kavenegar.com/support/about)
- The homepage claims "trusted by more than 20,000 customers over 7 years of activity" (۲۰۰۰۰ مشتری طی ۷ سال). — [kavenegar.com](https://kavenegar.com/)
- Homepage logo wall: ستاره‌ساز, Kalleh, Tapsi, Snappfood, Snapp, Sibapp, Sepidar, Khandevaneh, Isaco, Alopeyk, the Central Securities Depository (سپرده‌گذاری اوراق بهادار), Zarinpal, Alibaba, Jobinja, Filimo, Digikala, the Football Federation, Snapp Market. — [kavenegar.com](https://kavenegar.com/)
- Pricing-page logos: Aio, Part financial processing, Mofid brokerage, Maxim, PhonePay, Iran Medical Council (سازمان نظام پزشکی). — [kavenegar.com/pricing.html](https://kavenegar.com/pricing.html)
- Homepage testimonials from CTOs or managers of Fidilio/Delion, Alopeyk, Tapsi, Evand, Achareh, Sepidar, Jobinja and Bdood. Themes: a strong REST API, uptime, fallback prefixes, fast support, good docs. — [kavenegar.com](https://kavenegar.com/)
- Console UI strings: "SLA ۹۹٪ برای کلیه سرویس های کاوه‌نگار" (99% SLA for all services), "پشتیبانی ۲۴*۷", "تشخیص خودکار اختلال‌های سرشماره‌ها و سوییچ خودکار به سرشماره پایدار" (automatic detection of prefix outages and switch to a stable prefix). — console bundle
- The FAQ says "98% of sent messages reach the recipient". — [FAQ](https://kavenegar.com/%D8%B3%D9%88%D8%A7%D9%84%D8%A7%D8%AA_%D9%85%D8%AA%D8%AF%D8%A7%D9%88%D9%84.html)
- Support channels:
  - phone 021-49957000, "every day, 24 hours";
  - email sales@ and support@kavenegar.com;
  - an on-site ticket form and console tickets;
  - Telegram t.me/kavenegar and Twitter @kavenegar;
  - a public status page;
  - a complaints page (/support/complaint).
  - Address: Vanak, Tehran, postal code 1435683315.
  - Source: [kavenegar.com/support/contact](https://kavenegar.com/support/contact); [kavenegar.com](https://kavenegar.com/)
- Documentation: a single long Persian HTML page per API (REST, SOAP, reseller), with parameter tables, JSON examples, error tables and a changelog section ("آخرین تغییرات"). An English docs site exists only as a 2017 GitHub Pages repo. — [kavenegar.com/rest.html](https://kavenegar.com/rest.html); [kavenegar.github.io/kavenegar_en](https://kavenegar.github.io/kavenegar_en)
- Headcount 51–200 and the company self-description "advanced customer communication platform" for critical messages (OTPs, transaction alerts, sales invoices). — [jobinja.ir/companies/kavenegar-1/jobs](https://jobinja.ir/companies/kavenegar-1/jobs)

### Inferences
- The logo wall points to dominance in the OTP/transactional segment for Iranian tech unicorns. Kavenegar positions on reliability and developer experience, not cheap bulk marketing.
- The "20,000 customers / 7 years" line has not been updated, so current customer counts are unknown. By founding date the company would now be about 15 years old.

### Gaps
- No published figure for messages per day, revenue, funding or the CEO name. Persian searches found no interviews or press stats.
- No historical uptime percentages: the status page is client-rendered and was not parsable.

## 9. Strengths and weaknesses (evidence-based)

### Takeaway
Kavenegar's strengths:
- the most complete developer platform in Iran: the broad API, OTP with voice fallback and automatic prefix failover, the widest SDK coverage with large install bases, and a reseller/white-label system;
- an enterprise-grade console with MFA, IP allowlists, departments, audit logs and webhooks;
- a blue-chip customer list.

Its weaknesses:
- a dated v1 API design: the key in the URL, plain HTTP accepted, GET for writes, short data windows, no SMPP;
- opaque per-SMS pricing, with an annual plan required for OTP and plan prices doubled in 2026;
- an ageing marketing site with inconsistent copy;
- uneven SDK maintenance and stale first-party CMS plugins;
- a thin public review footprint.

### Cited Findings
**Strengths**

| Area | Evidence | Source |
|---|---|---|
| API breadth | send, sendarray, status×3, select/outbox, cancel, inbox paging, blocklist CRUD, Lookup with SMS-to-voice fallback, template CRUD, TTS, media, account config, reseller client API | [rest.html](https://kavenegar.com/rest.html); [customers.html](https://kavenegar.com/customers.html) |
| Reliability features | Automatic switch to another prefix on outage; backup line; auto-resend of undelivered messages; localid idempotency; Repeat Shield and attack shield; anti-bombard; refunds for filtered, canceled and blocked messages | [verification](https://kavenegar.com/sms/verification); [webservice-solutions](https://kavenegar.com/webservice-solutions.html); [rest.html](https://kavenegar.com/rest.html); console bundle |
| Developer ecosystem | PHP 717,878 / Laravel 397,835 Packagist downloads; NuGet about 343k across 2 packages; npm 88k a year; PyPI 10.6k a month; 54 GitHub repos; 2026 v2 SDKs (PHP, .NET, Java) | [Packagist](https://packagist.org/packages/kavenegar/php); [NuGet](https://www.nuget.org/packages/Kavenegar); [npm](https://www.npmjs.com/package/kavenegar); [pypistats](https://pypistats.org/packages/kavenegar) |
| Enterprise console | MFA via SMS and authenticator apps, IP whitelist, login alerts, departments, user activity log, webhook logs, API error logs, white-label reseller with tariff and profit management | console bundle; [solutions/customers](https://kavenegar.com/solutions/customers) |
| Trust and brand | Snapp, Digikala, Tapsi, Zarinpal, Alibaba, Filimo, Jobinja, Iran Medical Council; CTO testimonials on uptime and support | [kavenegar.com](https://kavenegar.com/); [pricing](https://kavenegar.com/pricing.html) |
| Channel expansion | Domestic messenger lines with media, web push, voice campaigns, LBS, link shortener with click tracking, WebEngage integration | [rest.html](https://kavenegar.com/rest.html); [webpush](https://kavenegar.com/services/webpush); console bundle |
| Infrastructure | Own IP space in a Tehran data centre (Afranet); status page hosted independently on Cloudflare; .NET/Kubernetes/RabbitMQ/Redis/Elasticsearch stack; in-house VoIP (Asterisk) team | [ip-api](http://ip-api.com/json/46.102.138.125); [jobinja.ir/1482465](https://jobinja.ir/1482465); [jobinja.ir/1505617](https://jobinja.ir/1505617) |

**Weaknesses**

| Area | Evidence | Source |
|---|---|---|
| API security and design | API key in the URL path; plaintext HTTP accepted (403 JSON returned over http:// with no redirect); GET permitted for sends and config; marketing claims Basic Auth, which the docs contradict; Persian-only error messages; custom 4xx semantics; string-typed counters; "pagination coming soon" | live probe; [rest.html](https://kavenegar.com/rest.html); [webservice-solutions](https://kavenegar.com/webservice-solutions.html) |
| Data access limits | Status only 48 h; localid status 12 h; outbox 1-day window, start no older than 3–4 days; 500-row caps; IP whitelist needed for select/outbox; report period max 10 days; report files gone after 3 months | [rest.html](https://kavenegar.com/rest.html); console bundle |
| No SMPP, no published rate limits or OpenAPI | 0 SMPP mentions across site, docs and console; only 429/451 codes with no numbers | [rest.html](https://kavenegar.com/rest.html) |
| Pricing opacity and cost | Per-SMS tariffs not public; OTP needs Advanced (600k toman a year); plan prices doubled 2025 to 2026; 2000-line renewal raised from 60% to 70% a year; buying more than one line needs a plan upgrade | [pricing](https://kavenegar.com/pricing.html); [Wayback 2025](https://web.archive.org/web/20250520134340/https://kavenegar.com/pricing.html); console bundle |
| Stale and inconsistent web presence | Refund 30 vs 10 days; 148 vs 146 countries; "20,000 customers / 7 years"; the FAQ answer to "do I pay for the web service?" is a copy-paste of a callback answer; About page copy from about 2011; jQuery/Bootstrap/Materialize site | [pricing](https://kavenegar.com/pricing.html); [FAQ](https://kavenegar.com/%D8%B3%D9%88%D8%A7%D9%84%D8%A7%D8%AA_%D9%85%D8%AA%D8%AF%D8%A7%D9%88%D9%84.html); [about](https://kavenegar.com/support/about) |
| SDK and plugin maintenance | PyPI unchanged since 2018; npm since 2022; Go untagged; Ruby gem absent; Java on JitPack only; most repos unlicensed; open issues (PHP 15, Laravel 13); WordPress/Woo/OpenCart/PrestaShop/Magento plugin repos last touched 2017–2018; no wordpress.org listing | [GitHub](https://github.com/kavenegar); [PyPI](https://pypi.org/project/kavenegar/); [wordpress.org API](https://api.wordpress.org/plugins/info/1.2/?action=query_plugins&request[search]=kavenegar) |
| Dormant products | Kavenegar Call in-app SDKs untouched since 2019–2021; TTS `repeat` parameter "currently disabled" | [GitHub](https://github.com/kavenegar); [rest.html](https://kavenegar.com/rest.html) |

- Systemic market risk, which affects every provider: during the Dey 1404 (January 2026) communications shutdown, SMS was reportedly restored only after about a week, and domestic messengers (Rubika, Eitaa, Bale) came back on 27–28 Dey 1404. Bale launched a business OTP service as an SMS alternative. These come from search-result summaries, not full-text reads. — [zoomg.ir](https://www.zoomg.ir/tech-news/413333-iranian-messengers-abled-again/); [digiato.com](https://digiato.com/iran-technology-news/bale-messenger-otp-service-for-business)

### Inferences
- Where a new entrant can beat Kavenegar:
  - modern API ergonomics: header auth, scoped keys, OpenAPI, signed webhooks, longer DLR retention, English and Persian error codes;
  - SMPP for aggregators;
  - transparent public per-SMS and OTP pricing with no annual plan gate;
  - maintained TypeScript and Python SDKs;
  - a wordpress.org-listed WooCommerce/Digits plugin;
  - SMB marketing features (birthday/occasion, polls, contests, keyword campaigns) in self-serve.
- Where it will be hard to beat Kavenegar:
  - enterprise trust and logos;
  - multi-prefix failover backed by many upstream contracts;
  - the voice-OTP stack (an in-house Asterisk team);
  - reseller/white-label maturity;
  - SDK install-base inertia.
- Kavenegar's move to messenger lines with media is a direct hedge against SMS shutdown risk. A new entrant should plan a multi-channel OTP fallback (SMS, voice, messenger, push) from day one.

### Gaps
- Almost no independent user reviews or complaints about Kavenegar specifically: no Google Maps reviews and no forum threads surfaced in Persian or English searches. The negative findings above come from first-party evidence (docs, probes, registries), not user sentiment.
- Persian comparison articles ("بهترین پنل پیامکی", "مقایسه پنل پیامک") surfaced only Melipayamak's own self-promotional blog, with no neutral comparison mentioning Kavenegar.
