'use client';

import { ArrowDownIcon, ArrowUpIcon } from 'lucide-react';
import { useListProviderAccounts } from '@/api/core/provider-accounts/provider-accounts';
import type { ProviderAccount } from '@/api/core/model';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Label } from '@/components/ui/label';
import { Skeleton } from '@/components/ui/skeleton';
import { useCan } from '@/features/auth/session';
import { shortId, toPersianDigits } from '@/lib/format';
import { providerKindLabel } from '@/lib/labels';

export function useProviderAccountsMap() {
  const { can } = useCan();
  const q = useListProviderAccounts(undefined, { query: { enabled: can('providers.read'), staleTime: 60_000 } });
  const map = new Map<string, ProviderAccount>((q.data?.items ?? []).map((a) => [a.id, a]));
  return { map, accounts: q.data?.items ?? [], isLoading: q.isPending && can('providers.read'), allowed: can('providers.read') };
}

export function ProviderAccountNames({ ids }: { ids: string[] }) {
  const { map } = useProviderAccountsMap();
  return (
    <span className="text-sm">
      {ids.map((id, i) => (
        <span key={id}>
          {i > 0 && <span className="text-muted-foreground"> ← </span>}
          {map.get(id)?.name ?? (
            <span dir="ltr" className="font-mono text-xs">
              {shortId(id)}
            </span>
          )}
        </span>
      ))}
    </span>
  );
}

/** Upstream accounts serving a line, in preference order (Line.providerAccountIds). */
export function ProviderAccountsOrderSelect({ value, onChange, idPrefix }: { value: string[]; onChange: (ids: string[]) => void; idPrefix: string }) {
  const { accounts, isLoading, allowed } = useProviderAccountsMap();
  if (!allowed) return <p className="text-sm text-muted-foreground">برای انتخاب ارائه‌دهنده مجوز مشاهده ارائه‌دهنده‌ها لازم است.</p>;
  if (isLoading) return <Skeleton className="h-24 w-full" />;
  const move = (id: string, delta: number) => {
    const i = value.indexOf(id);
    const j = i + delta;
    if (i < 0 || j < 0 || j >= value.length) return;
    const next = [...value];
    [next[i], next[j]] = [next[j]!, next[i]!];
    onChange(next);
  };
  const ordered = [...accounts].sort((a, b) => {
    const ia = value.indexOf(a.id);
    const ib = value.indexOf(b.id);
    return (ia < 0 ? 999 : ia) - (ib < 0 ? 999 : ib);
  });
  return (
    <ul className="flex flex-col divide-y rounded-lg border">
      {ordered.map((a) => {
        const idx = value.indexOf(a.id);
        const cid = `${idPrefix}-${a.id}`;
        return (
          <li key={a.id} className="flex items-center gap-2 p-2">
            <Checkbox id={cid} checked={idx >= 0} onCheckedChange={(c) => onChange(c ? [...value, a.id] : value.filter((v) => v !== a.id))} />
            <Label htmlFor={cid} className="flex flex-1 flex-col items-start gap-0 font-normal">
              <span>
                {idx >= 0 && <span className="me-1 text-xs text-primary">{toPersianDigits(idx + 1)}.</span>}
                {a.name}
                {a.status === 'disabled' && <span className="text-xs text-muted-foreground"> (غیرفعال)</span>}
              </span>
              <span className="text-xs text-muted-foreground">{providerKindLabel[a.kind]}</span>
            </Label>
            {idx >= 0 && value.length > 1 && (
              <div className="flex gap-0.5">
                <Button type="button" variant="ghost" size="icon-xs" aria-label={`بالاتر بردن ${a.name}`} disabled={idx === 0} onClick={() => move(a.id, -1)}>
                  <ArrowUpIcon />
                </Button>
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-xs"
                  aria-label={`پایین‌تر بردن ${a.name}`}
                  disabled={idx === value.length - 1}
                  onClick={() => move(a.id, 1)}
                >
                  <ArrowDownIcon />
                </Button>
              </div>
            )}
          </li>
        );
      })}
    </ul>
  );
}
