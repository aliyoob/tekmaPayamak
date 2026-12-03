'use client';

import { FlaskConical } from 'lucide-react';
import { IS_MOCK } from '@/lib/config';

/** Mock mode only, under a code input: «any 5-digit code works». */
export function MockCodeHint({ digits = 5 }: { digits?: number }) {
  if (!IS_MOCK) return null;
  return (
    <p className="flex items-center justify-center gap-1.5 text-xs text-muted-foreground">
      <FlaskConical className="size-3.5" aria-hidden />
      حالت آزمایشی: هر کد {digits === 5 ? '۵' : '۶'} رقمی به‌جز {digits === 5 ? '۰۰۰۰۰' : '۰۰۰۰۰۰'} پذیرفته می‌شود.
    </p>
  );
}
