'use client';

import { keepPreviousData } from '@tanstack/react-query';
import { CheckIcon, ChevronsUpDownIcon } from 'lucide-react';
import Link from 'next/link';
import { useState } from 'react';
import { useGetTenant, useListTenants } from '@/api/core/tenants/tenants';
import type { Tenant } from '@/api/core/model';
import { Button } from '@/components/ui/button';
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Skeleton } from '@/components/ui/skeleton';
import { Spinner } from '@/components/ui/spinner';
import { useDebouncedValue } from '@/hooks/use-debounced-value';
import { useCan } from '@/features/auth/session';
import { formatMobile, shortId } from '@/lib/format';
import { tenantStatusLabel } from '@/lib/labels';
import { cn } from '@/lib/utils';

/** Searchable tenant combobox (name, national id or mobile). */
export function TenantPicker({
  id,
  value,
  onChange,
  invalid,
  disabled,
  placeholder = 'جست‌وجو و انتخاب مشتری',
  filter,
}: {
  id?: string;
  value: string | null | undefined;
  onChange: (tenantId: string | null, tenant?: Tenant) => void;
  invalid?: boolean;
  disabled?: boolean;
  placeholder?: string;
  filter?: (t: Tenant) => boolean;
}) {
  const [open, setOpen] = useState(false);
  const [q, setQ] = useState('');
  const debounced = useDebouncedValue(q.trim());
  const list = useListTenants({ q: debounced || undefined, limit: 20 }, { query: { enabled: open, placeholderData: keepPreviousData } });
  const selected = useGetTenant(value ?? '', { query: { enabled: !!value, staleTime: 5 * 60_000 } });
  const items = (list.data?.items ?? []).filter((t) => !filter || filter(t));

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          id={id}
          type="button"
          variant="outline"
          role="combobox"
          aria-expanded={open}
          aria-invalid={invalid}
          disabled={disabled}
          className={cn('h-9 w-full justify-between font-normal', !value && 'text-muted-foreground')}
        >
          <span className="truncate">{value ? (selected.data?.name ?? '…') : placeholder}</span>
          <ChevronsUpDownIcon className="size-4 opacity-50" />
        </Button>
      </PopoverTrigger>
      <PopoverContent className="w-(--radix-popover-trigger-width) min-w-72 p-0" align="start">
        <Command shouldFilter={false}>
          <CommandInput placeholder="نام، شناسه ملی یا موبایل…" value={q} onValueChange={setQ} />
          <CommandList>
            {list.isFetching && (
              <div className="flex items-center gap-2 p-2 text-xs text-muted-foreground">
                <Spinner className="size-3" /> در حال جست‌وجو…
              </div>
            )}
            <CommandEmpty>مشتری‌ای پیدا نشد.</CommandEmpty>
            <CommandGroup>
              {items.map((t) => (
                <CommandItem
                  key={t.id}
                  value={t.id}
                  onSelect={() => {
                    onChange(t.id, t);
                    setOpen(false);
                  }}
                >
                  <CheckIcon className={cn('size-4', value === t.id ? 'opacity-100' : 'opacity-0')} />
                  <div className="flex min-w-0 flex-col">
                    <span className="truncate">{t.name}</span>
                    <span className="text-xs text-muted-foreground">
                      {tenantStatusLabel[t.status]} · <span dir="ltr">{formatMobile(t.contactMobile)}</span>
                    </span>
                  </div>
                </CommandItem>
              ))}
            </CommandGroup>
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  );
}

/** Tenant name by id (cached), linked to its page when the admin may read tenants. */
export function TenantName({ id, link = true }: { id: string | null | undefined; link?: boolean }) {
  const { can } = useCan();
  const allowed = can('tenants.read');
  const q = useGetTenant(id ?? '', { query: { enabled: !!id && allowed, staleTime: 5 * 60_000 } });
  if (!id) return <span className="text-muted-foreground">—</span>;
  if (!allowed)
    return (
      <span dir="ltr" className="font-mono text-xs">
        {shortId(id)}
      </span>
    );
  if (q.isPending) return <Skeleton className="inline-block h-4 w-24 align-middle" />;
  const name = q.data?.name ?? shortId(id);
  return link ? (
    <Link href={`/tenants/${id}`} className="font-medium text-primary hover:underline">
      {name}
    </Link>
  ) : (
    <span>{name}</span>
  );
}
