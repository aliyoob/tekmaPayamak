/**
 * In-memory backend state for mock mode (browser) and tests (node).
 * Seeded deterministically with Persian data; resetDb() restores the seed.
 */
import { fakerFA as faker } from '@faker-js/faker';
import type {
  Adjustment,
  Admin,
  ApiKey,
  ApiScope,
  AuditLog,
  Hold,
  KycDocument,
  LedgerEntry,
  Line,
  PriceItem,
  PriceListVersion,
  ProviderAccount,
  ProviderBalanceSnapshot,
  ProviderCostVersion,
  Settings,
  StoredFile,
  TaxRate,
  Template,
  Tenant,
  Topup,
} from '@/api/core/model';
import { DEMO_ACCOUNTS, MOCK_PASSWORD, MOCK_TEMP_PASSWORD } from './demo-accounts';
import { seedMessaging, type MockMessaging } from './messaging-seed';
import { seedKyc, type MockKyc } from './kyc-seed';
import { seedSupport, type MockSupport } from './support-seed';

export { DEMO_ACCOUNTS, MOCK_BAD_TOTP, MOCK_PASSWORD, MOCK_TEMP_PASSWORD } from './demo-accounts';

export interface MockAdmin extends Admin {
  password: string;
  createdBy: string | null;
  /** Admins who reset this admin's password (four-eyes exclusion). */
  passwordResetBy: string[];
  /** Secret from /auth/totp/setup awaiting /auth/totp/confirm. */
  pendingTotpSecret?: string;
}

/** The Admin as the API returns it (mock-only bookkeeping stripped). */
export function publicAdmin(a: MockAdmin): Admin {
  const { password: _p, createdBy: _c, passwordResetBy: _r, pendingTotpSecret: _t, ...rest } = a;
  return rest;
}

export interface MockPriceList {
  id: string;
  name: string;
  isDefault: boolean;
  createdAt: string;
  updatedAt: string;
}

export interface MockLedgerEntry extends LedgerEntry {
  tenantId: string;
}

export interface MockChallenge {
  adminId: string;
  next: 'totp_verify' | 'totp_enroll';
  expiresAt: number;
}

export interface MockDb {
  admins: MockAdmin[];
  tenants: Tenant[];
  kycDocuments: KycDocument[];
  apiKeys: ApiKey[];
  lines: Line[];
  providerAccounts: ProviderAccount[];
  balanceSnapshots: Record<string, ProviderBalanceSnapshot[]>;
  costVersions: ProviderCostVersion[];
  wallets: Record<string, { available: number; held: number }>;
  ledger: MockLedgerEntry[];
  holds: Hold[];
  topups: Topup[];
  receipts: StoredFile[];
  adjustments: Adjustment[];
  priceLists: MockPriceList[];
  priceVersions: PriceListVersion[];
  taxRates: TaxRate[];
  templates: Template[];
  auditLogs: AuditLog[];
  settings: Settings;
  challenges: Map<string, MockChallenge>;
  idempotency: Map<string, { body: string; status: number; response: unknown }>;
  /** messaging.yaml and smpp.yaml state (src/mocks/messaging-seed.ts). */
  messaging: MockMessaging;
  /** support.yaml state (src/mocks/support-seed.ts). */
  support: MockSupport;
  /** kyc.yaml state: portal KYC cases and online payments (src/mocks/kyc-seed.ts). */
  kyc: MockKyc;
}

const DAY = 86_400_000;
const iso = (t: number) => new Date(t).toISOString().replace(/\.\d{3}Z$/, 'Z');

export function mobile() {
  return `989${faker.helpers.arrayElement(['12', '13', '19', '35', '36', '37', '01', '02', '21', '22', '90', '91'])}${faker.string.numeric(7)}`;
}

