'use client';

import { keepPreviousData } from '@tanstack/react-query';
import {
  AppLink,
  Badge,
  Button,
  cn,
  createColumnHelper,
  DataTable,
  EmptyState,
  formatToman,
  IconTile,
  JalaliDate,
  JalaliRangePicker,
  jalaliRangeToInstants,
  Money,
  Skeleton,
  StatusBadge,
  toPersianDigits,
  useCursorPagination,
  type JalaliRange,
} from '@tekma/ui';
import { ArrowLeftRight, CreditCard, FileText, Landmark, Receipt, Tags } from 'lucide-react';
import { useRouter } from 'next/navigation';
import { useMemo, useState } from 'react';
import type { Invoice, LedgerEntry, Payment, PriceRow, Topup } from '@/api/generated/model';
import { useGetPriceList, useListInvoices, useListLedger, useListPayments, useListTopups } from '@/api/generated/wallet/wallet';
import { paymentStatusLabel, topupStatusLabel } from '@/lib/labels';
import { channelLabel, encodingLabel, failureMessage, ledgerKind, priceLineClassLabel, priceOperatorLabel } from './labels';
import { goToGateway } from './topup-wizard';

const PAGE = 25;
const ltr = 'inline-block font-mono text-[0.8125rem] tabular-nums-fa';

// ------------------------------------------------------------------ ledger

const ledgerCol = createColumnHelper<LedgerEntry>();

function LedgerKindCell({ e }: { e: LedgerEntry }) {
  const k = ledgerKind(e.kind, e.amount);
  const Icon = k.icon;
  return (
    <div className="flex min-w-0 items-center gap-3">
      <IconTile tone={k.tone} size="sm">
        <Icon />
      </IconTile>
      <div className="min-w-0">
        <p className="truncate text-sm font-medium">{k.label}</p>
        {e.memo && e.memo !== k.label && <p className="truncate text-xs text-muted-foreground">{e.memo}</p>}
      </div>
    </div>
  );
}

function SignedAmount({ e }: { e: LedgerEntry }) {
  const held = e.account === 'held';
  return (
    <Money
      rial={e.amount}
      signed
      className={cn('font-bold', held ? 'text-muted-foreground' : e.amount > 0 ? 'text-tone-green' : e.amount < 0 ? 'text-tone-rose' : undefined)}
    />
  );
}

export function LedgerTab() {
  const [range, setRange] = useState<JalaliRange | null>(null);
  const pager = useCursorPagination();
  const instants = range ? jalaliRangeToInstants(range) : null;
  const params = { limit: PAGE, cursor: pager.cursor, ...(instants ? { from: instants.from.toISOString(), to: instants.to.toISOString() } : {}) };
  const q = useListLedger(params, { query: { placeholderData: keepPreviousData } });
  const columns = useMemo(
    () => [
      ledgerCol.display({ id: 'kind', header: 'شرح', cell: (c) => <LedgerKindCell e={c.row.original} />, meta: { mobileTitle: true } }),
      ledgerCol.display({
        id: 'account',
        header: 'حساب',
        cell: (c) => (c.row.original.account === 'held' ? <Badge tone="orange">رزرو</Badge> : <Badge tone="slate">قابل استفاده</Badge>),
        meta: { hideOnMobile: true },
      }),
      ledgerCol.display({
        id: 'date',
        header: 'زمان',
        cell: (c) => <JalaliDate value={c.row.original.createdAt} className="text-[0.8125rem] text-muted-foreground" />,
      }),
      ledgerCol.display({ id: 'amount', header: 'مبلغ', cell: (c) => <SignedAmount e={c.row.original} />, meta: { className: 'text-end' } }),
    ],
    [],
  );
  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-3">
        <JalaliRangePicker
          value={range}
          onChange={(r) => {
            setRange(r);
            pager.reset();
          }}
          placeholder="همه زمان‌ها"
          className="w-full sm:w-64"
        />
      </div>
      <DataTable
        caption="تراکنش‌های کیف پول"
        columns={columns}
        data={q.data?.items}
        loading={q.isPending}
        fetching={q.isFetching && !q.isPending}
        getRowId={(r) => r.id}
        pagination={{ ...pager, nextCursor: q.data?.nextCursor }}
        mobileCard={(e) => (
          <div className="flex items-center gap-3">
            <div className="min-w-0 flex-1">
              <LedgerKindCell e={e} />
            </div>
            <div className="flex flex-col items-end gap-1">
              <SignedAmount e={e} />
              <JalaliDate value={e.createdAt} format="relative" className="text-xs text-muted-foreground" />
            </div>
          </div>
        )}
        empty={<EmptyState size="compact" icon={<ArrowLeftRight />} title={range ? 'در این بازه تراکنشی نیست' : 'هنوز تراکنشی ندارید'} />}
      />
    </div>
  );
}

