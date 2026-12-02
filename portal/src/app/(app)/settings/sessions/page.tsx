import type { Metadata } from 'next';
import { SessionsSection } from '@/features/settings/sessions-section';

export const metadata: Metadata = { title: 'نشست‌ها' };

export default function Page() {
  return <SessionsSection />;
}
