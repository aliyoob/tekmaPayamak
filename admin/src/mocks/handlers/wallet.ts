import type { Adjustment, AdjustmentCreate, DecisionRequest, StoredFile, Topup, TopupCreate } from '@/api/core/model';
import { HttpResponse } from 'msw';
import { db, newId, nowIso, type MockAdmin } from '../db';
import { audit, json, paginate, problem, route, validation } from '../http';
import { formFile, samplePayload } from './tenants';

/**
 * Four-eyes (core.yaml decideTopup): the decider must not be the requester,
 * nor an admin the requester created or whose password the requester reset.
 */
/** Four-eyes as the mock models it (the server also follows credential chains). */
export function violatesFourEyes(decider: MockAdmin, requesterId: string) {
  return decider.id === requesterId || decider.createdBy === requesterId || decider.passwordResetBy.includes(requesterId);
}

function idempotent(admin: MockAdmin, op: string, request: Request, body: unknown, create: () => Response): Response {
  const key = request.headers.get('Idempotency-Key');
  if (!key || key.length < 8) {
    return problem(400, 'invalid_request', { detail: 'Idempotency-Key header is required' });
  }
  const storeKey = `${admin.id}:${op}:${key}`;
  const serialized = JSON.stringify(body);
  const prior = db.idempotency.get(storeKey);
  if (prior) {
    if (prior.body !== serialized) return problem(422, 'idempotency_key_reused');
    return json(prior.response as object, prior.status);
  }
  const res = create();
  if (res.status < 300) {
    void res
      .clone()
      .json()
      .then((response: unknown) => db.idempotency.set(storeKey, { body: serialized, status: res.status, response }));
  }
  return res;
}

function credit(tenantId: string, amount: number, kind: 'topup' | 'adjustment', ref: string, memo: string) {
  const tx = newId();
  const w = (db.wallets[tenantId] ??= { available: 0, held: 0 });
  w.available += amount;
  db.ledger.unshift({ id: newId(), transactionId: tx, tenantId, account: 'available', amount, kind, ref, memo, createdAt: nowIso() });
  return tx;
}

