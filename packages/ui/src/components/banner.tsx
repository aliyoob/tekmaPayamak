'use client';

import { CheckIcon, XIcon } from 'lucide-react';
import { useState, useSyncExternalStore, type ReactNode } from 'react';
import { cn } from '../lib/cn';
import { AppLink } from './link';

export type BannerTone = 'warning' | 'info' | 'danger' | 'success';

const glyph = (g: string) => <span className="text-[0.8125rem] leading-none font-black">{g}</span>;

const TONES: Record<BannerTone, { box: string; edge: string; icon: string; glyph: ReactNode }> = {
  warning: {
    box: 'bg-tone-amber-soft text-[color-mix(in_oklch,var(--tone-amber),var(--foreground)_35%)]',
    edge: 'bg-tone-orange',
    icon: 'bg-tone-orange text-white dark:text-background',
    glyph: glyph('!'),
  },
  info: {
    box: 'bg-tone-indigo-soft text-[color-mix(in_oklch,var(--tone-indigo),var(--foreground)_40%)]',
    edge: 'bg-tone-indigo',
    icon: 'bg-tone-indigo text-white dark:text-background',
    glyph: glyph('i'),
  },
  danger: {
    box: 'bg-tone-rose-soft text-[color-mix(in_oklch,var(--tone-rose),var(--foreground)_35%)]',
    edge: 'bg-tone-rose',
    icon: 'bg-tone-rose text-white dark:text-background',
    glyph: glyph('!'),
  },
  success: {
    box: 'bg-tone-green-soft text-[color-mix(in_oklch,var(--tone-green),var(--foreground)_40%)]',
    edge: 'bg-tone-green',
    icon: 'bg-tone-green text-white dark:text-background',
    glyph: <CheckIcon strokeWidth={3} />,
  },
};

const DISMISS_PREFIX = 'tekma.banner.dismissed.';
const dismissListeners = new Set<() => void>();

function readDismissed(key: string): boolean {
  try {
    return window.sessionStorage.getItem(DISMISS_PREFIX + key) === '1';
  } catch {
    return false;
  }
}

function useDismissed(key: string | undefined): [boolean, () => void] {
  const [local, setLocal] = useState(false);
  const stored = useSyncExternalStore(
    (cb) => {
      dismissListeners.add(cb);
      return () => dismissListeners.delete(cb);
    },
    () => (key ? readDismissed(key) : false),
    () => false,
  );
  const dismiss = () => {
    setLocal(true);
    if (!key) return;
    try {
      window.sessionStorage.setItem(DISMISS_PREFIX + key, '1');
    } catch {
      // Private mode: dismissed until the next render of the page only.
    }
    dismissListeners.forEach((l) => l());
  };
  return [local || stored, dismiss];
}

export interface BannerProps {
  tone?: BannerTone;
  /** One short line. */
  children: ReactNode;
  /** Bold link-style action at the end of the text: `{ label: 'تکمیل احراز', href: '/kyc' }` or `onClick`. */
  action?: { label: string; href?: string; onClick?: () => void };
  /** Shows ×; with `dismissKey` the choice is remembered for the browser session. */
  dismissible?: boolean;
  dismissKey?: string;
  onDismiss?: () => void;
  /** Replaces the tone's icon. */
  icon?: ReactNode;
  className?: string;
}

/**
 * Slim full-width state banner (above the page header): accent edge on the
 * start side, an icon circle, one line of text, a bold link action and an
 * optional dismiss. Warning = amber, info = indigo, danger = red.
 */
export function Banner({ tone = 'info', children, action, dismissible = false, dismissKey, onDismiss, icon, className }: BannerProps) {
  const [dismissed, dismiss] = useDismissed(dismissible ? dismissKey : undefined);
  if (dismissible && dismissed) return null;
  const t = TONES[tone];
  const actionClass = 'font-bold whitespace-nowrap underline-offset-4 outline-none hover:underline focus-visible:underline';
  return (
    <div
      role={tone === 'danger' || tone === 'warning' ? 'alert' : 'status'}
      data-slot="banner"
      data-tone={tone}
      className={cn('relative flex animate-fade-up items-center gap-3 overflow-hidden rounded-2xl py-3 ps-4 pe-3 text-sm sm:py-3.5 sm:ps-5', t.box, className)}
    >
      <span aria-hidden className={cn('absolute inset-y-0 start-0 w-1', t.edge)} />
      <span aria-hidden className={cn('grid size-7 shrink-0 place-items-center rounded-full [&_svg]:size-4', t.icon)}>
        {icon ?? t.glyph}
      </span>
      <p className="min-w-0 flex-1 leading-6">
        {children}
        {action && (
          <>
            {' '}
            {action.href ? (
              <AppLink href={action.href} className={actionClass} onClick={action.onClick}>
                {action.label}
              </AppLink>
            ) : (
              <button type="button" className={actionClass} onClick={action.onClick}>
                {action.label}
              </button>
            )}
          </>
        )}
      </p>
      {dismissible && (
        <button
          type="button"
          onClick={() => {
            dismiss();
            onDismiss?.();
          }}
          className="grid size-7 shrink-0 place-items-center rounded-lg opacity-70 transition-opacity outline-none hover:opacity-100 focus-visible:ring-2 focus-visible:ring-current/40"
        >
          <XIcon className="size-4" />
          <span className="sr-only">بستن</span>
        </button>
      )}
    </div>
  );
}
