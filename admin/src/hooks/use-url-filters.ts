'use client';

import { usePathname, useRouter, useSearchParams } from 'next/navigation';

/**
 * List filters kept in the query string, so a filtered list can be
 * bookmarked, shared and restored with the back button. Empty values are
 * removed from the URL; clearing a filter that has a non-empty default
 * (e.g. status=pending on approval queues) stores `all`.
 */
export function useUrlFilters<K extends string>(keys: readonly K[], defaults: Partial<Record<K, string>> = {}) {
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();

  const raw = (k: K) => params.get(k) ?? defaults[k] ?? '';

  /** Current value; `all` (an explicitly cleared default) reads as empty. */
  const get = (k: K) => {
    const v = raw(k);
    return v === 'all' ? '' : v;
  };

  const set = (patch: Partial<Record<K, string | null | undefined>>) => {
    const next = new URLSearchParams(params.toString());
    for (const [k, v] of Object.entries(patch) as [K, string | null | undefined][]) {
      if (!keys.includes(k)) continue;
      if (v === undefined || v === null || v === '') {
        if (defaults[k]) next.set(k, 'all');
        else next.delete(k);
      } else if (v === defaults[k]) {
        next.delete(k);
      } else {
        next.set(k, v);
      }
    }
    const qs = next.toString();
    router.replace(qs ? `${pathname}?${qs}` : pathname, { scroll: false });
  };

  return { get, set };
}
