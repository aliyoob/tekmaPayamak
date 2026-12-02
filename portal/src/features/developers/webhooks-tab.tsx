'use client';

import { useQueryClient } from '@tanstack/react-query';
import {
  Badge,
  Button,
  Card,
  Checkbox,
  cn,
  ConfirmDialog,
  createColumnHelper,
  DataTable,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  EmptyState,
  Field,
  FormError,
  IconTile,
  Input,
  JalaliDate,
  Skeleton,
  StatusBadge,
  Switch,
  toast,
  toPersianDigits,
  useCursorPagination,
} from '@tekma/ui';
import { ChevronDown, History, MoreHorizontal, Pencil, Plus, RotateCw, Trash2, Webhook as WebhookIcon } from 'lucide-react';
import { useState } from 'react';
import { isApiError } from '@/api/fetcher';
import {
  getListWebhookDeliveriesQueryKey,
  getListWebhooksQueryKey,
  useCreateWebhook,
  useDeleteWebhook,
  useListWebhookDeliveries,
  useListWebhooks,
  useReplayWebhookDelivery,
  useUpdateWebhook,
} from '@/api/generated/developers/developers';
import type { Webhook, WebhookDelivery, WebhookEvent, WebhookList } from '@/api/generated/model';
import { errorMessage } from '@/lib/errors';
import { deliveryStatusLabel, eventLabel, EVENTS, httpTone } from './labels';
import { SecretDialog } from './shared';

export function WebhooksTab() {
  const list = useListWebhooks();
  const [editing, setEditing] = useState<Webhook | 'new' | null>(null);
  const [secret, setSecret] = useState<string | null>(null);
  const items = list.data?.items ?? [];
  return (
    <div className="flex flex-col gap-4">
      <Card className="flex items-center justify-between gap-3 p-4 sm:px-6">
        <div>
          <h2 className="text-[0.9375rem] font-bold">وب‌هوک‌ها</h2>
          <p className="text-xs text-muted-foreground">رویدادها با امضای HMAC به نشانی شما ارسال می‌شوند.</p>
        </div>
        <Button onClick={() => setEditing('new')}>
          <Plus />
          نشانی جدید
        </Button>
      </Card>
      {list.isPending ? (
        <Skeleton className="h-36 rounded-card" />
      ) : !items.length ? (
        <Card>
          <EmptyState
            icon={<WebhookIcon />}
            title="هنوز وب‌هوکی ندارید"
            description="وضعیت تحویل و پیام‌های دریافتی را لحظه‌ای بگیرید."
            action={
              <Button onClick={() => setEditing('new')}>
                <Plus />
                نشانی جدید
              </Button>
            }
          />
        </Card>
      ) : (
        items.map((w) => <WebhookCard key={w.id} webhook={w} onEdit={() => setEditing(w)} />)
      )}
      <WebhookDialog
        webhook={editing}
        onClose={() => setEditing(null)}
        onCreated={(s) => {
          setEditing(null);
          setSecret(s);
        }}
      />
      <SecretDialog secret={secret} title="کلید امضای وب‌هوک" onClose={() => setSecret(null)} />
    </div>
  );
}

