/**
 * Server-side proxy of /portal/v1 to the Portal API (real mode).
 *
 * The browser only ever talks to this origin, so the HttpOnly SameSite=Strict
 * session cookie stays first-party. Unlike a next.config.ts rewrite, whose
 * destination is frozen into the build (.next/routes-manifest.json), the
 * upstream is read from PORTAL_API_ORIGIN on every request, so one build can be
 * deployed to any environment.
 *
 * - Method, path, query, headers (cookies, X-CSRF-Token, X-Request-Id …) and
 *   the streamed body are forwarded; hop-by-hop headers are not.
 * - X-Forwarded-For/-Proto/-Host are forwarded as Next received or set them
 *   (Next adds the TCP peer when the request had no X-Forwarded-For). List
 *   this server (and the TLS proxy in front of it, which must append the
 *   client address) in the backend's PORTAL_TRUSTED_PROXIES so login throttling
 *   and audit logs see the real client IP.
 * - The upstream answer (status, headers, every Set-Cookie, streamed body) is
 *   returned unchanged; a timeout or an unreachable upstream becomes a
 *   problem+json the panel shows in Persian (src/lib/errors.ts).
 */

/** Default upstream in development (the portal session's PORTAL_ADDR). */
export const DEV_PORTAL_API_ORIGIN = 'http://127.0.0.1:8587';

/**
 * Default time limit of one proxied request. It must exceed the Portal API's
 * longest operation: the server's WriteTimeout is 60s (a provider check is
 * bounded to 45s), so the backend always answers, even with an error, before
 * the proxy gives up.
 */
export const DEFAULT_TIMEOUT_MS = 70_000;

/** Request headers never forwarded upstream (RFC 9110 §7.6.1, plus host). */
const HOP_BY_HOP = new Set([
  'connection',
  'keep-alive',
  'proxy-authenticate',
  'proxy-authorization',
  'proxy-connection',
  'te',
  'trailer',
  'transfer-encoding',
  'upgrade',
  'host',
  // The body is streamed: the upstream request is chunked.
  'content-length',
  // Asked as identity below, so bodies are passed through untouched.
  'accept-encoding',
]);

/** Response headers dropped (fetch already decoded the body). */
const DROP_RESPONSE = new Set([...HOP_BY_HOP, 'content-encoding', 'set-cookie']);

export type ProxyEnv = {
  /** PORTAL_API_ORIGIN, e.g. http://10.0.0.5:8081 (no path). */
  origin?: string;
  /** PORTAL_API_TIMEOUT_MS. */
  timeoutMs?: string;
  /** NODE_ENV: without an origin, development falls back to DEV_PORTAL_API_ORIGIN. */
  nodeEnv?: string;
};

export function proxyEnvFromProcess(): ProxyEnv {
  return {
    origin: process.env.PORTAL_API_ORIGIN,
    timeoutMs: process.env.PORTAL_API_TIMEOUT_MS,
    nodeEnv: process.env.NODE_ENV,
  };
}

function problem(status: number, code: string, title: string, detail?: string): Response {
  return new Response(JSON.stringify({ type: `https://docs.tekmapayamak.ir/errors/${code}`, title, status, code, detail }), {
    status,
    headers: { 'content-type': 'application/problem+json; charset=utf-8', 'cache-control': 'no-store' },
  });
}

/** Resolves the upstream origin, or null when it is missing or invalid. */
export function upstreamOrigin(env: ProxyEnv): URL | null {
  const raw = env.origin?.trim() || (env.nodeEnv === 'production' ? '' : DEV_PORTAL_API_ORIGIN);
  if (!raw) return null;
  try {
    const u = new URL(raw);
    if ((u.protocol !== 'http:' && u.protocol !== 'https:') || u.username || u.password || u.search || u.hash) {
      return null;
    }
    return u;
  } catch {
    return null;
  }
}

function timeoutOf(env: ProxyEnv): number {
  const n = Number(env.timeoutMs);
  return Number.isFinite(n) && n > 0 ? n : DEFAULT_TIMEOUT_MS;
}

/** Forwards req (a request for /portal/v1/…) to the Portal API. */
export async function proxyPortalRequest(req: Request, env: ProxyEnv = proxyEnvFromProcess()): Promise<Response> {
  const origin = upstreamOrigin(env);
  if (!origin) {
    console.error('portal proxy: PORTAL_API_ORIGIN is not set to an http(s) origin; /portal/v1 cannot be served');
    return problem(503, 'portal_api_not_configured', 'Portal API origin is not configured');
  }
  const incoming = new URL(req.url);
  const target = new URL(incoming.pathname + incoming.search, origin);

  const headers = new Headers();
  req.headers.forEach((value, key) => {
    if (!HOP_BY_HOP.has(key.toLowerCase())) headers.append(key, value);
  });
  headers.set('accept-encoding', 'identity');

  const timeout = timeoutOf(env);
  const signal = AbortSignal.any([req.signal, AbortSignal.timeout(timeout)]);
  const hasBody = req.method !== 'GET' && req.method !== 'HEAD' && req.body !== null;
  let upstream: Response;
  try {
    upstream = await fetch(target, {
      method: req.method,
      headers,
      body: hasBody ? req.body : undefined,
      redirect: 'manual',
      signal,
      cache: 'no-store',
      // Streams the request body (Node's fetch requires it for a stream).
      ...(hasBody ? { duplex: 'half' } : {}),
    } as RequestInit);
  } catch (err) {
    if (req.signal.aborted) {
      // The browser went away; nobody reads this answer.
      return problem(499, 'client_closed', 'Client closed the request');
    }
    if (err instanceof Error && (err.name === 'TimeoutError' || err.name === 'AbortError')) {
      console.error(`portal proxy: ${req.method} ${incoming.pathname} timed out after ${timeout}ms`);
      return problem(504, 'upstream_timeout', 'The Portal API did not answer in time');
    }
    console.error(`portal proxy: ${req.method} ${incoming.pathname} failed:`, err);
    return problem(502, 'upstream_unavailable', 'The Portal API is unreachable');
  }

  const out = new Headers();
  upstream.headers.forEach((value, key) => {
    if (!DROP_RESPONSE.has(key.toLowerCase())) out.append(key, value);
  });
  for (const cookie of upstream.headers.getSetCookie()) out.append('set-cookie', cookie);
  return new Response(upstream.body, { status: upstream.status, statusText: upstream.statusText, headers: out });
}
