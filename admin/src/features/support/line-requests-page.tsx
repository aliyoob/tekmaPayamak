'use client';

import { keepPreviousData } from '@tanstack/react-query';
import type { ColumnDef } from '@tanstack/react-table';
import Link from 'next/link';
import { useListLineRequests } from '@/api/support/line-requests/line-requests';
import type { LineRequest, LineRequestKind, LineRequestStatus, ListLineRequestsParams } from '@/api/support/model';
import { RequirePermission } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { DateTime, Mono, Muted } from '@/components/common/values';
import { CursorPager, DataTable, useCursorPagination } from '@/components/data-table/data-table';
import { TenantName } from '@/components/forms/tenant-picker';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { TenantFilter } from '@/features/messages/common';
import { useNow } from '@/hooks/use-now';
import { useUrlFilters } from '@/hooks/use-url-filters';
import { toPersianDigits } from '@/lib/format';
import { optionsOf } from '@/lib/labels';
import { isLineRequestOpen, lineRequestKindLabel, lineRequestStatusLabel } from '@/lib/labels-support';
import { ChecklistMeter, LineRequestStatusBadge, WaitingTime } from './common';

/** What the customer asked for: «پیش‌شماره ۳۰۰۰ · ۳۰۰۰۱۲۳۴۵» or the line to convert. */
export function RequestedLine({ r }: { r: LineRequest }) {
  if (r.kind === 'service_conversion') return <Muted className="text-xs">{r.lineId ? 'خط موجود مشتری' : '—'}</Muted>;
  return (
    <span className="flex flex-col text-sm">
      {r.prefix ? (
        <span>
          پیش‌شماره <Mono>{toPersianDigits(r.prefix)}</Mono>
        </span>
      ) : (
        <Muted>بدون پیش‌شماره</Muted>
      )}
      {r.preferredNumber && <Mono className="text-xs text-muted-foreground">{toPersianDigits(r.preferredNumber)}</Mono>}
    </span>
  );
}

function columns(now: number): ColumnDef<LineRequest>[] {
  return [
    {
      header: 'درخواست',
      cell: ({ row: { original: r } }) => (
        <div className="flex flex-col">
          <Link href={`/line-requests/${r.id}`} className="font-medium text-primary hover:underline">
            {lineRequestKindLabel[r.kind]}
          </Link>
          <TenantName id={r.tenantId} link={false} />
        </div>
      ),
    },
    { header: 'خط درخواستی', cell: ({ row: { original: r } }) => <RequestedLine r={r} />, meta: { className: 'hidden md:table-cell' } },
    { header: 'وضعیت', cell: ({ row: { original: r } }) => <LineRequestStatusBadge status={r.status} /> },
    { header: 'چک‌لیست', cell: ({ row: { original: r } }) => <ChecklistMeter request={r} />, meta: { className: 'hidden sm:table-cell' } },
    {
      header: 'ثبت',
      cell: ({ row: { original: r } }) => (
        <div className="flex flex-col gap-0.5">
          <DateTime value={r.createdAt} />
          {isLineRequestOpen(r.status) && <WaitingTime since={r.createdAt} now={now} label="باز از" />}
        </div>
      ),
    },
    { header: 'آخرین تغییر', cell: ({ row: { original: r } }) => <DateTime value={r.updatedAt} relative />, meta: { className: 'hidden lg:table-cell' } },
  ];
}

/** `open` (default) = submitted, in_review and waiting_operator; `all` = every status. */
const STATUS_ALL = 'all';

export function LineRequestsPage() {
  const filters = useUrlFilters(['status', 'kind', 'tenantId'] as const, { status: 'open' });
  const status = filters.get('status');
  const kind = filters.get('kind') as LineRequestKind | '';
  const tenantId = filters.get('tenantId');
  const pager = useCursorPagination(`${status}|${kind}|${tenantId}`);
  const now = useNow();
  const params: ListLineRequestsParams = {
    ...(status === 'open' ? { open: true } : status ? { status: status as LineRequestStatus } : {}),
    ...(kind ? { kind } : {}),
    ...(tenantId ? { tenantId } : {}),
  };
  const q = useListLineRequests({ ...params, cursor: pager.cursor, limit: 50 }, { query: { placeholderData: keepPreviousData } });

  return (
    <RequirePermission permission="support.manage">
      <PageHeader
        title="درخواست‌های خط"
        description="درخواست خط اختصاصی و تبدیل به خدماتی از پنل مشتریان. مدارک را با چک‌لیست پیگیری کنید؛ هر تغییر وضعیت به مشتری اطلاع داده می‌شود."
      />
      <div className="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-center" role="search" aria-label="فیلتر درخواست‌های خط">
        <Select value={status || STATUS_ALL} onValueChange={(v) => filters.set({ status: v === STATUS_ALL ? '' : v })}>
          <SelectTrigger className="w-full sm:w-52" aria-label="وضعیت درخواست">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="open">باز (در جریان)</SelectItem>
            <SelectItem value={STATUS_ALL}>همه وضعیت‌ها</SelectItem>
            {optionsOf(lineRequestStatusLabel).map((o) => (
              <SelectItem key={o.value} value={o.value}>
                {o.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Select value={kind || STATUS_ALL} onValueChange={(v) => filters.set({ kind: v === STATUS_ALL ? '' : v })}>
          <SelectTrigger className="w-full sm:w-48" aria-label="نوع درخواست">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={STATUS_ALL}>همه انواع</SelectItem>
            {optionsOf(lineRequestKindLabel).map((o) => (
              <SelectItem key={o.value} value={o.value}>
                {o.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <TenantFilter value={tenantId} onChange={(v) => filters.set({ tenantId: v })} />
      </div>
      <DataTable
        caption="فهرست درخواست‌های خط"
        columns={columns(now)}
        data={q.data?.items}
        isLoading={q.isPending}
        error={q.error}
        onRetry={() => void q.refetch()}
        getRowId={(r) => r.id}
        emptyTitle={status === 'open' ? 'درخواست بازی نیست' : 'درخواستی پیدا نشد'}
        emptyDescription={kind || tenantId || status !== 'open' ? 'فیلترها را تغییر دهید.' : 'درخواست‌های تازه مشتریان اینجا دیده می‌شوند.'}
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
