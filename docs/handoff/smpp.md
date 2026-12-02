# smpp session — handoff

Branch `claude/smpp-connector-e09583`. Owner of `internal/providers/smpp/**`,
`cmd/smpp-gateway/**`, `cmd/smscsim/**`, `internal/app/wire_smpp.go`,
`api/admin/smpp.yaml`, `migrations/*_smpp_*`.

## خلاصه برای کاربر

- **آداپتور SMPP 3.4** کامل شد: چند bind (TRX یا جفت TX/RX)، `enquire_link`، اتصال مجدد با
  backoff و jitter، window ناهمگام، token bucket برای TPS هر حساب با کاهش نرخ هنگام
  `ESME_RTHROTTLED`/`ESME_RMSGQFUL`، GSM-7 و UCS-2، پیام بلند با UDH هشت/شانزده‌بیتی، SAR یا
  `message_payload`، اعتبار پیام (`validity_period`)، DLR از روی TLV یا متن `id:… stat:…`،
  تجمیع DLR بخش‌های یک پیام در جدول‌های `smpp_*` و پیام ورودی (MO) تک‌بخشی و چندبخشی.
- **شبیه‌ساز SMSC** (`cmd/smscsim`) با تأخیر، throttle، گم‌شدن/تأخیر/بی‌ترتیبی DLR، تزریق MO و
  قطع اتصال، برای تست و CI.
- **`cmd/smpp-gateway`**: bindها را هنگام بالا آمدن باز می‌کند، صف ارسال هر حساب SMPP را اعلام
  می‌کند، وضعیت bindها را هر ۵ ثانیه در پایگاه داده می‌نویسد و روی `GATEWAY_METRICS_ADDR`
  وضعیت و متریک می‌دهد. API ادمین (`api/admin/smpp.yaml`): فهرست وضعیت bindها و rebind دستی.
- **تست بار**: پایدار ۱۰۰۰ `submit_sm` در ثانیه (سقف TPS تنظیم‌شده) و در اجرای دستی ۵۰۰۰ در ثانیه
  به مدت ۱۵ ثانیه، با Postgres، **بدون گم‌شدن حتی یک DLR**. هدف پلن ۵۰۰ بود.
- `make check` و `make test-integration` سبز هستند.
- باقی‌مانده: انتخاب رهبر برای bind بین چند نمونه gateway (فعلاً فقط یک نمونه اجرا شود)، و
  نگاشت کدهای خطای اختصاصی هر اپراتور پس از بستن قرارداد.

## What is on the branch

| Piece | Where |
|---|---|
| Adapter (config, codec, sessions, submit, receipts, MO, store) | `internal/providers/smpp/*.go` |
| Admin API server (generated + handlers) | `internal/providers/smpp/smppapi/` from `api/admin/smpp.yaml` |
| SMSC simulator (library) | `internal/providers/smpp/smscsim/` |
| Simulator binary | `cmd/smscsim` (`SMSCSIM_ADDR`, `-control` HTTP API) |
| Gateway binary | `cmd/smpp-gateway` (`GATEWAY_METRICS_ADDR`: `/healthz`, `/status`, `/metrics`) |
| Wiring | `internal/app/wire_smpp.go` (+ `wire_smpp_integration_test.go`) |
| Tables | `migrations/20261201233704_smpp_connector.sql` |

## Decisions

1. **Library: `github.com/linxGnu/gosmpp` v0.3.1 (codec only), own session layer.**
   `fiorix/go-smpp` has had no commit since 2021-04 and no tagged release, no
   request windowing (only a rate limiter) and weak TLV handling. gosmpp is maintained
   (v0.3.1, 2024-11), has complete PDU/TLV/UDH types and data codings. Its `Session`
   is not used because: `NewSession` dials synchronously (a provider factory must not
   block on the network), rebind uses a fixed interval without backoff or jitter, the
   window is a `uint8` (≤ 255; our `windowSize` goes to 1000) and responses come back
   through callbacks we would have to re-correlate anyway; it also has no server side
   for the simulator. So `pdu`/`data` marshal and unmarshal PDUs, and framing,
   sequence numbers, windowing, enquire_link, rebind and correlation are ours
   (`session.go`, `bind.go`). `deliver_sm` is decoded by our own parser
   (`deliver.go`) because gosmpp drops unknown `data_coding` values and fails on a
   malformed UDH.
