'use client';

import type { ComponentProps, ReactNode } from 'react';
import { cn } from '../lib/cn';
import { useFieldControl } from './field';

export const inputClasses = [
  'h-11 w-full min-w-0 rounded-xl border border-input bg-card px-3.5 text-sm text-foreground shadow-card transition-[border-color,box-shadow] outline-none',
  'placeholder:text-muted-foreground/70 hover:border-[color-mix(in_oklch,var(--input),var(--foreground)_12%)]',
  'focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/25',
  'disabled:cursor-not-allowed disabled:bg-muted disabled:opacity-70',
  'aria-invalid:border-destructive aria-invalid:ring-destructive/20',
  'file:me-3 file:border-0 file:bg-transparent file:text-sm file:font-medium',
].join(' ');

export type InputProps = ComponentProps<'input'> & {
  /** Icon or text inside the start edge (right in RTL). */
  start?: ReactNode;
  /** Icon, unit or button inside the end edge (left in RTL). */
  end?: ReactNode;
  /** Class of the wrapper when `start`/`end` is used. */
  wrapperClassName?: string;
};

/**
 * Text input (44px tall, rounded-xl). Numbers, mobiles, codes and URLs:
 * pass `dir="ltr"` (and `inputMode`) so they read correctly; add
 * `className="text-end"` to keep them right-aligned under the label.
 */
export function Input({ className, start, end, wrapperClassName, type = 'text', ...props }: InputProps) {
  const a11y = useFieldControl(props);
  // Adornments sit in the page's (RTL) direction; an LTR input's logical
  // padding is mirrored, so swap it to keep room on the adornment's side.
  const flip = props.dir === 'ltr';
  const input = (
    <input
      type={type}
      data-slot="input"
      {...props}
      {...a11y}
      className={cn(inputClasses, start ? (flip ? 'pe-10' : 'ps-10') : undefined, end ? (flip ? 'ps-11' : 'pe-11') : undefined, className)}
    />
  );
  if (!start && !end) return input;
  return (
    <div className={cn('relative', wrapperClassName)}>
      {start && <span className="pointer-events-none absolute inset-y-0 start-3.5 flex items-center text-muted-foreground [&_svg]:size-4">{start}</span>}
      {input}
      {end && <span className="absolute inset-y-0 end-1.5 flex items-center text-muted-foreground [&_svg]:size-4">{end}</span>}
    </div>
  );
}

export function Textarea({ className, ...props }: ComponentProps<'textarea'>) {
  const a11y = useFieldControl(props);
  return (
    <textarea
      data-slot="textarea"
      {...props}
      {...a11y}
      className={cn(inputClasses, 'field-sizing-content h-auto min-h-24 resize-y py-3 leading-7', className)}
    />
  );
}
