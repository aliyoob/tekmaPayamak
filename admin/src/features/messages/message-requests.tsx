'use client';

import { keepPreviousData, useQueryClient } from '@tanstack/react-query';
import type { ColumnDef } from '@tanstack/react-table';
import { BanIcon, CalendarClockIcon, FlagIcon, FlaskConicalIcon } from 'lucide-react';
import Link from 'next/link';
import { useState } from 'react';
import { toast } from 'sonner';
import { isApiError } from '@/api/fetcher';
import {
  getGetMessageRequestQueryKey,
  getListMessageRequestsQueryKey,
  getListMessagesQueryKey,
  useCancelMessageRequest,
  useGetMessageRequest,
  useListMessageRequests,
} from '@/api/messaging/messages/messages';
import type { AdminMessageRequest, MessageStatus } from '@/api/messaging/model';
import { ConfirmDialog } from '@/components/common/dialogs';
import { QueryError, RequirePermission } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { CopyButton, DateTime, DetailGrid, DetailItem, Mono, Money, Num } from '@/components/common/values';
import { CursorPager, DataTable, useCursorPagination } from '@/components/data-table/data-table';
import { DateRangeFilter, dayRangeToParams } from '@/components/forms/inputs';
import { TenantName } from '@/components/forms/tenant-picker';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Skeleton } from '@/components/ui/skeleton';
import { useCan } from '@/features/auth/session';
import { useUrlFilters } from '@/hooks/use-url-filters';
import { formatNumber, shortId, toPersianDigits } from '@/lib/format';
import { messageStatusLabel } from '@/lib/labels';
import { CANCELABLE_STATUSES, requestKindLabel, requestSourceLabel, trafficClassLabel } from '@/lib/labels-messaging';
import { MessageStatusBadge, RequestProgress, TenantFilter } from './common';
import { MessagesTable } from './messages-list';

function RequestFlags({ r }: { r: AdminMessageRequest }) {
  return (
    <span className="flex flex-wrap gap-1">
      {r.sandbox && (
        <Badge variant="outline" className="gap-1">
          <FlaskConicalIcon className="size-3" /> آزمایشی
        </Badge>
      )}
      {r.flagged && (
        <Badge variant="outline" className="gap-1 border-warning/60 text-warning" title="یک قاعده محتوای «بازبینی» با متن این درخواست تطبیق داشت">
          <FlagIcon className="size-3" /> نیازمند بازبینی
        </Badge>
      )}
      {r.sendAt && !r.canceledAt && (
        <Badge variant="outline" className="gap-1">
          <CalendarClockIcon className="size-3" /> زمان‌بندی‌شده
        </Badge>
      )}
      {r.canceledAt && (
        <Badge variant="outline" className="gap-1">
          <BanIcon className="size-3" /> لغوشده
        </Badge>
      )}
    </span>
  );
}

const columns: ColumnDef<AdminMessageRequest>[] = [
  {
    header: 'درخواست',
    cell: ({ row: { original: r } }) => (
      <div className="flex flex-col gap-0.5">
        <Link href={`/message-requests/${r.id}`} className="font-medium text-primary hover:underline">
          {requestKindLabel[r.kind]} از <Mono>{toPersianDigits(r.sender)}</Mono>
        </Link>
        <span className="text-xs text-muted-foreground">
          {trafficClassLabel[r.trafficClass]} · {requestSourceLabel[r.source]}
        </span>
        <RequestFlags r={r} />
      </div>
    ),
  },
  { header: 'مشتری', cell: ({ row: { original: r } }) => <TenantName id={r.tenantId} />, meta: { className: 'hidden md:table-cell' } },
  {
    header: 'گیرندگان',
    cell: ({ row: { original: r } }) => (
      <span className="flex flex-col">
        <Num value={r.recipients} />
        {r.rejected > 0 && <span className="text-xs text-destructive">{toPersianDigits(r.rejected)} رد در ورود</span>}
      </span>
    ),
    meta: { className: 'hidden sm:table-cell' },
  },
  { header: 'پیشرفت', cell: ({ row: { original: r } }) => <RequestProgress statusCounts={r.statusCounts} total={r.recipients} /> },
  { header: 'رزرو', cell: ({ row: { original: r } }) => <Money rial={r.holdAmount} />, meta: { className: 'hidden lg:table-cell' } },
  { header: 'زمان ثبت', cell: ({ row: { original: r } }) => <DateTime value={r.createdAt} />, meta: { className: 'hidden lg:table-cell' } },
];

