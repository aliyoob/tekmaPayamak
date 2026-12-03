/**
 * Helpers that make MSW handlers behave like core's Admin API: session cookie
 * (simulated), CSRF header on mutations, `x-permission` checks, forced
 * password change, problem+json errors and cursor pagination.
 */
import { delay, http, HttpResponse, type DefaultBodyType, type PathParams, type StrictRequest } from 'msw';
import type { Permission, Problem, ProblemFieldError, RoleName } from '@/api/core/model';
import { db, newId, nowIso, type MockAdmin } from './db';

export const BASE = '*/admin/v1';

// ---------------------------------------------------------------- session

interface MockSession {
  adminId: string;
  csrfToken: string;
}

const SESSION_KEY = 'tekma.mock.session';
let session: MockSession | null = null;
let loaded = false;

function storage(): Storage | null {
  try {
    return typeof window !== 'undefined' && typeof window.sessionStorage !== 'undefined' && process.env.NODE_ENV !== 'test' ? window.sessionStorage : null;
  } catch {
    return null;
  }
}

export function getSession(): MockSession | null {
  if (!loaded) {
    loaded = true;
    const raw = storage()?.getItem(SESSION_KEY);
    if (raw) {
      try {
        session = JSON.parse(raw) as MockSession;
      } catch {
        session = null;
      }
    }
  }
  return session;
}

export function setSession(next: MockSession | null) {
  session = next;
  loaded = true;
  const s = storage();
  if (!s) return;
  if (next) s.setItem(SESSION_KEY, JSON.stringify(next));
  else s.removeItem(SESSION_KEY);
}

export function startSession(adminId: string): MockSession {
  const s = { adminId, csrfToken: newId().replaceAll('-', '') };
  setSession(s);
  return s;
}

/** Tests: log in as one of the seeded demo admins without the TOTP dance. */
export function loginAs(email: string) {
  const admin = db.admins.find((a) => a.email === email);
  if (!admin) throw new Error(`no mock admin ${email}`);
  return startSession(admin.id);
}

// ------------------------------------------------------------ permissions

export const ALL_PERMISSIONS: Permission[] = [
  'tenants.read',
  'tenants.write',
  'tenants.kyc',
  'apikeys.manage',
  'lines.read',
  'lines.write',
  'providers.read',
  'providers.manage',
  'wallet.read',
  'wallet.topup.create',
  'wallet.topup.approve',
  'wallet.adjust.create',
  'wallet.adjust.approve',
  'pricelists.read',
  'pricelists.write',
  'templates.read',
  'templates.review',
  'admins.read',
  'admins.manage',
  'audit.read',
  'settings.read',
  'settings.manage',
  'messages.read',
  'messages.manage',
  'moderation.review',
  'smart.manage',
  'voice.manage',
  'reports.read',
  'kyc.review',
  'kyc.export',
  'support.manage',
];

/** Mirrors RoleName.x-role-permissions in core.yaml. */
export const ROLE_PERMISSIONS: Record<RoleName, Permission[]> = {
  super_admin: ALL_PERMISSIONS,
  finance: [
    'wallet.read',
    'wallet.topup.create',
    'wallet.topup.approve',
    'wallet.adjust.create',
    'wallet.adjust.approve',
    'pricelists.read',
    'pricelists.write',
    'tenants.read',
    'reports.read',
    'audit.read',
  ],
  support: ['tenants.read', 'tenants.write', 'apikeys.manage', 'lines.read', 'templates.read', 'messages.read', 'support.manage'],
  compliance: [
    'tenants.read',
    'tenants.kyc',
    'templates.read',
    'templates.review',
    'moderation.review',
    'messages.read',
    'audit.read',
    'kyc.review',
    'kyc.export',
  ],
  operations: [
    'providers.read',
    'providers.manage',
    'lines.read',
    'lines.write',
    'messages.read',
    'messages.manage',
    'settings.read',
    'reports.read',
    'voice.manage',
    'smart.manage',
  ],
  read_only: [
    'tenants.read',
    'lines.read',
    'providers.read',
    'wallet.read',
    'pricelists.read',
    'templates.read',
    'admins.read',
    'audit.read',
    'settings.read',
    'messages.read',
    'reports.read',
  ],
};

export function permissionsOf(admin: Pick<MockAdmin, 'roles'>): Permission[] {
  const set = new Set<Permission>();
  for (const r of admin.roles) for (const p of ROLE_PERMISSIONS[r]) set.add(p);
  return ALL_PERMISSIONS.filter((p) => set.has(p));
}

// -------------------------------------------------------------- responses

const TITLES: Record<number, string> = {
  400: 'Bad Request',
  401: 'Unauthorized',
  403: 'Forbidden',
  404: 'Not Found',
  409: 'Conflict',
  413: 'Payload Too Large',
  422: 'Unprocessable Entity',
  429: 'Too Many Requests',
  502: 'Bad Gateway',
};

export function problem(status: number, code: string, extra: { detail?: string; errors?: ProblemFieldError[]; headers?: Record<string, string> } = {}) {
  const body: Problem = {
    type: `https://docs.tekmapayamak.ir/errors/${code}`,
    title: TITLES[status] ?? 'Error',
    status,
    code,
    requestId: newId().slice(0, 16),
    ...(extra.detail ? { detail: extra.detail } : {}),
    ...(extra.errors ? { errors: extra.errors } : {}),
  };
  return HttpResponse.json(body, { status, headers: { 'Content-Type': 'application/problem+json', ...extra.headers } });
}

