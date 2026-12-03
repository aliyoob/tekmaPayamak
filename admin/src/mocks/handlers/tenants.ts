import type {
  ApiKey,
  ApiKeyCreate,
  ApiKeyUpdate,
  DecisionRequest,
  KycDocument,
  KycDocumentType,
  Tenant,
  TenantCreate,
  TenantStatusRequest,
  TenantUpdate,
} from '@/api/core/model';
import { HttpResponse } from 'msw';
import { db, newId, nowIso } from '../db';
import { applyPatch, audit, bounded, canonicalMobile, isIranMobile, json, noContent, paginate, problem, route, validation } from '../http';

const findTenant = (id: string) => db.tenants.find((t) => t.id === id);

export const tenantHandlers = [
  route('get', '/tenants', 'tenants.read', ({ url }) => {
    const q = url.searchParams.get('q')?.trim().toLowerCase();
    const status = url.searchParams.get('status');
    const kyc = url.searchParams.get('kycStatus');
    const qMobile = q ? canonicalMobile(q) : '';
    const items = db.tenants.filter(
      (t) =>
        (!status || t.status === status) &&
        (!kyc || t.kycStatus === kyc) &&
        (!q || t.name.toLowerCase().includes(q) || (t.nationalId ?? '').includes(q) || t.contactMobile.includes(q) || t.contactMobile === qMobile),
    );
    return json(paginate(items, url));
  }),

  route<Record<string, never>, TenantCreate>('post', '/tenants', 'tenants.write', ({ admin, body }) => {
    const errors = [];
    if (!body?.name || body.name.trim().length < 2) errors.push({ field: 'name', code: 'too_short', message: 'min 2' });
    if (!body?.contactMobile || !isIranMobile(body.contactMobile)) errors.push({ field: 'contactMobile', code: 'invalid_mobile', message: 'invalid mobile' });
    if (body?.nationalId && !/^\d{10,11}$/.test(body.nationalId)) errors.push({ field: 'nationalId', code: 'invalid_format', message: '10-11 digits' });
    if (errors.length) return validation(errors);
    if (body.nationalId && db.tenants.some((t) => t.nationalId === body.nationalId)) return problem(409, 'tenant_exists');
    const t: Tenant = {
      id: newId(),
      name: body.name.trim(),
      type: body.type,
      nationalId: body.nationalId ?? null,
      contactName: body.contactName ?? null,
      contactMobile: canonicalMobile(body.contactMobile),
      contactEmail: body.contactEmail ?? null,
      status: 'pending_kyc',
      kycStatus: 'not_submitted',
      kycLevel: 0,
      kycNote: null,
      kycReviewedAt: null,
      kycReviewedBy: null,
      priceListId: body.priceListId ?? null,
      dailyMessageLimit: body.dailyMessageLimit ?? null,
      maxTps: body.maxTps ?? null,
      refundUndelivered: body.refundUndelivered ?? false,
      note: body.note ?? null,
      createdAt: nowIso(),
      updatedAt: nowIso(),
    };
    db.tenants.unshift(t);
    db.wallets[t.id] = { available: 0, held: 0 };
    audit(admin, 'tenant.create', 'tenant', t.id, null, t);
    return json(t, 201);
  }),

  route<{ tenantId: string }>('get', '/tenants/:tenantId', 'tenants.read', ({ params }) => {
    const t = findTenant(params.tenantId);
    return t ? json(t) : problem(404, 'not_found');
  }),

  route<{ tenantId: string }, TenantUpdate>('patch', '/tenants/:tenantId', 'tenants.write', ({ admin, params, body }) => {
    const t = findTenant(params.tenantId);
    if (!t) return problem(404, 'not_found');
    if (body.contactMobile !== undefined && !isIranMobile(body.contactMobile)) {
      return validation([{ field: 'contactMobile', code: 'invalid_mobile', message: 'invalid mobile' }]);
    }
    if (body.nationalId && db.tenants.some((x) => x.id !== t.id && x.nationalId === body.nationalId)) return problem(409, 'tenant_exists');
    const before = { ...t };
    applyPatch(t, body, ['name', 'nationalId', 'contactName', 'contactEmail', 'priceListId', 'dailyMessageLimit', 'maxTps', 'refundUndelivered', 'note']);
    if (body.contactMobile) t.contactMobile = canonicalMobile(body.contactMobile);
    t.updatedAt = nowIso();
    audit(admin, 'tenant.update', 'tenant', t.id, before, { ...t });
    return json(t);
  }),

  route<{ tenantId: string }, TenantStatusRequest>('post', '/tenants/:tenantId/status', 'tenants.write', ({ admin, params, body }) => {
    const t = findTenant(params.tenantId);
    if (!t) return problem(404, 'not_found');
    if (!body?.reason || body.reason.trim().length < 3) return validation([{ field: 'reason', code: 'too_short', message: 'min 3' }]);
    if (body.status === 'active' && t.kycStatus !== 'verified') return problem(409, 'kyc_required');
    const before = t.status;
    t.status = body.status;
    t.updatedAt = nowIso();
    audit(admin, 'tenant.status', 'tenant', t.id, { status: before }, { status: t.status, reason: body.reason });
    return json(t);
  }),

  // ----------------------------------------------------------------- KYC
  route<{ tenantId: string }>('get', '/tenants/:tenantId/kyc/documents', 'tenants.read', ({ params }) => {
    if (!findTenant(params.tenantId)) return problem(404, 'not_found');
    return json(bounded(db.kycDocuments.filter((d) => d.tenantId === params.tenantId).sort((a, b) => b.createdAt.localeCompare(a.createdAt))));
  }),

  route<{ tenantId: string }>('post', '/tenants/:tenantId/kyc/documents', 'tenants.write', async ({ admin, params, request }) => {
    const t = findTenant(params.tenantId);
    if (!t) return problem(404, 'not_found');
    if (t.kycStatus === 'verified') return problem(409, 'kyc_already_verified');
    const form = await request.formData();
    const file = formFile(form.get('file'));
    const type = form.get('type') as KycDocumentType | null;
    if (!file || !type) return validation([{ field: 'file', code: 'required', message: 'file and type required' }]);
    if (file.size > 10 * 1024 * 1024) return problem(413, 'file_too_large');
    const ct = file.type as KycDocument['contentType'];
    if (!['image/jpeg', 'image/png', 'application/pdf'].includes(ct)) return problem(422, 'unsupported_file_type');
    const doc: KycDocument = {
      id: newId(),
      tenantId: t.id,
      type,
      fileName: file.name || 'document',
      contentType: ct,
      size: file.size,
      sha256: newId().replaceAll('-', '') + newId().replaceAll('-', ''),
      note: (form.get('note') as string | null) || null,
      uploadedBy: admin.id,
      createdAt: nowIso(),
    };
    db.kycDocuments.unshift(doc);
    if (t.kycStatus === 'not_submitted' || t.kycStatus === 'rejected') t.kycStatus = 'pending';
    audit(admin, 'tenant.kyc.upload', 'tenant', t.id, null, { documentId: doc.id, type });
    return json(doc, 201);
  }),

  route<{ tenantId: string; documentId: string }>('get', '/tenants/:tenantId/kyc/documents/:documentId', 'tenants.kyc', ({ params }) => {
    const doc = db.kycDocuments.find((d) => d.id === params.documentId && d.tenantId === params.tenantId);
    if (!doc) return problem(404, 'not_found');
    return new HttpResponse(samplePayload(doc.contentType), {
      headers: { 'Content-Type': doc.contentType, 'Content-Disposition': `attachment; filename="${doc.fileName}"` },
    });
  }),

  route<{ tenantId: string; documentId: string }>('delete', '/tenants/:tenantId/kyc/documents/:documentId', 'tenants.write', ({ admin, params }) => {
    const t = findTenant(params.tenantId);
    const idx = db.kycDocuments.findIndex((d) => d.id === params.documentId && d.tenantId === params.tenantId);
    if (!t || idx < 0) return problem(404, 'not_found');
    if (t.kycStatus === 'verified') return problem(409, 'kyc_already_verified');
    db.kycDocuments.splice(idx, 1);
    if (t.kycStatus === 'pending' && !db.kycDocuments.some((d) => d.tenantId === t.id)) t.kycStatus = 'not_submitted';
    audit(admin, 'tenant.kyc.delete', 'tenant', t.id, { documentId: params.documentId }, null);
    return noContent();
  }),

  route<{ tenantId: string }, DecisionRequest>('post', '/tenants/:tenantId/kyc/decision', 'tenants.kyc', ({ admin, params, body }) => {
    const t = findTenant(params.tenantId);
    if (!t) return problem(404, 'not_found');
    if (body.decision === 'reject' && (!body.note || body.note.trim().length < 3)) return problem(422, 'note_required');
    if (body.decision === 'approve') {
      if (t.kycStatus !== 'pending') return problem(409, 'invalid_kyc_transition');
      if (!db.kycDocuments.some((d) => d.tenantId === t.id)) return problem(409, 'kyc_documents_missing');
      t.kycStatus = 'verified';
      // Core grants level 2 (admin-reviewed documents).
      t.kycLevel = Math.max(t.kycLevel ?? 0, 2);
      if (t.status === 'pending_kyc') t.status = 'active';
    } else {
      if (t.kycStatus !== 'pending' && t.kycStatus !== 'verified') return problem(409, 'invalid_kyc_transition');
      if (t.kycStatus === 'verified' && t.status === 'active') t.status = 'suspended';
      t.kycStatus = 'rejected';
      t.kycLevel = 0;
    }
    t.kycNote = body.note ?? null;
    t.kycReviewedAt = nowIso();
    t.kycReviewedBy = admin.id;
    t.updatedAt = nowIso();
    audit(admin, 'tenant.kyc.decision', 'tenant', t.id, null, { decision: body.decision, note: body.note });
    return json(t);
  }),

  // ------------------------------------------------------------ API keys
  route<{ tenantId: string }>('get', '/tenants/:tenantId/api-keys', 'tenants.read', ({ params }) => {
    if (!findTenant(params.tenantId)) return problem(404, 'not_found');
    return json(bounded(db.apiKeys.filter((k) => k.tenantId === params.tenantId).sort((a, b) => b.createdAt.localeCompare(a.createdAt))));
  }),

  route<{ tenantId: string }, ApiKeyCreate>('post', '/tenants/:tenantId/api-keys', 'apikeys.manage', ({ admin, params, body }) => {
    if (!findTenant(params.tenantId)) return problem(404, 'not_found');
    const errors = [];
    if (!body?.name?.trim()) errors.push({ field: 'name', code: 'required', message: 'required' });
    if (!body?.scopes?.length) errors.push({ field: 'scopes', code: 'required', message: 'min 1' });
    const badIp = (body?.allowedIps ?? []).findIndex((ip) => !/^[0-9a-fA-F:.]+(\/\d{1,3})?$/.test(ip));
    if (badIp >= 0) errors.push({ field: `allowedIps.${badIp}`, code: 'invalid_format', message: 'not an IP or CIDR' });
    if (errors.length) return validation(errors);
    const live = body.live ?? true;
    const secretBody = newId().replaceAll('-', '') + newId().replaceAll('-', '').slice(0, 8);
    const secret = `${live ? 'sk_live_' : 'sk_test_'}${secretBody}`;
    const key: ApiKey = {
      id: newId(),
      tenantId: params.tenantId,
      name: body.name.trim(),
      prefix: secret.slice(0, live ? 12 : 12),
      scopes: body.scopes,
      allowedIps: body.allowedIps ?? [],
      live,
      lastUsedAt: null,
      expiresAt: body.expiresAt ?? null,
      revokedAt: null,
      createdAt: nowIso(),
    };
    db.apiKeys.unshift(key);
    audit(admin, 'api_key.create', 'api_key', key.id, null, { name: key.name, scopes: key.scopes, live });
    return json({ apiKey: key, secret }, 201);
  }),

  route<{ apiKeyId: string }, ApiKeyUpdate>('patch', '/api-keys/:apiKeyId', 'apikeys.manage', ({ admin, params, body }) => {
    const key = db.apiKeys.find((k) => k.id === params.apiKeyId);
    if (!key) return problem(404, 'not_found');
    if (key.revokedAt) return problem(409, 'api_key_revoked');
    const before = { ...key };
    applyPatch(key, body, ['name', 'scopes', 'allowedIps', 'expiresAt']);
    audit(admin, 'api_key.update', 'api_key', key.id, before, { ...key });
    return json(key);
  }),

  route<{ apiKeyId: string }>('delete', '/api-keys/:apiKeyId', 'apikeys.manage', ({ admin, params }) => {
    const key = db.apiKeys.find((k) => k.id === params.apiKeyId);
    if (!key) return problem(404, 'not_found');
    if (!key.revokedAt) {
      key.revokedAt = nowIso();
      audit(admin, 'api_key.revoke', 'api_key', key.id);
    }
    return noContent();
  }),
];

