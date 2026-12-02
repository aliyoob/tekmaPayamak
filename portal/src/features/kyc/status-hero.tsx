'use client';

import { cn, toPersianDigits, type Tone } from '@tekma/ui';
import type { ReactNode } from 'react';

const HERO: Record<Tone, { halo: string; ring: string; core: string }> = {
  green: { halo: 'bg-tone-green-soft', ring: 'border-tone-green/25', core: 'bg-tone-green' },
  indigo: { halo: 'bg-tone-indigo-soft', ring: 'border-tone-indigo/25', core: 'bg-primary' },
  sky: { halo: 'bg-tone-sky-soft', ring: 'border-tone-sky/25', core: 'bg-tone-sky' },
  amber: { halo: 'bg-tone-amber-soft', ring: 'border-tone-orange/25', core: 'bg-tone-orange' },
  orange: { halo: 'bg-tone-orange-soft', ring: 'border-tone-orange/25', core: 'bg-tone-orange' },
  rose: { halo: 'bg-tone-rose-soft', ring: 'border-tone-rose/25', core: 'bg-tone-rose' },
  violet: { halo: 'bg-tone-violet-soft', ring: 'border-tone-violet/25', core: 'bg-tone-violet' },
  slate: { halo: 'bg-tone-slate-soft', ring: 'border-tone-slate/25', core: 'bg-tone-slate' },
};

/**
 * The big state illustration of result screens (KYC results, payment
 * return): a soft halo, a dashed orbit with two dots and a solid core with
 * the icon. Calm: one scale-in, no confetti.
 */
export function HeroIllustration({ tone, icon, pulse = false, className }: { tone: Tone; icon: ReactNode; pulse?: boolean; className?: string }) {
  const t = HERO[tone];
  return (
    <div aria-hidden className={cn('relative grid size-36 place-items-center', className)}>
      <span className={cn('absolute inset-0 rounded-full opacity-70', t.halo, pulse && 'motion-safe:animate-pulse')} />
      <span className={cn('absolute inset-3 rounded-full border-2 border-dashed', t.ring, pulse && 'motion-safe:animate-[spin_12s_linear_infinite]')}>
        <span className={cn('absolute -top-1 start-1/2 size-2 rounded-full', t.core)} />
        <span className={cn('absolute -bottom-0.5 start-6 size-1.5 rounded-full opacity-60', t.core)} />
      </span>
      <span className={cn('absolute inset-7 rounded-full', t.halo)} />
      <span
        className={cn(
          'relative grid size-16 place-items-center rounded-full text-white shadow-pop motion-safe:animate-in motion-safe:zoom-in-50 motion-safe:duration-500 dark:text-background [&_svg]:size-8',
          t.core,
        )}
      >
        {icon}
      </span>
    </div>
  );
}

export interface StatusHeroProps {
  tone: Tone;
  icon: ReactNode;
  title: ReactNode;
  description?: ReactNode;
  /** Extra content between the text and the actions (a summary, a list). */
  children?: ReactNode;
  actions?: ReactNode;
  pulse?: boolean;
  className?: string;
}

/** A centered result screen: illustration, one title, one line, optional details, actions. */
export function StatusHero({ tone, icon, title, description, children, actions, pulse, className }: StatusHeroProps) {
  return (
    <div className={cn('flex animate-fade-up flex-col items-center gap-4 py-4 text-center sm:py-8', className)}>
      <HeroIllustration tone={tone} icon={icon} pulse={pulse} />
      <div className="flex max-w-md flex-col gap-2">
        <h2 className="text-xl leading-8 font-black tracking-tight">{title}</h2>
        {description && <p className="text-sm leading-7 text-muted-foreground">{description}</p>}
      </div>
      {children && <div className="w-full max-w-md">{children}</div>}
      {actions && <div className="mt-2 flex w-full max-w-md flex-col-reverse gap-2 sm:w-auto sm:flex-row sm:justify-center">{actions}</div>}
    </div>
  );
}

/** A circular progress (0–1) with a label in the middle. */
export function ProgressRing({
  value,
  size = 112,
  stroke = 10,
  children,
  className,
}: {
  value: number;
  size?: number;
  stroke?: number;
  children?: ReactNode;
  className?: string;
}) {
  const r = (size - stroke) / 2;
  const c = 2 * Math.PI * r;
  const v = Math.max(0, Math.min(1, value));
  return (
    <div
      className={cn('relative grid shrink-0 place-items-center', className)}
      style={{ width: size, height: size }}
      role="progressbar"
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={Math.round(v * 100)}
      aria-valuetext={`${toPersianDigits(Math.round(v * 100))}٪`}
    >
      <svg width={size} height={size} viewBox={`0 0 ${size} ${size}`} className="-rotate-90" aria-hidden>
        <defs>
          <linearGradient id="kyc-ring" x1="0" y1="0" x2="1" y2="1">
            <stop offset="0%" stopColor="var(--tone-violet)" />
            <stop offset="100%" stopColor="var(--primary)" />
          </linearGradient>
        </defs>
        <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke="var(--muted)" strokeWidth={stroke} />
        <circle
          cx={size / 2}
          cy={size / 2}
          r={r}
          fill="none"
          stroke="url(#kyc-ring)"
          strokeWidth={stroke}
          strokeLinecap="round"
          strokeDasharray={c}
          strokeDashoffset={c * (1 - v)}
          className="transition-[stroke-dashoffset] duration-700 ease-out motion-reduce:transition-none"
        />
      </svg>
      <div className="absolute inset-0 grid place-items-center text-center">{children}</div>
    </div>
  );
}
