'use client';

import { useEffect } from 'react';
import { Button } from '@/components/ui/button';

export default function GlobalError({ error, reset }: { error: Error & { digest?: string }; reset: () => void }) {
  useEffect(() => {
    console.error(error);
  }, [error]);
  return (
    <main className="flex min-h-[60svh] flex-col items-center justify-center gap-4 p-6 text-center">
      <h1 className="text-xl font-bold">خطای پیش‌بینی‌نشده</h1>
      <p className="max-w-md text-muted-foreground">نمایش این صفحه با خطا روبه‌رو شد. دوباره تلاش کنید؛ اگر تکرار شد به تیم فنی خبر دهید.</p>
      {error.digest && (
        <p className="font-mono text-xs" dir="ltr">
          {error.digest}
        </p>
      )}
      <Button onClick={reset}>تلاش دوباره</Button>
    </main>
  );
}
