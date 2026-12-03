/**
 * Which backend the panel talks to (NEXT_PUBLIC_API_MODE, fixed at build time
 * because NEXT_PUBLIC_* values are inlined into the bundle):
 *
 * - `mock`: MSW answers /portal/v1 in the browser with demo data;
 * - `real`: /portal/v1 goes to this origin and is proxied to the Portal API
 *   (src/server/portal-proxy.ts, PORTAL_API_ORIGIN read at request time).
 *
 * Unset: `mock` for `next dev` and tests, `real` for production builds, so the
 * documented `pnpm build` never ships the demo panel by accident.
 */
export type ApiMode = 'mock' | 'real';

export function resolveApiMode(configured: string | undefined, nodeEnv: string | undefined): ApiMode {
  if (configured === 'mock' || configured === 'real') return configured;
  return nodeEnv === 'production' ? 'real' : 'mock';
}

/**
 * Refuses a production build that would ship the MSW demo portal (demo
 * accounts, fake data) unless ALLOW_MOCK_BUILD=1 says it is meant to (a demo
 * deployment: `pnpm build:mock`). Returns the error message, or null.
 */
export function mockBuildError(configured: string | undefined, allowMock: string | undefined): string | null {
  if (configured !== undefined && configured !== '' && configured !== 'mock' && configured !== 'real') {
    return `NEXT_PUBLIC_API_MODE must be "real" or "mock", got "${configured}"`;
  }
  if (configured === 'mock' && allowMock !== '1') {
    return (
      'Refusing a production build in mock mode (NEXT_PUBLIC_API_MODE=mock): it would ship the MSW demo portal. ' +
      'Build with NEXT_PUBLIC_API_MODE=real (the default for `next build`), or set ALLOW_MOCK_BUILD=1 ' +
      '(`pnpm build:mock`) for a demo deployment.'
    );
  }
  return null;
}
