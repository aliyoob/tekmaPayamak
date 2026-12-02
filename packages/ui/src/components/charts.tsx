'use client';

import { useCallback, useEffect, useId, useMemo, useRef, useState, type ReactNode } from 'react';
import { cn } from '../lib/cn';
import { formatCompactNumber, formatNumber, formatPercent } from '../lib/format';
import { toneClasses, type Tone } from './display';
import { Skeleton } from './skeleton';

// ------------------------------------------------------------ AreaChart

export interface ChartPoint {
  /** Stable key of the point (e.g. an ISO date); passed to `formatLabel`. */
  key: string;
  value: number;
  /** Optional second series drawn as a line (e.g. delivered vs sent). */
  secondary?: number;
}

export interface AreaChartProps {
  data: readonly ChartPoint[];
  /** Tooltip values, e.g. formatNumber or (r) => formatToman(r). */
  formatValue?: (n: number) => string;
  /** Y-axis ticks (compact by default: «۱٫۲ هزار»). */
  formatAxis?: (n: number) => string;
  /** X-axis and tooltip title, e.g. formatIsoDay. */
  formatLabel?: (key: string) => string;
  valueLabel?: string;
  secondaryLabel?: string;
  height?: number;
  loading?: boolean;
  /** Time runs from right (oldest) to left (newest), like the text. */
  rtl?: boolean;
  /** Describes the chart for screen readers. */
  'aria-label': string;
  className?: string;
}

/** Number of intervals on the Y axis. */
const Y_STEPS = 4;

/**
 * A round tick step so that Y_STEPS steps cover v: 1, 2, 2.5 or 5 × 10ⁿ,
 * never fractional (counts and rial amounts are integers), so small values
 * get ticks like 0–1–2–3–4 instead of 0–1.3–2.5–3.8–5.
 */
export function niceStep(v: number): number {
  if (v <= 0) return 1;
  const raw = v / Y_STEPS;
  const exp = Math.pow(10, Math.floor(Math.log10(raw)));
  const f = raw / exp;
  const step = (f <= 1 ? 1 : f <= 2 ? 2 : f <= 2.5 ? 2.5 : f <= 5 ? 5 : 10) * exp;
  return Math.max(1, Math.ceil(step));
}

/** Monotone cubic path through the points (no overshoot below zero). */
function monotonePath(pts: readonly [number, number][]): string {
  const n = pts.length;
  if (n === 0) return '';
  if (n === 1) return `M${pts[0]![0]},${pts[0]![1]}`;
  const dx: number[] = [];
  const m: number[] = [];
  for (let i = 0; i < n - 1; i++) {
    dx.push(pts[i + 1]![0] - pts[i]![0]);
    m.push((pts[i + 1]![1] - pts[i]![1]) / (dx[i] || 1));
  }
  const t: number[] = [m[0]!];
  for (let i = 1; i < n - 1; i++) {
    t.push(m[i - 1]! * m[i]! <= 0 ? 0 : (3 * (dx[i - 1]! + dx[i]!)) / ((2 * dx[i]! + dx[i - 1]!) / m[i - 1]! + (dx[i]! + 2 * dx[i - 1]!) / m[i]!));
  }
  t.push(m[n - 2]!);
  let d = `M${pts[0]![0]},${pts[0]![1]}`;
  for (let i = 0; i < n - 1; i++) {
    const [x0, y0] = pts[i]!;
    const [x1, y1] = pts[i + 1]!;
    const h = dx[i]! / 3;
    d += ` C${x0 + h},${y0 + t[i]! * h} ${x1 - h},${y1 - t[i + 1]! * h} ${x1},${y1}`;
  }
  return d;
}

