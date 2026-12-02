import type { ComponentProps, ReactNode } from 'react';
import { cn } from '../lib/cn';

/**
 * Loading placeholder shaped like the content (pages never show a spinner).
 * Compose: `<Skeleton className="h-4 w-24" />`.
 */
export function Skeleton({ className, ...props }: ComponentProps<'div'>) {
  return (
    <div
      data-slot="skeleton"
      aria-hidden
      className={cn('animate-pulse rounded-lg bg-[color-mix(in_oklch,var(--muted),var(--foreground)_5%)]', className)}
      {...props}
    />
  );
}

/** A few text lines of decreasing width. */
export function SkeletonText({ lines = 3, className }: { lines?: number; className?: string }) {
  return (
    <div className={cn('flex flex-col gap-2.5', className)} aria-hidden>
      {Array.from({ length: lines }, (_, i) => (
        <Skeleton key={i} className="h-3.5" style={{ width: `${100 - ((i * 17) % 45)}%` }} />
      ))}
    </div>
  );
}

/** A card-shaped block (charts, lists). */
export function SkeletonCard({ className, height = 'h-64' }: { className?: string; height?: string }) {
  return (
    <div className={cn('rounded-card border bg-card p-6 shadow-card', className)} aria-hidden>
      <Skeleton className="mb-6 h-5 w-40" />
      <Skeleton className={cn('w-full rounded-xl', height)} />
    </div>
  );
}

/** Screen-reader announcement for a loading region (pair with skeletons). */
export function LoadingRegion({ label = 'در حال بارگذاری…', children, loading }: { label?: string; children: ReactNode; loading: boolean }) {
  return (
    <div aria-busy={loading} aria-live="polite">
      {loading && <span className="sr-only">{label}</span>}
      {children}
    </div>
  );
}