function WebhookCard({ webhook: w, onEdit }: { webhook: Webhook; onEdit: () => void }) {
  const queryClient = useQueryClient();
  const key = getListWebhooksQueryKey();
  const [open, setOpen] = useState(false);
  const [removing, setRemoving] = useState(false);
  const toggle = useUpdateWebhook({
    mutation: {
      // Optimistic: the switch moves at once; rolled back on error.
      onMutate: async ({ webhookId, data }) => {
        await queryClient.cancelQueries({ queryKey: key });
        const before = queryClient.getQueryData<WebhookList>(key);
        if (before)
          queryClient.setQueryData<WebhookList>(key, { ...before, items: before.items.map((x) => (x.id === webhookId ? ({ ...x, ...data } as Webhook) : x)) });
        return { before };
      },
      onError: (_e, _v, ctx) => ctx?.before && queryClient.setQueryData(key, ctx.before),
      onSettled: () => queryClient.invalidateQueries({ queryKey: key }),
    },
  });
  const remove = useDeleteWebhook({
    mutation: {
      onSuccess: () => {
        toast.success('وب‌هوک حذف شد.');
        void queryClient.invalidateQueries({ queryKey: key });
      },
    },
  });
  return (
    <Card className="flex flex-col">
      <div className="flex flex-wrap items-start gap-3 p-4 sm:p-6">
        <IconTile tone={w.enabled ? 'indigo' : 'slate'} size="sm" className="mt-0.5">
          <WebhookIcon />
        </IconTile>
        <div className="flex min-w-0 flex-1 flex-col gap-1.5">
          <code dir="ltr" className="truncate text-start font-mono text-sm font-bold">
            {w.url}
          </code>
          {w.description && <p className="text-[0.8125rem] text-muted-foreground">{w.description}</p>}
          <div className="flex flex-wrap gap-1">
            {w.events.map((e) => (
              <Badge key={e} tone="indigo">
                {eventLabel[e] ?? e}
              </Badge>
            ))}
            <span className="ms-1 text-xs text-muted-foreground">
              <JalaliDate value={w.createdAt} format="date" />
            </span>
          </div>
        </div>
        <div className="flex items-center gap-2">
          <Switch
            checked={w.enabled}
            onCheckedChange={(enabled) => toggle.mutate({ webhookId: w.id, data: { enabled } })}
            aria-label={w.enabled ? 'غیرفعال کردن' : 'فعال کردن'}
          />
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant="ghost" size="icon-sm" aria-label="گزینه‌های وب‌هوک">
                <MoreHorizontal />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem onSelect={onEdit}>
                <Pencil />
                ویرایش
              </DropdownMenuItem>
              <DropdownMenuItem variant="destructive" onSelect={() => setRemoving(true)}>
                <Trash2 />
                حذف
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      </div>
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen((o) => !o)}
        className="flex items-center gap-2 border-t px-4 py-3 text-start text-sm font-medium outline-none hover:bg-muted/40 focus-visible:bg-muted/40 sm:px-6"
      >
        <History className="size-4 text-muted-foreground" />
        لاگ تحویل
        <ChevronDown className={cn('ms-auto size-4 text-muted-foreground transition-transform', open && 'rotate-180')} />
      </button>
      {open && <Deliveries webhookId={w.id} />}
      <ConfirmDialog
        open={removing}
        onOpenChange={setRemoving}
        tone="danger"
        title="حذف وب‌هوک؟"
        description="رویدادها دیگر به این نشانی ارسال نمی‌شوند."
        confirmLabel="حذف"
        onConfirm={() => remove.mutateAsync({ webhookId: w.id })}
      />
    </Card>
  );
}

const col = createColumnHelper<WebhookDelivery>();

function Deliveries({ webhookId }: { webhookId: string }) {
  const queryClient = useQueryClient();
  const pager = useCursorPagination();
  const params = { limit: 10, cursor: pager.cursor };
  const list = useListWebhookDeliveries(webhookId, params, {
    query: { placeholderData: (p) => p, refetchInterval: (q) => (q.state.data?.items.some((d) => d.status === 'pending') ? 2_000 : false) },
  });
  const replay = useReplayWebhookDelivery({
    mutation: {
      onSuccess: () => {
        toast.success('دوباره ارسال شد.');
        void queryClient.invalidateQueries({ queryKey: getListWebhookDeliveriesQueryKey(webhookId) });
      },
    },
  });
  const columns = [
    col.accessor('event', { header: 'رویداد', cell: (c) => eventLabel[c.getValue()] ?? c.getValue(), meta: { mobileTitle: true } }),
    col.accessor('status', {
      header: 'وضعیت',
      cell: (c) => {
        const l = deliveryStatusLabel[c.getValue()];
        return <StatusBadge tone={l.tone}>{l.label}</StatusBadge>;
      },
    }),
    col.accessor('responseStatus', {
      header: 'پاسخ',
      cell: (c) =>
        c.getValue() ? (
          <StatusBadge tone={httpTone(c.getValue())} dot={false} className="font-mono">
            {toPersianDigits(c.getValue()!)}
          </StatusBadge>
        ) : (
          <span className="text-muted-foreground">—</span>
        ),
    }),
    col.accessor('attempts', {
      header: 'تلاش',
      cell: (c) => <span className="tabular-nums-fa">{toPersianDigits(c.getValue())}</span>,
      meta: { hideOnMobile: true },
    }),
    col.accessor('createdAt', { header: 'زمان', cell: (c) => <JalaliDate value={c.getValue()} format="datetime" className="text-muted-foreground" /> }),
    col.display({
      id: 'replay',
      header: '',
      cell: (c) => (
        <Button
          variant="ghost"
          size="sm"
          disabled={c.row.original.status === 'pending' || replay.isPending}
          onClick={() => replay.mutate({ deliveryId: c.row.original.id })}
        >
          <RotateCw />
          ارسال دوباره
        </Button>
      ),
      meta: { className: 'text-end' },
    }),
  ];
  return (
    <div className="animate-fade-up border-t p-4 sm:px-6">
      <DataTable
        columns={columns}
        data={list.data?.items}
        loading={list.isPending}
        skeletonRows={3}
        getRowId={(d) => d.id}
        caption="لاگ تحویل"
        pagination={{ ...pager, nextCursor: list.data?.nextCursor }}
        empty={<EmptyState size="compact" icon={<History />} title="هنوز رویدادی ارسال نشده است" />}
      />
    </div>
  );
}

