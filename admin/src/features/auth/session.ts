'use client';

import { useQuery, type QueryClient } from '@tanstack/react-query';
import { getGetMeQueryKey, getMe } from '@/api/core/auth/auth';
import type { Me, Permission } from '@/api/core/model';
import { setCsrfToken } from '@/api/fetcher';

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

export function useMe() {
  return useQuery(meQueryOptions());
}

/** After /auth/login (`next = done`) or /auth/totp/verify: both return the Me of the new session. */
export function rememberSession(queryClient: QueryClient, me: Me) {
  setCsrfToken(me.csrfToken);
  queryClient.setQueryData(meQueryKey, me);
}

export function forgetSession(queryClient: QueryClient) {
  setCsrfToken(null);
  queryClient.clear();
}

export function hasPermission(me: Me | undefined, permission: Permission) {
  return !!me?.permissions.includes(permission);
}

/** Permission checks for hiding menus and buttons; the server stays the authority. */
export function useCan() {
  const { data: me } = useMe();
  return {
    me,
    can: (permission: Permission) => hasPermission(me, permission),
    canAny: (permissions: readonly Permission[]) => permissions.some((p) => hasPermission(me, p)),
  };
}