// ---------------------------------------------------------------- payments

const payCol = createColumnHelper<Payment>();

export function PaymentsTab() {
  const router = useRouter();
  const pager = useCursorPagination();
  const q = useListPayments({ limit: PAGE, cursor: pager.cursor }, { query: { placeholderData: keepPreviousData } });
  const columns = useMemo(
    () => [
      payCol.display({
        id: 'amount',
        header: 'مبلغ',
        cell: (c) => (
          <div className="flex items-center gap-3">
            <IconTile tone="indigo" size="sm">
              <CreditCard />
            </IconTile>
            <Money rial={c.row.original.amount} className="font-bold" />
          </div>
        ),
        meta: { mobileTitle: true },
      }),
      payCol.display({
        id: 'status',
        header: 'وضعیت',
        cell: (c) => {
          const p = c.row.original;
          const s = paymentStatusLabel[p.status];
          return (
            <span className="flex flex-col items-start gap-1">
              <StatusBadge tone={s.tone}>{s.label}</StatusBadge>
              {(p.status === 'failed' || p.status === 'canceled') && <span className="text-xs text-muted-foreground">{failureMessage(p.failureCode)}</span>}
            </span>
          );
        },
      }),
      payCol.display({
        id: 'ref',
        header: 'شماره مرجع',
        cell: (c) =>
          c.row.original.refNumber ? (
            <span dir="ltr" className={ltr}>
              {toPersianDigits(c.row.original.refNumber)}
            </span>
          ) : (
            <span className="text-muted-foreground">—</span>
          ),
        meta: { hideOnMobile: true },
      }),
      payCol.display({
        id: 'date',
        header: 'زمان',
        cell: (c) => <JalaliDate value={c.row.original.createdAt} className="text-[0.8125rem] text-muted-foreground" />,
      }),
      payCol.display({
        id: 'action',
        header: '',
        cell: (c) => {
          const p = c.row.original;
          if (p.status === 'pending' && p.redirectUrl)
            return (
              <Button size="sm" variant="soft" onClick={() => goToGateway(p.redirectUrl!, router.push)}>
                ادامه پرداخت
              </Button>
            );
          if (p.status === 'paid' && p.invoiceId)
            return (
              <Button size="sm" variant="ghost" asChild>
                <AppLink href={`/wallet/invoices/${p.invoiceId}`}>
                  <FileText />
                  فاکتور
                </AppLink>
              </Button>
            );
          return null;
        },
        meta: { className: 'text-end' },
      }),
    ],
    [router.push],
  );
  return (
    <DataTable
      caption="پرداخت‌های آنلاین"
      columns={columns}
      data={q.data?.items}
      loading={q.isPending}
      fetching={q.isFetching && !q.isPending}
      getRowId={(r) => r.id}
      pagination={{ ...pager, nextCursor: q.data?.nextCursor }}
      empty={<EmptyState size="compact" icon={<CreditCard />} title="هنوز پرداخت آنلاینی ندارید" />}
    />
  );
}

// ------------------------------------------------------------------ topups

const topCol = createColumnHelper<Topup>();

export function TopupsTab() {
  const pager = useCursorPagination();
  const q = useListTopups({ limit: PAGE, cursor: pager.cursor }, { query: { placeholderData: keepPreviousData } });
  const columns = useMemo(
    () => [
      topCol.display({
        id: 'amount',
        header: 'مبلغ',
        cell: (c) => (
          <div className="flex items-center gap-3">
            <IconTile tone="green" size="sm">
              <Landmark />
            </IconTile>
            <Money rial={c.row.original.amount} className="font-bold" />
          </div>
        ),
        meta: { mobileTitle: true },
      }),
      topCol.display({
        id: 'status',
        header: 'وضعیت',
        cell: (c) => {
          const t = c.row.original;
          const s = topupStatusLabel[t.status];
          return (
            <span className="flex flex-col items-start gap-1">
              <StatusBadge tone={s.tone}>{s.label}</StatusBadge>
              {t.note && <span className="text-xs text-muted-foreground">{t.note}</span>}
            </span>
          );
        },
      }),
      topCol.display({
        id: 'reference',
        header: 'شماره پیگیری',
        cell: (c) => (
          <span dir="ltr" className={ltr}>
            {toPersianDigits(c.row.original.reference)}
          </span>
        ),
      }),
      topCol.display({
        id: 'paidAt',
        header: 'زمان واریز',
        cell: (c) => <JalaliDate value={c.row.original.paidAt} className="text-[0.8125rem] text-muted-foreground" />,
      }),
    ],
    [],
  );
  return (
    <DataTable
      caption="واریزهای بانکی"
      columns={columns}
      data={q.data?.items}
      loading={q.isPending}
      fetching={q.isFetching && !q.isPending}
      getRowId={(r) => r.id}
      pagination={{ ...pager, nextCursor: q.data?.nextCursor }}
      empty={<EmptyState size="compact" icon={<Receipt />} title="فیش واریزی ثبت نکرده‌اید" />}
    />
  );
}

