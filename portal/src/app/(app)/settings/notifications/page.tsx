import type { Metadata } from 'next';
import { NotificationsSection } from '@/features/settings/notifications-section';

export const metadata: Metadata = { title: 'تنظیم اعلان‌ها' };

export default function Page() {
  return <NotificationsSection />;
}
