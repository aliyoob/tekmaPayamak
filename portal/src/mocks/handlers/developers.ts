/**
 * Developers: API keys (secret shown once; live keys need KYC level 1),
 * webhook endpoints (https and public only; signing secret shown once),
 * their delivery log with replay (a replay is pending for ~2 seconds, then
 * delivered unless the endpoint is disabled) and the API call log.
 */
import type {
  ApiKey,
  ApiKeyCreate,
  ApiKeyCreated,
  ApiKeyUpdate,
  ApiScope,
  ProblemFieldError,
  Webhook,
  WebhookCreate,
  WebhookCreated,
  WebhookDelivery,
  WebhookEvent,
  WebhookUpdate,
} from '@/api/generated/model';
import { db, newId, nowIso, scoped, strip, type MockDb, type Scoped } from '../db';
import { applyPatch, bounded, inRange, json, noContent, notFound, paginate, problem, route, validation } from '../http';

const SCOPES: ApiScope[] = ['sms:send', 'otp:send', 'voice:send', 'messages:read', 'inbound:read', 'account:read'];
const EVENTS: WebhookEvent[] = ['message.status_changed', 'inbound.received'];

function randomToken(n: number) {
  const alphabet = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789';
  const bytes = crypto.getRandomValues(new Uint8Array(n));
  return Array.from(bytes, (b) => alphabet[b % alphabet.length]).join('');
}

const IPV4 = /^(25[0-5]|2[0-4]\d|1?\d?\d)(\.(25[0-5]|2[0-4]\d|1?\d?\d)){3}(\/([12]?\d|3[0-2]))?$/;
const IPV6 = /^[0-9a-f:]+(\/\d{1,3})?$/i;
const validIp = (ip: string) => IPV4.test(ip) || (ip.includes(':') && IPV6.test(ip));

function checkKeyInput(body: Partial<ApiKeyCreate>, errors: ProblemFieldError[], partial: boolean) {
  if (!partial || body.name !== undefined) {
    const name = (body.name ?? '').trim();
    if (!name || name.length > 80) errors.push({ field: 'name', code: name ? 'too_long' : 'required', message: '1 to 80 characters' });
  }
  if (!partial || body.scopes !== undefined) {
    if (!body.scopes?.length) errors.push({ field: 'scopes', code: 'required', message: 'at least one scope' });
    else body.scopes.forEach((s, i) => !SCOPES.includes(s) && errors.push({ field: `scopes[${i}]`, code: 'invalid_value', message: 'unknown scope' }));
  }
  (body.allowedIps ?? []).forEach((ip, i) => {
    if (!validIp(ip.trim())) errors.push({ field: `allowedIps[${i}]`, code: 'invalid_format', message: 'an IPv4/IPv6 address or CIDR' });
  });
  if ((body.allowedIps?.length ?? 0) > 50) errors.push({ field: 'allowedIps', code: 'too_long', message: 'at most 50' });
}

function checkUrl(url: string | undefined): boolean {
  if (!url || url.length > 2000) return false;
  try {
    const u = new URL(url);
    if (u.protocol !== 'https:') return false;
    const h = u.hostname;
    return !(h === 'localhost' || h.endsWith('.local') || /^(127\.|10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.|169\.254\.|0\.)/.test(h) || h === '[::1]');
  } catch {
    return false;
  }
}

function checkEvents(events: WebhookEvent[] | undefined, errors: ProblemFieldError[]) {
  if (!events?.length) errors.push({ field: 'events', code: 'required', message: 'at least one event' });
  else events.forEach((e, i) => !EVENTS.includes(e) && errors.push({ field: `events[${i}]`, code: 'invalid_value', message: 'unknown event' }));
}

type MockDelivery = MockDb['deliveries'][number];
const replays = new Map<MockDelivery, { db: MockDb; at: number }>();

