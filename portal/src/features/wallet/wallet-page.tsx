'use client';

import { AppLink, Button, Card, EmptyState, formatRelative, formatToman, KpiCard, PageHeader, Tabs, TabsContent, TabsList, TabsTrigger } from '@tekma/ui';
import { ArrowDownToLine, LockKeyhole, Plus, ShieldCheck, Wallet as WalletIcon } from 'lucide-react';
import { usePathname, useRouter, useSearchParams } from 'next/navigation';
import { useState } from 'react';
import { useGetWallet, useListPayments } from '@/api/generated/wallet/wallet';
import { useCan } from '@/features/auth/session';
import { TopupDialog } from './topup-wizard';
import { InvoicesTab, LedgerTab, PaymentsTab, PricesTab, TopupsTab } from './wallet-tabs';

const TABS = [
  { value: 'ledger', label: 'تراکنش‌ها' },
  { value: 'payments', label: 'پرداخت‌ها' },
  { value: 'topups', label: 'واریزها' },
  { value: 'invoices', label: 'فاکتورها' },
  { value: 'prices', label: 'تعرفه' },
] as const;
type TabValue = (typeof TABS)[number]['value'];

/** /wallet — balance KPIs, the top-up wizard, and tabs: ledger, payments, receipts, invoices, price list. */
export function WalletPage() {
  const { me, can } = useCan();
  const router = useRouter();
  const pathname = usePathname();
  const search = useSearchParams();
  const canRead = can('wallet.read');
  const canPay = can('wallet.pay');
  const wallet = useGetWallet({ query: { enabled: canRead } });
  const payments = useListPayments({ limit: 10 }, { query: { enabled: canRead } });
  const [topupOpen, setTopupOpen] = useState(() => search.get('topup') === '1');
  const tabParam = search.get('tab');
  const tab: TabValue = TABS.some((t) => t.value === tabParam) ? (tabParam as TabValue) : 'ledger';
  const locked = (me?.account?.kycLevel ?? 0) < 1;
  const lastPaid = payments.data?.items.find((p) => p.status === 'paid');

  const setParams = (next: Record<string, string | null>) => {
    const p = new URLSearchParams(search.toString());
    for (const [k, v] of Object.entries(next)) {
      if (v === null) p.delete(k);
      else p.set(k, v);
    }
    const qs = p.toString();
    router.replace(qs ? `${pathname}?${qs}` : pathname, { scroll: false });
  };

  if (me && !canRead) {
    return (
      <>
        <PageHeader title="کیف پول" />
        <Card>
          <EmptyState icon={<LockKeyhole />} tone="slate" title="دسترسی به کیف پول ندارید" description="نقش شما در این حساب کیف پول را نمی‌بیند." />
        </Card>
      </>
    );
  }

  const w = wallet.data;
  return (
    <>
      <PageHeader
        title="کیف پول"
        subtitle="موجودی، شارژ و صورتحساب‌ها"
        actions={
          canPay && (
            <Button onClick={() => setTopupOpen(true)}>
              <Plus />
              افزایش موجودی
            </Button>
          )
        }
      />

      {canPay && locked && (
        <Card className="flex flex-col gap-4 p-4 sm:flex-row sm:items-center sm:p-5">
          <span className="grid size-11 shrink-0 place-items-center rounded-2xl bg-tone-amber-soft text-tone-orange">
            <LockKeyhole className="size-5" />
          </span>
          <div className="min-w-0 flex-1">
            <p className="text-sm font-bold">شارژ کیف پول پس از احراز پایه</p>
            <p className="text-[0.8125rem] text-muted-foreground">احراز سطح ۱ چند دقیقه طول می‌کشد.</p>
          </div>
          <Button variant="secondary" asChild>
            <AppLink href="/kyc">
              <ShieldCheck />
              احراز هویت
            </AppLink>
          </Button>
        </Card>
      )}

      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
        <KpiCard
          title="موجودی قابل استفاده"
          value={formatToman(w?.available, { unit: false })}
          unit="تومان"
          icon={<WalletIcon />}
          tone="indigo"
          loading={wallet.isPending}
          footer={
            w?.lowBalance ? (
              <>
                <span className="font-medium text-tone-rose">موجودی کم است</span>
                {canPay && !locked && (
                  <button
                    type="button"
                    onClick={() => setTopupOpen(true)}
                    className="font-medium text-primary outline-none hover:underline focus-visible:underline"
                  >
                    افزایش
                  </button>
                )}
              </>
            ) : (
              <span className="text-muted-foreground">آماده ارسال</span>
            )
          }
        />
        <KpiCard
          title="رزروشده"
          value={formatToman(w?.held, { unit: false })}
          unit="تومان"
          icon={<LockKeyhole />}
          tone="orange"
          loading={wallet.isPending}
          footer={<span className="text-muted-foreground">برای ارسال‌های در جریان</span>}
        />
        <KpiCard
          title="آخرین شارژ آنلاین"
          value={lastPaid ? formatToman(lastPaid.amount, { unit: false }) : '—'}
          unit={lastPaid ? 'تومان' : undefined}
          icon={<ArrowDownToLine />}
          tone="green"
          loading={payments.isPending}
          className="sm:col-span-2 xl:col-span-1"
          footer={
            <span className="text-muted-foreground">{lastPaid ? formatRelative(lastPaid.paidAt ?? lastPaid.createdAt) : 'هنوز شارژ آنلاینی ندارید'}</span>
          }
        />
      </div>

      <Card className="p-4 sm:p-6">
        <Tabs value={tab} onValueChange={(v) => setParams({ tab: v === 'ledger' ? null : v })}>
          <TabsList aria-label="بخش‌های کیف پول">
            {TABS.map((t) => (
              <TabsTrigger key={t.value} value={t.value}>
                {t.label}
              </TabsTrigger>
            ))}
          </TabsList>
          <TabsContent value="ledger">
            <LedgerTab />
          </TabsContent>
          <TabsContent value="payments">
            <PaymentsTab />
          </TabsContent>
          <TabsContent value="topups">
            <TopupsTab />
          </TabsContent>
          <TabsContent value="invoices">
            <InvoicesTab />
          </TabsContent>
          <TabsContent value="prices">
            <PricesTab />
          </TabsContent>
        </Tabs>
      </Card>

      {canPay && (
        <TopupDialog
          open={topupOpen}
          onOpenChange={(o) => {
            setTopupOpen(o);
            if (!o && search.get('topup')) setParams({ topup: null, amount: null });
          }}
          initialToman={Number(search.get('amount')) || undefined}
        />
      )}
    </>
  );
}
