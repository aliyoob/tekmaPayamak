'use client';

import { cn } from '@tekma/ui';
import type { KeyboardEvent, ReactNode } from 'react';

export interface Chip<T extends string> {
  value: T;
  label: ReactNode;
}

/**
 * A single-choice row of pill filters (status filters), scrolling sideways
 * on small screens. Radio semantics; arrow keys move the choice.
 */
export function ChipGroup<T extends string>({
  value,
  onValueChange,
  options,
  className,
  ...rest
}: {
  value: T;
  onValueChange: (v: T) => void;
  options: readonly Chip<T>[];
  'aria-label': string;
  className?: string;
}) {
  const onKey = (e: KeyboardEvent<HTMLButtonElement>, i: number) => {
    const dir = e.key === 'ArrowLeft' ? 1 : e.key === 'ArrowRight' ? -1 : 0; // RTL: ← is the next chip
    if (!dir) return;
    e.preventDefault();
    const n = options[(i + dir + options.length) % options.length]!;
    onValueChange(n.value);
    const el = e.currentTarget.parentElement?.children[(i + dir + options.length) % options.length] as HTMLElement | undefined;
    el?.focus();
  };
  return (
    <div
      role="radiogroup"
      aria-label={rest['aria-label']}
      className={cn('no-scrollbar -mx-1 flex items-center gap-1.5 overflow-x-auto px-1 py-0.5', className)}
    >
      {options.map((o, i) => {
        const on = o.value === value;
        return (
          <button
            key={o.value}
            type="button"
            role="radio"
            aria-checked={on}
            tabIndex={on ? 0 : -1}
            onClick={() => onValueChange(o.value)}
            onKeyDown={(e) => onKey(e, i)}
            className={cn(
              'inline-flex h-8 shrink-0 items-center gap-1.5 rounded-full border px-3.5 text-[0.8125rem] font-medium whitespace-nowrap transition-colors outline-none focus-visible:ring-3 focus-visible:ring-ring/40',
              on ? 'border-primary bg-primary text-primary-foreground shadow-primary' : 'bg-card text-muted-foreground hover:bg-muted hover:text-foreground',
            )}
          >
            {o.label}
          </button>
        );
      })}
    </div>
  );
}
