'use client';

import { useQuery, type QueryClient } from '@tanstack/react-query';
import { setCsrfToken } from '@/api/fetcher';
import { getGetMeQueryKey, getMe } from '@/api/generated/auth/auth';
import type { Me, Permission } from '@/api/generated/model';

export const meQueryKey = getGetMeQueryKey();

/** /auth/me, remembering its CSRF token for the mutations that follow. */
export function meQueryOptions() {
  return {
    queryKey: meQueryKey,
    queryFn: async ({ signal }: { signal?: AbortSignal }) => {
      const me = await getMe({ signal });
      setCsrfToken(me.csrfToken);
      return me;
    },
    staleTime: 5 * 60_000,
    retry: false,
  } as const;
}

/** The session: user, active account, role, permissions, pending invitations. */
export function useMe() {
  return useQuery(meQueryOptions());
}

/**
 * After any operation that returns a Me (login, signup, TOTP, switch account,
 * accept invitation, profile update): keep its CSRF token and cache it.
 * Pass `reset` when the account changed, so no data of the previous account
 * stays in the cache.
 */
export function rememberSession(queryClient: QueryClient, me: Me, { reset = false }: { reset?: boolean } = {}) {
  setCsrfToken(me.csrfToken);
  if (reset) queryClient.removeQueries({ predicate: (q) => q.queryKey[0] !== meQueryKey[0] });
  queryClient.setQueryData(meQueryKey, me);
}

/** After logout or an expired session. */
export function forgetSession(queryClient: QueryClient) {
  setCsrfToken(null);
  queryClient.clear();
}

export function hasPermission(me: Me | undefined, permission: Permission) {
  return !!me?.permissions.includes(permission);
}

/**
 * Permission checks for hiding menus and buttons (the server stays the
 * authority): `const { can } = useCan(); can('wallet.pay')`.
 */
export function useCan() {
  const { data: me } = useMe();
  return {
    me,
    can: (permission: Permission) => hasPermission(me, permission),
    canAny: (permissions: readonly Permission[]) => permissions.some((p) => hasPermission(me, p)),
  };
}

/** Where to go after signing in: `?next=` when it is a local path, else the dashboard. */
export function safeNext(next: string | null | undefined): string {
  if (!next || !next.startsWith('/') || next.startsWith('//') || next.startsWith('/login')) return '/';
  return next;
}
