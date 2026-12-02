/**
 * Mock state for messaging.yaml and smpp.yaml, seeded from the core mock
 * data (tenants, lines, provider accounts) so ids link across pages. Called
 * at the end of db.ts seed(), after every core value, so adding messaging
 * data never shifts the deterministic core seed.
 */
import { fakerFA as faker } from '@faker-js/faker';
import type { Line, ProviderAccount, Template, Tenant } from '@/api/core/model';
import type {
  AdminInboundMessage,
  AdminMessage,
  AdminMessageRequest,
  BlacklistEntry,
  ChargeState,
  Circuit,
  ContentRule,
  MessageEvent,
  MessageStatus,
  Optout,
  RequestKind,
  RoutingRule,
  TrafficClass,
  WebhookDelivery,
  WebhookEndpoint,
} from '@/api/messaging/model';
import type { SmppBind, SmppRebindRequest } from '@/api/smpp/model';

export interface MockMessage extends AdminMessage {
  body: string | null;
  events: MessageEvent[];
}

/** A send request; statusCounts is computed from its messages when served. */
export type MockMessageRequest = Omit<AdminMessageRequest, 'statusCounts'>;

export interface MockMessaging {
  requests: MockMessageRequest[];
  messages: MockMessage[];
  inbound: AdminInboundMessage[];
  blacklist: BlacklistEntry[];
  optouts: Optout[];
  contentRules: ContentRule[];
  routingRules: RoutingRule[];
  circuits: Circuit[];
  webhookEndpoints: WebhookEndpoint[];
  webhookDeliveries: WebhookDelivery[];
  smppBinds: SmppBind[];
  rebinds: SmppRebindRequest[];
  eventSeq: number;
}

const MINUTE = 60_000;
const DAY = 86_400_000;
const iso = (t: number) => new Date(t).toISOString().replace(/\.\d{3}Z$/, 'Z');

const BULK_TEXTS = [
  'جشنواره پاییزه فروشگاه آغاز شد؛ تا ۴۰٪ تخفیف روی همه کالاها.\nلغو۱۱',
  'مشترک گرامی، اقساط شما با موفقیت پرداخت شد.',
  'کارگاه آموزشی رایگان پنجشنبه ساعت ۱۰ برگزار می‌شود. ثبت‌نام: tekma.ir/w\nلغو۱۱',
  'سفارش شما ارسال شد و تا ۲ روز کاری به دستتان می‌رسد.',
  'Your verification for TEKMA account is complete.',
];
const P2P_TEXTS = ['نوبت شما فردا ساعت ۹:۳۰ است.', 'فاکتور شماره ۱۲۴۵ صادر شد.', 'رمز عبور شما تغییر کرد. اگر شما نبودید با پشتیبانی تماس بگیرید.'];
const INBOUND_TEXTS = ['لغو۱۱', 'لغو 11', 'سلام، سفارشم کی می‌رسد؟', '۱', 'بله', 'لطفاً دیگر پیامک نفرستید', 'تماس بگیرید', 'STOP'];

