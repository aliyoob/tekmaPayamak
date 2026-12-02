'use client';

import { keepPreviousData } from '@tanstack/react-query';
import type { ColumnDef } from '@tanstack/react-table';
import { MinusIcon, PlusIcon } from 'lucide-react';
import { useState } from 'react';
import { useGetWallet, useListHolds, useListLedgerEntries } from '@/api/core/wallet/wallet';
import type { Hold, HoldStatus, LedgerEntry, Tenant } from '@/api/core/model';
import { Can, QueryError } from '@/components/common/feedback';
import { DateTime, Mono, Money, StatusBadge } from '@/components/common/values';
import { CursorPager, DataTable, useCursorPagination } from '@/components/data-table/data-table';
import { DateRangeFilter, dayRangeToParams, type DayRange } from '@/components/forms/inputs';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Skeleton } from '@/components/ui/skeleton';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { OnlinePaymentsTable } from '@/features/payments/online-payments';
import { AdjustmentsTable, TopupsTable } from '@/features/wallet/approval-tables';
import { CreateAdjustmentDialog, CreateTopupDialog } from '@/features/wallet/wallet-forms';
import { holdStatusLabel, ledgerAccountLabel, ledgerKindLabel } from '@/lib/labels';

const ledgerColumns: ColumnDef<LedgerEntry>[] = [
  { header: 'زمان', cell: ({ row }) => <DateTime value={row.original.createdAt} /> },
  { header: 'نوع', cell: ({ row }) => ledgerKindLabel[row.original.kind] },
  { header: 'حساب', cell: ({ row }) => ledgerAccountLabel[row.original.account], meta: { className: 'hidden sm:table-cell' } },
  { header: 'مبلغ', cell: ({ row }) => <Money rial={row.original.amount} signed /> },
  {
    header: 'شرح',
    cell: ({ row: { original: e } }) => (
      <div className="flex flex-col">
        <span className="text-sm">{e.memo ?? '—'}</span>
        {e.ref && <Mono className="text-xs text-muted-foreground">{e.ref}</Mono>}
      </div>
    ),
    meta: { className: 'hidden md:table-cell' },
  },
];

const holdColumns: ColumnDef<Hold>[] = [
  { header: 'ایجاد', cell: ({ row }) => <DateTime value={row.original.createdAt} /> },
  { header: 'مرجع', cell: ({ row }) => <Mono className="text-xs">{row.original.ref}</Mono>, meta: { className: 'hidden md:table-cell' } },
  { header: 'مبلغ رزرو', cell: ({ row }) => <Money rial={row.original.amount} /> },
  { header: 'کسرشده', cell: ({ row }) => <Money rial={row.original.captured} />, meta: { className: 'hidden sm:table-cell' } },
  { header: 'آزادشده', cell: ({ row }) => <Money rial={row.original.released} />, meta: { className: 'hidden sm:table-cell' } },
  { header: 'مانده', cell: ({ row }) => <Money rial={row.original.remaining} /> },
  {
    header: 'وضعیت',
    cell: ({ row }) => <StatusBadge tone={row.original.status === 'open' ? 'warning' : 'neutral'}>{holdStatusLabel[row.original.status]}</StatusBadge>,
  },
];

function LedgerSection({ tenantId }: { tenantId: string }) {
  const [range, setRange] = useState<DayRange>({});
  const params = dayRangeToParams(range);
  const pager = useCursorPagination(`${params.from}|${params.to}`);
  const q = useListLedgerEntries(tenantId, { ...params, cursor: pager.cursor, limit: 25 }, { query: { placeholderData: keepPreviousData } });
  return (
    <div className="flex flex-col gap-3">
      <DateRangeFilter value={range} onChange={setRange} />
      <DataTable
        caption="دفتر کل کیف پول"
        columns={ledgerColumns}
        data={q.data?.items}
        isLoading={q.isPending}
        error={q.error}
        onRetry={() => void q.refetch()}
        getRowId={(e) => e.id}
        emptyTitle="گردشی ثبت نشده است"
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
    </div>
  );
}

