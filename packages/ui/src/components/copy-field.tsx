'use client';

import { CheckIcon, CopyIcon, Eye, EyeOff } from 'lucide-react';
import { useCallback, useEffect, useRef, useState } from 'react';
import { cn } from '../lib/cn';
import { Hint } from './popover';

/** Copies text to the clipboard; `copied` is true for 1.5s after a success. */
export function useCopy(timeoutMs = 1500) {
  const [copied, setCopied] = useState(false);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  useEffect(() => () => clearTimeout(timer.current), []);
  const copy = useCallback(
    async (text: string) => {
      try {
        await navigator.clipboard.writeText(text);
      } catch {
        // Older browsers / insecure origins.
        const ta = document.createElement('textarea');
        ta.value = text;
        ta.setAttribute('readonly', '');
        ta.style.position = 'fixed';
        ta.style.opacity = '0';
        document.body.appendChild(ta);
        ta.select();
        const ok = document.execCommand('copy');
        ta.remove();
        if (!ok) return false;
      }
      setCopied(true);
      clearTimeout(timer.current);
      timer.current = setTimeout(() => setCopied(false), timeoutMs);
      return true;
    },
    [timeoutMs],
  );
  return { copied, copy };
}

export interface CopyFieldProps {
  value: string;
  /** Hidden behind dots until revealed (API secrets shown once). */
  secret?: boolean;
  /** Accessible name, e.g. «کلید API». */
  label?: string;
  className?: string;
  onCopied?: () => void;
}

/** A read-only LTR value (key, URL, id) with a copy button and optional reveal. */
export function CopyField({ value, secret = false, label = 'مقدار', className, onCopied }: CopyFieldProps) {
  const { copied, copy } = useCopy();
  const [revealed, setRevealed] = useState(!secret);
  return (
    <div className={cn('flex h-11 items-center gap-1 rounded-xl border bg-muted/60 ps-3.5 pe-1.5', className)}>
      <span dir="ltr" aria-label={label} className="min-w-0 flex-1 truncate text-start font-mono text-[0.8125rem] select-all">
        {revealed ? value : '•'.repeat(Math.min(value.length, 32))}
      </span>
      {secret && (
        <Hint label={revealed ? 'پنهان کردن' : 'نمایش'}>
          <button
            type="button"
            onClick={() => setRevealed((r) => !r)}
            aria-label={revealed ? 'پنهان کردن' : 'نمایش'}
            className="grid size-8 shrink-0 place-items-center rounded-lg text-muted-foreground transition-colors outline-none hover:bg-card hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/40 [&_svg]:size-4"
          >
            {revealed ? <EyeOff /> : <Eye />}
          </button>
        </Hint>
      )}
      <Hint label={copied ? 'کپی شد' : 'کپی'}>
        <button
          type="button"
          onClick={async () => {
            if (await copy(value)) onCopied?.();
          }}
          aria-label={copied ? 'کپی شد' : `کپی ${label}`}
          className={cn(
            'grid size-8 shrink-0 place-items-center rounded-lg transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring/40 [&_svg]:size-4',
            copied ? 'bg-tone-green-soft text-tone-green' : 'text-muted-foreground hover:bg-card hover:text-foreground',
          )}
        >
          {copied ? <CheckIcon /> : <CopyIcon />}
        </button>
      </Hint>
    </div>
  );
}
