# Target Architecture & Technology Stack for a High-Throughput Multi-Tenant A2P SMS Platform / CPaaS (Iran, 2026)

> Research notes compiled 2026-12-01. Scope: engineering basis for a new Iranian SMS panel + developer API that aims to out-engineer Kavenegar, MeliPayamak and IPPanel. Everything under "Cited Findings" has a source URL. Everything under "Inferences" is the researcher's engineering judgement and should be presented as recommendation or opinion, not fact. GitHub star/activity numbers were pulled live from the GitHub REST API on 2026-12-01.

---

## 1. How do leading CPaaS companies architect their messaging pipelines?

### Takeaway
The best public primary source is Infobip. It runs mostly on its own on-prem hardware in 35+ data centers. Its core message relay is Java/Kotlin, it uses RabbitMQ and Redis for the low-latency delivery path, Kafka as the central data pipeline, and PostgreSQL, SQL Server, ClickHouse and Cassandra for storage. Twilio's public material mostly covers Segment, not Twilio Messaging. It shows Kafka with partitions keyed by message ID, Go workers and RocksDB for exactly-once deduplication, per-destination queues to isolate slow endpoints, and, on the product side, per-sender queues with MPS throughput and a validity-period TTL. Telnyx (Elixir/OTP) and MessageBird/Bird (Go) are known only from job postings. No public architecture material was found for Plivo or Sinch.

