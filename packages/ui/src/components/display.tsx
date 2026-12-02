'use client';

import { cva, type VariantProps } from 'class-variance-authority';
import { Avatar as AvatarPrimitive, Separator as SeparatorPrimitive } from 'radix-ui';
import type { ComponentProps } from 'react';
import { cn } from '../lib/cn';
import { initials } from '../lib/format';

// ----------------------------------------------------------------- tones

/** The pastel palette shared by KPI tiles, badges, banners and icon circles. */
export type Tone = 'indigo' | 'sky' | 'green' | 'orange' | 'violet' | 'rose' | 'amber' | 'slate';

/** `bg-… text-…` of a tone's soft tile (light tint + saturated foreground, themed). */
export const toneClasses: Record<Tone, string> = {
  indigo: 'bg-tone-indigo-soft text-tone-indigo',
  sky: 'bg-tone-sky-soft text-tone-sky',
  green: 'bg-tone-green-soft text-tone-green',
  orange: 'bg-tone-orange-soft text-tone-orange',
  violet: 'bg-tone-violet-soft text-tone-violet',
  rose: 'bg-tone-rose-soft text-tone-rose',
  amber: 'bg-tone-amber-soft text-tone-amber',
  slate: 'bg-tone-slate-soft text-tone-slate',
};

/** Rounded-square icon tile: `<IconTile tone="sky"><Send /></IconTile>`. */
export function IconTile({ tone = 'indigo', size = 'default', className, ...props }: ComponentProps<'span'> & { tone?: Tone; size?: 'sm' | 'default' | 'lg' }) {
  return (
    <span
      aria-hidden
      className={cn(
        'grid shrink-0 place-items-center',
        size === 'sm' && 'size-8 rounded-lg [&_svg]:size-4',
        size === 'default' && 'size-11 rounded-xl [&_svg]:size-5',
        size === 'lg' && 'size-14 rounded-2xl [&_svg]:size-6',
        toneClasses[tone],
        className,
      )}
      {...props}
    />
  );
}

// ----------------------------------------------------------------- Badge

export const badgeVariants = cva(
  'inline-flex w-fit shrink-0 items-center gap-1 rounded-full px-2.5 py-0.5 text-xs font-medium whitespace-nowrap [&_svg]:size-3',
  {
    variants: {
      tone: {
        indigo: toneClasses.indigo,
        sky: toneClasses.sky,
        green: toneClasses.green,
        orange: toneClasses.orange,
        violet: toneClasses.violet,
        rose: toneClasses.rose,
        amber: toneClasses.amber,
        slate: toneClasses.slate,
        outline: 'border text-muted-foreground',
        solid: 'bg-primary text-primary-foreground',
      },
    },
    defaultVariants: { tone: 'slate' },
  },
);

/** Small rounded label (role «مالک», «آزمایشی» …). For a lifecycle state use StatusBadge. */
export function Badge({ className, tone, ...props }: ComponentProps<'span'> & VariantProps<typeof badgeVariants>) {
  return <span data-slot="badge" className={cn(badgeVariants({ tone }), className)} {...props} />;
}

// ---------------------------------------------------------------- Avatar

const AVATAR_TONES: Tone[] = ['indigo', 'sky', 'green', 'orange', 'violet', 'rose'];

function toneFor(name: string): Tone {
  let h = 0;
  for (const ch of name) h = (h * 31 + ch.charCodeAt(0)) >>> 0;
  return AVATAR_TONES[h % AVATAR_TONES.length]!;
}

/** Initials avatar with a stable pastel color per name (optional image). */
export function Avatar({ name, src, size = 'default', className }: { name: string; src?: string | null; size?: 'sm' | 'default' | 'lg'; className?: string }) {
  return (
    <AvatarPrimitive.Root
      className={cn(
        'relative flex shrink-0 overflow-hidden rounded-full ring-2 ring-card select-none',
        size === 'sm' && 'size-7 text-[0.6875rem]',
        size === 'default' && 'size-9 text-xs',
        size === 'lg' && 'size-12 text-sm',
        className,
      )}
    >
      {src && <AvatarPrimitive.Image src={src} alt="" className="aspect-square size-full object-cover" />}
      <AvatarPrimitive.Fallback delayMs={src ? 300 : 0} className={cn('grid size-full place-items-center font-bold', toneClasses[toneFor(name)])}>
        {initials(name)}
      </AvatarPrimitive.Fallback>
    </AvatarPrimitive.Root>
  );
}

// ------------------------------------------------------------- Separator

export function Separator({ className, orientation = 'horizontal', decorative = true, ...props }: ComponentProps<typeof SeparatorPrimitive.Root>) {
  return (
    <SeparatorPrimitive.Root
      data-slot="separator"
      decorative={decorative}
      orientation={orientation}
      className={cn(
        'shrink-0 bg-border data-[orientation=horizontal]:h-px data-[orientation=horizontal]:w-full data-[orientation=vertical]:h-full data-[orientation=vertical]:w-px',
        className,
      )}
      {...props}
    />
  );
}

/** Keyboard key hint: <Kbd>Esc</Kbd>. */
export function Kbd({ className, ...props }: ComponentProps<'kbd'>) {
  return (
    <kbd
      className={cn(
        'inline-flex h-5 min-w-5 items-center justify-center rounded-md border bg-muted px-1 font-sans text-[0.6875rem] text-muted-foreground',
        className,
      )}
      {...props}
    />
  );
}
