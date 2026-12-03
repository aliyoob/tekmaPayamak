'use client';

import { keepPreviousData } from '@tanstack/react-query';
import type { ColumnDef } from '@tanstack/react-table';
import { useState } from 'react';
import { useGetOnlinePayment, useListOnlinePayments } from '@/api/kyc/payments/payments';
import type { OnlinePayment, PaymentStatus } from '@/api/kyc/model';
import { QueryError, RequirePermission } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { CopyButton, DateTime, DetailGrid, DetailItem, Mono, Money, StatusBadge } from '@/components/common/values';
import { CursorPager, DataTable, useCursorPagination } from '@/components/data-table/data-table';
import { TenantName } from '@/components/forms/tenant-picker';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { TenantFilter } from '@/features/messages/common';
import { useUrlFilters } from '@/hooks/use-url-filters';
import { shortId, toPersianDigits } from '@/lib/format';
import { optionsOf } from '@/lib/labels';
import { paymentGatewayLabel, paymentStatusLabel, paymentStatusTone } from '@/lib/labels-kyc';

export function PaymentStatusBadge({ status }: { status: PaymentStatus }) {
  return <StatusBadge tone={paymentStatusTone[status]}>{paymentStatusLabel[status]}</StatusBadge>;
}

const gatewayName = (g: string) => paymentGatewayLabel[g] ?? g;

function PaymentDialog({ payment, onClose }: { payment: OnlinePayment; onClose: () => void }) {
  // Fresh copy of the row (a pending payment may have settled since the list loaded).
  const q = useGetOnlinePayment(payment.id, { query: { initialData: payment, staleTime: 0 } });
  const p = q.data ?? payment;
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-xl">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            پرداخت آنلاین <Money rial={p.amount} />
          </DialogTitle>
          <DialogDescription asChild>
            <div className="flex items-center gap-2">
              <PaymentStatusBadge status={p.status} />
              <span>درگاه {gatewayName(p.gateway)}</span>
            </div>
          </DialogDescription>
        </DialogHeader>
        {q.error ? <QueryError error={q.error} onRetry={() => void q.refetch()} /> : null}
        <DetailGrid className="lg:grid-cols-2">
          <DetailItem label="مشتری">
            <TenantName id={p.tenantId} />
          </DetailItem>
          <DetailItem label="مبلغ">
            <Money rial={p.amount} />
          </DetailItem>
          <DetailItem label="شماره پیگیری بانک">{p.refNumber ? <Mono>{toPersianDigits(p.refNumber)}</Mono> : null}</DetailItem>
          <DetailItem label="کارت">{p.cardMasked ? <Mono>{toPersianDigits(p.cardMasked)}</Mono> : null}</DetailItem>
          <DetailItem label="کد خطا">{p.failureCode ? <Mono className="text-destructive">{p.failureCode}</Mono> : null}</DetailItem>
          <DetailItem label="فاکتور">{p.invoiceId ? <Mono>{shortId(p.invoiceId)}</Mono> : null}</DetailItem>
          <DetailItem label="ایجاد">
            <DateTime value={p.createdAt} />
          </DetailItem>
          <DetailItem label="پرداخت">
            <DateTime value={p.paidAt} />
          </DetailItem>
          <DetailItem label="شناسه پرداخت" className="sm:col-span-2">
            <span className="flex items-center gap-1">
              <Mono className="text-xs">{p.id}</Mono>
              <CopyButton value={p.id} label="کپی شناسه" />
            </span>
          </DetailItem>
        </DetailGrid>
        {p.status === 'pending' && (
          <p className="text-xs text-muted-foreground">پرداخت‌های باز را سامانه پس از یک دقیقه از درگاه استعلام و پس از ۳۰ دقیقه منقضی می‌کند.</p>
        )}
      </DialogContent>
    </Dialog>
  );
}

