/**
 * Deterministic Persian demo data for mock mode. Dates are relative to the
 * moment of seeding (Tehran days), so charts and «امروز» always make sense.
 *
 * Three users (see DEMO in ./db): an established company owner, a fresh
 * signup and a two-step-verification user whose level 2 is in review.
 */
import { addJalaliDays, jalaliToDate, toJalali } from '@tekma/ui/jalali';
import type { MessageStatus, NotificationPreferences, Role } from '@/api/generated/model';
import type { MockAccount, MockDb, MockMembership, MockMessage, MockUser } from './db';

// ------------------------------------------------------------------ random

function mulberry32(seed: number) {
  let a = seed;
  return () => {
    a |= 0;
    a = (a + 0x6d2b79f5) | 0;
    let t = Math.imul(a ^ (a >>> 15), 1 | a);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

let rnd = mulberry32(1405);
const int = (min: number, max: number) => Math.floor(rnd() * (max - min + 1)) + min;
const pick = <T>(xs: readonly T[]): T => xs[Math.floor(rnd() * xs.length)]!;
let idCounter = 0;
/** Stable UUID-shaped ids (v4 layout) so tests and URLs are reproducible. */
function id(): string {
  idCounter += 1;
  const hex = (idCounter * 2654435761 + 0x1405).toString(16).padStart(12, '0').slice(-12);
  const r = () =>
    Math.floor(rnd() * 0x10000)
      .toString(16)
      .padStart(4, '0');
  return `${r()}${r()}-${r()}-4${r().slice(1)}-a${r().slice(1)}-${hex}`;
}

const iso = (d: Date) => d.toISOString().replace(/\.\d{3}Z$/, 'Z');
const minutesAgo = (now: Date, m: number) => new Date(now.getTime() - m * 60_000);

/** Start of the Tehran day `daysAgo` days before today. */
function tehranDayStart(now: Date, daysAgo: number): Date {
  return jalaliToDate(addJalaliDays(toJalali(now), -daysAgo));
}

/** A random instant inside a Tehran day, between 08:00 and 22:00, never in the future. */
function timeInDay(now: Date, daysAgo: number): Date {
  const start = tehranDayStart(now, daysAgo).getTime();
  const t = start + (8 * 60 + int(0, 14 * 60)) * 60_000;
  return new Date(Math.min(t, now.getTime() - int(2, 90) * 60_000));
}

// --------------------------------------------------------------- vocabulary

const FIRST = [
  'سارا',
  'علی',
  'مریم',
  'رضا',
  'نگار',
  'امید',
  'زهرا',
  'محمد',
  'فاطمه',
  'حسین',
  'الهام',
  'مهدی',
  'نرگس',
  'کیوان',
  'پریسا',
  'آرش',
  'شیما',
  'بهروز',
  'لیلا',
  'حامد',
  'نیلوفر',
  'سینا',
  'مینا',
  'پویا',
  'هانیه',
  'یاسر',
  'رویا',
  'کامران',
  'ترانه',
  'فرهاد',
];
const LAST = [
  'محمدی',
  'رضایی',
  'کاظمی',
  'احمدی',
  'حسینی',
  'کریمی',
  'موسوی',
  'جعفری',
  'صادقی',
  'رحیمی',
  'نوری',
  'اکبری',
  'قاسمی',
  'شریفی',
  'طاهری',
  'مرادی',
  'باقری',
  'عزیزی',
  'یوسفی',
  'فرهادی',
];
const CITIES = ['تهران', 'اصفهان', 'شیراز', 'مشهد', 'تبریز', 'کرج', 'رشت', 'یزد'];
const PREFIXES = ['912', '935', '919', '901', '936', '921', '990', '937', '913', '930'];

const randomMobile = () => `98${pick(PREFIXES)}${String(int(0, 9_999_999)).padStart(7, '0')}`;
const fullName = () => `${pick(FIRST)} ${pick(LAST)}`;

const CAMPAIGNS = [
  'حراج یلدا فروشگاه نارنج! تا ۴۰٪ تخفیف روی همه محصولات. narenj.shop/yalda لغو۱۱',
  'ارسال رایگان برای خریدهای بالای ۵۰۰ هزار تومان تا پایان هفته. لغو۱۱',
  'به باشگاه مشتریان نارنج خوش آمدید! ۱۰۰ امتیاز هدیه گرفتید.',
  'کالکشن زمستانی رسید؛ اولین نفری باشید که می‌بینید: narenj.shop/new لغو۱۱',
];
const SERVICE = [
  '{name} عزیز، سفارش شما ارسال شد. پیگیری: narenj.shop/t',
  'یادآوری: سبد خرید شما منتظر است. narenj.shop/cart',
  'پرداخت شما با موفقیت انجام شد. سپاس از خرید شما.',
];
const OTP_BODY = 'کد تأیید شما: ۵۸۲۱۴\nفروشگاه نارنج';

const PRICE_PER_PART = 1_180; // rial, with VAT and levy
const partsOf = (body: string) => (body.length <= 70 ? 1 : Math.ceil(body.length / 67));

const OPERATOR_PREFIX: Record<string, 'mci' | 'irancell' | 'rightel'> = { '91': 'mci', '99': 'mci', '93': 'irancell', '90': 'irancell', '92': 'rightel' };
const operatorOf = (mobile: string) => OPERATOR_PREFIX[mobile.slice(2, 4)] ?? 'mvno';

const DEFAULT_PREFS: NotificationPreferences = {
  lowBalance: { sms: true, email: true },
  kyc: { sms: true, email: true },
  templates: { sms: false, email: true },
  webhooks: { sms: false, email: true },
  tickets: { sms: true, email: true },
  loginAlert: { sms: true, email: false },
  lowBalanceThreshold: 500_000,
};

// -------------------------------------------------------------------- seed

export function seed(): MockDb {
  rnd = mulberry32(1405);
  idCounter = 0;
  const now = new Date();
  const created = (daysAgo: number) => iso(new Date(now.getTime() - daysAgo * 86_400_000));

  const db: MockDb = {
    users: [],
    accounts: [],
    memberships: [],
    invitations: [],
    otherSessions: [],
    otpChallenges: new Map(),
    totpChallenges: new Map(),
    pendingTotpSecrets: new Map(),
    preferences: new Map(),
    ledger: [],
    payments: [],
    invoices: [],
    topups: [],
    kycDocuments: [],
    templates: [],
    lines: [],
    lineRequests: [],
    requests: [],
    messages: [],
    inbound: [],
    contacts: [],
    groups: [],
    fields: [],
    apiKeys: [],
    webhooks: [],
    deliveries: [],
    apiLogs: [],
    tickets: [],
    notifications: [],
    activity: [],
  };

  // ----------------------------------------------------------- people

  const user = (name: string, mobile: string, extra: Partial<MockUser> = {}): MockUser => {
    const u: MockUser = {
      id: id(),
      name,
      mobile,
      email: null,
      emailVerified: false,
      totpEnabled: false,
      createdAt: created(120),
      password: 'Tekma1234',
      ...extra,
    };
    db.users.push(u);
    db.preferences.set(u.id, structuredClone(DEFAULT_PREFS));
    return u;
  };
  const account = (a: Partial<MockAccount> & Pick<MockAccount, 'name' | 'type'>): MockAccount => {
    const acc: MockAccount = {
      id: id(),
      status: 'active',
      kycStatus: 'verified',
      kycLevel: 1,
      legalName: null,
      canSend: true,
      dailyMessageLimit: 50_000,
      maxTps: 30,
      createdAt: created(110),
      available: 0,
      held: 0,
      lowBalanceThreshold: 500_000,
      commitmentSigned: false,
      livenessPassed: false,
      ...a,
    };
    db.accounts.push(acc);
    return acc;
  };
  const member = (u: MockUser, a: MockAccount, role: Role, daysAgo = 100): MockMembership => {
    const m = { userId: u.id, accountId: a.id, role, joinedAt: created(daysAgo) };
    db.memberships.push(m);
    return m;
  };

  const sara = user('سارا محمدی', '989121234567', { email: 'sara@narenj.shop', emailVerified: false });
  const ali = user('علی رضایی', '989129876543', { createdAt: created(0) });
  const maryam = user('مریم کاظمی', '989351112233', { email: 'dr.kazemi@labkhand.clinic', emailVerified: true, totpEnabled: true });
  const reza = user('رضا احمدی', '989122223344');
  const negar = user('نگار حسینی', '989193334455');
  const omid = user('امید کریمی', '989364445566');

  const narenj = account({
    name: 'فروشگاه نارنج',
    type: 'company',
    legalName: 'شرکت بازرگانی نارنج پارسیان',
    available: 24_580_000,
    held: 118_000,
    createdAt: created(140),
  });
  const aseman = account({ name: 'آژانس سفر آسمان', type: 'company', legalName: 'شرکت خدمات مسافرتی آسمان آبی', kycLevel: 2, available: 61_200_000 });
  const aliAcc = account({
    name: 'علی رضایی',
    type: 'individual',
    status: 'pending_kyc',
    kycStatus: 'not_submitted',
    kycLevel: 0,
    canSend: false,
    dailyMessageLimit: 0,
    createdAt: created(0),
  });
  const labkhand = account({
    name: 'کلینیک دندان‌پزشکی لبخند',
    type: 'company',
    kycStatus: 'pending',
    kycLevel: 1,
    available: 3_150_000,
    lowBalanceThreshold: 5_000_000,
    commitmentSigned: true,
    livenessPassed: true,
  });
  const ketab = account({ name: 'کافه کتاب پاییز', type: 'individual', available: 9_000_000 });

  member(sara, narenj, 'owner', 140);
  member(reza, narenj, 'admin', 90);
  member(negar, narenj, 'finance', 60);
  member(omid, narenj, 'developer', 30);
  member(sara, aseman, 'developer', 45);
  member(omid, aseman, 'owner', 120);
  member(ali, aliAcc, 'owner', 0);
  member(maryam, labkhand, 'owner', 80);
  member(reza, ketab, 'owner', 200);

  db.invitations.push(
    {
      id: id(),
      accountId: ketab.id,
      mobile: sara.mobile,
      role: 'sender',
      invitedBy: reza.name,
      createdAt: created(1),
      expiresAt: created(-6),
      status: 'pending',
    },
    {
      id: id(),
      accountId: narenj.id,
      mobile: '989127778899',
      role: 'sender',
      invitedBy: sara.name,
      createdAt: created(2),
      expiresAt: created(-5),
      status: 'pending',
    },
  );

  db.otherSessions.push(
    {
      id: id(),
      userId: sara.id,
      ip: '5.160.12.44',
      userAgent: 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) Safari/604.1',
      remember: true,
      createdAt: created(6),
      lastSeenAt: iso(minutesAgo(now, 180)),
    },
    {
      id: id(),
      userId: sara.id,
      ip: '91.98.33.7',
      userAgent: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/131.0 Safari/537.36',
      remember: false,
      createdAt: created(2),
      lastSeenAt: created(1),
    },
  );

  // ------------------------------------------------------------- lines

  const sharedLine = {
    id: id(),
    accountId: narenj.id,
    number: '30001234',
    type: 'sms' as const,
    class: 'advertising' as const,
    shared: true,
    inbound: false,
    status: 'active' as const,
    isDefault: false,
  };
  const serviceLine = {
    id: id(),
    accountId: narenj.id,
    number: '2000660110',
    type: 'sms' as const,
    class: 'service' as const,
    shared: false,
    inbound: true,
    status: 'active' as const,
    isDefault: true,
  };
  const otpLine = {
    id: id(),
    accountId: narenj.id,
    number: '90006601',
    type: 'sms' as const,
    class: 'otp' as const,
    shared: false,
    inbound: false,
    status: 'active' as const,
    isDefault: false,
  };
  db.lines.push(sharedLine, serviceLine, otpLine);
  db.lines.push({
    id: id(),
    accountId: aliAcc.id,
    number: '50001234',
    type: 'sms',
    class: 'advertising',
    shared: true,
    inbound: false,
    status: 'active',
    isDefault: true,
  });
  db.lines.push({
    id: id(),
    accountId: labkhand.id,
    number: '3000505050',
    type: 'sms',
    class: 'service',
    shared: false,
    inbound: true,
    status: 'active',
    isDefault: true,
  });
  db.lineRequests.push({
    id: id(),
    accountId: narenj.id,
    kind: 'dedicated',
    prefix: '2000',
    preferredNumber: '20006601',
    lineId: null,
    note: 'برای پیامک‌های خدماتی سفارش‌ها',
    status: 'waiting_operator',
    adminNote: 'مدارک کامل است؛ منتظر تأیید اپراتور.',
    checklist: [
      { key: 'kyc_level2', done: true },
      { key: 'company', done: true },
      { key: 'commitment_letter', done: true },
      { key: 'operator_approval', done: false },
    ],
    createdAt: created(9),
    updatedAt: created(3),
  });

  // --------------------------------------------------------- templates

  db.templates.push(
    {
      id: id(),
      accountId: narenj.id,
      kind: 'otp',
      title: 'کد ورود',
      body: 'کد تأیید شما: {0}\nفروشگاه نارنج',
      paramCount: 1,
      status: 'approved',
      reviewNote: null,
      createdAt: created(80),
    },
    {
      id: id(),
      accountId: narenj.id,
      kind: 'text',
      title: 'ارسال سفارش',
      body: '{0} عزیز، سفارش {1} ارسال شد. پیگیری: narenj.shop/t/{2}',
      paramCount: 3,
      status: 'approved',
      reviewNote: null,
      createdAt: created(60),
    },
    {
      id: id(),
      accountId: narenj.id,
      kind: 'text',
      title: 'یادآوری سبد خرید',
      body: '{0} عزیز، سبد خرید شما منتظر است.',
      paramCount: 1,
      status: 'pending',
      reviewNote: null,
      createdAt: created(1),
    },
    {
      id: id(),
      accountId: narenj.id,
      kind: 'text',
      title: 'کد تخفیف',
      body: 'کد تخفیف {0} برای شما فعال شد!',
      paramCount: 1,
      status: 'rejected',
      reviewNote: 'متن تبلیغاتی در الگوی خدماتی مجاز نیست.',
      createdAt: created(5),
    },
    {
      id: id(),
      accountId: labkhand.id,
      kind: 'text',
      title: 'یادآوری نوبت',
      body: '{0} عزیز، نوبت شما {1} ساعت {2} است.',
      paramCount: 3,
      status: 'approved',
      reviewNote: null,
      createdAt: created(40),
    },
  );

  // ----------------------------------------------------------- traffic

  const lineNumbers = { advertising: sharedLine.number, service: serviceLine.number, otp: otpLine.number };
  for (let day = 29; day >= 0; day--) {
    const start = tehranDayStart(now, day);
    const weekday = (start.getUTCDay() + 1) % 7; // Tehran midnight is the previous UTC evening
    const friday = weekday === 5;
    const campaignToday = day % 4 === 1 || day === 0;
    const plans: { kind: 'sms' | 'otp'; source: 'panel' | 'api'; body: string; recipients: number; line: keyof typeof lineNumbers }[] = [];
    // OTP traffic, batched per day as API requests (one per hour-ish block).
    const otpCount = friday ? int(180, 320) : int(420, 760);
    plans.push({ kind: 'otp', source: 'api', body: OTP_BODY, recipients: otpCount, line: 'otp' });
    plans.push({ kind: 'sms', source: 'api', body: pick(SERVICE), recipients: friday ? int(60, 140) : int(150, 420), line: 'service' });
    if (campaignToday && !friday) plans.push({ kind: 'sms', source: 'panel', body: pick(CAMPAIGNS), recipients: int(600, 1600), line: 'advertising' });
    if (rnd() < 0.35) plans.push({ kind: 'sms', source: 'panel', body: pick(SERVICE), recipients: int(1, 12), line: 'service' });

    for (const p of plans) {
      const at = timeInDay(now, day);
      if (day === 0 && at.getTime() > now.getTime()) continue;
      const rejected = p.recipients > 50 ? int(0, Math.ceil(p.recipients * 0.01)) : 0;
      const accepted = p.recipients - rejected;
      const fresh = (now.getTime() - at.getTime()) / 60_000 < 45;
      const deliveredRate = p.kind === 'otp' ? 0.97 : 0.94 + rnd() * 0.03;
      const delivered = Math.round(accepted * (fresh ? deliveredRate * 0.6 : deliveredRate));
      const pending = fresh ? Math.round((accepted - delivered) * 0.8) : int(0, Math.ceil(accepted * 0.004));
      const failed = Math.max(0, accepted - delivered - pending);
      const statusCounts: Partial<Record<MessageStatus, number>> = { DELIVERED: delivered };
      if (pending) statusCounts.SENT_TO_OPERATOR = pending;
      if (failed) {
        const blacklist = Math.round(failed * 0.3);
        statusCounts.UNDELIVERED = failed - blacklist;
        if (blacklist) statusCounts.REJECTED_BLACKLIST = blacklist;
      }
      const parts = partsOf(p.body);
      const reqId = id();
      const req = {
        id: reqId,
        accountId: narenj.id,
        kind: p.kind,
        source: p.source,
        sender: lineNumbers[p.line],
        bodyPreview: p.body.replace('{name}', 'مشتری').slice(0, 120),
        recipients: p.recipients,
        rejected,
        statusCounts: statusCounts as Record<string, number>,
        totalPrice: accepted * parts * PRICE_PER_PART,
        sandbox: false,
        sendAt: null,
        canceledAt: null,
        createdAt: iso(at),
      };
      db.requests.push(req);

      // A sample of the individual messages (enough for lists and details).
      const sample = Math.min(accepted, p.kind === 'otp' ? 6 : 10);
      const pool: MessageStatus[] = [];
      for (const [s, n] of Object.entries(statusCounts))
        for (let i = 0; i < Math.max(1, Math.round((n / accepted) * sample)); i++) pool.push(s as MessageStatus);
      for (let i = 0; i < sample; i++) {
        const recipient = randomMobile();
        const status = pool[i % pool.length] ?? 'DELIVERED';
        const sentAt = new Date(at.getTime() + int(2, 40) * 1000);
        const statusAt = new Date(sentAt.getTime() + int(3, 240) * 1000);
        const name = pick(FIRST);
        const events = [
          { from: null, to: 'ACCEPTED' as const, at: iso(at) },
          { from: 'ACCEPTED' as const, to: 'SUBMITTED' as const, at: iso(sentAt) },
          ...(status === 'SENT_TO_OPERATOR' ? [{ from: 'SUBMITTED' as const, to: 'SENT_TO_OPERATOR' as const, at: iso(statusAt) }] : []),
          ...(status !== 'SENT_TO_OPERATOR' ? [{ from: 'SUBMITTED' as const, to: status, at: iso(statusAt) }] : []),
        ];
        const m: MockMessage = {
          id: id(),
          accountId: narenj.id,
          requestId: reqId,
          recipient,
          sender: req.sender,
          operator: operatorOf(recipient),
          status,
          parts,
          price: parts * PRICE_PER_PART,
          sandbox: false,
          errorCode: status === 'UNDELIVERED' ? 'absent_subscriber' : status === 'REJECTED_BLACKLIST' ? 'blacklisted' : null,
          statusAt: iso(statusAt),
          createdAt: iso(at),
          body: p.body.replace('{name}', name),
          events,
        };
        db.messages.push(m);
      }
    }
  }
  // A scheduled campaign for tomorrow and a sandbox test.
  db.requests.push({
    id: id(),
    accountId: narenj.id,
    kind: 'sms',
    source: 'panel',
    sender: sharedLine.number,
    bodyPreview: CAMPAIGNS[1]!,
    recipients: 2400,
    rejected: 0,
    statusCounts: { DEFERRED: 2400 },
    totalPrice: 2400 * 2 * PRICE_PER_PART,
    sandbox: false,
    sendAt: iso(new Date(tehranDayStart(now, -1).getTime() + 10 * 3_600_000)),
    canceledAt: null,
    createdAt: iso(minutesAgo(now, 50)),
  });
  db.requests.push({
    id: id(),
    accountId: narenj.id,
    kind: 'sms',
    source: 'api',
    sender: serviceLine.number,
    bodyPreview: 'پیام آزمایشی از محیط sandbox',
    recipients: 3,
    rejected: 0,
    statusCounts: { DELIVERED: 3 },
    totalPrice: 0,
    sandbox: true,
    sendAt: null,
    canceledAt: null,
    createdAt: iso(minutesAgo(now, 300)),
  });
  db.requests.sort((a, b) => b.createdAt.localeCompare(a.createdAt));
  db.messages.sort((a, b) => b.createdAt.localeCompare(a.createdAt));

  // Labkhand: a little traffic.
  for (let day = 13; day >= 0; day--) {
    const at = timeInDay(now, day);
    const n = int(8, 40);
    db.requests.push({
      id: id(),
      accountId: labkhand.id,
      kind: 'sms',
      source: 'panel',
      sender: '3000505050',
      bodyPreview: 'بیمار گرامی، نوبت شما فردا ساعت ۱۰ صبح است. کلینیک لبخند',
      recipients: n,
      rejected: 0,
      statusCounts: { DELIVERED: n - 1, UNDELIVERED: 1 },
      totalPrice: n * PRICE_PER_PART,
      sandbox: false,
      sendAt: null,
      canceledAt: null,
      createdAt: iso(at),
    });
  }

  // ------------------------------------------------------------ inbound

  for (let i = 0; i < 18; i++) {
    const optOut = i % 6 === 2;
    db.inbound.push({
      id: id(),
      accountId: narenj.id,
      line: serviceLine.number,
      from: randomMobile(),
      body: optOut
        ? 'لغو۱۱'
        : pick(['سلام، سفارشم کی می‌رسه؟', 'ممنون از پیگیری', 'کد تخفیف کار نمی‌کنه', 'آدرس شعبه کجاست؟', 'باشه، ممنون', 'لطفاً تماس بگیرید']),
      optOut,
      receivedAt: iso(minutesAgo(now, i * 190 + int(5, 120))),
    });
  }

  // ----------------------------------------------------------- wallet

  const seller = {
    name: 'شرکت فناوری پیام‌رسان تکما',
    nationalId: '14012345678',
    economicCode: '411112223334',
    address: 'تهران، خیابان ولیعصر، پلاک ۱۲۰۰',
    postalCode: '1966843311',
  };
  const buyer = {
    name: narenj.legalName ?? narenj.name,
    nationalId: '10320887766',
    economicCode: '411998877665',
    address: 'اصفهان، خیابان چهارباغ بالا، پلاک ۴۲',
    postalCode: '8173645111',
  };
  const payment = (daysAgo: number, amount: number, status: 'paid' | 'failed' | 'expired' | 'pending', acc = narenj) => {
    const pid = id();
    const at = timeInDay(now, daysAgo);
    const paid = status === 'paid';
    const invoiceId = paid ? id() : null;
    db.payments.push({
      id: pid,
      accountId: acc.id,
      amount,
      status,
      gateway: 'zibal',
      redirectUrl: status === 'pending' ? `/wallet/payments/${pid}/return` : null,
      refNumber: paid ? String(int(100_000_000, 999_999_999)) : null,
      cardMasked: paid || status === 'failed' ? `6037-99**-****-${String(int(1000, 9999))}` : null,
      failureCode: status === 'failed' ? 'canceled_by_user' : null,
      invoiceId,
      createdAt: iso(at),
      paidAt: paid ? iso(new Date(at.getTime() + 90_000)) : null,
    });
    if (paid && invoiceId) {
      db.invoices.push({
        id: invoiceId,
        accountId: acc.id,
        number: `TK-1405-${String(db.invoices.length + 1041).padStart(5, '0')}`,
        kind: 'prepayment',
        amount,
        description: 'پیش‌پرداخت شارژ کیف پول پیامک',
        paymentId: pid,
        refNumber: db.payments[db.payments.length - 1]!.refNumber,
        seller,
        buyer,
        issuedAt: iso(new Date(at.getTime() + 95_000)),
      });
      db.ledger.push({
        id: id(),
        accountId: acc.id,
        account: 'available',
        amount,
        kind: 'topup_online',
        ref: pid,
        memo: 'شارژ آنلاین',
        createdAt: iso(new Date(at.getTime() + 92_000)),
      });
    }
  };
  payment(27, 20_000_000, 'paid');
  payment(20, 10_000_000, 'failed');
  payment(19, 10_000_000, 'paid');
  payment(12, 15_000_000, 'paid');
  payment(6, 5_000_000, 'expired');
  payment(4, 20_000_000, 'paid');
  payment(10, 5_000_000, 'paid', labkhand);
  db.topups.push(
    {
      id: id(),
      accountId: narenj.id,
      amount: 30_000_000,
      reference: '1405-882214',
      paidAt: created(25),
      status: 'approved',
      note: null,
      createdAt: created(25),
    },
    { id: id(), accountId: narenj.id, amount: 8_000_000, reference: '1405-990017', paidAt: created(1), status: 'pending', note: null, createdAt: created(1) },
  );
  db.ledger.push({
    id: id(),
    accountId: narenj.id,
    account: 'available',
    amount: 30_000_000,
    kind: 'topup',
    ref: 'receipt',
    memo: 'واریز بانکی (رسید ۱۴۰۵-۸۸۲۲۱۴)',
    createdAt: created(24),
  });
  for (const r of db.requests) {
    if (r.accountId !== narenj.id || r.sandbox || r.sendAt) continue;
    db.ledger.push({
      id: id(),
      accountId: narenj.id,
      account: 'available',
      amount: -(r.totalPrice ?? 0),
      kind: 'capture',
      ref: r.id,
      memo: r.kind === 'otp' ? 'هزینه کدهای تأیید' : 'هزینه ارسال پیامک',
      createdAt: r.createdAt,
    });
  }
  db.ledger.push({
    id: id(),
    accountId: narenj.id,
    account: 'held',
    amount: 118_000,
    kind: 'hold',
    ref: 'scheduled',
    memo: 'رزرو ارسال زمان‌بندی‌شده',
    createdAt: iso(minutesAgo(now, 50)),
  });
  db.ledger.sort((a, b) => b.createdAt.localeCompare(a.createdAt));
  db.payments.sort((a, b) => b.createdAt.localeCompare(a.createdAt));

  // ---------------------------------------------------------- contacts

  const groupNames = ['مشتریان وفادار', 'خبرنامه', 'همکاران', 'مشتریان تهران'];
  const groups = groupNames.map((name, i) => ({ id: id(), accountId: narenj.id, name, size: 0, createdAt: created(90 - i * 15) }));
  db.groups.push(...groups);
  db.fields.push({ accountId: narenj.id, key: 'city', label: 'شهر' }, { accountId: narenj.id, key: 'birthday', label: 'تاریخ تولد' });
  for (let i = 0; i < 140; i++) {
    const city = pick(CITIES);
    const gs = groups.filter((g, gi) => (gi === 0 && rnd() < 0.4) || (gi === 1 && rnd() < 0.6) || (gi === 2 && i < 12) || (gi === 3 && city === 'تهران'));
    gs.forEach((g) => (g.size += 1));
    const at = created(int(1, 120));
    db.contacts.push({
      id: id(),
      accountId: narenj.id,
      mobile: randomMobile(),
      name: rnd() < 0.92 ? fullName() : null,
      fields: { city, ...(rnd() < 0.5 ? { birthday: `13${int(60, 82)}/${String(int(1, 12)).padStart(2, '0')}/${String(int(1, 29)).padStart(2, '0')}` } : {}) },
      groupIds: gs.map((g) => g.id),
      optedOut: i % 23 === 5,
      createdAt: at,
      updatedAt: at,
    });
  }
  db.contacts.sort((a, b) => b.createdAt.localeCompare(a.createdAt));

  // -------------------------------------------------------- developers

  const liveKey = {
    id: id(),
    accountId: narenj.id,
    name: 'فروشگاه — سرور اصلی',
    prefix: 'sk_live_7Hq2',
    live: true,
    scopes: ['sms:send' as const, 'otp:send' as const, 'messages:read' as const],
    allowedIps: ['185.143.233.10'],
    lastUsedAt: iso(minutesAgo(now, 3)),
    expiresAt: null,
    revokedAt: null,
    createdAt: created(100),
  };
  const testKey = {
    id: id(),
    accountId: narenj.id,
    name: 'محیط آزمایشی',
    prefix: 'sk_test_Lk9a',
    live: false,
    scopes: ['sms:send' as const, 'messages:read' as const],
    allowedIps: [],
    lastUsedAt: created(2),
    expiresAt: null,
    revokedAt: null,
    createdAt: created(100),
  };
  db.apiKeys.push(liveKey, testKey, {
    id: id(),
    accountId: narenj.id,
    name: 'کلید قدیمی',
    prefix: 'sk_live_Pp01',
    live: true,
    scopes: ['sms:send'],
    allowedIps: [],
    lastUsedAt: created(70),
    expiresAt: null,
    revokedAt: created(60),
    createdAt: created(130),
  });
  const hook = {
    id: id(),
    accountId: narenj.id,
    url: 'https://narenj.shop/api/sms/status',
    events: ['message.status_changed' as const, 'inbound.received' as const],
    description: 'وضعیت تحویل سفارش‌ها',
    enabled: true,
    createdAt: created(70),
  };
  db.webhooks.push(hook);
  for (let i = 0; i < 15; i++) {
    const failed = i === 3 || i === 4;
    db.deliveries.push({
      id: id(),
      accountId: narenj.id,
      webhookId: hook.id,
      event: i % 5 === 0 ? 'inbound.received' : 'message.status_changed',
      status: failed ? 'failed' : 'delivered',
      attempts: failed ? 5 : 1,
      responseStatus: failed ? 502 : 200,
      error: failed ? 'upstream returned 502' : null,
      createdAt: iso(minutesAgo(now, i * 37 + 4)),
      lastAttemptAt: iso(minutesAgo(now, i * 37 + 2)),
    });
  }
  const paths = ['/v1/sms/send', '/v1/otp/send', '/v1/messages/{id}', '/v1/account/balance'];
  for (let i = 0; i < 60; i++) {
    const err = i % 13 === 7;
    db.apiLogs.push({
      id: id(),
      accountId: narenj.id,
      apiKeyId: i % 9 === 0 ? testKey.id : liveKey.id,
      keyPrefix: i % 9 === 0 ? testKey.prefix : liveKey.prefix,
      method: i % 4 === 2 ? 'GET' : 'POST',
      path: pick(paths).replace('{id}', id().slice(0, 8)),
      status: err ? 422 : i % 4 === 2 ? 200 : 202,
      errorCode: err ? 'validation_failed' : null,
      durationMs: int(18, 240),
      ip: '185.143.233.10',
      createdAt: iso(minutesAgo(now, i * 11 + 1)),
    });
  }

  // ------------------------------------------------------------ support

  const ticket = (
    subject: string,
    category: 'technical' | 'billing' | 'kyc' | 'lines' | 'other',
    status: 'open' | 'answered' | 'closed',
    daysAgo: number,
    thread: [string, string][],
  ) => {
    const t0 = new Date(now.getTime() - daysAgo * 86_400_000);
    const messages = thread.map(([who, body], i) => ({
      id: id(),
      author: (who === 'staff' ? 'staff' : 'customer') as 'staff' | 'customer',
      authorName: who === 'staff' ? 'پشتیبانی تکما' : sara.name,
      body,
      attachments: [],
      createdAt: iso(new Date(t0.getTime() + i * 3_100_000)),
    }));
    db.tickets.push({
      id: id(),
      accountId: narenj.id,
      number: 1020 + db.tickets.length * 7,
      subject,
      category,
      status,
      createdAt: iso(t0),
      lastMessageAt: messages[messages.length - 1]!.createdAt,
      messages,
    });
  };
  ticket('گزارش تحویل برخی پیام‌ها دیر می‌رسد', 'technical', 'answered', 2, [
    ['customer', 'سلام، گزارش تحویل بعضی پیام‌های همراه اول با تأخیر چندساعته می‌رسد.'],
    ['staff', 'سلام، بررسی شد؛ تأخیر از سمت اپراتور بود و برطرف شده است. در صورت تکرار خبر دهید.'],
  ]);
  ticket('صدور فاکتور رسمی برای شارژ آبان', 'billing', 'open', 0, [['customer', 'لطفاً فاکتور رسمی شارژ‌های آبان را با کد اقتصادی شرکت صادر کنید.']]);
  ticket('درخواست خط خدماتی ۲۰۰۰', 'lines', 'closed', 18, [
    ['customer', 'برای ارسال پیامک سفارش‌ها خط خدماتی لازم داریم.'],
    ['staff', 'درخواست شما ثبت شد و در صفحه خطوط قابل پیگیری است.'],
  ]);

  // ------------------------------------------------------ notifications

  const notify = (
    u: MockUser,
    acc: MockAccount,
    kind: MockDb['notifications'][number]['kind'],
    title: string,
    body: string | null,
    link: string | null,
    minutes: number,
    read: boolean,
  ) =>
    db.notifications.push({
      id: id(),
      accountId: acc.id,
      userId: u.id,
      kind,
      title,
      body,
      link,
      readAt: read ? iso(minutesAgo(now, minutes - 5)) : null,
      createdAt: iso(minutesAgo(now, minutes)),
    });
  notify(sara, narenj, 'ticket_answered', 'تیکت شما پاسخ داده شد', 'گزارش تحویل برخی پیام‌ها دیر می‌رسد', '/support', 35, false);
  notify(sara, narenj, 'template_rejected', 'الگوی «کد تخفیف» رد شد', 'متن تبلیغاتی در الگوی خدماتی مجاز نیست.', '/templates', 60 * 26, false);
  notify(sara, narenj, 'webhook_failing', 'خطا در ارسال وب‌هوک', 'narenj.shop/api/sms/status پاسخ ۵۰۲ داد.', '/developers', 60 * 3, false);
  notify(sara, narenj, 'payment_paid', 'پرداخت ۲ میلیون تومانی موفق بود', 'کیف پول شارژ شد.', '/wallet', 60 * 24 * 4, true);
  notify(sara, narenj, 'line_request_updated', 'درخواست خط به اپراتور ارسال شد', null, '/lines', 60 * 24 * 3, true);
  notify(sara, narenj, 'login_new_device', 'ورود از دستگاه تازه', 'iPhone · Safari', '/settings', 60 * 24 * 6, true);
  notify(sara, narenj, 'topup_approved', 'واریز بانکی تأیید شد', '۳ میلیون تومان به کیف پول اضافه شد.', '/wallet', 60 * 24 * 24, true);
  notify(ali, aliAcc, 'kyc_pending', 'به تکما پیامک خوش آمدید', 'برای ارسال واقعی، احراز هویت را کامل کنید.', '/kyc', 2, false);
  notify(maryam, labkhand, 'kyc_pending', 'مدارک سطح ۲ در حال بررسی است', null, '/kyc', 60 * 20, false);
  notify(maryam, labkhand, 'low_balance', 'موجودی کیف پول کم است', null, '/wallet', 60 * 5, false);

  // ----------------------------------------------------------- activity

  const act = (actor: MockUser | null, actorType: 'customer' | 'system' | 'api_key' | 'admin', action: string, entityType: string, minutes: number) =>
    db.activity.push({
      id: id(),
      accountId: narenj.id,
      actorType,
      actorName: actor?.name ?? (actorType === 'api_key' ? liveKey.prefix : actorType === 'admin' ? 'پشتیبانی تکما' : null),
      action,
      entityType,
      entityId: id(),
      ip: actor ? '5.160.12.44' : null,
      createdAt: iso(minutesAgo(now, minutes)),
    });
  act(sara, 'customer', 'session.login', 'session', 12);
  act(sara, 'customer', 'sms.send', 'message_request', 60 * 5);
  act(null, 'api_key', 'sms.send', 'message_request', 60 * 6);
  act(omid, 'customer', 'webhook.update', 'webhook', 60 * 24);
  act(sara, 'customer', 'template.create', 'template', 60 * 25);
  act(sara, 'customer', 'member.invite', 'invitation', 60 * 48);
  act(negar, 'customer', 'payment.create', 'payment', 60 * 24 * 4);
  act(null, 'admin', 'topup.approve', 'topup', 60 * 24 * 24);
  act(omid, 'customer', 'api_key.create', 'api_key', 60 * 24 * 30);
  act(sara, 'customer', 'kyc.submit', 'kyc', 60 * 24 * 100);

  // KYC documents of the level-2 case in review.
  db.kycDocuments.push(
    {
      id: id(),
      accountId: labkhand.id,
      type: 'official_gazette',
      fileName: 'rooznameh-rasmi.pdf',
      contentType: 'application/pdf',
      size: 482_113,
      status: 'pending',
      createdAt: created(1),
    },
    {
      id: id(),
      accountId: labkhand.id,
      type: 'national_card',
      fileName: 'cart-meli.jpg',
      contentType: 'image/jpeg',
      size: 291_004,
      status: 'accepted',
      createdAt: created(1),
    },
  );

  return db;
}
