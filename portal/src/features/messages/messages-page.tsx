'use client';

import { Button, PageHeader, Tabs, TabsContent, TabsList, TabsTrigger } from '@tekma/ui';
import { Inbox, Layers, MessageSquareText, Send } from 'lucide-react';
import Link from 'next/link';
import { usePathname, useRouter, useSearchParams } from 'next/navigation';
import { useCan } from '@/features/auth/session';
import { InboundTab } from './inbound-tab';
import { MessagesTab } from './messages-tab';
import { NoAccess } from './no-access';
import { RequestsTab } from './requests-tab';

type Tab = 'messages' | 'requests' | 'inbound';
const TABS: Tab[] = ['messages', 'requests', 'inbound'];

/** Reads and writes the report's state in the URL (tab, requestId), so links and back work. */
export function useReportParams() {
  const params = useSearchParams();
  const router = useRouter();
  const pathname = usePathname();
  const raw = params.get('tab') as Tab | null;
  const tab: Tab = raw && TABS.includes(raw) ? raw : 'messages';
  const set = (patch: Record<string, string | null>) => {
    const next = new URLSearchParams(params.toString());
    for (const [k, v] of Object.entries(patch)) {
      if (v === null || v === '') next.delete(k);
      else next.set(k, v);
    }
    if (next.get('tab') === 'messages') next.delete('tab');
    const qs = next.toString();
    router.replace(qs ? `${pathname}?${qs}` : pathname, { scroll: false });
  };
  return { tab, requestId: params.get('requestId'), set };
}

/** «گزارش‌ها»: messages (filters, detail timeline, CSV), send requests (progress, cancel) and inbound. */
export function MessagesPage() {
  const { me, can } = useCan();
  const { tab, requestId, set } = useReportParams();
  if (me && !can('messages.read')) return <NoAccess />;
  return (
    <Tabs value={tab} onValueChange={(v) => set({ tab: v, ...(v !== 'messages' ? { requestId: null } : {}) })} className="gap-4 sm:gap-6">
      <PageHeader
        title="گزارش‌ها"
        subtitle="وضعیت تحویل، درخواست‌های ارسال و پیام‌های دریافتی"
        actions={
          can('messages.send') && (
            <Button asChild>
              <Link href="/send">
                <Send className="rtl:-scale-x-100" />
                ارسال پیامک
              </Link>
            </Button>
          )
        }
      >
        <TabsList className="-mb-4 border-b-0 sm:-mb-6">
          <TabsTrigger value="messages">
            <MessageSquareText />
            پیام‌ها
          </TabsTrigger>
          <TabsTrigger value="requests">
            <Layers />
            درخواست‌ها
          </TabsTrigger>
          <TabsTrigger value="inbound">
            <Inbox />
            دریافتی
          </TabsTrigger>
        </TabsList>
      </PageHeader>
      <TabsContent value="messages">
        <MessagesTab requestId={requestId} onClearRequest={() => set({ requestId: null })} />
      </TabsContent>
      <TabsContent value="requests">
        <RequestsTab onShowMessages={(id) => set({ tab: 'messages', requestId: id })} />
      </TabsContent>
      <TabsContent value="inbound">
        <InboundTab />
      </TabsContent>
    </Tabs>
  );
}
