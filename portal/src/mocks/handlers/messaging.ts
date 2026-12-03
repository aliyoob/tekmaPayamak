/**
 * Messaging: quote and send (the panel intake), OTP test, reports (messages,
 * requests, inbound, CSV export), cancel and templates.
 *
 * Like the backend: exactly one audience (numbers, groups with `{name}` and
 * custom-field placeholders, or P2P), invalid/duplicate/opted-out recipients
 * skipped and listed, parts by encoding (UCS-2 70/67, GSM-7 160/153), price
 * = net per part by line class + 10% VAT + 40 rial levy per part (0 in
 * sandbox), Idempotency-Key replay, more than 5000 recipients split into
 * several requests. Sends move ACCEPTED → SUBMITTED → SENT_TO_OPERATOR →
 * DELIVERED (a few UNDELIVERED) over a few seconds; the progression is
 * applied lazily whenever a messaging operation runs. Templates submitted
 * here are reviewed after ~8 seconds (a body with «تخفیف» is rejected).
 */
import type {
  Line,
  LineClass,
  MessageDetail,
  MessageRequest,
  MessageStatus,
  OtpTestRequest,
  ProblemFieldError,
  RecipientIssue,
  SmsQuote,
  SmsSendRequest,
  SmsSendResult,
  SmsWarning,
  Template,
  TemplateCreate,
} from '@/api/generated/model';
import { fillPlaceholders, hasLink, hasOptOut, smsInfo } from '@/features/send/sms';
import { fillTemplate, paramsProblem, templateParams } from '@/features/templates/params';
import { HttpResponse } from 'msw';
import { db, newId, nowIso, scoped, strip, type MockAccount, type MockDb, type MockMessage, type Scoped } from '../db';
import { bounded, canonicalMobile, inRange, json, notFound, paginate, problem, route, validation } from '../http';

// ------------------------------------------------------------------ pricing

/** Net rial per part by line class (the mock price list in ./wallet.ts). */
const UNIT_NET: Record<LineClass, number> = { advertising: 1_040, service: 1_160, otp: 1_250 };
const VAT_RATE = 0.1;
const LEVY_PER_PART = 40;
const MAX_PER_REQUEST = 5_000;
const MAX_RECIPIENTS = 50_000;
/** Advertising lines send between 08:00 and 21:00 Tehran. */
const AD_WINDOW = { from: 8 * 60, to: 21 * 60 };

export function priceOf(parts: number, lineClass: LineClass) {
  const net = parts * UNIT_NET[lineClass];
  const vat = Math.round(net * VAT_RATE);
  const levy = parts * LEVY_PER_PART;
  return { net, vat, levy, total: net + vat + levy };
}

const OPERATOR_PREFIX: Record<string, MockMessage['operator']> = { '91': 'mci', '99': 'mci', '93': 'irancell', '90': 'irancell', '92': 'rightel' };
const operatorOf = (mobile: string) => OPERATOR_PREFIX[mobile.slice(2, 4)] ?? 'mvno';

function tehranMinutes(d: Date) {
  const m = (d.getUTCHours() * 60 + d.getUTCMinutes() + 210) % 1440;
  return m;
}

/** The start of the advertising window at or after `d`. */
function nextWindowOpen(d: Date): Date {
  const m = tehranMinutes(d);
  if (m >= AD_WINDOW.from && m < AD_WINDOW.to) return d;
  const wait = m < AD_WINDOW.from ? AD_WINDOW.from - m : 1440 - m + AD_WINDOW.from;
  return new Date(d.getTime() + wait * 60_000 - d.getUTCSeconds() * 1000);
}

// ------------------------------------------------------------- progression

interface Step {
  to: MessageStatus;
  at: number;
}
interface Plan {
  db: MockDb;
  request: Scoped<MessageRequest>;
  steps: Step[];
}

const plans = new Map<MockMessage, Plan>();
/** Live scheduled/deferred requests whose hold is captured when they start. */
const holds = new WeakMap<Scoped<MessageRequest>, number>();

function bump(r: Scoped<MessageRequest>, from: MessageStatus | null | undefined, to: MessageStatus) {
  const counts = r.statusCounts as Record<string, number>;
  if (from) {
    counts[from] = (counts[from] ?? 1) - 1;
    if (counts[from]! <= 0) delete counts[from];
  }
  counts[to] = (counts[to] ?? 0) + 1;
}

