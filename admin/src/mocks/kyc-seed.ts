/**
 * Mock state for kyc.yaml (portal KYC case files and online payments),
 * seeded from the core tenants. Called at the end of db.ts seed(), after
 * the other seeds, so it never shifts the values seeded before it. It
 * adjusts a few tenants to match their cases (KYC `checking`, level 1 with a
 * level-2 request).
 */
import { fakerFA as faker } from '@faker-js/faker';
import type { Tenant } from '@/api/core/model';
import type {
  KycCase,
  KycCheck,
  KycCheckKind,
  KycCompany,
  KycConsent,
  KycDocument,
  KycDocumentType,
  KycHistoryEntry,
  KycPerson,
  KycReasonCode,
  KycRiskFlag,
  OnlinePayment,
} from '@/api/kyc/model';
import type { MockAdmin } from './db';

export interface MockKyc {
  /** Case files by tenant id (tenants without one get an empty case). */
  cases: Record<string, KycCase>;
  payments: OnlinePayment[];
}

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;
const iso = (t: number) => new Date(t).toISOString().replace(/\.\d{3}Z$/, 'Z');

/** Valid national codes of the fake inquiry provider (docs/handoff/portal-progress-kyc.md). */
const NATIONAL_CODES = ['0012345679', '0023456787', '0034567895', '0045678901', '1234567891', '0087654326', '0065432101', '0098765434'];
const COMPANY_IDS = ['10100000141', '10100000160', '10100000249', '10100000137'];

export const CHECK_COST: Record<KycCheckKind, number> = {
  civil_registry: 45_000,
  shahkar: 12_000,
  legal_entity: 50_000,
  signatory: 50_000,
  postal: 0,
  iban: 20_000,
  liveness: 200_000,
};

const PROVIDER: Record<KycCheckKind, string> = {
  civil_registry: 'jibit',
  shahkar: 'jibit',
  legal_entity: 'jibit',
  signatory: 'jibit',
  postal: 'zibal',
  iban: 'jibit',
  liveness: 'jibit',
};

interface Scenario {
  tenant: Tenant;
  /** Case state to build. */
  kind:
    | 'shahkar_mismatch'
    | 'provider_down'
    | 'level2_liveness_failed'
    | 'company_not_signatory'
    | 'company_first_approval'
    | 'shared_code'
    | 'checking'
    | 'deceased'
    | 'company_dissolved'
    | 'verified_full';
}

function person(subjectId: string, t: Tenant, i: number, at: number, over: Partial<KycPerson> = {}): KycPerson {
  return {
    subjectId,
    role: t.type === 'company' ? 'representative' : 'holder',
    status: 'verified',
    reason: null,
    nationalCode: NATIONAL_CODES[i % NATIONAL_CODES.length]!,
    birthDate: `13${faker.number.int({ min: 55, max: 80 })}/${String(faker.number.int({ min: 1, max: 12 })).padStart(2, '0')}/${String(faker.number.int({ min: 1, max: 12 })).padStart(2, '0')}`,
    fullName: t.type === 'company' ? (t.contactName ?? faker.person.fullName()) : t.name,
    mobile: t.contactMobile,
    address: {
      postalCode: faker.string.numeric({ length: 10, exclude: ['0'] }),
      province: faker.helpers.arrayElement(['تهران', 'اصفهان', 'خراسان رضوی', 'فارس']),
      city: faker.helpers.arrayElement(['تهران', 'اصفهان', 'مشهد', 'شیراز']),
      line: `${faker.location.street()}، پلاک ${faker.number.int({ min: 1, max: 120 })}`,
    },
    createdAt: iso(at),
    verifiedAt: iso(at + 40_000),
    ...over,
  };
}

function check(subjectId: string | null, kind: KycCheckKind, at: number, over: Partial<KycCheck> = {}): KycCheck {
  return {
    id: faker.string.uuid(),
    subjectId,
    kind,
    provider: PROVIDER[kind],
    outcome: 'pass',
    reason: null,
    errorCode: null,
    cost: CHECK_COST[kind],
    cached: false,
    createdAt: iso(at),
    ...over,
  };
}

function doc(type: KycDocumentType, at: number, over: Partial<KycDocument> = {}): KycDocument {
  const pdf = type === 'official_gazette' || type === 'letterhead_introduction' || type === 'company_registration' || type === 'commitment_letter';
  return {
    id: faker.string.uuid(),
    type,
    fileName: pdf ? `${type}.pdf` : `${type}.jpg`,
    contentType: pdf ? 'application/pdf' : 'image/jpeg',
    size: faker.number.int({ min: 120_000, max: 2_400_000 }),
    status: 'pending',
    reason: null,
    createdAt: iso(at),
    ...over,
  };
}

