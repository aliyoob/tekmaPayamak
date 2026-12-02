# pishgamrayan session — handoff

Branch: `claude/pishgam-adapter-80d4bb`. Ground truth: the two PishgamRayan guides (web
service API 2.3, 34 pages; SmartSMS API 2.8, 46 pages), read in full, and
`docs/execution-plan.md` §2, §5.1–5.2.

## What is ready

| Piece | Where | Notes |
|---|---|---|
| Status-code table 0–69 (+ nested voice OTP / upload errors) | `internal/providers/pishgamrayan/codes.go`, `ws_client.go` | Class + Scope + FinalStatus exactly as plan §5.1; per-method success codes |
| Transport (auth, timeouts, error classification) | `transport.go`, `errors.go` | raw token in `Authorization`; shared `FactoryDeps.HTTPClient` unchanged; `timeoutSeconds` as per-request deadline |
| Typed web-service client, every endpoint (`WebServiceAPI`) | `ws_client.go`, `ws_types.go` | incl. phonebook methods (client only) and voice groups |
| `KindPishgamWS` adapter | `adapter_ws.go`, `adapter_voice.go` | `SMSProvider`, `DLRPuller`, `InboundPuller`, `AccountInspector`, `HealthChecker`, `EgressIPReporter`, `AccountSummarizer`, `VoiceProvider` |
| Typed SmartSMS client, every endpoint (`SmartAPI`) + Go enums | `smart_client.go`, `smart_types.go` | request types have `Validate()` for the documented limits |
| `KindPishgamSmart` adapter | `smart_client.go` (`SmartAdapter`) | `providers.Adapter` + `HealthChecker`; `Smart()` returns the typed client |
| Config parsing / registration | `config.go` | `ParseConfig` = factory parse = `WithConfigCheck`; `Register(r, Options)` |
| Simulator (both APIs) | `internal/providers/pishgamrayan/pishgamsim`, `cmd/pishgamsim` | listens on `PISHGAMSIM_ADDR`; scripting via Go API and `/__sim/` |
| Wiring | `internal/app/wire_pishgamrayan.go` (+ `_test.go`) | both kinds, `PlacementAnyProcess` |

No migrations: the adapters are stateless. No admin endpoints (`pishgamrayan.yaml` not
needed).

Tests: code tables (every documented code, per-method success, unexpected codes, delivery
statuses, nested voice errors), Jalali edge cases (Nowruz, leap Esfand, pre-2022 DST,
Persian digits, ISO fallback), an httptest contract test per endpoint (59 cases built
from the guides' sample requests/responses: method, path, query, raw token, exact JSON
body, sample response decoding), transport failure classification, and end-to-end tests
of both adapters against the simulator (submit shapes, invalidInputs/blacklist,
every error code, timeouts, DLR progression and chunking, inbound windows/truncation/dedupe,
voice, SmartSMS lifecycles). `make check` and `make test-integration` pass; race
detector clean on these packages.

## How to use it

- Local dev: `cd backend && make env session=pishgamrayan` (any session works with its own
  port), then `set -a; . ./.env; set +a; go run ./cmd/pishgamsim` (flags: `-token`,
  `-allowed-ips`, `-credit`, `-blacklist`, `-block-links`, `-errors-as-http`,
  `-voice-approve-after`, `-smart-ready-after`). Provider account:
  `{"kind":"pishgamrayan_ws","baseUrl":"http://127.0.0.1:<PP>84"}` with secret
  `sim-token`. Lines: SMS `5000123321123`, `50004000`; voice `913000000`; OTP templates
  1025 (`سلام {0}، کد ورود شما: {1}`) and 1026 (`کد تایید: {0}`).
- Scripting over HTTP (no auth, bind to 127.0.0.1): `/__sim/inbound`, `fail-next`,
  `fail-next-http`, `delay`, `forbid`, `delivery`, `script-number`, `blacklist`,
  `credit`, `voice-status`, `voice-otp-errors`, `smart-status`, `reset`, `requests`,
  `state` (see `pishgamsim/control.go`).
- In Go tests: `pishgamsim.New(pishgamsim.Options{Clock: fakeClock})` + `httptest.NewServer(sim.Handler())`.
  Messaging/dlr/inbound tests can drive real adapter behaviour this way instead of the fake.

## Requests to the integrator (files I do not own)

1. **Makefile** — add `run-pishgamsim: ## run the PishgamRayan simulator on PISHGAMSIM_ADDR`
   → `$(GO) run ./cmd/pishgamsim` (and mention it in CLAUDE.md "Local dev").
2. **`wire_pishgamrayan.go` doc on `main`** said this session registers sync workers
   (voice file approval, SmartSMS sync). I did not: they need tables of uploaded voice
   files / smart requests, which belong to the voice and smart modules (unassigned).
   The adapter gives them everything (`VoiceFileStatus`, `SmartAPI.RefreshSmartSmsRequest`
   / `GetSmartSmsRequestByID`). Please assign those workers with the modules.