function setStatus(m: MockMessage, r: Scoped<MessageRequest>, to: MessageStatus, at: number) {
  const from = m.status;
  const iso = new Date(at).toISOString().replace(/\.\d{3}Z$/, 'Z');
  m.events.push({ from, to, at: iso });
  m.status = to;
  m.statusAt = iso;
  if (to === 'UNDELIVERED') m.errorCode = 'absent_subscriber';
  bump(r, from, to);
}

/** Applies every planned status change that is due. */
export function tick(now = Date.now()) {
  for (const [m, p] of plans) {
    if (p.db !== db) {
      plans.delete(m);
      continue;
    }
    while (p.steps.length && p.steps[0]!.at <= now) {
      const step = p.steps.shift()!;
      if (m.status === 'DEFERRED' || m.status === 'ACCEPTED') capture(p.request);
      setStatus(m, p.request, step.to, step.at);
    }
    if (!p.steps.length) plans.delete(m);
  }
  reviewTemplates(now);
}

function capture(r: Scoped<MessageRequest>) {
  const amount = holds.get(r);
  if (!amount) return;
  holds.delete(r);
  const account = db.accounts.find((a) => a.id === r.accountId);
  if (!account) return;
  account.held = Math.max(0, account.held - amount);
  db.ledger.unshift({
    id: newId(),
    accountId: account.id,
    account: 'held',
    amount: -amount,
    kind: 'capture',
    ref: r.id,
    memo: 'هزینه ارسال زمان‌بندی‌شده',
    createdAt: nowIso(),
  });
}

function plan(m: MockMessage, request: Scoped<MessageRequest>, start: number, sandbox: boolean) {
  const r = Math.random();
  const final: MessageStatus = sandbox || r > 0.07 ? 'DELIVERED' : r > 0.02 ? 'UNDELIVERED' : 'EXPIRED';
  const jitter = () => Math.floor(Math.random() * 900);
  plans.set(m, {
    db,
    request,
    steps: [
      { to: 'SUBMITTED', at: start + 700 + jitter() },
      { to: 'SENT_TO_OPERATOR', at: start + 2_000 + jitter() },
      { to: final, at: start + 3_500 + Math.floor(Math.random() * 4_500) },
    ],
  });
}

// ---------------------------------------------------------------- audience

interface Resolved {
  recipient: string;
  body: string;
}

interface Audience {
  items: Resolved[];
  issues: RecipientIssue[];
  /** Total recipients the caller gave (valid + skipped). */
  given: number;
}

function recipientIssue(raw: string): string {
  const d = raw.replace(/[۰-۹]/g, (c) => String('۰۱۲۳۴۵۶۷۸۹'.indexOf(c))).replace(/[\s\-()]/g, '');
  if (/^(\+|00)(?!98)\d{6,}$/.test(d)) return 'foreign';
  if (/^0[1-8]\d{9}$/.test(d) || /^98[1-8]\d{9}$/.test(d)) return 'landline';
  return 'invalid';
}

