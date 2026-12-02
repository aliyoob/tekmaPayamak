'use client';

import { useQueryClient } from '@tanstack/react-query';
import { ArrowLeftRightIcon, SendIcon } from 'lucide-react';
import { useId, useState } from 'react';
import { toast } from 'sonner';
import {
  getGetSupportTicketQueryKey,
  getListSupportTicketsQueryKey,
  useGetSupportTicket,
  useReplySupportTicket,
  useSetSupportTicketStatus,
} from '@/api/support/tickets/tickets';
import type { TicketDetail, TicketMessage, TicketStatus } from '@/api/support/model';
import { isApiError } from '@/api/fetcher';
import { ErrorAlert, QueryError, RequirePermission } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { DateTime, DetailItem, Num } from '@/components/common/values';
import { TenantName } from '@/components/forms/tenant-picker';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Field, FieldDescription, FieldError, FieldLabel } from '@/components/ui/field';
import { Skeleton } from '@/components/ui/skeleton';
import { Spinner } from '@/components/ui/spinner';
import { Textarea } from '@/components/ui/textarea';
import { useNow } from '@/hooks/use-now';
import { errorMessage } from '@/lib/errors';
import { toPersianDigits } from '@/lib/format';
import { ticketCategoryLabel, ticketStatusHint, ticketStatusLabel } from '@/lib/labels-support';
import { cn } from '@/lib/utils';
import { AttachmentList, AttachmentPicker, useAttachmentUploads } from './attachments';
import { TicketStatusBadge, ticketNumber, WaitingTime } from './common';

const MAX_BODY = 5000;

function MessageBubble({ m }: { m: TicketMessage }) {
  const staff = m.author === 'staff';
  return (
    <li className={cn('flex max-w-[90%] flex-col gap-1 sm:max-w-[80%]', staff ? 'items-end self-end' : 'items-start self-start')}>
      <div className="flex flex-wrap items-center gap-2 px-1 text-xs text-muted-foreground">
        <span className="font-medium text-foreground">{m.authorName}</span>
        <Badge variant={staff ? 'default' : 'secondary'} className="h-4 px-1.5 text-[10px] font-normal">
          {staff ? 'پشتیبانی' : 'مشتری'}
        </Badge>
        <DateTime value={m.createdAt} />
      </div>
      <div
        className={cn(
          'flex w-full flex-col gap-2 rounded-2xl border px-4 py-3',
          staff ? 'rounded-se-sm border-primary/20 bg-primary/8' : 'rounded-ss-sm bg-muted/60',
        )}
      >
        <p dir="auto" className="text-sm leading-7 whitespace-pre-wrap [overflow-wrap:anywhere]">
          {m.body}
        </p>
        <AttachmentList files={m.attachments} />
      </div>
    </li>
  );
}

function ReplyForm({ ticket }: { ticket: TicketDetail }) {
  const queryClient = useQueryClient();
  const bodyId = useId();
  const [body, setBody] = useState('');
  const [touched, setTouched] = useState(false);
  const uploads = useAttachmentUploads();
  const reply = useReplySupportTicket({ mutation: { meta: { inlineErrors: true } } });
  const bodyError = body.trim().length === 0 ? 'متن پاسخ را بنویسید.' : body.length > MAX_BODY ? 'متن پاسخ حداکثر ۵۰۰۰ نویسه است.' : null;
  const failedUploads = uploads.items.some((i) => i.status === 'error');

  return (
    <form
      noValidate
      className="flex flex-col gap-3"
      onSubmit={(e) => {
        e.preventDefault();
        setTouched(true);
        if (bodyError || uploads.uploading) return;
        reply.mutate(
          { ticketId: ticket.id, data: { body: body.trim(), ...(uploads.ids.length ? { attachmentIds: uploads.ids } : {}) } },
          {
            onSuccess: (t) => {
              queryClient.setQueryData(getGetSupportTicketQueryKey(t.id), t);
              void queryClient.invalidateQueries({ queryKey: getListSupportTicketsQueryKey() });
              toast.success('پاسخ ارسال شد و به مشتری اطلاع داده شد.');
              setBody('');
              setTouched(false);
              uploads.clear();
            },
          },
        );
      }}
    >
      {ticket.status === 'closed' && (
        <Alert>
          <AlertDescription>این تیکت بسته است؛ ارسال پاسخ آن را دوباره به «{ticketStatusLabel.answered}» برمی‌گرداند.</AlertDescription>
        </Alert>
      )}
      <Field data-invalid={touched && !!bodyError}>
        <FieldLabel htmlFor={bodyId}>پاسخ به مشتری</FieldLabel>
        <Textarea
          id={bodyId}
          rows={5}
          value={body}
          maxLength={MAX_BODY}
          aria-invalid={touched && !!bodyError}
          onChange={(e) => setBody(e.target.value)}
          placeholder="پاسخ خود را بنویسید…"
        />
        {touched && bodyError ? (
          <FieldError>{bodyError}</FieldError>
        ) : (
          <FieldDescription>
            مشتری پاسخ را با نام «پشتیبانی تکما» می‌بیند و اعلان می‌گیرد · {toPersianDigits(body.length)} از {toPersianDigits(MAX_BODY)}
          </FieldDescription>
        )}
      </Field>
      <AttachmentPicker uploads={uploads} disabled={reply.isPending} />
      {reply.error ? <ErrorAlert error={reply.error} /> : null}
      <div className="flex flex-wrap items-center gap-2">
        <Button type="submit" disabled={reply.isPending || uploads.uploading}>
          {reply.isPending ? <Spinner /> : <SendIcon className="rtl:-scale-x-100" />}
          ارسال پاسخ
        </Button>
        {uploads.uploading && <span className="text-xs text-muted-foreground">منتظر پایان بارگذاری پیوست‌ها…</span>}
        {failedUploads && !uploads.uploading && <span className="text-xs text-destructive">پیوست‌های ناموفق ارسال نمی‌شوند.</span>}
      </div>
    </form>
  );
}