2. **Splitting = pricing.** Bodies are split with `smsparts.Split` (udh8, sar), so the
   number of `submit_sm` equals the parts the core priced. GSM-7 goes out as
   `data_coding 0` unpacked (one septet per octet, the SMPP norm), everything else as
   UCS-2 (`data_coding 8`). Deviation: **udh16** carries a 7-octet UDH, so its parts hold
   152 septets / 66 UCS-2 units and a body right at a part boundary may need one more
   segment than priced (we pay the extra segment, the customer does not). `payload`
   sends the whole body in one `submit_sm` (`message_payload` TLV).
3. **Segments.** Each recipient's segments go out in order (pipelined across recipients
   up to every bind's window). Folding follows `providers.RecipientResult`: first segment
   refused/not sent → that outcome, nothing more sent; all accepted → Accepted; a later
   segment refused/unanswered → Ambiguous (`smpp.partial` / `smpp.no_response`). A
   throttled later segment is resent up to 3 times first. The account's token bucket
   has two priorities: later segments of a started message always get the next token
   before the first segment of a new one, so concurrent submit jobs never leave a
   message half-sent because its continuation starved (30s budget per continuation). The segment rows of a partial
   message record the missing segments as UNDELIVERED, so the receipt of the accepted
   ones settles the AMBIGUOUS message as UNDELIVERED (it cannot arrive whole).
4. **Mapping persisted before Submit returns** (`smpp_messages`, `smpp_segments`,
   `RecordSubmits` with retries). A receipt racing the persist waits for it (in-memory
   registry filled when `submit_sm_resp` is read), then a 2s grace (tx_rx: the receipt
   may overtake the response on the other connection). Still unknown → acknowledged and
   dropped (counted as `receipts_nomatch`): redelivery could never match it.
5. **Acknowledgement policy** (`inbound.go`): `ESME_ROK` only after the segment status is
   stored and, when the aggregate changed, the sink accepted it; sink or store error →
   `ESME_RX_T_APPN` (SMSC redelivers); out of handler capacity (512 per adapter) →
   `ESME_RX_T_APPN`; unparsable body / `data_sm` → `ESME_RX_P_APPN`. A message's
   aggregate is reported once per change per process (striped lock + re-read of the
   reported status); the sink must still be idempotent.
6. **Receipt states:** DELIVRD → DELIVERED, UNDELIV/DELETED → UNDELIVERED, EXPIRED →
   EXPIRED, REJECTD → REJECTED_INVALID, UNKNOWN → UNKNOWN, ENROUTE/ACCEPTD →
   SENT_TO_OPERATOR (non-final). Unknown states are acknowledged and ignored.
   `RawCode` = `"<stat> err:<err>"`; `OccurredAt` = when the gateway received the
   receipt (the text dates have no time zone). Receipt ids are matched in the forms
   SMSCs mix up: as sent, without leading zeros, decimal↔hex.
7. **Submit status mapping** (`codes.go`): throttles → Retry/`rate_limited` (+ AIMD rate
   cut and a 1s→30s pause during which new recipients are handed back); `RINVDSTADR` →
   Rejected `REJECTED_INVALID` (route-independent); `RINVSRCADR` → Retry
   `account_blocked`/`sender_line`; TON/NPI/flags/TLV errors → Retry
   `account_blocked`/`account`; `RINVMSGLEN` → Retry `account_blocked`/`capability`;
   everything else (system error, vendor 0x400–0x4FF, unknown) → Retry
   `transient`/`account` until an operator contract documents them.
8. **MO dedupe key:** SMPP gives an MO no id, so `ProviderRef` = hash(account, line,
   sender, concat ref, coding, user data, 5-minute bucket of arrival). A redelivery
   within the bucket (e.g. our `deliver_sm_resp` lost when a bind dropped) dedupes;
   identical texts from one sender within one bucket are treated as one message.
   Concatenated MO parts are stored (`smpp_mo_parts`, serialized by an advisory lock)
   until complete; the part that completes the message is acknowledged only after the
   sink accepted the whole text.
9. **Addresses:** `dest_addr` by `destTon`: 1 → `989…`, 2 → `9…` (NSN), other → `09…`.
   `source_addr` is the sender line as given. `registered_delivery = 1`.
   `validity_period` = relative `YYMMDDhhmmss000R` from `SubmitRequest.ValidityPeriod`.