function resolveAudience(account: MockAccount, body: SmsSendRequest): Audience | Response {
  const errors: ProblemFieldError[] = [];
  const modes = [body.recipients?.length, body.groupIds?.length, body.p2p?.length].filter((n) => !!n).length;
  if (modes !== 1) {
    return validation([{ field: 'recipients', code: modes ? 'invalid_value' : 'required', message: 'exactly one of recipients, groupIds, p2p' }]);
  }
  const optedOut = new Set(
    scoped(db.contacts, account.id)
      .filter((c) => c.optedOut)
      .map((c) => c.mobile),
  );
  const seen = new Set<string>();
  const items: Resolved[] = [];
  const issues: RecipientIssue[] = [];
  const add = (index: number, raw: string, text: string) => {
    const mobile = canonicalMobile(raw);
    if (!mobile) return issues.push({ index, recipient: raw, reason: recipientIssue(raw) });
    if (seen.has(mobile)) return issues.push({ index, recipient: mobile, reason: 'duplicate' });
    seen.add(mobile);
    if (optedOut.has(mobile)) return issues.push({ index, recipient: mobile, reason: 'opted_out' });
    items.push({ recipient: mobile, body: text });
  };

  if (body.p2p?.length) {
    if (body.p2p.length > MAX_PER_REQUEST) errors.push({ field: 'p2p', code: 'too_long', message: 'at most 5000' });
    body.p2p.forEach((p, i) => {
      if (!p.body?.trim()) errors.push({ field: `p2p[${i}].body`, code: 'required', message: 'required' });
      else if (smsInfo(p.body).tooLong) errors.push({ field: `p2p[${i}].body`, code: 'too_long', message: 'more than 10 parts' });
      add(i, p.recipient ?? '', p.body ?? '');
    });
    if (errors.length) return validation(errors.slice(0, 20));
    return { items, issues, given: body.p2p.length };
  }

  const text = body.body ?? '';
  if (!text.trim()) return validation([{ field: 'body', code: 'required', message: 'body is required' }]);
  if (smsInfo(text).tooLong) return validation([{ field: 'body', code: 'too_long', message: 'more than 10 parts' }]);

  if (body.recipients?.length) {
    if (body.recipients.length > MAX_RECIPIENTS) return validation([{ field: 'recipients', code: 'too_long', message: 'at most 50000' }]);
    body.recipients.forEach((r, i) => add(i, r, text));
    return { items, issues, given: body.recipients.length };
  }

  const groups = scoped(db.groups, account.id);
  const ids = body.groupIds ?? [];
  const unknown = ids.findIndex((id) => !groups.some((g) => g.id === id));
  if (unknown !== -1) return validation([{ field: `groupIds[${unknown}]`, code: 'invalid_value', message: 'unknown group' }]);
  const members = scoped(db.contacts, account.id).filter((c) => c.groupIds.some((g) => ids.includes(g)));
  members.forEach((c, i) => add(i, c.mobile, fillPlaceholders(text, { name: c.name ?? '', ...c.fields })));
  return { items, issues, given: members.length };
}

function resolveLine(account: MockAccount, sender: string | undefined): Scoped<Line> | Response {
  const lines = scoped(db.lines, account.id).filter((l) => l.status === 'active' && l.type === 'sms');
  const line = sender ? lines.find((l) => l.number === sender) : (lines.find((l) => l.isDefault) ?? lines[0]);
  return line ?? problem(422, 'line_not_allowed');
}

function checkSendAt(sendAt: string | undefined): Date | null | Response {
  if (!sendAt) return null;
  const d = new Date(sendAt);
  const now = Date.now();
  if (Number.isNaN(d.getTime())) return validation([{ field: 'sendAt', code: 'invalid_format', message: 'date-time' }]);
  if (d.getTime() <= now) return null; // past = now, as the Public API
  if (d.getTime() > now + 30 * 86_400_000) return validation([{ field: 'sendAt', code: 'out_of_range', message: 'at most 30 days ahead' }]);
  return d;
}

interface Prepared {
  line: Scoped<Line>;
  audience: Audience;
  sendAt: Date | null;
  quote: SmsQuote;
}

function prepare(account: MockAccount, body: SmsSendRequest): Prepared | Response {
  const line = resolveLine(account, body.sender);
  if (line instanceof Response) return line;
  const audience = resolveAudience(account, body);
  if (audience instanceof Response) return audience;
  const sendAt = checkSendAt(body.sendAt);
  if (sendAt instanceof Response) return sendAt;
  const sandbox = !!body.sandbox;

  let parts = 0;
  let longest = '';
  let longestParts = -1;
  for (const it of audience.items) {
    const info = smsInfo(it.body);
    parts += info.parts;
    if (info.parts > longestParts || (info.parts === longestParts && it.body.length > longest.length)) {
      longest = it.body;
      longestParts = info.parts;
    }
  }
  if (!audience.items.length) longest = body.body ?? body.p2p?.[0]?.body ?? '';
  const li = smsInfo(longest);
  const price = sandbox ? { net: 0, vat: 0, levy: 0, total: 0 } : priceOf(parts, line.class);
  const start = sendAt ?? new Date();
  const bodies = audience.items.length ? audience.items.map((i) => i.body) : [longest];
  const warnings: SmsWarning[] = [];
  if (line.class === 'advertising' && nextWindowOpen(start).getTime() !== start.getTime()) warnings.push('advertising_window');
  if (line.class === 'advertising' && bodies.some((b) => !hasOptOut(b))) warnings.push('opt_out_missing');
  if (bodies.some(hasLink)) warnings.push('links');
  if (sendAt) warnings.push('scheduled');
  if (sandbox) warnings.push('sandbox');
  else if (price.total > 0 && account.available - price.total < price.total) warnings.push('low_balance');

  const quote: SmsQuote = {
    recipients: audience.items.length,
    issues: audience.issues.slice(0, 100),
    issuesTotal: audience.issues.length,
    parts,
    partsPerMessage: li.parts,
    encoding: li.encoding,
    characters: li.characters,
    net: price.net,
    vat: price.vat,
    levy: price.levy,
    total: price.total,
    balance: account.available,
    sufficient: sandbox || price.total <= account.available,
    sender: line.number,
    lineClass: line.class,
    warnings,
  };
  return { line, audience, sendAt, quote };
}

