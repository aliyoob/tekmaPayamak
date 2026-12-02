import type { NextConfig } from 'next';

// Real mode: the browser calls /admin/v1 on this origin and Next proxies it to
// core's Admin API, so the HttpOnly SameSite=Strict session cookie stays
// first-party. In mock mode MSW answers in the browser before the rewrite is
// reached.
const adminApiOrigin = process.env.ADMIN_API_ORIGIN ?? 'http://127.0.0.1:8081';

const nextConfig: NextConfig = {
  reactStrictMode: true,
  poweredByHeader: false,
  // `next dev` would otherwise write an AGENTS.md into the project on every start.
  agentRules: false,
  async rewrites() {
    return [
      {
        source: '/admin/v1/:path*',
        destination: `${adminApiOrigin}/admin/v1/:path*`,
      },
    ];
  },
};

export default nextConfig;
