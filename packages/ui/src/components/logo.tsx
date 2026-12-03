'use client';

import { useId } from 'react';
import { cn } from '../lib/cn';

/**
 * Tekma's mark: two overlapping speech bubbles on an indigo → violet rounded
 * square (original artwork). Decorative unless `title` is given.
 */
export function LogoMark({ className, title }: { className?: string; title?: string }) {
  const id = useId().replace(/:/g, '');
  return (
    <svg viewBox="0 0 32 32" className={cn('size-8 shrink-0', className)} role={title ? 'img' : undefined} aria-hidden={title ? undefined : true}>
      {title && <title>{title}</title>}
      <defs>
        <linearGradient id={`${id}-bg`} x1="2" y1="1" x2="30" y2="31" gradientUnits="userSpaceOnUse">
          <stop offset="0" stopColor="#5B5BF7" />
          <stop offset="1" stopColor="#9050F5" />
        </linearGradient>
        <linearGradient id={`${id}-dot`} x1="9" y1="17" x2="19" y2="19" gradientUnits="userSpaceOnUse">
          <stop offset="0" stopColor="#5B5BF7" />
          <stop offset="1" stopColor="#8152F6" />
        </linearGradient>
      </defs>
      <rect width="32" height="32" rx="9" fill={`url(#${id}-bg)`} />
      <path
        d="M16.2 6.5h6.1a4.2 4.2 0 0 1 4.2 4.2v2.1a4.2 4.2 0 0 1-4.2 4.2h-.3l1.95 3.1a.4.4 0 0 1-.55.55L19 17h-2.8a4.2 4.2 0 0 1-4.2-4.2v-2.1a4.2 4.2 0 0 1 4.2-4.2Z"
        fill="#fff"
        fillOpacity=".42"
      />
      <path
        d="M10.6 11.6h7.3a4.6 4.6 0 0 1 4.6 4.6v2.3a4.6 4.6 0 0 1-4.6 4.6h-4.4l-4 3.05a.45.45 0 0 1-.72-.42l.55-2.86A4.6 4.6 0 0 1 6 18.5v-2.3a4.6 4.6 0 0 1 4.6-4.6Z"
        fill="#fff"
      />
      <circle cx="10.6" cy="17.35" r="1.25" fill={`url(#${id}-dot)`} />
      <circle cx="14.25" cy="17.35" r="1.25" fill={`url(#${id}-dot)`} />
      <circle cx="17.9" cy="17.35" r="1.25" fill={`url(#${id}-dot)`} />
    </svg>
  );
}

/** Mark + wordmark «تکما پیامک». `compact` hides the wordmark (collapsed sidebar). */
export function Logo({ className, compact = false, size = 'default' }: { className?: string; compact?: boolean; size?: 'default' | 'lg' }) {
  return (
    <span className={cn('inline-flex items-center gap-2.5', className)}>
      <LogoMark className={size === 'lg' ? 'size-11' : 'size-8'} title={compact ? 'تکما پیامک' : undefined} />
      {!compact && (
        <span className={cn('leading-none font-black tracking-tight whitespace-nowrap text-foreground', size === 'lg' ? 'text-2xl' : 'text-lg')}>
          تکما <span className="font-medium text-primary">پیامک</span>
        </span>
      )}
    </span>
  );
}
