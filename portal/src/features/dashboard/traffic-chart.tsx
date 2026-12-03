'use client';

import {
  AreaChart,
  Button,
  Card,
  CardAction,
  CardContent,
  CardHeader,
  CardTitle,
  ChartLegend,
  EmptyState,
  formatIsoDay,
  formatNumber,
  formatToman,
  SegmentedControl,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  type ChartPoint,
} from '@tekma/ui';
import { Send } from 'lucide-react';
import Link from 'next/link';
import { useMemo, useState } from 'react';
import type { SeriesPoint } from '@/api/generated/model';

type Metric = 'count' | 'amount';
type Period = 'daily' | 'weekly';

/** Sums days into 7-day buckets ending today (the last bucket is the current week). */
export function weekly(series: readonly SeriesPoint[]): SeriesPoint[] {
  const out: SeriesPoint[] = [];
  for (let end = series.length; end > 0; end -= 7) {
    const chunk = series.slice(Math.max(0, end - 7), end);
    out.unshift({
      date: chunk[0]!.date,
      sent: chunk.reduce((s, p) => s + p.sent, 0),
      delivered: chunk.reduce((s, p) => s + p.delivered, 0),
      cost: chunk.reduce((s, p) => s + p.cost, 0),
    });
  }
  return out;
}

/**
 * The 30-day traffic card: «تعداد / مبلغ» segmented control and a
 * روزانه/هفتگی period, area chart with delivered as a dashed line.
 */
export function TrafficChart({
  series,
  loading,
  canSeeMoney,
  canSend,
}: {
  series: SeriesPoint[] | undefined;
  loading: boolean;
  canSeeMoney: boolean;
  canSend: boolean;
}) {
  const [metric, setMetric] = useState<Metric>('count');
  const [period, setPeriod] = useState<Period>('daily');
  const shown = metric === 'amount' && !canSeeMoney ? 'count' : metric;

  const points: ChartPoint[] = useMemo(() => {
    const src = series ? (period === 'weekly' ? weekly(series) : series) : [];
    return src.map((p) => (shown === 'count' ? { key: p.date, value: p.sent, secondary: p.delivered } : { key: p.date, value: p.cost }));
  }, [series, period, shown]);
  const empty = !loading && (series ?? []).every((p) => p.sent === 0);

  const label = (key: string) => (period === 'weekly' ? `هفته ${formatIsoDay(key)}` : formatIsoDay(key));

  return (
    <Card className="lg:col-span-2">
      <CardHeader>
        <div>
          <CardTitle>نمودار ارسال‌ها</CardTitle>
          {shown === 'count' && !empty && (
            <ChartLegend
              className="mt-1"
              items={[
                { label: 'ارسال‌شده', color: 'var(--chart-1)' },
                { label: 'تحویل‌شده', color: 'var(--chart-2)', dashed: true },
              ]}
            />
          )}
        </div>
        <CardAction>
          {canSeeMoney && (
            <SegmentedControl
              aria-label="نوع نمودار"
              value={shown}
              onValueChange={setMetric}
              options={[
                { value: 'count', label: 'تعداد' },
                { value: 'amount', label: 'مبلغ' },
              ]}
            />
          )}
          <Select value={period} onValueChange={(v) => setPeriod(v as Period)}>
            <SelectTrigger size="sm" className="w-28" aria-label="بازه نمودار">
              <SelectValue />
            </SelectTrigger>
            <SelectContent align="end">
              <SelectItem value="daily">روزانه</SelectItem>
              <SelectItem value="weekly">هفتگی</SelectItem>
            </SelectContent>
          </Select>
        </CardAction>
      </CardHeader>
      <CardContent>
        {empty ? (
          <EmptyState
            size="compact"
            icon={<Send />}
            title="هنوز پیامکی ارسال نکرده‌اید"
            description="نمودار ۳۰ روز اخیر اینجا نمایش داده می‌شود."
            action={
              canSend ? (
                <Button asChild variant="soft">
                  <Link href="/send">اولین ارسال</Link>
                </Button>
              ) : undefined
            }
          />
        ) : (
          <AreaChart
            data={points}
            loading={loading}
            height={280}
            aria-label={shown === 'count' ? 'تعداد پیامک‌های ۳۰ روز اخیر' : 'هزینه ۳۰ روز اخیر'}
            formatLabel={label}
            formatValue={shown === 'count' ? (n) => formatNumber(n) : (n) => formatToman(n)}
            formatAxis={shown === 'count' ? undefined : (n) => formatToman(n, { compact: true, unit: false })}
            valueLabel={shown === 'count' ? 'ارسال‌شده' : 'هزینه'}
            secondaryLabel={shown === 'count' ? 'تحویل‌شده' : undefined}
          />
        )}
      </CardContent>
    </Card>
  );
}
