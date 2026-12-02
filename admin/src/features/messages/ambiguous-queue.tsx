'use client';

import { keepPreviousData } from '@tanstack/react-query';
import type { ColumnDef } from '@tanstack/react-table';
import { GavelIcon } from 'lucide-react';
import Link from 'next/link';
import { useState } from 'react';
import { useListAmbiguousMessages } from '@/api/messaging/messages/messages';
import type { AdminMessage } from '@/api/messaging/model';
import { RequirePermission } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { DateTime, Mono, Money, Phone } from '@/components/common/values';
import { CursorPager, DataTable, useCursorPagination } from '@/components/data-table/data-table';
import { TenantName } from '@/components/forms/tenant-picker';
import { Button } from '@/components/ui/button';
import { useCan } from '@/features/auth/session';
import { useUrlFilters } from '@/hooks/use-url-filters';
import { toPersianDigits } from '@/lib/format';
import { AccountFilter, ProviderAccountName, TenantFilter } from './common';
import { ResolveAmbiguousDialog } from './resolve-dialog';

export function AmbiguousQueuePage() {
  const { can } = useCan();
  const filters = useUrlFilters(['tenantId', 'accountId'] as const);
  const tenantId = filters.get('tenantId');
  const accountId = filters.get('accountId');
  const pager = useCursorPagination(`${tenantId}|${accountId}`);
  const q = useListAmbiguousMessages(
    { ...(tenantId ? { tenantId } : {}), ...(accountId ? { accountId } : {}), cursor: pager.cursor, limit: 50 },
    { query: { placeholderData: keepPreviousData, refetchInterval: 30_000 } },
  );
  const [selected, setSelected] = useState<AdminMessage | null>(null);
  const manage = can('messages.manage');

  const columns: ColumnDef<AdminMessage>[] = [
    {
      header: 'نامشخص از',
      cell: ({ row: { original: m } }) => (
        <div className="flex flex-col">
          <DateTime value={m.statusAt} relative />
          <DateTime value={m.statusAt} className="text-xs text-muted-foreground" />
        </div>
      ),
    },
    {
      header: 'گیرنده',
      cell: ({ row: { original: m } }) => (
        <div className="flex flex-col">
          <Link href={`/messages/${m.id}`} className="font-medium text-primary hover:underline">
            <Phone value={m.recipient} />
          </Link>
          <span className="text-xs text-muted-foreground">
            از <Mono>{toPersianDigits(m.sender)}</Mono>
          </span>
        </div>
      ),
    },
    { header: 'مشتری', cell: ({ row: { original: m } }) => <TenantName id={m.tenantId} />, meta: { className: 'hidden md:table-cell' } },
    { header: 'ارائه‌دهنده', cell: ({ row: { original: m } }) => <ProviderAccountName id={m.accountId} />, meta: { className: 'hidden md:table-cell' } },
    {
      header: 'علت',
      cell: ({ row: { original: m } }) => (
        <span dir="auto" className="line-clamp-2 max-w-64 text-xs text-muted-foreground" title={m.errorMessage ?? undefined}>
          {m.errorCode ? <Mono>{m.errorCode}</Mono> : null} {m.errorMessage}
        </span>
      ),
      meta: { className: 'hidden xl:table-cell' },
    },
    { header: 'مبلغ رزروشده', cell: ({ row: { original: m } }) => <Money rial={m.priceGross} />, meta: { className: 'hidden lg:table-cell' } },
    ...(manage
      ? [
          {
            id: 'actions',
            header: () => <span className="sr-only">عملیات</span>,
            cell: ({ row: { original: m } }) => (
              <Button size="sm" variant="outline" onClick={() => setSelected(m)} aria-label={`تعیین تکلیف پیام به ${m.recipient}`}>
                <GavelIcon /> تعیین تکلیف
              </Button>
            ),
            meta: { className: 'text-end' },
          } satisfies ColumnDef<AdminMessage>,
        ]
      : []),
  ];

  return (
    <RequirePermission permission="messages.read">
      <PageHeader
        title="پیام‌های نامشخص"
        description="پیام‌هایی که معلوم نیست به ارائه‌دهنده رسیده‌اند یا نه؛ قدیمی‌ترین در ابتدا. مبلغ هر پیام تا تصمیم ادمین رزرو می‌ماند."
      />
      <div className="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-center" role="search" aria-label="فیلتر صف نامشخص">
        <TenantFilter value={tenantId} onChange={(v) => filters.set({ tenantId: v })} />
        <AccountFilter value={accountId} onChange={(v) => filters.set({ accountId: v })} />
      </div>
      <DataTable
        caption="صف پیام‌های نامشخص"
        columns={columns}
        data={q.data?.items}
        isLoading={q.isPending}
        error={q.error}
        onRetry={() => void q.refetch()}
        getRowId={(m) => m.id}
        emptyTitle="صف خالی است"
        emptyDescription={tenantId || accountId ? 'با این فیلترها پیام نامشخصی نیست.' : 'پیامی منتظر تصمیم نیست.'}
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
      <ResolveAmbiguousDialog message={selected} open={!!selected} onOpenChange={(o) => !o && setSelected(null)} />
    </RequirePermission>
  );
}
