'use client';

import { keepPreviousData } from '@tanstack/react-query';
import type { ColumnDef } from '@tanstack/react-table';
import Link from 'next/link';
import { useListSupportTickets } from '@/api/support/tickets/tickets';
import type { Ticket, TicketCategory, TicketStatus } from '@/api/support/model';
import { RequirePermission } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { DateTime, Muted } from '@/components/common/values';
import { CursorPager, DataTable, useCursorPagination } from '@/components/data-table/data-table';
import { TenantName } from '@/components/forms/tenant-picker';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { TenantFilter } from '@/features/messages/common';
import { useNow } from '@/hooks/use-now';
import { useUrlFilters } from '@/hooks/use-url-filters';
import { optionsOf } from '@/lib/labels';
import { ticketCategoryLabel, ticketStatusLabel } from '@/lib/labels-support';
import { TicketStatusBadge, ticketNumber, WaitingTime } from './common';

function columns(now: number): ColumnDef<Ticket>[] {
  return [
    {
      header: 'تیکت',
      cell: ({ row: { original: t } }) => (
        <div className="flex min-w-0 flex-col">
          <Link href={`/tickets/${t.id}`} className="font-medium text-primary hover:underline">
            <span className="tabular-nums">{ticketNumber(t.number)}</span> <span dir="auto">{t.subject}</span>
          </Link>
          <span className="text-xs text-muted-foreground">{ticketCategoryLabel[t.category]}</span>
        </div>
      ),
    },
    { header: 'مشتری', cell: ({ row: { original: t } }) => <TenantName id={t.tenantId} />, meta: { className: 'hidden md:table-cell' } },
    { header: 'وضعیت', cell: ({ row: { original: t } }) => <TicketStatusBadge status={t.status} /> },
    {
      header: 'زمان انتظار',
      cell: ({ row: { original: t } }) =>
        t.status === 'open' ? (
          <WaitingTime since={t.lastMessageAt} now={now} label="در انتظار پاسخ ما" />
        ) : t.status === 'answered' ? (
          <Muted className="text-xs">منتظر مشتری</Muted>
        ) : (
          <Muted>—</Muted>
        ),
    },
    {
      header: 'آخرین پیام',
      cell: ({ row: { original: t } }) => <DateTime value={t.lastMessageAt} relative />,
      meta: { className: 'hidden sm:table-cell' },
    },
    { header: 'ایجاد', cell: ({ row: { original: t } }) => <DateTime value={t.createdAt} />, meta: { className: 'hidden lg:table-cell' } },
  ];
}

export function TicketsPage() {
  const filters = useUrlFilters(['status', 'category', 'tenantId'] as const, { status: 'open' });
  const status = filters.get('status') as TicketStatus | '';
  const category = filters.get('category') as TicketCategory | '';
  const tenantId = filters.get('tenantId');
  const pager = useCursorPagination(`${status}|${category}|${tenantId}`);
  const now = useNow();
  const q = useListSupportTickets(
    { status: status || undefined, category: category || undefined, tenantId: tenantId || undefined, cursor: pager.cursor, limit: 50 },
    { query: { placeholderData: keepPreviousData, refetchInterval: 60_000 } },
  );

  return (
    <RequirePermission permission="support.manage">
      <PageHeader
        title="تیکت‌های مشتریان"
        description="درخواست‌های پشتیبانی از پنل مشتریان؛ آخرین فعالیت بالاتر. پاسخ شما تیکت را «پاسخ داده‌شده» می‌کند و به مشتری اطلاع داده می‌شود."
      />
      <div className="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-center" role="search" aria-label="فیلتر تیکت‌ها">
        <Select value={status || 'all'} onValueChange={(v) => filters.set({ status: v === 'all' ? '' : v })}>
          <SelectTrigger className="w-full sm:w-52" aria-label="وضعیت تیکت">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">همه وضعیت‌ها</SelectItem>
            {optionsOf(ticketStatusLabel).map((o) => (
              <SelectItem key={o.value} value={o.value}>
                {o.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Select value={category || 'all'} onValueChange={(v) => filters.set({ category: v === 'all' ? '' : v })}>
          <SelectTrigger className="w-full sm:w-48" aria-label="دسته تیکت">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">همه دسته‌ها</SelectItem>
            {optionsOf(ticketCategoryLabel).map((o) => (
              <SelectItem key={o.value} value={o.value}>
                {o.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <TenantFilter value={tenantId} onChange={(v) => filters.set({ tenantId: v })} />
      </div>
      <DataTable
        caption="صف تیکت‌های مشتریان"
        columns={columns(now)}
        data={q.data?.items}
        isLoading={q.isPending}
        error={q.error}
        onRetry={() => void q.refetch()}
        getRowId={(t) => t.id}
        emptyTitle={status === 'open' && !category && !tenantId ? 'تیکتی در انتظار پاسخ نیست' : 'تیکتی پیدا نشد'}
        emptyDescription={category || tenantId || status !== 'open' ? 'فیلترها را تغییر دهید.' : 'همه تیکت‌های باز پاسخ داده شده‌اند.'}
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
