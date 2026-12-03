/**
 * Stateful mock of kyc.yaml (KYC queue, case files, document review,
 * decisions with four-eyes for company level 2, export; online payments)
 * with the error codes of internal/kyc/kycadmin. Case views, document and
 * media views and exports are audited like the real service.
 */
import { HttpResponse } from 'msw';
import type { Tenant } from '@/api/core/model';
import type {
  KycCase,
  KycCaseSummary,
  KycDecision,
  KycDecisionResult,
  KycDocumentReview,
  KycQueueFilter,
  KycReasonCode,
  KycRiskFlag,
  PaymentStatus,
} from '@/api/kyc/model';
import { db, newId, nowIso, type MockAdmin } from '../db';
import { audit, json, paginate, problem, route, validation } from '../http';
import { sampleCardPng, sampleSelfiePng } from '../sample-image';
import { samplePayload } from './tenants';
import { violatesFourEyes } from './wallet';

const REASONS: KycReasonCode[] = [
  'invalid_national_code',
  'identity_mismatch',
  'deceased',
  'under_age',
  'shahkar_mismatch',
  'postal_invalid',
  'company_not_found',
  'company_inactive',
  'not_signatory',
  'document_unreadable',
  'document_missing',
  'name_mismatch',
  'liveness_failed',
  'provider_unavailable',
  'other',
];
const FILTERS: KycQueueFilter[] = ['queue', 'in_review', 'all', 'not_submitted', 'checking', 'pending', 'verified', 'rejected'];
const FLAGS: KycRiskFlag[] = ['shared_national_code', 'repeated_shahkar_failures', 'ip_burst', 'liveness_failed', 'company_inactive'];
const PAYMENT_STATUSES: PaymentStatus[] = ['pending', 'paid', 'failed', 'canceled', 'expired'];

const tenant = (id: string) => db.tenants.find((t) => t.id === id);

/** The tenant's case (stored, or an empty one for accounts that never used the portal wizard), synced with the tenant row. */
function caseOf(t: Tenant): KycCase {
  let c = db.kyc.cases[t.id];
  if (!c) {
    c = {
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
      legalName: null,
      person: null,
      company: null,
      commitmentVersion: null,
      commitmentSignedAt: null,
      livenessPassedAt: null,
      checks: [],
      documents: [],
      liveness: [],
      consents: [],
      reviews: [],
      history: [],
    };
    db.kyc.cases[t.id] = c;
    return c;
  }
  Object.assign(c.summary, { tenantName: t.name, tenantStatus: t.status, kycStatus: t.kycStatus, kycLevel: t.kycLevel ?? 0 });
  return c;
}

function summaries(): KycCaseSummary[] {
  return db.tenants.map((t) => caseOf(t).summary);
}

function record(c: KycCase, admin: MockAdmin, action: string, after: Record<string, unknown> | null) {
  c.history.unshift({ action, actorType: 'admin', actorName: admin.name, after, createdAt: nowIso() });
  audit(admin, action, 'tenant', c.summary.tenantId, null, after ?? undefined);
}

function contentOf(contentType: string, picture: 'card' | 'selfie') {
  if (contentType === 'application/pdf') return samplePayload(contentType);
  return picture === 'selfie' ? sampleSelfiePng() : sampleCardPng();
}

const inline = (body: Uint8Array<ArrayBuffer>, contentType: string) =>
  new HttpResponse(body, { headers: { 'Content-Type': contentType, 'Content-Disposition': 'inline', 'Cache-Control': 'no-store' } });