export function MessageRequestsPage() {
  const filters = useUrlFilters(['tenantId', 'from', 'to'] as const);
  const range = { from: filters.get('from') || null, to: filters.get('to') || null };
  const tenantId = filters.get('tenantId');
  const params = { ...(tenantId ? { tenantId } : {}), ...dayRangeToParams(range) };
  const pager = useCursorPagination(JSON.stringify(params));
  const q = useListMessageRequests({ ...params, cursor: pager.cursor, limit: 25 }, { query: { placeholderData: keepPreviousData, refetchInterval: 15_000 } });

  return (
    <RequirePermission permission="messages.read">
      <PageHeader title="درخواست‌های ارسال" description="هر فراخوانی API یا ارسال از پنل یک درخواست است؛ پیشرفت پیام‌های آن هر ۱۵ ثانیه به‌روز می‌شود." />
      <div className="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-center" role="search" aria-label="فیلتر درخواست‌ها">
        <TenantFilter value={tenantId} onChange={(v) => filters.set({ tenantId: v })} />
        <DateRangeFilter value={range} onChange={(r) => filters.set({ from: r.from ?? '', to: r.to ?? '' })} />
      </div>
      <DataTable
        caption="درخواست‌های ارسال"
        columns={columns}
        data={q.data?.items}
        isLoading={q.isPending}
        error={q.error}
        onRetry={() => void q.refetch()}
        getRowId={(r) => r.id}
        emptyTitle="درخواستی پیدا نشد"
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

/** Messages of the request that cancel would stop (ACCEPTED, QUEUED, DEFERRED). */
export function cancelableCount(r: Pick<AdminMessageRequest, 'statusCounts'>) {
  return CANCELABLE_STATUSES.reduce((n, s) => n + (r.statusCounts[s] ?? 0), 0);
}

export function MessageRequestDetail({ requestId }: { requestId: string }) {
  const { can } = useCan();
  const queryClient = useQueryClient();
  const q = useGetMessageRequest(requestId, { query: { refetchInterval: 10_000 } });
  const cancel = useCancelMessageRequest({ mutation: { meta: { inlineErrors: true } } });
  const [confirm, setConfirm] = useState(false);

  if (q.isPending)
    return (
      <div className="flex flex-col gap-4">
        <Skeleton className="h-10 w-72" />
        <Skeleton className="h-64 w-full" />
      </div>
    );
  if (q.error)
    return (
      <RequirePermission permission="messages.read">
        <QueryError error={q.error} onRetry={isApiError(q.error) && q.error.status === 404 ? undefined : () => void q.refetch()} />
      </RequirePermission>
    );
  const r = q.data;
  const cancelable = cancelableCount(r);
  const created = Object.values(r.statusCounts).reduce((a, b) => a + b, 0) || r.recipients;
  const statuses = Object.entries(r.statusCounts)
    .filter(([, n]) => n > 0)
    .sort((a, b) => b[1] - a[1]) as [MessageStatus, number][];

  return (
    <RequirePermission permission="messages.read">
      <PageHeader
        breadcrumbs={[{ label: 'درخواست‌های ارسال', href: '/message-requests' }, { label: `درخواست ${shortId(r.id)}` }]}
        title={`${requestKindLabel[r.kind]} از خط ${toPersianDigits(r.sender)}`}
        description={`${trafficClassLabel[r.trafficClass]} · ثبت از ${requestSourceLabel[r.source]}`}
        meta={<RequestFlags r={r} />}
        actions={
          can('messages.manage') && (
            <Button
              variant="destructive"
              disabled={cancelable === 0}
              onClick={() => setConfirm(true)}
              title={cancelable === 0 ? 'پیامی در صف نمانده است' : undefined}
            >
              <BanIcon /> لغو پیام‌های ارسال‌نشده
            </Button>
          )
        }
      />

      <div className="grid gap-4 lg:grid-cols-3">
        <Card className="lg:col-span-2">
          <CardHeader>
            <CardTitle className="text-base">پیشرفت</CardTitle>
            <CardDescription>
              {formatNumber(created)} پیام ساخته شد
              {r.rejected > 0 && `؛ ${formatNumber(r.rejected)} گیرنده در ورود رد شد (شماره نامعتبر یا تکراری)`}.
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-4">
            <RequestProgress statusCounts={r.statusCounts} total={r.recipients} showLegend />
            <ul className="flex flex-wrap gap-2" aria-label="تعداد پیام در هر وضعیت">
              {statuses.map(([s, n]) => (
                <li key={s}>
                  <Link
                    href={`/messages?requestId=${r.id}&status=${s}`}
                    className="flex items-center gap-1.5 rounded-lg border px-2 py-1 text-sm hover:bg-muted"
                  >
                    <MessageStatusBadge status={s} />
                    <span className="tabular-nums" aria-label={`${messageStatusLabel[s]}: ${n}`}>
                      {formatNumber(n)}
                    </span>
                  </Link>
                </li>
              ))}
            </ul>
          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <CardTitle className="text-base">مشخصات</CardTitle>
          </CardHeader>
          <CardContent>
            <DetailGrid className="sm:grid-cols-1 lg:grid-cols-1">
              <DetailItem label="مشتری">
                <TenantName id={r.tenantId} />
              </DetailItem>
              <DetailItem label="مبلغ رزروشده در ورود">
                <Money rial={r.holdAmount} />
              </DetailItem>
              <DetailItem label="کلید API">{r.apiKeyId ? <Mono>{shortId(r.apiKeyId)}</Mono> : '—'}</DetailItem>
              <DetailItem label="شناسه مشتری (clientRef)">{r.clientRef ? <Mono>{r.clientRef}</Mono> : '—'}</DetailItem>
              <DetailItem label="الگو">
                {r.templateId ? (
                  <Link href={`/templates/${r.templateId}`} className="text-primary hover:underline">
                    <Mono>{shortId(r.templateId)}</Mono>
                  </Link>
                ) : (
                  '—'
                )}
              </DetailItem>
              <DetailItem label="ثبت">
                <DateTime value={r.createdAt} />
              </DetailItem>
              {r.sendAt && (
                <DetailItem label="زمان ارسال">
                  <DateTime value={r.sendAt} />
                </DetailItem>
              )}
              {r.canceledAt && (
                <DetailItem label="لغو">
                  <DateTime value={r.canceledAt} />
                </DetailItem>
              )}
              <DetailItem label="شناسه درخواست">
                <span className="flex items-center gap-1">
                  <Mono className="text-xs">{r.id}</Mono>
                  <CopyButton value={r.id} label="کپی شناسه" />
                </span>
              </DetailItem>
            </DetailGrid>
          </CardContent>
        </Card>
      </div>

      {r.body !== null && (
        <Card>
          <CardHeader>
            <CardTitle className="text-base">متن ارسال</CardTitle>
          </CardHeader>
          <CardContent>
            <p dir="auto" className="rounded-lg bg-muted/50 p-3 text-sm whitespace-pre-wrap [overflow-wrap:anywhere]">
              {r.body}
            </p>
          </CardContent>
        </Card>
      )}

      <section className="flex flex-col gap-3" aria-labelledby="request-messages">
        <h2 id="request-messages" className="text-base font-semibold">
          پیام‌های این درخواست
        </h2>
        <MessagesTable params={{ requestId: r.id }} showTenant={false} caption="پیام‌های درخواست" />
      </section>

      <ConfirmDialog
        open={confirm}
        onOpenChange={(o) => {
          setConfirm(o);
          if (!o) cancel.reset();
        }}
        title="لغو پیام‌های ارسال‌نشده"
        description={
          <p>
            {formatNumber(cancelable)} پیام که هنوز به ارائه‌دهنده فرستاده نشده‌اند لغو و مبلغشان به کیف پول مشتری برگردانده می‌شود. پیام‌هایی که در حال
            ارسال‌اند تحت تأثیر قرار نمی‌گیرند. این کار برگشت‌پذیر نیست.
          </p>
        }
        confirmLabel="لغو پیام‌ها"
        destructive
        pending={cancel.isPending}
        error={cancel.error}
        onConfirm={() =>
          cancel.mutate(
            { requestId: r.id },
            {
              onSuccess: (res) => {
                setConfirm(false);
                void queryClient.invalidateQueries({ queryKey: getGetMessageRequestQueryKey(r.id) });
                void queryClient.invalidateQueries({ queryKey: getListMessageRequestsQueryKey() });
                void queryClient.invalidateQueries({ queryKey: getListMessagesQueryKey() });
                toast.success(res.canceled > 0 ? `${formatNumber(res.canceled)} پیام لغو شد.` : 'پیامی برای لغو باقی نمانده بود.');
              },
            },
          )
        }
      />
    </RequirePermission>
  );
}
