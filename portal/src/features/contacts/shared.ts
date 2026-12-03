import type { QueryClient } from '@tanstack/react-query';

/** Refetches every phone book query (contacts, groups and their sizes, fields). */
export function invalidateContacts(queryClient: QueryClient) {
  return queryClient.invalidateQueries({ predicate: (q) => typeof q.queryKey[0] === 'string' && q.queryKey[0].startsWith('/portal/v1/contact') });
}

/** Group filter value for «all contacts». */
export const ALL = 'all';
