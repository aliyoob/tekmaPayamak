'use client';

import { cn, Hint, useCopy } from '@tekma/ui';
import { CheckIcon, CopyIcon } from 'lucide-react';

/** Base URL of the Public API shown in docs and snippets. */
export const PUBLIC_API_URL = process.env.NEXT_PUBLIC_PUBLIC_API_URL || 'https://api.tekmapayamak.ir/v1';

/** A copyable LTR code sample (curl, JS, Python). */
export function CodeBlock({ code, label = 'کد', className }: { code: string; label?: string; className?: string }) {
  const { copied, copy } = useCopy();
  return (
    <div
      className={cn(
        'group/code relative overflow-hidden rounded-2xl border bg-[oklch(0.2_0.03_268)] text-[oklch(0.92_0.01_264)] dark:bg-[oklch(0.13_0.025_268)]',
        className,
      )}
    >
      <pre dir="ltr" className="thin-scrollbar overflow-x-auto p-4 pe-14 text-start font-mono text-[0.78rem] leading-6" aria-label={label}>
        <code>{code}</code>
      </pre>
      <Hint label={copied ? 'کپی شد' : 'کپی'}>
        <button
          type="button"
          onClick={() => void copy(code)}
          aria-label={copied ? 'کپی شد' : `کپی ${label}`}
          className={cn(
            'absolute top-2.5 right-2.5 grid size-8 place-items-center rounded-lg transition-colors outline-none focus-visible:ring-2 focus-visible:ring-white/40 [&_svg]:size-4',
            copied ? 'bg-tone-green/20 text-[oklch(0.85_0.13_162)]' : 'bg-white/8 text-white/70 hover:bg-white/15 hover:text-white',
          )}
        >
          {copied ? <CheckIcon /> : <CopyIcon />}
        </button>
      </Hint>
    </div>
  );
}
