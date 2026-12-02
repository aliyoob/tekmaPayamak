/**
 * KYC state of the mock accounts: the level-1 person check, the company
 * check, liveness sessions, the commitment letter and review requests, with
 * the step path computed like internal/kyc/state.go. Checks resolve after a
 * few seconds (no background worker: a timer, and lazily on every read).
 *
 * Fake rules (same as KYC_PROVIDER=fake on the server, docs/handoff/portal-progress-kyc.md):
 * birth day 13 → pending (shahkar_mismatch), 14 → rejected (deceased),
 * 17 → rejected (identity_mismatch), 18 → rejected (invalid_national_code),
 * postal code starting with 0 → rejected (postal_invalid), any other → verified.
 * Company id ending 0/9 → company_inactive, 8 → company_not_found, 7 → not a
 * signatory (documents + review), others → verified. Liveness with birth day
 * 19 fails; any other upload passes.
 */
import type { Address, KycCompanyStatus, KycDocument, KycReasonCode, KycState, KycStep, KycStepStatus, LivenessSession } from '@/api/generated/model';
import { maskNationalCode } from '@/features/kyc/national-code';
import { db, newId, nowIso, scoped, strip, type MockAccount } from './db';
import { notifyMembers, ownerOf, recordActivity } from './seed-team';

export const KYC_CHECK_DELAY_MS = process.env.NODE_ENV === 'test' ? 0 : 4_000;
export const KYC_ATTEMPTS_PER_DAY = 3;
export const LIVENESS_TTL_MS = 5 * 60_000;

export const COMMITMENT_VERSION = '1405-09-v1';
export const COMMITMENT_TEXT = `تعهدنامه استفاده از خدمات تکما پیامک

اینجانب، دارنده این حساب کاربری (یا نماینده قانونی شرکتی که حساب به نام آن است)، متعهد می‌شوم:

۱. فقط به گیرندگانی پیام بفرستم که پیش‌تر رضایت خود را برای دریافت آن اعلام کرده‌اند و مصوبه ۳-۲۷۰ کمیسیون تنظیم مقررات ارتباطات و دیگر مقررات ارسال پیامک را رعایت کنم.
۲. محتوای پیام‌ها خلاف قوانین جمهوری اسلامی ایران، شئون اخلاقی و حقوق اشخاص نباشد و از ارسال پیام فریبنده، کلاهبرداری و فیشینگ، تبلیغ کالا و خدمات غیرمجاز و هرزنامه خودداری کنم.
۳. در پیام‌های تبلیغاتی امکان انصراف («لغو۱۱») را فراهم کنم، درخواست‌های انصراف را بی‌درنگ اجرا کنم و پیام تبلیغاتی را فقط در بازه زمانی مجاز بفرستم.
۴. اطلاعات و مدارک هویتی که ارائه کرده‌ام درست و متعلق به خودم (یا شرکتی که نماینده آن هستم) است و هر تغییر در آن‌ها را بی‌درنگ اطلاع دهم.
۵. نگهداری از رمز عبور، کلیدهای API و دسترسی همکارانم بر عهده من است و مسئولیت همه پیام‌هایی که از این حساب فرستاده می‌شود با من است.
۶. می‌پذیرم که در صورت تخلف یا شکایت، تکما پیامک ارسال را متوقف یا حساب را مسدود کند و طبق قانون مشخصات مرا به مراجع ذی‌صلاح، از جمله پلیس فتا، اعلام کند.

این تعهدنامه با وارد کردن کد یک‌بارمصرفی که به شماره موبایل صاحب حساب فرستاده می‌شود امضا می‌شود و در حکم امضای الکترونیکی من است.`;

// ------------------------------------------------------------- fake data

