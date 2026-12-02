'use client';

import type { ReactNode } from 'react';
import { cn } from '../lib/cn';
import { IconTile, type Tone } from './display';

export interface EmptyStateProps {
  /** One lucide icon; shown in a soft tile with decorative rings. */
  icon: ReactNode;
  /** One line. */
  title: ReactNode;
  /** Optional second short line. */
  description?: ReactNode;
  /** One action (a Button). */
  action?: ReactNode;
  tone?: Tone;
  /** `compact` for empty tables and cards; default for whole pages. */
  size?: 'compact' | 'default';
  className?: string;
}

/** «Nothing here yet»: icon, one line, one action. */
export function EmptyState({ icon, title, description, action, tone = 'indigo', size = 'default', className }: EmptyStateProps) {
  return (
    <div
      className={cn('flex flex-col items-center justify-center text-center', size === 'default' ? 'gap-4 px-6 py-14 sm:py-20' : 'gap-3 px-4 py-10', className)}
    >
      <div className="relative grid place-items-center" aria-hidden>
        <span className="absolute size-24 rounded-full bg-[radial-gradient(closest-side,var(--tone-indigo-soft),transparent)] opacity-90" />
        <span className="absolute size-[4.5rem] rounded-3xl border border-dashed border-[color-mix(in_oklch,var(--border),var(--muted-foreground)_25%)]" />
        <IconTile tone={tone} size="lg" className="relative shadow-card">
          {icon}
        </IconTile>
      </div>
      <div className={cn('flex max-w-sm flex-col gap-1.5', size === 'default' && 'mt-2')}>
        <p className="text-[0.9375rem] font-bold">{title}</p>
        {description && <p className="text-sm leading-6 text-muted-foreground">{description}</p>}
      </div>
      {action && <div className="mt-1 flex flex-wrap items-center justify-center gap-2">{action}</div>}
    </div>
  );
}
