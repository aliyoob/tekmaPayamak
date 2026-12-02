import type { Metadata } from 'next';
import { Suspense } from 'react';
import { RolesPage } from '@/features/admins/admins-page';

export const metadata: Metadata = { title: 'نقش‌ها و مجوزها' };

export default function Page() {
  return (
    <Suspense>
      <RolesPage />
    </Suspense>
  );
}
