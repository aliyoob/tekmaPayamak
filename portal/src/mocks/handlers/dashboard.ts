/**
 * /dashboard, computed from the mock traffic like the real one: Tehran days,
 * sandbox excluded, money fields null without wallet.read.
 */
import { addJalaliDays, jalaliToDate, jalaliToGregorian, toJalali } from '@tekma/ui/jalali';
import type { Dashboard, DashboardAlert, DayStats, MessageStatus, OperatorStats, SeriesPoint } from '@/api/generated/model';
import { db, scoped, strip, type MockAccount, type MockUser } from '../db';
import { json, route } from '../http';
import { walletOf } from './wallet';

const FAILED: MessageStatus[] = [
  'UNDELIVERED',
  'EXPIRED',
  'REJECTED_BLACKLIST',
  'REJECTED_CONTENT',
  'REJECTED_SENDER',
  'REJECTED_INVALID',
  'FAILED_PROVIDER',
  'FAILED',
];

/** Share of traffic and delivery rate per operator (mock approximation). */
const OPERATORS: { operator: OperatorStats['operator']; share: number; rate: number }[] = [
  { operator: 'mci', share: 0.48, rate: 0.968 },
  { operator: 'irancell', share: 0.37, rate: 0.952 },
  { operator: 'rightel', share: 0.1, rate: 0.931 },
  { operator: 'mvno', share: 0.05, rate: 0.9 },
];

function dayBounds(now: Date, daysAgo: number): [number, number] {
  const today = toJalali(now);
  return [jalaliToDate(addJalaliDays(today, -daysAgo)).getTime(), jalaliToDate(addJalaliDays(today, -daysAgo + 1)).getTime()];
}

export function dashboardOf(account: MockAccount, user: MockUser, canSeeMoney: boolean, now = new Date()): Dashboard {
  const traffic = scoped(db.requests, account.id).filter((r) => !r.sandbox && !(r.sendAt && new Date(r.sendAt).getTime() > now.getTime()) && !r.canceledAt);

  const stats = (from: number, to: number): DayStats => {
    const s: DayStats = { sent: 0, delivered: 0, failed: 0, pending: 0, cost: 0 };
    for (const r of traffic) {
      const t = new Date(r.createdAt).getTime();
      if (t < from || t >= to) continue;
      const counts = r.statusCounts as Record<string, number>;
      const sent = r.recipients - r.rejected;
      const delivered = counts.DELIVERED ?? 0;
      const failed = FAILED.reduce((n, k) => n + (counts[k] ?? 0), 0);
      s.sent += sent;
      s.delivered += delivered;
      s.failed += failed;
      s.pending += Math.max(0, sent - delivered - failed);
      s.cost += r.totalPrice ?? 0;
    }
    if (!canSeeMoney) s.cost = 0;
    return s;
  };

  const series: SeriesPoint[] = [];
  for (let d = 29; d >= 0; d--) {
    const [from, to] = dayBounds(now, d);
    const s = stats(from, to);
    const j = addJalaliDays(toJalali(now), -d);
    const g = jalaliToGregorian(j.jy, j.jm, j.jd);
    series.push({ date: `${g.gy}-${String(g.gm).padStart(2, '0')}-${String(g.gd).padStart(2, '0')}`, sent: s.sent, delivered: s.delivered, cost: s.cost });
  }

  const [weekFrom] = dayBounds(now, 6);
  const week = stats(weekFrom, now.getTime() + 1);
  const byOperator: OperatorStats[] =
    week.sent === 0
      ? []
      : OPERATORS.map((o) => ({ operator: o.operator, sent: Math.round(week.sent * o.share), delivered: Math.round(week.sent * o.share * o.rate) }));

  const alerts: DashboardAlert[] = [];
  if (account.kycStatus === 'not_submitted' && account.kycLevel === 0) alerts.push('kyc_required');
  if (account.kycStatus === 'checking') alerts.push('kyc_checking');
  if (account.kycStatus === 'pending') alerts.push('kyc_pending');
  if (account.kycStatus === 'rejected') alerts.push('kyc_rejected');
  if (canSeeMoney && account.kycLevel >= 1 && account.available < account.lowBalanceThreshold) alerts.push('low_balance');
  if (user.email && !user.emailVerified) alerts.push('email_unverified');
  const weekAgo = now.getTime() - 7 * 86_400_000;
  if (scoped(db.templates, account.id).some((t) => t.status === 'rejected' && new Date(t.createdAt).getTime() > weekAgo)) alerts.push('template_rejected');
  const dayAgo = now.getTime() - 86_400_000;
  if (scoped(db.deliveries, account.id).some((d) => d.status === 'failed' && new Date(d.createdAt).getTime() > dayAgo)) alerts.push('webhook_failing');

  const [todayFrom, todayTo] = dayBounds(now, 0);
  const [yFrom, yTo] = dayBounds(now, 1);
  return {
    wallet: canSeeMoney ? walletOf(account) : null,
    today: stats(todayFrom, todayTo),
    yesterday: stats(yFrom, yTo),
    series,
    byOperator,
    recentRequests: scoped(db.requests, account.id)
      .sort((a, b) => b.createdAt.localeCompare(a.createdAt))
      .slice(0, 5)
      .map((r) => strip(r)),
    alerts,
  };
}

export const dashboardHandlers = [
  route('get', '/dashboard', 'session', ({ account, user, permissions }) => json<Dashboard>(dashboardOf(account, user, permissions.includes('wallet.read')))),
];
