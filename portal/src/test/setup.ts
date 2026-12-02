import '@testing-library/jest-dom/vitest';
import { cleanup } from '@testing-library/react';
import { afterAll, afterEach, beforeAll, vi } from 'vitest';
import { setCsrfToken } from '@/api/fetcher';
import { resetDb } from '@/mocks/db';
import { resetAuthThrottles } from '@/mocks/handlers/auth';
import { setSession } from '@/mocks/http';
import { server } from '@/mocks/server';
import { mockRouter, navigationState } from './router';

// next/navigation outside the App Router.
vi.mock('next/navigation', async () => {
  const nav = await import('./router');
  return {
    useRouter: () => nav.mockRouter,
    usePathname: () => nav.navigationState.pathname,
    useSearchParams: () => nav.navigationState.searchParams,
    useParams: () => ({}),
    redirect: vi.fn(),
  };
});

// Radix uses browser APIs that jsdom lacks. (Server-side tests run with
// `@vitest-environment node`: no DOM.)
if (typeof window !== 'undefined') {
  class ResizeObserverStub {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
  globalThis.ResizeObserver ??= ResizeObserverStub as unknown as typeof ResizeObserver;
  Element.prototype.scrollIntoView ??= () => {};
  Element.prototype.hasPointerCapture ??= () => false;
  Element.prototype.releasePointerCapture ??= () => {};
  window.matchMedia ??= ((query: string) => ({
    matches: false,
    media: query,
    onchange: null,
    addListener: () => {},
    removeListener: () => {},
    addEventListener: () => {},
    removeEventListener: () => {},
    dispatchEvent: () => false,
  })) as typeof window.matchMedia;
}

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
afterEach(() => {
  cleanup();
  server.resetHandlers();
  resetDb();
  resetAuthThrottles();
  setSession(null);
  setCsrfToken(null);
  Object.values(mockRouter).forEach((fn) => fn.mockClear());
  navigationState.pathname = '/';
  navigationState.searchParams = new URLSearchParams();
});
afterAll(() => server.close());
