import type { Metadata } from 'next';
import { ContentRulesPage } from '@/features/compliance/content-rules-page';

export const metadata: Metadata = { title: 'قواعد محتوا' };

export default function Page() {
  return <ContentRulesPage />;
}