function StatusMenu({ ticket }: { ticket: TicketDetail }) {
  const queryClient = useQueryClient();
  const set = useSetSupportTicketStatus({
    mutation: {
      meta: { inlineErrors: true },
      onSuccess: (t) => {
        queryClient.setQueryData(getGetSupportTicketQueryKey(t.id), t);
        void queryClient.invalidateQueries({ queryKey: getListSupportTicketsQueryKey() });
        toast.success(`وضعیت تیکت «${ticketStatusLabel[t.status]}» شد.`);
      },
      onError: (e) => toast.error(errorMessage(e)),
    },
  });
  const targets = (['open', 'answered', 'closed'] as TicketStatus[]).filter((s) => s !== ticket.status);
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" disabled={set.isPending}>
          {set.isPending ? <Spinner /> : <ArrowLeftRightIcon />} تغییر وضعیت
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-72">
        <DropdownMenuLabel>وضعیت فعلی: {ticketStatusLabel[ticket.status]}</DropdownMenuLabel>
        <DropdownMenuSeparator />
        {targets.map((s) => (
          <DropdownMenuItem key={s} onSelect={() => set.mutate({ ticketId: ticket.id, data: { status: s } })} className="flex-col items-start gap-0.5">
            <span>{s === 'closed' ? 'بستن تیکت' : s === 'open' ? 'بازگرداندن به صف (در انتظار پاسخ ما)' : 'علامت «پاسخ داده‌شده»'}</span>
            <span className="text-xs text-muted-foreground">{ticketStatusHint[s]}</span>
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function TicketBody({ ticket: t }: { ticket: TicketDetail }) {
  const now = useNow();
  return (
    <>
      <PageHeader
        breadcrumbs={[{ label: 'تیکت‌های مشتریان', href: '/tickets' }, { label: `تیکت ${ticketNumber(t.number)}` }]}
        title={
          <span className="flex flex-wrap items-baseline gap-2">
            <span className="text-muted-foreground tabular-nums">{ticketNumber(t.number)}</span>
            <span dir="auto">{t.subject}</span>
          </span>
        }
        meta={
          <>
            <TicketStatusBadge status={t.status} />
            <Badge variant="outline" className="font-normal">
              {ticketCategoryLabel[t.category]}
            </Badge>
            {t.status === 'open' && <WaitingTime since={t.lastMessageAt} now={now} label="در انتظار پاسخ ما" />}
          </>
        }
        actions={<StatusMenu ticket={t} />}
      />
      <div className="grid items-start gap-4 lg:grid-cols-3">
        <div className="flex flex-col gap-4 lg:col-span-2">
          <Card>
            <CardHeader>
              <CardTitle className="text-base">گفت‌وگو</CardTitle>
              <CardDescription>پیام‌های مشتری در سمت راست و پاسخ‌های پشتیبانی در سمت چپ، به ترتیب زمان.</CardDescription>
            </CardHeader>
            <CardContent>
              <ol className="flex flex-col gap-5" aria-label="پیام‌های تیکت">
                {t.messages.map((m) => (
                  <MessageBubble key={m.id} m={m} />
                ))}
              </ol>
            </CardContent>
          </Card>
          <Card>
            <CardContent>
              <ReplyForm ticket={t} />
            </CardContent>
          </Card>
        </div>
        <Card>
          <CardHeader>
            <CardTitle className="text-base">مشخصات تیکت</CardTitle>
          </CardHeader>
          <CardContent>
            <dl className="grid grid-cols-1 gap-4">
              <DetailItem label="مشتری">
                <TenantName id={t.tenantId} />
              </DetailItem>
              <DetailItem label="دسته">{ticketCategoryLabel[t.category]}</DetailItem>
              <DetailItem label="ایجاد">
                <DateTime value={t.createdAt} />
              </DetailItem>
              <DetailItem label="آخرین پیام">
                <DateTime value={t.lastMessageAt} />
              </DetailItem>
              <DetailItem label="تعداد پیام‌ها">
                <Num value={t.messages.length} />
              </DetailItem>
            </dl>
          </CardContent>
        </Card>
      </div>
    </>
  );
}

export function TicketDetailPage({ ticketId }: { ticketId: string }) {
  const q = useGetSupportTicket(ticketId);
  return (
    <RequirePermission permission="support.manage">
      {q.isPending ? (
        <div className="flex flex-col gap-4">
          <Skeleton className="h-10 w-72" />
          <div className="grid gap-4 lg:grid-cols-3">
            <Skeleton className="h-96 w-full lg:col-span-2" />
            <Skeleton className="h-64 w-full" />
          </div>
        </div>
      ) : q.error ? (
        <QueryError error={q.error} onRetry={isApiError(q.error) && q.error.status === 404 ? undefined : () => void q.refetch()} />
      ) : (
        <TicketBody ticket={q.data} />
      )}
    </RequirePermission>
  );
}
