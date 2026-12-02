import type { Metadata } from 'next';
import { MessageDetail } from '@/features/messages/message-detail';

export const metadata: Metadata = { title: 'جزئیات پیام' };

export default async function Page({ params }: { params: Promise<{ messageId: string }> }) {
  const { messageId } = await params;
  return <MessageDetail messageId={messageId} />;
}