const FIRST = ['علی', 'محمد', 'زهرا', 'فاطمه', 'حسین', 'مریم', 'رضا', 'سارا', 'مهدی', 'نرگس', 'امیر', 'الهام'];
const LAST = ['احمدی', 'محمدی', 'حسینی', 'رضایی', 'کریمی', 'موسوی', 'جعفری', 'کاظمی', 'صادقی', 'رحیمی', 'قاسمی', 'نوری'];
const PLACES: [string, string][] = [
  ['تهران', 'تهران'],
  ['اصفهان', 'اصفهان'],
  ['خراسان رضوی', 'مشهد'],
  ['فارس', 'شیراز'],
  ['آذربایجان شرقی', 'تبریز'],
  ['البرز', 'کرج'],
  ['گیلان', 'رشت'],
  ['خوزستان', 'اهواز'],
];
const STREETS = ['خیابان ولیعصر', 'خیابان آزادی', 'بلوار کشاورز', 'خیابان انقلاب', 'بلوار فردوسی', 'خیابان امام خمینی'];
const ALLEYS = ['کوچه بهار', 'کوچه یاس', 'کوچه نسترن', 'کوچه لاله', 'کوچه شقایق'];
const COMPANIES = ['نوآوران پیام پارس', 'داده‌پردازان آریا', 'ارتباط گستر سپهر', 'فناوران هوشمند البرز', 'پیام‌رسان نوین کاسپین'];
const COMPANY_KINDS = ['سهامی خاص', 'با مسئولیت محدود', 'سهامی عام'];

const fa = (n: number | string) => String(n).replace(/\d/g, (d) => '۰۱۲۳۴۵۶۷۸۹'[Number(d)]!);

/** Deterministic choice among n options by a string key. */
function pick(key: string, salt: string, n: number): number {
  let h = 2166136261;
  for (const ch of `${salt}|${key}`) h = Math.imul(h ^ ch.charCodeAt(0), 16777619) >>> 0;
  return h % n;
}

export const personNameFor = (nationalCode: string) => `${FIRST[pick(nationalCode, 'first', FIRST.length)]} ${LAST[pick(nationalCode, 'last', LAST.length)]}`;

export function addressFor(postalCode: string): Address {
  const [province, city] = PLACES[pick(postalCode, 'place', PLACES.length)]!;
  const line = `${STREETS[pick(postalCode, 'street', STREETS.length)]}، ${ALLEYS[pick(postalCode, 'alley', ALLEYS.length)]}، پلاک ${fa(1 + pick(postalCode, 'no', 120))}، واحد ${fa(1 + pick(postalCode, 'unit', 12))}`;
  return { postalCode, province, city, line };
}

function companyNameFor(nationalId: string) {
  return `شرکت ${COMPANIES[pick(nationalId, 'name', COMPANIES.length)]} (${COMPANY_KINDS[pick(nationalId, 'kind', COMPANY_KINDS.length)]})`;
}

/** Persian digits phrase of a liveness session: «۴۷۱۹۲۶» (six digits, like the server's fake). */
export function livenessPhrase(): string {
  return Array.from({ length: 6 }, () => fa(Math.floor(Math.random() * 10))).join('');
}

// ------------------------------------------------------------------ state

type SubjectStatus = 'checking' | 'verified' | 'pending' | 'rejected';

export interface MockKycPerson {
  nationalCode: string;
  birthDate: string;
  postalCode: string;
  fullName: string | null;
  status: SubjectStatus;
  reason: KycReasonCode | null;
  /** When a `checking` subject resolves, and to what. */
  resolveAt: number;
  outcome: { status: Exclude<SubjectStatus, 'checking'>; reason: KycReasonCode | null };
}

export interface MockKycCompany {
  nationalId: string;
  economicCode: string | null;
  name: string | null;
  registrationNumber: string | null;
  companyStatus: KycCompanyStatus | null;
  signatoryMatch: boolean | null;
  status: SubjectStatus;
  reason: KycReasonCode | null;
  resolveAt: number;
  outcome: { status: Exclude<SubjectStatus, 'checking'>; reason: KycReasonCode | null; companyStatus: KycCompanyStatus; signatoryMatch: boolean | null };
}

export interface MockKyc {
  person: MockKycPerson | null;
  company: MockKycCompany | null;
  address: Address | null;
  /** Times of today's automatic level-1 attempts. */
  attempts: number[];
  liveness: Map<string, LivenessSession>;
  livenessFailed: boolean;
  commitmentSignedAt: string | null;
  review: { level: 1 | 2 } | null;
  timer?: ReturnType<typeof setTimeout>;
}

const states = new WeakMap<MockAccount, MockKyc>();

const SAMPLE_PERSON = { nationalCode: '0012345679', birthDate: '1368/04/12', postalCode: '8173645111' };

