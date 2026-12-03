import type { Metadata } from 'next';
import { TicketDetailPage } from '@/features/support/ticket-detail';

export const metadata: Metadata = { title: 'تیکت' };

export default async function Page({ params }: { params: Promise<{ ticketId: string }> }) {
  const { ticketId } = await params;
  return <TicketDetailPage ticketId={ticketId} />;
}
