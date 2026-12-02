import { cva, type VariantProps } from 'class-variance-authority';
import { Slot } from 'radix-ui';
import type { ComponentProps } from 'react';
import { cn } from '../lib/cn';
import { Spinner } from './spinner';

export const buttonVariants = cva(
  [
    'group/button relative inline-flex shrink-0 items-center justify-center gap-2 rounded-xl border border-transparent text-sm font-medium whitespace-nowrap',
    'transition-[background-color,color,box-shadow,transform,opacity] duration-150 outline-none select-none',
    'focus-visible:ring-3 focus-visible:ring-ring/40 active:not-disabled:translate-y-px',
    'disabled:pointer-events-none disabled:opacity-50 aria-busy:pointer-events-none',
    "[&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4",
  ].join(' '),
  {
    variants: {
      variant: {
        /** Solid indigo: the one main action of a view. */
        default: 'bg-primary text-primary-foreground shadow-primary hover:bg-[color-mix(in_oklch,var(--primary),black_8%)]',
        /** Light gray fill: secondary actions (reference: «تیکت جدید»). */
        secondary:
          'bg-secondary text-secondary-foreground hover:bg-[color-mix(in_oklch,var(--secondary),var(--foreground)_6%)] aria-expanded:bg-[color-mix(in_oklch,var(--secondary),var(--foreground)_6%)]',
        /** Hairline border on the card color. */
        outline: 'border-border bg-card text-foreground shadow-card hover:bg-muted aria-expanded:bg-muted',
        /** Indigo tint: tertiary actions next to a primary one. */
        soft: 'bg-primary-soft text-primary hover:bg-[color-mix(in_oklch,var(--primary-soft),var(--primary)_10%)]',
        ghost: 'text-foreground hover:bg-muted aria-expanded:bg-muted',
        destructive: 'bg-destructive text-destructive-foreground hover:bg-[color-mix(in_oklch,var(--destructive),black_8%)]',
        'destructive-soft': 'bg-tone-rose-soft text-tone-rose hover:bg-[color-mix(in_oklch,var(--tone-rose-soft),var(--tone-rose)_10%)]',
        link: 'h-auto px-0 text-primary underline-offset-4 hover:underline',
      },
      size: {
        sm: 'h-8 rounded-lg px-3 text-[0.8125rem]',
        default: 'h-10 px-4',
        lg: 'h-12 px-6 text-[0.9375rem]',
        icon: 'size-10',
        'icon-sm': 'size-8 rounded-lg',
        'icon-lg': 'size-12',
      },
    },
    defaultVariants: { variant: 'default', size: 'default' },
  },
);

export type ButtonProps = ComponentProps<'button'> &
  VariantProps<typeof buttonVariants> & {
    /** Render the child element (e.g. a link) with button styles. */
    asChild?: boolean;
    /** Shows a spinner, keeps the width and blocks clicks. */
    loading?: boolean;
  };

/**
 * Rounded button. `variant`: default (primary), secondary, outline, soft,
 * ghost, destructive, destructive-soft, link; `size`: sm, default, lg, icon*.
 * Icon-only buttons need an `aria-label`.
 */
export function Button({ className, variant, size, asChild = false, loading = false, disabled, children, ...props }: ButtonProps) {
  const Comp = asChild ? Slot.Root : 'button';
  return (
    <Comp
      data-slot="button"
      className={cn(buttonVariants({ variant, size }), className)}
      disabled={asChild ? undefined : disabled || loading}
      aria-busy={loading || undefined}
      {...props}
    >
      {asChild ? (
        children
      ) : (
        <>
          {loading && (
            <span className="absolute inset-0 grid place-items-center">
              <Spinner className="size-4" />
            </span>
          )}
          <span className={cn('inline-flex items-center justify-center gap-2', loading && 'invisible')}>{children}</span>
        </>
      )}
    </Comp>
  );
}
