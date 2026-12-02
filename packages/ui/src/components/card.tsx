import type { ComponentProps } from 'react';
import { cn } from '../lib/cn';

/**
 * White surface with a large radius, hairline border and very soft shadow.
 * Padding lives in CardHeader/CardContent/CardFooter (24px desktop, 16px mobile),
 * or pass `className="p-…"` for a single-block card.
 */
export function Card({ className, ...props }: ComponentProps<'div'>) {
  return <div data-slot="card" className={cn('rounded-card border bg-card text-card-foreground shadow-card', className)} {...props} />;
}

/** Title row: CardTitle (+ CardDescription) at the start, CardAction at the end. */
export function CardHeader({ className, ...props }: ComponentProps<'div'>) {
  return <div data-slot="card-header" className={cn('flex flex-wrap items-center gap-x-4 gap-y-3 p-4 pb-0 sm:p-6 sm:pb-0', className)} {...props} />;
}

export function CardTitle({ className, ...props }: ComponentProps<'h2'>) {
  return <h2 data-slot="card-title" className={cn('text-[0.9375rem] leading-7 font-bold', className)} {...props} />;
}

export function CardDescription({ className, ...props }: ComponentProps<'p'>) {
  return <p data-slot="card-description" className={cn('text-[0.8125rem] text-muted-foreground', className)} {...props} />;
}

/** Controls at the end of the header (SegmentedControl, Select, link). */
export function CardAction({ className, ...props }: ComponentProps<'div'>) {
  return <div data-slot="card-action" className={cn('ms-auto flex flex-wrap items-center gap-2', className)} {...props} />;
}

export function CardContent({ className, ...props }: ComponentProps<'div'>) {
  return <div data-slot="card-content" className={cn('p-4 sm:p-6', className)} {...props} />;
}

export function CardFooter({ className, ...props }: ComponentProps<'div'>) {
  return <div data-slot="card-footer" className={cn('flex items-center gap-3 border-t px-4 py-3 sm:px-6', className)} {...props} />;
}
