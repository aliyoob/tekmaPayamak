import type { Metadata } from 'next';
import { Suspense } from 'react';
import { AdminsPage } from '@/features/admins/admins-page';

export const metadata: Metadata = { title: 'ادمین‌ها' };

export default function Page() {
  return (
    <Suspense>
      <AdminsPage />
    </Suspense>
  );
}
