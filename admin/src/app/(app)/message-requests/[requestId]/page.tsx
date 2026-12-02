import type { Metadata } from 'next';
import { MessageRequestDetail } from '@/features/messages/message-requests';

export const metadata: Metadata = { title: 'درخواست ارسال' };

export default async function Page({ params }: { params: Promise<{ requestId: string }> }) {
  const { requestId } = await params;
  return <MessageRequestDetail requestId={requestId} />;
}