/** The KYC state of an account, seeded from its fields on first use (seed accounts have no history). */
export function kycOf(account: MockAccount): MockKyc {
  let s = states.get(account);
  if (s) return s;
  const verified1 = account.kycLevel >= 1;
  const company = account.type === 'company';
  const inReview2 = verified1 && account.kycStatus === 'pending';
  const owner = ownerOf(account);
  s = {
    person: verified1
      ? {
          ...SAMPLE_PERSON,
          fullName: company ? (owner?.name ?? 'سارا محمدی') : account.name,
          status: 'verified',
          reason: null,
          resolveAt: 0,
          outcome: { status: 'verified', reason: null },
        }
      : null,
    company:
      company && (account.kycLevel >= 2 || inReview2)
        ? {
            nationalId: '10100000141',
            economicCode: '411998877665',
            name: account.legalName ?? account.name,
            registrationNumber: '48211',
            companyStatus: 'active',
            signatoryMatch: !inReview2,
            status: 'verified',
            reason: null,
            resolveAt: 0,
            outcome: { status: 'verified', reason: null, companyStatus: 'active', signatoryMatch: !inReview2 },
          }
        : null,
    address: verified1 ? addressFor(SAMPLE_PERSON.postalCode) : null,
    attempts: [],
    liveness: new Map(),
    livenessFailed: false,
    commitmentSignedAt: account.commitmentSigned || account.kycLevel >= 2 ? account.createdAt : null,
    review: inReview2 ? { level: 2 } : null,
  };
  if (s.address) s.address = { ...s.address, province: 'اصفهان', city: 'اصفهان', line: 'خیابان چهارباغ بالا، پلاک ۴۲' };
  states.set(account, s);
  // The seeded level-2 case in review also sent its introduction letter.
  if (inReview2 && !scoped(db.kycDocuments, account.id).some((d) => d.type === 'letterhead_introduction')) {
    db.kycDocuments.push({
      id: newId(),
      accountId: account.id,
      type: 'letterhead_introduction',
      fileName: 'moarefi-nameh.pdf',
      contentType: 'application/pdf',
      size: 188_420,
      status: 'pending',
      createdAt: nowIso(),
    });
  }
  return s;
}

// ------------------------------------------------------------- the path

const DAY_MS = 86_400_000;

export function attemptsLeft(k: MockKyc, now = Date.now()): number {
  k.attempts = k.attempts.filter((t) => now - t < DAY_MS);
  return Math.max(0, KYC_ATTEMPTS_PER_DAY - k.attempts.length);
}

/** Document types a manual case needs at a level (internal/kyc/state.go requiredDocs). */
export function requiredDocs(account: MockAccount, k: MockKyc, level: 1 | 2): string[] {
  const out: string[] = [];
  if (level === 1 || !account.livenessPassed) out.push('national_card', 'selfie');
  if (level === 2 && account.type === 'company' && k.company?.signatoryMatch !== true) out.push('official_gazette', 'letterhead_introduction');
  return out;
}

function docState(docs: KycDocument[], types: string[]): { done: boolean; failed: KycReasonCode | null } {
  let done = true;
  let failed: KycReasonCode | null = null;
  for (const t of types) {
    const ofType = docs.filter((d) => d.type === t);
    const ok = ofType.some((d) => d.status !== 'rejected');
    if (!ok) {
      done = false;
      const rej = ofType.find((d) => d.status === 'rejected');
      if (rej && !failed) failed = rej.reason ?? 'document_unreadable';
    }
  }
  return { done, failed };
}

function manualLevel2(account: MockAccount, k: MockKyc): boolean {
  if (k.review?.level === 2) return true;
  if (k.livenessFailed && !account.livenessPassed) return true;
  if (account.type === 'company' && k.company?.status === 'verified' && k.company.signatoryMatch !== true) return true;
  if (account.type === 'company' && k.company?.status === 'pending') return true;
  return false;
}

interface Cand extends KycStep {
  open: boolean;
  ready: boolean;
}

