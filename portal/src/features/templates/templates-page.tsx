'use client';

import {
  Button,
  Card,
  EmptyState,
  Hint,
  IconTile,
  JalaliDate,
  PageHeader,
  SegmentedControl,
  Skeleton,
  StatusBadge,
  toast,
  toPersianDigits,
  useCopy,
} from '@tekma/ui';
import { Code2, Copy, FileText, KeyRound, LayoutTemplate, MessageSquareWarning, Plus, Send } from 'lucide-react';
import { useState } from 'react';
import { useListTemplates } from '@/api/generated/messaging/messaging';
import type { Template, TemplateStatus } from '@/api/generated/model';
import { useCan } from '@/features/auth/session';
import { NoAccess } from '@/features/messages/no-access';
import { templateStatusLabel } from '@/lib/labels';
import { ApiSnippetDialog } from './api-snippet-dialog';
import { CreateTemplateDialog } from './create-template-dialog';
import { OtpTestDialog } from './otp-test-dialog';
import { TemplateBody } from './template-body';

type Filter = 'all' | TemplateStatus;

/** «الگوها»: templates with their review state, create, OTP test send and the API snippet. */
export function TemplatesPage() {
  const { me, can } = useCan();
  const [filter, setFilter] = useState<Filter>('all');
  const [creating, setCreating] = useState(false);
  const [testing, setTesting] = useState<Template | null>(null);
  const [snippet, setSnippet] = useState<Template | null>(null);
  const list = useListTemplates({
    query: { refetchInterval: (q) => (q.state.data?.items.some((t) => t.status === 'pending') ? 15_000 : false) },
  });
  if (me && !can('messages.read')) return <NoAccess />;
  const canManage = can('templates.manage');
  const items = list.data?.items ?? [];
  const shown = filter === 'all' ? items : items.filter((t) => t.status === filter);
  const count = (s: TemplateStatus) => items.filter((t) => t.status === s).length;

  return (
    <>
      <PageHeader
        title="الگوها"
        subtitle="کد تأیید و پیام‌های خدماتی با متغیر"
        actions={
          canManage && (
            <Button onClick={() => setCreating(true)}>
              <Plus />
              الگوی جدید
            </Button>
          )
        }
      />

      {items.length > 0 && (
        <SegmentedControl
          aria-label="وضعیت الگو"
          value={filter}
          onValueChange={setFilter}
          className="w-fit max-w-full overflow-x-auto"
          options={[
            { value: 'all', label: `همه ${toPersianDigits(items.length)}` },
            { value: 'approved', label: `تأییدشده ${toPersianDigits(count('approved'))}` },
            { value: 'pending', label: `در انتظار ${toPersianDigits(count('pending'))}` },
            { value: 'rejected', label: `ردشده ${toPersianDigits(count('rejected'))}` },
          ]}
        />
      )}

      {list.isPending ? (
        <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
          {Array.from({ length: 3 }, (_, i) => (
            <Skeleton key={i} className="h-56 rounded-card" />
          ))}
        </div>
      ) : !shown.length ? (
        <Card>
          <EmptyState
            icon={<LayoutTemplate />}
            title={items.length ? 'الگویی با این وضعیت نیست' : 'هنوز الگویی نساخته‌اید'}
            description={items.length ? undefined : 'برای ارسال کد تأیید با API یک الگو بسازید.'}
            action={
              canManage && !items.length ? (
                <Button onClick={() => setCreating(true)}>
                  <Plus />
                  الگوی جدید
                </Button>
              ) : undefined
            }
          />
        </Card>
      ) : (
        <ul className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
          {shown.map((t) => (
            <li key={t.id}>
              <TemplateCard template={t} canManage={canManage} onTest={() => setTesting(t)} onSnippet={() => setSnippet(t)} />
            </li>
          ))}
        </ul>
      )}

      <CreateTemplateDialog open={creating} onOpenChange={setCreating} />
      <OtpTestDialog template={testing} onOpenChange={(o) => !o && setTesting(null)} />
      <ApiSnippetDialog template={snippet} onOpenChange={(o) => !o && setSnippet(null)} />
    </>
  );
}

function TemplateCard({ template: t, canManage, onTest, onSnippet }: { template: Template; canManage: boolean; onTest: () => void; onSnippet: () => void }) {
  const status = templateStatusLabel[t.status];
  const { copy } = useCopy();
  const approved = t.status === 'approved';
  return (
    <Card className="flex h-full flex-col gap-4 p-4 sm:p-5">
      <div className="flex items-start gap-3">
        <IconTile tone={t.kind === 'otp' ? 'violet' : 'sky'} size="sm">
          {t.kind === 'otp' ? <KeyRound /> : <FileText />}
        </IconTile>
        <div className="flex min-w-0 flex-1 flex-col gap-0.5">
          <h2 className="truncate text-[0.9375rem] font-bold">{t.title ?? 'بدون عنوان'}</h2>
          <span className="text-xs text-muted-foreground">
            {t.kind === 'otp' ? 'کد تأیید' : 'متن خدماتی'} · {t.paramCount ? `${toPersianDigits(t.paramCount)} متغیر` : 'بدون متغیر'}
          </span>
        </div>
        <StatusBadge tone={status.tone}>{status.label}</StatusBadge>
      </div>
      <div className="flex-1 rounded-2xl bg-muted/50 px-4 py-3">
        <TemplateBody body={t.body} />
      </div>
      {t.status === 'rejected' && t.reviewNote && (
        <p className="flex items-start gap-2 rounded-xl bg-tone-rose-soft px-3 py-2.5 text-[0.8125rem] leading-6 text-tone-rose">
          <MessageSquareWarning className="mt-1 size-4 shrink-0" />
          <span className="text-foreground/85">{t.reviewNote}</span>
        </p>
      )}
      <div className="flex items-center gap-1.5 border-t pt-3">
        <JalaliDate value={t.createdAt} format="relative" className="text-xs text-muted-foreground" />
        <span className="ms-auto flex items-center gap-1">
          <Hint label="کپی شناسه">
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label="کپی شناسه الگو"
              onClick={async () => {
                if (await copy(t.id)) toast.success('شناسه الگو کپی شد.');
              }}
            >
              <Copy />
            </Button>
          </Hint>
          {approved && (
            <Button variant="ghost" size="sm" onClick={onSnippet}>
              <Code2 />
              API
            </Button>
          )}
          {approved && canManage && t.kind === 'otp' && (
            <Button variant="soft" size="sm" onClick={onTest}>
              <Send className="rtl:-scale-x-100" />
              ارسال آزمایشی
            </Button>
          )}
        </span>
      </div>
    </Card>
  );
}
