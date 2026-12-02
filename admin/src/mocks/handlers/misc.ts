import type {
  DecisionRequest,
  PriceItem,
  PriceList,
  PriceListCreate,
  PriceListUpdate,
  PriceListVersion,
  PriceListVersionCreate,
  Settings,
  TaxRateCreate,
  Template,
  TemplateCreate,
  TemplateProviderRefUpdate,
} from '@/api/core/model';
import { db, newId, nowIso, type MockPriceList } from '../db';
import { audit, isIranMobile, canonicalMobile, json, paginate, problem, route, validation } from '../http';

// ------------------------------------------------------------- pricing

function versionsOf(listId: string) {
  return db.priceVersions.filter((v) => v.priceListId === listId);
}

/** Greatest effectiveFrom ≤ at, ties → higher version. */
function effectiveAt(listId: string, at: number): PriceListVersion | undefined {
  return versionsOf(listId)
    .filter((v) => new Date(v.effectiveFrom).getTime() <= at)
    .sort((a, b) => b.effectiveFrom.localeCompare(a.effectiveFrom) || b.version - a.version)[0];
}

function nextAfter(listId: string, at: number): PriceListVersion | undefined {
  return versionsOf(listId)
    .filter((v) => new Date(v.effectiveFrom).getTime() > at)
    .sort((a, b) => a.effectiveFrom.localeCompare(b.effectiveFrom) || b.version - a.version)[0];
}

function toPriceList(l: MockPriceList, at = Date.now()): PriceList {
  const effective = effectiveAt(l.id, at);
  const next = nextAfter(l.id, at);
  return { ...l, ...(effective ? { effective } : {}), ...(next ? { next } : {}) };
}

function duplicateItem(items: PriceItem[]) {
  const seen = new Set<string>();
  for (const [i, it] of items.entries()) {
    const k = `${it.channel}|${it.operator}|${it.encoding}|${it.lineClass}`;
    if (seen.has(k)) return i;
    seen.add(k);
  }
  return -1;
}

function inPast(iso?: string) {
  return !!iso && new Date(iso).getTime() < Date.now() - 60_000;
}

