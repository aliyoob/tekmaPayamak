import type { Metadata } from 'next';
import { Suspense } from 'react';
import { PricingPage } from '@/features/pricing/pricing-pages';

export const metadata: Metadata = { title: 'تعرفه‌ها و مالیات' };

export default function Page() {
  return (
    <Suspense>
      <PricingPage />
    </Suspense>
  );
}