/** Width of an element, tracked with a ResizeObserver; the callback ref works across remounts (loading → chart). */
function useWidth<T extends HTMLElement>() {
  const [width, setWidth] = useState(0);
  const observer = useRef<ResizeObserver | null>(null);
  const node = useRef<T | null>(null);
  const ref = useCallback((el: T | null) => {
    observer.current?.disconnect();
    node.current = el;
    if (!el) return;
    setWidth(el.clientWidth);
    observer.current = new ResizeObserver(([entry]) => entry && setWidth(entry.contentRect.width));
    observer.current.observe(el);
  }, []);
  useEffect(() => () => observer.current?.disconnect(), []);
  return [ref, width, node] as const;
}

/**
 * Responsive SVG area chart (indigo stroke, soft gradient fill, optional
 * dashed second series), Persian digits on the axes, a tooltip card on hover
 * and arrow-key navigation when focused.
 */
export function AreaChart({
  data,
  formatValue = (n) => formatNumber(n),
  formatAxis = formatCompactNumber,
  formatLabel = (k) => k,
  valueLabel = 'مقدار',
  secondaryLabel,
  height = 260,
  loading = false,
  rtl = true,
  className,
  ...rest
}: AreaChartProps) {
  const [ref, width, node] = useWidth<HTMLDivElement>();
  const gid = useId().replace(/:/g, '');
  const [active, setActive] = useState<number | null>(null);

  const pad = { top: 16, bottom: 30, axis: 48, side: 8 };
  const innerW = Math.max(0, width - pad.axis - pad.side);
  const innerH = height - pad.top - pad.bottom;
  const step = useMemo(() => niceStep(Math.max(0, ...data.map((d) => Math.max(d.value, d.secondary ?? 0)))), [data]);
  const max = step * Y_STEPS;

  // RTL: the y axis sits on the right; x runs right → left.
  const plotStart = rtl ? pad.side : pad.axis;
  const xOf = (i: number) => {
    const f = data.length <= 1 ? 0.5 : i / (data.length - 1);
    return rtl ? plotStart + innerW * (1 - f) : plotStart + innerW * f;
  };
  const yOf = (v: number) => pad.top + innerH * (1 - v / max);

  const main = data.map((d, i) => [xOf(i), yOf(d.value)] as [number, number]);
  const second = data.some((d) => d.secondary !== undefined) ? data.map((d, i) => [xOf(i), yOf(d.secondary ?? 0)] as [number, number]) : null;
  const mainOrdered = rtl ? [...main].reverse() : main;
  const linePath = monotonePath(mainOrdered);
  const areaPath = main.length
    ? `${linePath} L${mainOrdered[mainOrdered.length - 1]![0]},${pad.top + innerH} L${mainOrdered[0]![0]},${pad.top + innerH} Z`
    : '';
  const secondPath = second ? monotonePath(rtl ? [...second].reverse() : second) : '';

  const ticks = Array.from({ length: Y_STEPS + 1 }, (_, i) => i * step);
  const labelEvery = Math.max(1, Math.ceil(data.length / Math.max(2, Math.floor(innerW / 72))));

  const pick = (clientX: number) => {
    const el = node.current;
    if (!el || data.length === 0) return;
    const x = clientX - el.getBoundingClientRect().left;
    let best = 0;
    let dist = Infinity;
    for (let i = 0; i < data.length; i++) {
      const d = Math.abs(xOf(i) - x);
      if (d < dist) {
        dist = d;
        best = i;
      }
    }
    setActive(best);
  };

  const a = active !== null ? data[active] : undefined;
  const ax = active !== null ? xOf(active) : 0;
  const total = data.reduce((s, d) => s + d.value, 0);

  if (loading) {
    return (
      <div className={cn('flex flex-col gap-3', className)} style={{ height }}>
        <Skeleton className="w-full flex-1 rounded-xl" />
        <div className="flex justify-between">
          {Array.from({ length: 6 }, (_, i) => (
            <Skeleton key={i} className="h-3 w-10" />
          ))}
        </div>
      </div>
    );
  }

  return (
    <div ref={ref} className={cn('relative w-full select-none', className)} style={{ height }}>
      {width > 0 && (
        <svg
          width={width}
          height={height}
          role="img"
          aria-label={`${rest['aria-label']}؛ مجموع ${formatValue(total)}`}
          tabIndex={0}
          className="overflow-visible rounded-lg outline-none focus-visible:ring-3 focus-visible:ring-ring/30"
          onPointerMove={(e) => pick(e.clientX)}
          onPointerLeave={() => setActive(null)}
          onBlur={() => setActive(null)}
          onKeyDown={(e) => {
            if (!data.length) return;
            const forward = rtl ? 'ArrowLeft' : 'ArrowRight';
            const backward = rtl ? 'ArrowRight' : 'ArrowLeft';
            if (e.key === forward) setActive((i) => Math.min((i ?? -1) + 1, data.length - 1));
            else if (e.key === backward) setActive((i) => Math.max((i ?? data.length) - 1, 0));
            else if (e.key === 'Escape') setActive(null);
            else return;
            e.preventDefault();
          }}
        >
          <defs>
            <linearGradient id={`${gid}-fill`} x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor="var(--chart-1)" stopOpacity="0.24" />
              <stop offset="100%" stopColor="var(--chart-1)" stopOpacity="0" />
            </linearGradient>
          </defs>
          {ticks.map((t) => (
            <g key={t}>
              <line x1={plotStart} x2={plotStart + innerW} y1={yOf(t)} y2={yOf(t)} stroke="var(--border)" strokeDasharray={t === 0 ? undefined : '3 4'} />
              <text x={rtl ? width - 2 : pad.axis - 10} y={yOf(t)} dy="0.32em" textAnchor="start" direction="rtl" className="fill-muted-foreground text-[11px]">
                {formatAxis(t)}
              </text>
            </g>
          ))}
          {data.map((d, i) =>
            i % labelEvery === (data.length - 1) % labelEvery ? (
              <text key={d.key} x={xOf(i)} y={height - 8} textAnchor="middle" className="fill-muted-foreground text-[11px]">
                {formatLabel(d.key)}
              </text>
            ) : null,
          )}
          <path d={areaPath} fill={`url(#${gid}-fill)`} className="animate-in fade-in-0 duration-500" />
          {second && <path d={secondPath} fill="none" stroke="var(--chart-2)" strokeWidth={2} strokeDasharray="5 5" strokeLinecap="round" />}
          <path d={linePath} fill="none" stroke="var(--chart-1)" strokeWidth={2.5} strokeLinecap="round" strokeLinejoin="round" />
          {a && (
            <g>
              <line x1={ax} x2={ax} y1={pad.top} y2={pad.top + innerH} stroke="var(--chart-1)" strokeOpacity={0.35} strokeDasharray="3 3" />
              {second && a.secondary !== undefined && <circle cx={ax} cy={yOf(a.secondary)} r={4} fill="var(--card)" stroke="var(--chart-2)" strokeWidth={2} />}
              <circle cx={ax} cy={yOf(a.value)} r={5} fill="var(--card)" stroke="var(--chart-1)" strokeWidth={2.5} />
            </g>
          )}
        </svg>
      )}
      {a && (
        <div
          role="status"
          className="pointer-events-none absolute top-1 z-10 min-w-36 rounded-xl border bg-popover px-3 py-2.5 text-xs shadow-pop"
          style={ax > width / 2 ? { right: width - ax + 12 } : { left: ax + 12 }}
        >
          <p className="mb-1.5 font-bold">{formatLabel(a.key)}</p>
          <p className="flex items-center justify-between gap-4">
            <span className="flex items-center gap-1.5 text-muted-foreground">
              <span className="size-2 rounded-full bg-chart-1" />
              {valueLabel}
            </span>
            <span className="font-bold tabular-nums-fa">{formatValue(a.value)}</span>
          </p>
          {secondaryLabel && a.secondary !== undefined && (
            <p className="mt-1 flex items-center justify-between gap-4">
              <span className="flex items-center gap-1.5 text-muted-foreground">
                <span className="size-2 rounded-full bg-chart-2" />
                {secondaryLabel}
              </span>
              <span className="font-bold tabular-nums-fa">{formatValue(a.secondary)}</span>
            </p>
          )}
        </div>
      )}
    </div>
  );
}

