'use client';

import { useRouter, useSearchParams } from 'next/navigation';
import { useEffect } from 'react';
import { safeNext, useMe } from './session';

/** Auth pages: a visitor who already has a session goes to `?next=` (or the dashboard). */
export function useSignedInRedirect() {
  const me = useMe();
  const router = useRouter();
  const params = useSearchParams();
  const next = safeNext(params.get('next'));
  useEffect(() => {
    if (me.data) router.replace(me.data.account ? next : '/welcome');
  }, [me.data, router, next]);
  return next;
}
