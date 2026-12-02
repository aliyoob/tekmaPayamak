/**
 * Stateful mock of support.yaml (ticket queue, staff answers with
 * attachments, status; line requests with checklist and status) with the
 * error codes the real service answers (internal/support/supportadmin).
 */
import { HttpResponse } from 'msw';
import type {
  LineRequest,
  LineRequestStatus,
  LineRequestUpdate,
  StoredFile,
  TicketCategory,
  TicketDetail,
  TicketReply,
  TicketStatus,
  TicketStatusChange,
} from '@/api/support/model';
import { db, newId, nowIso } from '../db';
import { audit, json, paginate, problem, route, validation } from '../http';
import { CHECKLIST_KEYS, type MockSupportFile } from '../support-seed';
import { formFile, samplePayload } from './tenants';

const s = () => db.support;

const TICKET_STATUSES: TicketStatus[] = ['open', 'answered', 'closed'];
const CATEGORIES: TicketCategory[] = ['technical', 'billing', 'kyc', 'lines', 'other'];
const LINE_REQUEST_STATUSES: LineRequestStatus[] = ['submitted', 'in_review', 'waiting_operator', 'approved', 'rejected', 'canceled'];
const OPEN: LineRequestStatus[] = ['submitted', 'in_review', 'waiting_operator'];
const ATTACH_WINDOW_MS = 24 * 3_600_000;
const MAX_FILE = 10 * 1024 * 1024;

const ticket = (id: string) => s().tickets.find((t) => t.id === id);
const request = (id: string) => s().lineRequests.find((r) => r.id === id);
const stored = (f: MockSupportFile): StoredFile => {
  const { author: _a, attached: _t, ...rest } = f;
  return rest;
};

/** Ticket without its conversation (queue rows). */
function summary(t: TicketDetail) {
  const { messages: _m, ...rest } = t;
  return rest;
}

/** Recently active first (lastMessageAt desc). */
function bump(t: TicketDetail) {
  s().tickets.sort((a, b) => b.lastMessageAt.localeCompare(a.lastMessageAt));
  return t;
}