/** Legend dots for a chart header: `<ChartLegend items={[{label:'ارسال', color:'var(--chart-1)'}]} />`. */
export function ChartLegend({ items, className }: { items: { label: ReactNode; color: string; dashed?: boolean }[]; className?: string }) {
  return (
    <ul className={cn('flex flex-wrap items-center gap-4 text-xs text-muted-foreground', className)}>
      {items.map((it, i) => (
        <li key={i} className="flex items-center gap-1.5">
          <span
            aria-hidden
            className={cn('h-0.5 w-4 rounded-full', it.dashed && 'bg-transparent! border-t-2 border-dashed')}
            style={it.dashed ? { borderColor: it.color } : { background: it.color }}
          />
          {it.label}
        </li>
      ))}
    </ul>
  );
}

// -------------------------------------------------------------- BarList

export interface BarListItem {
  key: string;
  label: ReactNode;
  /** Bar length relative to the largest value (or `max`). */
  value: number;
  /** Text at the end of the row (default: the value). */
  valueLabel?: ReactNode;
  /** A secondary ratio 0–1 shown as a percent chip (e.g. delivery rate). */
  rate?: number | null;
  tone?: Tone;
  icon?: ReactNode;
}

const BAR_FILL: Record<Tone, string> = {
  indigo: 'bg-tone-indigo',
  sky: 'bg-tone-sky',
  green: 'bg-tone-green',
  orange: 'bg-tone-orange',
  violet: 'bg-tone-violet',
  rose: 'bg-tone-rose',
  amber: 'bg-warning',
  slate: 'bg-tone-slate',
};

