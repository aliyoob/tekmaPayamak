import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, type RenderOptions } from '@testing-library/react';
import { Direction } from 'radix-ui';
import type { ReactElement, ReactNode } from 'react';
import { http, HttpResponse, type JsonBodyType } from 'msw';
import { setCsrfToken } from '@/api/fetcher';
import { TooltipProvider } from '@/components/ui/tooltip';
import { loginAs } from '@/mocks/http';
import { server } from '@/mocks/server';

export function makeTestQueryClient() {
  return new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity }, mutations: { retry: false } } });
}

/** Renders inside the app's providers; `as` logs in as a seeded mock admin (e.g. admin@tekma.dev). */
export function renderWithProviders(ui: ReactElement, { as, ...options }: { as?: string } & Omit<RenderOptions, 'wrapper'> = {}) {
  if (as) {
    const s = loginAs(as);
    setCsrfToken(s.csrfToken);
  }
  const queryClient = makeTestQueryClient();
  const Wrapper = ({ children }: { children: ReactNode }) => (
    <Direction.DirectionProvider dir="rtl">
      <QueryClientProvider client={queryClient}>
        <TooltipProvider>{children}</TooltipProvider>
      </QueryClientProvider>
    </Direction.DirectionProvider>
  );
  return { queryClient, ...render(ui, { wrapper: Wrapper, ...options }) };
}

/**
 * Records the JSON bodies sent to an endpoint while letting the stateful mock
 * answer (the spy handler is consulted first and falls through).
 */
export function captureRequests(method: 'post' | 'patch' | 'put' | 'delete', path: string) {
  const bodies: { body: JsonBodyType; headers: Headers }[] = [];
  server.use(
    http[method](`*/admin/v1${path}`, async ({ request }) => {
      const type = request.headers.get('content-type') ?? '';
      const body = type.includes('json') ? ((await request.clone().json()) as JsonBodyType) : null;
      bodies.push({ body, headers: request.headers });
      return undefined; // fall through to the stateful handler
    }),
  );
  return bodies;
}

export { HttpResponse };