function HoldsSection({ tenantId }: { tenantId: string }) {
  const [status, setStatus] = useState<HoldStatus | ''>('open');
  const pager = useCursorPagination(status);
  const q = useListHolds(tenantId, { status: status || undefined, cursor: pager.cursor, limit: 25 }, { query: { placeholderData: keepPreviousData } });
  return (
    <div className="flex flex-col gap-3">
      <Select value={status || 'all'} onValueChange={(v) => setStatus(v === 'all' ? '' : (v as HoldStatus))}>
        <SelectTrigger className="w-full sm:w-40" aria-label="وضعیت رزرو">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value="all">همه</SelectItem>
          <SelectItem value="open">باز</SelectItem>
          <SelectItem value="closed">بسته</SelectItem>
        </SelectContent>
      </Select>
      <DataTable
        caption="رزروهای کیف پول"
        columns={holdColumns}
        data={q.data?.items}
        isLoading={q.isPending}
        error={q.error}
        onRetry={() => void q.refetch()}
        getRowId={(h) => h.id}
        emptyTitle={status === 'open' ? 'رزرو بازی وجود ندارد' : 'رزروی پیدا نشد'}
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
    </div>
  );
}

export function WalletTab({ tenant }: { tenant: Tenant }) {
  const wallet = useGetWallet(tenant.id);
  const [topupOpen, setTopupOpen] = useState(false);
  const [adjOpen, setAdjOpen] = useState(false);

  return (
    <div className="flex flex-col gap-4">
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        {wallet.error ? (
          <div className="sm:col-span-2 lg:col-span-3">
            <QueryError error={wallet.error} onRetry={() => void wallet.refetch()} />
          </div>
        ) : (
          <>
            <Card className="gap-2">
              <CardHeader>
                <CardDescription>موجودی قابل استفاده</CardDescription>
                <CardTitle className="text-2xl">{wallet.isPending ? <Skeleton className="h-8 w-40" /> : <Money rial={wallet.data.available} />}</CardTitle>
              </CardHeader>
            </Card>
            <Card className="gap-2">
              <CardHeader>
                <CardDescription>رزروشده برای ارسال‌های در جریان</CardDescription>
                <CardTitle className="text-2xl">{wallet.isPending ? <Skeleton className="h-8 w-40" /> : <Money rial={wallet.data.held} />}</CardTitle>
              </CardHeader>
            </Card>
          </>
        )}
        <Card className="gap-2">
          <CardHeader>
            <CardDescription>عملیات (با تأیید ادمین دوم)</CardDescription>
          </CardHeader>
          <CardContent className="flex flex-wrap gap-2">
            <Can permission="wallet.topup.create">
              <Button size="sm" onClick={() => setTopupOpen(true)}>
                <PlusIcon /> شارژ دستی
              </Button>
            </Can>
            <Can permission="wallet.adjust.create">
              <Button size="sm" variant="outline" onClick={() => setAdjOpen(true)}>
                <MinusIcon /> اصلاحیه
              </Button>
            </Can>
          </CardContent>
        </Card>
      </div>

      <Card>
        <CardContent>
          <Tabs defaultValue="ledger" className="gap-4">
            <TabsList>
              <TabsTrigger value="ledger">دفتر کل</TabsTrigger>
              <TabsTrigger value="holds">رزروها</TabsTrigger>
              <TabsTrigger value="topups">شارژها</TabsTrigger>
              <TabsTrigger value="online">پرداخت‌های آنلاین</TabsTrigger>
              <TabsTrigger value="adjustments">اصلاحیه‌ها</TabsTrigger>
            </TabsList>
            <TabsContent value="ledger">
              <LedgerSection tenantId={tenant.id} />
            </TabsContent>
            <TabsContent value="holds">
              <HoldsSection tenantId={tenant.id} />
            </TabsContent>
            <TabsContent value="topups" className="flex flex-col gap-3">
              <TopupsTable tenantId={tenant.id} status="" />
            </TabsContent>
            <TabsContent value="online" className="flex flex-col gap-3">
              <OnlinePaymentsTable tenantId={tenant.id} showTenant={false} />
            </TabsContent>
            <TabsContent value="adjustments" className="flex flex-col gap-3">
              <AdjustmentsTable tenantId={tenant.id} status="" />
            </TabsContent>
          </Tabs>
        </CardContent>
      </Card>

      <CreateTopupDialog open={topupOpen} onOpenChange={setTopupOpen} tenantId={tenant.id} />
      <CreateAdjustmentDialog open={adjOpen} onOpenChange={setAdjOpen} tenantId={tenant.id} />
    </div>
  );
}
