'use client';

import { cn, toPersianDigits } from '@tekma/ui';
import { encodingLabel } from './labels';
import { MAX_PARTS, type SmsInfo } from './sms';

/** «۱۲۰ کاراکتر · ۲ بخش · فارسی» with the room left in the current part. */
export function SmsCounter({ info, className }: { info: SmsInfo; className?: string }) {
  return (
    <div
      aria-live="polite"
      className={cn('flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-xs text-muted-foreground tabular-nums-fa', className)}
    >
      <span className="flex items-center gap-1.5">
        <span>{toPersianDigits(info.characters)} کاراکتر</span>
        <span aria-hidden>·</span>
        <span className={cn('font-medium', info.tooLong ? 'text-destructive' : info.parts > 1 ? 'text-tone-orange' : 'text-foreground')}>
          {toPersianDigits(info.parts)} بخش
        </span>
        <span aria-hidden>·</span>
        <span>{encodingLabel[info.encoding]}</span>
      </span>
      {info.tooLong ? (
        <span className="text-destructive">بیش از {toPersianDigits(MAX_PARTS)} بخش مجاز نیست</span>
      ) : info.characters > 0 ? (
        <span>{toPersianDigits(info.remaining)} تا بخش بعد</span>
      ) : null}
    </div>
  );
}
