import type { Metadata } from 'next';
import { LineRequestDetailPage } from '@/features/support/line-request-detail';

export const metadata: Metadata = { title: 'درخواست خط' };

export default async function Page({ params }: { params: Promise<{ lineRequestId: string }> }) {
  const { lineRequestId } = await params;
  return <LineRequestDetailPage lineRequestId={lineRequestId} />;
}
