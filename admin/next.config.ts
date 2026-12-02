import type { NextConfig } from 'next';
import { PHASE_PRODUCTION_BUILD, PHASE_PRODUCTION_SERVER } from 'next/constants';
import { mockBuildError } from './src/lib/api-mode';

// Real mode: the browser calls /admin/v1 on this origin and the route handler
// src/app/admin/v1/[...path]/route.ts proxies it to core's Admin API, so the
// HttpOnly SameSite=Strict session cookie stays first-party. The upstream
// (ADMIN_API_ORIGIN) is read per request, not here: a rewrite's destination
// would be frozen into the build. In mock mode MSW answers in the browser
// before the request leaves it.
export default function config(phase: string): NextConfig {
  if (phase === PHASE_PRODUCTION_BUILD) {
    const err = mockBuildError(process.env.NEXT_PUBLIC_API_MODE, process.env.ALLOW_MOCK_BUILD);
    if (err) throw new Error(err);
  }
  if (phase === PHASE_PRODUCTION_SERVER && !process.env.ADMIN_API_ORIGIN) {
    console.warn('ADMIN_API_ORIGIN is not set: /admin/v1 answers 503 until it is (real-mode builds need it at runtime).');
  }
  return {
    reactStrictMode: true,
    poweredByHeader: false,
    // `next dev` would otherwise write an AGENTS.md into the project on every start.
    agentRules: false,
  };
}