/** The statuses a message passes through on its way to `final` (sources per step). */
function chain(final: MessageStatus): [MessageStatus, string][] {
  const head: [MessageStatus, string][] = [
    ['ACCEPTED', 'intake'],
    ['QUEUED', 'intake'],
  ];
  const submitted: [MessageStatus, string][] = [...head, ['SUBMITTING', 'submit'], ['SUBMITTED', 'submit']];
  switch (final) {
    case 'ACCEPTED':
      return [['ACCEPTED', 'intake']];
    case 'DEFERRED':
      return [
        ['ACCEPTED', 'intake'],
        ['DEFERRED', 'intake'],
      ];
    case 'QUEUED':
      return head;
    case 'SUBMITTING':
      return [...head, ['SUBMITTING', 'submit']];
    case 'SUBMITTED':
      return submitted;
    case 'QUEUED_AT_PROVIDER':
      return [...submitted, ['QUEUED_AT_PROVIDER', 'dlr.poll']];
    case 'SENT_TO_OPERATOR':
      return [...submitted, ['SENT_TO_OPERATOR', 'dlr.poll']];
    case 'DELIVERED':
      return [...submitted, ['SENT_TO_OPERATOR', 'dlr.poll'], ['DELIVERED', 'dlr.push']];
    case 'UNDELIVERED':
      return [...submitted, ['SENT_TO_OPERATOR', 'dlr.poll'], ['UNDELIVERED', 'dlr.poll']];
    case 'EXPIRED':
      return [...submitted, ['EXPIRED', 'dlr.expiry']];
    case 'UNKNOWN':
      return [...submitted, ['UNKNOWN', 'dlr.poll']];
    case 'REJECTED_BLACKLIST':
    case 'REJECTED_CONTENT':
    case 'REJECTED_INVALID':
      return [
        ['ACCEPTED', 'intake'],
        [final, 'intake'],
      ];
    case 'REJECTED_SENDER':
    case 'FAILED_PROVIDER':
      return [...head, ['SUBMITTING', 'submit'], [final, 'submit']];
    case 'FAILED':
      return [...head, ['SUBMITTING', 'submit'], ['AMBIGUOUS', 'submit'], ['FAILED', 'admin']];
    case 'AMBIGUOUS':
      return [...head, ['SUBMITTING', 'submit'], ['AMBIGUOUS', 'submit']];
    case 'CANCELED':
      return [...head, ['CANCELED', 'cancel']];
  }
}

const RAW_CODES: Partial<Record<MessageStatus, string>> = {
  SENT_TO_OPERATOR: '2',
  QUEUED_AT_PROVIDER: '0',
  DELIVERED: '1',
  UNDELIVERED: '3',
  UNKNOWN: '34',
  REJECTED_SENDER: '9',
  FAILED_PROVIDER: '-1',
};
const DETAILS: Partial<Record<MessageStatus, string>> = {
  DEFERRED: 'outside the advertising window (08:00–22:00 Tehran)',
  AMBIGUOUS: 'context deadline exceeded after the request was sent',
  REJECTED_BLACKLIST: 'recipient is on the global blacklist',
  REJECTED_INVALID: 'not an Iranian mobile number',
  REJECTED_CONTENT: 'content rule «لینک کوتاه»',
  REJECTED_SENDER: 'sender line not allowed for this account',
  FAILED_PROVIDER: 'provider returned an internal error',
  CANCELED: 'canceled by admin',
  FAILED: 'resolved by admin: not sent',
};

function chargeFor(status: MessageStatus, sandbox: boolean, refund: boolean): ChargeState {
  if (sandbox) return 'none';
  switch (status) {
    case 'DELIVERED':
    case 'SENT_TO_OPERATOR':
    case 'SUBMITTED':
    case 'QUEUED_AT_PROVIDER':
    case 'EXPIRED':
    case 'UNKNOWN':
      return 'captured';
    case 'UNDELIVERED':
      return refund ? 'refunded' : 'captured';
    case 'REJECTED_BLACKLIST':
    case 'REJECTED_CONTENT':
    case 'REJECTED_INVALID':
    case 'REJECTED_SENDER':
    case 'FAILED_PROVIDER':
    case 'FAILED':
    case 'CANCELED':
      return 'released';
    default:
      return 'held';
  }
}

const FINAL = new Set<MessageStatus>([
  'DELIVERED',
  'UNDELIVERED',
  'EXPIRED',
  'UNKNOWN',
  'REJECTED_BLACKLIST',
  'REJECTED_CONTENT',
  'REJECTED_SENDER',
  'REJECTED_INVALID',
  'FAILED_PROVIDER',
  'FAILED',
  'CANCELED',
]);
export const isFinalStatus = (s: MessageStatus) => FINAL.has(s);

