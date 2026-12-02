/**
 * Support: tickets with a conversation, attachments (JPEG/PNG/PDF up to
 * 10 MB, kept in memory for download), reply (reopens an answered ticket),
 * close, and at most 5 new tickets an hour (429). A support agent answers a
 * new ticket or reply after ~6 seconds, so the conversation feels alive.
 */
import type { StoredFile, Ticket, TicketCreate, TicketDetail, TicketMessage, TicketReply, ProblemFieldError, TicketCategory } from '@/api/generated/model';
import { HttpResponse } from 'msw';
import { db, newId, nowIso, scoped, strip, type MockDb, type MockTicket } from '../db';
import { json, notFound, paginate, problem, route, validation } from '../http';

const MAX_FILE = 10 * 1024 * 1024;
const TYPES = ['image/jpeg', 'image/png', 'application/pdf'] as const;
const CATEGORIES: TicketCategory[] = ['technical', 'billing', 'kyc', 'lines', 'other'];
const STAFF = 'پشتیبانی تکما';

interface Upload {
  db: MockDb;
  accountId: string;
  file: StoredFile;
  blob: Blob;
}
const uploads = new Map<string, Upload>();
const answers = new Map<MockTicket, { db: MockDb; at: number }>();

const REPLIES: Record<TicketCategory, string> = {
  technical: 'سلام، درخواست شما به تیم فنی ارجاع شد. نتیجه بررسی را همین‌جا اطلاع می‌دهیم.',
  billing: 'سلام، درخواست مالی شما ثبت شد و تا پایان روز کاری بررسی می‌شود.',
  kyc: 'سلام، مدارک شما در صف بررسی است. معمولاً کمتر از یک روز کاری طول می‌کشد.',
  lines: 'سلام، درخواست شما برای کارشناس خطوط ارسال شد.',
  other: 'سلام، پیام شما دریافت شد. به‌زودی پاسخ می‌دهیم.',
};

function answerDue(now = Date.now()) {
  for (const [t, a] of answers) {
    if (a.db !== db) {
      answers.delete(t);
      continue;
    }
    if (a.at > now || t.status === 'closed') {
      if (t.status === 'closed') answers.delete(t);
      continue;
    }
    answers.delete(t);
    const at = new Date(a.at).toISOString().replace(/\.\d{3}Z$/, 'Z');
    t.messages.push({ id: newId(), author: 'staff', authorName: STAFF, body: REPLIES[t.category], attachments: [], createdAt: at });
    t.status = 'answered';
    t.lastMessageAt = at;
  }
}

function takeAttachments(accountId: string, ids: string[] | undefined, errors: ProblemFieldError[]): StoredFile[] {
  if (!ids?.length) return [];
  if (ids.length > 5) errors.push({ field: 'attachmentIds', code: 'too_long', message: 'at most 5' });
  return ids.flatMap((id, i) => {
    const u = uploads.get(id);
    if (!u || u.db !== db || u.accountId !== accountId) {
      errors.push({ field: `attachmentIds[${i}]`, code: 'invalid_value', message: 'unknown attachment' });
      return [];
    }
    return [u.file];
  });
}

const view = (t: MockTicket): TicketDetail => strip(t);