/** Online top-ups (newest first); on its own page and on a tenant's wallet tab. */
export function OnlinePaymentsTable({ tenantId, status, showTenant = true }: { tenantId?: string; status?: PaymentStatus; showTenant?: boolean }) {
  const pager = useCursorPagination(`${tenantId ?? ''}|${status ?? ''}`);
  const [open, setOpen] = useState<OnlinePayment | null>(null);
  const q = useListOnlinePayments(
    { ...(tenantId ? { tenantId } : {}), ...(status ? { status } : {}), cursor: pager.cursor, limit: 50 },
    { query: { placeholderData: keepPreviousData } },
  );
  const columns: ColumnDef<OnlinePayment>[] = [
    {
      header: 'مبلغ',
      cell: ({ row: { original: p } }) => (
        <Button variant="link" className="h-auto p-0 font-medium" onClick={() => setOpen(p)} aria-label={`جزئیات پرداخت ${shortId(p.id)}`}>
          <Money rial={p.amount} />
        </Button>
      ),
    },
    ...(showTenant
      ? [
          {
            header: 'مشتری',
            cell: ({ row: { original: p } }) => <TenantName id={p.tenantId} />,
            meta: { className: 'hidden md:table-cell' },
          } satisfies ColumnDef<OnlinePayment>,
        ]
      : []),
    { header: 'وضعیت', cell: ({ row: { original: p } }) => <PaymentStatusBadge status={p.status} /> },
    { header: 'درگاه', cell: ({ row: { original: p } }) => gatewayName(p.gateway), meta: { className: 'hidden sm:table-cell' } },
    {
      header: 'پیگیری / کارت',
      cell: ({ row: { original: p } }) => (
        <div className="flex flex-col">
          {p.refNumber ? <Mono className="text-xs">{toPersianDigits(p.refNumber)}</Mono> : <span className="text-xs text-muted-foreground">—</span>}
          {p.cardMasked && <Mono className="text-xs text-muted-foreground">{toPersianDigits(p.cardMasked)}</Mono>}
          {p.failureCode && <Mono className="text-xs text-destructive">{p.failureCode}</Mono>}
        </div>
      ),
      meta: { className: 'hidden lg:table-cell' },
    },
    { header: 'زمان', cell: ({ row: { original: p } }) => <DateTime value={p.paidAt ?? p.createdAt} /> },
  ];
  return (
    <>
      <DataTable
        caption="پرداخت‌های آنلاین"
        columns={columns}
        data={q.data?.items}
        isLoading={q.isPending}
        error={q.error}
        onRetry={() => void q.refetch()}
        getRowId={(p) => p.id}
        emptyTitle="پرداخت آنلاینی پیدا نشد"
        emptyDescription={status || tenantId ? 'فیلترها را تغییر دهید.' : 'شارژهای آنلاین مشتریان از پنل اینجا دیده می‌شوند.'}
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
      {open && <PaymentDialog payment={open} onClose={() => setOpen(null)} />}
    </>
  );
}

export function OnlinePaymentsPage() {
  const filters = useUrlFilters(['status', 'tenantId'] as const);
  const status = filters.get('status') as PaymentStatus | '';
  const tenantId = filters.get('tenantId');
  return (
    <RequirePermission permission="wallet.read">
      <PageHeader title="پرداخت‌های آنلاین" description="شارژ کیف پول مشتریان از درگاه پرداخت. هر پرداخت موفق یک بار و با فاکتور به کیف پول افزوده می‌شود." />
      <div className="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-center" role="search" aria-label="فیلتر پرداخت‌های آنلاین">
        <Select value={status || 'all'} onValueChange={(v) => filters.set({ status: v === 'all' ? '' : v })}>
          <SelectTrigger className="w-full sm:w-48" aria-label="وضعیت پرداخت">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">همه وضعیت‌ها</SelectItem>
            {optionsOf(paymentStatusLabel).map((o) => (
              <SelectItem key={o.value} value={o.value}>
                {o.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <TenantFilter value={tenantId} onChange={(v) => filters.set({ tenantId: v })} />
      </div>
      <OnlinePaymentsTable tenantId={tenantId || undefined} status={status || undefined} />
    </RequirePermission>
  );
}
