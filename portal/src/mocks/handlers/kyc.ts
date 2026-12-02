/**
 * KYC: state, postal lookup, person and company checks (resolving after a
 * few seconds by the fake rules in ../seed-kyc.ts), liveness sessions,
 * documents, the commitment letter signed with an SMS code, and the review
 * request. Error codes follow the portal spec.
 */
import { delay, http } from 'msw';
import type {
  Address,
  Commitment,
  CommitmentAcceptRequest,
  KycCompanyRequest,
  KycDocument,
  KycDocumentType,
  KycPersonRequest,
  KycState,
  LivenessSession,
  OtpChallenge,
  PostalLookupRequest,
} from '@/api/generated/model';
import { isValidCompanyId, isValidNationalCode, jalaliAge, normalizeIdDigits } from '@/features/kyc/national-code';
import { compareJalali, formatJalaliYmd, parseJalali, toJalali } from '@tekma/ui/jalali';
import { db, MOCK_BAD_OTP, newId, nowIso, scoped, strip, type MockAccount } from '../db';
import { BASE, getSession, json, noContent, notFound, problem, ROLE_PERMISSIONS, roleIn, route, validation } from '../http';
import {
  addressFor,
  advanceKyc,
  attemptsLeft,
  COMMITMENT_TEXT,
  COMMITMENT_VERSION,
  kycOf,
  kycStateView,
  LIVENESS_TTL_MS,
  livenessPhrase,
  maybeLevel2,
  startCompanyCheck,
  startPersonCheck,
  stepsMissing,
} from '../seed-kyc';
import { ownerOf, recordActivity } from '../seed-team';

/** Kept for the dashboard and other handlers that only need the state. */
export const kycStateOf = (a: MockAccount): KycState => kycStateView(a);

const MAX_FILE = 10 * 1024 * 1024;
const MAX_VIDEO = 25 * 1024 * 1024;
const DOC_TYPES: KycDocumentType[] = ['national_card', 'selfie', 'official_gazette', 'letterhead_introduction', 'business_license', 'enamad', 'other'];
const FILE_TYPES = ['image/jpeg', 'image/png', 'application/pdf'];
const OTP_TTL_SECONDS = 120;

const postalLookups = new WeakMap<MockAccount, number[]>();

const digits = (v: unknown) => (typeof v === 'string' ? normalizeIdDigits(v) : '');

/**
 * acceptCommitment takes an optional body: the shared `route()` rejects an
 * empty JSON body, so this one handler does its own session checks.
 */
function optionalBodyRoute(path: string, permission: 'kyc.manage', resolver: (ctx: { account: MockAccount; body: unknown }) => Response) {
  return http.post(`${BASE}${path}`, async ({ request }) => {
    if (process.env.NODE_ENV !== 'test') await delay(280);
    const s = getSession();
    const user = s ? db.users.find((u) => u.id === s.userId) : undefined;
    if (!s || !user) return problem(401, 'unauthorized');
    if (request.headers.get('X-CSRF-Token') !== s.csrfToken) return problem(403, 'csrf_failed');
    const role = roleIn(user.id, s.accountId);
    const account = db.accounts.find((a) => a.id === s.accountId);
    if (!account || !role) return problem(403, 'no_account');
    if (!ROLE_PERMISSIONS[role].includes(permission)) return problem(403, 'forbidden');
    const text = await request.text();
    let body: unknown;
    if (text.trim()) {
      try {
        body = JSON.parse(text);
      } catch {
        return problem(400, 'invalid_json');
      }
    }
    return resolver({ account, body });
  });
}

