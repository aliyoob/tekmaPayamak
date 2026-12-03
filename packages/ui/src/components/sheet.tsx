'use client';

import { XIcon } from 'lucide-react';
import { Dialog as SheetPrimitive } from 'radix-ui';
import type { ComponentProps } from 'react';
import { cn } from '../lib/cn';

/**
 * A panel sliding from an edge (mobile navigation drawer, filters, details).
 * `side="start"` is the right edge in RTL.
 */
export const Sheet = SheetPrimitive.Root;
export const SheetTrigger = SheetPrimitive.Trigger;
export const SheetClose = SheetPrimitive.Close;

export function SheetContent({
  className,
  children,
  side = 'start',
  showCloseButton = true,
  ...props
}: ComponentProps<typeof SheetPrimitive.Content> & { side?: 'start' | 'end' | 'bottom'; showCloseButton?: boolean }) {
  return (
    <SheetPrimitive.Portal>
      <SheetPrimitive.Overlay className="fixed inset-0 z-50 bg-[oklch(0.2_0.03_266/0.32)] backdrop-blur-[2px] data-open:animate-in data-open:fade-in-0 data-closed:animate-out data-closed:fade-out-0" />
      <SheetPrimitive.Content
        data-slot="sheet-content"
        data-side={side}
        className={cn(
          'fixed z-50 flex flex-col bg-popover text-popover-foreground shadow-pop outline-none transition ease-out data-open:animate-in data-open:duration-300 data-closed:animate-out data-closed:duration-200',
          'data-[side=start]:inset-y-0 data-[side=start]:start-0 data-[side=start]:h-full data-[side=start]:w-[85%] data-[side=start]:max-w-xs data-[side=start]:border-e',
          'data-[side=end]:inset-y-0 data-[side=end]:end-0 data-[side=end]:h-full data-[side=end]:w-[85%] data-[side=end]:max-w-sm data-[side=end]:border-s',
          'data-[side=bottom]:inset-x-0 data-[side=bottom]:bottom-0 data-[side=bottom]:max-h-[90svh] data-[side=bottom]:rounded-t-3xl data-[side=bottom]:border-t',
          'ltr:data-[side=start]:data-open:slide-in-from-left rtl:data-[side=start]:data-open:slide-in-from-right ltr:data-[side=start]:data-closed:slide-out-to-left rtl:data-[side=start]:data-closed:slide-out-to-right',
          'ltr:data-[side=end]:data-open:slide-in-from-right rtl:data-[side=end]:data-open:slide-in-from-left ltr:data-[side=end]:data-closed:slide-out-to-right rtl:data-[side=end]:data-closed:slide-out-to-left',
          'data-[side=bottom]:data-open:slide-in-from-bottom data-[side=bottom]:data-closed:slide-out-to-bottom',
          className,
        )}
        {...props}
      >
        {children}
        {showCloseButton && (
          <SheetPrimitive.Close className="absolute end-3 top-3 grid size-9 place-items-center rounded-lg text-muted-foreground transition-colors outline-none hover:bg-muted hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/40">
            <XIcon className="size-4" />
            <span className="sr-only">بستن</span>
          </SheetPrimitive.Close>
        )}
      </SheetPrimitive.Content>
    </SheetPrimitive.Portal>
  );
}

export function SheetHeader({ className, ...props }: ComponentProps<'div'>) {
  return <div className={cn('flex flex-col gap-1 p-5 pe-12', className)} {...props} />;
}

export function SheetTitle({ className, ...props }: ComponentProps<typeof SheetPrimitive.Title>) {
  return <SheetPrimitive.Title className={cn('text-base font-bold', className)} {...props} />;
}

export function SheetDescription({ className, ...props }: ComponentProps<typeof SheetPrimitive.Description>) {
  return <SheetPrimitive.Description className={cn('text-sm text-muted-foreground', className)} {...props} />;
}
