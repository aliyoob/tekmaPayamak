'use client';

import { keepPreviousData } from '@tanstack/react-query';
import type { ColumnDef } from '@tanstack/react-table';
import { SearchIcon } from 'lucide-react';
import { useState } from 'react';
import { useListInboundMessages } from '@/api/messaging/inbound/inbound';
import type { AdminInboundMessage } from '@/api/messaging/model';
import { RequirePermission } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { DateTime, Mono, Phone, StatusBadge } from '@/components/common/values';
import { CursorPager, DataTable, useCursorPagination } from '@/components/data-table/data-table';
import { DateRangeFilter, dayRangeToParams } from '@/components/forms/inputs';
import { TenantName } from '@/components/forms/tenant-picker';
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group';
import { ProviderAccountName, TenantFilter } from '@/features/messages/common';
import { useDebouncedValue } from '@/hooks/use-debounced-value';
import { useUrlFilters } from '@/hooks/use-url-filters';
import { toEnglishDigits, toPersianDigits } from '@/lib/format';
import { inboundKeywordLabel } from '@/lib/labels-messaging';

const columns: ColumnDef<AdminInboundMessage>[] = [
  {
    header: 'فرستنده',
    cell: ({ row: { original: m } }) => (
      <div className="flex flex-col">
        <Phone value={m.from} className="font-medium" />
        <span className="text-xs text-muted-foreground">
          به <Mono>{toPersianDigits(m.line)}</Mono>
        </span>
      </div>
    ),
  },
  {
    header: 'متن',
    cell: ({ row: { original: m } }) => (
      <div className="flex max-w-md flex-col items-start gap-1">
        <p dir="auto" className="text-sm whitespace-pre-wrap [overflow-wrap:anywhere]">
          {m.text}
        </p>
        {m.keyword && <StatusBadge tone="warning">{inboundKeywordLabel[m.keyword] ?? m.keyword}</StatusBadge>}
      </div>
    ),
  },
  {
    header: 'مشتری',
    cell: ({ row: { original: m } }) => (m.tenantId ? <TenantName id={m.tenantId} /> : <span className="text-muted-foreground">خط اشتراکی</span>),
    meta: { className: 'hidden md:table-cell' },
  },
  { header: 'ارائه‌دهنده', cell: ({ row: { original: m } }) => <ProviderAccountName id={m.accountId} />, meta: { className: 'hidden xl:table-cell' } },
  { header: 'زمان دریافت', cell: ({ row: { original: m } }) => <DateTime value={m.receivedAt} />, meta: { className: 'hidden sm:table-cell' } },
];

export function InboundPage() {
  const filters = useUrlFilters(['tenantId', 'line', 'from', 'to'] as const);
  const [line, setLine] = useState(filters.get('line'));
  const debouncedLine = useDebouncedValue(toEnglishDigits(line.trim()));
  const tenantId = filters.get('tenantId');
  const range = { from: filters.get('from') || null, to: filters.get('to') || null };
  const params = { ...(tenantId ? { tenantId } : {}), ...(debouncedLine ? { line: debouncedLine } : {}), ...dayRangeToParams(range) };
  const pager = useCursorPagination(JSON.stringify(params));
  const q = useListInboundMessages({ ...params, cursor: pager.cursor, limit: 50 }, { query: { placeholderData: keepPreviousData } });

  return (
    <RequirePermission permission="messages.read">
      <PageHeader
        title="پیام‌های دریافتی"
        description="پیام‌هایی که مشترکان به خطوط ما فرستاده‌اند. پاسخ «لغو۱۱» شماره را از ارسال‌های تبلیغاتی همان مشتری خارج می‌کند."
      />
      <div className="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-center" role="search" aria-label="فیلتر پیام‌های دریافتی">
        <InputGroup className="sm:max-w-56">
          <InputGroupInput
            aria-label="شماره خط"
            placeholder="شماره خط، مثلاً ۵۰۰۰…"
            dir="ltr"
            inputMode="numeric"
            value={line}
            onChange={(e) => {
              setLine(e.target.value);
              filters.set({ line: toEnglishDigits(e.target.value.trim()) });
            }}
          />
          <InputGroupAddon>
            <SearchIcon />
          </InputGroupAddon>
        </InputGroup>
        <TenantFilter value={tenantId} onChange={(v) => filters.set({ tenantId: v })} />
        <DateRangeFilter value={range} onChange={(r) => filters.set({ from: r.from ?? '', to: r.to ?? '' })} />
      </div>
      <DataTable
        caption="پیام‌های دریافتی"
        columns={columns}
        data={q.data?.items}
        isLoading={q.isPending}
        error={q.error}
        onRetry={() => void q.refetch()}
        getRowId={(m) => m.id}
        emptyTitle="پیام دریافتی پیدا نشد"
        footer={
          <CursorPager
            page={pager.page}
            hasPrev={pager.hasPrev}
            nextCursor={q.data?.nextCursor}
            onPrev={pager.prev}
            onNext={pager.next}
            isFetching={q.isFetching}
          />
        }
      />
    </RequirePermission>
  );
}
