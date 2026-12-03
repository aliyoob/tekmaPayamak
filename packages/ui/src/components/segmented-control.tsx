'use client';

import { ToggleGroup } from 'radix-ui';
import type { ReactNode } from 'react';
import { cn } from '../lib/cn';

export interface SegmentOption<T extends string> {
  value: T;
  label: ReactNode;
  icon?: ReactNode;
  /** Accessible name when the label is an icon only. */
  ariaLabel?: string;
  disabled?: boolean;
}

export interface SegmentedControlProps<T extends string> {
  value: T;
  onValueChange: (value: T) => void;
  options: readonly SegmentOption<T>[];
  /** Names the group for screen readers, e.g. «نوع نمودار». */
  'aria-label': string;
  size?: 'sm' | 'default';
  /** Stretch segments to the full width (mobile wizards). */
  fullWidth?: boolean;
  className?: string;
}

/**
 * 2–4 mutually exclusive view modes (e.g. «تعداد / مبلغ»); the active
 * segment is solid indigo. Arrow keys move between segments.
 */
export function SegmentedControl<T extends string>({
  value,
  onValueChange,
  options,
  size = 'default',
  fullWidth = false,
  className,
  ...rest
}: SegmentedControlProps<T>) {
  return (
    <ToggleGroup.Root
      type="single"
      value={value}
      onValueChange={(v) => v && onValueChange(v as T)}
      aria-label={rest['aria-label']}
      className={cn('inline-flex items-center gap-0.5 rounded-xl border bg-card p-1 shadow-card', fullWidth && 'flex w-full', className)}
    >
      {options.map((o) => (
        <ToggleGroup.Item
          key={o.value}
          value={o.value}
          disabled={o.disabled}
          aria-label={o.ariaLabel}
          className={cn(
            'inline-flex items-center justify-center gap-1.5 rounded-lg font-medium whitespace-nowrap text-muted-foreground transition-[background-color,color,box-shadow] outline-none',
            'hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/40 disabled:opacity-50',
            'data-[state=on]:bg-primary data-[state=on]:text-primary-foreground data-[state=on]:shadow-primary [&_svg]:size-4',
            size === 'sm' ? 'h-7 px-2.5 text-xs' : 'h-8 px-3.5 text-[0.8125rem]',
            fullWidth && 'flex-1',
          )}
        >
          {o.icon}
          {o.label}
        </ToggleGroup.Item>
      ))}
    </ToggleGroup.Root>
  );
}