function partsOf(text: string | null, kind: RequestKind) {
  if (!text) return kind === 'otp' ? 1 : 1;
  const ucs2 = /[^\x00-\x7F]/.test(text);
  const single = ucs2 ? 70 : 160;
  const multi = ucs2 ? 67 : 153;
  return text.length <= single ? 1 : Math.ceil(text.length / multi);
}

function mobile() {
  return `989${faker.helpers.arrayElement(['12', '13', '19', '35', '36', '37', '01', '02', '21', '22', '90', '91'])}${faker.string.numeric(7)}`;
}

export function seedMessaging(
  core: { tenants: Tenant[]; lines: Line[]; providerAccounts: ProviderAccount[]; templates: Template[] },
  now: number,
): MockMessaging {
  const { tenants, lines, providerAccounts, templates } = core;
  const active = tenants.filter((t) => t.status === 'active');
  const smsLines = lines.filter((l) => l.type === 'sms' && l.status === 'active');
  const accountIds = providerAccounts.filter((a) => a.kind !== 'pishgamrayan_smart').map((a) => a.id);
  let eventSeq = 1;

  // ---------------------------------------------------------- messages
  const requests: MockMessageRequest[] = [];
  const messages: MockMessage[] = [];
  const statusPool = faker.helpers.shuffle<MessageStatus>([
    ...Array<MessageStatus>(30).fill('DELIVERED'),
    ...Array<MessageStatus>(5).fill('SENT_TO_OPERATOR'),
    ...Array<MessageStatus>(3).fill('SUBMITTED'),
    ...Array<MessageStatus>(5).fill('UNDELIVERED'),
    ...Array<MessageStatus>(2).fill('EXPIRED'),
    ...Array<MessageStatus>(2).fill('UNKNOWN'),
    'REJECTED_BLACKLIST',
    'REJECTED_INVALID',
    'FAILED_PROVIDER',
    'QUEUED',
    'FAILED',
  ]);

  for (let r = 0; r < 34; r++) {
    const tenant = faker.helpers.arrayElement(active);
    const kind: RequestKind = r % 7 === 3 ? 'p2p' : r % 3 === 0 ? 'otp' : 'sms';
    const own = smsLines.filter((l) => l.tenantId === tenant.id);
    const line =
      own[0] ??
      faker.helpers.arrayElement(
        smsLines
          .filter((l) => l.shared || l.tenantId === null)
          .concat(smsLines)
          .slice(0, 20),
      );
    const trafficClass: TrafficClass = kind === 'otp' ? 'otp' : line.class === 'advertising' ? 'bulk' : 'transactional';
    const sandbox = r % 11 === 5;
    const createdAt = r < 3 ? now - (r + 1) * 4 * MINUTE : now - faker.number.int({ min: 1, max: 20 * 24 * 60 }) * MINUTE;
    const scheduled = r === 4;
    const canceled = r === 8;
    const body = kind === 'sms' ? faker.helpers.arrayElement(BULK_TEXTS) : null;
    const otpTemplate = templates.find((t) => t.kind === 'otp' && t.status === 'approved');
    const n = kind === 'otp' ? 1 : kind === 'p2p' ? faker.number.int({ min: 1, max: 4 }) : faker.number.int({ min: 3, max: 24 });
    const id = faker.string.uuid();
    const rejected = kind === 'sms' && r % 5 === 0 ? faker.number.int({ min: 1, max: 3 }) : 0;
    const accountPath = line.providerAccountIds.filter((a) => accountIds.includes(a));
    let hold = 0;

    for (let i = 0; i < n; i++) {
      let status: MessageStatus;
      if (scheduled) status = 'ACCEPTED';
      else if (canceled) status = i < 2 ? 'DELIVERED' : 'CANCELED';
      else if (r < 3) status = faker.helpers.arrayElement<MessageStatus>(['QUEUED', 'SUBMITTING', 'SUBMITTED', 'SENT_TO_OPERATOR']);
      else if (r === 6 && line.class === 'advertising') status = 'DEFERRED';
      else if ((r === 10 || r === 17 || r === 23) && i === 0) status = 'AMBIGUOUS';
      else status = statusPool[(r * 7 + i) % statusPool.length]!;
      if (sandbox && status === 'AMBIGUOUS') status = 'DELIVERED';

      const text = kind === 'p2p' ? faker.helpers.arrayElement(P2P_TEXTS) : body;
      const parts = partsOf(text, kind);
      const unit = kind === 'otp' ? 1300 : text && /[^\x00-\x7F]/.test(text) ? 1150 : 1450;
      const priceNet = unit * parts;
      const priceVat = Math.round(priceNet * 0.1);
      const priceLevy = 40 * parts;
      const steps = chain(status);
      const t0 = createdAt + i * 1000;
      const events: MessageEvent[] = steps.map(([to, source], k) => ({
        id: eventSeq++,
        fromStatus: k === 0 ? null : steps[k - 1]![0],
        toStatus: to,
        source: sandbox && k > 0 ? 'sandbox' : source,
        rawCode: RAW_CODES[to] ?? null,
        detail: DETAILS[to] ?? null,
        at: iso(t0 + k * (k >= 4 ? 40_000 : 1500)),
      }));
      const submittedEvent = events.find((e) => e.toStatus === 'SUBMITTED');
      const reachedProvider = steps.some(([s]) => s === 'SUBMITTING');
      const failover = reachedProvider && accountPath.length > 1 && (r + i) % 9 === 0;
      const accountId = reachedProvider && !sandbox ? (failover ? accountPath[1]! : (accountPath[0] ?? null)) : null;
      const providerRef = submittedEvent && !sandbox ? faker.string.numeric(10) : null;
      const last = events[events.length - 1]!;
      const errorCode = status === 'FAILED_PROVIDER' ? 'pishgam.-1' : status === 'REJECTED_SENDER' ? 'pishgam.9' : status === 'AMBIGUOUS' ? 'timeout' : null;
      messages.push({
        id: faker.string.uuid(),
        requestId: id,
        tenantId: tenant.id,
        recipient: i === 0 && status === 'REJECTED_BLACKLIST' ? '989120000000' : mobile(),
        sender: line.number,
        status,
        trafficClass,
        parts,
        encoding: text && !/[^\x00-\x7F]/.test(text) ? 'gsm7' : 'ucs2',
        accountId,
        triedAccountIds: failover ? accountPath.slice(0, 2) : accountId ? [accountId] : [],
        attempts: reachedProvider ? (status === 'AMBIGUOUS' ? 1 : faker.number.int({ min: 1, max: 2 })) : 0,
        providerBatchRef: providerRef ? faker.string.numeric(8) : null,
        providerRef,
        errorCode,
        errorMessage: errorCode ? (DETAILS[status] ?? null) : null,
        priceNet,
        priceVat,
        priceLevy,
        priceGross: priceNet + priceVat + priceLevy,
        cost: (kind === 'otp' ? 950 : 820) * parts,
        chargeState: chargeFor(status, sandbox, tenant.refundUndelivered),
        sandbox,
        createdAt: iso(t0),
        statusAt: last.at,
        submittedAt: submittedEvent?.at ?? null,
        finalAt: isFinalStatus(status) ? last.at : null,
        body: kind === 'otp' ? null : text,
        events,
      });
      if (!sandbox) hold += priceNet + priceVat + priceLevy;
    }

    requests.push({
      id,
      tenantId: tenant.id,
      apiKeyId: r % 4 === 1 ? null : faker.string.uuid(),
      source: r % 4 === 1 ? 'panel' : 'api',
      kind,
      trafficClass,
      sender: line.number,
      sandbox,
      body,
      templateId: kind === 'otp' ? (otpTemplate?.id ?? null) : null,
      clientRef: faker.helpers.maybe(() => `order-${faker.string.numeric(6)}`, { probability: 0.4 }) ?? null,
      flagged: r === 12,
      sendAt: scheduled ? iso(now + 2 * DAY) : null,
      canceledAt: canceled ? iso(createdAt + 10 * MINUTE) : null,
      recipients: n,
      rejected,
      holdAmount: hold,
      createdAt: iso(createdAt),
    });
  }
  requests.sort((a, b) => b.createdAt.localeCompare(a.createdAt));
  messages.sort((a, b) => b.createdAt.localeCompare(a.createdAt));

  // ----------------------------------------------------------- inbound
  const inboundLines = lines.filter((l) => l.inbound && l.type === 'sms');
  const inbound: AdminInboundMessage[] = Array.from({ length: 46 }, () => {
    const line = faker.helpers.arrayElement(inboundLines);
    const text = faker.helpers.arrayElement(INBOUND_TEXTS);
    const receivedAt = now - faker.number.int({ min: 1, max: 15 * 24 * 60 }) * MINUTE;
    return {
      id: faker.string.uuid(),
      accountId: line.providerAccountIds[0] ?? providerAccounts[0]!.id,
      line: line.number,
      tenantId: line.tenantId ?? null,
      from: mobile(),
      text,
      keyword: /لغو\s*(11|۱۱)|STOP/i.test(text) ? 'optout' : null,
      receivedAt: iso(receivedAt),
      createdAt: iso(receivedAt + 40_000),
    };
  }).sort((a, b) => b.receivedAt.localeCompare(a.receivedAt));

  // -------------------------------------------------------- compliance
  const blacklist: BlacklistEntry[] = [
    { msisdn: '989120000000', reason: 'درخواست مشترک از طریق ۱۹۵', source: 'operator', createdAt: iso(now - 90 * DAY) },
    ...Array.from({ length: 17 }, (_, i) => ({
      msisdn: mobile(),
      reason: faker.helpers.arrayElement(['شکایت مشترک', 'اعلام اپراتور', 'درخواست کتبی', null]),
      source: i % 3 === 0 ? 'operator' : 'manual',
      createdAt: iso(now - faker.number.int({ min: 1, max: 200 }) * DAY),
    })),
  ].sort((a, b) => b.createdAt.localeCompare(a.createdAt));

  const optouts: Optout[] = [
    ...inbound
      .filter((m) => m.keyword === 'optout' && m.tenantId)
      .map((m) => ({ tenantId: m.tenantId!, msisdn: m.from, source: 'keyword', createdAt: m.createdAt })),
    ...Array.from({ length: 12 }, () => ({
      tenantId: faker.helpers.arrayElement(active).id,
      msisdn: mobile(),
      source: 'manual',
      createdAt: iso(now - faker.number.int({ min: 1, max: 120 }) * DAY),
    })),
  ].sort((a, b) => b.createdAt.localeCompare(a.createdAt));

  const ruleAt = (d: number) => iso(now - d * DAY);
  const contentRules: ContentRule[] = [
    {
      id: faker.string.uuid(),
      name: 'قمار و شرط‌بندی',
      pattern: 'شرط‌بندی',
      match: 'keyword',
      action: 'block',
      scope: 'all',
      enabled: true,
      createdAt: ruleAt(120),
      updatedAt: ruleAt(40),
    },
    {
      id: faker.string.uuid(),
      name: 'لینک کوتاه',
      pattern: '(?i)https?://(bit\\.ly|goo\\.gl|tinyurl\\.com)/',
      match: 'regex',
      action: 'block',
      scope: 'advertising',
      enabled: true,
      createdAt: ruleAt(100),
      updatedAt: ruleAt(100),
    },
    {
      id: faker.string.uuid(),
      name: 'وام فوری',
      pattern: 'وام فوری',
      match: 'keyword',
      action: 'review',
      scope: 'advertising',
      enabled: true,
      createdAt: ruleAt(60),
      updatedAt: ruleAt(20),
    },
    {
      id: faker.string.uuid(),
      name: 'رمز ارز',
      pattern: '(?i)(تتر|بیت.?کوین|usdt)',
      match: 'regex',
      action: 'review',
      scope: 'all',
      enabled: false,
      createdAt: ruleAt(30),
      updatedAt: ruleAt(5),
    },
  ];

  // ----------------------------------------------------------- routing
  const [main, smart, smpp, fake] = providerAccounts;
  const routingRules: RoutingRule[] = [
    {
      id: faker.string.uuid(),
      name: 'OTP اول از SMPP',
      priority: 10,
      tenantId: null,
      trafficClass: 'otp',
      operator: null,
      lineNumber: null,
      accountIds: [smpp!.id, main!.id],
      exclusive: false,
      enabled: true,
      createdAt: ruleAt(50),
      updatedAt: ruleAt(10),
    },
    {
      id: faker.string.uuid(),
      name: 'همراه اول فقط پیشگام',
      priority: 20,
      tenantId: null,
      trafficClass: 'bulk',
      operator: 'mci',
      lineNumber: null,
      accountIds: [main!.id],
      exclusive: true,
      enabled: true,
      createdAt: ruleAt(45),
      updatedAt: ruleAt(45),
    },
    {
      id: faker.string.uuid(),
      name: 'مشتری ویژه روی شبیه‌ساز',
      priority: 100,
      tenantId: active[0]!.id,
      trafficClass: null,
      operator: null,
      lineNumber: null,
      accountIds: [fake!.id],
      exclusive: false,
      enabled: false,
      createdAt: ruleAt(12),
      updatedAt: ruleAt(2),
    },
  ];
  const circuits: Circuit[] = [
    { accountId: smart!.id, scope: 'account', subject: '', state: 'half_open', openUntil: iso(now - MINUTE), failures: 5, updatedAt: iso(now - 2 * MINUTE) },
    {
      accountId: main!.id,
      scope: 'sender_line',
      subject: smsLines[0]!.number,
      state: 'open',
      openUntil: iso(now + 4 * MINUTE),
      failures: 3,
      updatedAt: iso(now - MINUTE),
    },
    { accountId: main!.id, scope: 'template', subject: templates[0]!.id, state: 'closed', openUntil: null, failures: 2, updatedAt: iso(now - 30 * MINUTE) },
    { accountId: fake!.id, scope: 'capability', subject: 'p2p', state: 'closed', openUntil: null, failures: 1, updatedAt: iso(now - 3 * 60 * MINUTE) },
  ];

  // ---------------------------------------------------------- webhooks
  const webhookEndpoints: WebhookEndpoint[] = Array.from({ length: 9 }, (_, i): WebhookEndpoint => {
    const t = active[i % active.length]!;
    const createdAt = now - faker.number.int({ min: 5, max: 200 }) * DAY;
    return {
      id: faker.string.uuid(),
      tenantId: t.id,
      url: `https://${faker.helpers.arrayElement(['api', 'hooks', 'crm', 'sms'])}.${faker.helpers.arrayElement(['shop', 'clinic', 'bank', 'store'])}${i}.example.ir/webhooks/tekma`,
      events: i % 3 === 0 ? ['message.status_changed', 'inbound.received'] : i % 3 === 1 ? ['message.status_changed'] : ['inbound.received'],
      description: faker.helpers.maybe(() => faker.helpers.arrayElement(['سامانه CRM', 'سرور سفارش‌ها', 'پشتیبانی']), { probability: 0.7 }) ?? null,
      enabled: i !== 4,
      createdAt: iso(createdAt),
      updatedAt: iso(createdAt + DAY),
    };
  }).sort((a, b) => b.createdAt.localeCompare(a.createdAt));

  const delivered = messages.filter((m) => m.status === 'DELIVERED');
  const webhookDeliveries: WebhookDelivery[] = Array.from({ length: 48 }, (_, i): WebhookDelivery => {
    const ep = webhookEndpoints[i % webhookEndpoints.length]!;
    const eventType = ep.events[i % ep.events.length]!;
    const status: WebhookDelivery['status'] = i % 9 === 0 ? 'failed' : i % 5 === 0 ? 'pending' : 'succeeded';
    const createdAt = now - faker.number.int({ min: 1, max: 10 * 24 * 60 }) * MINUTE;
    const m = delivered[i % Math.max(delivered.length, 1)];
    const eventId = `evt_${faker.string.alphanumeric(20)}`;
    return {
      id: faker.string.uuid(),
      endpointId: ep.id,
      tenantId: ep.tenantId,
      eventId,
      eventType,
      status,
      attempts: status === 'succeeded' ? 1 : status === 'pending' ? faker.number.int({ min: 1, max: 6 }) : 18,
      lastStatusCode: status === 'succeeded' ? 200 : status === 'failed' ? 503 : faker.helpers.arrayElement([500, 502, null]),
      lastError: status === 'succeeded' ? null : status === 'failed' ? 'HTTP 503 Service Unavailable' : 'context deadline exceeded (Client.Timeout exceeded)',
      nextAttemptAt: status === 'pending' ? iso(now + faker.number.int({ min: 1, max: 120 }) * MINUTE) : null,
      payload:
        eventType === 'message.status_changed'
          ? {
              type: eventType,
              id: eventId,
              data: { messageId: m?.id ?? null, status: 'DELIVERED', recipient: m?.recipient ?? null, at: m?.statusAt ?? iso(createdAt) },
            }
          : {
              type: eventType,
              id: eventId,
              data: { line: inbound[i % inbound.length]!.line, from: inbound[i % inbound.length]!.from, text: inbound[i % inbound.length]!.text },
            },
      createdAt: iso(createdAt),
      deliveredAt: status === 'succeeded' ? iso(createdAt + 900) : null,
    };
  }).sort((a, b) => b.createdAt.localeCompare(a.createdAt));

  // -------------------------------------------------------------- smpp
  const smppBinds: SmppBind[] = [];
  const counters = (k: number) => ({
    submitted: 1200 * k + 37,
    accepted: 1190 * k + 30,
    refused: 10 * k + 7,
    throttled: 3 * k,
    noResponse: k,
    receipts: 1100 * k + 12,
    mo: 40 * k,
    binds: 3,
    bindErrors: k,
  });
  for (const acc of providerAccounts.filter((a) => a.kind === 'smpp')) {
    const cfg = acc.config.kind === 'smpp' ? acc.config : null;
    if (!cfg) continue;
    const slots = cfg.binds ?? 1;
    const roles = cfg.bindType === 'tx_rx' ? (['tx', 'rx'] as const) : (['trx'] as const);
    for (let index = 0; index < slots; index++) {
      for (const role of roles) {
        const disabled = acc.status === 'disabled';
        const failing = !disabled && role === 'rx';
        smppBinds.push({
          accountId: acc.id,
          index,
          role,
          instance: 'gw-1.tekma.local:4812',
          state: disabled ? 'closed' : failing ? 'backoff' : 'bound',
          stateSince: iso(now - (disabled ? 3 * DAY : failing ? 40_000 : 2 * 60 * MINUTE)),
          lastError: failing ? 'bind_resp: ESME_RBINDFAIL (0x0000000D)' : disabled ? 'account disabled: adapter closed' : null,
          lastErrorAt: failing ? iso(now - 40_000) : disabled ? iso(now - 3 * DAY) : null,
          smscSystemId: failing ? '' : 'SMSC-IR',
          windowSize: role === 'rx' ? 0 : (cfg.windowSize ?? 10),
          inFlight: !disabled && role !== 'rx' ? 2 + index : 0,
          counters: counters(role === 'rx' ? 0 : index + 1),
          updatedAt: iso(disabled ? now - 3 * DAY : now),
          stale: disabled,
        });
      }
    }
  }

  return {
    requests,
    messages,
    inbound,
    blacklist,
    optouts,
    contentRules,
    routingRules,
    circuits,
    webhookEndpoints,
    webhookDeliveries,
    smppBinds,
    rebinds: [],
    eventSeq,
  };
}