/** The ordered steps (level 1, then 2) with at most one `current`, like computeSteps on the server. */
export function computeSteps(account: MockAccount, k: MockKyc): KycStep[] {
  const cs: Cand[] = [];
  const add = (key: KycStep['key'], level: number, status: KycStepStatus, reason: KycReasonCode | null, open: boolean, ready: boolean) =>
    cs.push({ key, level, status, ...(reason ? { reason } : {}), open, ready });
  const docs = scoped(db.kycDocuments, account.id).map((d) => strip(d));
  const person = k.person?.status;
  add('mobile', 0, 'done', null, false, false);

  // level 1
  const manual1 = account.kycLevel < 1 && (person === 'pending' || k.review?.level === 1);
  if (account.kycLevel >= 1) add('identity', 1, 'done', null, false, false);
  else if (person === 'checking') add('identity', 1, 'waiting', null, false, false);
  else if (person === 'rejected') add('identity', 1, 'failed', k.person!.reason, true, true);
  else if (person === 'pending' && k.person!.reason) add('identity', 1, 'failed', k.person!.reason, false, false);
  else if (person === 'pending') add('identity', 1, 'waiting', null, false, false);
  else add('identity', 1, 'todo', null, true, true);
  if (manual1) {
    const d = docState(docs, requiredDocs(account, k, 1));
    if (d.done) add('documents', 1, 'done', null, false, false);
    else if (d.failed) add('documents', 1, 'failed', d.failed, true, true);
    else add('documents', 1, 'todo', null, true, true);
    if (k.review) add('review', 1, 'waiting', null, false, false);
    else add('review', 1, 'todo', null, true, d.done);
  }

  // level 2
  const l1 = account.kycLevel >= 1;
  if (account.kycLevel >= 2) {
    if (account.type === 'company') add('company', 2, 'done', null, false, false);
    add('liveness', 2, 'done', null, false, false);
    add('commitment', 2, 'done', null, false, false);
    return finish(cs);
  }
  let companyOK = true;
  if (account.type === 'company') {
    const c = k.company?.status;
    if (c === 'verified') add('company', 2, 'done', null, false, false);
    else if (c === 'checking') {
      companyOK = false;
      add('company', 2, 'waiting', null, false, false);
    } else if (c === 'pending') add('company', 2, 'waiting', null, false, false);
    else if (c === 'rejected') {
      companyOK = false;
      add('company', 2, 'failed', k.company!.reason, true, l1);
    } else {
      companyOK = false;
      add('company', 2, 'todo', null, true, l1);
    }
  }
  const manual = manualLevel2(account, k);
  let docsDone = false;
  if (manual) {
    const types = requiredDocs(account, k, 2);
    const d = docState(docs, types);
    docsDone = d.done;
    if (d.done && types.length > 0) add('documents', 2, 'done', null, false, false);
    else if (d.done) {
      // nothing to upload
    } else if (d.failed) add('documents', 2, 'failed', d.failed, true, l1);
    else add('documents', 2, 'todo', null, true, l1);
  }
  if (account.livenessPassed) add('liveness', 2, 'done', null, false, false);
  else if (manual) {
    if (k.livenessFailed) add('liveness', 2, 'failed', 'liveness_failed', false, false);
  } else add('liveness', 2, 'todo', null, true, l1);
  if (k.commitmentSignedAt) add('commitment', 2, 'done', null, false, false);
  else add('commitment', 2, 'todo', null, true, l1);
  if (manual) {
    if (k.review?.level === 2) add('review', 2, 'waiting', null, false, false);
    else add('review', 2, 'todo', null, true, l1 && docsDone && !!k.commitmentSignedAt && companyOK);
  }
  return finish(cs);
}

function finish(cs: Cand[]): KycStep[] {
  let marked = false;
  return cs.map(({ open, ready, ...step }) => {
    if (!marked && open && ready) {
      marked = true;
      if (step.status === 'todo') return { ...step, status: 'current' as const };
    }
    return step;
  });
}

/** What a review request still needs (IncompleteError.Missing): step keys and `documents.<type>`. */
export function stepsMissing(account: MockAccount, k: MockKyc, level: 1 | 2): string[] {
  const missing: string[] = [];
  if (level === 1) {
    if (!k.person) missing.push('identity');
  } else {
    if (account.type === 'company' && (!k.company || k.company.status === 'rejected' || k.company.status === 'checking')) missing.push('company');
    if (!k.commitmentSignedAt) missing.push('commitment');
  }
  const docs = scoped(db.kycDocuments, account.id).map((d) => strip(d));
  for (const t of requiredDocs(account, k, level)) if (!docState(docs, [t]).done) missing.push(`documents.${t}`);
  return missing;
}