/**
 * A tiny valid file of the given type, so "download" opens something real in
 * mock mode. Bytes rather than a Blob: a Response body built from jsdom's
 * Blob fails under Node's fetch in tests.
 */
export function samplePayload(contentType: string): Uint8Array<ArrayBuffer> {
  if (contentType === 'application/pdf') {
    const pdf =
      '%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj 2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj 3 0 obj<</Type/Page/MediaBox[0 0 300 144]/Parent 2 0 R/Contents 4 0 R/Resources<</Font<</F1 5 0 R>>>>>>endobj 4 0 obj<</Length 55>>stream\nBT /F1 18 Tf 40 70 Td (Tekma mock document) Tj ET\nendstream endobj 5 0 obj<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF';
    return new TextEncoder().encode(pdf) as Uint8Array<ArrayBuffer>;
  }
  // 1×1 PNG (also served for JPEG requests; browsers sniff it fine).
  return Uint8Array.from(atob('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=='), (c) => c.charCodeAt(0));
}

/** A multipart file field (duck-typed: in tests the parsed form holds Node's File, not jsdom's Blob). */
export function formFile(v: FormDataEntryValue | null): (Blob & { name?: string }) | null {
  return v !== null && typeof v === 'object' && typeof (v as Blob).arrayBuffer === 'function' && typeof (v as Blob).size === 'number'
    ? (v as Blob & { name?: string })
    : null;
}
