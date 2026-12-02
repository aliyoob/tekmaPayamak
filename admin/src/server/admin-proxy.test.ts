// @vitest-environment node
import { createServer, type IncomingMessage, type Server } from 'node:http';
import type { AddressInfo } from 'node:net';
import { server as msw } from '@/mocks/server';
import { DEV_ADMIN_API_ORIGIN, proxyAdminRequest, upstreamOrigin } from './admin-proxy';

// These tests talk to a real local HTTP server: no MSW interception.
beforeAll(() => msw.close());

type Seen = { method?: string; url?: string; headers: IncomingMessage['headers']; body: string };

let server: Server;
let origin: string;
let seen: Seen;
let delayMs = 0;

beforeAll(async () => {
  server = createServer((req, res) => {
    const chunks: Buffer[] = [];
    req.on('data', (c: Buffer) => chunks.push(c));
    req.on('end', () => {
      seen = { method: req.method, url: req.url, headers: req.headers, body: Buffer.concat(chunks).toString() };
      setTimeout(() => {
        res.setHeader('content-type', 'application/json');
        res.setHeader('set-cookie', ['tekma_admin_session=abc; Path=/admin/v1; HttpOnly', 'other=1; Path=/']);
        res.setHeader('retry-after', '9');
        res.statusCode = req.url?.startsWith('/admin/v1/auth/login') ? 429 : 200;
        res.end(JSON.stringify({ ok: true }));
      }, delayMs);
    });
  });
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  origin = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
});

afterAll(() => new Promise<void>((resolve) => server.close(() => resolve())));

beforeEach(() => {
  delayMs = 0;
});

describe('proxyAdminRequest', () => {
  it('forwards method, path, query, headers and body to the origin read at request time', async () => {
    const req = new Request('http://panel.example/admin/v1/tenants?limit=5', {
      method: 'POST',
      headers: {
        cookie: 'tekma_admin_session=old',
        'x-csrf-token': 'tok',
        'x-forwarded-for': '203.0.113.9',
        'proxy-authorization': 'Basic eDp5',
        'content-type': 'application/json',
      },
      body: JSON.stringify({ name: 'مشتری' }),
    });
    const res = await proxyAdminRequest(req, { origin, nodeEnv: 'production' });
    expect(seen.method).toBe('POST');
    expect(seen.url).toBe('/admin/v1/tenants?limit=5');
    expect(seen.headers.cookie).toBe('tekma_admin_session=old');
    expect(seen.headers['x-csrf-token']).toBe('tok');
    expect(seen.headers['x-forwarded-for']).toBe('203.0.113.9');
    expect(seen.headers['proxy-authorization']).toBeUndefined();
    expect(JSON.parse(seen.body)).toEqual({ name: 'مشتری' });
    expect(res.status).toBe(200);
    expect(res.headers.getSetCookie()).toEqual(['tekma_admin_session=abc; Path=/admin/v1; HttpOnly', 'other=1; Path=/']);
    expect(await res.json()).toEqual({ ok: true });
  });

  it('passes errors and their headers through', async () => {
    const res = await proxyAdminRequest(new Request('http://panel.example/admin/v1/auth/login', { method: 'POST', body: '{}' }), {
      origin,
    });
    expect(res.status).toBe(429);
    expect(res.headers.get('retry-after')).toBe('9');
  });

  it('answers 504 upstream_timeout when the API is too slow', async () => {
    delayMs = 300;
    const res = await proxyAdminRequest(new Request('http://panel.example/admin/v1/auth/me'), { origin, timeoutMs: '50' });
    expect(res.status).toBe(504);
    expect((await res.json()).code).toBe('upstream_timeout');
  });

  it('answers 502 upstream_unavailable when the API is down', async () => {
    const res = await proxyAdminRequest(new Request('http://panel.example/admin/v1/auth/me'), { origin: 'http://127.0.0.1:9' });
    expect(res.status).toBe(502);
    expect((await res.json()).code).toBe('upstream_unavailable');
  });

  it('answers 503 when production has no origin', async () => {
    const res = await proxyAdminRequest(new Request('http://panel.example/admin/v1/auth/me'), { nodeEnv: 'production' });
    expect(res.status).toBe(503);
    expect((await res.json()).code).toBe('admin_api_not_configured');
  });
});

describe('upstreamOrigin', () => {
  it('falls back to the dev API only outside production', () => {
    expect(upstreamOrigin({ nodeEnv: 'development' })?.toString()).toBe(new URL(DEV_ADMIN_API_ORIGIN).toString());
    expect(upstreamOrigin({ nodeEnv: 'production' })).toBeNull();
  });
  it('rejects values that are not a plain http(s) origin', () => {
    expect(upstreamOrigin({ origin: 'ftp://x' })).toBeNull();
    expect(upstreamOrigin({ origin: 'http://u:p@x' })).toBeNull();
    expect(upstreamOrigin({ origin: 'not a url' })).toBeNull();
    expect(upstreamOrigin({ origin: ' http://10.0.0.5:8081 ' })?.host).toBe('10.0.0.5:8081');
  });
});