10. **Capabilities:** Broadcast + P2P (no templates: `SubmitTemplate*` → `CodeUnsupportedKind`,
    failover), `PushDLR`, `Inbound`; `MaxTotalParts = max(10, 5 × tps)` (≤ 5000),
    `MaxRecipientsPerCall = min(that, 1000)` — a call is ~5s of the configured TPS, so
    the account's few concurrent submit jobs stay well inside `WORKER_SOFT_STOP_TIMEOUT`
    (a cancelled call hands its unsent recipients back as Retry anyway).
11. **Plain pgx instead of sqlc** for the store: five tables, array batches (`unnest`),
    an advisory lock; ids are `text` (no cross-module FKs; never fail to persist an id).
12. **Single gateway instance.** Binds are not leader-elected across gateway processes
    (plan §5.3 asks for it). Running two gateways doubles the binds. Follow-up below.

## Integration points

### messaging (submit worker, sink, reconciler)

- **Queues:** in `cmd/smpp-gateway` the `smpp-binder` loop calls
  `a.EnsureQueue(jobs.SubmitQueue(accountID), MaxConcurrency or 4)` for every active SMPP
  account (and `RemoveQueue` + `ProviderManager.Invalidate` when it is no longer active),
  and `a.ProviderManager.Get(account)` so binds open at boot. messaging's reconciler may
  do the same for SMPP accounts in the gateway (idempotent) or skip them.
- **Generic submit worker** (registered by messaging with `a.AddWorkers`, unconditionally):
  in the gateway it gets the adapter with `a.ProviderManager.Get(freshAccount)`, chunks
  by `Capabilities()` (read per chunk), calls `Validate`, then `Submit(ctx, req)` and
  applies the result. Nothing SMPP-specific is needed. Whole-call errors (all with
  nothing sent): `smpp.not_bound` (transient, `RetryAfter` 5s), `smpp.bind_failed`
  (`account_blocked`/`account`: wrong credentials), `smpp.closed` (transient: adapter
  rebuilt/closing), `smpp.throttled` (`rate_limited`, `RetryAfter`), `smpp.cancelled`
  (transient), `smpp.encoding` (permanent request, e.g. sender longer than 21 chars).
  Once the first PDU left, every recipient gets its own result (Retry recipients were
  not sent; Ambiguous ones may have been). `Submit` keeps waiting for responses of
  PDUs already written even when the job ctx is cancelled (soft stop), so a shutdown
  does not turn accepted messages AMBIGUOUS.
- **Sink (`a.EventSink`):** `HandleStatus` gets one update per change of a recipient's
  aggregate, always with `MessageID`, `ProviderRef` (first segment id), `MSISDN`,
  `RawCode`, `OccurredAt`. Possible statuses: SUBMITTED (only to resolve an AMBIGUOUS
  message), SENT_TO_OPERATOR, DELIVERED, UNDELIVERED, EXPIRED, UNKNOWN, REJECTED_INVALID.
  **A push receipt can reach the sink before the submit worker recorded SUBMITTED**
  (the mapping is stored before `Submit` returns, the message row after): per
  `Status.Supersedes` the sink must then return an error (or durably queue a retry), not
  drop it — we answer `ESME_RX_T_APPN` and the SMSC redelivers. `HandleInbound` gets
  `Line` = `dest_addr` as received, `From` canonical when it parses, `Text` decoded,
  `ProviderRef` as in decision 8. Any sink error is never acknowledged upstream.

### integrator

- `GATEWAY_METRICS_ADDR` is read with `os.Getenv` in `cmd/smpp-gateway` (reserved name,
  CLAUDE.md "binaries read their own reserved variable"); please add it to
  `platform/config` if it should be validated like the other addresses.
- `wire_smpp.go` keeps the process's `*smpp.Runtime` in a package-level map keyed by
  `*App` and exposes `a.SMPP()` (status/metrics handler for the gateway main), to avoid
  touching `app.go`. An `App.SMPP` field would be cleaner.
- `StartWorkers` returns `ErrNoWorkers` while no module registered a worker, and then no
  `AddBackground` task (binder, status writer) starts. Fine after messaging merges (it
  registers workers); until then the gateway idles.
- Dependencies added to `go.mod`: `github.com/linxGnu/gosmpp v0.3.1`,
  `golang.org/x/time v0.16.0`, `github.com/oapi-codegen/runtime v1.9.1`,
  `github.com/oapi-codegen/nullable v1.2.0` (the versions `api/admin/README.md` names),
  `gopkg.in/yaml.v3` (test, now direct).
