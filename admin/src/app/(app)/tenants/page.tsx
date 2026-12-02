import type { Metadata } from 'next';
import { Suspense } from 'react';
import { TenantsList } from '@/features/tenants/tenants-list';

export const metadata: Metadata = { title: 'مشتریان' };

export default function Page() {
  return (
    <Suspense>
      <TenantsList />
    </Suspense>
  );
}