/** Horizontal bars with labels (e.g. delivery by operator). */
export function BarList({ items, max, loading = false, className }: { items: readonly BarListItem[]; max?: number; loading?: boolean; className?: string }) {
  const top = max ?? Math.max(1, ...items.map((i) => i.value));
  if (loading) {
    return (
      <div className={cn('flex flex-col gap-5', className)}>
        {Array.from({ length: 4 }, (_, i) => (
          <div key={i} className="flex flex-col gap-2">
            <Skeleton className="h-3.5 w-24" />
            <Skeleton className="h-2.5 w-full rounded-full" />
          </div>
        ))}
      </div>
    );
  }
  return (
    <ul className={cn('flex flex-col gap-5', className)}>
      {items.map((it) => {
        const tone = it.tone ?? 'indigo';
        return (
          <li key={it.key} className="flex flex-col gap-2">
            <div className="flex items-center justify-between gap-3 text-sm">
              <span className="flex min-w-0 items-center gap-2 font-medium">
                {it.icon && <span className={cn('grid size-6 shrink-0 place-items-center rounded-md [&_svg]:size-3.5', toneClasses[tone])}>{it.icon}</span>}
                <span className="truncate">{it.label}</span>
              </span>
              <span className="flex shrink-0 items-center gap-2">
                <span className="text-muted-foreground tabular-nums-fa">{it.valueLabel ?? formatNumber(it.value)}</span>
                {it.rate !== undefined && (
                  <span className="min-w-12 rounded-md bg-muted px-1.5 py-0.5 text-center text-xs font-bold tabular-nums-fa">
                    {it.rate === null ? '—' : formatPercent(it.rate, 0)}
                  </span>
                )}
              </span>
            </div>
            <div className="h-2.5 overflow-hidden rounded-full bg-muted" aria-hidden>
              <div
                className={cn('h-full rounded-full transition-[width] duration-700 ease-out', BAR_FILL[tone])}
                style={{ width: `${Math.max(it.value > 0 ? 2 : 0, (it.value / top) * 100)}%` }}
              />
            </div>
          </li>
        );
      })}
    </ul>
  );
}
