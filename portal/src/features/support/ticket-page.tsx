'use client';

import { useQueryClient } from '@tanstack/react-query';
import {
  Avatar,
  Button,
  Card,
  cn,
  ConfirmDialog,
  EmptyState,
  formatDateTime,
  formatTime,
  Hint,
  IconTile,
  PageHeader,
  Skeleton,
  StatusBadge,
  Textarea,
  toast,
  toPersianDigits,
} from '@tekma/ui';
import { CircleCheckBig, Headset, Lock, Paperclip, SearchX, Send } from 'lucide-react';
import Link from 'next/link';
import { createElement, useEffect, useRef, useState } from 'react';
import { isApiError } from '@/api/fetcher';
import { getGetTicketQueryKey, useCloseTicket, useGetTicket, useReplyTicket } from '@/api/generated/support/support';
import type { TicketDetail, TicketMessage } from '@/api/generated/model';
import { useCan } from '@/features/auth/session';
import { NoAccess } from '@/features/messages/no-access';
import { errorMessage } from '@/lib/errors';
import { ticketCategoryLabel, ticketStatusLabel } from '@/lib/labels';
import { ATTACH_ACCEPT, ATTACH_MAX, AttachmentChip, PendingChips, useAttachments } from './attachments';
import { CATEGORY_ICON } from './labels';

/** A ticket as a chat: the customer on the start side, support on the end side, a reply box below. */
export function TicketPage({ ticketId }: { ticketId: string }) {
  const { me, can } = useCan();
  const queryClient = useQueryClient();
  const [closing, setClosing] = useState(false);
  const q = useGetTicket(ticketId, { query: { refetchInterval: (query) => (query.state.data?.status === 'open' ? 4_000 : 30_000) } });
  const t = q.data;
  const close = useCloseTicket({
    mutation: {
      onSuccess: (d) => {
        queryClient.setQueryData(getGetTicketQueryKey(ticketId), d);
        void queryClient.invalidateQueries({ predicate: (x) => typeof x.queryKey[0] === 'string' && x.queryKey[0] === '/portal/v1/tickets' });
        toast.success('تیکت بسته شد.');
      },
    },
  });
  if (me && !can('support.use')) return <NoAccess />;

  if (q.error) {
    const missing = isApiError(q.error) && q.error.status === 404;
    return (
      <Card>
        <EmptyState
          icon={<SearchX />}
          tone="rose"
          title={missing ? 'این تیکت پیدا نشد' : errorMessage(q.error)}
          action={
            <Button asChild variant="secondary">
              <Link href="/support">همه تیکت‌ها</Link>
            </Button>
          }
        />
      </Card>
    );
  }

  const status = t ? ticketStatusLabel[t.status] : null;
  return (
    <>
      <PageHeader
        title={t ? t.subject : <Skeleton className="h-8 w-64" />}
        breadcrumbs={[{ label: 'خانه', href: '/' }, { label: 'پشتیبانی', href: '/support' }, { label: t ? `تیکت ${toPersianDigits(t.number)}` : '…' }]}
        subtitle={
          t && status ? (
            <span className="flex flex-wrap items-center gap-2">
              <StatusBadge tone={status.tone}>{status.label}</StatusBadge>
              <span className="inline-flex items-center gap-1.5">
                {createElement(CATEGORY_ICON[t.category], { className: 'size-3.5' })}
                {ticketCategoryLabel[t.category]}
              </span>
              <span>· {formatDateTime(t.createdAt)}</span>
            </span>
          ) : undefined
        }
        actions={
          t &&
          t.status !== 'closed' && (
            <Button variant="secondary" onClick={() => setClosing(true)}>
              <CircleCheckBig />
              بستن تیکت
            </Button>
          )
        }
      />

      <Card className="flex flex-col overflow-hidden">
        <div className="flex flex-col gap-5 bg-[color-mix(in_oklch,var(--muted),transparent_55%)] p-4 sm:p-6" aria-live="polite">
          {!t
            ? Array.from({ length: 3 }, (_, i) => <Skeleton key={i} className={cn('h-20 w-3/4 rounded-2xl', i % 2 && 'self-end')} />)
            : t.messages.map((m, i) => <Bubble key={m.id} message={m} first={i === 0 || t.messages[i - 1]!.author !== m.author} />)}
          {t?.status === 'open' && t.messages.at(-1)?.author === 'customer' && (
            <p className="flex items-center gap-2 self-end text-xs text-muted-foreground">
              <span className="flex gap-0.5" aria-hidden>
                <span className="size-1.5 animate-pulse rounded-full bg-muted-foreground" />
                <span className="size-1.5 animate-pulse rounded-full bg-muted-foreground [animation-delay:150ms]" />
                <span className="size-1.5 animate-pulse rounded-full bg-muted-foreground [animation-delay:300ms]" />
              </span>
              در انتظار پاسخ پشتیبانی
            </p>
          )}
        </div>
        {t && (t.status === 'closed' ? <ClosedNote /> : <Composer ticket={t} />)}
      </Card>

      <ConfirmDialog
        open={closing}
        onOpenChange={setClosing}
        title="بستن تیکت؟"
        description="اگر مشکل حل شده است تیکت را ببندید؛ برای موضوع تازه تیکت جدید بسازید."
        confirmLabel="بستن تیکت"
        onConfirm={() => close.mutateAsync({ ticketId })}
      />
    </>
  );
}