export const supportHandlers = [
  route('get', '/tickets', 'support.use', ({ account, url }) => {
    answerDue();
    const status = url.searchParams.get('status');
    const items = scoped(db.tickets, account.id)
      .filter((t) => !status || t.status === status)
      .sort((a, b) => b.lastMessageAt.localeCompare(a.lastMessageAt))
      .map((t) => strip(t, 'messages'));
    return json(paginate(items, url));
  }),

  route<TicketCreate>('post', '/tickets', 'support.use', ({ account, user, body }) => {
    const hourAgo = new Date(Date.now() - 3_600_000).toISOString();
    if (scoped(db.tickets, account.id).filter((t) => t.createdAt >= hourAgo).length >= 5) {
      return problem(429, 'rate_limited', { headers: { 'Retry-After': '600' } });
    }
    const errors: ProblemFieldError[] = [];
    const subject = (body?.subject ?? '').trim();
    const text = (body?.body ?? '').trim();
    if (subject.length < 3 || subject.length > 150) errors.push({ field: 'subject', code: subject.length < 3 ? 'too_short' : 'too_long', message: '3 to 150' });
    if (!CATEGORIES.includes(body?.category)) errors.push({ field: 'category', code: 'invalid_value', message: 'unknown category' });
    if (text.length < 3 || text.length > 5000) errors.push({ field: 'body', code: text.length < 3 ? 'too_short' : 'too_long', message: '3 to 5000' });
    const attachments = takeAttachments(account.id, body?.attachmentIds, errors);
    if (errors.length) return validation(errors);
    const at = nowIso();
    const numbers = db.tickets.map((t) => t.number);
    const t: MockTicket = {
      id: newId(),
      accountId: account.id,
      number: (numbers.length ? Math.max(...numbers) : 1000) + 7,
      subject,
      category: body.category,
      status: 'open',
      createdAt: at,
      lastMessageAt: at,
      messages: [{ id: newId(), author: 'customer', authorName: user.name, body: text, attachments, createdAt: at }],
    };
    db.tickets.unshift(t);
    answers.set(t, { db, at: Date.now() + 6_000 });
    return json<TicketDetail>(view(t), 201);
  }),

  route('post', '/tickets/attachments', 'support.use', async ({ account, request }) => {
    let form: FormData;
    try {
      form = await request.formData();
    } catch {
      return problem(400, 'invalid_request');
    }
    const file = form.get('file');
    if (!(file instanceof Blob)) return validation([{ field: 'file', code: 'required', message: 'file is required' }]);
    if (file.size > MAX_FILE) return problem(413, 'payload_too_large');
    const name = (file as File).name || 'attachment';
    const type = (TYPES as readonly string[]).includes(file.type)
      ? (file.type as StoredFile['contentType'])
      : /\.pdf$/i.test(name)
        ? 'application/pdf'
        : /\.png$/i.test(name)
          ? 'image/png'
          : /\.jpe?g$/i.test(name)
            ? 'image/jpeg'
            : null;
    if (!type) return problem(422, 'unsupported_file');
    const stored: StoredFile = { id: newId(), fileName: name, contentType: type, size: file.size, createdAt: nowIso() };
    uploads.set(stored.id, { db, accountId: account.id, file: stored, blob: file });
    return json<StoredFile>(stored, 201);
  }),

  route<unknown, { attachmentId: string }>('get', '/tickets/attachments/:attachmentId', 'support.use', ({ account, params }) => {
    const u = uploads.get(params.attachmentId);
    if (!u || u.db !== db || u.accountId !== account.id) return notFound();
    return new HttpResponse(u.blob, {
      headers: { 'Content-Type': u.file.contentType, 'Content-Disposition': `attachment; filename="${encodeURIComponent(u.file.fileName)}"` },
    });
  }),

  route<unknown, { ticketId: string }>('get', '/tickets/:ticketId', 'support.use', ({ account, params }) => {
    answerDue();
    const t = scoped(db.tickets, account.id).find((x) => x.id === params.ticketId);
    return t ? json<TicketDetail>(view(t)) : notFound();
  }),

  route<TicketReply, { ticketId: string }>('post', '/tickets/:ticketId/messages', 'support.use', ({ account, user, params, body }) => {
    answerDue();
    const t = scoped(db.tickets, account.id).find((x) => x.id === params.ticketId);
    if (!t) return notFound();
    if (t.status === 'closed') return problem(409, 'ticket_closed');
    const errors: ProblemFieldError[] = [];
    const text = (body?.body ?? '').trim();
    if (!text || text.length > 5000) errors.push({ field: 'body', code: text ? 'too_long' : 'required', message: '1 to 5000' });
    const attachments = takeAttachments(account.id, body?.attachmentIds, errors);
    if (errors.length) return validation(errors);
    const at = nowIso();
    const m: TicketMessage = { id: newId(), author: 'customer', authorName: user.name, body: text, attachments, createdAt: at };
    t.messages.push(m);
    t.status = 'open';
    t.lastMessageAt = at;
    answers.set(t, { db, at: Date.now() + 6_000 });
    return json<TicketDetail>(view(t), 201);
  }),

  route<unknown, { ticketId: string }>('post', '/tickets/:ticketId/close', 'support.use', ({ account, params }) => {
    const t = scoped(db.tickets, account.id).find((x) => x.id === params.ticketId);
    if (!t) return notFound();
    t.status = 'closed' satisfies Ticket['status'];
    answers.delete(t);
    return json<TicketDetail>(view(t));
  }),
];
