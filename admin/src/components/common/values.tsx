'use client';

import { CheckIcon, CopyIcon } from 'lucide-react';
import { useState, type ReactNode } from 'react';
import { toast } from 'sonner';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { kycLevelHint, kycLevelLabel, type Tone } from '@/lib/labels';
import { formatDate, formatDateTime, formatLongDate, formatMobile, formatRelative, formatToman, toPersianDigits } from '@/lib/format';
import { cn } from '@/lib/utils';

const toneClass: Record<Tone, string> = {
  neutral: 'bg-muted text-muted-foreground',
  success: 'bg-success/12 text-success dark:bg-success/20',
  warning: 'bg-warning/15 text-[color-mix(in_oklch,var(--warning),black_35%)] dark:text-warning dark:bg-warning/20',
  danger: 'bg-destructive/10 text-destructive dark:bg-destructive/20',
  info: 'bg-info/12 text-info dark:bg-info/20',
};

export function StatusBadge({ tone, children, className }: { tone: Tone; children: ReactNode; className?: string }) {
  return (
    <Badge variant="secondary" className={cn('gap-1.5 font-medium', toneClass[tone], className)}>
      <span aria-hidden className="size-1.5 rounded-full bg-current opacity-70" />
      {children}
    </Badge>
  );
}

/** «سطح ۱» / «سطح ۲» next to a KYC status; nothing for level 0 or an unknown level. */
export function KycLevelBadge({ level, className }: { level: number | null | undefined; className?: string }) {
  if (level === null || level === undefined || level < 1) return null;
  return (
    <Badge
      variant="outline"
      className={cn('h-5 px-1.5 text-[11px] font-normal', level >= 2 ? 'border-success/40 text-success' : 'text-muted-foreground', className)}
      title={kycLevelHint[level]}
    >
      {kycLevelLabel(level)}
    </Badge>
  );
}

/** Rial from the API, rendered as toman. */
export function Money({ rial, signed, className }: { rial: number | null | undefined; signed?: boolean; className?: string }) {
  const negative = (rial ?? 0) < 0;
  return (
    <span
      className={cn('tabular-nums whitespace-nowrap', signed && negative && 'text-destructive', signed && (rial ?? 0) > 0 && 'text-success', className)}
      title={rial === null || rial === undefined ? undefined : `${toPersianDigits(rial.toLocaleString('en-US'))} ریال`}
    >
      {formatToman(rial, { signed })}
    </span>
  );
}

export function DateTime({
  value,
  dateOnly,
  relative,
  className,
}: {
  value: string | null | undefined;
  dateOnly?: boolean;
  relative?: boolean;
  className?: string;
}) {
  if (!value) return <span className="text-muted-foreground">—</span>;
  const text = relative ? formatRelative(value) : dateOnly ? formatDate(value) : formatDateTime(value);
  return (
    <time
      dateTime={value}
      title={`${formatLongDate(value)}، ${formatDateTime(value).split('، ')[1] ?? ''}`}
      className={cn('tabular-nums whitespace-nowrap', className)}
    >
      {text}
    </time>
  );
}

export function Phone({ value, className }: { value: string | null | undefined; className?: string }) {
  if (!value) return <span className="text-muted-foreground">—</span>;
  return (
    <span dir="ltr" className={cn('tabular-nums whitespace-nowrap', className)}>
      {formatMobile(value)}
    </span>
  );
}

/** Latin, left-to-right technical value (ids, prefixes, URLs, line numbers). */
export function Mono({ children, className, ...props }: React.ComponentProps<'span'>) {
  return (
    <span dir="ltr" className={cn('font-mono text-[0.85em] [overflow-wrap:anywhere]', className)} {...props}>
      {children}
    </span>
  );
}

export function CopyButton({ value, label = 'کپی', className }: { value: string; label?: string; className?: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          className={className}
          aria-label={label}
          onClick={async () => {
            try {
              await navigator.clipboard.writeText(value);
              setCopied(true);
              toast.success('کپی شد.');
              setTimeout(() => setCopied(false), 1500);
            } catch {
              toast.error('کپی ممکن نشد؛ مقدار را دستی انتخاب کنید.');
            }
          }}
        >
          {copied ? <CheckIcon /> : <CopyIcon />}
        </Button>
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  );
}

export function Muted({ children, className }: { children: ReactNode; className?: string }) {
  return <span className={cn('text-muted-foreground', className)}>{children}</span>;
}

export function Num({ value, className }: { value: number | null | undefined; className?: string }) {
  if (value === null || value === undefined) return <span className="text-muted-foreground">—</span>;
  return <span className={cn('tabular-nums', className)}>{new Intl.NumberFormat('fa-IR').format(value)}</span>;
}

/** A definition list row for detail views. */
export function DetailItem({ label, children, className }: { label: ReactNode; children: ReactNode; className?: string }) {
  return (
    <div className={cn('flex flex-col gap-1', className)}>
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="text-sm">{children ?? <span className="text-muted-foreground">—</span>}</dd>
    </div>
  );
}

export function DetailGrid({ children, className }: { children: ReactNode; className?: string }) {
  return <dl className={cn('grid grid-cols-1 gap-x-6 gap-y-4 sm:grid-cols-2 lg:grid-cols-3', className)}>{children}</dl>;
}
