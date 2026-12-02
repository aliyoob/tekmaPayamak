import type { Metadata } from 'next';
import { RoutingPage } from '@/features/routing/routing-page';

export const metadata: Metadata = { title: 'مسیریابی' };

export default function Page() {
  return <RoutingPage />;
}