/** The KycState answer; `advance: false` right after starting a check, so the answer shows it running. */
export function kycStateView(account: MockAccount, { advance = true }: { advance?: boolean } = {}): KycState {
  if (advance) advanceKyc(account);
  const k = kycOf(account);
  const rejection: KycReasonCode | null =
    (k.person && (k.person.status === 'rejected' || k.person.status === 'pending') ? k.person.reason : null) ??
    (k.company?.status === 'rejected' ? k.company.reason : null) ??
    (k.livenessFailed && !account.livenessPassed ? 'liveness_failed' : null);
  return {
    level: account.kycLevel,
    status: account.kycStatus,
    accountType: account.type,
    steps: computeSteps(account, k),
    person: k.person
      ? {
          fullName: k.person.status === 'checking' ? null : k.person.fullName,
          nationalCodeMasked: maskNationalCode(k.person.nationalCode),
          birthDate: k.person.birthDate,
        }
      : null,
    company: k.company
      ? {
          nationalId: k.company.nationalId,
          name: k.company.status === 'checking' ? null : k.company.name,
          registrationNumber: k.company.status === 'checking' ? null : k.company.registrationNumber,
          status: k.company.status === 'checking' ? null : k.company.companyStatus,
          signatoryMatch: k.company.status === 'checking' ? null : k.company.signatoryMatch,
          economicCode: k.company.economicCode,
        }
      : null,
    address: k.address,
    rejection,
    attemptsLeft: attemptsLeft(k),
    commitmentSigned: !!k.commitmentSignedAt || account.kycLevel >= 2,
    livenessPassed: account.livenessPassed || account.kycLevel >= 2,
    documents: scoped(db.kycDocuments, account.id)
      .sort((a, b) => b.createdAt.localeCompare(a.createdAt))
      .map((d) => strip(d)),
  };
}

// ---------------------------------------------------------- transitions

/** Starts the level-1 person check: decides the outcome now (fake rules) and resolves it after the delay. */
export function startPersonCheck(account: MockAccount, input: { nationalCode: string; birthDate: string; postalCode: string }) {
  const k = kycOf(account);
  const day = Number(input.birthDate.slice(8, 10));
  const owner = ownerOf(account);
  let outcome: MockKycPerson['outcome'] = { status: 'verified', reason: null };
  if (input.postalCode.startsWith('0')) outcome = { status: 'rejected', reason: 'postal_invalid' };
  else if (day === 13 || owner?.mobile.endsWith('9999')) outcome = { status: 'pending', reason: 'shahkar_mismatch' };
  else if (day === 14) outcome = { status: 'rejected', reason: 'deceased' };
  else if (day === 17) outcome = { status: 'rejected', reason: 'identity_mismatch' };
  else if (day === 18) outcome = { status: 'rejected', reason: 'invalid_national_code' };
  k.attempts.push(Date.now());
  k.review = null;
  k.person = {
    ...input,
    fullName: outcome.status === 'rejected' ? null : personNameFor(input.nationalCode),
    status: 'checking',
    reason: null,
    resolveAt: Date.now() + KYC_CHECK_DELAY_MS,
    outcome,
  };
  account.kycStatus = 'checking';
  schedule(account, k);
}

export function startCompanyCheck(account: MockAccount, input: { nationalId: string; economicCode: string | null }) {
  const k = kycOf(account);
  const last = input.nationalId.slice(-1);
  const outcome: MockKycCompany['outcome'] =
    last === '0'
      ? { status: 'rejected', reason: 'company_inactive', companyStatus: 'dissolved', signatoryMatch: null }
      : last === '9'
        ? { status: 'rejected', reason: 'company_inactive', companyStatus: 'liquidating', signatoryMatch: null }
        : last === '8'
          ? { status: 'rejected', reason: 'company_not_found', companyStatus: 'unknown', signatoryMatch: null }
          : { status: 'verified', reason: null, companyStatus: 'active', signatoryMatch: last !== '7' };
  k.company = {
    nationalId: input.nationalId,
    economicCode: input.economicCode,
    name: outcome.companyStatus === 'unknown' ? null : companyNameFor(input.nationalId),
    registrationNumber: outcome.companyStatus === 'unknown' ? null : String(100_000 + pick(input.nationalId, 'reg', 800_000)),
    companyStatus: null,
    signatoryMatch: null,
    status: 'checking',
    reason: null,
    resolveAt: Date.now() + KYC_CHECK_DELAY_MS,
    outcome,
  };
  schedule(account, k);
}