const pricingHandlers = [
  route('get', '/price-lists', 'pricelists.read', ({ url }) => {
    const q = url.searchParams.get('q')?.trim();
    const now = Date.now();
    const items = [...db.priceLists]
      .filter((l) => !q || l.name.includes(q))
      .sort((a, b) => Number(b.isDefault) - Number(a.isDefault) || a.name.localeCompare(b.name, 'fa'))
      .map((l) => ({
        ...l,
        effectiveVersion: effectiveAt(l.id, now)?.version ?? null,
        nextEffectiveFrom: nextAfter(l.id, now)?.effectiveFrom ?? null,
      }));
    return json(paginate(items, url));
  }),

  route<Record<string, never>, PriceListCreate>('post', '/price-lists', 'pricelists.write', ({ admin, body }) => {
    if (!body?.name || body.name.trim().length < 2) return validation([{ field: 'name', code: 'too_short', message: 'min 2' }]);
    if (!body.items?.length) return validation([{ field: 'items', code: 'required', message: 'min 1' }]);
    const dup = duplicateItem(body.items);
    if (dup >= 0) return problem(422, 'duplicate_price_item', { errors: [{ field: `items.${dup}`, code: 'duplicate', message: 'duplicate row' }] });
    if (inPast(body.effectiveFrom)) return problem(422, 'effective_from_in_past');
    if (body.isDefault) db.priceLists.forEach((l) => (l.isDefault = false));
    const now = nowIso();
    const list: MockPriceList = { id: newId(), name: body.name.trim(), isDefault: !!body.isDefault, createdAt: now, updatedAt: now };
    db.priceLists.push(list);
    db.priceVersions.push({
      id: newId(),
      priceListId: list.id,
      version: 1,
      effectiveFrom: body.effectiveFrom ?? now,
      items: body.items,
      note: null,
      createdBy: admin.id,
      createdAt: now,
    });
    audit(admin, 'price_list.create', 'price_list', list.id, null, { name: list.name });
    return json(toPriceList(list), 201);
  }),

  route<{ priceListId: string }>('get', '/price-lists/:priceListId', 'pricelists.read', ({ params, url }) => {
    const l = db.priceLists.find((x) => x.id === params.priceListId);
    if (!l) return problem(404, 'not_found');
    const at = url.searchParams.get('at');
    return json(toPriceList(l, at ? new Date(at).getTime() : Date.now()));
  }),

  route<{ priceListId: string }, PriceListUpdate>('patch', '/price-lists/:priceListId', 'pricelists.write', ({ admin, params, body }) => {
    const l = db.priceLists.find((x) => x.id === params.priceListId);
    if (!l) return problem(404, 'not_found');
    if (body.isDefault === false && l.isDefault) return problem(409, 'default_required');
    if (body.name !== undefined) l.name = body.name.trim();
    if (body.isDefault) {
      db.priceLists.forEach((x) => (x.isDefault = false));
      l.isDefault = true;
    }
    l.updatedAt = nowIso();
    audit(admin, 'price_list.update', 'price_list', l.id, null, body);
    return json(toPriceList(l));
  }),

  route<{ priceListId: string }>('get', '/price-lists/:priceListId/versions', 'pricelists.read', ({ params, url }) => {
    if (!db.priceLists.some((x) => x.id === params.priceListId)) return problem(404, 'not_found');
    return json(
      paginate(
        versionsOf(params.priceListId).sort((a, b) => b.version - a.version),
        url,
      ),
    );
  }),

  route<{ priceListId: string }, PriceListVersionCreate>('post', '/price-lists/:priceListId/versions', 'pricelists.write', ({ admin, params, body }) => {
    const l = db.priceLists.find((x) => x.id === params.priceListId);
    if (!l) return problem(404, 'not_found');
    if (!body?.items?.length) return validation([{ field: 'items', code: 'required', message: 'min 1' }]);
    const dup = duplicateItem(body.items);
    if (dup >= 0) return problem(422, 'duplicate_price_item', { errors: [{ field: `items.${dup}`, code: 'duplicate', message: 'duplicate row' }] });
    if (inPast(body.effectiveFrom)) return problem(422, 'effective_from_in_past');
    const v: PriceListVersion = {
      id: newId(),
      priceListId: l.id,
      version: Math.max(0, ...versionsOf(l.id).map((x) => x.version)) + 1,
      effectiveFrom: body.effectiveFrom ?? nowIso(),
      items: body.items,
      note: body.note ?? null,
      createdBy: admin.id,
      createdAt: nowIso(),
    };
    db.priceVersions.push(v);
    l.updatedAt = nowIso();
    audit(admin, 'price_list.version.create', 'price_list', l.id, null, { version: v.version, effectiveFrom: v.effectiveFrom });
    return json(v, 201);
  }),

  route('get', '/tax-rates', 'pricelists.read', ({ url }) => {
    const now = Date.now();
    const sorted = [...db.taxRates].sort((a, b) => b.effectiveFrom.localeCompare(a.effectiveFrom) || b.createdAt.localeCompare(a.createdAt));
    const current = sorted.find((r) => new Date(r.effectiveFrom).getTime() <= now);
    return json(
      paginate(
        sorted.map((r) => ({ ...r, current: r === current })),
        url,
      ),
    );
  }),

  route<Record<string, never>, TaxRateCreate>('post', '/tax-rates', 'pricelists.write', ({ admin, body }) => {
    const errors = [];
    if (!Number.isInteger(body?.vatBasisPoints) || body.vatBasisPoints < 0 || body.vatBasisPoints > 10000)
      errors.push({ field: 'vatBasisPoints', code: 'out_of_range', message: '0..10000' });
    if (!Number.isInteger(body?.levyPerPart) || body.levyPerPart < 0) errors.push({ field: 'levyPerPart', code: 'too_small', message: 'min 0' });
    if (errors.length) return validation(errors);
    if (inPast(body.effectiveFrom)) return problem(422, 'effective_from_in_past');
    const r = {
      id: newId(),
      effectiveFrom: body.effectiveFrom ?? nowIso(),
      vatBasisPoints: body.vatBasisPoints,
      levyPerPart: body.levyPerPart,
      current: false,
      note: body.note ?? null,
      createdBy: admin.id,
      createdAt: nowIso(),
    };
    db.taxRates.push(r);
    audit(admin, 'tax_rate.create', 'tax_rate', r.id, null, r);
    return json(r, 201);
  }),
];

