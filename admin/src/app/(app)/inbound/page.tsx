import type { Metadata } from 'next';
import { Suspense } from 'react';
import { InboundPage } from '@/features/inbound/inbound-page';

export const metadata: Metadata = { title: 'پیام‌های دریافتی' };

export default function Page() {
  return (
    <Suspense>
      <InboundPage />
    </Suspense>
  );
}