function WebhookDialog({ webhook, onClose, onCreated }: { webhook: Webhook | 'new' | null; onClose: () => void; onCreated: (s: string) => void }) {
  return (
    <Dialog open={!!webhook} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-lg">
        {webhook && <WebhookForm key={webhook === 'new' ? 'new' : webhook.id} webhook={webhook} onClose={onClose} onCreated={onCreated} />}
      </DialogContent>
    </Dialog>
  );
}

function WebhookForm({ webhook, onClose, onCreated }: { webhook: Webhook | 'new'; onClose: () => void; onCreated: (s: string) => void }) {
  const isNew = webhook === 'new';
  const queryClient = useQueryClient();
  const [url, setUrl] = useState(isNew ? 'https://' : webhook.url);
  const [events, setEvents] = useState<WebhookEvent[]>(isNew ? ['message.status_changed'] : webhook.events);
  const [description, setDescription] = useState(isNew ? '' : (webhook.description ?? ''));
  const [urlError, setUrlError] = useState<string | null>(null);
  const [submitted, setSubmitted] = useState(false);
  const refresh = () => queryClient.invalidateQueries({ queryKey: getListWebhooksQueryKey() });
  const onError = (e: unknown) => {
    if (isApiError(e) && e.code === 'invalid_url') setUrlError(errorMessage(e));
  };
  const create = useCreateWebhook({
    mutation: {
      meta: { inlineErrors: true },
      onSuccess: (r) => {
        void refresh();
        onCreated(r.secret);
      },
      onError,
    },
  });
  const update = useUpdateWebhook({
    mutation: {
      meta: { inlineErrors: true },
      onSuccess: () => {
        toast.success('وب‌هوک به‌روز شد.');
        void refresh();
        onClose();
      },
      onError,
    },
  });
  const error = create.error ?? update.error;
  const formError = error && !urlError ? errorMessage(error) : null;
  const localUrlError = submitted && !/^https:\/\/[^\s/$.?#].[^\s]*$/i.test(url.trim()) ? 'نشانی کامل https وارد کنید.' : null;

  return (
    <form
      noValidate
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault();
        setSubmitted(true);
        setUrlError(null);
        if (!/^https:\/\/[^\s/$.?#].[^\s]*$/i.test(url.trim()) || !events.length) return;
        const desc = description.trim();
        if (isNew) create.mutate({ data: { url: url.trim(), events, ...(desc ? { description: desc } : {}) } });
        else update.mutate({ webhookId: webhook.id, data: { url: url.trim(), events, description: desc || null } });
      }}
    >
      <DialogHeader>
        <DialogTitle>{isNew ? 'وب‌هوک جدید' : 'ویرایش وب‌هوک'}</DialogTitle>
        <DialogDescription>نشانی باید https و در دسترس عموم باشد.</DialogDescription>
      </DialogHeader>
      <Field label="نشانی" error={localUrlError ?? urlError}>
        <Input
          dir="ltr"
          inputMode="url"
          value={url}
          onChange={(e) => setUrl(e.target.value)}
          placeholder="https://example.com/sms/status"
          className="font-mono text-[0.8125rem]"
        />
      </Field>
      <fieldset className="flex flex-col gap-2">
        <legend className="mb-2 text-sm font-medium">رویدادها</legend>
        {EVENTS.map((ev) => {
          const on = events.includes(ev.value);
          return (
            <label
              key={ev.value}
              className={cn(
                'flex cursor-pointer items-center gap-3 rounded-xl border px-3 py-2.5 transition-colors',
                on ? 'border-primary/50 bg-primary-soft/50' : 'hover:bg-muted',
              )}
            >
              <Checkbox checked={on} onCheckedChange={(v) => setEvents(v === true ? [...events, ev.value] : events.filter((x) => x !== ev.value))} />
              <span className="flex flex-col">
                <span className="text-sm font-medium">{ev.label}</span>
                <span className="text-xs text-muted-foreground">{ev.hint}</span>
              </span>
              <code dir="ltr" className="ms-auto font-mono text-[0.6875rem] text-muted-foreground">
                {ev.value}
              </code>
            </label>
          );
        })}
        {submitted && !events.length && <p className="text-[0.8125rem] text-destructive">دست‌کم یک رویداد انتخاب کنید.</p>}
      </fieldset>
      <Field label="توضیح">
        <Input value={description} onChange={(e) => setDescription(e.target.value)} maxLength={500} placeholder="اختیاری" />
      </Field>
      <FormError>{formError}</FormError>
      <DialogFooter>
        <Button type="button" variant="secondary" onClick={onClose}>
          انصراف
        </Button>
        <Button type="submit" loading={create.isPending || update.isPending}>
          {isNew ? 'افزودن' : 'ذخیره'}
        </Button>
      </DialogFooter>
    </form>
  );
}
