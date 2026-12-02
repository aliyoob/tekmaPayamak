'use client';

import { Button, EmptyState } from '@tekma/ui';
import { WifiOff } from 'lucide-react';
import { usePathname, useRouter } from 'next/navigation';
import { useEffect, type ReactNode } from 'react';
import { isApiError } from '@/api/fetcher';
import { useMe } from '@/features/auth/session';
import { PortalShell } from '@/features/shell/portal-shell';
import { ShellSkeleton } from '@/features/shell/shell-skeleton';
import { errorMessage } from '@/lib/errors';

/**
 * Route guard of the signed-in pages: the session comes from /auth/me (the
 * cookie is HttpOnly). No session → /login?next=…; no active account →
 * /welcome (invitations).
 */
export default function SignedInLayout({ children }: { children: ReactNode }) {
  const me = useMe();
  const router = useRouter();
  const pathname = usePathname();
  const unauthorized = isApiError(me.error) && me.error.code === 'unauthorized';
  const noAccount = !!me.data && !me.data.account;

  useEffect(() => {
    if (unauthorized) router.replace(`/login?next=${encodeURIComponent(pathname)}`);
    else if (noAccount) router.replace('/welcome');
  }, [unauthorized, noAccount, router, pathname]);

  if (me.error && !unauthorized) {
    return (
      <main className="grid min-h-svh place-items-center p-6">
        <EmptyState
          icon={<WifiOff />}
          tone="rose"
          title="ارتباط با سرور برقرار نشد"
          description={errorMessage(me.error)}
          action={<Button onClick={() => void me.refetch()}>تلاش دوباره</Button>}
        />
      </main>
    );
  }
  if (!me.data || noAccount) return <ShellSkeleton />;
  return <PortalShell me={me.data}>{children}</PortalShell>;
}
