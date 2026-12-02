'use client';

import { PageHeader, Tabs, TabsContent, TabsList, TabsTrigger } from '@tekma/ui';
import { BookOpen, KeyRound, ScrollText, Webhook } from 'lucide-react';
import { usePathname, useRouter, useSearchParams } from 'next/navigation';
import { useCan } from '@/features/auth/session';
import { NoAccess } from '@/features/messages/no-access';
import { ApiKeysTab } from './api-keys-tab';
import { ApiLogsTab } from './api-logs-tab';
import { DocsTab } from './docs-tab';
import { WebhooksTab } from './webhooks-tab';

const TABS = ['keys', 'webhooks', 'logs', 'docs'] as const;
type Tab = (typeof TABS)[number];

/** «توسعه‌دهندگان»: API keys, webhooks with their delivery log, the API call log and quick docs. */
export function DevelopersPage() {
  const { me, can } = useCan();
  const params = useSearchParams();
  const router = useRouter();
  const pathname = usePathname();
  const raw = params.get('tab') as Tab | null;
  const tab: Tab = raw && TABS.includes(raw) ? raw : 'keys';
  if (me && !can('developers.manage')) return <NoAccess />;
  return (
    <Tabs value={tab} onValueChange={(v) => router.replace(v === 'keys' ? pathname : `${pathname}?tab=${v}`, { scroll: false })} className="gap-4 sm:gap-6">
      <PageHeader title="توسعه‌دهندگان" subtitle="کلیدهای API، وب‌هوک‌ها و لاگ فراخوانی">
        <TabsList className="-mb-4 border-b-0 sm:-mb-6">
          <TabsTrigger value="keys">
            <KeyRound />
            کلیدهای API
          </TabsTrigger>
          <TabsTrigger value="webhooks">
            <Webhook />
            وب‌هوک‌ها
          </TabsTrigger>
          <TabsTrigger value="logs">
            <ScrollText />
            لاگ فراخوانی
          </TabsTrigger>
          <TabsTrigger value="docs">
            <BookOpen />
            مستندات
          </TabsTrigger>
        </TabsList>
      </PageHeader>
      <TabsContent value="keys">
        <ApiKeysTab />
      </TabsContent>
      <TabsContent value="webhooks">
        <WebhooksTab />
      </TabsContent>
      <TabsContent value="logs">
        <ApiLogsTab />
      </TabsContent>
      <TabsContent value="docs">
        <DocsTab />
      </TabsContent>
    </Tabs>
  );
}
