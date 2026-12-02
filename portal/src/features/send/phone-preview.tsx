'use client';

import { cn, formatTime, toPersianDigits } from '@tekma/ui';
import { ChevronRight, MessageSquareText } from 'lucide-react';
import type { ReactNode } from 'react';

/** The text bubble as a recipient's phone shows it (incoming, start-aligned). */
export function SmsBubble({ body, time, className }: { body: string; time?: Date | null; className?: string }) {
  const empty = !body.trim();
  return (
    <div className={cn('flex flex-col items-start gap-1', className)}>
      <div
        dir="auto"
        className={cn(
          'relative max-w-[88%] rounded-2xl rounded-ss-md px-3.5 py-2.5 text-[0.8125rem] leading-6 break-words whitespace-pre-wrap shadow-card',
          empty ? 'bg-muted text-muted-foreground italic' : 'bg-muted text-foreground',
        )}
      >
        {empty ? 'متن پیام اینجا نمایش داده می‌شود' : body}
      </div>
      {time !== undefined && <span className="ps-2 text-[0.6875rem] text-muted-foreground tabular-nums-fa">{formatTime(time ?? new Date())}</span>}
    </div>
  );
}

/**
 * A phone-shaped frame with the sender line on top and the message bubble —
 * the live preview next to the send wizard.
 */
export function PhonePreview({ sender, body, time, footer }: { sender: string | null; body: string; time?: Date | null; footer?: ReactNode }) {
  return (
    <figure aria-label="پیش‌نمایش پیام" className="flex flex-col items-center gap-4">
      <div className="relative w-full max-w-[17.5rem] rounded-[2.6rem] border-[7px] border-[color-mix(in_oklch,var(--foreground),transparent_86%)] bg-card p-0 shadow-pop">
        <span
          aria-hidden
          className="absolute top-2 left-1/2 h-5 w-24 -translate-x-1/2 rounded-full bg-[color-mix(in_oklch,var(--foreground),transparent_86%)]"
        />
        <div className="flex items-center gap-2.5 border-b px-4 pt-10 pb-3">
          <ChevronRight aria-hidden className="size-4 text-primary" />
          <span aria-hidden className="grid size-8 place-items-center rounded-full bg-primary-soft text-primary">
            <MessageSquareText className="size-4" />
          </span>
          <span dir="ltr" className="min-w-0 truncate font-mono text-sm font-bold">
            {sender ? toPersianDigits(sender) : '—'}
          </span>
        </div>
        <div className="flex min-h-[19rem] flex-col justify-end gap-2 bg-[color-mix(in_oklch,var(--muted),transparent_55%)] px-3 pt-6 pb-5">
          <SmsBubble body={body} time={time} />
        </div>
        <div className="flex items-center gap-2 rounded-b-[2.1rem] border-t px-3 py-3">
          <span className="h-8 flex-1 rounded-full border bg-muted/60" aria-hidden />
        </div>
      </div>
      {footer && <figcaption className="w-full max-w-[17.5rem]">{footer}</figcaption>}
    </figure>
  );
}
