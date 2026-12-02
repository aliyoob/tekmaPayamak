import type {
  ProviderAccount,
  ProviderAccountCreate,
  ProviderAccountUpdate,
  ProviderCheck,
  ProviderConfig,
  ProviderCostVersionCreate,
  ProviderKind,
  ProviderSecret,
  ProviderTestSendRequest,
  ProviderTestSendResult,
} from '@/api/core/model';
import { db, newId, nowIso } from '../db';
import { audit, bounded, canonicalMobile, isIranMobile, json, noContent, paginate, problem, route, validation } from '../http';

const KINDS: { kind: ProviderKind; placement: 'any_process' | 'gateway' }[] = [
  { kind: 'pishgamrayan_ws', placement: 'any_process' },
  { kind: 'pishgamrayan_smart', placement: 'any_process' },
  { kind: 'smpp', placement: 'gateway' },
  { kind: 'fake', placement: 'any_process' },
];

const OFFICIAL = 'https://smsapi.pishgamrayan.com';
/** Simulates PROVIDER_BASE_URL_ALLOWLIST in dev (local pishgamsim). */
const ALLOWED_BASE_URLS = [OFFICIAL, 'http://127.0.0.1:8084', 'http://127.0.0.1:8284'];

function checkConfig(config: ProviderConfig | undefined) {
  if (!config || !KINDS.some((k) => k.kind === config.kind)) return problem(422, 'unknown_kind');
  if ((config.kind === 'pishgamrayan_ws' || config.kind === 'pishgamrayan_smart') && config.baseUrl) {
    if (!ALLOWED_BASE_URLS.includes(config.baseUrl.replace(/\/$/, ''))) return problem(422, 'base_url_not_allowed');
  }
  if (config.kind === 'smpp') {
    const errors = [];
    if (!config.host) errors.push({ field: 'config.host', code: 'required', message: 'required' });
    if (!config.systemId) errors.push({ field: 'config.systemId', code: 'required', message: 'required' });
    if (config.port !== undefined && (config.port < 1 || config.port > 65535)) errors.push({ field: 'config.port', code: 'out_of_range', message: '1..65535' });
    if (errors.length) return problem(422, 'invalid_config', { errors });
  }
  if (config.kind === 'fake' && config.reject) {
    const bad = Object.keys(config.reject).find((k) => !/^989\d{9}$/.test(k));
    if (bad)
      return problem(422, 'invalid_config', { errors: [{ field: `config.reject.${bad}`, code: 'invalid_value', message: 'canonical MSISDN expected' }] });
  }
  return null;
}

function endpointOf(c: ProviderConfig) {
  if (c.kind === 'smpp') return `${c.host}:${c.port ?? 2775}/${c.systemId}`;
  if (c.kind === 'fake') return 'fake';
  return c.baseUrl || OFFICIAL;
}

const find = (id: string) => db.providerAccounts.find((a) => a.id === id);

