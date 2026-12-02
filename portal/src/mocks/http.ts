/**
 * Helpers that make MSW handlers behave like the Portal API: session cookie
 * (simulated), CSRF header on mutations, the active account, `x-permission`
 * checks by role, problem+json errors and cursor pagination.
 */
import { delay, http, HttpResponse, type DefaultBodyType, type PathParams, type StrictRequest } from 'msw';
import type { Permission, Problem, ProblemFieldError, Role } from '@/api/generated/model';
import { db, newId, type MockAccount, type MockUser } from './db';

export const BASE = '*/portal/v1';

// ---------------------------------------------------------------- session

export interface MockSession {
  id: string;
  userId: string;
  /** The active account (null when the user belongs to none). */
  accountId: string | null;
  csrfToken: string;
  remember: boolean;
  createdAt: string;
}

const SESSION_KEY = 'tekma.portal.mock.session';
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

export function startSession(user: MockUser, remember = false): MockSession {
  const first = db.memberships.find((m) => m.userId === user.id);
  const s: MockSession = {
    id: newId(),
    userId: user.id,
    accountId: first?.accountId ?? null,
    csrfToken: newId().replaceAll('-', ''),
    remember,
    createdAt: new Date().toISOString(),
  };
  setSession(s);
  return s;
}

/** Tests: log in as a seeded demo user by mobile (e.g. DEMO.owner.mobile) without the OTP dance. */
export function loginAs(mobile: string) {
  const user = db.users.find((u) => u.mobile === mobile);
  if (!user) throw new Error(`no mock user ${mobile}`);
  return startSession(user);
}

// ------------------------------------------------------------ permissions

/** Mirrors Role.x-role-permissions in openapi.yaml. */
export const ROLE_PERMISSIONS: Record<Role, Permission[]> = {
  owner: [
    'account.manage',
    'activity.read',
    'team.manage',
    'kyc.manage',
    'wallet.read',
    'wallet.pay',
    'messages.send',
    'messages.read',
    'templates.manage',
    'contacts.read',
    'contacts.manage',
    'lines.request',
    'developers.manage',
    'support.use',
  ],
  admin: [
    'account.manage',
    'activity.read',
    'team.manage',
    'kyc.manage',
    'wallet.read',
    'wallet.pay',
    'messages.send',
    'messages.read',
    'templates.manage',
    'contacts.read',
    'contacts.manage',
    'lines.request',
    'developers.manage',
    'support.use',
  ],
  finance: ['wallet.read', 'wallet.pay', 'messages.read', 'support.use'],
  sender: ['messages.send', 'messages.read', 'templates.manage', 'contacts.read', 'contacts.manage', 'support.use'],
  developer: ['messages.read', 'templates.manage', 'developers.manage', 'support.use'],
  viewer: ['wallet.read', 'messages.read', 'contacts.read', 'support.use'],
};

export function roleIn(userId: string, accountId: string | null): Role | null {
  if (!accountId) return null;
  return db.memberships.find((m) => m.userId === userId && m.accountId === accountId)?.role ?? null;
}

// -------------------------------------------------------------- responses

