'use client';

import { HourglassIcon } from 'lucide-react';
import type { LineRequest, LineRequestStatus, TicketStatus } from '@/api/support/model';
import { StatusBadge } from '@/components/common/values';
import { formatDuration, toPersianDigits } from '@/lib/format';
import { checklistProgress, lineRequestStatusLabel, lineRequestStatusTone, ticketStatusLabel, ticketStatusTone, waitingTone } from '@/lib/labels-support';
import { cn } from '@/lib/utils';

export function TicketStatusBadge({ status }: { status: TicketStatus }) {
  return <StatusBadge tone={ticketStatusTone[status]}>{ticketStatusLabel[status]}</StatusBadge>;
}

export function LineRequestStatusBadge({ status }: { status: LineRequestStatus }) {
  return <StatusBadge tone={lineRequestStatusTone[status]}>{lineRequestStatusLabel[status]}</StatusBadge>;
}

/** «#۱۰۴۲», kept left-to-right so the sign stays before the number in RTL text. */
export function TicketNumber({ n, className }: { n: number; className?: string }) {
  return (
    <span dir="ltr" className={cn('tabular-nums', className)}>
      #{toPersianDigits(n)}
    </span>
  );
}

/** How long something has been waiting, colored by urgency (calm → warning at 4h → late at 24h). */
export function WaitingTime({ since, now, label }: { since: string; now: number; label?: string }) {
  const ms = now - Date.parse(since);
  const tone = waitingTone(ms);
  return (
    <span
      className={cn(
        'inline-flex items-center gap-1 text-sm whitespace-nowrap tabular-nums',
        tone === 'danger' && 'font-medium text-destructive',
        tone === 'warning' && 'text-[color-mix(in_oklch,var(--warning),black_35%)] dark:text-warning',
        tone === 'neutral' && 'text-muted-foreground',
      )}
      title={label}
    >
      <HourglassIcon className="size-3.5" aria-hidden />
      {label && <span className="sr-only">{label}: </span>}
      {formatDuration(ms)}
    </span>
  );
}

/** Done/total checklist bar with «۳ از ۷». */
export function ChecklistMeter({ request, className }: { request: Pick<LineRequest, 'checklist'>; className?: string }) {
  const { done, total } = checklistProgress(request);
  const pct = total ? (done / total) * 100 : 0;
  return (
    <div className={cn('flex min-w-24 flex-col gap-1', className)}>
      <div
        role="meter"
        aria-label="پیشرفت چک‌لیست"
        aria-valuemin={0}
        aria-valuemax={total}
        aria-valuenow={done}
        aria-valuetext={`${toPersianDigits(done)} از ${toPersianDigits(total)}`}
        className="h-1.5 w-full overflow-hidden rounded-full bg-muted"
      >
        <span className={cn('block h-full rounded-full', done === total ? 'bg-success' : 'bg-primary')} style={{ width: `${pct}%` }} />
      </div>
      <span className="text-xs text-muted-foreground tabular-nums">
        {toPersianDigits(done)} از {toPersianDigits(total)}
      </span>
    </div>
  );
}
