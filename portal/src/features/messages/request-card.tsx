'use client';

import { useQueryClient } from '@tanstack/react-query';
import { Badge, Button, Card, cn, ConfirmDialog, formatNumber, formatPercent, IconTile, JalaliDate, Money, toast, toPersianDigits } from '@tekma/ui';
import { Ban, CalendarClock, KeyRound, ListFilter, MessageSquareText, Repeat2 } from 'lucide-react';
import { useState } from 'react';
import { useCancelMessageRequest } from '@/api/generated/messaging/messaging';
import type { MessageRequest } from '@/api/generated/model';
import { useCan } from '@/features/auth/session';
import { requestKindLabel, requestProgress, requestSourceLabel, type RequestProgress } from './labels';

const SEGMENTS: { key: keyof Omit<RequestProgress, 'total' | 'waiting'>; label: string; bar: string; dot: string }[] = [
  { key: 'delivered', label: 'تحویل شد', bar: 'bg-tone-green', dot: 'bg-tone-green' },
  { key: 'pending', label: 'در جریان', bar: 'bg-tone-sky', dot: 'bg-tone-sky' },
  { key: 'failed', label: 'ناموفق', bar: 'bg-tone-rose', dot: 'bg-tone-rose' },
  { key: 'canceled', label: 'لغو شد', bar: 'bg-tone-slate/50', dot: 'bg-tone-slate/60' },
];

/** A stacked bar of a request's message states with a legend. */
export function RequestProgressBar({ progress, className }: { progress: RequestProgress; className?: string }) {
  const total = Math.max(1, progress.delivered + progress.pending + progress.failed + progress.canceled);
  return (
    <div className={cn('flex flex-col gap-2.5', className)}>
      <div
        className="flex h-2.5 w-full overflow-hidden rounded-full bg-muted"
        role="img"
        aria-label={SEGMENTS.map((s) => `${s.label} ${toPersianDigits(progress[s.key])}`).join('، ')}
      >
        {SEGMENTS.map((s) =>
          progress[s.key] > 0 ? (
            <span
              key={s.key}
              className={cn('h-full transition-[width] duration-700 ease-out first:rounded-s-full last:rounded-e-full', s.bar)}
              style={{ width: `${(progress[s.key] / total) * 100}%` }}
            />
          ) : null,
        )}
      </div>
      <ul className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
        {SEGMENTS.filter((s) => progress[s.key] > 0 || s.key === 'delivered').map((s) => (
          <li key={s.key} className="flex items-center gap-1.5">
            <span aria-hidden className={cn('size-2 rounded-full', s.dot)} />
            {s.label}
            <span className="font-bold text-foreground tabular-nums-fa">{formatNumber(progress[s.key])}</span>
          </li>
        ))}
      </ul>
    </div>
  );
}

/** One send request: preview, badges, progress, price; actions to see its messages or cancel the rest. */
export function RequestCard({ request: r, onShowMessages, className }: { request: MessageRequest; onShowMessages?: (id: string) => void; className?: string }) {
  const { can } = useCan();
  const queryClient = useQueryClient();
  const [confirm, setConfirm] = useState(false);
  const progress = requestProgress(r);
  const final = progress.delivered + progress.failed;
  const rate = final > 0 ? progress.delivered / final : null;
  const scheduled = !!r.sendAt && !r.canceledAt && progress.waiting > 0;
  const cancelable = can('messages.send') && progress.waiting > 0 && !r.canceledAt;
  const cancel = useCancelMessageRequest({
    mutation: {
      onSuccess: () => {
        toast.success('ارسال‌های باقی‌مانده لغو شد.');
        void queryClient.invalidateQueries({
          predicate: (q) => typeof q.queryKey[0] === 'string' && /\/portal\/v1\/(message|dashboard|wallet)/.test(q.queryKey[0]),
        });
      },
    },
  });

  return (
    <Card className={cn('flex flex-col gap-4 p-4 sm:p-5', className)}>
      <div className="flex items-start gap-3">
        <IconTile tone={r.kind === 'otp' ? 'violet' : r.kind === 'p2p' ? 'orange' : 'sky'} size="sm" className="mt-0.5">
          {r.kind === 'otp' ? <KeyRound /> : r.kind === 'p2p' ? <Repeat2 /> : <MessageSquareText />}
        </IconTile>
        <div className="flex min-w-0 flex-1 flex-col gap-1.5">
          <p dir="auto" className="line-clamp-2 text-sm leading-6 font-medium">
            {r.bodyPreview || '—'}
          </p>
          <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
            <Badge tone="slate">{requestKindLabel[r.kind] ?? r.kind}</Badge>
            <Badge tone="outline">{requestSourceLabel[r.source] ?? r.source}</Badge>
            {r.sandbox && <Badge tone="violet">آزمایشی</Badge>}
            {scheduled && (
              <Badge tone="indigo">
                <CalendarClock />
                <JalaliDate value={r.sendAt} format="datetime" />
              </Badge>
            )}
            {r.canceledAt && <Badge tone="rose">لغو شده</Badge>}
            <span aria-hidden>·</span>
            <span dir="ltr" className="font-mono tabular-nums-fa">
              {toPersianDigits(r.sender)}
            </span>
            <span aria-hidden>·</span>
            <JalaliDate value={r.createdAt} format="relative" />
          </div>
        </div>
        <div className="hidden shrink-0 flex-col items-end gap-0.5 sm:flex">
          {r.sandbox ? <span className="text-sm text-muted-foreground">رایگان</span> : <Money rial={r.totalPrice ?? 0} className="text-sm font-bold" />}
          <span className="text-xs text-muted-foreground tabular-nums-fa">{formatNumber(r.recipients)} گیرنده</span>
        </div>
      </div>

      <RequestProgressBar progress={progress} />

      <div className="flex flex-wrap items-center gap-2 border-t pt-3">
        <span className="text-xs text-muted-foreground">
          نرخ تحویل <span className="font-bold text-foreground tabular-nums-fa">{rate === null ? '—' : formatPercent(rate)}</span>
          {r.rejected > 0 && <span className="ms-2 text-tone-rose tabular-nums-fa">· {toPersianDigits(r.rejected)} کنار گذاشته شد</span>}
        </span>
        <span className="ms-auto flex items-center gap-1.5 sm:hidden">
          {r.sandbox ? <span className="text-xs text-muted-foreground">رایگان</span> : <Money rial={r.totalPrice ?? 0} className="text-xs font-bold" />}
        </span>
        <div className="flex w-full items-center gap-2 sm:ms-auto sm:w-auto">
          {cancelable && (
            <Button variant="destructive-soft" size="sm" onClick={() => setConfirm(true)} className="max-sm:flex-1">
              <Ban />
              لغو باقی‌مانده
            </Button>
          )}
          {onShowMessages && (
            <Button variant="secondary" size="sm" onClick={() => onShowMessages(r.id)} className="max-sm:flex-1">
              <ListFilter />
              پیام‌ها
            </Button>
          )}
        </div>
      </div>

      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        tone="danger"
        title="لغو ارسال‌های باقی‌مانده؟"
        description={`${toPersianDigits(progress.waiting)} پیام هنوز ارسال نشده‌اند؛ لغو می‌شوند و هزینه‌شان به کیف پول برمی‌گردد.`}
        confirmLabel="لغو ارسال"
        onConfirm={() => cancel.mutateAsync({ requestId: r.id })}
      />
    </Card>
  );
}