function Bubble({ message: m, first }: { message: TicketMessage; first: boolean }) {
  const mine = m.author === 'customer';
  return (
    <div className={cn('flex max-w-[min(42rem,92%)] items-end gap-2.5', mine ? 'self-start' : 'flex-row-reverse self-end')}>
      <span className="w-8 shrink-0">
        {first &&
          (mine ? (
            <Avatar name={m.authorName} size="sm" className="size-8" />
          ) : (
            <IconTile tone="indigo" size="sm" className="rounded-full">
              <Headset />
            </IconTile>
          ))}
      </span>
      <div className={cn('flex min-w-0 flex-col gap-1', mine ? 'items-start' : 'items-end')}>
        {first && <span className="px-1 text-xs text-muted-foreground">{m.authorName}</span>}
        <div
          className={cn(
            'flex flex-col gap-2.5 rounded-2xl px-4 py-3 shadow-card',
            mine ? 'rounded-es-md bg-primary text-primary-foreground' : 'rounded-ee-md border bg-card text-card-foreground',
          )}
        >
          <p dir="auto" className="text-sm leading-7 break-words whitespace-pre-wrap">
            {m.body}
          </p>
          {m.attachments.length > 0 && (
            <div className="flex flex-wrap gap-1.5">
              {m.attachments.map((a) => (
                <AttachmentChip key={a.id} file={a} inverted={mine} />
              ))}
            </div>
          )}
        </div>
        <Hint label={formatDateTime(m.createdAt)}>
          <time dateTime={m.createdAt} className="px-1 text-[0.6875rem] text-muted-foreground tabular-nums-fa">
            {formatTime(m.createdAt)}
          </time>
        </Hint>
      </div>
    </div>
  );
}

function ClosedNote() {
  return (
    <div className="flex flex-wrap items-center gap-3 border-t p-4 text-sm sm:px-6">
      <Lock className="size-4 text-muted-foreground" />
      <span className="text-muted-foreground">این تیکت بسته شده است.</span>
      <Button asChild variant="soft" size="sm" className="ms-auto">
        <Link href="/support">تیکت جدید</Link>
      </Button>
    </div>
  );
}

function Composer({ ticket }: { ticket: TicketDetail }) {
  const queryClient = useQueryClient();
  const [body, setBody] = useState('');
  const files = useAttachments();
  const input = useRef<HTMLInputElement>(null);
  const area = useRef<HTMLTextAreaElement>(null);
  const reply = useReplyTicket({
    mutation: {
      meta: { inlineErrors: true },
      onSuccess: (d) => {
        queryClient.setQueryData(getGetTicketQueryKey(ticket.id), d);
        void queryClient.invalidateQueries({ predicate: (x) => x.queryKey[0] === '/portal/v1/tickets' });
        setBody('');
        files.reset();
      },
    },
  });
  // Keep the newest message in view after sending.
  const count = ticket.messages.length;
  useEffect(() => {
    area.current?.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
  }, [count]);
  const canSend = body.trim().length > 0 && !files.uploading && !reply.isPending;
  const submit = () => canSend && reply.mutate({ ticketId: ticket.id, data: { body: body.trim(), ...(files.ids.length ? { attachmentIds: files.ids } : {}) } });

  return (
    <form
      className="flex flex-col gap-3 border-t bg-card p-3 sm:p-4"
      onSubmit={(e) => {
        e.preventDefault();
        submit();
      }}
    >
      <PendingChips items={files.items} onRemove={files.remove} />
      {reply.error && <p className="text-[0.8125rem] text-destructive">{errorMessage(reply.error)}</p>}
      <div className="flex items-end gap-2">
        <input
          ref={input}
          type="file"
          accept={ATTACH_ACCEPT}
          multiple
          className="sr-only"
          tabIndex={-1}
          onChange={(e) => {
            const chosen = Array.from(e.target.files ?? []);
            const ok = chosen.filter((f) => f.size <= ATTACH_MAX);
            if (ok.length < chosen.length) toast.error('حجم هر پیوست حداکثر ۱۰ مگابایت است.');
            files.add(ok);
            e.target.value = '';
          }}
        />
        <Hint label="پیوست">
          <Button type="button" variant="ghost" size="icon" aria-label="افزودن پیوست" onClick={() => input.current?.click()}>
            <Paperclip />
          </Button>
        </Hint>
        <Textarea
          ref={area}
          value={body}
          onChange={(e) => setBody(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) {
              e.preventDefault();
              submit();
            }
          }}
          rows={1}
          maxLength={5000}
          placeholder="پاسخ خود را بنویسید…"
          aria-label="پاسخ"
          className="max-h-48 min-h-11 flex-1 py-2.5"
        />
        <Button type="submit" size="icon" aria-label="ارسال پاسخ" disabled={!canSend} loading={reply.isPending}>
          <Send className="rtl:-scale-x-100" />
        </Button>
      </div>
    </form>
  );
}
