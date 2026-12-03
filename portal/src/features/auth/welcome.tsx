'use client';

import { useQueryClient } from '@tanstack/react-query';
import { Button, EmptyState, Skeleton } from '@tekma/ui';
import { LogOut, Users } from 'lucide-react';
import { useRouter } from 'next/navigation';
import { useEffect } from 'react';
import { isApiError } from '@/api/fetcher';
import { useLogout } from '@/api/generated/auth/auth';
import { AuthCard } from './auth-card';
import { InvitationList } from './invitations';
import { forgetSession, useMe } from './session';

/** A session without an active account: pending invitations, or nothing to do but log out. */
export function Welcome() {
  const me = useMe();
  const router = useRouter();
  const queryClient = useQueryClient();
  const logout = useLogout({
    mutation: {
      onSettled: () => {
        forgetSession(queryClient);
        router.replace('/login');
      },
    },
  });
  const unauthorized = isApiError(me.error) && me.error.code === 'unauthorized';
  const hasAccount = !!me.data?.account;
  const invitations = me.data?.invitations ?? [];

  useEffect(() => {
    if (unauthorized) router.replace('/login?next=/welcome');
    else if (hasAccount && invitations.length === 0) router.replace('/');
  }, [unauthorized, hasAccount, invitations.length, router]);

  if (!me.data) {
    return (
      <AuthCard title="خوش آمدید">
        <Skeleton className="h-20 rounded-2xl" />
      </AuthCard>
    );
  }
  const logoutButton = (
    <Button variant="ghost" onClick={() => logout.mutate()} loading={logout.isPending}>
      <LogOut />
      خروج
    </Button>
  );
  if (invitations.length === 0) {
    return (
      <AuthCard title={`سلام ${me.data.user.name}`}>
        <EmptyState size="compact" icon={<Users />} title="عضو هیچ حسابی نیستید" description="از مدیر حساب بخواهید شما را دعوت کند." action={logoutButton} />
      </AuthCard>
    );
  }
  return (
    <AuthCard title="دعوت‌نامه‌ها" subtitle="برای ورود به حساب، دعوت را بپذیرید." footer={hasAccount ? undefined : logoutButton}>
      <InvitationList invitations={invitations} />
      {hasAccount && (
        <Button variant="secondary" className="mt-5 w-full" onClick={() => router.push('/')}>
          ادامه با حساب فعلی
        </Button>
      )}
    </AuthCard>
  );
}