function settleReplays(now = Date.now()) {
  for (const [d, r] of replays) {
    if (r.db !== db) {
      replays.delete(d);
      continue;
    }
    if (r.at > now) continue;
    replays.delete(d);
    const hook = db.webhooks.find((w) => w.id === d.webhookId);
    const ok = !!hook?.enabled;
    d.status = ok ? 'delivered' : 'failed';
    d.responseStatus = ok ? 200 : null;
    d.error = ok ? null : 'endpoint disabled';
    d.lastAttemptAt = new Date(r.at).toISOString().replace(/\.\d{3}Z$/, 'Z');
  }
}

export const developerHandlers = [
  // ------------------------------------------------------------- API keys
  route('get', '/api-keys', 'developers.manage', ({ account }) =>
    json(
      bounded(
        scoped(db.apiKeys, account.id)
          .sort((a, b) => Number(!!a.revokedAt) - Number(!!b.revokedAt) || b.createdAt.localeCompare(a.createdAt))
          .map((k) => strip(k)),
      ),
    ),
  ),

  route<ApiKeyCreate>('post', '/api-keys', 'developers.manage', ({ account, body }) => {
    const errors: ProblemFieldError[] = [];
    checkKeyInput(body ?? {}, errors, false);
    if (typeof body?.live !== 'boolean') errors.push({ field: 'live', code: 'required', message: 'live or sandbox' });
    if (body?.expiresAt && new Date(body.expiresAt).getTime() <= Date.now())
      errors.push({ field: 'expiresAt', code: 'out_of_range', message: 'in the future' });
    if (errors.length) return validation(errors);
    if (body.live && account.kycLevel < 1) return problem(409, 'kyc_required');
    const secret = `${body.live ? 'sk_live_' : 'sk_test_'}${randomToken(40)}`;
    const key: Scoped<ApiKey> = {
      id: newId(),
      accountId: account.id,
      name: body.name.trim(),
      prefix: secret.slice(0, body.live ? 12 : 12),
      live: body.live,
      scopes: [...new Set(body.scopes)],
      allowedIps: (body.allowedIps ?? []).map((ip) => ip.trim()),
      lastUsedAt: null,
      expiresAt: body.expiresAt ?? null,
      revokedAt: null,
      createdAt: nowIso(),
    };
    db.apiKeys.unshift(key);
    return json<ApiKeyCreated>({ key: strip(key), secret }, 201);
  }),

  route<ApiKeyUpdate, { apiKeyId: string }>('patch', '/api-keys/:apiKeyId', 'developers.manage', ({ account, params, body }) => {
    const key = scoped(db.apiKeys, account.id).find((k) => k.id === params.apiKeyId);
    if (!key) return notFound();
    if (key.revokedAt) return problem(409, 'api_key_revoked');
    const errors: ProblemFieldError[] = [];
    checkKeyInput(body ?? {}, errors, true);
    if (errors.length) return validation(errors);
    if (body.name !== undefined) key.name = body.name.trim();
    if (body.scopes) key.scopes = [...new Set(body.scopes)];
    if (body.allowedIps) key.allowedIps = body.allowedIps.map((ip) => ip.trim());
    return json<ApiKey>(strip(key));
  }),

  route<unknown, { apiKeyId: string }>('delete', '/api-keys/:apiKeyId', 'developers.manage', ({ account, params }) => {
    const key = scoped(db.apiKeys, account.id).find((k) => k.id === params.apiKeyId);
    if (!key) return notFound();
    if (key.revokedAt) return problem(409, 'api_key_revoked');
    key.revokedAt = nowIso();
    return noContent();
  }),

  // ------------------------------------------------------------- webhooks
  route('get', '/webhooks', 'developers.manage', ({ account }) => json(bounded(scoped(db.webhooks, account.id).map((w) => strip(w))))),

  route<WebhookCreate>('post', '/webhooks', 'developers.manage', ({ account, body }) => {
    if (!checkUrl(body?.url)) return problem(422, 'invalid_url', { errors: [{ field: 'url', code: 'invalid_url', message: 'https and public' }] });
    const errors: ProblemFieldError[] = [];
    checkEvents(body.events, errors);
    if ((body.description ?? '').length > 500) errors.push({ field: 'description', code: 'too_long', message: 'at most 500 characters' });
    if (errors.length) return validation(errors);
    const hook: Scoped<Webhook> = {
      id: newId(),
      accountId: account.id,
      url: body.url,
      events: [...new Set(body.events)],
      description: body.description?.trim() || null,
      enabled: true,
      createdAt: nowIso(),
    };
    db.webhooks.push(hook);
    return json<WebhookCreated>({ webhook: strip(hook), secret: `whsec_${randomToken(32)}` }, 201);
  }),

  route<WebhookUpdate, { webhookId: string }>('patch', '/webhooks/:webhookId', 'developers.manage', ({ account, params, body }) => {
    const hook = scoped(db.webhooks, account.id).find((w) => w.id === params.webhookId);
    if (!hook) return notFound();
    if (body?.url !== undefined && !checkUrl(body.url))
      return problem(422, 'invalid_url', { errors: [{ field: 'url', code: 'invalid_url', message: 'https and public' }] });
    const errors: ProblemFieldError[] = [];
    if (body?.events !== undefined) checkEvents(body.events, errors);
    if ((body?.description ?? '').length > 500) errors.push({ field: 'description', code: 'too_long', message: 'at most 500 characters' });
    if (errors.length) return validation(errors);
    applyPatch(hook, body ?? {}, ['url', 'events', 'description', 'enabled']);
    return json<Webhook>(strip(hook));
  }),

  route<unknown, { webhookId: string }>('delete', '/webhooks/:webhookId', 'developers.manage', ({ account, params }) => {
    const i = db.webhooks.findIndex((w) => w.accountId === account.id && w.id === params.webhookId);
    if (i === -1) return notFound();
    db.webhooks.splice(i, 1);
    db.deliveries = db.deliveries.filter((d) => d.webhookId !== params.webhookId);
    return noContent();
  }),

  route<unknown, { webhookId: string }>('get', '/webhooks/:webhookId/deliveries', 'developers.manage', ({ account, params, url }) => {
    if (!scoped(db.webhooks, account.id).some((w) => w.id === params.webhookId)) return notFound();
    settleReplays();
    return json(
      paginate(
        scoped(db.deliveries, account.id)
          .filter((d) => d.webhookId === params.webhookId)
          .sort((a, b) => b.createdAt.localeCompare(a.createdAt))
          .map((d) => strip(d, 'webhookId')),
        url,
      ),
    );
  }),

  route<unknown, { deliveryId: string }>('post', '/webhook-deliveries/:deliveryId/replay', 'developers.manage', ({ account, params }) => {
    settleReplays();
    const d = scoped(db.deliveries, account.id).find((x) => x.id === params.deliveryId);
    if (!d) return notFound();
    if (d.status === 'pending') return problem(409, 'not_cancelable', { detail: 'a delivery attempt is already running' });
    d.status = 'pending';
    d.attempts += 1;
    d.error = null;
    d.responseStatus = null;
    d.lastAttemptAt = nowIso();
    replays.set(d, { db, at: Date.now() + 2_000 });
    return json<WebhookDelivery>(strip(d, 'webhookId'), 202);
  }),

  // ------------------------------------------------------------- API logs
  route('get', '/api-logs', 'developers.manage', ({ account, url }) => {
    const keyId = url.searchParams.get('apiKeyId');
    const errorsOnly = url.searchParams.get('errorsOnly') === 'true';
    return json(
      paginate(
        scoped(db.apiLogs, account.id)
          .filter((l) => (!keyId || l.apiKeyId === keyId) && (!errorsOnly || l.status >= 400) && inRange(l.createdAt, url))
          .map((l) => strip(l)),
        url,
      ),
    );
  }),
];
