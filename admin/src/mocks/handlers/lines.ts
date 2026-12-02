import type { Line, LineAssignment, LineCreate, LineSyncRequest, LineSyncResult, LineUpdate } from '@/api/core/model';
import { db, newId, nowIso } from '../db';
import { applyPatch, audit, json, paginate, problem, route, validation } from '../http';

export const lineHandlers = [
  route('get', '/lines', 'lines.read', ({ url }) => {
    const sp = url.searchParams;
    const q = sp.get('q')?.trim();
    const items = db.lines.filter(
      (l) =>
        (!q || l.number.includes(q)) &&
        (!sp.get('tenantId') || l.tenantId === sp.get('tenantId')) &&
        (!sp.get('providerAccountId') || l.providerAccountIds.includes(sp.get('providerAccountId')!)) &&
        (!sp.get('class') || l.class === sp.get('class')) &&
        (!sp.get('type') || l.type === sp.get('type')) &&
        (!sp.get('status') || l.status === sp.get('status')),
    );
    return json(paginate(items, url));
  }),

  route<Record<string, never>, LineCreate>('post', '/lines', 'lines.write', ({ admin, body }) => {
    const errors = [];
    if (!body?.number || !/^\d{3,20}$/.test(body.number)) errors.push({ field: 'number', code: 'invalid_format', message: 'digits only, 3..20' });
    if (!body?.providerAccountIds?.length) errors.push({ field: 'providerAccountIds', code: 'required', message: 'min 1' });
    if (body?.type === 'voice' && body.inbound === true) errors.push({ field: 'inbound', code: 'not_allowed', message: 'voice lines cannot be inbound' });
    if (errors.length) return validation(errors);
    if (db.lines.some((l) => l.number === body.number)) return problem(409, 'line_exists');
    const line: Line = {
      id: newId(),
      number: body.number,
      type: body.type,
      class: body.class,
      status: 'active',
      tenantId: null,
      shared: false,
      inbound: body.inbound ?? body.type === 'sms',
      providerAccountIds: body.providerAccountIds,
      expiresAt: body.expiresAt ?? null,
      note: body.note ?? null,
      createdAt: nowIso(),
    };
    db.lines.unshift(line);
    audit(admin, 'line.create', 'line', line.id, null, line);
    return json(line, 201);
  }),

  route<{ lineId: string }>('get', '/lines/:lineId', 'lines.read', ({ params }) => {
    const l = db.lines.find((x) => x.id === params.lineId);
    return l ? json(l) : problem(404, 'not_found');
  }),

  route<{ lineId: string }, LineUpdate>('patch', '/lines/:lineId', 'lines.write', ({ admin, params, body }) => {
    const l = db.lines.find((x) => x.id === params.lineId);
    if (!l) return problem(404, 'not_found');
    if (l.type === 'voice' && body.inbound === true) return validation([{ field: 'inbound', code: 'not_allowed', message: 'voice lines cannot be inbound' }]);
    if (body.providerAccountIds && body.providerAccountIds.length === 0)
      return validation([{ field: 'providerAccountIds', code: 'required', message: 'min 1' }]);
    const before = { ...l };
    applyPatch(l, body, ['class', 'status', 'inbound', 'providerAccountIds', 'expiresAt', 'note']);
    audit(admin, 'line.update', 'line', l.id, before, { ...l });
    return json(l);
  }),

  route<{ lineId: string }, LineAssignment>('put', '/lines/:lineId/assignment', 'lines.write', ({ admin, params, body }) => {
    const l = db.lines.find((x) => x.id === params.lineId);
    if (!l) return problem(404, 'not_found');
    if (body.tenantId && body.shared) return problem(422, 'invalid_assignment');
    if (body.tenantId && !db.tenants.some((t) => t.id === body.tenantId)) return problem(404, 'not_found');
    const before = { tenantId: l.tenantId, shared: l.shared };
    l.tenantId = body.tenantId;
    l.shared = body.shared;
    audit(admin, 'line.assign', 'line', l.id, before, { tenantId: l.tenantId, shared: l.shared });
    return json(l);
  }),

  route<{ providerAccountId: string }, LineSyncRequest>(
    'post',
    '/provider-accounts/:providerAccountId/sync-lines',
    'lines.write',
    ({ admin, params, body }) => {
      const acc = db.providerAccounts.find((a) => a.id === params.providerAccountId);
      if (!acc) return problem(404, 'not_found');
      if (acc.kind === 'smpp') return problem(409, 'gateway_only');
      if (acc.kind === 'pishgamrayan_smart') return problem(422, 'not_supported');
      const upstream = [
        { number: '50004000' + String(Math.floor(Math.random() * 9000 + 1000)), type: 'sms' as const },
        { number: '3000' + String(Math.floor(Math.random() * 9000 + 1000)), type: 'sms' as const },
        ...db.lines
          .filter((l) => l.providerAccountIds.includes(acc.id))
          .slice(0, 5)
          .map((l) => ({ number: l.number, type: l.type })),
      ];
      const result: LineSyncResult = { providerAccountId: acc.id, dryRun: !!body.dryRun, created: [], linked: [], missing: [], unchanged: 0 };
      for (const u of upstream) {
        const existing = db.lines.find((l) => l.number === u.number);
        if (!existing) {
          const id = body.dryRun ? null : newId();
          result.created.push({ ...u, lineId: id });
          if (!body.dryRun) {
            db.lines.unshift({
              id: id!,
              number: u.number,
              type: u.type,
              class: body.defaultClass,
              status: 'inactive',
              tenantId: null,
              shared: false,
              inbound: u.type === 'sms',
              providerAccountIds: [acc.id],
              expiresAt: null,
              note: null,
              createdAt: nowIso(),
            });
          }
        } else if (!existing.providerAccountIds.includes(acc.id)) {
          result.linked.push({ ...u, lineId: existing.id });
          if (!body.dryRun) existing.providerAccountIds.push(acc.id);
        } else {
          result.unchanged += 1;
        }
      }
      const listed = new Set(upstream.map((u) => u.number));
      for (const l of db.lines.filter((x) => x.providerAccountIds.includes(acc.id) && !listed.has(x.number)).slice(0, 3)) {
        result.missing.push({ number: l.number, type: l.type, lineId: l.id });
      }
      if (!body.dryRun) audit(admin, 'line.sync', 'provider_account', acc.id, null, { created: result.created.length, linked: result.linked.length });
      return json(result);
    },
  ),
];
