import type { Metadata } from 'next';
import { ProfileSection } from '@/features/settings/profile-section';

export const metadata: Metadata = { title: 'تنظیمات کاربری' };

export default function Page() {
  return <ProfileSection />;
}