export function validation(errors: ProblemFieldError[]) {
  return problem(422, 'validation_failed', { errors });
}

export const json = <T extends DefaultBodyType>(body: T, status = 200) => HttpResponse.json(body, { status });
export const noContent = () => new HttpResponse(null, { status: 204 });

export function paginate<T>(items: T[], url: URL) {
  const limit = Math.min(Math.max(Number(url.searchParams.get('limit') ?? 50) || 50, 1), 200);
  const offset = Number(url.searchParams.get('cursor') ?? 0) || 0;
  const slice = items.slice(offset, offset + limit);
  const next = offset + limit < items.length ? String(offset + limit) : null;
  return { items: slice, nextCursor: next };
}

export function bounded<T>(items: T[]) {
  return { items, nextCursor: null };
}

export function audit(actor: MockAdmin | null, action: string, entityType: string, entityId: string | null, before?: unknown, after?: unknown) {
  db.auditLogs.unshift({
    id: newId(),
    actorType: actor ? 'admin' : 'system',
    actorId: actor?.id ?? null,
    actorName: actor?.name ?? null,
    action,
    entityType,
    entityId,
    before: (before as Record<string, unknown> | undefined) ?? null,
    after: (after as Record<string, unknown> | undefined) ?? null,
    ip: '127.0.0.1',
    requestId: newId().slice(0, 16),
    createdAt: nowIso(),
  });
}

// ------------------------------------------------------------------ routes

const MOCK_DELAY_MS = process.env.NODE_ENV === 'test' ? 0 : 250;

export interface RouteContext<P extends PathParams, B> {
  request: StrictRequest<DefaultBodyType>;
  params: P;
  url: URL;
  admin: MockAdmin;
  /** Parsed JSON body (undefined for GET/DELETE and multipart). */
  body: B;
}

type Method = 'get' | 'post' | 'put' | 'patch' | 'delete';

/**
 * A handler for an authenticated operation. `permission` is the operation's
 * `x-permission`; null = session only (/auth/*).
 */
export function route<P extends PathParams = PathParams, B = undefined>(
  method: Method,
  path: string,
  permission: Permission | null,
  resolver: (ctx: RouteContext<P, B>) => Response | Promise<Response>,
) {
  return http[method](`${BASE}${path}`, async ({ request, params }) => {
    if (MOCK_DELAY_MS) await delay(MOCK_DELAY_MS);
    const s = getSession();
    const admin = s ? db.admins.find((a) => a.id === s.adminId) : undefined;
    if (!s || !admin || admin.status !== 'active') {
      if (s) setSession(null);
      return problem(401, 'unauthorized');
    }
    if (method !== 'get' && request.headers.get('X-CSRF-Token') !== s.csrfToken) {
      return problem(403, 'csrf_failed', { detail: 'send X-CSRF-Token from /auth/me' });
    }
    const isAuthPath = path.startsWith('/auth/');
    if (!isAuthPath && admin.mustChangePassword) {
      return problem(403, 'password_change_required');
    }
    if (permission && !permissionsOf(admin).includes(permission)) {
      return problem(403, 'forbidden', { detail: `missing permission ${permission}` });
    }
    let body: unknown = undefined;
    const type = request.headers.get('content-type') ?? '';
    if (method !== 'get' && method !== 'delete' && type.includes('application/json')) {
      try {
        body = await request.clone().json();
      } catch {
        return problem(400, 'invalid_json', { errors: [{ field: '', code: 'malformed_json', message: 'malformed JSON' }] });
      }
    }
    return resolver({ request, params: params as P, url: new URL(request.url), admin, body: body as B });
  });
}

/** Unauthenticated pre-session operation (login, TOTP). */
export function publicRoute<B>(
  method: Method,
  path: string,
  resolver: (ctx: { request: StrictRequest<DefaultBodyType>; body: B }) => Response | Promise<Response>,
) {
  return http[method](`${BASE}${path}`, async ({ request }) => {
    if (MOCK_DELAY_MS) await delay(MOCK_DELAY_MS);
    let body: unknown;
    try {
      body = await request.clone().json();
    } catch {
      return problem(400, 'invalid_json', { errors: [{ field: '', code: 'malformed_json', message: 'malformed JSON' }] });
    }
    return resolver({ request, body: body as B });
  });
}

/** PATCH helper: copies present keys (null included) from body onto target. */
export function applyPatch<T extends object>(target: T, body: object, keys: readonly (keyof T & string)[]) {
  for (const k of keys) {
    if (Object.prototype.hasOwnProperty.call(body, k)) {
      (target as Record<string, unknown>)[k] = (body as Record<string, unknown>)[k];
    }
  }
}

export function isIranMobile(v: unknown): v is string {
  return typeof v === 'string' && /^(\+?98|0)?9\d{9}$/.test(v.replace(/[\s-]/g, ''));
}

export function canonicalMobile(v: string) {
  const d = v.replace(/[\s-]/g, '').replace(/^\+/, '');
  if (d.startsWith('98')) return d;
  if (d.startsWith('0')) return `98${d.slice(1)}`;
  return `98${d}`;
}
