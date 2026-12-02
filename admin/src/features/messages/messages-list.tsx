'use client';

import { keepPreviousData } from '@tanstack/react-query';
import type { ColumnDef } from '@tanstack/react-table';
import { FlaskConicalIcon, SearchIcon, XIcon } from 'lucide-react';
import Link from 'next/link';
import { useState } from 'react';
import { useListMessages } from '@/api/messaging/messages/messages';
import type { AdminMessage, ListMessagesParams, MessageStatus } from '@/api/messaging/model';
import { RequirePermission } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { DateTime, Mono, Money, Phone } from '@/components/common/values';
import { CursorPager, DataTable, useCursorPagination } from '@/components/data-table/data-table';
import { DateRangeFilter, dayRangeToParams } from '@/components/forms/inputs';
import { TenantName } from '@/components/forms/tenant-picker';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group';
import { useDebouncedValue } from '@/hooks/use-debounced-value';
import { useUrlFilters } from '@/hooks/use-url-filters';
import { normalizeMobile, shortId, toEnglishDigits, toPersianDigits } from '@/lib/format';
import { encodingLabel } from '@/lib/labels-messaging';
import { AccountFilter, MessageStatusBadge, MessageStatusFilter, ProviderAccountName, TenantFilter } from './common';

export function messageColumns({ showTenant = true }: { showTenant?: boolean } = {}): ColumnDef<AdminMessage>[] {
  return [
    {
      header: 'گیرنده',
      cell: ({ row: { original: m } }) => (
        <div className="flex flex-col">
          <Link href={`/messages/${m.id}`} className="font-medium text-primary hover:underline" aria-label={`جزئیات پیام به ${m.recipient}`}>
            <Phone value={m.recipient} />
          </Link>
          <span className="text-xs text-muted-foreground">
            از <Mono>{toPersianDigits(m.sender)}</Mono>
          </span>
        </div>
      ),
    },
    ...(showTenant
      ? [
          {
            header: 'مشتری',
            cell: ({ row: { original: m } }) => <TenantName id={m.tenantId} />,
            meta: { className: 'hidden md:table-cell' },
          } satisfies ColumnDef<AdminMessage>,
        ]
      : []),
    {
      header: 'وضعیت',
      cell: ({ row: { original: m } }) => (
        <div className="flex flex-col items-start gap-1">
          <div className="flex items-center gap-1">
            <MessageStatusBadge status={m.status} />
            {m.sandbox && (
              <Badge variant="outline" className="gap-1" title="کلید آزمایشی؛ بدون ارسال واقعی و بدون هزینه">
                <FlaskConicalIcon className="size-3" /> آزمایشی
              </Badge>
            )}
          </div>
          <DateTime value={m.statusAt} relative className="text-xs text-muted-foreground" />
        </div>
      ),
    },
    {
      header: 'بخش',
      cell: ({ row: { original: m } }) => (
        <span className="text-sm tabular-nums" title={encodingLabel[m.encoding]}>
          {toPersianDigits(m.parts)} <span className="text-xs text-muted-foreground">{m.encoding === 'ucs2' ? 'فارسی' : 'لاتین'}</span>
        </span>
      ),
      meta: { className: 'hidden lg:table-cell' },
    },
    { header: 'مبلغ', cell: ({ row: { original: m } }) => <Money rial={m.priceGross} />, meta: { className: 'hidden lg:table-cell' } },
    {
      header: 'ارائه‌دهنده',
      cell: ({ row: { original: m } }) => <ProviderAccountName id={m.accountId} />,
      meta: { className: 'hidden xl:table-cell' },
    },
    { header: 'زمان ثبت', cell: ({ row: { original: m } }) => <DateTime value={m.createdAt} />, meta: { className: 'hidden sm:table-cell' } },
  ];
}

