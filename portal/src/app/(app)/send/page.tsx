import type { Metadata } from 'next';
import { SendWizard } from '@/features/send/send-wizard';

export const metadata: Metadata = { title: 'ارسال پیامک' };

export default function SendPage() {
  return <SendWizard />;
}