// ------------------------------------------------------------------- send

const idempotency = new Map<string, { db: MockDb; hash: string; result: SmsSendResult }>();

function createSend(account: MockAccount, p: Prepared, sandbox: boolean, kind: MessageRequest['kind'] = 'sms'): SmsSendResult {
  const now = Date.now();
  const deferredUntil = p.line.class === 'advertising' ? nextWindowOpen(p.sendAt ?? new Date(now)) : (p.sendAt ?? new Date(now));
  const start = Math.max(deferredUntil.getTime(), now);
  const waiting = start > now;
  const initial: MessageStatus = waiting ? 'DEFERRED' : 'ACCEPTED';
  const createdAt = nowIso();
  const requestIds: string[] = [];
  let totalParts = 0;
  let totalPrice = 0;
  const { items, issues } = p.audience;

  for (let offset = 0; offset < Math.max(items.length, 1); offset += MAX_PER_REQUEST) {
    const chunk = items.slice(offset, offset + MAX_PER_REQUEST);
    const rejected = offset === 0 ? issues.length : 0;
    const request: Scoped<MessageRequest> = {
      id: newId(),
      accountId: account.id,
      kind,
      source: 'panel',
      sender: p.line.number,
      bodyPreview: (chunk[0]?.body ?? '').slice(0, 120),
      recipients: chunk.length + rejected,
      rejected,
      statusCounts: {},
      totalPrice: 0,
      sandbox,
      sendAt: p.sendAt ? p.sendAt.toISOString().replace(/\.\d{3}Z$/, 'Z') : null,
      canceledAt: null,
      createdAt,
    };
    let requestPrice = 0;
    for (const it of chunk) {
      const info = smsInfo(it.body);
      const price = sandbox ? 0 : priceOf(info.parts, p.line.class).total;
      totalParts += info.parts;
      requestPrice += price;
      const m: MockMessage = {
        id: newId(),
        accountId: account.id,
        requestId: request.id,
        recipient: it.recipient,
        sender: p.line.number,
        operator: operatorOf(it.recipient),
        status: initial,
        parts: info.parts,
        price,
        sandbox,
        errorCode: null,
        statusAt: createdAt,
        createdAt,
        body: it.body,
        events: [{ from: null, to: 'ACCEPTED', at: createdAt }],
      };
      if (waiting) m.events.push({ from: 'ACCEPTED', to: 'DEFERRED', at: createdAt });
      bump(request, null, initial);
      db.messages.unshift(m);
      plan(m, request, start, sandbox);
    }
    request.totalPrice = requestPrice;
    totalPrice += requestPrice;
    if (!sandbox && requestPrice > 0) {
      account.available -= requestPrice;
      if (waiting) {
        account.held += requestPrice;
        holds.set(request, requestPrice);
        db.ledger.unshift(
          {
            id: newId(),
            accountId: account.id,
            account: 'available',
            amount: -requestPrice,
            kind: 'hold',
            ref: request.id,
            memo: 'رزرو ارسال زمان‌بندی‌شده',
            createdAt,
          },
          {
            id: newId(),
            accountId: account.id,
            account: 'held',
            amount: requestPrice,
            kind: 'hold',
            ref: request.id,
            memo: 'رزرو ارسال زمان‌بندی‌شده',
            createdAt,
          },
        );
      } else {
        db.ledger.unshift({
          id: newId(),
          accountId: account.id,
          account: 'available',
          amount: -requestPrice,
          kind: 'capture',
          ref: request.id,
          memo: kind === 'otp' ? 'هزینه کد تأیید' : 'هزینه ارسال پیامک',
          createdAt,
        });
      }
    }
    db.requests.unshift(request);
    requestIds.push(request.id);
    if (!chunk.length) break;
  }

  return {
    requestIds,
    accepted: items.length,
    rejected: issues.length,
    totalParts,
    totalPrice,
    status: p.sendAt ? 'scheduled' : waiting ? 'deferred' : 'queued',
    sendAt: p.sendAt ? p.sendAt.toISOString().replace(/\.\d{3}Z$/, 'Z') : null,
    sandbox,
  };
}