const TITLES: Record<number, string> = {
  400: 'Bad Request',
  401: 'Unauthorized',
  403: 'Forbidden',
  404: 'Not Found',
  409: 'Conflict',
  410: 'Gone',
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

export const validation = (errors: ProblemFieldError[]) => problem(422, 'validation_failed', { errors });
export const notFound = () => problem(404, 'not_found');
export const json = <T extends DefaultBodyType>(body: T, status = 200) => HttpResponse.json(body, { status });
export const noContent = () => new HttpResponse(null, { status: 204 });

/** `{items, nextCursor}` with an offset cursor, honouring `limit` (1–200, default 50). */
export function paginate<T>(items: readonly T[], url: URL, defaultLimit = 50) {
  const limit = Math.min(Math.max(Number(url.searchParams.get('limit') ?? defaultLimit) || defaultLimit, 1), 200);
  const offset = Number(url.searchParams.get('cursor') ?? 0) || 0;
  const slice = items.slice(offset, offset + limit);
  const next = offset + limit < items.length ? String(offset + limit) : null;
  return { items: slice, nextCursor: next };
}

/** A bounded list (no pagination). */
export const bounded = <T>(items: readonly T[]) => ({ items: [...items], nextCursor: null });

/** `from`/`to` query filters on an ISO timestamp field. */
export function inRange(iso: string, url: URL) {
  const from = url.searchParams.get('from');
  const to = url.searchParams.get('to');
  if (from && iso < from) return false;
  if (to && iso >= to) return false;
  return true;
}

// ------------------------------------------------------------------ routes

const MOCK_DELAY_MS = process.env.NODE_ENV === 'test' ? 0 : 280;

export interface RouteContext<P extends PathParams, B> {
  request: StrictRequest<DefaultBodyType>;
  params: P;
  url: URL;
  session: MockSession;
  user: MockUser;
  /** The active account (always set for account operations). */
  account: MockAccount;
  role: Role | null;
  permissions: Permission[];
  /** Parsed JSON body (undefined for GET/DELETE and multipart). */
  body: B;
}

type Method = 'get' | 'post' | 'put' | 'patch' | 'delete';

/**
 * A handler for an operation with a session.
 * - `access: 'auth'`: any session (the /auth/* operations).
 * - `access: 'session'`: a session with an active account (`x-permission: session`).
 * - a Permission: the caller's role in the active account must hold it.
 * Mutations need `X-CSRF-Token` (403 `csrf_failed`).
 */
export function route<B = unknown, P extends PathParams = PathParams>(
  method: Method,
  path: string,
  access: 'auth' | 'session' | Permission,
  resolver: (ctx: RouteContext<P, B>) => Response | Promise<Response>,
) {
  return http[method](`${BASE}${path}`, async ({ request, params }) => {
    if (MOCK_DELAY_MS) await delay(MOCK_DELAY_MS);
    const s = getSession();
    const user = s ? db.users.find((u) => u.id === s.userId) : undefined;
    if (!s || !user) return problem(401, 'unauthorized');
    if (method !== 'get' && request.headers.get('X-CSRF-Token') !== s.csrfToken) {
      return problem(403, 'csrf_failed', { detail: 'send X-CSRF-Token from /auth/me' });
    }
    const role = roleIn(user.id, s.accountId);
    const account = s.accountId ? db.accounts.find((a) => a.id === s.accountId) : undefined;
    if (access !== 'auth') {
      if (!account || !role) return problem(403, 'no_account');
      if (access !== 'session' && !ROLE_PERMISSIONS[role].includes(access)) {
        return problem(403, 'forbidden', { detail: `missing permission ${access}` });
      }
    }
    let body: unknown = undefined;
    const type = request.headers.get('content-type') ?? '';
    if (method !== 'get' && method !== 'delete' && type.includes('application/json')) {
      // An empty body is no body (acceptCommitment's first call sends none).
      const text = await request.clone().text();
      if (text.trim()) {
        try {
          body = JSON.parse(text);
        } catch {
          return problem(400, 'invalid_json', { errors: [{ field: '', code: 'invalid_format', message: 'malformed JSON' }] });
        }
      }
    }
    return resolver({
      request,
      params: params as P,
      url: new URL(request.url),
      session: s,
      user,
      account: account as MockAccount,
      role,
      permissions: role ? ROLE_PERMISSIONS[role] : [],
      body: body as B,
    });
  });
}

/** Unauthenticated pre-session operation (`security: []`). */
export function publicRoute<B>(
  method: Method,
  path: string,
  resolver: (ctx: { request: StrictRequest<DefaultBodyType>; body: B; url: URL }) => Response | Promise<Response>,
) {
  return http[method](`${BASE}${path}`, async ({ request }) => {
    if (MOCK_DELAY_MS) await delay(MOCK_DELAY_MS);
    let body: unknown;
    try {
      body = method === 'get' ? undefined : await request.clone().json();
    } catch {
      return problem(400, 'invalid_json', { errors: [{ field: '', code: 'invalid_format', message: 'malformed JSON' }] });
    }
    return resolver({ request, body: body as B, url: new URL(request.url) });
  });
}

/** PATCH helper: copies present keys (null included) from body onto target. */
export function applyPatch<T extends object>(target: T, body: object, keys: readonly (keyof T & string)[]) {
  for (const k of keys) {
    if (Object.prototype.hasOwnProperty.call(body, k)) (target as Record<string, unknown>)[k] = (body as Record<string, unknown>)[k];
  }
}

/** Iranian mobile in any common form → 989XXXXXXXXX, or null. */
export function canonicalMobile(v: unknown): string | null {
  if (typeof v !== 'string') return null;
  let d = v
    .replace(/[۰-۹]/g, (c) => String('۰۱۲۳۴۵۶۷۸۹'.indexOf(c)))
    .replace(/[\s\-()]/g, '')
    .replace(/^\+/, '');
  if (d.startsWith('0098')) d = d.slice(2);
  if (d.startsWith('09')) d = `98${d.slice(1)}`;
  else if (d.startsWith('9') && d.length === 10) d = `98${d}`;
  return /^989\d{9}$/.test(d) ? d : null;
}