function schedule(account: MockAccount, k: MockKyc) {
  if (KYC_CHECK_DELAY_MS === 0 || typeof setTimeout === 'undefined') return;
  clearTimeout(k.timer);
  k.timer = setTimeout(() => advanceKyc(account), KYC_CHECK_DELAY_MS + 50);
}

/** Resolves checks whose time has come. Idempotent. */
export function advanceKyc(account: MockAccount, now = Date.now()) {
  const k = kycOf(account);
  const p = k.person;
  if (p?.status === 'checking' && now >= p.resolveAt) {
    p.status = p.outcome.status;
    p.reason = p.outcome.reason;
    if (p.status === 'verified') {
      account.kycLevel = Math.max(account.kycLevel, 1);
      account.kycStatus = 'verified';
      if (account.status === 'pending_kyc') account.status = 'active';
      account.canSend = true;
      if (account.dailyMessageLimit < 2_000) account.dailyMessageLimit = 2_000;
      if (account.type === 'individual') account.legalName = p.fullName;
      k.address = addressFor(p.postalCode);
      notifyMembers(account, {
        kind: 'kyc_verified',
        title: 'احراز هویت پایه انجام شد',
        body: 'اکنون می‌توانید کیف پول را شارژ کنید و پیامک بفرستید.',
        link: '/kyc',
      });
      recordActivity(account, null, 'kyc.verified', 'kyc');
    } else if (p.status === 'pending') {
      account.kycStatus = 'pending';
      k.address = addressFor(p.postalCode);
      notifyMembers(account, {
        kind: 'kyc_pending',
        title: 'احراز هویت نیاز به بررسی دارد',
        body: 'مدارک هویتی را بارگذاری کنید تا کارشناس بررسی کند.',
        link: '/kyc',
      });
    } else {
      account.kycStatus = 'rejected';
      notifyMembers(account, { kind: 'kyc_rejected', title: 'احراز هویت تأیید نشد', body: 'دلیل و راه اصلاح را در صفحه احراز هویت ببینید.', link: '/kyc' });
    }
  }
  const c = k.company;
  if (c?.status === 'checking' && now >= c.resolveAt) {
    c.status = c.outcome.status;
    c.reason = c.outcome.reason;
    c.companyStatus = c.outcome.companyStatus;
    c.signatoryMatch = c.outcome.signatoryMatch;
    if (c.status === 'verified') {
      if (c.name) account.legalName = c.name;
      notifyMembers(account, { kind: 'kyc_verified', title: 'اطلاعات شرکت تأیید شد', link: '/kyc' });
      maybeLevel2(account);
    } else {
      notifyMembers(account, { kind: 'kyc_rejected', title: 'اطلاعات شرکت تأیید نشد', link: '/kyc' });
    }
  }
  for (const s of k.liveness.values()) {
    if (s.status === 'started' && new Date(s.expiresAt).getTime() < now) s.status = 'expired';
  }
}

/** Automatic level 2: liveness passed, commitment signed and (company) a verified signatory. */
export function maybeLevel2(account: MockAccount) {
  const k = kycOf(account);
  if (account.kycLevel !== 1 || !account.livenessPassed || !k.commitmentSignedAt) return;
  if (account.type === 'company' && !(k.company?.status === 'verified' && k.company.signatoryMatch)) return;
  account.kycLevel = 2;
  account.kycStatus = 'verified';
  account.commitmentSigned = true;
  if (account.dailyMessageLimit < 50_000) account.dailyMessageLimit = 50_000;
  notifyMembers(account, { kind: 'kyc_verified', title: 'احراز هویت کامل انجام شد', body: 'همه امکانات پنل برایتان باز است.', link: '/kyc' });
  recordActivity(account, null, 'kyc.level2', 'kyc');
}