// ----------------------------------------------------------- templates

function placeholders(body: string) {
  const found = [...body.matchAll(/\{(\d+)\}/g)].map((m) => Number(m[1]));
  const unique = [...new Set(found)].sort((a, b) => a - b);
  const contiguous = unique.every((n, i) => n === i);
  return { count: unique.length, contiguous };
}

const templateHandlers = [
  route('get', '/templates', 'templates.read', ({ url }) => {
    const tenantId = url.searchParams.get('tenantId');
    const status = url.searchParams.get('status');
    return json(
      paginate(
        db.templates.filter((t) => (!tenantId || t.tenantId === tenantId) && (!status || t.status === status)),
        url,
      ),
    );
  }),

  route<Record<string, never>, TemplateCreate>('post', '/templates', 'tenants.write', ({ admin, body }) => {
    if (!db.tenants.some((t) => t.id === body?.tenantId)) return problem(404, 'not_found');
    if (!body.body?.trim()) return validation([{ field: 'body', code: 'required', message: 'required' }]);
    const p = placeholders(body.body);
    if (!p.contiguous) return problem(422, 'invalid_placeholders');
    const t: Template = {
      id: newId(),
      tenantId: body.tenantId,
      kind: body.kind,
      title: body.title ?? null,
      body: body.body,
      paramCount: p.count,
      status: 'pending',
      rejectReason: null,
      reviewedBy: null,
      reviewedAt: null,
      providerRefs: [],
      createdAt: nowIso(),
    };
    db.templates.unshift(t);
    audit(admin, 'template.create', 'template', t.id, null, t);
    return json(t, 201);
  }),

  route<{ templateId: string }>('get', '/templates/:templateId', 'templates.read', ({ params }) => {
    const t = db.templates.find((x) => x.id === params.templateId);
    return t ? json(t) : problem(404, 'not_found');
  }),

  route<{ templateId: string }, DecisionRequest>('post', '/templates/:templateId/decision', 'templates.review', ({ admin, params, body }) => {
    const t = db.templates.find((x) => x.id === params.templateId);
    if (!t) return problem(404, 'not_found');
    if (t.status !== 'pending') return problem(409, 'already_decided');
    if (body.decision === 'reject' && (!body.note || body.note.trim().length < 3)) return problem(422, 'note_required');
    t.status = body.decision === 'approve' ? 'approved' : 'rejected';
    t.rejectReason = body.decision === 'reject' ? body.note! : null;
    t.reviewedBy = admin.id;
    t.reviewedAt = nowIso();
    audit(admin, 'template.decision', 'template', t.id, null, body);
    return json(t);
  }),

  route<{ templateId: string; providerAccountId: string }, TemplateProviderRefUpdate>(
    'put',
    '/templates/:templateId/provider-refs/:providerAccountId',
    'templates.review',
    ({ admin, params, body }) => {
      const t = db.templates.find((x) => x.id === params.templateId);
      if (!t || !db.providerAccounts.some((a) => a.id === params.providerAccountId)) return problem(404, 'not_found');
      if (t.status !== 'approved') return problem(409, 'template_not_approved');
      if (!body?.externalId?.trim()) return validation([{ field: 'externalId', code: 'required', message: 'required' }]);
      t.providerRefs = t.providerRefs.filter((r) => r.providerAccountId !== params.providerAccountId);
      t.providerRefs.push({ providerAccountId: params.providerAccountId, externalId: body.externalId.trim(), updatedAt: nowIso() });
      audit(admin, 'template.provider_ref.set', 'template', t.id, null, { providerAccountId: params.providerAccountId, externalId: body.externalId });
      return json(t);
    },
  ),

  route<{ templateId: string; providerAccountId: string }>(
    'delete',
    '/templates/:templateId/provider-refs/:providerAccountId',
    'templates.review',
    ({ admin, params }) => {
      const t = db.templates.find((x) => x.id === params.templateId);
      if (!t || !t.providerRefs.some((r) => r.providerAccountId === params.providerAccountId)) return problem(404, 'not_found');
      t.providerRefs = t.providerRefs.filter((r) => r.providerAccountId !== params.providerAccountId);
      audit(admin, 'template.provider_ref.delete', 'template', t.id, { providerAccountId: params.providerAccountId }, null);
      return json(t);
    },
  ),
];

