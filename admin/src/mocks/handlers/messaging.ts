/**
 * Stateful mock of messaging.yaml (messages, requests, AMBIGUOUS queue,
 * inbound, blacklist/opt-outs, content rules, routing, webhooks) with the
 * error codes the real service answers.
 */
import type {
  AdminMessage,
  AdminMessageRequest,
  AmbiguousResolution,
  BlacklistCreate,
  CircuitReset,
  ContentRule,
  ContentRuleCreate,
  ContentRuleUpdate,
  MessageStatus,
  OptoutCreate,
  RoutingRule,
  RoutingRuleCreate,
  RoutingRuleUpdate,
  WebhookDelivery,
  WebhookEndpoint,
  WebhookEndpointCreate,
  WebhookEndpointUpdate,
  WebhookEvent,
} from '@/api/messaging/model';
import { normalizeMobile } from '@/lib/format';
import { db, newId, nowIso } from '../db';
import type { MockMessage } from '../messaging-seed';
import { applyPatch, audit, bounded, json, noContent, paginate, problem, route, validation } from '../http';

const m = () => db.messaging;

/** The public message shape (without body and timeline). */
function toMessage(msg: MockMessage): AdminMessage {
  const { body: _body, events: _events, ...rest } = msg;
  return rest;
}

function withCounts(r: Omit<AdminMessageRequest, 'statusCounts'>): AdminMessageRequest {
  const statusCounts: Record<string, number> = {};
  for (const msg of m().messages) if (msg.requestId === r.id) statusCounts[msg.status] = (statusCounts[msg.status] ?? 0) + 1;
  return { ...r, statusCounts };
}

function inRange(value: string, url: URL) {
  const from = url.searchParams.get('from');
  const to = url.searchParams.get('to');
  const t = Date.parse(value);
  return (!from || t >= Date.parse(from)) && (!to || t < Date.parse(to));
}

/** Any accepted phone form → canonical, or the raw value (matches nothing). */
const phone = (v: string | null) => (v ? (normalizeMobile(v) ?? v) : null);

function transition(msg: MockMessage, to: MessageStatus, source: string, detail: string | null) {
  const at = nowIso();
  msg.events.push({ id: m().eventSeq++, fromStatus: msg.status, toStatus: to, source, rawCode: null, detail, at });
  msg.status = to;
  msg.statusAt = at;
}

const WEBHOOK_EVENTS: WebhookEvent[] = ['message.status_changed', 'inbound.received'];

function webhookUrlProblem(url: unknown) {
  if (typeof url !== 'string' || url.length > 2000) return problem(422, 'invalid_url');
  try {
    const u = new URL(url);
    if (u.protocol !== 'https:' || /^(localhost|127\.|10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)/.test(u.hostname)) return problem(422, 'invalid_url');
  } catch {
    return problem(422, 'invalid_url');
  }
  return null;
}

function eventsProblem(events: unknown) {
  if (!Array.isArray(events) || events.length === 0 || events.some((e) => !WEBHOOK_EVENTS.includes(e as WebhookEvent))) return problem(422, 'invalid_events');
  return null;
}

const secret = () => `whsec_${newId().replaceAll('-', '')}`;

function contentRuleErrors(body: Partial<ContentRuleCreate>, partial: boolean) {
  const errors = [];
  if ((!partial || body.name !== undefined) && (!body.name || body.name.trim().length === 0))
    errors.push({ field: 'name', code: 'required', message: 'required' });
  if ((!partial || body.pattern !== undefined) && (!body.pattern || body.pattern.length === 0))
    errors.push({ field: 'pattern', code: 'required', message: 'required' });
  return errors;
}

/** Go RE2 is close enough to JS for the mock, after dropping inline flags. */
function regexCompiles(pattern: string) {
  try {
    new RegExp(pattern.replace(/^\(\?[imsU]+\)/, ''));
    return true;
  } catch {
    return false;
  }
}

