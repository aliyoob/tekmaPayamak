'use client';

import { MutationCache, QueryCache, QueryClient, QueryClientProvider, useQueryClient } from '@tanstack/react-query';
import { ThemeProvider } from 'next-themes';
import { Direction } from 'radix-ui';
import { usePathname, useRouter } from 'next/navigation';
import { useEffect, useState, type ReactNode } from 'react';
import { toast } from 'sonner';
import { getMe } from '@/api/core/auth/auth';
import { isApiError, onSessionProblem, setCsrfRefresher } from '@/api/fetcher';
import { Toaster } from '@/components/ui/sonner';
import { TooltipProvider } from '@/components/ui/tooltip';
import { forgetSession, meQueryKey } from '@/features/auth/session';
import { IS_MOCK } from '@/lib/config';
import { errorMessage } from '@/lib/errors';
import { FullPageSpinner } from '@/components/common/full-page-spinner';

declare module '@tanstack/react-query' {
  interface Register {
    mutationMeta: {
      /** The caller renders the error itself (form alert, field errors). */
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
        if (isApiError(error) && (error.code === 'unauthorized' || error.code === 'password_change_required')) return;
        toast.error(errorMessage(error));
      },
    }),
    defaultOptions: {
      queries: {
        retry: shouldRetry,
        refetchOnWindowFocus: false,
        staleTime: 30_000,
      },
      mutations: { retry: false },
    },
  });
}

/** Reacts to session-level API answers wherever they happen. */
function SessionWatcher() {
  const queryClient = useQueryClient();
  const router = useRouter();
  const pathname = usePathname();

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
        if (here.startsWith('/login')) return;
        const hadSession = !!queryClient.getQueryData(meQueryKey);
        forgetSession(queryClient);
        if (hadSession)
          toast.warning('نشست شما به پایان رسید. دوباره وارد شوید.', {
            id: 'session-expired',
          });
        router.replace(`/login?next=${encodeURIComponent(here + window.location.search)}`);
      } else if (problem === 'password_change_required') {
        void queryClient.invalidateQueries({ queryKey: meQueryKey });
        if (!here.startsWith('/change-password')) router.replace('/change-password');
      }
    });
    return () => {
      off();
      setCsrfRefresher(null);
    };
  }, [queryClient, router, pathname]);

  return null;
}

/** In mock mode nothing may fetch before the MSW worker intercepts /admin/v1. */
function MockGate({ children }: { children: ReactNode }) {
  const [state, setState] = useState<'starting' | 'ready' | 'failed'>(IS_MOCK ? 'starting' : 'ready');
  useEffect(() => {
    if (!IS_MOCK) return;
    let cancelled = false;
    void import('@/mocks/browser')
      .then(({ startMockWorker }) => startMockWorker())
      .then(
        () => !cancelled && setState('ready'),
        // e.g. service workers disabled (private window, embedded browser): say so instead of spinning forever.
        () => !cancelled && setState('failed'),
      );
    return () => {
      cancelled = true;
    };
  }, []);
  if (state === 'failed')
    return (
      <div className="flex min-h-svh flex-col items-center justify-center gap-2 p-6 text-center" role="alert">
        <p className="font-medium">داده‌های آزمایشی بارگذاری نشد.</p>
        <p className="max-w-md text-sm text-muted-foreground">
          حالت آزمایشی به Service Worker مرورگر نیاز دارد که در این مرورگر یا پنجره (مثلاً پنجره خصوصی) در دسترس نیست. مرورگر دیگری را امتحان کنید یا پنل را در
          حالت واقعی (pnpm dev:real) اجرا کنید.
        </p>
      </div>
    );
  if (state === 'starting') return <FullPageSpinner label="در حال آماده‌سازی داده‌های آزمایشی…" />;
  return <>{children}</>;
}

export function Providers({ children }: { children: ReactNode }) {
  const [queryClient] = useState(makeQueryClient);
  return (
    <ThemeProvider attribute="class" defaultTheme="system" enableSystem disableTransitionOnChange>
      {/* Radix primitives default to ltr (tabs order, menu keyboard nav, select alignment). */}
      <Direction.DirectionProvider dir="rtl">
        <QueryClientProvider client={queryClient}>
          <TooltipProvider delayDuration={300}>
            <MockGate>
              <SessionWatcher />
              {children}
            </MockGate>
            <Toaster position="top-center" dir="rtl" richColors closeButton />
          </TooltipProvider>
        </QueryClientProvider>
      </Direction.DirectionProvider>
    </ThemeProvider>
  );
}
