'use client';

import { Badge, Card, cn, IconTile, Skeleton, StatusBadge, toPersianDigits } from '@tekma/ui';
import { CheckIcon, LockKeyhole } from 'lucide-react';
import { useEffect, useRef } from 'react';
import type { KycState } from '@/api/generated/model';
import { kycStatusLabel } from '@/lib/labels';
import { LEVELS } from './labels';
import { ProgressRing } from './status-hero';
import { progressOf } from './steps';

/** On small screens the cards scroll sideways: bring the current level into view (no vertical jump). */
function useCenterCurrent(level: number | undefined) {
  const ref = useRef<HTMLOListElement>(null);
  useEffect(() => {
    const list = ref.current;
    if (!list || level === undefined) return;
    const frame = requestAnimationFrame(() => {
      const el = list.querySelector<HTMLElement>('[aria-current="step"]');
      if (!el || list.scrollWidth <= list.clientWidth) return;
      const a = el.getBoundingClientRect();
      const b = list.getBoundingClientRect();
      list.scrollTo({ left: list.scrollLeft + a.left + a.width / 2 - (b.left + b.width / 2), behavior: 'instant' });
    });
    return () => cancelAnimationFrame(frame);
  }, [level]);
  return ref;
}

/** Top of /kyc: progress ring with the current level, then the three level cards and what each unlocks. */
export function LevelOverview({ state }: { state: KycState | undefined }) {
  const listRef = useCenterCurrent(state?.level);
  if (!state) {
    return (
      <Card className="flex flex-col gap-5 p-4 sm:p-6 lg:flex-row lg:items-center" aria-hidden>
        <div className="flex items-center gap-4 lg:w-60">
          <Skeleton className="size-28 rounded-full" />
          <div className="flex flex-col gap-2">
            <Skeleton className="h-4 w-20" />
            <Skeleton className="h-6 w-24" />
          </div>
        </div>
        <div className="grid flex-1 gap-3 md:grid-cols-3">
          {[0, 1, 2].map((i) => (
            <Skeleton key={i} className="h-40 rounded-2xl" />
          ))}
        </div>
      </Card>
    );
  }
  const status = kycStatusLabel[state.status];
  const next = Math.min(2, state.level + 1);
  return (
    <Card className="@container p-4 sm:p-6">
      <div className="flex flex-col gap-5 @4xl:flex-row @4xl:items-center @4xl:gap-8">
        <div className="flex items-center gap-4 @4xl:w-48 @4xl:shrink-0 @4xl:flex-col @4xl:text-center">
          <ProgressRing value={progressOf(state)} size={112}>
            <span className="flex flex-col items-center leading-tight">
              <span className="text-[0.6875rem] text-muted-foreground">سطح</span>
              <span className="text-3xl font-black tabular-nums-fa">{toPersianDigits(state.level)}</span>
              <span className="text-[0.6875rem] text-muted-foreground">از ۲</span>
            </span>
          </ProgressRing>
          <div className="flex flex-col gap-2 @4xl:items-center">
            <p className="text-sm text-muted-foreground">وضعیت احراز</p>
            <StatusBadge tone={status.tone}>{status.label}</StatusBadge>
          </div>
        </div>

        <div className="@container min-w-0 flex-1">
          <ol
            ref={listRef}
            className="no-scrollbar -mx-4 flex snap-x snap-mandatory gap-3 overflow-x-auto px-4 pb-1 sm:mx-0 sm:px-0 @2xl:grid @2xl:grid-cols-3 @2xl:overflow-visible @2xl:pb-0"
          >
            {LEVELS.map((l) => {
              const reached = state.level >= l.level;
              const isCurrent = state.level === l.level;
              const isNext = l.level === next && !reached;
              const Icon = l.icon;
              return (
                <li
                  key={l.level}
                  aria-current={isCurrent ? 'step' : undefined}
                  className={cn(
                    'relative flex w-60 shrink-0 snap-start flex-col gap-3 rounded-2xl border p-4 transition-colors @2xl:w-auto',
                    isCurrent && 'border-primary bg-primary-soft/40 ring-1 ring-primary',
                    isNext && 'border-dashed border-[color-mix(in_oklch,var(--border),var(--primary)_35%)]',
                    !reached && !isNext && 'bg-muted/30',
                  )}
                >
                  <div className="flex items-center gap-3">
                    <IconTile tone={reached ? (l.level === 2 ? 'violet' : l.level === 1 ? 'indigo' : 'sky') : 'slate'} size="sm">
                      <Icon />
                    </IconTile>
                    <div className="min-w-0 flex-1">
                      <p className="text-xs text-muted-foreground">سطح {toPersianDigits(l.level)}</p>
                      <p className="text-sm font-bold">{l.title}</p>
                    </div>
                    {isCurrent ? (
                      <Badge tone="solid">فعلی</Badge>
                    ) : reached ? (
                      <span className="grid size-6 place-items-center rounded-full bg-tone-green-soft text-tone-green" aria-label="انجام شد">
                        <CheckIcon className="size-3.5" strokeWidth={3} />
                      </span>
                    ) : isNext ? (
                      <Badge tone="indigo">بعدی</Badge>
                    ) : (
                      <LockKeyhole className="size-4 text-muted-foreground" aria-label="قفل" />
                    )}
                  </div>
                  <ul className="flex flex-col gap-2">
                    {l.unlocks.map((u) => {
                      const UIcon = u.icon;
                      return (
                        <li key={u.text} className={cn('flex items-center gap-2 text-[0.8125rem]', reached ? 'text-foreground/85' : 'text-muted-foreground')}>
                          <UIcon className={cn('size-4 shrink-0', reached ? 'text-tone-green' : 'text-muted-foreground/70')} aria-hidden />
                          {u.text}
                        </li>
                      );
                    })}
                  </ul>
                </li>
              );
            })}
          </ol>
        </div>
      </div>
    </Card>
  );
}
