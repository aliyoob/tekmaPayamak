'use client';

import { toEnglishDigits, toPersianDigits, useCopy } from '@tekma/ui';
import { Check, MessageSquareCode } from 'lucide-react';
import { useEffect, useState } from 'react';
import { IS_DEV, IS_MOCK } from '@/lib/config';

interface OutboxItem {
  channel: string;
  to: string;
  body: string;
  createdAt: string;
}

/** The first `length`-digit run of an SMS body (Persian or Latin digits). */
export function codeFromBody(body: string, length = 5): string | null {
  const m = new RegExp(`(?<!\\d)(\\d{${length}})(?!\\d)`).exec(toEnglishDigits(body));
  return m ? m[1]! : null;
}

/**
 * Dev only (real mode under `next dev`): reads the code the backend would have
 * texted from GET /portal/v1/_dev/outbox (served only by dev/test backends).
 * Hidden when that endpoint answers 404 or anything else unexpected.
 */
export function DevCodePeek({ mobile, sentAt, onUse }: { mobile: string; sentAt: number; onUse?: (code: string) => void }) {
  const [code, setCode] = useState<string | null>(null);
  const [gone, setGone] = useState(false);
  const { copied, copy } = useCopy();
  const enabled = IS_DEV && !IS_MOCK;

  useEffect(() => {
    if (!enabled) return;
    let stop = false;
    let tries = 0;
    const poll = async () => {
      tries += 1;
      try {
        const res = await fetch(`/portal/v1/_dev/outbox?mobile=${encodeURIComponent(mobile)}`, { credentials: 'same-origin', cache: 'no-store' });
        if (!res.ok) {
          if (!stop) setGone(true);
          return;
        }
        const data = (await res.json()) as { items?: OutboxItem[] };
        const fresh = (data.items ?? []).find((i) => i.channel === 'sms' && new Date(i.createdAt).getTime() >= sentAt - 5_000);
        const found = fresh ? codeFromBody(fresh.body) : null;
        if (found && !stop) {
          setCode(found);
          return;
        }
      } catch {
        if (!stop) setGone(true);
        return;
      }
      if (!stop && tries < 10) setTimeout(poll, 800);
    };
    void poll();
    return () => {
      stop = true;
    };
  }, [enabled, mobile, sentAt]);

  if (!enabled || gone || !code) return null;
  return (
    <div className="flex items-center gap-2 rounded-xl border border-dashed border-tone-violet/40 bg-tone-violet-soft px-3 py-2 text-[0.8125rem] text-tone-violet">
      <MessageSquareCode className="size-4 shrink-0" aria-hidden />
      <span>کد پیامک (فقط محیط توسعه):</span>
      <button
        type="button"
        onClick={() => {
          void copy(code);
          onUse?.(code);
        }}
        className="ms-auto flex items-center gap-1 rounded-md px-1.5 font-mono font-bold tracking-widest outline-none hover:underline focus-visible:ring-2 focus-visible:ring-current/40"
        dir="ltr"
      >
        {toPersianDigits(code)}
        {copied && <Check className="size-3.5" aria-label="کپی شد" />}
      </button>
    </div>
  );
}
