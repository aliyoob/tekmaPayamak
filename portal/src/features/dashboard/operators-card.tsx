'use client';

import { BarList, Card, CardContent, CardDescription, CardHeader, CardTitle, EmptyState, formatNumber, type Tone } from '@tekma/ui';
import { RadioTower } from 'lucide-react';
import type { OperatorStats } from '@/api/generated/model';
import { operatorLabel } from '@/lib/labels';

const TONE: Record<OperatorStats['operator'], Tone> = { mci: 'sky', irancell: 'amber', rightel: 'violet', mvno: 'slate', unknown: 'slate' };

/** Delivery by operator over the last 7 days: traffic bars + delivery-rate chips. */
export function OperatorsCard({ stats, loading }: { stats: OperatorStats[] | undefined; loading: boolean }) {
  const items = (stats ?? []).filter((s) => s.sent > 0).sort((a, b) => b.sent - a.sent);
  return (
    <Card>
      <CardHeader>
        <div>
          <CardTitle>تحویل به تفکیک اپراتور</CardTitle>
          <CardDescription>۷ روز اخیر</CardDescription>
        </div>
      </CardHeader>
      <CardContent>
        {!loading && items.length === 0 ? (
          <EmptyState size="compact" icon={<RadioTower />} tone="slate" title="هنوز داده‌ای نیست" />
        ) : (
          <BarList
            loading={loading}
            items={items.map((s) => ({
              key: s.operator,
              label: operatorLabel[s.operator],
              value: s.sent,
              valueLabel: `${formatNumber(s.sent)} پیامک`,
              rate: s.sent ? s.delivered / s.sent : null,
              tone: TONE[s.operator],
            }))}
          />
        )}
      </CardContent>
    </Card>
  );
}