### Cited Findings
**Infobip (primary source: Infobip engineering handbook)**
- Infrastructure: "A large part of Infobip platform runs on on-premise hardware" in colocated data centers worldwide, with some parts on AWS and Azure. Virtualization is mostly Microsoft Hyper-V and VMware ESXi, and Kubernetes is used "in some cases" (run by IaaS teams or as a cloud service). Infra is managed with Terraform, Chef and Ansible. Load balancing uses external HAProxy or client-side balancing. — [Infobip Handbook: Platform Architecture](https://infobipengineering.gitbook.io/handbook/tech-stack-and-architecture/platform-architecture)
- The CPaaS core is "message relay services, accompanied with routing logic and billing-related services". It connects to hundreds of operators. **Redis and RabbitMQ handle queuing and caching for delivery** "in a fraction of the second", and most of this layer is Java and Kotlin. — [Infobip Handbook: Platform Architecture](https://infobipengineering.gitbook.io/handbook/tech-stack-and-architecture/platform-architecture)
- Languages: primarily JVM (Java/Kotlin) with a large .NET community. **Go is used mainly for infrastructure**. The telco stack uses **C/C++ for direct operator-network connections**, and Python/Bash for scripting. — [Infobip Handbook: Platform Architecture](https://infobipengineering.gitbook.io/handbook/tech-stack-and-architecture/platform-architecture)
- Data layer: SQL Server and PostgreSQL clusters, with **Kafka as the central streaming platform**, plus ClickHouse, Cassandra and Elasticsearch. ML is used for fraud detection. The SaaS layer also uses MongoDB. — [Infobip Handbook: Platform Architecture](https://infobipengineering.gitbook.io/handbook/tech-stack-and-architecture/platform-architecture)
- Observability: VictoriaMetrics, Prometheus and Grafana (Faro), Azure Data Explorer for logs, Opsgenie for alerting. — [Infobip Handbook: Platform Architecture](https://infobipengineering.gitbook.io/handbook/tech-stack-and-architecture/platform-architecture)
- The customer portal is React + TypeScript with a micro-frontend architecture and a Java/Kotlin backend. The telco products include an SMSC and sGate, an SMS firewall. — [Infobip Handbook: Platform Architecture](https://infobipengineering.gitbook.io/handbook/tech-stack-and-architecture/platform-architecture)
- Scale: 35+ data centers, 1,600+ physical servers, 37,000+ VMs, 4,600+ application types and 43,000+ production instances. Over 700 relational DB servers hold 600+ TB of working data. **The central Kafka pipeline processes more than 800,000 messages/s.** The system handles **over 30,000 client messages/s**, peaks above 50,000 API requests/s, and has direct connections to 650+ mobile network operators. Over 100 teams deploy more than 2,000 times a day. — [Infobip Handbook: The Scale of Our Systems](https://infobipengineering.gitbook.io/handbook/tech-stack-and-architecture/the-scale-of-our-systems)
- Infobip job postings name Java 21+ with Spring Boot, Kafka, Redis, Kubernetes, Prometheus and Grafana. — [Builtin job posting](https://builtin.com/job/senior-software-engineer/6545773)

**Twilio / Twilio Segment (primary: Twilio blog and docs)**
- Segment's exactly-once dedup pipeline logs incoming messages to a Kafka input topic **partitioned by messageId**, so the same ID always reaches the same consumer. A Go worker per partition checks an embedded **RocksDB** store, publishes new IDs to an output topic and drops duplicates. The output topic serves as "both our write-ahead-log, and our end source of truth". About 0.6% of events in a 4-week window were duplicates. Over roughly 3 months it processed 200B messages and stored about 60B keys (1.5 TB). The dedup window is limited by size rather than time, so it shrinks under load instead of failing. Clients generate UUIDv4 messageIds, and the API assigns one if missing. — [Twilio blog: Delivering billions of messages exactly once](https://www.twilio.com/en-us/blog/insights/exactly-once-delivery)
- Segment's Centrifuge re-architected delivery so that events go to **separate queues per downstream endpoint**, keeping a slow destination from stalling the others. It describes Kafka as the core building block of all its streaming pipelines, at nearly 1M messages/s. — [Twilio blog: Centrifuge](https://www.twilio.com/en-us/blog/archive/2018/introducing-centrifuge)
- Twilio Messaging (product behavior): a US long code sends 1 segment/s and a short code can send over 100 segments/s. Messages wait in a per-sender queue, and the `ValidityPeriod` parameter (seconds) caps how long a message may stay queued. When it is exceeded, error 30036 is raised and the message is not sent, and customers are not charged for messages that hit the timer. — [Twilio error 30036](https://twilio.com/docs/api/errors/30036); [Twilio blog: Validity Period](https://www.twilio.com/en-us/blog/archive/2017/take-more-control-of-outbound-messages-using-validity-period-html)
- From 12 May 2025 Twilio raised the default queue TTL and validity period for SMS/MMS from 4 to 10 hours. — [Twilio changelog Apr 14 2025](https://www.twilio.com/en-us/changelog/extension-of-configurable-queue-ttl-validity-period). Under the older behavior, when the queue for a From number exceeded 4 hours, new messages were rejected with 21611 (or failed with 30001 under Messaging Services). — [Twilio error 21611](https://twilio.com/docs/errors/21611)

**Telnyx, MessageBird/Bird, Plivo, Sinch**
- Telnyx job postings say it uses **Elixir/OTP extensively** across its telephony platform, on a distributed microservice architecture handling real-time traffic. One posting lists Elixir, Erlang, RabbitMQ, Kafka, ETS, Mnesia, Cassandra, Redis, Docker, Kubernetes, Consul, Jenkins and Prometheus. These are job ads, not an architecture document. — [Builtin: Telnyx Senior SE Elixir](https://builtin.com/job/senior-software-engineer-elixir-brazil/8597240); [Builtin: Telnyx Elixir Mobile Core](https://builtin.com/job/software-engineer-elixir-mobile-core/9016639)
- MessageBird hires Senior Software Engineers in **Go** for its communication-product squads. — [golang.cafe MessageBird job](https://golang.cafe/jobs/MessageBird-Senior-Software-Engineer-Go-vPrBfTZ8cowpmhCIQiEp)
- A third-party interview-prep article describes Twilio's architecture as a global API layer, a durable messaging log, routing and delivery services, and a webhook system for status. It is **not an official Twilio source**. — [Educative: Twilio System Design](https://www.educative.io/blog/twilio-system-design-interview)

### Inferences
- The industry pattern that generalizes is: (1) an API/ingest tier that persists and acks fast; (2) a durable log or queue; (3) routing and billing services; (4) per-carrier or per-sender delivery workers that hold the SMPP binds and enforce throughput; (5) asynchronous DLR ingestion and correlation; (6) webhook fan-out to customers; (7) a separate analytics pipeline (Kafka → ClickHouse). Infobip's split, with RabbitMQ/Redis on the hot delivery path and Kafka for the data and analytics pipeline, is a pragmatic model to copy.
- Infobip running mostly on on-prem hardware with Hyper-V/VMware and only partial Kubernetes suggests a world-class CPaaS does not need hyperscaler cloud. This matches Iran, where the platform must run on local data centers or Iranian clouds.
- Twilio's per-sender queue + MPS + ValidityPeriod model maps directly onto Iranian "lines" (sender numbers / shortcodes). Each line or operator link gets its own queue, a TPS limit and a TTL after which the message fails and is refunded. This is a feature Iranian panels could expose to developers explicitly.
- Segment's dedup design (partition by idempotency key + local KV store + size-bounded window) is a proven blueprint for dedup at billions of rows. At Iranian startup scale, Redis `SET NX` with TTL or a Postgres unique index is enough initially.

### Gaps
- No primary engineering source was found for **Twilio Messaging's** internal stack (languages, broker). Only Segment-era posts exist publicly.
- No public engineering material was found for **Plivo** (no engineering content according to StackShare, [stackshare.io](https://stackshare.io/companies/plivo/blog)) or **Sinch**. Their languages and brokers are unknown.
- Bird/MessageBird's core SMS backend language is inferred only from Go job ads. No Erlang evidence was found.
- No primary source was found describing multi-region active-active design for any CPaaS's SMPP layer.

---

## 2. SMPP essentials, libraries by language, open-source gateways and test simulators

### Takeaway
SMPP v3.4 over TCP is the de facto carrier interface. The core concepts are TX/RX/TRX binds, windowed `submit_sm` (throughput ≈ window / RTT), `deliver_sm` carrying DLRs with the `id: sub: dlvrd: submit date: done date: stat: err:` text format, `enquire_link` keep-alives every 30–60 s, and UDH concatenation (UCS-2: 70 characters single, 67 per part). Persian always needs UCS-2. The healthiest maintained libraries in 2026 are Go's fiorix/go-smpp and linxGnu/gosmpp, Java's jSMPP (Cloudhopper is archived), Elixir's smppex and Python's smpplib. Rust options exist but are immature. Jasmin is the most capable open-source gateway (Python/Twisted + RabbitMQ + Redis), but its last release was in 2023 and users have reported throughput issues. It suits prototyping and reference better than being the core.

### Cited Findings
**Protocol essentials (from carrier/aggregator docs, not the spec text itself)**
- Bind types are transmitter, receiver or transceiver. To receive DLRs you must bind as receiver or transceiver. Infobip allows up to 4 sessions by default, states "no other throughput (TPS) limitations besides internet speed", uses a 30 s keep-alive/message timeout and offers TLS on a separate port. — [Infobip SMPP specification](https://www.infobip.com/docs/essentials/api-essentials/smpp-specification.md)
- DLR format: delivered in the `short_message` of a `deliver_sm` as `id:{message_id} sub:{…} dlvrd:{…} submit date:{…} done date:{…} stat:{…} err:{…}`. Statuses are DELIVRD, EXPIRED, UNDELIV, ACCEPTD, UNKNOWN, ENROUTE and REJECTD. DLRs are spread evenly across the receiving sessions, and GSM error codes can come in TLV 0x423. — [Infobip SMPP specification](https://www.infobip.com/docs/essentials/api-essentials/smpp-specification.md)
- data_coding: 0/1 = GSM7, 3 = Latin-1, **8 = UCS-2**. `submit_sm_resp` errors include 0xFF (insufficient balance), 0x0A (invalid source), 0x0B (invalid destination) and 0x0C (duplicate message ID). — [Infobip SMPP specification](https://www.infobip.com/docs/essentials/api-essentials/smpp-specification.md)
- **UCS-2 allows 70 characters unsegmented and 67 per segment when concatenated**, because the UDH takes part of each segment. Concatenation sets the UDHI bit (0x40) in `esm_class` and prefixes each segment with a UDH holding the reference number, total parts and part number. — [Infobip SMPP docs](https://www.infobip.com/docs/developer-resources/telecom-protocols/smpp); [Wavix SMPP docs](https://docs.wavix.com/messaging/smpp)
- Windowing: Wavix and Sinch recommend a window of 10 outstanding requests, and Wavix limits accounts to 20 requests/s by default. Sinch notes throughput can be restricted by the receiving operator's capacity. — [Wavix SMPP](https://docs.wavix.com/messaging/smpp); [Sinch SMPP](https://developers.sinch.com/docs/sms/smppold)
- With one `submit_sm` in flight, throughput is capped at 1/RTT. Windowing is what lifts throughput (≈ window / RTT). — [DEV: SMPP window size, RTT and throughput math](https://dev.to/smsrtdev7273/your-smpp-bind-is-idle-90-of-the-time-window-size-rtt-and-the-throughput-math-8b4)
- `enquire_link` intervals vary: Infobip says at least every 30 s when idle and Sinch recommends 60 s. Clickatell requires at least one every 5 minutes and recommends once a minute. — [Infobip SMPP docs](https://www.infobip.com/docs/developer-resources/telecom-protocols/smpp); [Sinch](https://developers.sinch.com/docs/sms/smppold); [Clickatell PDU details](https://docs.clickatell.com/archive/channels/sms-smpp-api-archived/smpp-api-pdu-details/)

**SMPP libraries (GitHub stats as of 2026-12-01 via GitHub API)**

| Lang | Library | Stars | Last push | Notes |
|---|---|---|---|---|
| Go | [fiorix/go-smpp](https://github.com/fiorix/go-smpp) | 260 | 2026-11-27 | SMPP 3.4. Forks include an `smpptest` test server and LATIN-1/UCS-2 text transforms ([pkg.go.dev fork](https://pkg.go.dev/github.com/whereMyCleanCode/go-smpp/v2)) |
| Go | [linxGnu/gosmpp](https://github.com/linxGnu/gosmpp) | 199 | 2026-07-13 (latest release v0.3.1, 2024-11-28) | SMPP 3.4. Since v0.1.4 it is event-based and fully manages session, connection, errors and rebinding ([pkg.go.dev](https://pkg.go.dev/github.com/cloudnumbering/gosmpp)) |
| Go | [ajankovic/smpp](https://github.com/ajankovic/smpp) | 28 | 2024-03 | small |
| Java | [twitter-archive/cloudhopper-smpp](https://github.com/twitter-archive/cloudhopper-smpp) | 385 | 2021-08 | **Archived**. NIO, SMPP 3.3/3.4/most of 5.0, thousands of binds with few resources, client and server ([fork README](https://github.com/vinothtimes/cloudhopper-smpp)) |
| Java | [fizzed/cloudhopper-smpp](https://github.com/fizzed/cloudhopper-smpp) | 310 | 2018-10 | maintained fork, but stale |
| Java | [opentelecoms-org/jsmpp](https://github.com/opentelecoms-org/jsmpp) | 262 | 2026-06-17 (last GitHub release 2.3.11, 2021) | Forum anecdote: easier to start with, but its blocking design caused problems with slow upstreams ([forum thread](https://coderapp.vercel.app/answer/14438164)) |
| Python | [python-smpplib](https://github.com/python-smpplib/python-smpplib) | 192 | 2026-11-14 | |
| Elixir | [funbox/smppex](https://github.com/funbox/smppex) | 108 | 2026-04-22 | MIT |
| Node | [farhadi/node-smpp](https://github.com/farhadi/node-smpp) | 434 | 2023-12-28 | stale |
| Rust | [Rusmpp/Rusmpp](https://github.com/Rusmpp/Rusmpp) | 15 | 2026-11-01 | low-level SMPP **v5** library, with a separate tokio client crate `rusmppc` ([docs.rs rusmpp](https://docs.rs/crate/rusmpp/latest), [rusmppc](https://docs.rs/crate/rusmppc/0.2.3)) |
| Rust | smpp34 crate | n/a | n/a | pure-Rust SMPP 3.4, tokio client and server, rustls TLS ([docs.rs smpp34](https://docs.rs/crate/smpp34/1.5.0)) |

**Open-source gateways / panels / simulators**
- **Jasmin** ([jookies/jasmin](https://github.com/jookies/jasmin)): 1,220 stars, last push 2026-04-26, **latest release 0.11.0 on 2023-11-10** (GitHub API). It is written in Python on Twisted. Its components are jCli (telnet admin), SMPP Client Manager, Router, DLR Thrower, DeliverSM Thrower, REST and HTTP APIs, and an SMPP Server API. — [Jasmin architecture docs](https://docs.jasminsms.com/en/latest/architecture/index.html). "RabbitMQ is used heavily by Jasmin as its core AMQP", and "Redis is used mainly for mapping message ID's when receiving delivery receipts". Its Kubernetes manifests are a proof-of-concept for stress tests, and it exposes Prometheus `/metrics`. — [Jasmin installation docs](https://docs.jasminsms.com/en/latest/installation/index.html)
- Jasmin field reports: one Stack Overflow answer reports millions of messages load-balanced over 4 SMSCs without issues ([SO archive: Kannel vs Jasmin](https://kiwix.lema.org/stackoverflow.com_en_all_2023-11/questions/30590964/kannel-vs-jasmin-sms)). A user has run it in production since 2016 on a 3-server Docker/Rancher cluster, while another reported an unresolved drop to about 1 TPS under Docker ([Jasmin Google Group](https://groups.google.com/g/jasmin-sms-gateway/c/OscMYeBZ0fg), [Very Low MPS thread](https://groups.google.com/g/jasmin-sms-gateway/c/3McRL4hKyQc)).
- **Kannel** is described as designed to link HTTP-based services to SMSCs and as a lightweight HTTP-to-SMPP converter. Jasmin is described as having built-in routing, billing and an SMPP server/client. — [SO archive](https://kiwix.lema.org/stackoverflow.com_en_all_2023-11/questions/30590964/kannel-vs-jasmin-sms); [Telarvo blog](https://blog.telarvostore.com/?p=1690)
- **PlaySMS** ([playsms/playsms](https://github.com/playsms/playsms)): PHP, 895 stars, last push 2026-07-08.
- **Simulators:** [melroselabs/smpp-smsc-simulator](https://github.com/melroselabs/smpp-smsc-simulator) is C++, 66 stars, last push 2023-07. [ukarim/smscsim](https://github.com/ukarim/smscsim) is Go, 22 stars, last push 2026-11. The go-smpp `smpptest` package provides an in-process test SMSC ([pkg.go.dev](https://pkg.go.dev/github.com/whereMyCleanCode/go-smpp/v2)).

### Inferences
- Persian text cannot be encoded in GSM-7, so practically all Persian traffic is UCS-2 (data_coding 8): 70 characters for one part and 67 per part when concatenated. The billing and part-counter must model this exactly. Mixed Latin/Persian text and Persian digits vs ASCII digits also matter, because any non-GSM character forces UCS-2. A "smart encoding" feature can save customers money and is a differentiator: warn when a single Persian character forces UCS-2 in an otherwise Latin message, or normalize Arabic "ي/ك" to Persian "ی/ک" consistently.
- The GSM-7 limits of 160 single / 153 per concatenated part are standard but were not re-verified in this session.
- Prefer UDH (8-bit reference) for concatenation and confirm per operator. Some SMSCs prefer the SAR TLVs or `message_payload`, so the encoder should be configurable per operator link.
- Recommended core library: Go's fiorix/go-smpp (most recently active) or linxGnu/gosmpp (event-based with auto-rebind). Either may need forking and hardening (windowing, async `submit_sm_resp` correlation by sequence number, throttling backoff on ESME_RTHROTTLED, reconnection with jitter). If Java is chosen, jSMPP is maintained but blocking, and Cloudhopper is archived, so the team would effectively own a fork.
- Do not build the core on Kannel or Jasmin. Kannel's architecture and the maintenance status of both are dated, and Jasmin's Python/Twisted single-process design and 2023 release cadence are risky for a company whose differentiator is the gateway. Jasmin is still valuable as a reference design (RabbitMQ for queues, Redis for DLR ID mapping) and as a test peer.
- Build an internal SMSC simulator early, for example from smscsim or go-smpp `smpptest`. It should inject configurable latency, throttling errors, DLR delays, DLR loss and out-of-order DLRs, so CI can load-test the gateway without operator links.

### Gaps
- The SMPP v3.4 specification text itself was not retrieved (a primary-source gap). The protocol details above come from carrier and aggregator docs.
- The maintenance status of Kannel (last stable release date) could not be verified. kannel.org is reachable, but release dates were not extracted.
- The concrete SMPP parameters of Iranian operators (Hamrah-e Aval/MCI, Irancell, Rightel, TCI) were not found publicly: window sizes, TPS per bind, DLR formats, whether they deliver DLRs as `deliver_sm` or via HTTP, concatenation method and message_id format.
- The latest jSMPP version on Maven Central was not checked (GitHub releases stop at 2.3.11 in 2021, but the repo is active).

---

## 3. Message pipeline design (queues, outbox, idempotency, priority lanes, rate limiting, scheduling, dedup, filtering, routing, DLR state machine)

### Takeaway
Use a transactional outbox from the OLTP DB into a durable broker, idempotency keys end to end (an IETF `Idempotency-Key` header plus a client `localid`/messageId), separate priority lanes (OTP/transactional vs bulk) with independent queues and capacity, Redis token-bucket limiters (atomic Lua) per tenant, per line and per operator link, and a DLR correlation store mapping operator message_id to internal ID. Broker benchmarks found are secondary and workload-dependent. Choose by semantics: Kafka/Redpanda-style logs for the event and analytics backbone, RabbitMQ or NATS JetStream for per-route work queues.

### Cited Findings
- **Transactional outbox:** store outgoing messages in an outbox table in the same DB transaction as the business change, and have a separate relay publish them to the broker (via polling publisher or transaction-log tailing). "Messages are guaranteed to be sent if and only if the database transaction commits". The relay may publish duplicates, so consumers must be idempotent. — [microservices.io: Transactional outbox](https://microservices.io/patterns/data/transactional-outbox.html)
- **Idempotency-Key header:** an IETF httpapi draft (draft-07, Oct 2025) defines an `Idempotency-Key` request header so clients can safely retry POST/PATCH. The key is client-generated, and its uniqueness scope is defined by the resource owner. — [IETF draft-ietf-httpapi-idempotency-key-header-07](https://www.ietf.org/archive/id/draft-ietf-httpapi-idempotency-key-header-07.html)
- **Kavenegar** implements idempotency via a `localid` parameter. If the ID already exists no new message is sent and the existing record is returned. This is documented for send/sendarray/tts but **not for the OTP `verify/lookup`**. — [Kavenegar REST docs](https://kavenegar.com/rest.html)
- **Exactly-once at scale** (Segment): partition by messageId, local RocksDB dedup, output topic as source of truth, size-bounded dedup window. — [Twilio blog](https://www.twilio.com/en-us/blog/insights/exactly-once-delivery)
- **Isolation by destination:** Segment's Centrifuge moved to separate queues per downstream endpoint after shared-queue slowdowns. — [Twilio blog: Centrifuge](https://www.twilio.com/en-us/blog/archive/2018/introducing-centrifuge)
- **Rate limiting:** Stripe runs 4 types of limiters in production, the request rate limiter being the most important. It uses a token bucket per user, implemented in Redis. — [Stripe blog: Scaling your API with rate limiters](https://stripe.com/blog/rate-limiters). Redis's reference token bucket runs as a **Lua script executed atomically** on the server, avoiding races between distributed workers. — [Redis docs: token bucket rate limiter](https://redis.io/docs/latest/develop/use-cases/rate-limiter/index.html.md)
- **Per-sender throughput and queue TTL** (Twilio): per-number MPS (long code 1/s, short code 100+/s), a queue TTL/ValidityPeriod (default now 10 h), and failure with no charge after expiry. — [Twilio changelog](https://www.twilio.com/en-us/changelog/extension-of-configurable-queue-ttl-validity-period); [Twilio error 30036](https://twilio.com/docs/api/errors/30036)
- **Infobip** uses RabbitMQ + Redis for delivery queuing and caching "in a fraction of the second" and Kafka as the central data pipeline (800k msg/s). — [Infobip Handbook](https://infobipengineering.gitbook.io/handbook/tech-stack-and-architecture/platform-architecture)
- **Broker comparisons (secondary, treat as indicative):** a request/reply benchmark of RabbitMQ 4.2, Kafka 4.2 (KRaft) and NATS 2.12 JetStream found Kafka far slower on request/reply (about 35.9 s vs about 0.94 s for 50K × 256 B). The author attributes this to the pattern (4 broker operations vs 1 round-trip), not raw throughput. — [Broker throughput benchmark](https://petrolmuffin.github.io/BrokersPerformance); [DEV: writingmuffin](https://dev.to/writingmuffin/message-broker-throughput-rabbitmq-vs-kafka-vs-nats-11hd). Redis Streams with default RDB-only persistence can lose minutes of messages on crash. — [DEV: Kafka vs Redis Streams vs NATS 2026](https://dev.to/young_gao/real-time-event-streaming-kafka-vs-redis-streams-vs-nats-in-2026-34o1)
- **Building blocks (GitHub API, 2026-12-01):** [Apache Kafka](https://github.com/apache/kafka) 34.4k stars, Apache-2.0. [NATS server](https://github.com/nats-io/nats-server) 21.3k stars, Apache-2.0. [Redpanda](https://github.com/redpanda-data/redpanda) 12.7k stars, which the GitHub API **reports as archived** (last push 2026-11-12; reason not investigated). [River](https://github.com/riverqueue/river) is a Postgres-backed Go job queue (6.0k stars). [pgmq](https://github.com/pgmq/pgmq) is a Postgres message queue (5.4k). [Hatchet](https://github.com/hatchet-dev/hatchet) has 8.4k stars and [Temporal](https://github.com/temporalio/temporal) 24.8k.
- **Iranian regulatory filtering input:** the TCI/operator "blacklist" (لیست سیاه مخابرات) holds numbers that blocked advertising SMS. According to a panel operator, advertising lines cannot send to them but service lines can. Panels advise cleaning lists in the panel and appending «لغو11» (opt-out keyword) to ad messages. This is a competitor blog, not a regulator source. — [MeliPayamak: what is blacklist](https://www.melipayamak.com/blog/posts/what-is-black-list/); [MeliPayamak: avoid SMS blocking 2026](https://www.melipayamak.com/blog/posts/avoid-sms-blocking-guide/)

### Inferences (recommended pipeline design)
- **Stages:** API gateway → validation (number normalization to E.164 / 98xxxxxxxxxx, encoding detection and part counting, template and content checks) → **wallet reservation** → persist message + outbox row in Postgres (one transaction) → relay publishes to the broker → **router** picks the operator link by prefix (MCI 0991/0912…, Irancell 093x/090x, Rightel 092x) and policy (cost, quality, failover) → per-link delivery workers (own the SMPP binds, window, TPS bucket) → `submit_sm_resp` maps the operator message_id to the internal ID (in Redis with a TTL of about 72 h, plus Postgres) → the DLR receiver correlates the `deliver_sm` DLR → status state machine → billing capture or refund → webhook dispatcher → events to Kafka → ClickHouse.
- **Status state machine** (suggested): `accepted → queued → submitted (submit_sm_resp OK) → delivered | undelivered | expired | rejected`, plus `failed` (pre-submit, e.g. blacklist or insufficient balance) and `unknown` (DLR never arrived within the TTL). Use monotonic transitions so a late DELIVRD can still overwrite `unknown`. Keep per-part statuses for multipart messages and aggregate them, because operators return a DLR per part.
- **Priority lanes:** run separate queues, worker pools and SMPP binds (or reserved TPS share) for OTP/transactional vs bulk/marketing, so a 5M-recipient campaign never delays a login OTP. Weighted fair queuing across tenants inside the bulk lane prevents one tenant monopolizing a line.
- **Broker choice for an Iranian startup:** Option A, simplest and robust: RabbitMQ (quorum queues) for per-link work queues, mirroring Infobip, plus Kafka (KRaft) only for the event/analytics stream. Option B, single system: NATS JetStream (Go-native, simple ops) for work queues and events, with ClickHouse ingesting via a consumer. Kafka-only work queues make per-route isolation and delayed retries awkward. Redis Streams is fine for small or ephemeral lanes, but not as the durable system of record. Phase-1 alternative: Postgres-backed queues (River/pgmq) plus the outbox, until throughput demands a broker.
- **Rate limiting:** hierarchical token buckets in Redis (atomic Lua or GCRA): per API key (request rate), per tenant (messages/s), per sender line, and per operator link (TPS agreed in the operator contract). Return IETF `RateLimit`/`RateLimit-Policy` headers (see section 6).
- **Scheduling millions of messages:** store scheduled campaigns as campaign rows plus recipient batches (not millions of individual timers). A scheduler leases due batches (`SELECT … FOR UPDATE SKIP LOCKED` on a partitioned `scheduled_at` index) and expands them into the queue just in time, honoring Iranian legal send windows for ad SMS and the per-line TPS. Temporal/Hatchet are an option for campaign workflows but add operational weight.
- **Dedup:** dedup at three levels: the API idempotency key (24 h store), duplicate recipients within a campaign, and an optional "same text to same number within N minutes" guard. A Redis `SET NX` with TTL, keyed by tenant + key, is enough initially, following Segment's approach.
- **Filtering:** global blacklist (TCI/operator), tenant-level opt-outs, keyword opt-out handling (MO «لغو11» → tenant blacklist), and content moderation (template approval for service lines, keyword/regex plus ML classification for ad content and phishing URLs).
- **Routing engine:** a rule table keyed by (destination operator, message class, tenant tier) → ordered list of links with weights. Use a health score per link (bind state, `submit_sm_resp` error rate, DLR success rate over a sliding window, latency), automatic failover when the health score drops, and least-cost selection among healthy links. In Iran, the routes are mostly direct operator links plus aggregator links.

### Gaps
- No primary-source, vendor-neutral 2025–2026 benchmark comparing Kafka, Redpanda, RabbitMQ Streams, NATS JetStream and Redis Streams under SMS-like workloads was found. SoftwareMill's mqperf ([softwaremill.com/mqperf](https://softwaremill.com/mqperf/)) was surfaced but not reviewed.
- Why the Redpanda GitHub repo shows as archived (relocation? licensing change?) was not investigated. Verify before adopting Redpanda.
- No official CRA (سازمان تنظیم مقررات) document on ad-SMS rules (blacklist, send-time windows, «لغو11») was retrieved. Only competitor blogs were found.

---

## 4. Data layer (OLTP, analytics, search, cache, object storage, retention)

### Takeaway
The CPaaS reference (Infobip) combines relational OLTP (PostgreSQL/SQL Server), Kafka, ClickHouse for analytics, Cassandra, Elasticsearch and Redis. For an Iranian startup, PostgreSQL (time-partitioned message tables) + Redis + ClickHouse (message/DLR analytics fed from Kafka/NATS) + S3-compatible object storage covers the need. Wide-column stores are optional at startup scale.

### Cited Findings
- Infobip's data layer: SQL Server and PostgreSQL clusters, Kafka as the central streaming platform, plus ClickHouse, Cassandra and Elasticsearch. The SaaS layer adds Redis, ClickHouse, MS SQL, PostgreSQL and MongoDB. — [Infobip Handbook](https://infobipengineering.gitbook.io/handbook/tech-stack-and-architecture/platform-architecture)
- Infobip scale: 700+ relational DB servers, 9,000+ databases and 600+ TB of working data. — [Infobip Handbook: Scale](https://infobipengineering.gitbook.io/handbook/tech-stack-and-architecture/the-scale-of-our-systems)
- Segment's dedup uses RocksDB on local disk, keeping data on disk and only indexes in memory for cost reasons. — [Twilio blog](https://www.twilio.com/en-us/blog/insights/exactly-once-delivery)
- Jasmin uses Redis to map message IDs for DLR correlation. — [Jasmin installation docs](https://docs.jasminsms.com/en/latest/installation/index.html)
- ClickHouse: 51.3k GitHub stars, Apache-2.0, actively developed (GitHub API, 2026-12-01). — [ClickHouse/ClickHouse](https://github.com/ClickHouse/ClickHouse)
- Kavenegar's `select`/`latestoutbox` reporting APIs require IP allowlisting, and some outbox listing endpoints say pagination is "coming soon". This suggests reporting queries are expensive on its backend. — [Kavenegar REST docs](https://kavenegar.com/rest.html)

### Inferences
- **OLTP:** PostgreSQL 16/17 with native declarative partitioning of `messages` by time (daily or weekly), with `tenant_id` leading in indexes and pg_partman for partition rotation. Keep "hot" messages (e.g. 30–90 days) in Postgres for status lookups and API queries. Run Patroni (or the cloud provider's managed PG) for HA and a synchronous replica in a second DC.
- **Analytics:** ClickHouse (ReplicatedMergeTree, partitioned by month, ordered by `(tenant_id, created_at)`), fed by a Kafka/NATS consumer (or ClickHouse's Kafka engine). It powers panel dashboards, delivery-rate reports and per-operator quality monitoring, and can hold billions of rows cheaply with TTL-based retention. TimescaleDB is a viable lighter option if the team wants to stay in Postgres. Druid is overkill. (No benchmark gathered; opinion.)
- **Search:** ClickHouse plus a token/ngram bloom index usually suffices for "search sent messages by text/number". OpenSearch only if full-text search over message bodies becomes a product feature.
- **Cache / fast state:** Redis (Sentinel or Cluster) for rate limiters, idempotency keys, DLR correlation (operator message_id → internal id, TTL of about 3 days), sessions and OTP codes.
- **Object storage:** S3-compatible storage (ArvanCloud Object Storage or a self-hosted MinIO/Ceph RGW) for Excel/CSV contact imports, report exports and archived partitions in Parquet. Generate exports asynchronously with signed URLs.
- **Retention:** define tiers: message bodies hashed or redacted after N days for privacy, metadata kept longer for billing and legal (Iranian lawful-interception or regulator retention requirements must be confirmed). Drop old Postgres partitions after archiving to ClickHouse or Parquet.

### Gaps
- No primary sources were gathered on TimescaleDB vs ClickHouse vs Druid benchmarks for CDR-like workloads.
- Iranian legal data-retention requirements for SMS content and metadata were not found.
- ArvanCloud/ParsPack object-storage S3 compatibility details were not verified.

---

## 5. Billing & multi-tenancy (prepaid wallet, ledger, pricing, reseller hierarchy, isolation)

### Takeaway
Model billing as a double-entry ledger with two-phase (reserve → post/void) transfers: reserve credit when a message is accepted, capture on submit or delivery according to policy, and void or refund on pre-submit failure or validity expiry. TigerBeetle's two-phase transfers are a clean reference model, and Twilio explicitly does not charge for messages that expire in queue. The reseller/white-label hierarchy is a tenant tree, with ledger accounts per node and price lists inherited down the tree.

### Cited Findings
- TigerBeetle **two-phase transfers**: a pending transfer reserves amounts in `debits_pending`/`credits_pending` without touching posted balances. It can then be posted (at most the pending amount), voided, or left to expire via a `timeout`. Resolution creates a new transfer referencing the pending one rather than editing it, and a pending transfer resolves only once. Expiry is best-effort. — [TigerBeetle docs: Two-Phase Transfers](https://docs.tigerbeetle.com/coding/two-phase-transfers/); [Transfer reference](https://docs.tigerbeetle.com/reference/transfer)
- The reservation is designed so posting can never violate balance invariants such as `credits_must_not_exceed_debits`. — [TigerBeetle docs](https://docs.tigerbeetle.com/coding/two-phase-transfers/). TigerBeetle was analyzed by Jepsen (version 0.16.11). — [Jepsen: TigerBeetle 0.16.11](https://jepsen.io/analyses/tigerbeetle-0.16.11)
- Twilio: "you won't pay for any messages that reach the validity period timer". — [Twilio blog: Validity Period](https://www.twilio.com/en-us/blog/archive/2017/take-more-control-of-outbound-messages-using-validity-period-html)
- Infobip's CPaaS core pairs message relay with routing logic and **billing-related services** as first-class components. — [Infobip Handbook](https://infobipengineering.gitbook.io/handbook/tech-stack-and-architecture/platform-architecture)
- Infobip's SMPP returns command_status 0xFF for insufficient balance at `submit_sm` time, meaning a balance check happens synchronously at submit. — [Infobip SMPP spec](https://www.infobip.com/docs/essentials/api-essentials/smpp-specification.md)
- Kavenegar returns HTTP/body code 418 for insufficient credit. Its `account/info` returns credit, expiry and account type. — [Kavenegar REST docs](https://kavenegar.com/rest.html)

### Inferences
- **Ledger:** start with a Postgres double-entry ledger: an append-only `ledger_entries` table with `debit_account`, `credit_account`, `amount`, `pending/posted/voided` state and an idempotency key, plus a materialized `account_balances` table updated in the same transaction with row locks or `SELECT … FOR UPDATE` on the wallet. Move to TigerBeetle only if ledger write throughput becomes a bottleneck, for example when bulk campaigns reserve millions of parts per minute. TigerBeetle is a specialized system with a smaller talent pool.
- **Campaign reservation:** reserve per campaign batch (e.g. 10k recipients × parts × price), not per message, then reconcile per message. This avoids hot-row contention on the wallet.
- **Charging policy options:** (a) charge on submit and refund on fast failure, which is the common Iranian panel practice; (b) charge on delivery, which is a premium differentiator but exposes the platform to operator-charges-but-no-DLR risk. Expose the policy per price plan.
- **Pricing:** price per part, by operator × line type (service vs advertising) × encoding, with tenant-specific overrides and reseller markups. Store prices in a versioned price list effective-dated so historical invoices are reproducible.
- **Reseller / white-label:** a tenant tree (platform → reseller → sub-reseller → customer). Each node has its own wallet, price list (cost to child = parent's sell price) and branding (domain, logo, sender-name rules). A send debits the customer and credits the reseller margin and platform revenue in one multi-leg ledger transaction.
- **Tenant isolation:** use row-level `tenant_id` on all tables, with Postgres RLS as defense in depth, per-tenant rate limits and queue fairness, and per-tenant API keys and webhook secrets. Large enterprise tenants can get dedicated lines and worker pools.
- **Invoicing:** generate Iranian official invoices (فاکتور رسمی) from the ledger and integrate with the Iranian tax authority's "سامانه مودیان" (taxpayer system) e-invoicing. The integration requirements were not researched.

### Gaps
- No primary CPaaS source detailing its internal ledger design (Twilio/Infobip billing internals) was found.
- Requirements for Iran's سامانه مودیان e-invoicing integration for SMS services were not researched.
- Whether Iranian operators charge on submit or on delivery (which drives refund policy) was not found.

---

## 6. API & developer experience

### Takeaway
The incumbent Kavenegar API (v1 only) puts the API key in the URL path, allows GET for sends, documents no webhook signing or retry policy, and lacks pagination on some endpoints. A modern OpenAPI 3.1 REST API with header auth (scoped API keys), the IETF `Idempotency-Key` and `RateLimit` headers, signed webhooks per the Standard Webhooks spec, cursor pagination and a Twilio-Verify-style OTP resource model would be a clear engineering differentiator. The SDK-generator market shifted in 2026: secondary sources report Stainless was acquired by Anthropic and Fern by Postman. Speakeasy and OpenAPI Generator remain spec-first options.

### Cited Findings
**Competitor baseline (Kavenegar)**
- URL pattern: `https://api.kavenegar.com/v1/{API-KEY}/Scope/MethodName.OutputFormat`. The **API key is in the path**, format is chosen by extension (.json/.xml), and most methods accept GET or POST. — [Kavenegar REST docs](https://kavenegar.com/rest.html)
- Up to 200 receptors per send and 500 IDs per status call. IP throttling returns 429/451 with undocumented windows. Status callbacks are configurable per line, but **payload, retries and signing are not documented**. Pagination is a mix of offset styles, and some outbox endpoints have none ("coming soon"). There is only `v1`, with no versioning or deprecation policy. — [Kavenegar REST docs](https://kavenegar.com/rest.html)

**Standards and specs**
- IETF `Idempotency-Key` header draft-07 (Oct 2025). — [IETF](https://www.ietf.org/archive/id/draft-ietf-httpapi-idempotency-key-header-07.html)
- IETF `RateLimit` / `RateLimit-Policy` response header fields draft-11 (May 2026), usable on both successful and error responses. — [IETF draft-ietf-httpapi-ratelimit-headers-11](https://www.ietf.org/archive/id/draft-ietf-httpapi-ratelimit-headers-11.html). Both are Internet-Drafts, not RFCs.
- Standard Webhooks spec repo: 1.8k stars, active, Apache-2.0. — [standard-webhooks/standard-webhooks](https://github.com/standard-webhooks/standard-webhooks). Svix (open-source webhook sending service, Rust, MIT): 3.5k stars. — [svix/svix-webhooks](https://github.com/svix/svix-webhooks) (GitHub API 2026-12-01)

**OTP / Verify reference (Twilio Verify)**
- Resources: **Service** (config container) → **Verification** (`POST /v2/Services/{ServiceSid}/Verifications` with `To` in E.164 and `Channel` ∈ sms/call/email/whatsapp/sna/auto) → **VerificationCheck**. Optional parameters include `CustomCode` (4–10 characters), `Locale`, `CustomFriendlyName`, `TemplateSid`, `RateLimits` (maps to Programmable Rate Limits), `RiskCheck` and `Tags`. — [Twilio Verify API: Verification](https://www.twilio.com/docs/verify/api/verification)
- Statuses: pending, approved, canceled, max_attempts_reached, deleted, failed, expired. The verification SID is deleted after approval, after expiry ("after 10 minutes") or when max check attempts are reached, and later checks return 404. — [Twilio Verify API: Verification Check](https://www.twilio.com/docs/verify/api/verification-check)
- Kavenegar's OTP equivalent is `verify/lookup` (receptor, token, template, type) with template management endpoints. It has no documented idempotency. — [Kavenegar REST docs](https://kavenegar.com/rest.html)

**SDK generation and docs tooling**
- Speakeasy's comparison (Feb 2026) groups Speakeasy, APIMatic and OpenAPI Generator as treating OpenAPI as the single source of truth. It says Stainless and Fern add a proprietary config layer, and it claims Speakeasy TypeScript SDKs have 1 runtime dependency vs more than 25 for Stainless. This is vendor-authored. — [Speakeasy: Choosing an SDK generator](https://www.speakeasy.com/blog/comparison-sdk-generators-openapi)
- Stainless was reportedly acquired by Anthropic (May 2026), and its hosted SDK generator is winding down with no new projects. These are secondary reports. — [WorkOS: Stainless alternatives](https://workos.com/blog/stainless-alternatives); [Geekflare: API SDK generators 2026](https://geekflare.com/guides/api-sdk-generators/)
- Fern was acquired by Postman (reported January 2026). — [Speakeasy comparison](https://www.speakeasy.com/blog/comparison-sdk-generators-openapi); [Fern: leave Stainless](https://buildwithfern.com/lp/leave-stainless)
- Open-source building blocks (GitHub API 2026-12-01): [OpenAPI Generator](https://github.com/OpenAPITools/openapi-generator) 26.9k stars, Apache-2.0. [Scalar](https://github.com/scalar/scalar) API reference/docs is 16.5k stars, MIT. [Stoplight Elements](https://github.com/stoplightio/elements) has 2.5k stars and [Nextra](https://github.com/shuding/nextra) docs framework 14.0k.

### Inferences (recommended API design)
- **REST + OpenAPI 3.1, spec-first.** Endpoints: `POST /v1/messages` (single or batch with per-recipient variables), `GET /v1/messages/{id}`, `GET /v1/messages?cursor=…`, `POST /v1/campaigns`, `POST /v1/verify/services/{id}/verifications`, `POST /v1/verify/services/{id}/checks`, `GET /v1/lines`, `GET /v1/balance`, plus inbound (MO) and DLR webhooks. Version in the path (`/v1`), with a date-based minor-version header as an option and a published deprecation policy.
- **Auth:** API keys in the `Authorization: Bearer` header (never in the URL), with scopes (send:otp, send:bulk, read:reports, billing), per-key IP allowlists, key prefixes for secret scanning, and test vs live keys (`sk_test_…`) that select a **sandbox** routed to the internal SMSC simulator. Use OAuth2 client-credentials or authorization-code only for third-party apps and resellers.
- **Reliability headers:** `Idempotency-Key` on all POSTs (24 h retention, replaying the original response) and `RateLimit`/`RateLimit-Policy` on every response.
- **Webhooks:** follow Standard Webhooks (`webhook-id`, `webhook-timestamp`, `webhook-signature` HMAC-SHA256), with exponential retries over about 24–72 h, a dead-letter queue, a replay UI in the panel and per-endpoint secrets. Consider self-hosting Svix.
- **Verify/OTP API:** a server-generated code with a configurable length (4–10) and TTL (default 2–5 min for Iran, configurable), max check attempts, per-number/IP/service rate limits, templates pre-approved with operators, automatic fallback to voice OTP, and a status model like Twilio's. This beats Kavenegar's template-only lookup.
- **SDKs:** generate with OpenAPI Generator (free, self-hostable, no SaaS dependency, which matters under sanctions) for PHP, Python, Node/TS, Go, Java and C#. Hand-polish PHP/Laravel and Node first, since those dominate Iranian web stacks (see section 10). Speakeasy is the commercial alternative, but paying US SaaS from Iran is likely impractical.
- **Docs portal:** Scalar or Nextra-based Persian (RTL) + English docs, with a "Try it" console against the sandbox, a Postman collection auto-generated from the OpenAPI spec, and copy-paste examples for Laravel, WordPress/WooCommerce plugins and Django.
- **gRPC internally** between the router, delivery workers and billing for typed contracts and low latency. External gRPC is unnecessary.

### Gaps
- MeliPayamak and IPPanel API designs were not reviewed in this session. Only Kavenegar was checked.
- Twilio Verify's exact default max send and check attempts and error codes (e.g. 60202/60203) were not captured from primary docs.
- The Speakeasy pricing claim ($600/month/language) is from a competitor (Fern) and was not verified.

---

## 7. Frontend for the panel (web + mobile, RTL/Persian)

### Takeaway
React/Next.js + shadcn/ui is now a strong RTL choice: shadcn/ui shipped first-class RTL in January 2026, with CLI conversion of physical to logical Tailwind classes and a `DirectionProvider`. Mantine and Ant Design are mature alternatives with large communities. Vazirmatn (OFL) is the standard Persian web font, and jalaali-js / react-multi-date-picker cover the Jalali calendar. Infobip's own portal is React + TypeScript micro-frontends.

### Cited Findings
- shadcn/ui documents first-class RTL support (Arabic, Hebrew, Persian). A January 2026 changelog says the CLI automatically converts physical CSS classes to logical ones (e.g. `pr-4` → `pe-4`, `text-right` → `text-end`) for shadcn components and any registry component. Projects enable it via the `rtl` option in `components.json`, scaffold with `shadcn create --template next --rtl`, and use the `DirectionProvider`/`useDirection`. — [shadcn/ui RTL docs](https://ui.shadcn.com/docs/rtl); [shadcn changelog 2026-01 RTL](https://ui.shadcn.com/docs/changelog/2026-01-rtl); [Next.js RTL guide](https://ui.shadcn.com/docs/rtl/next)
- shadcn-vue also documents RTL. — [shadcn-vue RTL](https://shadcn-vue.com/docs/rtl)
- A third-party guide warns that `dir="rtl"` alone is insufficient (dropdown direction, arrow-key navigation) and that directional icons need explicit flipping (`rtl:rotate-180`). — [shadcnstudio: shadcn RTL Next.js](https://shadcnstudio.com/blog/shadcn-rtl-support-nextjs/)
- GitHub stats (2026-12-01): [shadcn-ui/ui](https://github.com/shadcn-ui/ui) 129.6k stars; [Ant Design](https://github.com/ant-design/ant-design) 100.4k; [Mantine](https://github.com/mantinedev/mantine) 32.0k; [Vazirmatn font](https://github.com/rastikerdar/vazirmatn) 3.4k stars, OFL-1.1, last push 2023-06 (stable); [jalaali-js](https://github.com/jalaali/jalaali-js) 367 stars, last push 2026-08; [react-multi-date-picker](https://github.com/shahabyazdi/react-multi-date-picker) 995 stars, last push 2024-09.
- Infobip's Customer Portal is React + TypeScript micro-frontends. Infobip ships mobile SDKs for Android, iOS, Huawei, Flutter and React Native. — [Infobip Handbook](https://infobipengineering.gitbook.io/handbook/tech-stack-and-architecture/platform-architecture)

### Inferences
- **Recommended panel stack:** Next.js (App Router) + TypeScript + Tailwind + shadcn/ui (RTL mode) + TanStack Query/Table + a typed API client generated from the same OpenAPI spec + Recharts/ECharts for delivery dashboards. Deploy the panel as a static/edge-cached SPA or SSR from inside Iran. Avoid Vercel-only features, since the hosting must be Iranian.
- Ant Design is the fastest path for dense internal admin and back-office screens. Its built-in RTL via ConfigProvider `direction="rtl"` is not verified in this session but is widely known. A pragmatic split is shadcn/ui for the customer-facing panel and AntD or Refine for internal ops/admin.
- Use Vazirmatn self-hosted (not Google Fonts, which may be unreliable in Iran), with locale-aware number formatting (Persian vs Latin digits toggle) and Jalali dates everywhere using jalaali-js / date-fns-jalali. Store everything in UTC and display in Asia/Tehran.
- **Mobile:** Flutter or React Native. If the web team is React/TS, React Native/Expo shares the API client and business logic. Flutter has strong Iranian community adoption, but there is no data for that here. Mobile apps are a lower priority than the web panel and API for an A2P business. Note that Google Play/App Store distribution from Iran is constrained, so plan for Cafe Bazaar/Myket distribution (not researched).
- Nuxt/Vue is viable (shadcn-vue has RTL), but the React ecosystem is larger.

### Gaps
- Mantine's and Ant Design's RTL support was not verified from their docs in this session.
- No Iran-specific frontend framework popularity data (React vs Vue vs Angular) was found.
- Iranian app-store distribution (Cafe Bazaar, Myket) requirements were not researched.

---

## 8. Infrastructure & ops on Iranian infrastructure (orchestration, clouds, HA, observability, sanctions constraints)

### Takeaway
Docker Hub blocks Iranian IPs (403), so Iranian teams rely on local registry mirrors (ArvanCloud, Liara, focker.ir, Runflare), and the Go module proxy has also been reported unreachable from Iran. GitHub, by contrast, has been fully available in Iran since a January 2021 OFAC license. ArvanCloud now has three Iranian regions (Tehran, Tabriz, Ahvaz) that enable multi-region deployments. It was sanctioned by the US (OFAC, June 2023) over its role in Iranian internet censorship, while EU sanctions were lifted in April 2024. Infobip shows a top CPaaS can run on VMs plus partial Kubernetes, so a small team can start with managed Kubernetes or even VM-based deployments.

### Cited Findings
- **Docker Hub from Iran:** `docker pull` from Iran typically fails with **403 Forbidden** because Docker blocks Iran at its end. Known mirrors: ArvanCloud `https://docker.arvancloud.ir`, Liara `https://docker-mirror.liara.ir` (cached mirror), `focker.ir` (free, used as an image-name prefix) and `https://mirror-docker.runflare.com`. The current availability of each is unverified. — [SSD Nodes (fa): Docker Hub from Iran, what works (Nov 2026)](https://www.ssdnodes.com/learn/lang/fa/docker-hub-from-iran-what-works); [huecker.io reasons](https://huecker.io/en/reasons.html); [khalooei/docker mirror list](https://github.com/khalooei/docker)
- **GitHub** has been fully available to developers in Iran since 5 Jan 2021, under a US Treasury (OFAC) license covering public and private services, free and paid. — [GitHub blog 2021](https://github.blog/news-insights/policy-news-and-insights/advancing-developer-freedom-github-is-fully-available-in-iran/); [GitHub blog 2022](https://github.blog/news-insights/policy-news-and-insights/github-supports-internet-freedom-and-global-availability-in-iran/); [GitHub trade controls](https://docs.github.com/en/site-policy/other-site-policies/github-and-trade-controls)
- **Go module proxy:** Go issue-tracker reports say proxy.golang.org is not downloadable from Iranian IPs. These were surfaced via search, and the individual issues were not opened. `GOPROXY=direct` bypasses the mirror. — search results including [golang/go#43852](https://golang.org/issue/43852), [proxy.golang.org](https://proxy.golang.org)
- **Productivity cost of sanctions:** a Quera survey (1403, 5,120 respondents) found Iranian programmers spend **about 10% of daily work time circumventing sanctions and filtering**. — [Zoomit: Quera event report 2024](https://www.zoomit.ir/tech-iran/432107-quera-event-report-2024)
- **ArvanCloud regions:** the Gheysar data center in Ahvaz brings ArvanCloud's Iranian processing regions to three (Tehran, Tabriz, Ahvaz), explicitly to enable multi-region architectures. The Tabriz DC lets customers deploy across availability zones. The Tehran sites include Foroogh, Simin and Bamdad. — [Zoomit: Arvan Gheysar DC Ahvaz](https://www.zoomit.ir/iran-news/464457-arvancloud-gheysar-datacenter-ahvaz/); [Zoomit: Bamdad DC](https://www.zoomit.ir/tech-iran/381284-arvan-launches-bamdad-datacenter/)
- **ArvanCloud sanctions:** US Treasury/OFAC sanctioned ArvanCloud on 2 June 2023 for its role in Iran's internet censorship and alleged close ties to the Ministry of Intelligence. — [US Treasury press release jy1518](https://home.treasury.gov/news/press-releases/jy1518); [The Record](https://therecord.media/arvancloud-sanctions-iran-internet-us-treasury-department). The EU sanctioned it in Nov 2022 and lifted this in April 2024 after a court challenge. — [Carnegie Endowment](https://carnegieendowment.org/emissary/2024/05/hard-questions-about-the-eu-lifting-sanctions-on-an-iranian-tech-company?lang=en)
- **Iranian PaaS landscape:** a sponsored Digiato comparison (based only on public docs, prepared with Pastaacloud support) covers Pastaacloud, ArvanCloud (deploys from image, manifest or template, Kubernetes-standard), Liara (framework guides or Docker) and Chabokan. Darkube (Hamravesh) is listed as a Kubernetes-based PaaS. — [Digiato: comparing PaaS services in Iran](https://digiato.com/promoted/comparing-different-paas-services-in-iran); [awesome-services-4-iranian-developers](https://www.context-awesome.com/list/professormahi/awesome-services-4-iranian-developers)
- **Reference ops (Infobip):** Hyper-V/VMware VMs and Kubernetes "in some cases". Terraform/Chef/Ansible, VictoriaMetrics/Prometheus/Grafana, Opsgenie alerting. More than 2,000 production deploys/day. — [Infobip Handbook](https://infobipengineering.gitbook.io/handbook/tech-stack-and-architecture/platform-architecture); [Scale](https://infobipengineering.gitbook.io/handbook/tech-stack-and-architecture/the-scale-of-our-systems)
- Arch Linux lists an ArvanCloud mirror hosted in Iran (`mirror.arvancloud.ir`). — [archlinux.org mirror details](https://archlinux.org/mirrors/arvancloud.ir/)

### Inferences (recommended ops setup)
- **Topology:** two Iranian DCs or regions (e.g. ArvanCloud Tehran + Tabriz, or one Iranian cloud plus colocation at Asiatech/ParsOnline/Afranet). Run active-active for the stateless API and panel, and active-passive for Postgres (Patroni sync replica across DCs if latency allows, else async with RPO of seconds). Use Redis Sentinel per DC, a ClickHouse replica per DC, and broker clusters per DC with cross-DC replication (Kafka MirrorMaker 2 / NATS super-cluster). **SMPP binds to each operator should originate from both DCs** (operators IP-allowlist ESMEs), so a DC loss does not drop operator connectivity. This needs to be negotiated in the operator contracts.
- **Orchestration:** for a startup team of under 10 engineers, managed Kubernetes (ArvanCloud container platform, Hamravesh Darkube) or k3s/RKE2 on VMs with GitOps (Argo CD/Flux). SMPP delivery workers are stateful-ish: they hold long-lived TCP binds and need stable egress IPs. Run them as StatefulSets or on dedicated VMs with fixed egress IPs, not behind random NAT. Docker Compose/Nomad on VMs is acceptable for the MVP.
- **Vendor risk:** avoid single-provider lock-in, since ArvanCloud is OFAC-sanctioned (irrelevant domestically, but relevant to any future foreign partnerships or payment providers) and Iranian clouds have had outages. Keep infrastructure as code (Terraform providers for Arvan exist? not verified) and portable Helm charts.
- **Supply chain under sanctions:** run a self-hosted **Harbor** or Nexus/Artifactory OSS as a pull-through cache for Docker images, Go modules (Athens or a GOPROXY to an internal proxy), npm, PyPI and Maven. Pin image digests. CI/CD can use self-hosted GitLab CE inside Iran, or GitHub plus self-hosted runners inside Iran (GitHub is accessible). Avoid hard dependencies on US SaaS: Sentry SaaS, Datadog, Vercel, Google Fonts, reCAPTCHA (see section 9).
- **Observability:** OpenTelemetry SDKs → OTel Collector → Prometheus/VictoriaMetrics (metrics), Loki (logs) and Tempo/Jaeger (traces), with Grafana dashboards and Alertmanager → Telegram/Bale/SMS (self-hosted, using its own platform for paging, with a secondary channel). Key SLO alerts: per-operator DLR success rate dropping X% below its 7-day baseline, `submit_sm_resp` error rate, bind down, queue age per lane (OTP p99 under 5 s), webhook failure rate, and wallet-reservation errors.
- **Security:** OWASP ASVS/API Top 10 practices, a WAF/anti-DDoS front (ArvanCloud CDN/WAF is the common Iranian choice), mTLS or WireGuard between DCs, secrets in HashiCorp Vault/OpenBao or sealed-secrets/SOPS, audit logs for every panel action (immutable, shipped to separate storage), and encrypted backups (pgBackRest/WAL-G to object storage in the other DC) with restore drills.

### Gaps
- Pricing, SLAs and managed-Kubernetes features of ArvanCloud, Hamravesh/Darkube, ParsPack, Liara and Asiatech were not compared from primary docs.
- Whether Iranian operators allow SMPP binds from multiple source IPs or DCs per ESME is unknown.
- The current operational status of Docker mirrors and the Go proxy situation (2026) were not individually verified.
- Iranian regulatory compliance logging (CRA, cyber police/FATA lawful-interception) requirements for SMS panels were not researched.

---

## 9. Anti-fraud (SMS pumping/AIT, OTP abuse, CAPTCHA, number intelligence)

### Takeaway
Twilio's reference approach (Verify Fraud Guard) analyzes the account's historical traffic and **blocks destination prefixes** showing anomalous patterns. It offers Basic/Standard/Max protection levels, a safe-list, a per-request `RiskCheck` override and a fraud-insights dashboard, complemented by number-intelligence lookups (SMS pumping risk score, line type). Infobip runs ML for fraud detection and sells an SMS firewall (sGate). For an Iranian, mostly domestic platform, the bigger risk is OTP endpoint abuse ("SMS bombing") and credit theft rather than international IRSF. The defenses are layered: rate limits, risk scoring and CAPTCHA.

### Cited Findings
- Fraud Guard analyzes historical SMS traffic for unusual patterns and blocks the **prefix** of destinations with suspected pumping. Examples flagged include sends to a country the account never used and non-human parameters or behavior. It is on by default for all Verify customers, with three levels (Basic/Standard/Max), and Max blocks more but can block legitimate users. It covers the SMS channel only. A Safe List and the `RiskCheck` parameter override it, and blocked attempts appear as error 60410. — [Twilio docs: Verify Fraud Guard](https://www.twilio.com/docs/verify/preventing-toll-fraud/sms-fraud-guard)
- Twilio's "100% guarantee" requires Max Protection mode, and its own docs say no provider-side solution can guarantee 100% effectiveness. — [Twilio legal: Verify Fraud Guard](https://twilio.com/en-us/legal/service-country-specific-terms/verify-fraud-guard); [Twilio blog: Fraud Guard](https://www.twilio.com/en-us/blog/twilio-verify-fraud-guard-a-powerful-defense-against-sms-pumping-fraud)
- Complementary measures: Lookup SMS Pumping Risk Score, and carrier/line-type lookup so SMS goes only to mobile numbers. — [Twilio blog: SMS pumping protection options](https://www.twilio.com/en-us/blog/developers/best-practices/sms-pumping-protection-options)
- Twilio Verify exposes `RateLimits` (Programmable Rate Limits) and `DeviceIp` and `RiskCheck` parameters on each verification. — [Twilio Verify API](https://www.twilio.com/docs/verify/api/verification)
- Infobip uses ML for fraud detection, and its telco stack includes sGate (SMS firewall). — [Infobip Handbook](https://infobipengineering.gitbook.io/handbook/tech-stack-and-architecture/platform-architecture)

### Inferences
- **Layered controls for an Iranian platform:**
  1. Velocity limits per destination number, per IP/device, per tenant service and per template (e.g. ≤3 OTPs/number/10 min, ≤10/day), enforced in the Verify service, not left to customers.
  2. Anomaly detection per tenant: a sudden spike vs the 7-day baseline, low DLR/conversion ratio (OTP sent but never verified, the key pumping signal), sequential or number-range patterns, and new-prefix bursts. Auto-throttle and alert, and require tenant confirmation to resume.
  3. Number intelligence: validate the Iranian mobile prefix → operator (MNP-aware if a lookup source exists), reject landlines and invalid ranges. International destinations are disabled by default per tenant.
  4. CAPTCHA/proof-of-work on customer-facing OTP forms. Google reCAPTCHA may be unreliable in Iran, so offer a self-hosted option (e.g. an ALTCHA-style proof-of-work or a Persian image CAPTCHA) and Arvan's bot protection on the CDN.
  5. Account-level fraud: new-tenant spend caps, KYC (national ID / company registration per Iranian rules), content scanning for phishing links (bank-impersonation smishing is a known Iranian problem, not sourced here), and sender-ID/template approval.
  6. Conversion feedback: the Verify API knows whether codes are checked, so feed the verified-rate into the risk score, as Twilio does.
- Expose a "fraud insights" dashboard (blocked attempts, money saved) as a panel feature, since no Iranian incumbent appears to market this (not verified).

### Gaps
- No Iran-specific data on SMS pumping/AIT or OTP-bombing incidence was found.
- The availability of number-portability (MNP) lookup or HLR services from Iranian operators to aggregators is unknown.
- Iranian KYC requirements for SMS panel customers were not researched.

---

## 10. Language/runtime trade-offs for the core gateway and the business backend; talent availability in Iran

### Takeaway
Global CPaaS leaders split. Infobip is Java/Kotlin, with Go for infra and C/C++ at the operator edge. Telnyx is Elixir/OTP. MessageBird/Bird hires Go, and Segment/Twilio's high-volume dedup workers were Go. In 2026, the maintained SMPP library ecosystem is strongest in Go and Java, Elixir has one good library, and Rust's is immature. Iran-specific talent data is thin. The only survey found (Quera 1403, n=5,120) skews junior and reports salaries but not language shares, and Iranian websites are dominated by PHP and JavaScript. Inference: Go for the gateway/core services and TypeScript/NestJS or Go for the business backend balance performance, ecosystem and hireability in Iran.

### Cited Findings
- Infobip: core CPaaS "mostly Java and Kotlin". Go "mainly for infrastructure". C/C++ for direct operator-network connections. — [Infobip Handbook](https://infobipengineering.gitbook.io/handbook/tech-stack-and-architecture/platform-architecture)
- Telnyx: Elixir/OTP used extensively. Postings ask for 3+ years of Elixir. — [Builtin Telnyx posting](https://builtin.com/job/senior-software-engineer-elixir-remote-office-option/9261676)
- MessageBird: Go engineers for product squads. — [golang.cafe](https://golang.cafe/jobs/MessageBird-Senior-Software-Engineer-Go-vPrBfTZ8cowpmhCIQiEp)
- Segment (Twilio): Go workers for Kafka/RocksDB dedup at 200B messages. — [Twilio blog](https://www.twilio.com/en-us/blog/insights/exactly-once-delivery)
- SMPP library health (2026-12-01): Go fiorix/go-smpp (pushed 2026-11) and linxGnu/gosmpp (2026-07). Java jSMPP active, Cloudhopper archived. Elixir smppex (2026-04). Rust Rusmpp has 15 stars (SMPP v5 focus). Node node-smpp is stale (2023-12). — see the table in section 2 ([GitHub](https://github.com/fiorix/go-smpp), [GitHub](https://github.com/twitter-archive/cloudhopper-smpp), [GitHub](https://github.com/Rusmpp/Rusmpp), [GitHub](https://github.com/farhadi/node-smpp))
- Iran talent signals:
  - Quera's 1403 survey had 5,120 respondents, 52% under 23 and 60% with under 3 years' experience. Monthly salaries were 70–80M toman for senior managers, 50–60M for technical managers and 10–15M for interns. Only 20% reported no plan to emigrate. 57% work fully on-site and 15% fully remote, and remote work is a top-3 job factor. — [Zoomit: Quera report](https://www.zoomit.ir/tech-iran/432107-quera-event-report-2024)
  - Technology share on Iranian **websites** (not developers): JavaScript 94.3%, PHP 77.4%, C# 11.6% (updated to Dec 2025). — [wmtips: Programming languages in Iran](https://www.wmtips.com/technologies/programming-languages/country/ir)
  - Go module proxy access issues from Iran add friction for Go teams. This is mitigable with a self-hosted proxy. — [golang/go issue reports](https://golang.org/issue/43852)

### Inferences (recommendation and trade-offs)
- **Core gateway (SMPP connectors, router, rate limiter, DLR processor): Go.**
  - Pros: maintained SMPP libraries; goroutines suit thousands of concurrent binds and windowed async I/O; single static binaries are easy to ship in sanctioned environments; good Kafka/NATS/Redis clients; used by MessageBird and Segment and by Infobip for infra. The Iranian Go community is sizable among mid-to-senior backend engineers, judging by Iranian startups (Snapp, Digikala, Divar are commonly cited as Go users, though this was not verified here).
  - Cons: GC pauses are negligible at this scale, and SMPP library maturity is lower than Cloudhopper's peak, so plan to own a fork.
- **Java/Kotlin (Spring Boot / Netty)** is the closest to Infobip and has the deepest telco heritage (Cloudhopper, jSMPP, Netty). It is a strong choice if the founding team is JVM-native, but Cloudhopper is archived and JVM ops (heap tuning) add weight.
- **Elixir/Erlang (OTP)** has the best fault-tolerance model for millions of lightweight processes and supervised binds (Telnyx), and smppex is solid. Hiring in Iran would be very hard, a significant risk.
- **Rust** gives maximum performance and safety, but its SMPP libraries are immature (Rusmpp has 15 stars, SMPP v5 focus), the talent pool is small and development is slower. SMS throughput in Iran (thousands of TPS, operator-capped) does not need Rust-level efficiency. Not recommended for v1.
- **Node.js** has a stale SMPP library (node-smpp, last push 2023) and single-threaded event-loop limits for CPU work like encoding and part splitting. It is OK for the API/BFF but not the SMPP core.
- **Business/panel backend** (tenants, billing, campaigns, contacts, reports API):
  - Option 1: **Go for everything**: one language, shared libraries, smaller ops surface. It suits a small senior team.
  - Option 2: **NestJS/TypeScript** for business services plus Go for the gateway. This shares TypeScript with the Next.js panel and the generated SDK, and the JS talent pool in Iran is large (JS appears on 94% of Iranian websites, a weak proxy).
  - Option 3: **Laravel/PHP** for the panel backend, given that the PHP talent pool is the largest in Iran (PHP on 77% of Iranian sites) and many incumbent panels are likely PHP (unverified). It is fast to build CRUD and billing, but keep the high-throughput path out of PHP.
  - Django and .NET are viable but offer no clear advantage here. .NET has a strong Iranian enterprise presence (C# 11.6% of sites).
- **Suggested target:** Go (gateway, router, DLR, rate-limit, Verify/OTP service, webhook dispatcher) + Go or NestJS (business API) + Next.js/shadcn RTL (panel) + PostgreSQL + Redis + RabbitMQ or NATS JetStream (work queues) + Kafka (events, optional at first) + ClickHouse (analytics) + OpenTelemetry/Grafana stack + Harbor/GitLab inside Iran.

### Gaps
- No Iranian survey breaking down backend language usage or salaries by language (Go vs Java vs PHP vs Node vs .NET) was found. Jobinja/Quera language-demand reports were not retrievable. A manual count of Jobinja/Quera job listings by keyword is recommended.
- No primary benchmark comparing Go/Java/Rust/Elixir SMPP throughput was found.
- The tech stacks of Kavenegar, MeliPayamak and IPPanel themselves were not identified from primary sources.
- The claims about Iranian companies (Snapp, Digikala, Divar) using Go were not verified in this session.
