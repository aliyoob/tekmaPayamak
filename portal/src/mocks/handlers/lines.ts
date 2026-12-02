/**
 * Lines: the account's lines and its dedicated-line / service-conversion
 * requests. Requests need KYC level 2 (409 `kyc_level_required`); 1000/3000
 * numbers need a company account (422 `company_required`); one open request
 * per kind (409 `request_open`). A new request moves to «in review» after a
 * few seconds.
 */
import type { LineRequest, LineRequestCreate, ProblemFieldError } from '@/api/generated/model';
import { db, newId, nowIso, scoped, strip, type MockDb, type Scoped } from '../db';
import { bounded, json, notFound, problem, route, validation } from '../http';

const OPEN: LineRequest['status'][] = ['submitted', 'in_review', 'waiting_operator'];
const PREFIXES = ['1000', '2000', '3000', '9000', '5000'];
const progress = new Map<Scoped<LineRequest>, { db: MockDb; at: number }>();

function advance(now = Date.now()) {
  for (const [r, p] of progress) {
    if (p.db !== db) {
      progress.delete(r);
      continue;
    }
    if (p.at > now) continue;
    progress.delete(r);
    if (r.status === 'submitted') {
      r.status = 'in_review';
      r.updatedAt = new Date(p.at).toISOString().replace(/\.\d{3}Z$/, 'Z');
    }
  }
}

export const lineHandlers = [
  route('get', '/lines', 'session', ({ account }) =>
    json(
      bounded(
        scoped(db.lines, account.id)
          .sort((a, b) => Number(b.isDefault) - Number(a.isDefault))
          .map((l) => strip(l)),
      ),
    ),
  ),

  route('get', '/line-requests', 'session', ({ account }) => {
    advance();
    return json(
      bounded(
        scoped(db.lineRequests, account.id)
          .sort((a, b) => b.createdAt.localeCompare(a.createdAt))
          .map((r) => strip(r)),
      ),
    );
  }),

  route<LineRequestCreate>('post', '/line-requests', 'lines.request', ({ account, body }) => {
    advance();
    if (account.kycLevel < 2) return problem(409, 'kyc_level_required');
    const errors: ProblemFieldError[] = [];
    const kind = body?.kind;
    if (kind !== 'dedicated' && kind !== 'service_conversion') return validation([{ field: 'kind', code: 'invalid_value', message: 'unknown kind' }]);
    if (kind === 'dedicated') {
      if (!body.prefix || !PREFIXES.includes(body.prefix))
        errors.push({ field: 'prefix', code: body.prefix ? 'invalid_value' : 'required', message: 'a prefix' });
      if (body.preferredNumber && !/^[0-9]{4,14}$/.test(body.preferredNumber))
        errors.push({ field: 'preferredNumber', code: 'invalid_format', message: '4 to 14 digits' });
      else if (body.preferredNumber && body.prefix && !body.preferredNumber.startsWith(body.prefix)) {
        errors.push({ field: 'preferredNumber', code: 'invalid_value', message: 'must start with the prefix' });
      }
    } else {
      const line = scoped(db.lines, account.id).find((l) => l.id === body.lineId);
      if (!line) errors.push({ field: 'lineId', code: body.lineId ? 'invalid_value' : 'required', message: 'one of your lines' });
      else if (line.class === 'service') errors.push({ field: 'lineId', code: 'invalid_value', message: 'already a service line' });
    }
    if ((body.note ?? '').length > 1000) errors.push({ field: 'note', code: 'too_long', message: 'at most 1000 characters' });
    if (errors.length) return validation(errors);
    if (kind === 'dedicated' && (body.prefix === '1000' || body.prefix === '3000') && account.type !== 'company') return problem(422, 'company_required');
    if (scoped(db.lineRequests, account.id).some((r) => r.kind === kind && OPEN.includes(r.status))) return problem(409, 'request_open');

    const company = account.type === 'company';
    const checklist =
      kind === 'dedicated'
        ? [
            { key: 'kyc_level2', done: true },
            ...(body.prefix === '1000' || body.prefix === '3000' ? [{ key: 'company', done: company }] : []),
            { key: 'commitment_letter', done: false },
            { key: 'operator_approval', done: false },
          ]
        : [
            { key: 'kyc_level2', done: true },
            { key: 'consent_list', done: false },
            { key: 'enamad', done: false },
            { key: 'promissory_note', done: false },
            { key: 'operator_approval', done: false },
          ];
    const at = nowIso();
    const r: Scoped<LineRequest> = {
      id: newId(),
      accountId: account.id,
      kind,
      prefix: kind === 'dedicated' ? (body.prefix ?? null) : null,
      preferredNumber: body.preferredNumber || null,
      lineId: kind === 'service_conversion' ? (body.lineId ?? null) : null,
      note: body.note?.trim() || null,
      status: 'submitted',
      adminNote: null,
      checklist,
      createdAt: at,
      updatedAt: at,
    };
    db.lineRequests.unshift(r);
    progress.set(r, { db, at: Date.now() + 5_000 });
    return json<LineRequest>(strip(r), 201);
  }),

  route<unknown, { lineRequestId: string }>('post', '/line-requests/:lineRequestId/cancel', 'lines.request', ({ account, params }) => {
    advance();
    const r = scoped(db.lineRequests, account.id).find((x) => x.id === params.lineRequestId);
    if (!r) return notFound();
    if (!OPEN.includes(r.status)) return problem(409, 'request_closed');
    r.status = 'canceled';
    r.updatedAt = nowIso();
    progress.delete(r);
    return json<LineRequest>(strip(r));
  }),
];