function routingRuleProblem(body: Partial<RoutingRuleCreate>, partial: boolean) {
  const errors = [];
  if ((!partial || body.name !== undefined) && (!body.name || !body.name.trim())) errors.push({ field: 'name', code: 'required', message: 'required' });
  if ((!partial || body.priority !== undefined) && (typeof body.priority !== 'number' || body.priority < 0 || body.priority > 10000))
    errors.push({ field: 'priority', code: 'out_of_range', message: '0..10000' });
  if ((!partial || body.accountIds !== undefined) && (!Array.isArray(body.accountIds) || body.accountIds.length === 0))
    errors.push({ field: 'accountIds', code: 'too_few_items', message: 'min 1' });
  if (errors.length) return validation(errors);
  if (body.accountIds?.some((id) => !db.providerAccounts.some((a) => a.id === id))) return problem(422, 'unknown_account');
  return null;
}

export const messagingHandlers = [
  // ------------------------------------------------------------ messages
  route('get', '/messages', 'messages.read', ({ url }) => {
    const q = url.searchParams;
    const recipient = phone(q.get('recipient'));
    const items = m().messages.filter(
      (msg) =>
        (!q.get('tenantId') || msg.tenantId === q.get('tenantId')) &&
        (!q.get('requestId') || msg.requestId === q.get('requestId')) &&
        (!recipient || msg.recipient === recipient) &&
        (!q.get('status') || msg.status === q.get('status')) &&
        (!q.get('accountId') || msg.accountId === q.get('accountId')) &&
        inRange(msg.createdAt, url),
    );
    const page = paginate(items, url);
    return json({ ...page, items: page.items.map(toMessage) });
  }),

  route<{ messageId: string }>('get', '/messages/:messageId', 'messages.read', ({ params }) => {
    const msg = m().messages.find((x) => x.id === params.messageId);
    if (!msg) return problem(404, 'not_found');
    return json({ message: toMessage(msg), body: msg.body, events: [...msg.events] });
  }),

  route<{ messageId: string }, AmbiguousResolution>('post', '/messages/:messageId/resolve', 'messages.manage', ({ params, body, admin }) => {
    const msg = m().messages.find((x) => x.id === params.messageId);
    if (!msg) return problem(404, 'not_found');
    if (!body || !['failed', 'resend', 'sent'].includes(body.decision)) {
      return validation([{ field: 'decision', code: 'invalid_value', message: 'failed, resend or sent' }]);
    }
    if (body.note && body.note.length > 1000) return validation([{ field: 'note', code: 'too_long', message: 'max 1000' }]);
    if (msg.status !== 'AMBIGUOUS') return problem(409, 'not_ambiguous');
    const detail = body.note?.trim() || `resolved by admin: ${body.decision}`;
    if (body.decision === 'failed') {
      transition(msg, 'FAILED', 'admin', detail);
      msg.chargeState = 'released';
      msg.finalAt = msg.statusAt;
    } else if (body.decision === 'resend') {
      transition(msg, 'QUEUED', 'admin', detail);
      msg.attempts = 0;
    } else {
      transition(msg, 'SUBMITTED', 'admin', detail);
      msg.chargeState = 'captured';
      msg.submittedAt ??= msg.statusAt;
    }
    audit(admin, 'message.resolve', 'message', msg.id, { status: 'AMBIGUOUS' }, { status: msg.status, decision: body.decision });
    return json(toMessage(msg));
  }),

  route('get', '/ambiguous-messages', 'messages.read', ({ url }) => {
    const q = url.searchParams;
    const items = m()
      .messages.filter(
        (msg) =>
          msg.status === 'AMBIGUOUS' &&
          (!q.get('tenantId') || msg.tenantId === q.get('tenantId')) &&
          (!q.get('accountId') || msg.accountId === q.get('accountId')),
      )
      .sort((a, b) => a.statusAt.localeCompare(b.statusAt));
    const page = paginate(items, url);
    return json({ ...page, items: page.items.map(toMessage) });
  }),

  route('get', '/message-requests', 'messages.read', ({ url }) => {
    const tenantId = url.searchParams.get('tenantId');
    const items = m().requests.filter((r) => (!tenantId || r.tenantId === tenantId) && inRange(r.createdAt, url));
    const page = paginate(items, url);
    return json({ ...page, items: page.items.map(withCounts) });
  }),

  route<{ requestId: string }>('get', '/message-requests/:requestId', 'messages.read', ({ params }) => {
    const r = m().requests.find((x) => x.id === params.requestId);
    return r ? json(withCounts(r)) : problem(404, 'not_found');
  }),

  route<{ requestId: string }>('post', '/message-requests/:requestId/cancel', 'messages.manage', ({ params, admin }) => {
    const r = m().requests.find((x) => x.id === params.requestId);
    if (!r) return problem(404, 'not_found');
    const own = m().messages.filter((x) => x.requestId === r.id);
    const cancelable = own.filter((x) => x.status === 'ACCEPTED' || x.status === 'QUEUED' || x.status === 'DEFERRED');
    if (cancelable.length === 0 && !own.some((x) => x.status === 'CANCELED')) return problem(409, 'not_cancelable');
    for (const msg of cancelable) {
      transition(msg, 'CANCELED', 'cancel', 'canceled by admin');
      msg.chargeState = msg.sandbox ? 'none' : 'released';
      msg.finalAt = msg.statusAt;
    }
    if (cancelable.length) {
      r.canceledAt ??= nowIso();
      audit(admin, 'message_request.cancel', 'message_request', r.id, null, { canceled: cancelable.length });
    }
    return json({ requestId: r.id, canceled: cancelable.length });
  }),

  // ------------------------------------------------------------- inbound
  route('get', '/inbound-messages', 'messages.read', ({ url }) => {
    const tenantId = url.searchParams.get('tenantId');
    const line = url.searchParams.get('line')?.trim();
    const items = m().inbound.filter((x) => (!tenantId || x.tenantId === tenantId) && (!line || x.line === line) && inRange(x.receivedAt, url));
    return json(paginate(items, url));
  }),

  // ---------------------------------------------------------- compliance
  route('get', '/blacklist', 'messages.read', ({ url }) => {
    const msisdn = phone(url.searchParams.get('msisdn'));
    return json(
      paginate(
        m().blacklist.filter((b) => !msisdn || b.msisdn === msisdn),
        url,
      ),
    );
  }),

  route<Record<string, never>, BlacklistCreate>('post', '/blacklist', 'moderation.review', ({ body, admin }) => {
    const msisdn = normalizeMobile(body?.msisdn ?? '');
    if (!msisdn) return validation([{ field: 'msisdn', code: 'invalid_number', message: 'not an Iranian mobile number' }]);
    if (body.reason && body.reason.length > 500) return validation([{ field: 'reason', code: 'too_long', message: 'max 500' }]);
    const existing = m().blacklist.find((b) => b.msisdn === msisdn);
    if (existing) return json(existing, 201);
    const entry = { msisdn, reason: body.reason?.trim() || null, source: 'admin', createdAt: nowIso() };
    m().blacklist.unshift(entry);
    audit(admin, 'blacklist.add', 'blacklist', msisdn, null, entry);
    return json(entry, 201);
  }),

  route<{ msisdn: string }>('delete', '/blacklist/:msisdn', 'moderation.review', ({ params, admin }) => {
    const msisdn = phone(decodeURIComponent(params.msisdn));
    const i = m().blacklist.findIndex((b) => b.msisdn === msisdn);
    if (i < 0) return problem(404, 'not_found');
    const [removed] = m().blacklist.splice(i, 1);
    audit(admin, 'blacklist.remove', 'blacklist', msisdn, removed, null);
    return noContent();
  }),

  route('get', '/optouts', 'messages.read', ({ url }) => {
    const tenantId = url.searchParams.get('tenantId');
    const msisdn = phone(url.searchParams.get('msisdn'));
    return json(
      paginate(
        m().optouts.filter((o) => (!tenantId || o.tenantId === tenantId) && (!msisdn || o.msisdn === msisdn)),
        url,
      ),
    );
  }),

  route<Record<string, never>, OptoutCreate>('post', '/optouts', 'moderation.review', ({ body, admin }) => {
    const errors = [];
    if (!body?.tenantId) errors.push({ field: 'tenantId', code: 'required', message: 'required' });
    const msisdn = normalizeMobile(body?.msisdn ?? '');
    if (!msisdn) errors.push({ field: 'msisdn', code: 'invalid_number', message: 'not an Iranian mobile number' });
    if (errors.length) return validation(errors);
    if (!db.tenants.some((t) => t.id === body.tenantId)) return problem(404, 'not_found', { detail: 'tenant not found' });
    const existing = m().optouts.find((o) => o.tenantId === body.tenantId && o.msisdn === msisdn);
    if (existing) return json(existing, 201);
    const entry = { tenantId: body.tenantId, msisdn: msisdn!, source: 'admin', createdAt: nowIso() };
    m().optouts.unshift(entry);
    audit(admin, 'optout.add', 'tenant', body.tenantId, null, entry);
    return json(entry, 201);
  }),

  route<{ tenantId: string; msisdn: string }>('delete', '/optouts/:tenantId/:msisdn', 'moderation.review', ({ params, admin }) => {
    const msisdn = phone(decodeURIComponent(params.msisdn));
    const i = m().optouts.findIndex((o) => o.tenantId === params.tenantId && o.msisdn === msisdn);
    if (i < 0) return problem(404, 'not_found');
    const [removed] = m().optouts.splice(i, 1);
    audit(admin, 'optout.remove', 'tenant', params.tenantId, removed, null);
    return noContent();
  }),

  route('get', '/content-rules', 'messages.read', () => json(bounded(m().contentRules))),

  route<Record<string, never>, ContentRuleCreate>('post', '/content-rules', 'moderation.review', ({ body, admin }) => {
    const errors = contentRuleErrors(body ?? {}, false);
    if (errors.length) return validation(errors);
    if (body.match === 'regex' && !regexCompiles(body.pattern)) {
      return validation([{ field: 'pattern', code: 'invalid_regex', message: 'pattern is not a valid regular expression' }]);
    }
    const now = nowIso();
    const rule: ContentRule = {
      id: newId(),
      name: body.name.trim(),
      pattern: body.pattern,
      match: body.match,
      action: body.action,
      scope: body.scope,
      enabled: body.enabled ?? true,
      createdAt: now,
      updatedAt: now,
    };
    m().contentRules.push(rule);
    audit(admin, 'content_rule.create', 'content_rule', rule.id, null, rule);
    return json(rule, 201);
  }),

  route<{ ruleId: string }, ContentRuleUpdate>('patch', '/content-rules/:ruleId', 'moderation.review', ({ params, body, admin }) => {
    const rule = m().contentRules.find((r) => r.id === params.ruleId);
    if (!rule) return problem(404, 'not_found');
    const errors = contentRuleErrors(body ?? {}, true);
    if (errors.length) return validation(errors);
    const match = body.match ?? rule.match;
    const pattern = body.pattern ?? rule.pattern;
    if (match === 'regex' && !regexCompiles(pattern)) {
      return validation([{ field: 'pattern', code: 'invalid_regex', message: 'pattern is not a valid regular expression' }]);
    }
    const before = { ...rule };
    applyPatch(rule, body, ['name', 'pattern', 'match', 'action', 'scope', 'enabled']);
    rule.updatedAt = nowIso();
    audit(admin, 'content_rule.update', 'content_rule', rule.id, before, rule);
    return json(rule);
  }),

  route<{ ruleId: string }>('delete', '/content-rules/:ruleId', 'moderation.review', ({ params, admin }) => {
    const i = m().contentRules.findIndex((r) => r.id === params.ruleId);
    if (i < 0) return problem(404, 'not_found');
    const [removed] = m().contentRules.splice(i, 1);
    audit(admin, 'content_rule.delete', 'content_rule', params.ruleId, removed, null);
    return noContent();
  }),

  // ------------------------------------------------------------- routing
  route('get', '/routing-rules', 'providers.read', () => json(bounded([...m().routingRules].sort((a, b) => a.priority - b.priority)))),

  route<Record<string, never>, RoutingRuleCreate>('post', '/routing-rules', 'providers.manage', ({ body, admin }) => {
    const bad = routingRuleProblem(body ?? {}, false);
    if (bad) return bad;
    const now = nowIso();
    const rule: RoutingRule = {
      id: newId(),
      name: body.name.trim(),
      priority: body.priority,
      tenantId: body.tenantId ?? null,
      trafficClass: body.trafficClass ?? null,
      operator: body.operator ?? null,
      lineNumber: body.lineNumber ?? null,
      accountIds: body.accountIds,
      exclusive: body.exclusive ?? false,
      enabled: body.enabled ?? true,
      createdAt: now,
      updatedAt: now,
    };
    m().routingRules.push(rule);
    audit(admin, 'routing_rule.create', 'routing_rule', rule.id, null, rule);
    return json(rule, 201);
  }),

  route<{ ruleId: string }, RoutingRuleUpdate>('patch', '/routing-rules/:ruleId', 'providers.manage', ({ params, body, admin }) => {
    const rule = m().routingRules.find((r) => r.id === params.ruleId);
    if (!rule) return problem(404, 'not_found');
    const bad = routingRuleProblem((body ?? {}) as Partial<RoutingRuleCreate>, true);
    if (bad) return bad;
    const before = { ...rule };
    applyPatch(rule, body, ['name', 'priority', 'tenantId', 'trafficClass', 'operator', 'lineNumber', 'accountIds', 'exclusive', 'enabled']);
    rule.updatedAt = nowIso();
    audit(admin, 'routing_rule.update', 'routing_rule', rule.id, before, rule);
    return json(rule);
  }),

  route<{ ruleId: string }>('delete', '/routing-rules/:ruleId', 'providers.manage', ({ params, admin }) => {
    const i = m().routingRules.findIndex((r) => r.id === params.ruleId);
    if (i < 0) return problem(404, 'not_found');
    const [removed] = m().routingRules.splice(i, 1);
    audit(admin, 'routing_rule.delete', 'routing_rule', params.ruleId, removed, null);
    return noContent();
  }),

  route('get', '/routing/circuits', 'providers.read', () =>
    json(
      bounded(
        m()
          .circuits.filter((c) => c.state !== 'closed' || c.failures > 0)
          .sort((a, b) => b.updatedAt.localeCompare(a.updatedAt)),
      ),
    ),
  ),

  route<Record<string, never>, CircuitReset>('post', '/routing/circuits/reset', 'providers.manage', ({ body, admin }) => {
    if (!body?.accountId || !body.scope || typeof body.subject !== 'string') {
      return validation([{ field: 'accountId', code: 'required', message: 'accountId, scope and subject are required' }]);
    }
    const c = m().circuits.find((x) => x.accountId === body.accountId && x.scope === body.scope && x.subject === body.subject);
    if (c) {
      c.state = 'closed';
      c.failures = 0;
      c.openUntil = null;
      c.updatedAt = nowIso();
      if (c.scope === 'account') {
        const acc = db.providerAccounts.find((a) => a.id === c.accountId);
        if (acc) {
          acc.circuit = 'closed';
          acc.circuitChangedAt = c.updatedAt;
        }
      }
      audit(admin, 'circuit.reset', 'provider_account', c.accountId, null, { scope: c.scope, subject: c.subject });
    }
    return noContent();
  }),

  // ------------------------------------------------------------ webhooks
  route('get', '/webhook-endpoints', 'tenants.read', ({ url }) => {
    const tenantId = url.searchParams.get('tenantId');
    return json(
      paginate(
        m().webhookEndpoints.filter((e) => !tenantId || e.tenantId === tenantId),
        url,
      ),
    );
  }),

  route<Record<string, never>, WebhookEndpointCreate>('post', '/webhook-endpoints', 'tenants.write', ({ body, admin }) => {
    if (!body?.tenantId) return validation([{ field: 'tenantId', code: 'required', message: 'required' }]);
    if (!db.tenants.some((t) => t.id === body.tenantId)) return problem(404, 'not_found', { detail: 'tenant not found' });
    const bad = webhookUrlProblem(body.url) ?? eventsProblem(body.events);
    if (bad) return bad;
    if (body.description && body.description.length > 500) return validation([{ field: 'description', code: 'too_long', message: 'max 500' }]);
    const now = nowIso();
    const endpoint: WebhookEndpoint = {
      id: newId(),
      tenantId: body.tenantId,
      url: body.url,
      events: [...new Set(body.events)],
      description: body.description?.trim() || null,
      enabled: body.enabled ?? true,
      createdAt: now,
      updatedAt: now,
    };
    m().webhookEndpoints.unshift(endpoint);
    audit(admin, 'webhook_endpoint.create', 'tenant', endpoint.tenantId, null, { ...endpoint, secret: '[REDACTED]' });
    return json({ endpoint, secret: secret() }, 201);
  }),

  route<{ endpointId: string }>('get', '/webhook-endpoints/:endpointId', 'tenants.read', ({ params }) => {
    const e = m().webhookEndpoints.find((x) => x.id === params.endpointId);
    return e ? json(e) : problem(404, 'not_found');
  }),

  route<{ endpointId: string }, WebhookEndpointUpdate>('patch', '/webhook-endpoints/:endpointId', 'tenants.write', ({ params, body, admin }) => {
    const e = m().webhookEndpoints.find((x) => x.id === params.endpointId);
    if (!e) return problem(404, 'not_found');
    const bad = (body?.url !== undefined ? webhookUrlProblem(body.url) : null) ?? (body?.events !== undefined ? eventsProblem(body.events) : null);
    if (bad) return bad;
    const before = { ...e };
    applyPatch(e, body ?? {}, ['url', 'events', 'description', 'enabled']);
    if (e.description === '') e.description = null;
    e.updatedAt = nowIso();
    audit(admin, 'webhook_endpoint.update', 'tenant', e.tenantId, before, e);
    return json(e);
  }),

  route<{ endpointId: string }>('delete', '/webhook-endpoints/:endpointId', 'tenants.write', ({ params, admin }) => {
    const i = m().webhookEndpoints.findIndex((x) => x.id === params.endpointId);
    if (i < 0) return problem(404, 'not_found');
    const [removed] = m().webhookEndpoints.splice(i, 1);
    for (const d of m().webhookDeliveries) {
      if (d.endpointId === params.endpointId && d.status === 'pending') {
        d.status = 'failed';
        d.nextAttemptAt = null;
        d.lastError = 'endpoint deleted';
      }
    }
    audit(admin, 'webhook_endpoint.delete', 'tenant', removed!.tenantId, removed, null);
    return noContent();
  }),

  route<{ endpointId: string }>('post', '/webhook-endpoints/:endpointId/rotate-secret', 'tenants.write', ({ params, admin }) => {
    const e = m().webhookEndpoints.find((x) => x.id === params.endpointId);
    if (!e) return problem(404, 'not_found');
    e.updatedAt = nowIso();
    audit(admin, 'webhook_endpoint.rotate_secret', 'tenant', e.tenantId, null, { secret: '[REDACTED]' });
    return json({ secret: secret() });
  }),

  route('get', '/webhook-deliveries', 'messages.read', ({ url }) => {
    const q = url.searchParams;
    const items = m().webhookDeliveries.filter(
      (d) =>
        (!q.get('endpointId') || d.endpointId === q.get('endpointId')) &&
        (!q.get('tenantId') || d.tenantId === q.get('tenantId')) &&
        (!q.get('status') || d.status === q.get('status')),
    );
    return json(paginate(items, url));
  }),

  route<{ deliveryId: string }>('post', '/webhook-deliveries/:deliveryId/replay', 'messages.manage', ({ params, admin }) => {
    const d = m().webhookDeliveries.find((x) => x.id === params.deliveryId);
    if (!d) return problem(404, 'not_found');
    if (!m().webhookEndpoints.some((e) => e.id === d.endpointId)) return problem(409, 'endpoint_deleted');
    const replay: WebhookDelivery = {
      ...d,
      id: newId(),
      status: 'pending',
      attempts: 0,
      lastStatusCode: null,
      lastError: null,
      nextAttemptAt: nowIso(),
      createdAt: nowIso(),
      deliveredAt: null,
    };
    m().webhookDeliveries.unshift(replay);
    audit(admin, 'webhook_delivery.replay', 'tenant', d.tenantId, null, { deliveryId: d.id, replayId: replay.id });
    return json(replay, 202);
  }),
];
