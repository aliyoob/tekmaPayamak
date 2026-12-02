'use client';

import type { ReactNode } from 'react';
import { cn } from '../lib/cn';
import {
  formatDate,
  formatDateTime,
  formatLongDate,
  formatMobile,
  formatNumber,
  formatRelative,
  formatTime,
  formatToman,
  maskMobile,
  type TomanOptions,
} from '../lib/format';
import { Hint } from './popover';

/**
 * Money from the API (rial) as toman with Persian digits: `<Money rial={125000} />`
 * → «۱۲٬۵۰۰ تومان». The unit is rendered smaller and muted.
 */
export function Money({
  rial,
  unit = true,
  signed,
  compact,
  className,
  tone,
}: { rial: number | null | undefined; className?: string; tone?: 'auto' } & TomanOptions) {
  const text = formatToman(rial, { unit: false, signed, compact });
  const negative = typeof rial === 'number' && rial < 0;
  const positive = typeof rial === 'number' && rial > 0;
  return (
    <span
      className={cn(
        'whitespace-nowrap tabular-nums-fa',
        tone === 'auto' && negative && 'text-tone-rose',
        tone === 'auto' && positive && signed && 'text-tone-green',
        className,
      )}
    >
      {text}
      {unit && rial !== null && rial !== undefined && <span className="ms-1 text-[0.8em] font-normal text-muted-foreground">تومان</span>}
    </span>
  );
}

/** A count with Persian digits and separators: `<Num value={12500} />` → «۱۲٬۵۰۰». */
export function Num({ value, className, fractionDigits }: { value: number | null | undefined; className?: string; fractionDigits?: number }) {
  return (
    <span className={cn('tabular-nums-fa', className)}>
      {formatNumber(value, fractionDigits === undefined ? {} : { maximumFractionDigits: fractionDigits })}
    </span>
  );
}

export type DateFormat = 'date' | 'datetime' | 'time' | 'long' | 'relative';

const FORMATTERS: Record<DateFormat, (v: string | Date) => string> = {
  date: formatDate,
  datetime: formatDateTime,
  time: formatTime,
  long: formatLongDate,
  relative: (v) => formatRelative(v),
};

/**
 * A timestamp as Jalali in Tehran, in a <time> element with the full date and
 * time on hover. `format`: date «۱۴۰۵/۰۹/۱۱», datetime, time, long, relative «۵ دقیقه پیش».
 */
export function JalaliDate({
  value,
  format = 'datetime',
  className,
  tooltip = true,
}: {
  value: string | Date | null | undefined;
  format?: DateFormat;
  className?: string;
  tooltip?: boolean;
}) {
  if (!value) return <span className={className}>—</span>;
  const iso = value instanceof Date ? value.toISOString() : value;
  const el = (
    <time dateTime={iso} className={cn('whitespace-nowrap tabular-nums-fa', className)}>
      {FORMATTERS[format](value)}
    </time>
  );
  if (!tooltip || format === 'datetime') return el;
  return <Hint label={formatLongDate(value) + '، ' + formatTime(value)}>{el}</Hint>;
}

/** A mobile number, readable and LTR: «۰۹۱۲ ۳۴۵ ۶۷۸۹»; `masked` → «۰۹۱۲•••۶۷۸۹». */
export function MobileText({ value, masked = false, className }: { value: string | null | undefined; masked?: boolean; className?: string }) {
  return (
    <span dir="ltr" className={cn('inline-block whitespace-nowrap tabular-nums-fa', className)}>
      {masked ? maskMobile(value) : formatMobile(value)}
    </span>
  );
}

/** Monospace LTR island for ids, keys, URLs and codes. */
export function Code({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <code dir="ltr" className={cn('inline-block rounded-md bg-muted px-1.5 py-0.5 font-mono text-[0.8125em] break-all', className)}>
      {children}
    </code>
  );
}
