import type { Metadata } from 'next';
import { TicketsPage } from '@/features/support/tickets-page';

export const metadata: Metadata = { title: 'پشتیبانی' };

export default function Page() {
  return <TicketsPage />;
}