function liveGate(account: MockAccount): Response | null {
  if (account.kycLevel < 1) return problem(409, 'kyc_required');
  if (account.status !== 'active' || !account.canSend) return problem(409, 'tenant_inactive');
  return null;
}

// --------------------------------------------------------------- templates

const reviews = new Map<Scoped<Template>, { db: MockDb; at: number }>();

function reviewTemplates(now: number) {
  for (const [t, r] of reviews) {
    if (r.db !== db) {
      reviews.delete(t);
      continue;
    }
    if (r.at > now) continue;
    reviews.delete(t);
    if (/تخفیف|حراج/.test(t.body)) {
      t.status = 'rejected';
      t.reviewNote = 'متن تبلیغاتی در الگو مجاز نیست.';
    } else {
      t.status = 'approved';
    }
  }
}

// --------------------------------------------------------------------- CSV

const NOT_SENT: MessageStatus[] = ['ACCEPTED', 'DEFERRED', 'QUEUED'];

function csv(rows: (string | number | boolean | null | undefined)[][]) {
  const cell = (v: string | number | boolean | null | undefined) => {
    const s = v === null || v === undefined ? '' : String(v);
    return /[",\n]/.test(s) ? `"${s.replaceAll('"', '""')}"` : s;
  };
  return `﻿${rows.map((r) => r.map(cell).join(',')).join('\r\n')}\r\n`;
}

function filterMessages(accountId: string, url: URL) {
  const q = url.searchParams;
  const recipient = (q.get('recipient') ?? '').replace(/[۰-۹]/g, (c) => String('۰۱۲۳۴۵۶۷۸۹'.indexOf(c))).replace(/\D/g, '');
  const needle = recipient.startsWith('0') ? `98${recipient.slice(1)}` : recipient;
  return scoped(db.messages, accountId)
    .filter((m) => inRange(m.createdAt, url))
    .filter((m) => !q.get('status') || m.status === q.get('status'))
    .filter((m) => !q.get('requestId') || m.requestId === q.get('requestId'))
    .filter((m) => !q.get('sandbox') || String(m.sandbox) === q.get('sandbox'))
    .filter((m) => !needle || m.recipient.includes(needle));
}

// ----------------------------------------------------------------- handlers

export const messagingHandlers = [
  route<SmsSendRequest>('post', '/sms/quote', 'messages.send', ({ account, body }) => {
    tick();
    const p = prepare(account, body ?? {});
    if (p instanceof Response) return p;
    return json<SmsQuote>(p.quote);
  }),

  route<SmsSendRequest>('post', '/sms/send', 'messages.send', ({ account, body, request }) => {
    tick();
    const key = request.headers.get('Idempotency-Key');
    if (!key || key.length < 8) return problem(400, 'invalid_request', { errors: [{ field: 'Idempotency-Key', code: 'required', message: 'required' }] });
    const input = body ?? {};
    const hash = JSON.stringify(input);
    const seen = idempotency.get(`${account.id}:${key}`);
    if (seen && seen.db === db) {
      return seen.hash === hash ? json<SmsSendResult>(seen.result, 201) : problem(422, 'idempotency_key_reused');
    }
    const sandbox = !!input.sandbox;
    if (!sandbox) {
      const gate = liveGate(account);
      if (gate) return gate;
    }
    const p = prepare(account, input);
    if (p instanceof Response) return p;
    if (!p.audience.items.length) return problem(422, 'invalid_recipients');
    if (!p.quote.sufficient) return problem(422, 'insufficient_funds');
    const result = createSend(account, p, sandbox, input.p2p?.length ? 'p2p' : 'sms');
    idempotency.set(`${account.id}:${key}`, { db, hash, result });
    return json<SmsSendResult>(result, 201);
  }),

  route<OtpTestRequest>('post', '/sms/otp-test', 'templates.manage', ({ account, user, body }) => {
    tick();
    const t = scoped(db.templates, account.id).find((x) => x.id === body?.templateId);
    if (!t) return validation([{ field: 'templateId', code: 'invalid_value', message: 'unknown template' }]);
    if (t.status !== 'approved') return problem(422, 'template_not_approved');
    const params = body.params ?? [];
    if (params.length !== t.paramCount || params.some((p) => !p.trim())) return problem(422, 'template_params');
    const sandbox = !!body.sandbox;
    if (!sandbox) {
      const gate = liveGate(account);
      if (gate) return gate;
    }
    const lines = scoped(db.lines, account.id).filter((l) => l.status === 'active');
    const line = lines.find((l) => l.class === 'otp') ?? lines.find((l) => l.isDefault) ?? lines[0];
    if (!line) return problem(422, 'line_not_allowed');
    const text = fillTemplate(t.body, params);
    const p = prepare(account, { sender: line.number, recipients: [user.mobile], body: text, sandbox });
    if (p instanceof Response) return p;
    if (!p.quote.sufficient) return problem(422, 'insufficient_funds');
    return json<SmsSendResult>(createSend(account, p, sandbox, 'otp'), 201);
  }),

  route('get', '/messages', 'messages.read', ({ account, url }) => {
    tick();
    return json(
      paginate(
        filterMessages(account.id, url).map((m) => strip(m, 'body', 'events')),
        url,
      ),
    );
  }),

  route('get', '/messages/export', 'messages.read', ({ account, url }) => {
    tick();
    const rows = filterMessages(account.id, url)
      .slice(0, 50_000)
      .map((m) => [m.id, m.requestId, m.recipient, m.sender, m.operator, m.status, m.parts, m.price, m.sandbox, m.errorCode, m.createdAt, m.statusAt]);
    const body = csv([
      ['id', 'requestId', 'recipient', 'sender', 'operator', 'status', 'parts', 'priceRial', 'sandbox', 'errorCode', 'createdAt', 'statusAt'],
      ...rows,
    ]);
    return new HttpResponse(body, {
      headers: { 'Content-Type': 'text/csv; charset=utf-8', 'Content-Disposition': 'attachment; filename="messages.csv"' },
    });
  }),

  route<unknown, { messageId: string }>('get', '/messages/:messageId', 'messages.read', ({ account, params }) => {
    tick();
    const m = scoped(db.messages, account.id).find((x) => x.id === params.messageId);
    return m ? json<MessageDetail>(strip(m)) : notFound();
  }),

  route('get', '/message-requests', 'messages.read', ({ account, url }) => {
    tick();
    return json(
      paginate(
        scoped(db.requests, account.id)
          .filter((r) => inRange(r.createdAt, url))
          .map((r) => strip(r)),
        url,
      ),
    );
  }),

  route<unknown, { requestId: string }>('get', '/message-requests/:requestId', 'messages.read', ({ account, params }) => {
    tick();
    const r = scoped(db.requests, account.id).find((x) => x.id === params.requestId);
    return r ? json<MessageRequest>(strip(r)) : notFound();
  }),

  route<unknown, { requestId: string }>('post', '/message-requests/:requestId/cancel', 'messages.send', ({ account, params }) => {
    tick();
    const r = scoped(db.requests, account.id).find((x) => x.id === params.requestId);
    if (!r) return notFound();
    const counts = r.statusCounts as Record<string, number>;
    const waiting = NOT_SENT.reduce((n, s) => n + (counts[s] ?? 0), 0);
    if (!waiting || r.canceledAt) return problem(409, 'not_cancelable');
    const at = Date.now();
    const own = db.messages.filter((m) => m.requestId === r.id);
    let canceled = 0;
    for (const m of own) {
      if (!NOT_SENT.includes(m.status)) continue;
      plans.delete(m);
      setStatus(m, r, 'CANCELED', at);
      canceled += 1;
    }
    // Seeded requests carry counts without every message: cancel the rest by count.
    for (const s of NOT_SENT) {
      const left = counts[s] ?? 0;
      if (!left) continue;
      delete counts[s];
      counts.CANCELED = (counts.CANCELED ?? 0) + left;
      canceled += left;
    }
    r.canceledAt = new Date(at).toISOString().replace(/\.\d{3}Z$/, 'Z');
    const accepted = Math.max(1, r.recipients - r.rejected);
    const refund = r.sandbox ? 0 : Math.round(((r.totalPrice ?? 0) * canceled) / accepted);
    if (refund > 0) {
      const held = holds.get(r) ?? (r.sendAt ? Math.min(refund, account.held) : 0);
      holds.delete(r);
      if (held > 0) {
        account.held = Math.max(0, account.held - held);
        db.ledger.unshift({
          id: newId(),
          accountId: account.id,
          account: 'held',
          amount: -held,
          kind: 'release',
          ref: r.id,
          memo: 'لغو ارسال زمان‌بندی‌شده',
          createdAt: r.canceledAt,
        });
      }
      account.available += refund;
      db.ledger.unshift({
        id: newId(),
        accountId: account.id,
        account: 'available',
        amount: refund,
        kind: 'release',
        ref: r.id,
        memo: 'بازگشت هزینه پیام‌های لغوشده',
        createdAt: r.canceledAt,
      });
      r.totalPrice = Math.max(0, (r.totalPrice ?? 0) - refund);
    }
    return json<MessageRequest>(strip(r));
  }),

  route('get', '/inbound', 'messages.read', ({ account, url }) => {
    const line = url.searchParams.get('line');
    return json(
      paginate(
        scoped(db.inbound, account.id)
          .filter((i) => (!line || i.line === line) && inRange(i.receivedAt, url))
          .map((i) => strip(i)),
        url,
      ),
    );
  }),

  route('get', '/templates', 'messages.read', ({ account }) => {
    tick();
    return json(
      bounded(
        scoped(db.templates, account.id)
          .sort((a, b) => b.createdAt.localeCompare(a.createdAt))
          .map((t) => strip(t)),
      ),
    );
  }),

  route<TemplateCreate>('post', '/templates', 'templates.manage', ({ account, body }) => {
    const errors: ProblemFieldError[] = [];
    const text = (body?.body ?? '').trim();
    if (body?.kind !== 'otp' && body?.kind !== 'text') errors.push({ field: 'kind', code: 'invalid_value', message: 'otp or text' });
    if (text.length < 3) errors.push({ field: 'body', code: text ? 'too_short' : 'required', message: 'at least 3 characters' });
    else if (text.length > 1000) errors.push({ field: 'body', code: 'too_long', message: 'at most 1000 characters' });
    else if (paramsProblem(text)) errors.push({ field: 'body', code: 'invalid_format', message: 'params must be {0}…{n} without gaps' });
    else if (body.kind === 'otp' && !templateParams(text).length) errors.push({ field: 'body', code: 'invalid_format', message: 'an OTP template needs {0}' });
    if ((body?.title ?? '').length > 100) errors.push({ field: 'title', code: 'too_long', message: 'at most 100 characters' });
    if (errors.length) return validation(errors);
    const t: Scoped<Template> = {
      id: newId(),
      accountId: account.id,
      kind: body.kind,
      title: body.title?.trim() || null,
      body: text,
      paramCount: templateParams(text).length,
      status: 'pending',
      reviewNote: null,
      createdAt: nowIso(),
    };
    db.templates.unshift(t);
    reviews.set(t, { db, at: Date.now() + 8_000 });
    return json<Template>(strip(t), 201);
  }),

  route<unknown, { templateId: string }>('get', '/templates/:templateId', 'messages.read', ({ account, params }) => {
    tick();
    const t = scoped(db.templates, account.id).find((x) => x.id === params.templateId);
    return t ? json<Template>(strip(t)) : notFound();
  }),
];