// ---------------------------------------------------------------- invoices

const invCol = createColumnHelper<Invoice>();

export function InvoicesTab() {
  const router = useRouter();
  const pager = useCursorPagination();
  const q = useListInvoices({ limit: PAGE, cursor: pager.cursor }, { query: { placeholderData: keepPreviousData } });
  const columns = useMemo(
    () => [
      invCol.display({
        id: 'number',
        header: 'شماره فاکتور',
        cell: (c) => (
          <div className="flex items-center gap-3">
            <IconTile tone="sky" size="sm">
              <FileText />
            </IconTile>
            <span dir="ltr" className={cn(ltr, 'font-sans font-medium')}>
              {toPersianDigits(c.row.original.number)}
            </span>
          </div>
        ),
        meta: { mobileTitle: true },
      }),
      invCol.display({ id: 'amount', header: 'مبلغ', cell: (c) => <Money rial={c.row.original.amount} className="font-bold" /> }),
      invCol.display({
        id: 'date',
        header: 'تاریخ صدور',
        cell: (c) => <JalaliDate value={c.row.original.issuedAt} format="date" className="text-[0.8125rem] text-muted-foreground" />,
      }),
      invCol.display({
        id: 'ref',
        header: 'مرجع پرداخت',
        cell: (c) =>
          c.row.original.refNumber ? (
            <span dir="ltr" className={ltr}>
              {toPersianDigits(c.row.original.refNumber)}
            </span>
          ) : (
            '—'
          ),
        meta: { hideOnMobile: true },
      }),
    ],
    [],
  );
  return (
    <DataTable
      caption="فاکتورها"
      columns={columns}
      data={q.data?.items}
      loading={q.isPending}
      fetching={q.isFetching && !q.isPending}
      getRowId={(r) => r.id}
      onRowClick={(i) => router.push(`/wallet/invoices/${i.id}`)}
      pagination={{ ...pager, nextCursor: q.data?.nextCursor }}
      empty={<EmptyState size="compact" icon={<FileText />} title="هنوز فاکتوری صادر نشده است" description="پس از هر شارژ آنلاین، فاکتور اینجا می‌آید." />}
    />
  );
}

// -------------------------------------------------------------- price list

const priceCol = createColumnHelper<PriceRow>();
const unit = (rial: number) => <span className="tabular-nums-fa">{formatToman(rial, { unit: false })}</span>;

export function PricesTab() {
  const q = useGetPriceList({ query: { staleTime: 10 * 60_000 } });
  const columns = useMemo(
    () => [
      priceCol.display({
        id: 'service',
        header: 'خدمت',
        cell: (c) => {
          const r = c.row.original;
          return (
            <div className="flex flex-col gap-0.5">
              <span className="font-medium">{channelLabel[r.channel]}</span>
              <span className="text-xs text-muted-foreground">
                {[priceOperatorLabel(r.operator), r.encoding !== 'any' ? encodingLabel[r.encoding] : null, priceLineClassLabel(r.lineClass)]
                  .filter(Boolean)
                  .join(' · ')}
              </span>
            </div>
          );
        },
        meta: { mobileTitle: true },
      }),
      priceCol.display({ id: 'net', header: 'قیمت پایه', cell: (c) => unit(c.row.original.unitNet), meta: { className: 'text-end' } }),
      priceCol.display({ id: 'vat', header: 'مالیات', cell: (c) => unit(c.row.original.unitVat), meta: { className: 'text-end' } }),
      priceCol.display({ id: 'levy', header: 'عوارض', cell: (c) => unit(c.row.original.levy), meta: { className: 'text-end' } }),
      priceCol.display({
        id: 'total',
        header: 'جمع (تومان)',
        cell: (c) => <span className="font-bold">{unit(c.row.original.unitTotal)}</span>,
        meta: { className: 'text-end' },
      }),
    ],
    [],
  );
  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-2 text-[0.8125rem] text-muted-foreground">
        <Tags className="size-4" aria-hidden />
        {q.data ? (
          <>
            <span className="font-medium text-foreground">{q.data.name}</span>
            <span>·</span>
            <span>
              قیمت هر بخش به تومان؛ مالیات {toPersianDigits(q.data.vatPercent)}٪ و عوارض {formatToman(q.data.levyPerPart)} برای هر بخش
            </span>
          </>
        ) : (
          <Skeleton className="h-4 w-64" />
        )}
      </div>
      <DataTable
        caption="تعرفه"
        columns={columns}
        data={q.data?.items}
        loading={q.isPending}
        skeletonRows={4}
        empty={<EmptyState size="compact" icon={<Tags />} title="تعرفه‌ای تعریف نشده است" />}
      />
    </div>
  );
}
