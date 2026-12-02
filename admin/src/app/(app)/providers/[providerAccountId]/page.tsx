import type { Metadata } from 'next';
import { Suspense } from 'react';
import { ProviderDetail } from '@/features/providers/providers-pages';

export const metadata: Metadata = { title: 'حساب ارائه‌دهنده' };

export default async function Page({ params }: { params: Promise<{ providerAccountId: string }> }) {
  const { providerAccountId } = await params;
  return (
    <Suspense>
      <ProviderDetail accountId={providerAccountId} />
    </Suspense>
  );
}
