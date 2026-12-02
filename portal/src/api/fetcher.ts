/**
 * The single HTTP client behind every generated orval function (see
 * orval.config.ts `override.mutator`).
 *
 * - Sends `X-CSRF-Token` on every non-GET request once a session exists (the
 *   token comes with every Me: /auth/me, login, signup, switch-account; see
 *   setCsrfToken). A 403 `csrf_failed` refreshes it from /auth/me once and
 *   retries.
 * - Turns non-2xx answers into ApiError carrying the RFC 9457 problem, so the
 *   UI can render a Persian message by `code` (src/lib/errors.ts).
 * - Reports session-level failures (401 `unauthorized` outside the pre-session
 *   operations, 403 `no_account`) to the auth layer through onSessionProblem.
 */
import type { Problem, ProblemFieldError } from './generated/model';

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

  get fieldErrors(): ProblemFieldError[] {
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

const CSRF_CODES = new Set(['csrf_failed', 'csrf_invalid']);

type CsrfRefresher = () => Promise<string | null>;
let csrfRefresher: CsrfRefresher | null = null;

/** The auth layer installs a function that reads a fresh token from /auth/me. */
export function setCsrfRefresher(fn: CsrfRefresher | null) {
  csrfRefresher = fn;
}

// ------------------------------------------------- session-level problems

export type SessionProblem = 'unauthorized' | 'no_account';
type SessionListener = (problem: SessionProblem, error: ApiError) => void;
const sessionListeners = new Set<SessionListener>();

export function onSessionProblem(listener: SessionListener) {
  sessionListeners.add(listener);
  return () => {
    sessionListeners.delete(listener);
  };
}

export const API_BASE = '/portal/v1';

/** Operations whose 401 is an answer (wrong password or code), not an expired session. */
const PRE_SESSION_PATHS = new Set(
  [
    '/auth/otp',
    '/auth/signup',
    '/auth/login',
    '/auth/login/otp',
    '/auth/login/totp',
    '/auth/password/reset',
    '/auth/email/verify',
    '/auth/password',
    '/auth/totp/disable',
  ].map((p) => API_BASE + p),
);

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
    if (res.status === 401 && error.code === 'unauthorized' && !PRE_SESSION_PATHS.has(path)) {
      sessionListeners.forEach((l) => l('unauthorized', error));
    } else if (res.status === 403 && error.code === 'no_account') {
      sessionListeners.forEach((l) => l('no_account', error));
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
  // CSV exports and other files.
  return (await res.blob()) as T;
}