function consent(kind: KycConsent['kind'], at: number): KycConsent {
  return {
    id: faker.string.uuid(),
    kind,
    version: kind === 'commitment' ? '1405-01' : '1405-02',
    ip: faker.internet.ipv4(),
    userAgent: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/131.0',
    createdAt: iso(at),
  };
}

function history(
  action: string,
  actorType: KycHistoryEntry['actorType'],
  actorName: string | null,
  at: number,
  after: Record<string, unknown> | null = null,
): KycHistoryEntry {
  return { action, actorType, actorName, after, createdAt: iso(at) };
}

function build(s: Scenario, i: number, now: number, admins: MockAdmin[]): KycCase {
  const t = s.tenant;
  const start = now - faker.number.int({ min: 3 * DAY, max: 20 * DAY });
  const subject = faker.string.uuid();
  const companySubject = faker.string.uuid();
  const compliance = admins.find((a) => a.roles.includes('compliance'))!;
  const c: KycCase = {
    summary: {
      tenantId: t.id,
      tenantName: t.name,
      accountType: t.type,
      tenantStatus: t.status,
      kycStatus: t.kycStatus,
      kycLevel: t.kycLevel ?? 0,
      reviewRequested: false,
      reviewLevel: null,
      waitingSince: t.updatedAt,
      reason: null,
      firstApprovalBy: null,
      riskFlags: [],
    },
    contactMobile: t.contactMobile,
    legalName: t.type === 'company' ? t.name : null,
    person: person(subject, t, i, start),
    company: null,
    commitmentVersion: null,
    commitmentSignedAt: null,
    livenessPassedAt: null,
    checks: [check(null, 'postal', start - 5 * MINUTE), check(subject, 'civil_registry', start + 10_000), check(subject, 'shahkar', start + 20_000)],
    documents: [],
    liveness: [],
    consents: [consent('inquiry', start)],
    reviews: [],
    history: [
      history('kyc.person_submit', 'customer', t.contactName ?? t.name, start, { nationalCode: '00******79' }),
      history('kyc.person_result', 'system', null, start + 40_000, { status: 'verified', level: 1 }),
    ],
  };
  const waiting = (ms: number) => iso(now - ms);
  const setFlags = (...f: KycRiskFlag[]) => (c.summary.riskFlags = f);
  const fail = (reason: KycReasonCode) => (c.summary.reason = reason);

  switch (s.kind) {
    case 'shahkar_mismatch': {
      c.person = { ...c.person!, status: 'pending', reason: 'shahkar_mismatch', verifiedAt: null };
      c.checks = [
        check(subject, 'shahkar', start + 2 * DAY, { outcome: 'fail', reason: 'shahkar_mismatch', cached: false }),
        check(subject, 'civil_registry', start + 2 * DAY - 10_000, { cached: true, cost: 0 }),
        check(subject, 'shahkar', start + 20_000, { outcome: 'fail', reason: 'shahkar_mismatch' }),
        check(subject, 'civil_registry', start + 10_000),
        check(null, 'postal', start - 5 * MINUTE),
      ];
      c.documents = [doc('national_card', start + 2 * DAY + HOUR), doc('selfie', start + 2 * DAY + HOUR + 60_000)];
      c.summary = { ...c.summary, kycStatus: 'pending', kycLevel: 0, reviewRequested: true, reviewLevel: 1, waitingSince: waiting(30 * HOUR) };
      fail('shahkar_mismatch');
      setFlags('repeated_shahkar_failures');
      c.history = [
        history('kyc.review_submit', 'customer', t.contactName ?? t.name, now - 30 * HOUR, { level: 1 }),
        history('kyc.document_upload', 'customer', t.contactName ?? t.name, start + 2 * DAY + HOUR, { type: 'national_card' }),
        history('kyc.person_result', 'system', null, start + 2 * DAY, { status: 'pending', reason: 'shahkar_mismatch' }),
        history('kyc.person_submit', 'customer', t.contactName ?? t.name, start, { nationalCode: '00******79' }),
      ];
      break;
    }
    case 'provider_down': {
      c.person = { ...c.person!, status: 'pending', reason: 'provider_unavailable', fullName: null, address: null, verifiedAt: null };
      c.checks = [1, 2, 3, 4, 5, 6].map((k) =>
        check(subject, 'civil_registry', start + k * 4 * MINUTE, { outcome: 'error', reason: 'provider_unavailable', errorCode: 'timeout', cost: 0 }),
      );
      c.summary = { ...c.summary, kycStatus: 'pending', kycLevel: 0, waitingSince: waiting(3 * HOUR) };
      fail('provider_unavailable');
      c.history = [
        history('kyc.person_result', 'system', null, start + 25 * MINUTE, { status: 'pending', reason: 'provider_unavailable' }),
        history('kyc.person_submit', 'customer', t.name, start, { nationalCode: '00******95' }),
      ];
      break;
    }
    case 'level2_liveness_failed': {
      const session = faker.string.uuid();
      c.liveness = [
        {
          id: session,
          status: 'failed',
          reason: 'liveness_failed',
          contentType: 'image/png',
          size: 248_000,
          createdAt: iso(now - 2 * DAY),
          completedAt: iso(now - 2 * DAY + 90_000),
        },
      ];
      c.checks.unshift(check(subject, 'liveness', now - 2 * DAY + 90_000, { outcome: 'fail', reason: 'liveness_failed' }));
      c.commitmentVersion = '1405-01';
      c.commitmentSignedAt = iso(now - 2 * DAY - HOUR);
      c.consents.push(consent('commitment', now - 2 * DAY - HOUR));
      c.documents = [doc('national_card', now - DAY - 3 * HOUR), doc('selfie', now - DAY - 3 * HOUR + 40_000)];
      c.summary = { ...c.summary, kycStatus: 'verified', kycLevel: 1, reviewRequested: true, reviewLevel: 2, waitingSince: waiting(DAY + 3 * HOUR) };
      fail('liveness_failed');
      setFlags('liveness_failed');
      c.history.unshift(
        history('kyc.review_submit', 'customer', t.name, now - DAY - 3 * HOUR, { level: 2 }),
        history('kyc.liveness_result', 'system', null, now - 2 * DAY + 90_000, { status: 'failed' }),
        history('kyc.commitment_sign', 'customer', t.name, now - 2 * DAY - HOUR, { version: '1405-01' }),
      );
      break;
    }
    case 'company_not_signatory':
    case 'company_first_approval': {
      const first = s.kind === 'company_first_approval';
      c.company = companyOf(companySubject, t, first ? COMPANY_IDS[0]! : COMPANY_IDS[3]!, start + DAY, { signatoryMatch: first });
      c.checks.unshift(
        check(companySubject, 'signatory', start + DAY + 30_000, { outcome: first ? 'pass' : 'review', reason: first ? null : 'not_signatory' }),
        check(companySubject, 'legal_entity', start + DAY + 20_000),
      );
      c.consents.push(consent('company_inquiry', start + DAY), consent('commitment', start + DAY + HOUR));
      c.commitmentVersion = '1405-01';
      c.commitmentSignedAt = iso(start + DAY + HOUR);
      c.documents = first
        ? [doc('commitment_letter', start + DAY + 2 * HOUR, { status: 'accepted' })]
        : [doc('official_gazette', now - 9 * HOUR), doc('letterhead_introduction', now - 9 * HOUR + 60_000), doc('national_card', now - 9 * HOUR + 120_000)];
      c.summary = {
        ...c.summary,
        kycStatus: 'verified',
        kycLevel: 1,
        reviewRequested: true,
        reviewLevel: 2,
        waitingSince: waiting(first ? 20 * HOUR : 9 * HOUR),
      };
      if (!first) fail('not_signatory');
      if (first) {
        c.summary.firstApprovalBy = compliance.id;
        c.reviews = [
          {
            id: faker.string.uuid(),
            adminId: compliance.id,
            adminName: compliance.name,
            decision: 'first_approval',
            level: 2,
            reason: null,
            note: 'مدارک شرکت کامل است؛ تأیید دوم لازم است.',
            createdAt: iso(now - 5 * HOUR),
          },
        ];
        c.history.unshift(history('kyc.first_approval', 'admin', compliance.name, now - 5 * HOUR, { level: 2 }));
      }
      c.history.unshift(
        history('kyc.review_submit', 'customer', t.contactName ?? t.name, now - (first ? 20 : 9) * HOUR, { level: 2 }),
        history('kyc.company_result', 'system', null, start + DAY + 30_000, { status: first ? 'verified' : 'pending', signatoryMatch: first }),
        history('kyc.company_submit', 'customer', t.contactName ?? t.name, start + DAY, { nationalId: '101*****41' }),
      );
      break;
    }
    case 'shared_code': {
      c.person = { ...c.person!, status: 'pending', reason: 'other', verifiedAt: null, nationalCode: NATIONAL_CODES[0]! };
      c.summary = { ...c.summary, kycStatus: 'pending', kycLevel: 0, waitingSince: waiting(70 * MINUTE) };
      fail('other');
      setFlags('shared_national_code', 'ip_burst');
      c.history = [
        history('kyc.person_result', 'system', null, now - 70 * MINUTE, { status: 'pending', reason: 'other' }),
        history('kyc.person_submit', 'customer', t.name, now - 72 * MINUTE, { nationalCode: '00******79' }),
      ];
      break;
    }
    case 'checking': {
      c.person = { ...c.person!, status: 'checking', fullName: null, address: null, verifiedAt: null };
      c.checks = [check(subject, 'civil_registry', now - 2 * MINUTE, { outcome: 'error', reason: 'provider_unavailable', errorCode: 'timeout', cost: 0 })];
      c.summary = { ...c.summary, kycStatus: 'checking', kycLevel: 0, waitingSince: waiting(4 * MINUTE) };
      c.history = [history('kyc.person_submit', 'customer', t.name, now - 4 * MINUTE, { nationalCode: '00******87' })];
      break;
    }
    case 'deceased': {
      c.person = { ...c.person!, status: 'rejected', reason: 'deceased', verifiedAt: null, address: null };
      c.checks = [check(subject, 'civil_registry', start + 10_000, { outcome: 'fail', reason: 'deceased' })];
      c.summary = { ...c.summary, kycStatus: 'rejected', kycLevel: 0 };
      fail('deceased');
      c.history = [
        history('kyc.person_result', 'system', null, start + 10_000, { status: 'rejected', reason: 'deceased' }),
        history('kyc.person_submit', 'customer', t.name, start, { nationalCode: '12******91' }),
      ];
      break;
    }
    case 'company_dissolved': {
      c.company = companyOf(companySubject, t, COMPANY_IDS[1]!, start + DAY, {
        status: 'rejected',
        reason: 'company_inactive',
        companyStatus: 'dissolved',
        verifiedAt: null,
      });
      c.checks.unshift(check(companySubject, 'legal_entity', start + DAY + 20_000, { outcome: 'fail', reason: 'company_inactive' }));
      c.consents.push(consent('company_inquiry', start + DAY));
      c.summary = { ...c.summary, kycStatus: t.kycStatus === 'verified' ? 'verified' : 'rejected', kycLevel: t.kycStatus === 'verified' ? 1 : 0 };
      fail('company_inactive');
      setFlags('company_inactive');
      c.history.unshift(history('kyc.company_result', 'system', null, start + DAY + 20_000, { status: 'rejected', reason: 'company_inactive' }));
      break;
    }
    case 'verified_full': {
      const session = faker.string.uuid();
      c.liveness = [
        {
          id: session,
          status: 'passed',
          reason: null,
          contentType: 'image/png',
          size: 251_000,
          createdAt: iso(start + DAY),
          completedAt: iso(start + DAY + 80_000),
        },
      ];
      c.livenessPassedAt = iso(start + DAY + 80_000);
      c.checks.unshift(check(subject, 'liveness', start + DAY + 80_000));
      c.commitmentVersion = '1405-01';
      c.commitmentSignedAt = iso(start + DAY + 2 * HOUR);
      c.consents.push(consent('commitment', start + DAY + 2 * HOUR));
      if (t.type === 'company') {
        c.company = companyOf(companySubject, t, COMPANY_IDS[0]!, start + 2 * HOUR, {});
        c.checks.unshift(check(companySubject, 'legal_entity', start + 2 * HOUR + 20_000), check(companySubject, 'signatory', start + 2 * HOUR + 30_000));
      }
      c.summary = { ...c.summary, kycStatus: 'verified', kycLevel: 2 };
      c.reviews = [
        {
          id: faker.string.uuid(),
          adminId: compliance.id,
          adminName: compliance.name,
          decision: 'approve',
          level: 2,
          reason: null,
          note: null,
          createdAt: iso(start + DAY + 3 * HOUR),
        },
      ];
      c.history.unshift(
        history('kyc.approve', 'admin', compliance.name, start + DAY + 3 * HOUR, { level: 2 }),
        history('kyc.liveness_result', 'system', null, start + DAY + 80_000, { status: 'passed' }),
      );
      break;
    }
  }
  c.checks.sort((a, b) => b.createdAt.localeCompare(a.createdAt));
  c.history.sort((a, b) => b.createdAt.localeCompare(a.createdAt));
  return c;
}

