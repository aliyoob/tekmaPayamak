'use client';

import { MutationCache, QueryCache, QueryClient, QueryClientProvider, useQueryClient } from '@tanstack/react-query';
import { LogoMark, toast, UIProvider, type LinkComponent } from '@tekma/ui';
import NextLink from 'next/link';
import { useRouter } from 'next/navigation';
import { useEffect, useState, type ReactNode } from 'react';
import { isApiError, onSessionProblem, setCsrfRefresher } from '@/api/fetcher';
import { getMe } from '@/api/generated/auth/auth';
import { forgetSession, meQueryKey } from '@/features/auth/session';
import { IS_MOCK } from '@/lib/config';
import { errorMessage } from '@/lib/errors';

declare module '@tanstack/react-query' {
  interface Register {
    mutationMeta: {
      /** The caller renders the error itself (form alert, field errors): no toast. */
      inlineErrors?: boolean;
    };
  }
}

function shouldRetry(failureCount: number, error: unknown) {
  if (isApiError(error) && error.status > 0 && error.status < 500) return false;
  return failureCount < 2;
}

export function makeQueryClient() {
  return new QueryClient({
    queryCache: new QueryCache(),
    mutationCache: new MutationCache({
      onError: (error, _vars, _ctx, mutation) => {
        if (mutation.meta?.inlineErrors) return;
        if (isApiError(error) && (error.code === 'unauthorized' || error.code === 'no_account')) return;
        toast.error(errorMessage(error));
      },
    }),
    defaultOptions: {
      queries: { retry: shouldRetry, refetchOnWindowFocus: false, staleTime: 30_000 },
      mutations: { retry: false },
    },
  });
}

/** Reacts to session-level API answers wherever they happen. */
function SessionWatcher() {
  const queryClient = useQueryClient();
  const router = useRouter();

  useEffect(() => {
    setCsrfRefresher(async () => {
      try {
        const me = await getMe();
        queryClient.setQueryData(meQueryKey, me);
        return me.csrfToken;
      } catch {
        return null;
      }
    });
    const off = onSessionProblem((problem) => {
      const here = window.location.pathname;
      if (problem === 'unauthorized') {
        if (isPublicPath(here)) return;
        const hadSession = !!queryClient.getQueryData(meQueryKey);
        forgetSession(queryClient);
        if (hadSession) toast.warning('نشست شما به پایان رسید. دوباره وارد شوید.', { id: 'session-expired' });
        router.replace(`/login?next=${encodeURIComponent(here + window.location.search)}`);
      } else if (problem === 'no_account') {
        void queryClient.invalidateQueries({ queryKey: meQueryKey });
        if (!here.startsWith('/welcome')) router.replace('/welcome');
      }
    });
    return () => {
      off();
      setCsrfRefresher(null);
    };
  }, [queryClient, router]);

  return null;
}

/** Pages that work without a session. */
export function isPublicPath(path: string) {
  return ['/login', '/signup', '/forgot-password', '/verify-email'].some((p) => path === p || path.startsWith(`${p}/`)) || path.startsWith('/__ui');
}

/** In mock mode nothing may fetch before the MSW worker intercepts /portal/v1. */
function MockGate({ children }: { children: ReactNode }) {
  const [state, setState] = useState<'starting' | 'ready' | 'failed'>(IS_MOCK ? 'starting' : 'ready');
  useEffect(() => {
    if (!IS_MOCK) return;
    let cancelled = false;
    void import('@/mocks/browser')
      .then(({ startMockWorker }) => startMockWorker())
      .then(
        () => !cancelled && setState('ready'),
        // e.g. service workers disabled (private window): say so instead of waiting forever.
        () => !cancelled && setState('failed'),
      );
    return () => {
      cancelled = true;
    };
  }, []);
  if (state === 'failed')
    return (
      <div className="flex min-h-svh flex-col items-center justify-center gap-3 p-6 text-center" role="alert">
        <LogoMark className="size-12" />
        <p className="font-bold">داده‌های آزمایشی بارگذاری نشد.</p>
        <p className="max-w-md text-sm leading-7 text-muted-foreground">
          حالت آزمایشی به Service Worker مرورگر نیاز دارد که در این پنجره در دسترس نیست. مرورگر دیگری را امتحان کنید یا پنل را با pnpm dev:real اجرا کنید.
        </p>
      </div>
    );
  if (state === 'starting')
    return (
      <div className="grid min-h-svh place-items-center" aria-busy="true">
        <LogoMark className="size-12 animate-pulse" title="در حال آماده‌سازی" />
      </div>
    );
  return <>{children}</>;
}

export function Providers({ children }: { children: ReactNode }) {
  const [queryClient] = useState(makeQueryClient);
  return (
    <UIProvider link={NextLink as LinkComponent}>
      <QueryClientProvider client={queryClient}>
        <MockGate>
          <SessionWatcher />
          {children}
        </MockGate>
      </QueryClientProvider>
    </UIProvider>
  );
}