export const walletHandlers = [
  route<{ tenantId: string }>('get', '/tenants/:tenantId/wallet', 'wallet.read', ({ params }) => {
    if (!db.tenants.some((t) => t.id === params.tenantId)) return problem(404, 'not_found');
    const w = db.wallets[params.tenantId] ?? { available: 0, held: 0 };
    return json({ tenantId: params.tenantId, available: w.available, held: w.held, currency: 'IRR' });
  }),

  route<{ tenantId: string }>('get', '/tenants/:tenantId/ledger-entries', 'wallet.read', ({ params, url }) => {
    if (!db.tenants.some((t) => t.id === params.tenantId)) return problem(404, 'not_found');
    const from = url.searchParams.get('from');
    const to = url.searchParams.get('to');
    const items = db.ledger
      .filter((e) => e.tenantId === params.tenantId && (!from || e.createdAt >= from) && (!to || e.createdAt < to))
      .map(({ tenantId: _t, ...e }) => e);
    return json(paginate(items, url));
  }),

  route<{ tenantId: string }>('get', '/tenants/:tenantId/holds', 'wallet.read', ({ params, url }) => {
    const status = url.searchParams.get('status');
    return json(
      paginate(
        db.holds.filter((h) => h.tenantId === params.tenantId && (!status || h.status === status)),
        url,
      ),
    );
  }),

  // ------------------------------------------------------------ top-ups
  route('get', '/topups', 'wallet.read', ({ url }) => {
    const tenantId = url.searchParams.get('tenantId');
    const status = url.searchParams.get('status');
    return json(
      paginate(
        db.topups.filter((t) => (!tenantId || t.tenantId === tenantId) && (!status || t.status === status)),
        url,
      ),
    );
  }),

  route<Record<string, never>, TopupCreate>('post', '/topups', 'wallet.topup.create', ({ admin, body, request }) =>
    idempotent(admin, 'createTopup', request, body, () => {
      if (!db.tenants.some((t) => t.id === body?.tenantId)) return problem(404, 'not_found');
      if (!Number.isInteger(body.amount) || body.amount < 1) return validation([{ field: 'amount', code: 'too_small', message: 'min 1' }]);
      if ((body.method === 'bank_transfer' || body.method === 'pos') && !body.reference?.trim()) return problem(422, 'reference_required');
      if (body.reference && db.topups.some((t) => t.method === body.method && t.reference === body.reference && t.status !== 'rejected')) {
        return problem(409, 'duplicate_reference');
      }
      const t: Topup = {
        id: newId(),
        tenantId: body.tenantId,
        amount: body.amount,
        method: body.method,
        reference: body.reference ?? null,
        hasReceipt: !!body.receiptFileId,
        note: body.note ?? null,
        status: 'pending',
        createdBy: admin.id,
        decidedBy: null,
        decidedAt: null,
        decisionNote: null,
        ledgerTransactionId: null,
        createdAt: nowIso(),
      };
      db.topups.unshift(t);
      audit(admin, 'topup.create', 'topup', t.id, null, t);
      return json(t, 201);
    }),
  ),

  route('post', '/topup-receipts', 'wallet.topup.create', async ({ request }) => {
    const form = await request.formData();
    const file = formFile(form.get('file'));
    if (!file) return validation([{ field: 'file', code: 'required', message: 'required' }]);
    if (file.size > 10 * 1024 * 1024) return problem(413, 'file_too_large');
    if (!['image/jpeg', 'image/png', 'application/pdf'].includes(file.type)) return problem(422, 'unsupported_file_type');
    const stored: StoredFile = {
      id: newId(),
      fileName: file.name || 'receipt',
      contentType: file.type as StoredFile['contentType'],
      size: file.size,
      sha256: newId().replaceAll('-', '') + newId().replaceAll('-', ''),
      createdAt: nowIso(),
    };
    db.receipts.push(stored);
    return json(stored, 201);
  }),

  route<{ topupId: string }>('get', '/topups/:topupId', 'wallet.read', ({ params }) => {
    const t = db.topups.find((x) => x.id === params.topupId);
    return t ? json(t) : problem(404, 'not_found');
  }),

  route<{ topupId: string }>('get', '/topups/:topupId/receipt', 'wallet.read', ({ params }) => {
    const t = db.topups.find((x) => x.id === params.topupId);
    if (!t || !t.hasReceipt) return problem(404, 'not_found');
    return new HttpResponse(samplePayload('image/png'), { headers: { 'Content-Type': 'image/png', 'Content-Disposition': 'inline; filename="receipt.png"' } });
  }),

  route<{ topupId: string }, DecisionRequest>('post', '/topups/:topupId/decision', 'wallet.topup.approve', ({ admin, params, body }) => {
    const t = db.topups.find((x) => x.id === params.topupId);
    if (!t) return problem(404, 'not_found');
    if (violatesFourEyes(admin, t.createdBy)) return problem(409, 'four_eyes_violation');
    if (t.status !== 'pending') return problem(409, 'already_decided');
    if (body.decision === 'reject' && (!body.note || body.note.trim().length < 3)) return problem(422, 'note_required');
    t.status = body.decision === 'approve' ? 'approved' : 'rejected';
    t.decidedBy = admin.id;
    t.decidedAt = nowIso();
    t.decisionNote = body.note ?? null;
    if (t.status === 'approved') t.ledgerTransactionId = credit(t.tenantId, t.amount, 'topup', `topup:${t.id}`, 'شارژ دستی');
    audit(admin, 'topup.decision', 'topup', t.id, null, { decision: body.decision, note: body.note });
    return json(t);
  }),

  // -------------------------------------------------------- adjustments
  route('get', '/adjustments', 'wallet.read', ({ url }) => {
    const tenantId = url.searchParams.get('tenantId');
    const status = url.searchParams.get('status');
    return json(
      paginate(
        db.adjustments.filter((a) => (!tenantId || a.tenantId === tenantId) && (!status || a.status === status)),
        url,
      ),
    );
  }),

  route<Record<string, never>, AdjustmentCreate>('post', '/adjustments', 'wallet.adjust.create', ({ admin, body, request }) =>
    idempotent(admin, 'createAdjustment', request, body, () => {
      if (!db.tenants.some((t) => t.id === body?.tenantId)) return problem(404, 'not_found');
      if (!body.amount) return problem(422, 'invalid_amount');
      if (!body.reason || body.reason.trim().length < 5) return validation([{ field: 'reason', code: 'too_short', message: 'min 5' }]);
      const a: Adjustment = {
        id: newId(),
        tenantId: body.tenantId,
        amount: body.amount,
        reason: body.reason.trim(),
        status: 'pending',
        createdBy: admin.id,
        decidedBy: null,
        decidedAt: null,
        decisionNote: null,
        ledgerTransactionId: null,
        createdAt: nowIso(),
      };
      db.adjustments.unshift(a);
      audit(admin, 'adjustment.create', 'adjustment', a.id, null, a);
      return json(a, 201);
    }),
  ),

  route<{ adjustmentId: string }>('get', '/adjustments/:adjustmentId', 'wallet.read', ({ params }) => {
    const a = db.adjustments.find((x) => x.id === params.adjustmentId);
    return a ? json(a) : problem(404, 'not_found');
  }),

  route<{ adjustmentId: string }, DecisionRequest>('post', '/adjustments/:adjustmentId/decision', 'wallet.adjust.approve', ({ admin, params, body }) => {
    const a = db.adjustments.find((x) => x.id === params.adjustmentId);
    if (!a) return problem(404, 'not_found');
    if (violatesFourEyes(admin, a.createdBy)) return problem(409, 'four_eyes_violation');
    if (a.status !== 'pending') return problem(409, 'already_decided');
    if (body.decision === 'reject' && (!body.note || body.note.trim().length < 3)) return problem(422, 'note_required');
    if (body.decision === 'approve') {
      const w = db.wallets[a.tenantId] ?? { available: 0, held: 0 };
      if (a.amount < 0 && w.available + a.amount < 0) return problem(422, 'insufficient_funds');
      a.ledgerTransactionId = credit(a.tenantId, a.amount, 'adjustment', `adjustment:${a.id}`, a.reason);
    }
    a.status = body.decision === 'approve' ? 'approved' : 'rejected';
    a.decidedBy = admin.id;
    a.decidedAt = nowIso();
    a.decisionNote = body.note ?? null;
    audit(admin, 'adjustment.decision', 'adjustment', a.id, null, { decision: body.decision, note: body.note });
    return json(a);
  }),
];
