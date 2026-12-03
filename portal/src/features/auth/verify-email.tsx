'use client';

import { Button, IconTile, Spinner } from '@tekma/ui';
import { MailCheck, MailX } from 'lucide-react';
import Link from 'next/link';
import { useEffect, useRef } from 'react';
import { isApiError } from '@/api/fetcher';
import { useVerifyEmail } from '@/api/generated/auth/auth';
import { errorMessage } from '@/lib/errors';
import { AuthCard } from './auth-card';
import { useMe } from './session';

/** Landing of the email link: /verify-email?token=… */
export function VerifyEmail({ token }: { token: string | null }) {
  const me = useMe();
  const verify = useVerifyEmail({ mutation: { meta: { inlineErrors: true }, onSuccess: () => void me.refetch() } });
  const sent = useRef(false);
  useEffect(() => {
    if (!token || sent.current) return;
    sent.current = true;
    verify.mutate({ data: { token } });
  }, [token, verify]);

  const home = me.data ? '/' : '/login';
  const failed = !token || verify.isError;
  const expired = isApiError(verify.error) && verify.error.code === 'token_expired';

  if (verify.isSuccess) {
    return (
      <AuthCard title="ایمیل تأیید شد">
        <div className="flex flex-col items-center gap-6">
          <IconTile tone="green" size="lg">
            <MailCheck />
          </IconTile>
          <Button asChild size="lg" className="w-full">
            <Link href={home}>{me.data ? 'رفتن به پیشخوان' : 'ورود'}</Link>
          </Button>
        </div>
      </AuthCard>
    );
  }
  if (failed) {
    return (
      <AuthCard
        title={expired ? 'پیوند منقضی شده است' : 'پیوند معتبر نیست'}
        subtitle={token ? (expired ? 'از تنظیمات، پیوند تازه بخواهید.' : errorMessage(verify.error)) : 'پیوند ناقص است.'}
      >
        <div className="flex flex-col items-center gap-6">
          <IconTile tone="rose" size="lg">
            <MailX />
          </IconTile>
          <Button asChild size="lg" variant="secondary" className="w-full">
            <Link href={me.data ? '/settings' : '/login'}>{me.data ? 'رفتن به تنظیمات' : 'ورود'}</Link>
          </Button>
        </div>
      </AuthCard>
    );
  }
  return (
    <AuthCard title="در حال تأیید ایمیل…">
      <div className="flex justify-center py-4" aria-busy="true">
        <Spinner className="size-6 text-primary" />
      </div>
    </AuthCard>
  );
}
