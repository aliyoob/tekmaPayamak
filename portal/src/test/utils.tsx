import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { UITestProvider } from '@tekma/ui';
import { render, type RenderOptions } from '@testing-library/react';
import type { ReactElement, ReactNode } from 'react';
import { setCsrfToken } from '@/api/fetcher';
import { loginAs } from '@/mocks/http';

export function makeTestQueryClient() {
  return new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity }, mutations: { retry: false } } });
}

/** Renders inside the app's providers; `as` logs in as a seeded mock user by mobile (DEMO.owner.mobile …). */
export function renderWithProviders(ui: ReactElement, { as, ...options }: { as?: string } & Omit<RenderOptions, 'wrapper'> = {}) {
  if (as) {
    const s = loginAs(as);
    setCsrfToken(s.csrfToken);
  }
  const queryClient = makeTestQueryClient();
  const Wrapper = ({ children }: { children: ReactNode }) => (
    <UITestProvider>
      <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
    </UITestProvider>
  );
  return { queryClient, ...render(ui, { wrapper: Wrapper, ...options }) };
}
