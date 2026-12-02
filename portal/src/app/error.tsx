'use client';

import { Button, EmptyState } from '@tekma/ui';
import { TriangleAlert } from 'lucide-react';

/** Unexpected render error of a page: one line and a retry. */
export default function ErrorPage({ reset }: { error: Error & { digest?: string }; reset: () => void }) {
  return (
    <main className="grid min-h-[60svh] place-items-center p-6">
      <EmptyState
        icon={<TriangleAlert />}
        tone="rose"
        title="مشکلی پیش آمد"
        description="صفحه را دوباره بارگذاری کنید."
        action={<Button onClick={reset}>تلاش دوباره</Button>}
      />
    </main>
  );
}
