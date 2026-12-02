import { proxyAdminRequest } from '@/server/admin-proxy';

// Real mode: /admin/v1/* is proxied to core's Admin API at request time
// (ADMIN_API_ORIGIN is read per request, not baked into the build). In mock
// mode MSW answers these paths in the browser before they reach the server.
export const dynamic = 'force-dynamic';
export const runtime = 'nodejs';

const handler = (req: Request) => proxyAdminRequest(req);

export { handler as GET, handler as POST, handler as PUT, handler as PATCH, handler as DELETE, handler as HEAD, handler as OPTIONS };
