'use client';

import { Button, Card, formatNumber, formatPercent, formatToman, KpiCard, PageHeader } from '@tekma/ui';
import { CircleCheckBig, Coins, Send, Wallet } from 'lucide-react';
import Link from 'next/link';
import { useGetDashboard } from '@/api/generated/dashboard/dashboard';
import type { DayStats } from '@/api/generated/model';
import { InvitationList } from '@/features/auth/invitations';
import { useCan } from '@/features/auth/session';
import { GettingStarted, startSteps } from './getting-started';
import { OperatorsCard } from './operators-card';
import { RecentRequests } from './recent-requests';
import { TrafficChart } from './traffic-chart';

/** Delivered share of the messages that reached a final state (null when none did). */
export function deliveryRate(d: DayStats | undefined): number | null {
  if (!d) return null;
  const final = d.delivered + d.failed;
  return final > 0 ? d.delivered / final : null;
}

/** «پیشخوان»: KPIs, 30-day chart, operators, recent requests, onboarding. */
export function DashboardPage() {
  const { me, can } = useCan();
  const dashboard = useGetDashboard({ query: { refetchInterval: 60_000 } });
  const d = dashboard.data;
  const loading = dashboard.isPending;
  const canMoney = can('wallet.read');
  const canSend = can('messages.send');

  const steps =
    me?.account && d
      ? startSteps({
          kycLevel: me.account.kycLevel,
          hasBalance: !!d.wallet && d.wallet.available + d.wallet.held > 0,
          hasTraffic: d.recentRequests.length > 0 || d.series.some((p) => p.sent > 0),
          can: (p) => can(p as Parameters<typeof can>[0]),
        })
      : null;

  const todayRate = deliveryRate(d?.today);
  const yesterdayRate = deliveryRate(d?.yesterday);

  return (
    <>
      <PageHeader
        title="پیشخوان"
        breadcrumbs={[{ label: 'خانه' }]}
        subtitle={me?.account ? `نمای امروز ${me.account.name}` : 'نمای امروز حساب شما'}
        actions={
          <>
            {can('wallet.pay') && (
              <Button asChild variant="secondary">
                <Link href="/wallet">
                  <Wallet />
                  افزایش موجودی
                </Link>
              </Button>
            )}
            {canSend && (
              <Button asChild>
                <Link href="/send">
                  <Send className="rtl:-scale-x-100" />
                  ارسال پیامک
                </Link>
              </Button>
            )}
          </>
        }
      />

      {me && me.invitations.length > 0 && (
        <Card className="p-4 sm:p-6">
          <h2 className="mb-4 text-[0.9375rem] font-bold">دعوت به حساب‌های دیگر</h2>
          <InvitationList invitations={me.invitations} />
        </Card>
      )}

      {steps && <GettingStarted steps={steps} />}

      <section aria-label="شاخص‌های امروز" className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        {canMoney && (
          <KpiCard
            title="موجودی کیف پول"
            value={formatToman(d?.wallet?.available, { unit: false })}
            unit="تومان"
            icon={<Wallet />}
            tone="indigo"
            loading={loading}
            link={can('wallet.pay') ? { href: '/wallet', label: 'افزایش موجودی' } : { href: '/wallet', label: 'گردش حساب' }}
          />
        )}
        <KpiCard
          title="پیامک‌های امروز"
          value={formatNumber(d?.today.sent ?? 0)}
          unit="پیامک"
          icon={<Send className="rtl:-scale-x-100" />}
          tone="sky"
          loading={loading}
          comparison={d ? { current: d.today.sent, previous: d.yesterday.sent } : undefined}
        />
        <KpiCard
          title="نرخ تحویل امروز"
          value={todayRate === null ? '—' : formatPercent(todayRate)}
          icon={<CircleCheckBig />}
          tone="green"
          loading={loading}
          comparison={
            d && todayRate !== null && yesterdayRate !== null
              ? { current: todayRate, previous: yesterdayRate, format: (n) => formatPercent(n) }
              : d
                ? { current: 0, previous: 0, format: () => (yesterdayRate === null ? '—' : formatPercent(yesterdayRate)) }
                : undefined
          }
        />
        {canMoney && (
          <KpiCard
            title="هزینه امروز"
            value={formatToman(d?.today.cost ?? 0, { unit: false })}
            unit="تومان"
            icon={<Coins />}
            tone="orange"
            loading={loading}
            comparison={d ? { current: d.today.cost, previous: d.yesterday.cost, format: (n) => formatToman(n), goodDirection: 'neutral' } : undefined}
          />
        )}
      </section>

      <div className="grid gap-4 sm:gap-6 lg:grid-cols-3">
        <TrafficChart series={d?.series} loading={loading} canSeeMoney={canMoney} canSend={canSend} />
        <OperatorsCard stats={d?.byOperator} loading={loading} />
      </div>

      <RecentRequests items={d?.recentRequests} loading={loading} canSeeMoney={canMoney} canSend={canSend} />
    </>
  );
}
