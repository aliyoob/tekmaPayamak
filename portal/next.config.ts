import path from 'node:path';
import type { NextConfig } from 'next';
import { PHASE_PRODUCTION_BUILD, PHASE_PRODUCTION_SERVER } from 'next/constants';
import { mockBuildError } from './src/lib/api-mode';

// Real mode: the browser calls /portal/v1 on this origin and the route handler
// src/app/portal/v1/[...path]/route.ts proxies it to the Portal API, so the
// HttpOnly SameSite=Strict session cookie stays first-party. The upstream
// (PORTAL_API_ORIGIN) is read per request, not here: a rewrite's destination
// would be frozen into the build. In mock mode MSW answers in the browser
// before the request leaves it.
export default function config(phase: string): NextConfig {
  if (phase === PHASE_PRODUCTION_BUILD) {
    const err = mockBuildError(process.env.NEXT_PUBLIC_API_MODE, process.env.ALLOW_MOCK_BUILD);
    if (err) throw new Error(err);
  }
  if (phase === PHASE_PRODUCTION_SERVER && !process.env.PORTAL_API_ORIGIN) {
    console.warn('PORTAL_API_ORIGIN is not set: /portal/v1 answers 503 until it is (real-mode builds need it at runtime).');
  }
  return {
    // Several sessions may run `next dev`/`next build` on this folder at once:
    // each sets its own PORTAL_DIST_DIR (e.g. .next-pages-a) to avoid sharing a cache.
    distDir: process.env.PORTAL_DIST_DIR || '.next',
    reactStrictMode: true,
    poweredByHeader: false,
    // `next dev` would otherwise write an AGENTS.md into the project on every start.
    agentRules: false,
    // The design system is shipped as TypeScript source.
    transpilePackages: ['@tekma/ui'],
    // The workspace root (packages/ui lives outside this directory).
    turbopack: { root: path.resolve(import.meta.dirname, '..') },
    outputFileTracingRoot: path.resolve(import.meta.dirname, '..'),
  };
}