3. **Optional interface for voice groups** (additive, `internal/providers`):
   ```go
   type VoiceGroup struct{ Ref, Title string }
   type VoiceGroupManager interface {
       CreateVoiceGroup(ctx context.Context, title string) (ref string, err error)
       VoiceGroups(ctx context.Context) ([]VoiceGroup, error)
   }
   ```
   `WSAdapter.CreateVoiceGroup` already matches; `VoiceGroups` returns
   `[]pishgamrayan.VoiceGroup` today and will switch to the neutral type once it exists.
4. **SmartSMS access for `internal/smart`.** The provider doc says a `SmartProvider`
   interface will be added. SmartSMS exists only at PishgamRayan, so I suggest letting
   `internal/smart` import `providers/pishgamrayan` for `SmartAPI` and its DTOs and reach
   it with `a, _ := mgr.Get(acc); a.(interface{ Smart() pishgamrayan.SmartAPI })`, rather
   than duplicating ~40 methods as provider-neutral types. If the rule "modules never
   import a concrete adapter" must hold, define `providers.SmartProvider` and I will adapt.
5. **`providers.DecodeConfig` matches keys case-insensitively** (encoding/json), so
   `{"baseURL": …}` is accepted as `baseUrl`. Harmless, but "unknown keys are an error"
   is not fully true; an exact-case key check would close it.
6. `CLAUDE.md` / ADR: note that in `TEKMA_ENV` dev and test the PishgamRayan factories
   refuse the official endpoint (no real calls from dev/tests) and re-check
   `ProviderBaseURLAllowed` at build time.

## Decisions taken (assumptions until PishgamRayan confirms)

- **Success codes:** Send accepts 1 *and* 2 for both broadcast and P2P (a P2P with one
  body/recipient is indistinguishable from a single send). A success code of another
  method, or an undocumented code, is *unexpected*: `ClassAmbiguous` on mutating methods
  (sends, uploads, creates, deletes, updates), `ClassTransient` on reads.