// ------------------------------------------------------- audit, settings

const auditHandlers = [
  route('get', '/audit-logs', 'audit.read', ({ url }) => {
    const sp = url.searchParams;
    const action = sp.get('action')?.trim();
    const items = db.auditLogs.filter(
      (e) =>
        (!sp.get('actorId') || e.actorId === sp.get('actorId')) &&
        (!sp.get('entityType') || e.entityType === sp.get('entityType')) &&
        (!sp.get('entityId') || e.entityId === sp.get('entityId')) &&
        (!action || e.action.startsWith(action)) &&
        (!sp.get('from') || e.createdAt >= sp.get('from')!) &&
        (!sp.get('to') || e.createdAt < sp.get('to')!),
    );
    return json(paginate(items, url));
  }),
];

const settingsHandlers = [
  route('get', '/settings', 'settings.read', () => json(db.settings)),
  route<Record<string, never>, Settings>('put', '/settings', 'settings.manage', ({ admin, body }) => {
    const errors = [];
    const w = body?.advertisingWindow;
    if (!w || !Number.isInteger(w.start) || w.start < 0 || w.start > 1439)
      errors.push({ field: 'advertisingWindow.start', code: 'out_of_range', message: '0..1439' });
    if (!w || !Number.isInteger(w.end) || w.end < 0 || w.end > 1440) errors.push({ field: 'advertisingWindow.end', code: 'out_of_range', message: '0..1440' });
    if (!(body?.defaultDailyMessageLimit >= 1)) errors.push({ field: 'defaultDailyMessageLimit', code: 'too_small', message: 'min 1' });
    if (!(body?.defaultMaxTps >= 1)) errors.push({ field: 'defaultMaxTps', code: 'too_small', message: 'min 1' });
    // PUT replaces every field: the booleans are required too.
    for (const key of ['blockLinksOnAdvertising', 'requireAdminTotp'] as const) {
      if (typeof body?.[key] !== 'boolean') errors.push({ field: key, code: 'required', message: 'required boolean' });
    }
    (body?.alertMobiles ?? []).forEach((m, i) => {
      if (!isIranMobile(m)) errors.push({ field: `alertMobiles.${i}`, code: 'invalid_mobile', message: 'invalid mobile' });
    });
    if (errors.length) return validation(errors);
    const before = db.settings;
    db.settings = { ...body, alertMobiles: body.alertMobiles.map(canonicalMobile) };
    audit(admin, 'settings.update', 'settings', null, before, db.settings);
    return json(db.settings);
  }),
];

export const miscHandlers = [...pricingHandlers, ...templateHandlers, ...auditHandlers, ...settingsHandlers];
