import { proxyPortalRequest } from '@/server/portal-proxy';

// Real mode: /portal/v1/* is proxied to the Portal API at request time
// (PORTAL_API_ORIGIN is read per request, not baked into the build). In mock
// mode MSW answers these paths in the browser before they reach the server.
export const dynamic = 'force-dynamic';
export const runtime = 'nodejs';

const handler = (req: Request) => proxyPortalRequest(req);

export { handler as GET, handler as POST, handler as PUT, handler as PATCH, handler as DELETE, handler as HEAD, handler as OPTIONS };