- **Classification additions to plan §5.1:** 23 permanent/request (chunker bug, like 26);
  29 and 31 permanent/**template** (templates module validates parameter count before the
  call, so a 29 means the provider template disagrees); SmartSMS 58, 59, 60, 63, 64, voice
  67, 69 permanent/request; 54 transient. 12/56 `outside_window`; 17–19 account_blocked
  sender_line; 40/62 account_blocked capability. FinalStatus: 5/6/57 REJECTED_CONTENT, 22
  REJECTED_BLACKLIST, account_blocked → FAILED_PROVIDER, others FAILED.
- **HTTP-level errors (no statusCode in body):** 429 rate_limited (Retry-After honoured);
  401/403/404/405 account_blocked/account; 408/502/503 transient; 500/504 ambiguous on
  mutating methods, transient on reads; other 4xx permanent/request; 2xx without a
  decodable statusCode → `pishgamrayan.bad_response` (ambiguous on mutating, transient on
  reads). A body with `statusCode` is always classified by the code whatever the HTTP status.
- **Transport:** a lost answer after the request was fully written is ambiguous for
  mutating methods (`httptrace.WroteRequest`); before that it is transient. Mutating calls
  run under `context.WithoutCancel` once started (bounded by `timeoutSeconds` and the
  shared client's timeout), so a soft-stop cancel never turns an executed send into
  AMBIGUOUS. An empty token fails locally (`pishgamrayan.no_token`, account_blocked).
- **Submit results:** recipients in `invalidInputs` → `OutcomeRejected` REJECTED_INVALID
  (the provider does not say whether the number or the text was the problem);
  `blackListCount` and `invalidInputs` entries that match no request number →
  `ProviderDropped`, every other recipient `OutcomePendingDLR` (dropped count capped to the
  pending count so the result stays valid). Numbers are sent canonical (`989…`), matching
  the guide's samples; echoes are normalised before matching.
- **DLR:** only `GetMultipleSmsDeliveries`, chunks of 100, repeated queries asked once;
  `scheduledMessageId` assumed equal to the send's `messageId` (entries without it match by
  number when unambiguous); `OccurredAt` = poll time (no timestamp upstream); 34 →
  `NotFound`; undocumented `deliveryStatus` values are omitted and logged.
- **Inbound:** `markAsRead=false` always; request window `[floor(from), ceil(to)]` in whole
  seconds, answer filtered to `from <= t < to` so splits partition; `Truncated` when the
  answer holds 100 messages; `ProviderRef` = SHA-256 hex of (line, canonical sender, text,
  UTC time) with `:k` for the k-th identical copy in the same answer. `dateTimeReceive` is
  parsed as Jalali, falling back to ISO 8601; an unparsable time fails the pull
  (transient, `bad_response`).
- **Voice:** landlines sent in national form (`0313…`), mobiles canonical; TTS
  `sendDateTime` moved to at least now + 2m30s (guide: ≥ 2 min); zero gender → male, zero
  MaxTries → 1, empty title → "tekma voice"; voice OTP code must be 4–8 digits without a
  leading zero (the wire field is an integer), empty lets the provider generate. Nested
  errors: authorization error checked before the service error; classification in
  `ws_client.go` (-2 wrong number → REJECTED_INVALID recipient; -6 outside_window; -3
  account; -25/-100 capability; -20/-500 transient; unknown service error ambiguous).
  `VoiceDLR` is false (no voice delivery report documented).
- **Health:** WS = `GetCredit` (token + IP + organisation); Smart =
  `GetCurrentOrganizationSmartSmsCampaigns`.
- **SmartSMS:** polygon points are `[lng, lat]` (the guide's Tehran samples);
  `numberprefixes` is one string, sent comma-joined; `grayListExpireDate` is hours;
  `CreateWelcomePeriodicSmartSmsRequest` / `CreateClubPeriodicSmartSmsRequest` paths and
  shapes are inferred ("combinations of the base models"); `GetSmartSmsPrivateNumbersByOperator`
  is called with `?operator=<n>` and returns raw JSON; the outbox statistics answer is
  decoded whether it is an array, one object or a wrapped list.
- **Simulator choices:** `GetMessage` windows include both ends at second precision;
  `markAsRead=true` hides messages read by an earlier `markAsRead=true` call, `false`
  neither hides nor marks; error codes come with HTTP 200 on object methods and 4xx on
  methods whose success is a bare array/string (`-errors-as-http` forces 4xx everywhere);
  request bodies are decoded strictly (unknown field → HTTP 400) but case-insensitively,
  like ASP.NET Core.

## Not done / follow-ups

- Sync workers for voice approval and SmartSMS status (see request 2).
- Rate limiting / concurrency caps per account (undocumented upstream; the submit worker
  or a later adapter option should add a conservative cap once PishgamRayan answers).
- A real-API smoke test from staging (needs the whitelisted Iranian IP and token).

## پرسش‌های باز برای پیشگام رایان

(علاوه بر فهرست بخش ۱۶ پلن اجرایی)

1. در `Send` نظیربه‌نظیر با یک گیرنده و یک متن، کد موفقیت ۱ برمی‌گردد یا ۲؟
2. در `invalidInputs` دلیل رد شدن (شماره نامعتبر، متن فیلترشده، لینک) را می‌شود جدا گرفت؟
3. آیا `scheduledMessageId` در `GetMultipleSmsDeliveries` همان `messageId` متد `Send` است؟
4. خطاها با چه کد HTTP برمی‌گردند؟ همیشه ۲۰۰ با `statusCode`، یا ۴۰۱/۴۰۳/۴۰۰ هم دارید؟ برای متدهایی که پاسخ موفقشان آرایه است (`GetVoiceMessageGroups` و فهرست‌های Smart) شکل پاسخ خطا دقیقاً چیست؟
5. `GetMessage`: مرز بازه شامل دو سر است؟ ترتیب پیام‌ها؟ دقت `dateTimeReceive` (ثانیه یا کسر ثانیه) و قالب دقیق آن؟ با `markAsRead=false` پیام‌هایی که قبلاً با `true` خوانده شده‌اند برمی‌گردند؟
6. آیا `GetIp` توکن لازم دارد؟
7. `optionalCode` در `SendVoiceOtp` عدد است؛ کد با صفر اول (مثل 0123) چطور ارسال شود؟ `generatedCode` همیشه رشته است؟
8. متدهای صوتی شماره ثابت را با `98…` هم می‌پذیرند یا فقط `0…`؟ در `SendVoiceWithText` اگر `sendDateTime` نفرستیم چه می‌شود؟
9. Smart: ترتیب نقاط چندضلعی `[طول، عرض]` است؟ قالب `numberprefixes` (یک رشته با جداکننده؟ کدام جداکننده؟) چیست؟
10. مستند `CreateWelcomePeriodicSmartSmsRequest`، `CreateClubPeriodicSmartSmsRequest` و `GetSmartSmsPrivateNumbersByOperator`، و شکل دقیق پاسخ `GetSmartOutboxMessageAggregatedStatistics` (آرایه یا شیء)؟
11. واحد `persianPrice` و `englishPrice` (ریال؟ به‌ازای هر part؟) و مبالغ آمار مالی Smart؟
12. حداقل اعضای باشگاه (۵۰۰) ثابت است یا برای هر سازمان قابل تنظیم؟ کد خطای آن چیست؟
13. فایل Swagger کامل هر دو سرویس، سقف نرخ (QPS/هم‌زمانی) هر توکن، و محیط تست.
