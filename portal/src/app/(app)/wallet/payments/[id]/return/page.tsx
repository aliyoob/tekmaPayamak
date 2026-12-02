import type { Metadata } from 'next';
import { PaymentReturn } from '@/features/wallet/payment-return';

export const metadata: Metadata = { title: 'نتیجه پرداخت' };

export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <PaymentReturn paymentId={id} />;
}
