'use client';

import { ThemeProvider, useTheme } from 'next-themes';
import { Direction } from 'radix-ui';
import type { ReactNode } from 'react';
import { Toaster as Sonner, toast } from 'sonner';
import { LinkProvider, type LinkComponent } from './link';
import { TooltipProvider } from './popover';

export { toast, useTheme };

/** Toasts (sonner), placed top-center, RTL, themed. Rendered by UIProvider. */
export function Toaster() {
  const { resolvedTheme } = useTheme();
  return (
    <Sonner
      dir="rtl"
      position="top-center"
      theme={resolvedTheme === 'dark' ? 'dark' : 'light'}
      closeButton
      richColors
      toastOptions={{ classNames: { toast: 'font-sans !rounded-2xl !shadow-pop', title: '!text-sm !font-medium', description: '!text-[0.8125rem]' } }}
    />
  );
}

export interface UIProviderProps {
  /** The app's router link (next/link); `<a>` when omitted. */
  link?: LinkComponent;
  children: ReactNode;
}

/**
 * Everything @tekma/ui needs once at the root: next-themes (class on <html>,
 * system default), RTL direction for Radix, tooltips, the link component and
 * the toaster. Put <html lang="fa" dir="rtl" suppressHydrationWarning>.
 */
export function UIProvider({ link, children }: UIProviderProps) {
  const content = (
    <TooltipProvider delayDuration={250}>
      {children}
      <Toaster />
    </TooltipProvider>
  );
  return (
    <ThemeProvider attribute="class" defaultTheme="system" enableSystem disableTransitionOnChange>
      <Direction.DirectionProvider dir="rtl">{link ? <LinkProvider component={link}>{content}</LinkProvider> : content}</Direction.DirectionProvider>
    </ThemeProvider>
  );
}

/** Test/Storybook wrapper: direction + tooltips only (no theme, no toaster). */
export function UITestProvider({ children }: { children: ReactNode }) {
  return (
    <Direction.DirectionProvider dir="rtl">
      <TooltipProvider delayDuration={0}>{children}</TooltipProvider>
    </Direction.DirectionProvider>
  );
}