export const providerHandlers = [
  route('get', '/provider-accounts', 'providers.read', ({ url }) => {
    const kind = url.searchParams.get('kind');
    const status = url.searchParams.get('status');
    return json(bounded(db.providerAccounts.filter((a) => (!kind || a.kind === kind) && (!status || a.status === status))));
  }),

  route('get', '/provider-accounts/kinds', 'providers.read', () => json(bounded(KINDS))),

  route<Record<string, never>, ProviderAccountCreate>('post', '/provider-accounts', 'providers.manage', ({ admin, body }) => {
    if (!body?.name || body.name.trim().length < 2) return validation([{ field: 'name', code: 'too_short', message: 'min 2' }]);
    const bad = checkConfig(body.config);
    if (bad) return bad;
    if (db.providerAccounts.some((a) => a.name === body.name.trim())) return problem(409, 'provider_account_exists');
    const now = nowIso();
    const acc: ProviderAccount = {
      id: newId(),
      kind: body.config.kind,
      name: body.name.trim(),
      status: 'active',
      hasSecret: !!body.secret,
      config: body.config,
      maxQps: body.maxQps ?? null,
      maxConcurrency: body.maxConcurrency ?? null,
      circuit: 'closed',
      circuitChangedAt: null,
      lastCheck: null,
      lastBalance: null,
      lastBalanceAt: null,
      createdAt: now,
      configUpdatedAt: now,
      updatedAt: now,
    };
    db.providerAccounts.push(acc);
    audit(admin, 'provider_account.create', 'provider_account', acc.id, null, {
      name: acc.name,
      config: acc.config,
      secret: body.secret ? '[REDACTED]' : undefined,
    });
    return json(acc, 201);
  }),

  route<{ providerAccountId: string }>('get', '/provider-accounts/:providerAccountId', 'providers.read', ({ params }) => {
    const a = find(params.providerAccountId);
    return a ? json(a) : problem(404, 'not_found');
  }),

  route<{ providerAccountId: string }, ProviderAccountUpdate>(
    'patch',
    '/provider-accounts/:providerAccountId',
    'providers.manage',
    ({ admin, params, body }) => {
      const a = find(params.providerAccountId);
      if (!a) return problem(404, 'not_found');
      if (body.name !== undefined && body.name.trim().length < 2) return validation([{ field: 'name', code: 'too_short', message: 'min 2' }]);
      if (body.config) {
        if (body.config.kind !== a.kind) return problem(422, 'kind_mismatch');
        const bad = checkConfig(body.config);
        if (bad) return bad;
        if (endpointOf(body.config) !== endpointOf(a.config) && !body.secret) return problem(422, 'secret_required_on_endpoint_change');
      }
      const before = { name: a.name, status: a.status, config: a.config, maxQps: a.maxQps, maxConcurrency: a.maxConcurrency };
      const now = nowIso();
      if (body.name !== undefined) a.name = body.name.trim();
      if ('maxQps' in body) a.maxQps = body.maxQps ?? null;
      if ('maxConcurrency' in body) a.maxConcurrency = body.maxConcurrency ?? null;
      if (body.config || body.secret || body.status) a.configUpdatedAt = now;
      if (body.config) a.config = body.config;
      if (body.status) a.status = body.status;
      if (body.secret) a.hasSecret = true;
      a.updatedAt = now;
      audit(admin, 'provider_account.update', 'provider_account', a.id, before, {
        name: a.name,
        status: a.status,
        config: a.config,
        maxQps: a.maxQps,
        maxConcurrency: a.maxConcurrency,
        ...(body.secret ? { secret: '[REDACTED]' } : {}),
      });
      return json(a);
    },
  ),

  route<{ providerAccountId: string }, ProviderSecret>('put', '/provider-accounts/:providerAccountId/secret', 'providers.manage', ({ admin, params, body }) => {
    const a = find(params.providerAccountId);
    if (!a) return problem(404, 'not_found');
    if (!body?.secret) return validation([{ field: 'secret', code: 'required', message: 'required' }]);
    a.hasSecret = true;
    a.configUpdatedAt = nowIso();
    a.updatedAt = a.configUpdatedAt;
    audit(admin, 'provider_account.secret', 'provider_account', a.id, null, { secret: '[REDACTED]' });
    return noContent();
  }),

  route<{ providerAccountId: string }>('post', '/provider-accounts/:providerAccountId/check', 'providers.manage', ({ params }) => {
    const a = find(params.providerAccountId);
    if (!a) return problem(404, 'not_found');
    if (a.kind === 'smpp') return problem(409, 'gateway_only');
    if (a.kind !== 'fake' && !a.hasSecret) return problem(409, 'secret_missing');
    const checkedAt = nowIso();
    const failing = a.kind === 'pishgamrayan_smart';
    const result: ProviderCheck = failing
      ? {
          ok: false,
          checkedAt,
          latencyMs: 412,
          errorCode: 'pishgam.66',
          error: 'IP address is not whitelisted',
          egressIp: '185.112.36.14',
          balance: null,
          lines: [],
        }
      : {
          ok: true,
          checkedAt,
          latencyMs: a.kind === 'fake' ? 3 : 186,
          errorCode: null,
          error: null,
          egressIp: a.kind === 'fake' ? null : '185.112.36.14',
          balance: a.kind === 'fake' ? null : (a.lastBalance ?? 0),
          lines: db.lines
            .filter((l) => l.providerAccountIds.includes(a.id))
            .slice(0, 6)
            .map((l) => ({ number: l.number, type: l.type })),
        };
    a.lastCheck = { checkedAt, ok: result.ok, error: result.error ?? null, egressIp: result.egressIp ?? null };
    if (result.balance !== null && result.balance !== undefined) {
      a.lastBalance = result.balance;
      a.lastBalanceAt = checkedAt;
    }
    a.updatedAt = checkedAt;
    return json(result);
  }),

  route<{ providerAccountId: string }, ProviderTestSendRequest>(
    'post',
    '/provider-accounts/:providerAccountId/test-send',
    'providers.manage',
    ({ params, body }) => {
      const a = find(params.providerAccountId);
      if (!a) return problem(404, 'not_found');
      if (a.kind === 'smpp') return problem(409, 'gateway_only');
      if (a.kind !== 'fake' && !a.hasSecret) return problem(409, 'secret_missing');
      if (!body?.recipient || !isIranMobile(body.recipient)) return validation([{ field: 'recipient', code: 'invalid_mobile', message: 'invalid mobile' }]);
      if (!body.body?.trim()) return validation([{ field: 'body', code: 'required', message: 'required' }]);
      const recipient = canonicalMobile(body.recipient);
      if (!db.settings.alertMobiles.includes(recipient)) return problem(422, 'recipient_not_allowed');
      const sender = body.sender || db.lines.find((l) => l.providerAccountIds.includes(a.id) && l.status === 'active')?.number || '50001';
      const rejected = a.kind === 'fake' && a.config.kind === 'fake' ? a.config.reject?.[recipient] : undefined;
      const result: ProviderTestSendResult = rejected
        ? {
            accepted: false,
            status: rejected,
            errorClass: 'permanent',
            errorScope: 'recipient',
            errorCode: 'fake.rejected',
            error: 'recipient scripted to be rejected',
            rawCode: '-1',
            sender,
            sentAt: nowIso(),
            latencyMs: 4,
            batchRef: null,
            providerRef: null,
          }
        : {
            accepted: true,
            status: 'SUBMITTED',
            sender,
            sentAt: nowIso(),
            latencyMs: a.kind === 'fake' ? 4 : 231,
            batchRef: String(Math.floor(Math.random() * 1e9)),
            providerRef: String(Math.floor(Math.random() * 1e12)),
            rawCode: '0',
            errorCode: null,
            error: null,
          };
      return json(result);
    },
  ),

  route<{ providerAccountId: string }>('get', '/provider-accounts/:providerAccountId/balance-snapshots', 'providers.read', ({ params, url }) => {
    if (!find(params.providerAccountId)) return problem(404, 'not_found');
    return json(paginate(db.balanceSnapshots[params.providerAccountId] ?? [], url));
  }),

  route<{ providerAccountId: string }>('get', '/provider-accounts/:providerAccountId/cost-versions', 'pricelists.read', ({ params, url }) => {
    if (!find(params.providerAccountId)) return problem(404, 'not_found');
    return json(
      paginate(
        db.costVersions.filter((v) => v.providerAccountId === params.providerAccountId).sort((x, y) => y.version - x.version),
        url,
      ),
    );
  }),

  route<{ providerAccountId: string }, ProviderCostVersionCreate>(
    'post',
    '/provider-accounts/:providerAccountId/cost-versions',
    'pricelists.write',
    ({ admin, params, body }) => {
      if (!find(params.providerAccountId)) return problem(404, 'not_found');
      if (!body?.items?.length) return validation([{ field: 'items', code: 'required', message: 'min 1' }]);
      const effectiveFrom = body.effectiveFrom ?? nowIso();
      if (new Date(effectiveFrom).getTime() < Date.now() - 60_000) return problem(422, 'effective_from_in_past');
      const versions = db.costVersions.filter((v) => v.providerAccountId === params.providerAccountId);
      const v = {
        id: newId(),
        providerAccountId: params.providerAccountId,
        version: versions.length + 1,
        effectiveFrom,
        items: body.items,
        note: body.note ?? null,
        createdBy: admin.id,
        createdAt: nowIso(),
      };
      db.costVersions.push(v);
      audit(admin, 'provider_cost.create', 'provider_account', params.providerAccountId, null, v);
      return json(v, 201);
    },
  ),
];