/** Messages matching `params`, paginated; used by the search page, a request's page and a tenant's tab. */
export function MessagesTable({
  params,
  showTenant = true,
  caption = 'فهرست پیام‌ها',
  emptyDescription,
}: {
  params: Omit<ListMessagesParams, 'cursor' | 'limit'>;
  showTenant?: boolean;
  caption?: string;
  emptyDescription?: string;
}) {
  const pager = useCursorPagination(JSON.stringify(params));
  const q = useListMessages({ ...params, cursor: pager.cursor, limit: 50 }, { query: { placeholderData: keepPreviousData } });
  return (
    <DataTable
      caption={caption}
      columns={messageColumns({ showTenant })}
      data={q.data?.items}
      isLoading={q.isPending}
      error={q.error}
      onRetry={() => void q.refetch()}
      getRowId={(m) => m.id}
      emptyTitle="پیامی پیدا نشد"
      emptyDescription={emptyDescription}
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
  );
}

const FILTER_KEYS = ['tenantId', 'recipient', 'status', 'accountId', 'requestId', 'from', 'to'] as const;

export function MessagesPage() {
  const filters = useUrlFilters(FILTER_KEYS);
  const [recipient, setRecipient] = useState(filters.get('recipient'));
  const debounced = useDebouncedValue(toEnglishDigits(recipient.trim()));
  const recipientInvalid = debounced !== '' && !normalizeMobile(debounced);
  const range = { from: filters.get('from') || null, to: filters.get('to') || null };
  const requestId = filters.get('requestId');

  const params: Omit<ListMessagesParams, 'cursor' | 'limit'> = {
    ...(filters.get('tenantId') ? { tenantId: filters.get('tenantId') } : {}),
    ...(debounced && !recipientInvalid ? { recipient: normalizeMobile(debounced)! } : {}),
    ...(filters.get('status') ? { status: filters.get('status') as MessageStatus } : {}),
    ...(filters.get('accountId') ? { accountId: filters.get('accountId') } : {}),
    ...(requestId ? { requestId } : {}),
    ...dayRangeToParams(range),
  };
  const filtered = Object.keys(params).length > 0;

  return (
    <RequirePermission permission="messages.read">
      <PageHeader title="پیام‌ها" description="جست‌وجوی پیام‌های ارسالی با وضعیت، هزینه و تاریخچه کامل هر پیام." />
      <div className="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-center" role="search" aria-label="جست‌وجوی پیام‌ها">
        <InputGroup className="sm:max-w-60">
          <InputGroupInput
            aria-label="شماره گیرنده"
            aria-invalid={recipientInvalid}
            placeholder="شماره گیرنده، مثلاً ۰۹۱۲…"
            dir="ltr"
            inputMode="tel"
            value={recipient}
            onChange={(e) => {
              setRecipient(e.target.value);
              filters.set({ recipient: toEnglishDigits(e.target.value.trim()) });
            }}
          />
          <InputGroupAddon>
            <SearchIcon />
          </InputGroupAddon>
        </InputGroup>
        <MessageStatusFilter value={filters.get('status')} onChange={(v) => filters.set({ status: v })} />
        <TenantFilter value={filters.get('tenantId')} onChange={(v) => filters.set({ tenantId: v })} />
        <AccountFilter value={filters.get('accountId')} onChange={(v) => filters.set({ accountId: v })} />
        <DateRangeFilter value={range} onChange={(r) => filters.set({ from: r.from ?? '', to: r.to ?? '' })} />
      </div>
      {recipientInvalid && (
        <p role="alert" className="text-sm text-destructive">
          شماره موبایل ایران را کامل وارد کنید (مثلاً ۰۹۱۲۳۴۵۶۷۸۹).
        </p>
      )}
      {requestId && (
        <div className="flex items-center gap-2 text-sm">
          <span className="text-muted-foreground">فقط پیام‌های درخواست</span>
          <Link href={`/message-requests/${requestId}`} className="text-primary hover:underline">
            <Mono>{shortId(requestId)}</Mono>
          </Link>
          <Button type="button" variant="ghost" size="icon-xs" aria-label="حذف فیلتر درخواست" onClick={() => filters.set({ requestId: '' })}>
            <XIcon />
          </Button>
        </div>
      )}
      <MessagesTable params={params} emptyDescription={filtered ? 'فیلترها را تغییر دهید.' : 'هنوز پیامی ارسال نشده است.'} />
    </RequirePermission>
  );
}
