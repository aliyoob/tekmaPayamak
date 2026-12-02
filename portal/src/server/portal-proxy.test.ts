// @vitest-environment node
import { createServer, type IncomingMessage, type Server } from 'node:http';
import type { AddressInfo } from 'node:net';
import { server as msw } from '@/mocks/server';
import { DEV_PORTAL_API_ORIGIN, proxyPortalRequest, upstreamOrigin } from './portal-proxy';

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
        if (req.url?.startsWith('/portal/v1/messages/export')) {
          res.setHeader('content-type', 'text/csv; charset=utf-8');
          res.setHeader('content-disposition', 'attachment; filename="messages.csv"');
          res.end('\uFEFFگیرنده,وضعیت\n989121234567,DELIVERED\n');
          return;
        }
        res.setHeader('content-type', 'application/json');
        res.setHeader('set-cookie', ['tekma_portal_session=abc; Path=/portal/v1; HttpOnly', 'other=1; Path=/']);
        res.setHeader('retry-after', '9');
        res.statusCode = req.url?.startsWith('/portal/v1/auth/login') ? 429 : 200;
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

describe('proxyPortalRequest', () => {
  it('forwards method, path, query, headers and body to the origin read at request time', async () => {
    const req = new Request('http://panel.example/portal/v1/tenants?limit=5', {
      method: 'POST',
      headers: {
        cookie: 'tekma_portal_session=old',
        'x-csrf-token': 'tok',
        'x-forwarded-for': '203.0.113.9',
        'proxy-authorization': 'Basic eDp5',
        'content-type': 'application/json',
      },
      body: JSON.stringify({ name: 'مشتری' }),
    });
    const res = await proxyPortalRequest(req, { origin, nodeEnv: 'production' });
    expect(seen.method).toBe('POST');
    expect(seen.url).toBe('/portal/v1/tenants?limit=5');
    expect(seen.headers.cookie).toBe('tekma_portal_session=old');
    expect(seen.headers['x-csrf-token']).toBe('tok');
    expect(seen.headers['x-forwarded-for']).toBe('203.0.113.9');
    expect(seen.headers['proxy-authorization']).toBeUndefined();
    expect(JSON.parse(seen.body)).toEqual({ name: 'مشتری' });
    expect(res.status).toBe(200);
    expect(res.headers.getSetCookie()).toEqual(['tekma_portal_session=abc; Path=/portal/v1; HttpOnly', 'other=1; Path=/']);
    expect(await res.json()).toEqual({ ok: true });
  });

  it('streams multipart uploads with their boundary', async () => {
    const form = new FormData();
    form.append('type', 'national_card');
    form.append('file', new Blob(['%PDF-1.4 fake'], { type: 'application/pdf' }), 'card.pdf');
    const res = await proxyPortalRequest(new Request('http://panel.example/portal/v1/kyc/documents', { method: 'POST', body: form }), { origin });
    expect(res.status).toBe(200);
    expect(seen.headers['content-type']).toMatch(/^multipart\/form-data; boundary=/);
    expect(seen.headers['transfer-encoding']).toBe('chunked');
    expect(seen.body).toContain('name="file"; filename="card.pdf"');
    expect(seen.body).toContain('%PDF-1.4 fake');
  });

  it('passes CSV downloads through untouched', async () => {
    const res = await proxyPortalRequest(new Request('http://panel.example/portal/v1/messages/export?status=DELIVERED'), { origin });
    expect(seen.url).toBe('/portal/v1/messages/export?status=DELIVERED');
    expect(res.headers.get('content-type')).toBe('text/csv; charset=utf-8');
    expect(res.headers.get('content-disposition')).toBe('attachment; filename="messages.csv"');
    const bytes = new Uint8Array(await res.arrayBuffer());
    expect(Array.from(bytes.slice(0, 3))).toEqual([0xef, 0xbb, 0xbf]);
    expect(new TextDecoder().decode(bytes)).toContain('989121234567,DELIVERED');
  });

  it('forwards the client address headers', async () => {
    await proxyPortalRequest(
      new Request('http://panel.example/portal/v1/auth/me', {
        headers: {
          'x-forwarded-for': '198.51.100.7, 10.0.0.2',
          'x-forwarded-proto': 'https',
          'x-forwarded-host': 'panel.tekma.ir',
          cookie: 'tekma_portal_session=s',
        },
      }),
      { origin },
    );
    expect(seen.headers['x-forwarded-for']).toBe('198.51.100.7, 10.0.0.2');
    expect(seen.headers['x-forwarded-proto']).toBe('https');
    expect(seen.headers['x-forwarded-host']).toBe('panel.tekma.ir');
    expect(seen.headers.cookie).toBe('tekma_portal_session=s');
    expect(seen.headers['accept-encoding']).toBe('identity');
  });

  it('passes errors and their headers through', async () => {
    const res = await proxyPortalRequest(new Request('http://panel.example/portal/v1/auth/login', { method: 'POST', body: '{}' }), {
      origin,
    });
    expect(res.status).toBe(429);
    expect(res.headers.get('retry-after')).toBe('9');
  });

  it('answers 504 upstream_timeout when the API is too slow', async () => {
    delayMs = 300;
    const res = await proxyPortalRequest(new Request('http://panel.example/portal/v1/auth/me'), { origin, timeoutMs: '50' });
    expect(res.status).toBe(504);
    expect((await res.json()).code).toBe('upstream_timeout');
  });

  it('answers 502 upstream_unavailable when the API is down', async () => {
    const res = await proxyPortalRequest(new Request('http://panel.example/portal/v1/auth/me'), { origin: 'http://127.0.0.1:9' });
    expect(res.status).toBe(502);
    expect((await res.json()).code).toBe('upstream_unavailable');
  });

  it('answers 503 when production has no origin', async () => {
    const res = await proxyPortalRequest(new Request('http://panel.example/portal/v1/auth/me'), { nodeEnv: 'production' });
    expect(res.status).toBe(503);
    expect((await res.json()).code).toBe('portal_api_not_configured');
  });
});

describe('upstreamOrigin', () => {
  it('falls back to the dev API only outside production', () => {
    expect(upstreamOrigin({ nodeEnv: 'development' })?.toString()).toBe(new URL(DEV_PORTAL_API_ORIGIN).toString());
    expect(upstreamOrigin({ nodeEnv: 'production' })).toBeNull();
  });
  it('rejects values that are not a plain http(s) origin', () => {
    expect(upstreamOrigin({ origin: 'ftp://x' })).toBeNull();
    expect(upstreamOrigin({ origin: 'http://u:p@x' })).toBeNull();
    expect(upstreamOrigin({ origin: 'not a url' })).toBeNull();
    expect(upstreamOrigin({ origin: ' http://10.0.0.5:8081 ' })?.host).toBe('10.0.0.5:8081');
  });
});
