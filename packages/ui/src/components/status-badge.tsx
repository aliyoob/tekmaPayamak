import type { ReactNode } from 'react';
import { cn } from '../lib/cn';

export type StatusTone = 'success' | 'warning' | 'danger' | 'info' | 'neutral' | 'primary' | 'pending';

const TONE: Record<StatusTone, { box: string; dot: string }> = {
  success: { box: 'bg-tone-green-soft text-tone-green', dot: 'bg-tone-green' },
  warning: { box: 'bg-tone-amber-soft text-tone-amber', dot: 'bg-tone-orange' },
  danger: { box: 'bg-tone-rose-soft text-tone-rose', dot: 'bg-tone-rose' },
  info: { box: 'bg-tone-sky-soft text-tone-sky', dot: 'bg-tone-sky' },
  primary: { box: 'bg-tone-indigo-soft text-tone-indigo', dot: 'bg-tone-indigo' },
  pending: { box: 'bg-tone-violet-soft text-tone-violet', dot: 'bg-tone-violet animate-pulse' },
  neutral: { box: 'bg-tone-slate-soft text-tone-slate', dot: 'bg-tone-slate' },
};

/**
 * A lifecycle state with a colored dot: `<StatusBadge tone="success">تحویل شد</StatusBadge>`.
 * Map API enums to (label, tone) once per domain in the app (e.g. features/messages/labels.ts).
 */
export function StatusBadge({
  tone = 'neutral',
  children,
  className,
  dot = true,
}: {
  tone?: StatusTone;
  children: ReactNode;
  className?: string;
  dot?: boolean;
}) {
  const t = TONE[tone];
  return (
    <span
      className={cn('inline-flex w-fit items-center gap-1.5 rounded-full px-2.5 py-1 text-xs leading-none font-medium whitespace-nowrap', t.box, className)}
    >
      {dot && <span aria-hidden className={cn('size-1.5 shrink-0 rounded-full', t.dot)} />}
      {children}
    </span>
  );
}
