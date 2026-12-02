/**
 * The single HTTP client behind every generated orval function (see
 * orval.config.ts `override.mutator`).
 *
 * - Sends `X-CSRF-Token` on every non-GET request once a session exists
 *   (token from /auth/me, /auth/login `done` or /auth/totp/verify, see
 *   setCsrfToken).
 * - Turns non-2xx answers into ApiError carrying the RFC 9457 problem, so the
 *   UI can render a Persian message by `code` (src/lib/errors.ts).
 * - Reports session-level failures (401 `unauthorized`, 403
 *   `password_change_required`) to the auth layer through onSessionProblem.
 */
import type { Problem } from './core/model/problem';

export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  readonly problem: Problem | null;
  /** Seconds, from Retry-After on 429. */
  readonly retryAfter: number | null;

  constructor(status: number, problem: Problem | null, retryAfter: number | null = null) {
    super(problem?.detail ?? problem?.title ?? problem?.code ?? `HTTP ${status}`);
    this.name = 'ApiError';
    this.status = status;
    this.code = problem?.code ?? (status === 0 ? 'network_error' : `http_${status}`);
    this.problem = problem;
    this.retryAfter = retryAfter;
  }

  get fieldErrors() {
    return this.problem?.errors ?? [];
  }
}

export const isApiError = (e: unknown): e is ApiError => e instanceof ApiError;

/** orval wraps every error type with this (see generated `ErrorType<…>`). */
export type ErrorType<_E> = ApiError;
export type BodyType<B> = B;

// ------------------------------------------------------------------ CSRF

let csrfToken: string | null = null;

export function setCsrfToken(token: string | null) {
  csrfToken = token;
}

export function getCsrfToken() {
  return csrfToken;
}

/**
 * Problem codes that mean "the CSRF header was missing or stale": core
 * answers 403 `csrf_failed` (not yet in core.yaml, see docs/handoff/admin.md).
 * Retry once after refreshing the token from /auth/me.
 */
const CSRF_CODES = new Set(['csrf_invalid', 'csrf_failed', 'invalid_csrf_token', 'csrf_token_invalid']);

type CsrfRefresher = () => Promise<string | null>;
let csrfRefresher: CsrfRefresher | null = null;

export function setCsrfRefresher(fn: CsrfRefresher | null) {
  csrfRefresher = fn;
}

// ------------------------------------------------- session-level problems

export type SessionProblem = 'unauthorized' | 'password_change_required';
type SessionListener = (problem: SessionProblem, error: ApiError) => void;
const sessionListeners = new Set<SessionListener>();

export function onSessionProblem(listener: SessionListener) {
  sessionListeners.add(listener);
  return () => {
    sessionListeners.delete(listener);
  };
}

const AUTH_PREFIX = '/admin/v1/auth/';
/** Endpoints whose 401 is an answer (wrong password/code), not an expired session. */
const PRE_SESSION_PATHS = ['/admin/v1/auth/login', '/admin/v1/auth/totp/verify', '/admin/v1/auth/totp/enroll'];

const SAFE_METHODS = new Set(['GET', 'HEAD', 'OPTIONS']);

function resolveUrl(url: string) {
  // Relative URLs work in the browser; Node's fetch (tests) needs an origin.
  if (url.startsWith('/') && typeof window !== 'undefined' && window.location?.origin?.startsWith('http')) {
    return new URL(url, window.location.origin).toString();
  }
  return url;
}

function pathOf(url: string) {
  try {
    return new URL(url, 'http://local').pathname;
  } catch {
    return url;
  }
}

async function readProblem(res: Response): Promise<Problem | null> {
  const type = res.headers.get('content-type') ?? '';
  if (!type.includes('json')) return null;
  try {
    const body: unknown = await res.json();
    if (body && typeof body === 'object' && 'code' in body) return body as Problem;
    return null;
  } catch {
    return null;
  }
}

async function send(url: string, init: RequestInit, method: string): Promise<Response> {
  const headers = new Headers(init.headers);
  if (!SAFE_METHODS.has(method) && csrfToken && !headers.has('X-CSRF-Token')) {
    headers.set('X-CSRF-Token', csrfToken);
  }
  try {
    return await fetch(resolveUrl(url), { ...init, method, headers, credentials: 'same-origin' });
  } catch (cause) {
    if (cause instanceof DOMException && cause.name === 'AbortError') throw cause;
    throw new ApiError(0, null);
  }
}

export const apiFetch = async <T>(url: string, init: RequestInit = {}): Promise<T> => {
  const method = (init.method ?? 'GET').toUpperCase();
  let res = await send(url, init, method);

  if (!res.ok) {
    let problem = await readProblem(res);
    if (res.status === 403 && problem && CSRF_CODES.has(problem.code) && csrfRefresher) {
      const fresh = await csrfRefresher();
      if (fresh) {
        setCsrfToken(fresh);
        const headers = new Headers(init.headers);
        headers.delete('X-CSRF-Token');
        res = await send(url, { ...init, headers }, method);
        if (res.ok) return parseBody<T>(res);
        problem = await readProblem(res);
      }
    }
    const retryAfter = Number(res.headers.get('retry-after'));
    const error = new ApiError(res.status, problem, Number.isFinite(retryAfter) && retryAfter > 0 ? retryAfter : null);
    const path = pathOf(url);
    if (res.status === 401 && !PRE_SESSION_PATHS.includes(path) && error.code === 'unauthorized') {
      sessionListeners.forEach((l) => l('unauthorized', error));
    } else if (res.status === 403 && error.code === 'password_change_required' && !path.startsWith(AUTH_PREFIX)) {
      sessionListeners.forEach((l) => l('password_change_required', error));
    }
    throw error;
  }

  return parseBody<T>(res);
};

async function parseBody<T>(res: Response): Promise<T> {
  if (res.status === 204 || res.status === 205) return undefined as T;
  const type = res.headers.get('content-type') ?? '';
  if (type.includes('json')) {
    const text = await res.text();
    return (text ? JSON.parse(text) : undefined) as T;
  }
  return (await res.blob()) as T;
}