function companyOf(subjectId: string, t: Tenant, nationalId: string, at: number, over: Partial<KycCompany>): KycCompany {
  return {
    subjectId,
    status: 'verified',
    reason: null,
    nationalId,
    name: t.name,
    registrationNumber: faker.string.numeric(6),
    companyStatus: 'active',
    economicCode: faker.string.numeric(12),
    address: `${faker.location.city()}، ${faker.location.street()}، پلاک ${faker.number.int({ min: 1, max: 90 })}`,
    postalCode: faker.string.numeric({ length: 10, exclude: ['0'] }),
    signatoryMatch: true,
    createdAt: iso(at),
    verifiedAt: iso(at + 30_000),
    ...over,
  };
}

/** Mirrors a case's summary onto the core tenant (status, level). */
function syncTenant(t: Tenant, c: KycCase) {
  t.kycStatus = c.summary.kycStatus;
  t.kycLevel = c.summary.kycLevel;
  if (t.kycStatus !== 'verified' && t.status === 'active') t.status = 'pending_kyc';
  c.summary.tenantStatus = t.status;
}

export function seedKyc({ tenants, admins }: { tenants: Tenant[]; admins: MockAdmin[] }, now: number): MockKyc {
  const take = (pred: (t: Tenant) => boolean, used: Set<string>) => {
    const t = tenants.find((x) => !used.has(x.id) && pred(x));
    if (t) used.add(t.id);
    return t;
  };
  const used = new Set<string>();
  const ind = (s: Tenant['kycStatus']) => (t: Tenant) => t.type === 'individual' && t.kycStatus === s;
  const co = (s: Tenant['kycStatus']) => (t: Tenant) => t.type === 'company' && t.kycStatus === s;
  const plan: [Scenario['kind'], Tenant | undefined][] = [
    ['shahkar_mismatch', take(ind('pending'), used) ?? take((t) => t.kycStatus === 'pending', used)],
    ['provider_down', take(ind('pending'), used) ?? take((t) => t.kycStatus === 'pending', used)],
    ['shared_code', take((t) => t.kycStatus === 'pending', used)],
    ['level2_liveness_failed', take(ind('verified'), used)],
    ['company_not_signatory', take(co('verified'), used)],
    ['company_first_approval', take(co('verified'), used)],
    ['checking', take((t) => t.kycStatus === 'not_submitted', used)],
    ['deceased', take(ind('rejected'), used) ?? take((t) => t.kycStatus === 'rejected', used)],
    ['company_dissolved', take(co('rejected'), used) ?? take(co('pending'), used)],
    ['verified_full', take(co('verified'), used)],
    ['verified_full', take(ind('verified'), used)],
  ];
  const cases: Record<string, KycCase> = {};
  plan.forEach(([kind, tenant], i) => {
    if (!tenant) return;
    const c = build({ tenant, kind }, i, now, admins);
    syncTenant(tenant, c);
    cases[tenant.id] = c;
  });

  // ------------------------------------------------------- online payments
  const payers = tenants.filter((t) => t.kycStatus === 'verified');
  const payments: OnlinePayment[] = Array.from({ length: 36 }, (_, i) => {
    const status: OnlinePayment['status'] =
      i < 2
        ? 'pending'
        : faker.helpers.weightedArrayElement([
            { weight: 8, value: 'paid' as const },
            { weight: 2, value: 'failed' as const },
            { weight: 2, value: 'canceled' as const },
            { weight: 1, value: 'expired' as const },
          ]);
    const createdAt = i < 2 ? now - faker.number.int({ min: MINUTE, max: 20 * MINUTE }) : now - faker.number.int({ min: HOUR, max: 60 * DAY });
    const paid = status === 'paid';
    return {
      id: faker.string.uuid(),
      tenantId: payers[i % payers.length]!.id,
      amount: faker.helpers.arrayElement([1_000_000, 2_000_000, 5_000_000, 10_000_000, 25_000_000, 50_000_000]),
      gateway: faker.helpers.arrayElement(['zibal', 'zibal', 'vandar']),
      status,
      refNumber: paid ? faker.string.numeric(12) : null,
      cardMasked:
        paid || status === 'failed' ? `${faker.helpers.arrayElement(['603799', '610433', '627412', '589210'])}******${faker.string.numeric(4)}` : null,
      failureCode: status === 'failed' ? faker.helpers.arrayElement(['insufficient_funds', 'card_expired', 'verify_failed']) : null,
      invoiceId: paid ? faker.string.uuid() : null,
      createdAt: iso(createdAt),
      paidAt: paid ? iso(createdAt + faker.number.int({ min: 30_000, max: 4 * MINUTE })) : null,
    };
  }).sort((a, b) => b.createdAt.localeCompare(a.createdAt));

  return { cases, payments };
}