function seed(): MockDb {
  faker.seed(1405_09_11);
  const now = Date.now();
  const past = (maxDays: number, minDays = 0) => iso(now - faker.number.int({ min: minDays * DAY, max: maxDays * DAY }));

  // ------------------------------------------------------------ admins
  const admins: MockAdmin[] = DEMO_ACCOUNTS.map((acc, i) => {
    const isNew = acc.email === 'new@tekma.dev';
    return {
      id: faker.string.uuid(),
      name: i === 0 ? 'علی درخشان' : faker.person.fullName(),
      email: acc.email,
      mobile: mobile(),
      roles: acc.roles,
      status: 'active',
      totpEnrolled: !!acc.totp,
      mustChangePassword: isNew,
      lastLoginAt: isNew ? null : past(5),
      createdAt: past(400, 60),
      password: isNew ? MOCK_TEMP_PASSWORD : MOCK_PASSWORD,
      createdBy: null,
      passwordResetBy: [],
    };
  });
  const superAdmin = admins[0]!;
  for (const a of admins.slice(1)) a.createdBy = superAdmin.id;
  admins.push({
    id: faker.string.uuid(),
    name: faker.person.fullName(),
    email: 'former@tekma.dev',
    mobile: null,
    roles: ['finance'],
    status: 'disabled',
    totpEnrolled: true,
    mustChangePassword: false,
    lastLoginAt: past(200, 100),
    createdAt: past(500, 300),
    password: MOCK_PASSWORD,
    createdBy: superAdmin.id,
    passwordResetBy: [],
  });
  admins.push({
    id: faker.string.uuid(),
    name: faker.person.fullName(),
    email: 'locked@tekma.dev',
    mobile: mobile(),
    roles: ['support'],
    status: 'locked',
    totpEnrolled: true,
    mustChangePassword: false,
    lastLoginAt: past(30, 2),
    createdAt: past(300, 100),
    password: MOCK_PASSWORD,
    createdBy: superAdmin.id,
    passwordResetBy: [],
  });
  const financeAdmin = admins[1]!;
  const opsAdmin = admins[4]!;

  // ------------------------------------------------------- price lists
  const defaultList: MockPriceList = { id: faker.string.uuid(), name: 'تعرفه پایه', isDefault: true, createdAt: past(300, 200), updatedAt: past(30) };
  const vipList: MockPriceList = { id: faker.string.uuid(), name: 'سازمانی ویژه', isDefault: false, createdAt: past(200, 100), updatedAt: past(20) };
  const resellerList: MockPriceList = { id: faker.string.uuid(), name: 'نمایندگان فروش', isDefault: false, createdAt: past(150, 90), updatedAt: past(10) };
  const priceLists = [defaultList, vipList, resellerList];

  const baseItems = (factor: number): PriceItem[] => [
    { channel: 'sms', operator: 'any', encoding: 'ucs2', lineClass: 'any', unitNet: Math.round(1150 * factor) },
    { channel: 'sms', operator: 'any', encoding: 'gsm7', lineClass: 'any', unitNet: Math.round(1450 * factor) },
    { channel: 'sms', operator: 'mci', encoding: 'ucs2', lineClass: 'advertising', unitNet: Math.round(1100 * factor) },
    { channel: 'otp', operator: 'any', encoding: 'any', lineClass: 'any', unitNet: Math.round(1300 * factor) },
    { channel: 'voice_tts', operator: 'any', encoding: 'any', lineClass: 'any', unitNet: Math.round(4500 * factor) },
    { channel: 'smart', operator: 'any', encoding: 'any', lineClass: 'any', unitNet: Math.round(2200 * factor) },
  ];
  const priceVersions: PriceListVersion[] = [];
  for (const [list, factor] of [
    [defaultList, 1],
    [vipList, 0.85],
    [resellerList, 0.78],
  ] as const) {
    priceVersions.push(
      {
        id: faker.string.uuid(),
        priceListId: list.id,
        version: 1,
        effectiveFrom: list.createdAt,
        items: baseItems(factor * 0.9),
        note: 'نسخه اولیه',
        createdBy: financeAdmin.id,
        createdAt: list.createdAt,
      },
      {
        id: faker.string.uuid(),
        priceListId: list.id,
        version: 2,
        effectiveFrom: past(60, 40),
        items: baseItems(factor),
        note: 'افزایش تعرفه اپراتورها',
        createdBy: financeAdmin.id,
        createdAt: past(70, 61),
      },
    );
  }
  priceVersions.push({
    id: faker.string.uuid(),
    priceListId: defaultList.id,
    version: 3,
    effectiveFrom: iso(now + 12 * DAY),
    items: baseItems(1.12),
    note: 'تعرفه سال جدید (زمان‌بندی‌شده)',
    createdBy: financeAdmin.id,
    createdAt: past(3),
  });

  const taxRates: TaxRate[] = [
    {
      id: faker.string.uuid(),
      effectiveFrom: past(700, 600),
      vatBasisPoints: 900,
      levyPerPart: 30,
      current: false,
      note: 'قانون بودجه ۱۴۰۳',
      createdBy: financeAdmin.id,
      createdAt: past(700, 650),
    },
    {
      id: faker.string.uuid(),
      effectiveFrom: past(300, 250),
      vatBasisPoints: 1000,
      levyPerPart: 40,
      current: true,
      note: 'قانون بودجه ۱۴۰۴',
      createdBy: financeAdmin.id,
      createdAt: past(320, 301),
    },
  ];

  // --------------------------------------------------- provider accounts
  const pa = (p: Partial<ProviderAccount> & Pick<ProviderAccount, 'name' | 'kind' | 'config'>): ProviderAccount => {
    const createdAt = past(300, 100);
    return {
      id: faker.string.uuid(),
      status: 'active',
      hasSecret: true,
      maxQps: null,
      maxConcurrency: null,
      circuit: 'closed',
      circuitChangedAt: null,
      lastCheck: null,
      lastBalance: null,
      lastBalanceAt: null,
      createdAt,
      configUpdatedAt: createdAt,
      updatedAt: past(3),
      ...p,
    };
  };
  const pishgamMain = pa({
    name: 'پیشگام اصلی',
    kind: 'pishgamrayan_ws',
    config: { kind: 'pishgamrayan_ws', timeoutSeconds: 30 },
    maxQps: 40,
    lastBalance: 1_284_500_000,
    lastBalanceAt: past(1),
    lastCheck: { checkedAt: past(1), ok: true, error: null, egressIp: '185.112.36.14' },
  });
  const pishgamSmart = pa({
    name: 'پیشگام هوشمند',
    kind: 'pishgamrayan_smart',
    config: { kind: 'pishgamrayan_smart' },
    lastBalance: 98_000_000,
    lastBalanceAt: past(2),
    lastCheck: { checkedAt: past(2), ok: false, error: 'IP not whitelisted (pishgam.66)', egressIp: '185.112.36.14' },
    circuit: 'half_open',
    circuitChangedAt: past(1),
  });
  const smppMci = pa({
    name: 'SMPP همراه اول',
    kind: 'smpp',
    config: {
      kind: 'smpp',
      host: 'smsc.example.ir',
      port: 2775,
      systemId: 'tekma01',
      systemType: '',
      bindType: 'trx',
      binds: 2,
      tps: 100,
      windowSize: 10,
      enquireLinkSeconds: 30,
      sourceTon: 5,
      sourceNpi: 0,
      destTon: 1,
      destNpi: 1,
      concatMode: 'udh8',
      egressNote: 'VPN سایت به سایت، IP خروجی 185.112.36.20',
    },
    status: 'disabled',
  });
  const fakeAcc = pa({
    name: 'شبیه‌ساز توسعه',
    kind: 'fake',
    config: {
      kind: 'fake',
      autoDeliver: true,
      autoDeliverAfter: '5s',
      reject: { '989120000000': 'REJECTED_BLACKLIST' },
      maxRecipientsPerCall: 100,
      maxTotalParts: 100,
      inboundPageSize: 100,
    },
    hasSecret: false,
  });
  const providerAccounts = [pishgamMain, pishgamSmart, smppMci, fakeAcc];

  const balanceSnapshots: Record<string, ProviderBalanceSnapshot[]> = {};
  for (const acc of [pishgamMain, pishgamSmart]) {
    let bal = acc.lastBalance ?? 0;
    balanceSnapshots[acc.id] = Array.from({ length: 30 }, (_, i) => {
      const snap = { balance: bal, takenAt: iso(now - i * DAY - 3_600_000) };
      bal += faker.number.int({ min: -30_000_000, max: 45_000_000 });
      bal = Math.max(bal, 5_000_000);
      return snap;
    });
  }
  const costVersions: ProviderCostVersion[] = [
    {
      id: faker.string.uuid(),
      providerAccountId: pishgamMain.id,
      version: 1,
      effectiveFrom: past(200, 150),
      items: [
        { channel: 'sms', operator: 'any', encoding: 'any', lineClass: 'any', unitCost: 820 },
        { channel: 'otp', operator: 'any', encoding: 'any', lineClass: 'any', unitCost: 950 },
      ],
      note: 'قرارداد ۱۴۰۴',
      createdBy: financeAdmin.id,
      createdAt: past(210, 201),
    },
  ];

  // ------------------------------------------------------------ tenants
  const tenants: Tenant[] = Array.from({ length: 42 }, (_, i) => {
    const type = faker.helpers.weightedArrayElement([
      { weight: 3, value: 'company' as const },
      { weight: 2, value: 'individual' as const },
    ]);
    const kycStatus =
      i < 3
        ? 'pending'
        : faker.helpers.weightedArrayElement([
            { weight: 6, value: 'verified' as const },
            { weight: 2, value: 'pending' as const },
            { weight: 2, value: 'not_submitted' as const },
            { weight: 1, value: 'rejected' as const },
          ]);
    const status =
      kycStatus === 'verified'
        ? faker.helpers.weightedArrayElement([
            { weight: 8, value: 'active' as const },
            { weight: 1, value: 'suspended' as const },
            { weight: 1, value: 'closed' as const },
          ])
        : kycStatus === 'rejected'
          ? faker.helpers.arrayElement(['pending_kyc', 'suspended'] as const)
          : 'pending_kyc';
    const createdAt = past(500, 1);
    const reviewed = kycStatus === 'verified' || kycStatus === 'rejected';
    return {
      id: faker.string.uuid(),
      name: type === 'company' ? faker.company.name() : faker.person.fullName(),
      type,
      nationalId: faker.helpers.maybe(() => faker.string.numeric(type === 'company' ? 11 : 10), { probability: 0.9 }) ?? null,
      contactName: type === 'company' ? faker.person.fullName() : null,
      contactMobile: mobile(),
      contactEmail: faker.helpers.maybe(() => faker.internet.email({ provider: 'example.ir' }).toLowerCase(), { probability: 0.7 }) ?? null,
      status,
      kycStatus,
      // Not drawn from faker, so the rest of the seed does not shift.
      kycLevel: kycStatus === 'verified' ? (i % 3 === 0 ? 1 : 2) : 0,
      kycNote: kycStatus === 'rejected' ? 'تصویر کارت ملی خوانا نیست.' : reviewed ? 'مدارک کامل است.' : null,
      kycReviewedAt: reviewed ? past(60) : null,
      kycReviewedBy: reviewed ? admins[3]!.id : null,
      priceListId: faker.helpers.maybe(() => faker.helpers.arrayElement([vipList.id, resellerList.id]), { probability: 0.25 }) ?? null,
      dailyMessageLimit: faker.helpers.maybe(() => faker.helpers.arrayElement([50_000, 200_000, 1_000_000]), { probability: 0.2 }) ?? null,
      maxTps: faker.helpers.maybe(() => faker.helpers.arrayElement([20, 50, 100]), { probability: 0.15 }) ?? null,
      refundUndelivered: faker.datatype.boolean({ probability: 0.15 }),
      note: faker.helpers.maybe(() => 'مشتری انتقالی از سامانه قبلی', { probability: 0.1 }) ?? null,
      createdAt,
      updatedAt: past(30),
    };
  }).sort((a, b) => b.createdAt.localeCompare(a.createdAt));

  // ---------------------------------------------------------- kyc docs
  const kycDocuments: KycDocument[] = [];
  for (const t of tenants) {
    if (t.kycStatus === 'not_submitted') continue;
    const types =
      t.type === 'company' ? (['official_gazette', 'company_registration', 'national_card'] as const) : (['national_card', 'birth_certificate'] as const);
    for (const type of types) {
      const contentType = faker.helpers.arrayElement(['image/jpeg', 'image/png', 'application/pdf'] as const);
      kycDocuments.push({
        id: faker.string.uuid(),
        tenantId: t.id,
        type,
        fileName: `${type}.${contentType === 'application/pdf' ? 'pdf' : contentType === 'image/png' ? 'png' : 'jpg'}`,
        contentType,
        size: faker.number.int({ min: 80_000, max: 3_500_000 }),
        sha256: faker.string.hexadecimal({ length: 64, casing: 'lower', prefix: '' }),
        note: null,
        uploadedBy: admins[2]!.id,
        createdAt: past(90, 1),
      });
    }
  }

  // ----------------------------------------------------------- api keys
  const apiKeys: ApiKey[] = [];
  const allScopes: ApiScope[] = ['sms:send', 'otp:send', 'voice:send', 'messages:read', 'inbound:read', 'account:read'];
  for (const t of tenants.slice(0, 30)) {
    const n = faker.number.int({ min: 0, max: 3 });
    for (let k = 0; k < n; k++) {
      const live = k !== 2;
      apiKeys.push({
        id: faker.string.uuid(),
        tenantId: t.id,
        name: faker.helpers.arrayElement(['سرور اصلی', 'اپلیکیشن موبایل', 'سامانه CRM', 'تست یکپارچه‌سازی']),
        prefix: `${live ? 'sk_live_' : 'sk_test_'}${faker.string.hexadecimal({ length: 4, casing: 'lower', prefix: '' })}`,
        scopes: faker.helpers.arrayElements(allScopes, { min: 1, max: 4 }),
        allowedIps: faker.helpers.maybe(() => ['185.112.36.0/24', '2.144.10.5'], { probability: 0.4 }) ?? [],
        live,
        lastUsedAt: faker.helpers.maybe(() => past(10), { probability: 0.7 }) ?? null,
        expiresAt: faker.helpers.maybe(() => iso(now + faker.number.int({ min: 10, max: 300 }) * DAY), { probability: 0.3 }) ?? null,
        revokedAt: faker.helpers.maybe(() => past(20), { probability: 0.15 }) ?? null,
        createdAt: past(200, 20),
      });
    }
  }

  // -------------------------------------------------------------- lines
  const lines: Line[] = Array.from({ length: 64 }, (_, i) => {
    const type = i % 9 === 8 ? ('voice' as const) : ('sms' as const);
    const cls = type === 'voice' ? 'service' : faker.helpers.arrayElement(['advertising', 'service', 'otp'] as const);
    const number =
      type === 'voice'
        ? `21${faker.string.numeric(8)}`
        : cls === 'advertising'
          ? `5000${faker.string.numeric(faker.number.int({ min: 4, max: 8 }))}`
          : cls === 'otp'
            ? `3000${faker.string.numeric(4)}`
            : `2000${faker.string.numeric(faker.number.int({ min: 4, max: 7 }))}`;
    const assignment = faker.helpers.weightedArrayElement([
      { weight: 5, value: 'dedicated' as const },
      { weight: 2, value: 'shared' as const },
      { weight: 2, value: 'none' as const },
    ]);
    return {
      id: faker.string.uuid(),
      number,
      type,
      class: cls,
      status: faker.helpers.weightedArrayElement([
        { weight: 8, value: 'active' as const },
        { weight: 2, value: 'inactive' as const },
        { weight: 1, value: 'expired' as const },
      ]),
      tenantId: assignment === 'dedicated' ? faker.helpers.arrayElement(tenants).id : null,
      shared: assignment === 'shared',
      inbound: type === 'sms' ? faker.datatype.boolean({ probability: 0.8 }) : false,
      providerAccountIds:
        type === 'voice' ? [pishgamMain.id] : [...faker.helpers.arrayElement<string[]>([[pishgamMain.id], [pishgamMain.id, smppMci.id], [fakeAcc.id]])],
      expiresAt: faker.helpers.maybe(() => iso(now + faker.number.int({ min: -20, max: 400 }) * DAY), { probability: 0.3 }) ?? null,
      note: faker.helpers.maybe(() => 'خط رند', { probability: 0.1 }) ?? null,
      createdAt: past(400, 1),
    };
  }).sort((a, b) => b.createdAt.localeCompare(a.createdAt));

  // ------------------------------------------------------------- wallet
  const wallets: MockDb['wallets'] = {};
  const ledger: MockLedgerEntry[] = [];
  const holds: Hold[] = [];
  for (const t of tenants) {
    let available = 0;
    let held = 0;
    const events = t.status === 'active' ? faker.number.int({ min: 3, max: 18 }) : faker.number.int({ min: 0, max: 2 });
    let at = now - 120 * DAY;
    for (let e = 0; e < events; e++) {
      at += faker.number.int({ min: 1, max: 6 }) * DAY;
      const tx = faker.string.uuid();
      if (e === 0 || faker.datatype.boolean({ probability: 0.35 })) {
        const amount = faker.helpers.arrayElement([5_000_000, 10_000_000, 25_000_000, 50_000_000, 120_000_000]);
        available += amount;
        ledger.push({
          id: faker.string.uuid(),
          transactionId: tx,
          tenantId: t.id,
          account: 'available',
          amount,
          kind: 'topup',
          ref: `topup:${faker.string.uuid()}`,
          memo: 'شارژ کیف پول',
          createdAt: iso(at),
        });
      } else {
        const amount = Math.min(available, faker.number.int({ min: 200_000, max: 6_000_000 }));
        if (amount <= 0) continue;
        const holdId = faker.string.uuid();
        const ref = `message_request:${faker.string.uuid()}`;
        ledger.push(
          {
            id: faker.string.uuid(),
            transactionId: tx,
            tenantId: t.id,
            account: 'available',
            amount: -amount,
            kind: 'hold',
            ref,
            memo: 'رزرو ارسال گروهی',
            createdAt: iso(at),
          },
          {
            id: faker.string.uuid(),
            transactionId: tx,
            tenantId: t.id,
            account: 'held',
            amount,
            kind: 'hold',
            ref,
            memo: 'رزرو ارسال گروهی',
            createdAt: iso(at),
          },
        );
        available -= amount;
        const open = e === events - 1;
        if (open) {
          held += amount;
          holds.push({
            id: holdId,
            tenantId: t.id,
            ref,
            amount,
            captured: 0,
            released: 0,
            remaining: amount,
            status: 'open',
            expiresAt: null,
            createdAt: iso(at),
            closedAt: null,
          });
        } else {
          const captured = Math.round(amount * faker.number.float({ min: 0.7, max: 1 }));
          const released = amount - captured;
          const tx2 = faker.string.uuid();
          ledger.push({
            id: faker.string.uuid(),
            transactionId: tx2,
            tenantId: t.id,
            account: 'held',
            amount: -captured,
            kind: 'capture',
            ref,
            memo: 'کسر هزینه پیام‌های ارسال‌شده',
            createdAt: iso(at + 3_600_000),
          });
          if (released > 0) {
            ledger.push(
              {
                id: faker.string.uuid(),
                transactionId: tx2,
                tenantId: t.id,
                account: 'held',
                amount: -released,
                kind: 'release',
                ref,
                memo: 'آزادسازی باقی‌مانده',
                createdAt: iso(at + 3_600_000),
              },
              {
                id: faker.string.uuid(),
                transactionId: tx2,
                tenantId: t.id,
                account: 'available',
                amount: released,
                kind: 'release',
                ref,
                memo: 'آزادسازی باقی‌مانده',
                createdAt: iso(at + 3_600_000),
              },
            );
            available += released;
          }
          holds.push({
            id: holdId,
            tenantId: t.id,
            ref,
            amount,
            captured,
            released,
            remaining: 0,
            status: 'closed',
            expiresAt: null,
            createdAt: iso(at),
            closedAt: iso(at + 3_600_000),
          });
        }
      }
    }
    wallets[t.id] = { available, held };
  }
  ledger.sort((a, b) => b.createdAt.localeCompare(a.createdAt));
  holds.sort((a, b) => b.createdAt.localeCompare(a.createdAt));

  // ------------------------------------------------ top-ups & adjustments
  const activeTenants = tenants.filter((t) => t.status === 'active');
  const topups: Topup[] = Array.from({ length: 28 }, (_, i) => {
    const status =
      i < 7
        ? ('pending' as const)
        : faker.helpers.weightedArrayElement([
            { weight: 5, value: 'approved' as const },
            { weight: 1, value: 'rejected' as const },
          ]);
    const method = faker.helpers.arrayElement(['bank_transfer', 'pos', 'cash', 'other'] as const);
    // Two pending top-ups are created by the super admin: approving them as
    // admin@tekma.dev demonstrates the four-eyes error.
    const createdBy = i < 2 ? superAdmin.id : faker.helpers.arrayElement([financeAdmin.id, admins[2]!.id]);
    const createdAt = i < 7 ? past(3) : past(90, 3);
    return {
      id: faker.string.uuid(),
      tenantId: faker.helpers.arrayElement(activeTenants).id,
      amount: faker.helpers.arrayElement([2_000_000, 5_000_000, 10_000_000, 30_000_000, 75_000_000, 150_000_000]),
      method,
      reference: method === 'bank_transfer' || method === 'pos' ? faker.string.numeric(12) : null,
      hasReceipt: method !== 'cash' && faker.datatype.boolean({ probability: 0.7 }),
      note: faker.helpers.maybe(() => 'واریز از حساب شرکت', { probability: 0.3 }) ?? null,
      status,
      createdBy,
      decidedBy: status === 'pending' ? null : superAdmin.id === createdBy ? financeAdmin.id : superAdmin.id,
      decidedAt: status === 'pending' ? null : past(2),
      decisionNote: status === 'rejected' ? 'رسید با مبلغ هم‌خوانی ندارد.' : null,
      ledgerTransactionId: status === 'approved' ? faker.string.uuid() : null,
      createdAt,
    };
  }).sort((a, b) => b.createdAt.localeCompare(a.createdAt));

  const adjustments: Adjustment[] = Array.from({ length: 14 }, (_, i) => {
    const status = i < 4 ? ('pending' as const) : faker.helpers.arrayElement(['approved', 'approved', 'rejected'] as const);
    const createdBy = i === 0 ? superAdmin.id : financeAdmin.id;
    return {
      id: faker.string.uuid(),
      tenantId: faker.helpers.arrayElement(activeTenants).id,
      amount: faker.helpers.arrayElement([-1_500_000, -400_000, 800_000, 2_500_000, 10_000_000]),
      reason: faker.helpers.arrayElement([
        'جبران پیام‌های تحویل‌نشده در قطعی اپراتور',
        'اصلاح کسر تکراری صورت‌حساب',
        'هدیه تمدید قرارداد سالانه',
        'برگشت هزینه کمپین لغوشده',
      ]),
      status,
      createdBy,
      decidedBy: status === 'pending' ? null : superAdmin.id,
      decidedAt: status === 'pending' ? null : past(5),
      decisionNote: status === 'rejected' ? 'مستندات کافی نیست.' : null,
      ledgerTransactionId: status === 'approved' ? faker.string.uuid() : null,
      createdAt: i < 4 ? past(2) : past(60, 2),
    };
  }).sort((a, b) => b.createdAt.localeCompare(a.createdAt));

  // ---------------------------------------------------------- templates
  const bodies = [
    { kind: 'otp' as const, title: 'کد ورود', body: 'کد ورود شما به {0}: {1}\nاین کد را در اختیار دیگران قرار ندهید.', params: 2 },
    { kind: 'otp' as const, title: 'تأیید پرداخت', body: 'کد تأیید پرداخت: {0}', params: 1 },
    { kind: 'text' as const, title: 'یادآوری نوبت', body: '{0} عزیز، نوبت شما {1} ساعت {2} است.', params: 3 },
    { kind: 'text' as const, title: 'ارسال سفارش', body: 'سفارش {0} ارسال شد. کد رهگیری: {1}', params: 2 },
    { kind: 'text' as const, title: null, body: 'به باشگاه مشتریان {0} خوش آمدید.\nلغو۱۱', params: 1 },
  ];
  const templates: Template[] = Array.from({ length: 34 }, (_, i) => {
    const b = faker.helpers.arrayElement(bodies);
    const status =
      i < 6
        ? ('pending' as const)
        : faker.helpers.weightedArrayElement([
            { weight: 5, value: 'approved' as const },
            { weight: 1, value: 'rejected' as const },
          ]);
    return {
      id: faker.string.uuid(),
      tenantId: faker.helpers.arrayElement(tenants).id,
      kind: b.kind,
      title: b.title,
      body: b.body,
      paramCount: b.params,
      status,
      rejectReason: status === 'rejected' ? 'متن الگو شامل لینک کوتاه‌شده است.' : null,
      reviewedBy: status === 'pending' ? null : admins[3]!.id,
      reviewedAt: status === 'pending' ? null : past(30),
      providerRefs:
        status === 'approved' && b.kind === 'otp' ? [{ providerAccountId: pishgamMain.id, externalId: faker.string.numeric(5), updatedAt: past(20) }] : [],
      createdAt: i < 6 ? past(2) : past(200, 2),
    };
  }).sort((a, b) => b.createdAt.localeCompare(a.createdAt));

  // -------------------------------------------------------------- audit
  const actions = [
    ['tenant.create', 'tenant'],
    ['tenant.update', 'tenant'],
    ['tenant.status', 'tenant'],
    ['tenant.kyc.decision', 'tenant'],
    ['api_key.create', 'api_key'],
    ['api_key.revoke', 'api_key'],
    ['line.assign', 'line'],
    ['provider_account.update', 'provider_account'],
    ['provider_account.secret', 'provider_account'],
    ['topup.create', 'topup'],
    ['topup.decision', 'topup'],
    ['settings.update', 'settings'],
    ['admin.login', 'admin'],
  ] as const;
  const auditLogs: AuditLog[] = Array.from({ length: 240 }, (): AuditLog => {
    const [action, entityType] = faker.helpers.arrayElement(actions);
    const actor = faker.helpers.arrayElement(admins.slice(0, 6));
    const system = faker.datatype.boolean({ probability: 0.08 });
    return {
      id: faker.string.uuid(),
      actorType: system ? 'system' : 'admin',
      actorId: system ? null : actor.id,
      actorName: system ? null : actor.name,
      action,
      entityType,
      entityId: entityType === 'settings' ? null : faker.string.uuid(),
      before: action.endsWith('update') ? { status: 'pending_kyc', dailyMessageLimit: null } : null,
      after: action.endsWith('update')
        ? { status: 'active', dailyMessageLimit: 200000 }
        : action === 'provider_account.secret'
          ? { secret: '[REDACTED]' }
          : null,
      ip: system ? null : faker.internet.ipv4(),
      requestId: faker.string.alphanumeric(16),
      createdAt: past(120),
    };
  }).sort((a, b) => b.createdAt.localeCompare(a.createdAt));

  const settings: Settings = {
    advertisingWindow: { start: 480, end: 1320 },
    defaultDailyMessageLimit: 100_000,
    defaultMaxTps: 30,
    blockLinksOnAdvertising: true,
    requireAdminTotp: false,
    alertMobiles: [admins[0]!.mobile!, opsAdmin.mobile!],
  };

  // Everything below is seeded after the core data, so it never shifts the
  // core values above. A second, active SMPP account shows live binds.
  const smppIrancell = pa({
    name: 'SMPP ایرانسل',
    kind: 'smpp',
    config: {
      kind: 'smpp',
      host: '10.20.30.40',
      port: 2775,
      systemId: 'tekma02',
      bindType: 'tx_rx',
      binds: 1,
      tps: 50,
      windowSize: 20,
      concatMode: 'sar',
    },
    circuit: 'closed',
  });
  providerAccounts.push(smppIrancell);
  const messaging = seedMessaging({ tenants, lines, providerAccounts, templates }, now);
  const support = seedSupport({ tenants, lines, admins }, now);
  const kyc = seedKyc({ tenants, admins }, now);

  return {
    admins,
    tenants,
    kycDocuments,
    apiKeys,
    lines,
    providerAccounts,
    balanceSnapshots,
    costVersions,
    wallets,
    ledger,
    holds,
    topups,
    receipts: [],
    adjustments,
    priceLists,
    priceVersions,
    taxRates,
    templates,
    auditLogs,
    settings,
    challenges: new Map(),
    idempotency: new Map(),
    messaging,
    support,
    kyc,
  };
}

export let db: MockDb = seed();

export function resetDb() {
  db = seed();
}

export const nowIso = () => new Date().toISOString().replace(/\.\d{3}Z$/, 'Z');
export const newId = () => crypto.randomUUID();
