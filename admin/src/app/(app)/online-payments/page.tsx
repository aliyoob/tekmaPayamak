import type { Metadata } from 'next';
import { Suspense } from 'react';
import { OnlinePaymentsPage } from '@/features/payments/online-payments';

export const metadata: Metadata = { title: 'پرداخت‌های آنلاین' };

export default function Page() {
  return (
    <Suspense>
      <OnlinePaymentsPage />
    </Suspense>
  );
}
