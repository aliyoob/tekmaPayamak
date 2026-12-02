'use client';

import { ArrowDownRight, ArrowUpRight, ChevronLeft } from 'lucide-react';
import type { ReactNode } from 'react';
import { cn } from '../lib/cn';
import { delta, formatNumber, formatPercent } from '../lib/format';
import { IconTile, type Tone } from './display';
import { AppLink } from './link';
import { Skeleton } from './skeleton';

export interface KpiComparison {
  /** Footer label, default «دیروز». */
  label?: string;
  current: number;
  previous: number;
  /** Prints the previous value next to the label (default: Persian number). */
  format?: (n: number) => string;
  /** Which change is good news: 'up' (default) is green when rising; 'down' for costs/failures; 'neutral' stays gray. */
  goodDirection?: 'up' | 'down' | 'neutral';
}

export interface KpiCardProps {
  title: string;
  /** The big number, already formatted (use formatNumber / formatToman({unit:false})). */
  value: ReactNode;
  /** Small unit after the number: «تومان», «پیامک». */
  unit?: ReactNode;
  icon: ReactNode;
  /** Pastel tile color; give each card of a row its own. */
  tone?: Tone;
  /** Footer «دیروز» row with a green/red change chip. */
  comparison?: KpiComparison;
  /** Footer link instead of a comparison (e.g. «مشاهده صف …»). */
  link?: { href: string; label: string };
  /** Any other footer content. */
  footer?: ReactNode;
  loading?: boolean;
  className?: string;
}

/** A change chip: «↑ ۱۲٪» green, «↓ ۸٪» red, «-» gray when there is nothing to compare. */
export function DeltaChip({
  current,
  previous,
  goodDirection = 'up',
  className,
}: {
  current: number;
  previous: number;
  goodDirection?: 'up' | 'down' | 'neutral';
  className?: string;
}) {
  const d = delta(current, previous);
  const good = goodDirection === 'neutral' || d.trend === 'flat' ? null : (d.trend === 'up') === (goodDirection === 'up');
  const Icon = d.trend === 'up' ? ArrowUpRight : ArrowDownRight;
  return (
    <span
      className={cn(
        'inline-flex h-6 min-w-6 items-center justify-center gap-0.5 rounded-lg px-1.5 text-xs font-bold tabular-nums-fa',
        good === null ? 'bg-muted text-muted-foreground' : good ? 'bg-tone-green-soft text-tone-green' : 'bg-tone-rose-soft text-tone-rose',
        className,
      )}
    >
      {d.percent === null || d.trend === 'flat' ? (
        <span aria-label="بدون تغییر">-</span>
      ) : (
        <>
          <Icon className="size-3.5 rtl:-scale-x-100" aria-hidden />
          <span>
            <span className="sr-only">{d.trend === 'up' ? 'افزایش' : 'کاهش'} </span>
            {formatPercent(d.percent, d.percent < 0.1 ? 1 : 0)}
          </span>
        </>
      )}
    </span>
  );
}

/**
 * KPI card of the reference style: title + big number on the start side,
 * a pastel icon tile on the end, a hairline, then «دیروز» with a change chip
 * (or a link). Use in a `grid gap-4 sm:grid-cols-2 xl:grid-cols-4` row.
 */
export function KpiCard({ title, value, unit, icon, tone = 'indigo', comparison, link, footer, loading = false, className }: KpiCardProps) {
  const fmt = comparison?.format ?? ((n: number) => formatNumber(n));
  const hasFooter = !!(comparison || link || footer);
  return (
    <section
      data-slot="kpi-card"
      aria-busy={loading || undefined}
      className={cn('flex flex-col rounded-card border bg-card p-5 shadow-card sm:p-6 xl:p-5 2xl:p-6', className)}
    >
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <h3 className="truncate text-sm text-muted-foreground">{title}</h3>
          <div className="mt-3 flex min-h-9 items-baseline gap-1.5">
            {loading ? (
              <Skeleton className="h-8 w-28" />
            ) : (
              <>
                <span className="truncate text-[1.75rem] leading-9 font-black tracking-tight tabular-nums-fa xl:text-[1.375rem] 2xl:text-[1.75rem]">
                  {value}
                </span>
                {unit && <span className="text-xs font-medium text-muted-foreground">{unit}</span>}
              </>
            )}
          </div>
        </div>
        <IconTile tone={tone}>{icon}</IconTile>
      </div>
      {hasFooter && (
        <div className="mt-5 flex min-h-6 items-center justify-between gap-2 border-t pt-4 text-[0.8125rem]">
          {loading ? (
            <Skeleton className="h-4 w-24" />
          ) : comparison ? (
            <>
              <span className="text-muted-foreground">
                {comparison.label ?? 'دیروز'} <span className="font-medium text-foreground/80 tabular-nums-fa">{fmt(comparison.previous)}</span>
              </span>
              <DeltaChip current={comparison.current} previous={comparison.previous} goodDirection={comparison.goodDirection} />
            </>
          ) : link ? (
            <AppLink
              href={link.href}
              className="inline-flex items-center gap-1 font-medium text-primary transition-colors outline-none hover:text-primary/80 focus-visible:underline"
            >
              {link.label}
              <ChevronLeft className="size-4 ltr:rotate-180" aria-hidden />
            </AppLink>
          ) : (
            footer
          )}
        </div>
      )}
    </section>
  );
}
