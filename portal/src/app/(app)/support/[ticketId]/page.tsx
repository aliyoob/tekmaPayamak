import type { Metadata } from 'next';
import { TicketPage } from '@/features/support/ticket-page';

export const metadata: Metadata = { title: 'تیکت پشتیبانی' };

export default async function Page({ params }: { params: Promise<{ ticketId: string }> }) {
  const { ticketId } = await params;
  return <TicketPage ticketId={ticketId} />;
}