export const kycHandlers = [
  // --------------------------------------------------------------- queue
  route('get', '/kyc/cases', 'tenants.kyc', ({ url }) => {
    const q = url.searchParams;
    const status = (q.get('status') ?? 'queue') as KycQueueFilter;
    const flag = q.get('flag');
    const level = q.get('level');
    if (!FILTERS.includes(status) || (flag && !FLAGS.includes(flag as KycRiskFlag)) || (level && !['0', '1', '2'].includes(level))) {
      return problem(400, 'invalid_request');
    }
    const items = summaries()
      .filter((s) =>
        status === 'queue'
          ? s.kycStatus === 'pending' || s.reviewRequested
          : status === 'in_review'
            ? s.reviewRequested
            : status === 'all'
              ? true
              : s.kycStatus === status,
      )
      .filter((s) => (!level || s.kycLevel === Number(level)) && (!q.get('accountType') || s.accountType === q.get('accountType')))
      .filter((s) => !flag || s.riskFlags.includes(flag as KycRiskFlag))
      .sort((a, b) => a.waitingSince.localeCompare(b.waitingSince));
    return json(paginate(items, url));
  }),

  route<{ tenantId: string }>('get', '/kyc/cases/:tenantId', 'tenants.kyc', ({ admin, params }) => {
    const t = tenant(params.tenantId);
    if (!t) return problem(404, 'not_found');
    const c = caseOf(t);
    audit(admin, 'kyc.case_view', 'tenant', t.id);
    return json(c);
  }),

  // ----------------------------------------------------------- documents
  route<{ tenantId: string; documentId: string }>('get', '/kyc/cases/:tenantId/documents/:documentId/content', 'tenants.kyc', ({ admin, params }) => {
    const t = tenant(params.tenantId);
    const d = t && caseOf(t).documents.find((x) => x.id === params.documentId);
    if (!t || !d) return problem(404, 'not_found');
    audit(admin, 'kyc.document_view', 'tenant', t.id, null, { documentId: d.id, type: d.type });
    return inline(contentOf(d.contentType, d.type === 'selfie' ? 'selfie' : 'card'), d.contentType);
  }),

  route<{ tenantId: string; documentId: string }, KycDocumentReview>(
    'post',
    '/kyc/cases/:tenantId/documents/:documentId/review',
    'kyc.review',
    ({ admin, params, body }) => {
      const t = tenant(params.tenantId);
      const c = t && caseOf(t);
      const d = c?.documents.find((x) => x.id === params.documentId);
      if (!t || !c || !d) return problem(404, 'not_found');
      if (body?.decision !== 'accept' && body?.decision !== 'reject')
        return validation([{ field: 'decision', code: 'invalid_value', message: 'accept or reject' }]);
      if (body.decision === 'reject' && !REASONS.includes(body.reason as KycReasonCode))
        return validation([{ field: 'reason', code: 'required', message: 'a reason code is required to reject' }]);
      if (d.status !== 'pending') return problem(409, 'already_decided');
      d.status = body.decision === 'accept' ? 'accepted' : 'rejected';
      d.reason = body.decision === 'reject' ? body.reason! : null;
      record(c, admin, 'kyc.document_review', { documentId: d.id, type: d.type, decision: body.decision, reason: d.reason });
      return json(d);
    },
  ),

  route<{ tenantId: string; sessionId: string }>('get', '/kyc/cases/:tenantId/liveness/:sessionId/media', 'tenants.kyc', ({ admin, params }) => {
    const t = tenant(params.tenantId);
    const s = t && caseOf(t).liveness.find((x) => x.id === params.sessionId);
    if (!t || !s || !s.contentType) return problem(404, 'not_found');
    audit(admin, 'kyc.liveness_view', 'tenant', t.id, null, { sessionId: s.id });
    return inline(contentOf(s.contentType, 'selfie'), s.contentType);
  }),

  // ------------------------------------------------------------ decision
  route<{ tenantId: string }, KycDecision>('post', '/kyc/cases/:tenantId/decision', 'kyc.review', ({ admin, params, body }) => {
    const t = tenant(params.tenantId);
    if (!t) return problem(404, 'not_found');
    const c = caseOf(t);
    if (body?.decision !== 'approve' && body?.decision !== 'reject')
      return validation([{ field: 'decision', code: 'invalid_value', message: 'approve or reject' }]);
    if (body.decision === 'approve' && body.level !== 1 && body.level !== 2) return validation([{ field: 'level', code: 'required', message: '1 or 2' }]);
    if (body.decision === 'reject' && !REASONS.includes(body.reason as KycReasonCode))
      return validation([{ field: 'reason', code: 'required', message: 'a reason code is required to reject' }]);
    if (body.note && body.note.length > 1000) return validation([{ field: 'note', code: 'too_long', message: 'at most 1000 characters' }]);
    if (body.legalName !== undefined && (body.legalName.trim().length < 2 || body.legalName.length > 200))
      return validation([{ field: 'legalName', code: 'too_short', message: '2..200 characters' }]);
    if (t.kycStatus === 'checking') return problem(409, 'kyc_in_progress');

    const now = nowIso();
    const verified = t.kycStatus === 'verified';
    const level = t.kycLevel ?? 0;
    const review = (decision: 'approve' | 'reject' | 'first_approval', lvl: number | null) =>
      c.reviews.unshift({
        id: newId(),
        adminId: admin.id,
        adminName: admin.name,
        decision,
        level: lvl,
        reason: body.reason ?? null,
        note: body.note?.trim() || null,
        createdAt: now,
      });
    const close = () => {
      t.kycNote = body.note?.trim() || null;
      t.kycReviewedAt = now;
      t.kycReviewedBy = admin.id;
      t.updatedAt = now;
      c.summary.waitingSince = now;
      c.summary.reviewRequested = false;
      c.summary.reviewLevel = null;
      c.summary.firstApprovalBy = null;
    };
    const result = (awaitingSecondApproval = false): KycDecisionResult => ({ awaitingSecondApproval, kycLevel: t.kycLevel ?? 0, kycStatus: t.kycStatus });

    if (body.decision === 'reject') {
      if (verified ? !c.summary.reviewRequested && !c.summary.firstApprovalBy : t.kycStatus === 'rejected' || (!c.person && t.kycStatus === 'not_submitted'))
        return problem(409, 'invalid_kyc_transition');
      if (!verified) {
        t.kycStatus = 'rejected';
        t.kycLevel = 0;
        if (c.person) c.person.status = 'rejected';
      }
      c.summary.reason = body.reason!;
      close();
      review('reject', null);
      record(c, admin, 'kyc.reject', { reason: body.reason, level: verified ? 2 : level, note: body.note ?? null });
      return json(result());
    }

    const want = body.level!;
    if (verified && level >= want) return problem(409, 'invalid_kyc_transition');
    const needPerson = !verified || level < 1;
    const missing: string[] = [];
    if (needPerson && !c.person) missing.push('identity');
    if (want === 2) {
      if (!c.commitmentSignedAt) missing.push('commitment');
      if (t.type === 'company' && (!c.company || c.company.status === 'rejected' || c.company.status === 'checking')) missing.push('company');
    }
    if (missing.length) return problem(409, 'kyc_incomplete', { detail: `missing: ${missing.join(', ')}` });
    const legalName = body.legalName?.trim() || c.legalName || c.person?.fullName || '';
    if (needPerson && t.type === 'individual' && !legalName) return problem(422, 'legal_name_required');

    if (t.type === 'company' && want === 2) {
      if (!c.summary.firstApprovalBy) {
        c.summary.firstApprovalBy = admin.id;
        c.summary.waitingSince = now;
        review('first_approval', 2);
        record(c, admin, 'kyc.first_approval', { level: 2, note: body.note ?? null });
        return json(result(true));
      }
      if (violatesFourEyes(admin, c.summary.firstApprovalBy)) {
        return problem(409, 'four_eyes_violation', { detail: admin.id === c.summary.firstApprovalBy ? 'you gave the first approval yourself' : undefined });
      }
    }
    t.kycStatus = 'verified';
    t.kycLevel = Math.max(level, want);
    if (t.status === 'pending_kyc') t.status = 'active';
    if (c.person && c.person.status !== 'verified') Object.assign(c.person, { status: 'verified', reason: null, verifiedAt: now });
    if (legalName) c.legalName = legalName;
    c.summary.reason = null;
    close();
    review('approve', want);
    record(c, admin, 'kyc.approve', { level: want, note: body.note ?? null });
    return json(result());
  }),

  route<{ tenantId: string }>('get', '/kyc/cases/:tenantId/export', 'kyc.export', ({ admin, params }) => {
    const t = tenant(params.tenantId);
    if (!t) return problem(404, 'not_found');
    const c = caseOf(t);
    const sent = db.messaging.requests.filter((r) => r.tenantId === t.id && !r.sandbox);
    const times = sent.map((r) => r.createdAt).sort();
    const lines = new Map<string, number>();
    for (const r of sent) if (r.sender) lines.set(r.sender, (lines.get(r.sender) ?? 0) + 1);
    // recipients = live messages of the account (one per recipient).
    const recipients = db.messaging.messages.filter((m) => m.tenantId === t.id && !m.sandbox).length;
    record(c, admin, 'kyc.export', null);
    return json({
      case: c,
      sending: {
        requests: sent.length,
        recipients,
        firstSentAt: times[0] ?? null,
        lastSentAt: times[times.length - 1] ?? null,
        lineNumbers: [...lines.entries()]
          .sort((a, b) => b[1] - a[1])
          .slice(0, 20)
          .map(([n]) => n),
      },
      generatedAt: nowIso(),
    });
  }),

  // ------------------------------------------------------------ payments
  route('get', '/online-payments', 'wallet.read', ({ url }) => {
    const q = url.searchParams;
    const status = q.get('status');
    if (status && !PAYMENT_STATUSES.includes(status as PaymentStatus)) return problem(400, 'invalid_request');
    const items = db.kyc.payments.filter((p) => (!status || p.status === status) && (!q.get('tenantId') || p.tenantId === q.get('tenantId')));
    return json(paginate(items, url));
  }),

  route<{ paymentId: string }>('get', '/online-payments/:paymentId', 'wallet.read', ({ params }) => {
    const p = db.kyc.payments.find((x) => x.id === params.paymentId);
    return p ? json(p) : problem(404, 'not_found');
  }),
];
