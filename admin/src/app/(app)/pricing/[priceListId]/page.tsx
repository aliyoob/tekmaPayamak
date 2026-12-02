import type { Metadata } from 'next';
import { Suspense } from 'react';
import { PriceListDetail } from '@/features/pricing/pricing-pages';

export const metadata: Metadata = { title: 'تعرفه' };

export default async function Page({ params }: { params: Promise<{ priceListId: string }> }) {
  const { priceListId } = await params;
  return (
    <Suspense>
      <PriceListDetail priceListId={priceListId} />
    </Suspense>
  );
}
