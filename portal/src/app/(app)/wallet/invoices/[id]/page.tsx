import type { Metadata } from 'next';
import { InvoiceView } from '@/features/wallet/invoice-view';

export const metadata: Metadata = { title: 'فاکتور' };

export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <InvoiceView invoiceId={id} />;
}