export const kycHandlers = [
  route('get', '/kyc', 'session', ({ account }) => json<KycState>(kycStateView(account))),

  route<PostalLookupRequest>('post', '/kyc/postal-lookup', 'kyc.manage', ({ account, body }) => {
    const code = digits(body?.postalCode);
    if (!/^\d{10}$/.test(code)) return validation([{ field: 'postalCode', code: 'invalid_format', message: '10 digits' }]);
    const now = Date.now();
    const recent = (postalLookups.get(account) ?? []).filter((t) => now - t < 3_600_000);
    if (recent.length >= 20) return problem(429, 'rate_limited', { headers: { 'Retry-After': '600' } });
    postalLookups.set(account, [...recent, now]);
    if (code.startsWith('0'))
      return problem(422, 'postal_invalid', { errors: [{ field: 'postalCode', code: 'postal_invalid', message: 'unknown postal code' }] });
    return json<Address>(addressFor(code));
  }),

  route<KycPersonRequest>('post', '/kyc/person', 'kyc.manage', ({ account, body, user }) => {
    advanceKyc(account);
    const k = kycOf(account);
    if (account.kycLevel >= 1) return problem(409, 'kyc_already_verified');
    if (k.person?.status === 'checking') return problem(409, 'kyc_in_progress');
    if (k.review) return problem(409, 'kyc_in_review');
    const nationalCode = digits(body?.nationalCode);
    const postalCode = digits(body?.postalCode);
    if (!/^\d{10}$/.test(postalCode)) return validation([{ field: 'postalCode', code: 'invalid_format', message: '10 digits' }]);
    if (body?.consent !== true)
      return problem(422, 'consent_required', { errors: [{ field: 'consent', code: 'consent_required', message: 'consent is required' }] });
    if (!isValidNationalCode(nationalCode))
      return problem(422, 'invalid_national_code', { errors: [{ field: 'nationalCode', code: 'invalid_national_code', message: 'checksum' }] });
    const birth = parseJalali(String(body?.birthDate ?? ''));
    const today = toJalali(new Date());
    if (!birth || compareJalali(birth, today) >= 0)
      return problem(422, 'invalid_birth_date', { errors: [{ field: 'birthDate', code: 'invalid_birth_date', message: 'YYYY/MM/DD in the past' }] });
    if (jalaliAge(birth, today) < 18) return problem(422, 'under_age', { errors: [{ field: 'birthDate', code: 'under_age', message: 'must be 18+' }] });
    if (attemptsLeft(k) <= 0) return problem(429, 'kyc_attempts_exceeded', { headers: { 'Retry-After': '43200' } });
    startPersonCheck(account, { nationalCode, birthDate: formatJalaliYmd(birth), postalCode });
    recordActivity(account, user, 'kyc.submit', 'kyc');
    return json<KycState>(kycStateView(account, { advance: false }), 202);
  }),

  route<KycCompanyRequest>('post', '/kyc/company', 'kyc.manage', ({ account, body, user }) => {
    advanceKyc(account);
    const k = kycOf(account);
    if (account.type !== 'company') return problem(409, 'not_company_account');
    if (account.kycLevel < 1) return problem(409, 'level1_required');
    if (k.company?.status === 'checking') return problem(409, 'kyc_in_progress');
    if (k.company?.status === 'verified') return problem(409, 'kyc_already_verified');
    const nationalId = digits(body?.nationalId);
    const economicCode = body?.economicCode ? digits(body.economicCode) : null;
    if (economicCode !== null && !/^\d{12}$/.test(economicCode)) return validation([{ field: 'economicCode', code: 'invalid_format', message: '12 digits' }]);
    if (body?.consent !== true)
      return problem(422, 'consent_required', { errors: [{ field: 'consent', code: 'consent_required', message: 'consent is required' }] });
    if (!isValidCompanyId(nationalId))
      return problem(422, 'invalid_company_id', { errors: [{ field: 'nationalId', code: 'invalid_company_id', message: 'checksum' }] });
    startCompanyCheck(account, { nationalId, economicCode });
    recordActivity(account, user, 'kyc.company', 'kyc');
    return json<KycState>(kycStateView(account, { advance: false }), 202);
  }),

  route('post', '/kyc/liveness/sessions', 'kyc.manage', ({ account }) => {
    advanceKyc(account);
    const k = kycOf(account);
    if (account.kycLevel < 1) return problem(409, 'level1_required');
    if (account.livenessPassed || account.kycLevel >= 2) return problem(409, 'liveness_passed');
    const s: LivenessSession = { id: newId(), status: 'started', phrase: livenessPhrase(), expiresAt: new Date(Date.now() + LIVENESS_TTL_MS).toISOString() };
    k.liveness.set(s.id, s);
    return json<LivenessSession>(s, 201);
  }),

  route<unknown, { livenessId: string }>('post', '/kyc/liveness/sessions/:livenessId', 'kyc.manage', async ({ account, params, request, user }) => {
    advanceKyc(account);
    const k = kycOf(account);
    const s = k.liveness.get(params.livenessId);
    if (!s) return notFound();
    if (s.status === 'expired') return problem(410, 'liveness_expired');
    if (s.status !== 'started') return problem(409, 'liveness_completed');
    const form = await request.formData().catch(() => null);
    const file = form?.get('file');
    if (!(file instanceof File)) return validation([{ field: 'file', code: 'required', message: 'file is required' }]);
    if (file.size > MAX_VIDEO) return problem(413, 'payload_too_large');
    if (!/^(video\/(webm|mp4|quicktime)|image\/(jpeg|png))/.test(file.type)) return problem(422, 'unsupported_file');
    const day = Number(k.person?.birthDate.slice(8, 10));
    if (day === 19) {
      s.status = 'failed';
      s.reason = 'liveness_failed';
      k.livenessFailed = true;
    } else {
      s.status = 'passed';
      account.livenessPassed = true;
      k.livenessFailed = false;
      recordActivity(account, user, 'kyc.liveness', 'kyc');
      maybeLevel2(account);
    }
    return json<LivenessSession>(s);
  }),

  route('get', '/kyc/documents', 'kyc.manage', ({ account }) =>
    json({
      items: scoped(db.kycDocuments, account.id)
        .sort((a, b) => b.createdAt.localeCompare(a.createdAt))
        .map((d) => strip(d)),
      nextCursor: null,
    }),
  ),

  route('post', '/kyc/documents', 'kyc.manage', async ({ account, request, user }) => {
    if (account.kycLevel >= 2) return problem(409, 'kyc_already_verified');
    const form = await request.formData().catch(() => null);
    const type = form?.get('type');
    const file = form?.get('file');
    if (typeof type !== 'string' || !DOC_TYPES.includes(type as KycDocumentType))
      return validation([{ field: 'type', code: 'invalid_value', message: 'unknown type' }]);
    if (!(file instanceof File)) return validation([{ field: 'file', code: 'required', message: 'file is required' }]);
    if (file.size > MAX_FILE) return problem(413, 'payload_too_large');
    if (!FILE_TYPES.includes(file.type)) return problem(422, 'unsupported_file');
    if (scoped(db.kycDocuments, account.id).length >= 20) return problem(409, 'too_many_documents');
    const doc: KycDocument & { accountId: string } = {
      id: newId(),
      accountId: account.id,
      type: type as KycDocumentType,
      fileName: file.name,
      contentType: file.type,
      size: file.size,
      status: 'pending',
      createdAt: nowIso(),
    };
    db.kycDocuments.push(doc);
    recordActivity(account, user, 'kyc.document.upload', 'kyc_document', doc.id);
    return json<KycDocument>(strip(doc), 201);
  }),

  route<unknown, { documentId: string }>('delete', '/kyc/documents/:documentId', 'kyc.manage', ({ account, params }) => {
    const doc = scoped(db.kycDocuments, account.id).find((d) => d.id === params.documentId);
    if (!doc) return notFound();
    if (doc.status === 'accepted' || kycOf(account).review) return problem(409, 'document_locked');
    db.kycDocuments = db.kycDocuments.filter((d) => d.id !== doc.id);
    return noContent();
  }),

  route('get', '/kyc/commitment', 'session', ({ account }) =>
    json<Commitment>({ version: COMMITMENT_VERSION, text: COMMITMENT_TEXT, signedAt: kycOf(account).commitmentSignedAt }),
  ),

  optionalBodyRoute('/kyc/commitment', 'kyc.manage', ({ account, body }) => {
    advanceKyc(account);
    const k = kycOf(account);
    if (account.kycLevel < 1) return problem(409, 'level1_required');
    if (k.commitmentSignedAt) return problem(409, 'commitment_signed');
    const req = body as Partial<CommitmentAcceptRequest> | undefined;
    if (!req) {
      const owner = ownerOf(account);
      const challengeId = newId();
      db.otpChallenges.set(challengeId, { mobile: owner?.mobile ?? '', purpose: 'commitment', expiresAt: Date.now() + OTP_TTL_SECONDS * 1000, attempts: 0 });
      return json<OtpChallenge>({ challengeId, expiresInSeconds: OTP_TTL_SECONDS, resendInSeconds: 30, codeLength: 5 }, 202);
    }
    const ch = req.challengeId ? db.otpChallenges.get(req.challengeId) : undefined;
    if (!ch || ch.purpose !== 'commitment') return problem(401, 'invalid_code');
    if (Date.now() > ch.expiresAt) return problem(401, 'challenge_expired');
    if (ch.attempts >= 5) return problem(429, 'too_many_attempts', { headers: { 'Retry-After': '60' } });
    if (!req.code || !/^\d{5}$/.test(req.code)) return validation([{ field: 'code', code: 'invalid_format', message: '5 digits' }]);
    if (req.code === MOCK_BAD_OTP) {
      ch.attempts += 1;
      return problem(401, 'invalid_code');
    }
    db.otpChallenges.delete(req.challengeId!);
    k.commitmentSignedAt = nowIso();
    account.commitmentSigned = true;
    recordActivity(account, ownerOf(account) ?? null, 'kyc.commitment', 'kyc');
    maybeLevel2(account);
    return json<KycState>(kycStateView(account));
  }),

  route('post', '/kyc/submit', 'kyc.manage', ({ account, user }) => {
    advanceKyc(account);
    const k = kycOf(account);
    if (k.review) return problem(409, 'kyc_in_review');
    if (account.kycLevel >= 2) return problem(409, 'kyc_already_verified');
    const level: 1 | 2 = account.kycLevel >= 1 ? 2 : 1;
    if (level === 1 && k.person?.status !== 'pending' && k.person?.status !== 'rejected') {
      return problem(409, 'kyc_incomplete', { detail: `missing: ${k.person ? 'documents' : 'identity'}` });
    }
    const missing = stepsMissing(account, k, level);
    if (missing.length) return problem(409, 'kyc_incomplete', { detail: `missing: ${missing.join(', ')}` });
    k.review = { level };
    if (level === 1) account.kycStatus = 'pending';
    recordActivity(account, user, 'kyc.review_request', 'kyc');
    return json<KycState>(kycStateView(account));
  }),
];