- Process manager stop grace unchanged (`WORKER_SOFT_STOP_TIMEOUT` + 40s): adapter
  `Close` waits up to half its context for submits in flight, then unbinds (≤ 2s).

### core

- No change to `ProviderConfigSMPP` was needed; the adapter accepts exactly its keys,
  `kind` included, with the `core.yaml` defaults, and registers the same parser with
  `providers.WithConfigCheck` (`smpp.CheckConfig`).
- `/provider-accounts/{id}/check` answers 409 `gateway_only` for SMPP; the panel can show
  live state from `GET /smpp/binds?accountId=` instead.
- `wire_smpp.go` reads `a.ProviderAccounts` at run time: `ListActive(ctx, a.DB, KindSMPP)`
  for the binder (with `MaxConcurrency` as the queue size) and `Get` for the rebind
  endpoint (404 / 409 `not_smpp`).

### admin

- `api/admin/smpp.yaml`: `GET /smpp/binds?accountId=` (`providers.read`; state per bind,
  counters, `lastError`, `stale`) and `POST /provider-accounts/{id}/smpp/rebind`
  (`providers.manage`, 202). For the «اتصال‌های SMPP» page.

## Load test (`internal/providers/smpp/load_test.go`)

8 concurrent `Submit` calls of 100 recipients (1 in 5 a 2-part Persian message), 2 TRX
binds, window 100, simulator with 2–10ms response latency and receipts after
100–500ms (out of order). Pass criteria: ≥ 500 `submit_sm`/s sustained, every recipient
accepted, every receipt acknowledged and reported (`receipts_nomatch` = 0).
Measured on the dev machine (Apple M-series, local PostgreSQL 14, 4 pool connections):

| Run | Store | Duration | submit_sm/s | Messages | Lost receipts |
|---|---|---|---|---|---|
| `make test` (tps 1000) | memory | 5.8s | 1006 | 4 900 | 0 |
| `make test-integration` (tps 1000) | Postgres | 10.7s | 997 | 8 900 | 0 |
| `SMPP_LOAD_TPS=5000 SMPP_LOAD_SECONDS=15` | memory | 15.2s | 5012 | 63 400 | 0 |
| `SMPP_LOAD_TPS=5000 SMPP_LOAD_SECONDS=15` | Postgres | 15.2s | 4883 | 61 700 | 0 |

At 1000 TPS the rate is the configured cap (the limiter, not the adapter, limits); at
5000 TPS Postgres with 4 test connections starts to be the bottleneck (4883/s, and the
receipt backlog took 5.9s to drain after the load stopped instead of 0.5s in memory).
`TestConcurrentCallsNeverSplitMessages` covers 4 concurrent calls of 2-part messages at
a low TPS: no message is left half-sent.

## Running locally

```sh
cd backend && make env session=smpp && make db && make migrate
go run ./cmd/smscsim -control 127.0.0.1:8386     # SMSCSIM_ADDR = 127.0.0.1:8385
make run-worker & make run-gateway                # gateway metrics on 127.0.0.1:8383
# account config: {"kind":"smpp","host":"127.0.0.1","port":8385,"systemId":"tekma"}
curl -X POST '127.0.0.1:8386/mo?system=tekma&from=989121234567&to=3000&text=hello'
```

## Open questions (operator contract)

- Number format and `dest_addr_ton/npi` the operator expects (we default to TON 1 /
  NPI 1, `989…`); whether `data_coding 0` means GSM 03.38 or Latin-1 on their SMSC.
- Vendor `command_status` codes (0x400–0x4FF) and their meaning (blacklist, DND, credit)
  to map them to precise outcomes; whether REJECTD receipts mean blacklist.
- Message id format in receipts (we accept decimal/hex mix-ups), whether they send
  receipts or MO as `data_sm` (refused today), bind/window/TPS limits per account.

## Not done / follow-ups

- Leader election per bind across gateway instances (one gateway per account set).
- `data_sm` (receipts or MO via data_sm) is refused with `ESME_RX_P_APPN`.
- No TLS/VPN transport (plain TCP; operators typically require an IPsec VPN or a
  leased line at the network level).
- `submit_multi` and `schedule_delivery_time` are not used (the core defers itself).
- Metrics are hand-written Prometheus text; no client library.
- The plan's Redis hot path for the id mapping is not needed at the measured rates
  (Postgres only).