export const supportHandlers = [
  // ------------------------------------------------------------- tickets
  route('get', '/support/tickets', 'support.manage', ({ url }) => {
    const q = url.searchParams;
    const status = q.get('status');
    const category = q.get('category');
    if (status && !TICKET_STATUSES.includes(status as TicketStatus)) return problem(400, 'invalid_request');
    if (category && !CATEGORIES.includes(category as TicketCategory)) return problem(400, 'invalid_request');
    const items = s()
      .tickets.filter(
        (t) => (!status || t.status === status) && (!category || t.category === category) && (!q.get('tenantId') || t.tenantId === q.get('tenantId')),
      )
      .map(summary);
    return json(paginate(items, url));
  }),

  route<{ ticketId: string }>('get', '/support/tickets/:ticketId', 'support.manage', ({ params }) => {
    const t = ticket(params.ticketId);
    return t ? json(t) : problem(404, 'not_found');
  }),

  route<{ ticketId: string }, TicketReply>('post', '/support/tickets/:ticketId/messages', 'support.manage', ({ admin, params, body }) => {
    const t = ticket(params.ticketId);
    if (!t) return problem(404, 'not_found');
    const text = typeof body?.body === 'string' ? body.body.trim() : '';
    if (!text) return validation([{ field: 'body', code: 'required', message: 'write an answer' }]);
    if (text.length > 5000) return validation([{ field: 'body', code: 'too_long', message: 'at most 5000 characters' }]);
    const ids = body.attachmentIds ?? [];
    if (ids.length > 5) return validation([{ field: 'attachmentIds', code: 'too_many_items', message: 'at most 5' }]);
    const files: MockSupportFile[] = [];
    for (const [i, id] of ids.entries()) {
      const f = s().files.find((x) => x.id === id && x.author === 'staff');
      if (!f) return problem(404, 'not_found', { detail: 'attachment not found' });
      if (f.attached || Date.now() - Date.parse(f.createdAt) > ATTACH_WINDOW_MS)
        return validation([{ field: `attachmentIds.${i}`, code: 'invalid_value', message: 'already attached or expired' }]);
      files.push(f);
    }
    const before = t.status;
    const at = nowIso();
    for (const f of files) f.attached = true;
    t.messages.push({ id: newId(), author: 'staff', authorId: admin.id, authorName: admin.name, body: text, attachments: files.map(stored), createdAt: at });
    t.status = 'answered';
    t.lastMessageAt = at;
    audit(admin, 'support.ticket.reply', 'support_ticket', t.id, { status: before }, { status: t.status, attachments: files.length });
    return json(bump(t), 201);
  }),

  route<{ ticketId: string }, TicketStatusChange>('post', '/support/tickets/:ticketId/status', 'support.manage', ({ admin, params, body }) => {
    const t = ticket(params.ticketId);
    if (!t) return problem(404, 'not_found');
    if (!TICKET_STATUSES.includes(body?.status)) return validation([{ field: 'status', code: 'invalid_value', message: 'open, answered or closed' }]);
    const before = t.status;
    t.status = body.status;
    audit(admin, 'support.ticket.status', 'support_ticket', t.id, { status: before }, { status: t.status });
    return json(t);
  }),

  route('post', '/support/attachments', 'support.manage', async ({ request }) => {
    const form = await request.formData();
    const f = formFile(form.get('file'));
    if (!f) return validation([{ field: 'file', code: 'required', message: 'file required' }]);
    if (f.size > MAX_FILE) return problem(413, 'payload_too_large');
    const ct = f.type as StoredFile['contentType'];
    if (!['image/jpeg', 'image/png', 'application/pdf'].includes(ct)) return problem(422, 'unsupported_file');
    const file: MockSupportFile = {
      id: newId(),
      fileName: f.name || 'attachment',
      contentType: ct,
      size: f.size,
      createdAt: nowIso(),
      author: 'staff',
      attached: false,
    };
    s().files.push(file);
    return json(stored(file), 201);
  }),

  route<{ attachmentId: string }>('get', '/support/attachments/:attachmentId', 'support.manage', ({ params }) => {
    const f = s().files.find((x) => x.id === params.attachmentId);
    if (!f) return problem(404, 'not_found');
    return new HttpResponse(samplePayload(f.contentType), {
      headers: { 'Content-Type': f.contentType, 'Content-Disposition': `attachment; filename="${encodeURIComponent(f.fileName)}"` },
    });
  }),

  // ------------------------------------------------------- line requests
  route('get', '/line-requests', 'support.manage', ({ url }) => {
    const q = url.searchParams;
    const status = q.get('status');
    if (status && !LINE_REQUEST_STATUSES.includes(status as LineRequestStatus)) return problem(400, 'invalid_request');
    const open = q.get('open') === 'true';
    const items = s().lineRequests.filter(
      (r) =>
        (status ? r.status === status : !open || OPEN.includes(r.status)) &&
        (!q.get('kind') || r.kind === q.get('kind')) &&
        (!q.get('tenantId') || r.tenantId === q.get('tenantId')),
    );
    return json(paginate(items, url));
  }),

  route<{ lineRequestId: string }>('get', '/line-requests/:lineRequestId', 'support.manage', ({ params }) => {
    const r = request(params.lineRequestId);
    return r ? json(r) : problem(404, 'not_found');
  }),

  route<{ lineRequestId: string }, LineRequestUpdate>('patch', '/line-requests/:lineRequestId', 'support.manage', ({ admin, params, body }) => {
    const r = request(params.lineRequestId);
    if (!r) return problem(404, 'not_found');
    if (!OPEN.includes(r.status)) return problem(409, 'request_closed');
    const next: LineRequest = { ...r, checklist: r.checklist.map((i) => ({ ...i })) };
    if (body.adminNote !== undefined) {
      next.adminNote = body.adminNote?.trim() || null;
      if ((next.adminNote ?? '').length > 1000) return validation([{ field: 'adminNote', code: 'too_long', message: 'at most 1000 characters' }]);
    }
    if (body.checklist !== undefined) {
      const seen = new Set<string>();
      for (const [i, item] of body.checklist.entries()) {
        if (!CHECKLIST_KEYS.includes(item.key) || seen.has(item.key))
          return validation([{ field: `checklist.${i}.key`, code: 'invalid_value', message: 'unknown or repeated checklist key' }]);
        seen.add(item.key);
      }
      next.checklist = body.checklist.map((i) => ({ key: i.key, done: !!i.done }));
    }
    if (body.status !== undefined) {
      if (!LINE_REQUEST_STATUSES.includes(body.status) || (body.status as LineRequestStatus) === 'canceled')
        return validation([{ field: 'status', code: 'invalid_value', message: 'staff may not set this status' }]);
      if (body.status === 'rejected' && (next.adminNote ?? '').length < 3) {
        return problem(422, 'note_required', { errors: [{ field: 'adminNote', code: 'note_required', message: 'explain the rejection' }] });
      }
      next.status = body.status;
    }
    next.updatedAt = nowIso();
    const before = { status: r.status, adminNote: r.adminNote, checklist: r.checklist };
    Object.assign(r, next);
    audit(admin, 'line_request.update', 'line_request', r.id, before, { status: r.status, adminNote: r.adminNote, checklist: r.checklist });
    return json(r);
  }),
];
