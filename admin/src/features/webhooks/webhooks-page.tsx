'use client';

import { zodResolver } from '@hookform/resolvers/zod';
import { keepPreviousData, useQueryClient } from '@tanstack/react-query';
import { ChevronDownIcon, KeyRoundIcon, PencilIcon, PlusIcon, RepeatIcon, Trash2Icon, XIcon } from 'lucide-react';
import Link from 'next/link';
import { usePathname, useRouter, useSearchParams } from 'next/navigation';
import { Fragment, useId, useState } from 'react';
import { Controller, useForm } from 'react-hook-form';
import { toast } from 'sonner';
import { z } from 'zod';
import type { WebhookDelivery, WebhookDeliveryStatus, WebhookEndpoint, WebhookEndpointUpdate, WebhookEvent } from '@/api/messaging/model';
import {
  getGetWebhookEndpointQueryKey,
  getListWebhookDeliveriesQueryKey,
  getListWebhookEndpointsQueryKey,
  useCreateWebhookEndpoint,
  useDeleteWebhookEndpoint,
  useGetWebhookEndpoint,
  useListWebhookDeliveries,
  useListWebhookEndpoints,
  useReplayWebhookDelivery,
  useRotateWebhookSecret,
  useUpdateWebhookEndpoint,
} from '@/api/messaging/webhooks/webhooks';
import { ConfirmDialog, OneTimeSecretDialog } from '@/components/common/dialogs';
import { EmptyState, ErrorAlert, NoAccess, QueryError } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { DateTime, DetailGrid, DetailItem, Mono, Num, StatusBadge } from '@/components/common/values';
import { CursorPager, useCursorPagination } from '@/components/data-table/data-table';
import { FormField } from '@/components/forms/form-field';
import { TenantName, TenantPicker } from '@/components/forms/tenant-picker';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { FieldGroup } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Skeleton } from '@/components/ui/skeleton';
import { Spinner } from '@/components/ui/spinner';
import { Switch } from '@/components/ui/switch';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Textarea } from '@/components/ui/textarea';
import { useCan } from '@/features/auth/session';
import { TenantFilter } from '@/features/messages/common';
import { useUrlFilters } from '@/hooks/use-url-filters';
import { applyFieldErrors } from '@/lib/errors';
import { shortId, toPersianDigits } from '@/lib/format';
import { optionsOf } from '@/lib/labels';
import { webhookDeliveryStatusLabel, webhookDeliveryStatusTone, webhookEventLabel } from '@/lib/labels-messaging';
import { buildPatch } from '@/lib/patch';
import { cn } from '@/lib/utils';

const EVENTS = optionsOf(webhookEventLabel);

const endpointSchema = z.object({
  tenantId: z.string().min(1, 'مشتری را انتخاب کنید.'),
  url: z
    .string()
    .trim()
    .min(1, 'نشانی را وارد کنید.')
    .max(2000, 'حداکثر ۲۰۰۰ نویسه.')
    .refine((v) => {
      try {
        return new URL(v).protocol === 'https:';
      } catch {
        return false;
      }
    }, 'نشانی کامل با https وارد کنید، مثلاً https://example.ir/hooks/sms'),
  events: z.array(z.enum(['message.status_changed', 'inbound.received'])).min(1, 'دست‌کم یک رویداد انتخاب کنید.'),
  description: z.string().max(500, 'حداکثر ۵۰۰ حرف.'),
  enabled: z.boolean(),
});
type EndpointInput = z.input<typeof endpointSchema>;
type EndpointValues = z.output<typeof endpointSchema>;
const FIELDS = ['tenantId', 'url', 'events', 'description', 'enabled'];

/** Create (no `endpoint`) or edit a webhook endpoint. `onCreated` receives the one-time secret. */
function EndpointForm({
  endpoint,
  tenantId,
  onDone,
  onCreated,
}: {
  endpoint?: WebhookEndpoint;
  tenantId?: string;
  onDone: () => void;
  onCreated: (secret: string) => void;
}) {
  const queryClient = useQueryClient();
  const form = useForm<EndpointInput, unknown, EndpointValues>({
    resolver: zodResolver(endpointSchema),
    defaultValues: {
      tenantId: endpoint?.tenantId ?? tenantId ?? '',
      url: endpoint?.url ?? '',
      events: endpoint?.events ?? ['message.status_changed'],
      description: endpoint?.description ?? '',
      enabled: endpoint?.enabled ?? true,
    },
  });
  const create = useCreateWebhookEndpoint({ mutation: { meta: { inlineErrors: true } } });
  const update = useUpdateWebhookEndpoint({ mutation: { meta: { inlineErrors: true } } });
  const mutation = endpoint ? update : create;
  const [unmatched, setUnmatched] = useState<ReturnType<typeof applyFieldErrors>>([]);
  const p = useId();
  const e = form.formState.errors;
  const { dirtyFields } = form.formState;

  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: getListWebhookEndpointsQueryKey() });
    if (endpoint) void queryClient.invalidateQueries({ queryKey: getGetWebhookEndpointQueryKey(endpoint.id) });
  };
  const onError = (err: unknown) => {
    const rest = applyFieldErrors(err, form.setError, { fields: FIELDS });
    // Domain codes without errors[] belong to one field.
    const code = (err as { code?: string }).code;
    if (code === 'invalid_url') form.setError('url', { type: 'server', message: 'نشانی وب‌هوک باید یک نشانی کامل https و عمومی باشد.' });
    if (code === 'invalid_events') form.setError('events', { type: 'server', message: 'دست‌کم یک رویداد معتبر انتخاب کنید.' });
    setUnmatched(rest);
  };

  const submit = form.handleSubmit((v) => {
    if (endpoint) {
      const patch = buildPatch(v, dirtyFields, { transform: { description: (d: string) => d.trim() } }) as WebhookEndpointUpdate;
      delete (patch as Record<string, unknown>).tenantId;
      // Clearing the description: the spec has no null here, so send an empty string.
      if (dirtyFields.description && !v.description.trim()) patch.description = '';
      if (!Object.keys(patch).length) return onDone();
      update.mutate(
        { endpointId: endpoint.id, data: patch },
        {
          onSuccess: () => {
            refresh();
            toast.success('وب‌هوک به‌روز شد.');
            onDone();
          },
          onError,
        },
      );
    } else {
      create.mutate(
        {
          data: {
            tenantId: v.tenantId,
            url: v.url,
            events: v.events,
            enabled: v.enabled,
            ...(v.description.trim() ? { description: v.description.trim() } : {}),
          },
        },
        {
          onSuccess: (res) => {
            refresh();
            onDone();
            onCreated(res.secret);
          },
          onError,
        },
      );
    }
  });

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <FieldGroup className="flex flex-col gap-4">
        {!endpoint && (
          <Controller
            control={form.control}
            name="tenantId"
            render={({ field }) => (
              <FormField label="مشتری" htmlFor={`${p}-tenant`} error={e.tenantId} required>
                <TenantPicker id={`${p}-tenant`} value={field.value} onChange={(v) => field.onChange(v ?? '')} invalid={!!e.tenantId} />
              </FormField>
            )}
          />
        )}
        <FormField
          label="نشانی (URL)"
          htmlFor={`${p}-url`}
          error={e.url}
          required
          description="فقط https و میزبان عمومی (نشانی‌های داخلی شبکه پذیرفته نمی‌شوند)."
        >
          <Input id={`${p}-url`} dir="ltr" inputMode="url" placeholder="https://example.ir/webhooks/sms" aria-invalid={!!e.url} {...form.register('url')} />
        </FormField>
        <Controller
          control={form.control}
          name="events"
          render={({ field }) => (
            <fieldset className="flex flex-col gap-2" aria-invalid={!!e.events}>
              <legend className="mb-1 text-sm font-medium">
                رویدادها
                <span className="text-destructive" aria-hidden>
                  *
                </span>
              </legend>
              {EVENTS.map((o) => {
                const id = `${p}-ev-${o.value}`;
                const checked = field.value.includes(o.value);
                return (
                  <div key={o.value} className="flex items-center gap-2">
                    <Checkbox
                      id={id}
                      checked={checked}
                      onCheckedChange={(c) => field.onChange(c ? [...field.value, o.value] : field.value.filter((x: WebhookEvent) => x !== o.value))}
                    />
                    <Label htmlFor={id} className="font-normal">
                      {o.label} <Mono className="text-xs text-muted-foreground">{o.value}</Mono>
                    </Label>
                  </div>
                );
              })}
              {e.events && (
                <p role="alert" className="text-sm text-destructive">
                  {e.events.message}
                </p>
              )}
            </fieldset>
          )}
        />
        <FormField label="توضیح" htmlFor={`${p}-desc`} error={e.description}>
          <Textarea id={`${p}-desc`} rows={2} aria-invalid={!!e.description} {...form.register('description')} />
        </FormField>
        <Controller
          control={form.control}
          name="enabled"
          render={({ field }) => (
            <FormField
              label="فعال"
              htmlFor={`${p}-enabled`}
              orientation="horizontal"
              className="rounded-lg border p-3"
              description="غیرفعال: رویدادهای تازه برای این نشانی فرستاده نمی‌شوند."
            >
              <Switch id={`${p}-enabled`} checked={field.value} onCheckedChange={field.onChange} />
            </FormField>
          )}
        />
      </FieldGroup>
      {mutation.error ? <ErrorAlert error={mutation.error} extraErrors={unmatched} /> : null}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          انصراف
        </Button>
        <Button type="submit" disabled={mutation.isPending}>
          {mutation.isPending && <Spinner />}
          {endpoint ? 'ذخیره تغییرات' : 'ایجاد وب‌هوک'}
        </Button>
      </DialogFooter>
    </form>
  );
}

const SECRET_HELP = (
  <p className="text-xs text-muted-foreground">
    امضای هر ارسال در سرآیند <Mono>webhook-signature</Mono> با قالب <Mono>v1,&lt;base64 HMAC-SHA256&gt;</Mono> روی <Mono>id.timestamp.body</Mono> است (استاندارد
    Standard Webhooks). این مقدار را در اختیار مشتری بگذارید.
  </p>
);

/** Webhook endpoints, optionally of one tenant (tenant page tab). */
export function WebhookEndpointsPanel({ tenantId: fixedTenantId }: { tenantId?: string }) {
  const { can } = useCan();
  const queryClient = useQueryClient();
  const filters = useUrlFilters(['tenantId'] as const);
  const tenantId = fixedTenantId ?? filters.get('tenantId');
  const pager = useCursorPagination(tenantId);
  const q = useListWebhookEndpoints({ ...(tenantId ? { tenantId } : {}), cursor: pager.cursor, limit: 50 }, { query: { placeholderData: keepPreviousData } });
  const rotate = useRotateWebhookSecret({ mutation: { meta: { inlineErrors: true } } });
  const remove = useDeleteWebhookEndpoint({ mutation: { meta: { inlineErrors: true } } });
  const [editing, setEditing] = useState<WebhookEndpoint | 'new' | null>(null);
  const [rotating, setRotating] = useState<WebhookEndpoint | null>(null);
  const [removing, setRemoving] = useState<WebhookEndpoint | null>(null);
  const [secret, setSecret] = useState<{ title: string; value: string } | null>(null);
  const write = can('tenants.write');

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        {!fixedTenantId ? (
          <div role="search" aria-label="فیلتر وب‌هوک‌ها">
            <TenantFilter value={tenantId} onChange={(v) => filters.set({ tenantId: v })} />
          </div>
        ) : (
          <span />
        )}
        {write && (
          <Button onClick={() => setEditing('new')}>
            <PlusIcon /> وب‌هوک جدید
          </Button>
        )}
      </div>
      {q.error ? (
        <QueryError error={q.error} onRetry={() => void q.refetch()} />
      ) : (
        <div className="overflow-hidden rounded-xl border bg-card">
          <Table>
            <caption className="sr-only">وب‌هوک‌های مشتریان</caption>
            <TableHeader>
              <TableRow className="bg-muted/40 hover:bg-muted/40">
                <TableHead>نشانی</TableHead>
                {!fixedTenantId && <TableHead className="hidden md:table-cell">مشتری</TableHead>}
                <TableHead className="hidden sm:table-cell">رویدادها</TableHead>
                <TableHead>وضعیت</TableHead>
                <TableHead>
                  <span className="sr-only">عملیات</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {q.isPending
                ? Array.from({ length: 4 }, (_, i) => (
                    <TableRow key={i} aria-hidden>
                      <TableCell colSpan={5}>
                        <Skeleton className="h-4 w-full" />
                      </TableCell>
                    </TableRow>
                  ))
                : q.data?.items.map((ep) => (
                    <TableRow key={ep.id} className={ep.enabled ? undefined : 'opacity-70'}>
                      <TableCell className="max-w-80 whitespace-normal">
                        <div className="flex flex-col gap-0.5">
                          <Mono className="text-sm">{ep.url}</Mono>
                          {ep.description && <span className="text-xs text-muted-foreground">{ep.description}</span>}
                          <Link href={`/webhooks?tab=deliveries&endpointId=${ep.id}`} className="text-xs text-primary hover:underline">
                            ارسال‌های این وب‌هوک
                          </Link>
                        </div>
                      </TableCell>
                      {!fixedTenantId && (
                        <TableCell className="hidden md:table-cell">
                          <TenantName id={ep.tenantId} />
                        </TableCell>
                      )}
                      <TableCell className="hidden whitespace-normal sm:table-cell">
                        <ul className="flex flex-col gap-0.5 text-sm">
                          {ep.events.map((ev) => (
                            <li key={ev}>{webhookEventLabel[ev]}</li>
                          ))}
                        </ul>
                      </TableCell>
                      <TableCell>
                        <StatusBadge tone={ep.enabled ? 'success' : 'neutral'}>{ep.enabled ? 'فعال' : 'غیرفعال'}</StatusBadge>
                      </TableCell>
                      <TableCell className="text-end">
                        {write && (
                          <div className="flex justify-end gap-1">
                            <Button variant="ghost" size="icon-sm" aria-label={`ویرایش ${ep.url}`} onClick={() => setEditing(ep)}>
                              <PencilIcon />
                            </Button>
                            <Button variant="ghost" size="icon-sm" aria-label={`تعویض کلید امضای ${ep.url}`} onClick={() => setRotating(ep)}>
                              <KeyRoundIcon />
                            </Button>
                            <Button variant="ghost" size="icon-sm" aria-label={`حذف ${ep.url}`} onClick={() => setRemoving(ep)}>
                              <Trash2Icon />
                            </Button>
                          </div>
                        )}
                      </TableCell>
                    </TableRow>
                  ))}
            </TableBody>
          </Table>
        </div>
      )}
      {!q.isPending && !q.error && q.data?.items.length === 0 && (
        <EmptyState title="وب‌هوکی تعریف نشده است" description="مشتری با وب‌هوک، وضعیت پیام‌ها و پیام‌های دریافتی را بی‌درنگ دریافت می‌کند." />
      )}
      <CursorPager
        page={pager.page}
        hasPrev={pager.hasPrev}
        nextCursor={q.data?.nextCursor}
        onPrev={pager.prev}
        onNext={pager.next}
        isFetching={q.isFetching}
      />

      <Dialog open={!!editing} onOpenChange={(o) => !o && setEditing(null)}>
        <DialogContent className="max-h-[90svh] overflow-y-auto sm:max-w-xl">
          <DialogHeader>
            <DialogTitle>{editing === 'new' ? 'وب‌هوک جدید' : 'ویرایش وب‌هوک'}</DialogTitle>
            <DialogDescription>ارسال‌های ناموفق تا ۷۲ ساعت دوباره تلاش می‌شوند.</DialogDescription>
          </DialogHeader>
          {editing && (
            <EndpointForm
              endpoint={editing === 'new' ? undefined : editing}
              tenantId={fixedTenantId ?? (tenantId || undefined)}
              onDone={() => setEditing(null)}
              onCreated={(value) => setSecret({ title: 'کلید امضای وب‌هوک', value })}
            />
          )}
        </DialogContent>
      </Dialog>
      <ConfirmDialog
        open={!!rotating}
        onOpenChange={(o) => {
          if (!o) {
            setRotating(null);
            rotate.reset();
          }
        }}
        title="تعویض کلید امضا"
        description={
          rotating ? (
            <p>
              کلید فعلی <Mono>{rotating.url}</Mono> بی‌درنگ باطل می‌شود و ارسال‌های بعدی با کلید تازه امضا می‌شوند. کلید تازه را باید به مشتری بدهید.
            </p>
          ) : undefined
        }
        confirmLabel="تعویض کلید"
        destructive
        pending={rotate.isPending}
        error={rotate.error}
        onConfirm={() =>
          rotating &&
          rotate.mutate(
            { endpointId: rotating.id },
            {
              onSuccess: (res) => {
                setRotating(null);
                setSecret({ title: 'کلید امضای تازه', value: res.secret });
              },
            },
          )
        }
      />
      <ConfirmDialog
        open={!!removing}
        onOpenChange={(o) => {
          if (!o) {
            setRemoving(null);
            remove.reset();
          }
        }}
        title="حذف وب‌هوک"
        description={
          removing ? (
            <p>
              ارسال‌های در انتظار به <Mono>{removing.url}</Mono> رها می‌شوند؛ تاریخچه ارسال‌ها باقی می‌ماند.
            </p>
          ) : undefined
        }
        confirmLabel="حذف"
        destructive
        pending={remove.isPending}
        error={remove.error}
        onConfirm={() =>
          removing &&
          remove.mutate(
            { endpointId: removing.id },
            {
              onSuccess: () => {
                void queryClient.invalidateQueries({ queryKey: getListWebhookEndpointsQueryKey() });
                void queryClient.invalidateQueries({ queryKey: getListWebhookDeliveriesQueryKey() });
                toast.success('وب‌هوک حذف شد.');
                setRemoving(null);
              },
            },
          )
        }
      />
      <OneTimeSecretDialog
        open={!!secret}
        onClose={() => setSecret(null)}
        title={secret?.title ?? ''}
        secret={secret?.value ?? ''}
        description="با این کلید، مشتری امضای هر ارسال را بررسی می‌کند."
        details={SECRET_HELP}
      />
    </div>
  );
}

function EndpointLabel({ id }: { id: string }) {
  const { can } = useCan();
  const q = useGetWebhookEndpoint(id, { query: { enabled: can('tenants.read'), staleTime: 5 * 60_000, retry: false } });
  if (!can('tenants.read')) return <Mono className="text-xs">{shortId(id)}</Mono>;
  if (q.isPending) return <Skeleton className="inline-block h-4 w-40" />;
  if (q.error)
    return (
      <span className="text-xs text-muted-foreground">
        (حذف‌شده) <Mono>{shortId(id)}</Mono>
      </span>
    );
  return <Mono className="text-xs">{q.data.url}</Mono>;
}

function DeliveriesPanel() {
  const { can } = useCan();
  const queryClient = useQueryClient();
  const filters = useUrlFilters(['endpointId', 'tenantId', 'status'] as const);
  const endpointId = filters.get('endpointId');
  const tenantId = filters.get('tenantId');
  const status = filters.get('status') as WebhookDeliveryStatus | '';
  const params = { ...(endpointId ? { endpointId } : {}), ...(tenantId ? { tenantId } : {}), ...(status ? { status } : {}) };
  const pager = useCursorPagination(JSON.stringify(params));
  const q = useListWebhookDeliveries({ ...params, cursor: pager.cursor, limit: 50 }, { query: { placeholderData: keepPreviousData } });
  const replay = useReplayWebhookDelivery({ mutation: { meta: { inlineErrors: true } } });
  const [open, setOpen] = useState<string | null>(null);
  const [replaying, setReplaying] = useState<WebhookDelivery | null>(null);
  const manage = can('messages.manage');

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-center" role="search" aria-label="فیلتر ارسال‌ها">
        <Select value={status || 'all'} onValueChange={(v) => filters.set({ status: v === 'all' ? '' : v })}>
          <SelectTrigger className="w-full sm:w-52" aria-label="وضعیت ارسال">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">همه وضعیت‌ها</SelectItem>
            {optionsOf(webhookDeliveryStatusLabel).map((o) => (
              <SelectItem key={o.value} value={o.value}>
                {o.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <TenantFilter value={tenantId} onChange={(v) => filters.set({ tenantId: v })} />
        {endpointId && (
          <span className="flex items-center gap-1 text-sm">
            <span className="text-muted-foreground">وب‌هوک:</span>
            <EndpointLabel id={endpointId} />
            <Button type="button" variant="ghost" size="icon-xs" aria-label="حذف فیلتر وب‌هوک" onClick={() => filters.set({ endpointId: '' })}>
              <XIcon />
            </Button>
          </span>
        )}
      </div>
      {q.error ? (
        <QueryError error={q.error} onRetry={() => void q.refetch()} />
      ) : (
        <div className="overflow-hidden rounded-xl border bg-card">
          <Table>
            <caption className="sr-only">ارسال‌های وب‌هوک</caption>
            <TableHeader>
              <TableRow className="bg-muted/40 hover:bg-muted/40">
                <TableHead>زمان</TableHead>
                <TableHead>رویداد</TableHead>
                <TableHead className="hidden xl:table-cell">مقصد</TableHead>
                <TableHead>وضعیت</TableHead>
                <TableHead className="hidden lg:table-cell">تلاش‌ها</TableHead>
                <TableHead>
                  <span className="sr-only">عملیات</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {q.isPending
                ? Array.from({ length: 6 }, (_, i) => (
                    <TableRow key={i} aria-hidden>
                      <TableCell colSpan={6}>
                        <Skeleton className="h-4 w-full" />
                      </TableCell>
                    </TableRow>
                  ))
                : q.data?.items.map((d) => {
                    const expanded = open === d.id;
                    const detailsId = `delivery-${d.id}`;
                    return (
                      <Fragment key={d.id}>
                        <TableRow>
                          <TableCell>
                            <DateTime value={d.createdAt} />
                          </TableCell>
                          <TableCell>
                            <div className="flex flex-col">
                              <span>{webhookEventLabel[d.eventType]}</span>
                              <Mono className="block max-w-40 truncate text-xs text-muted-foreground" title={d.eventId}>
                                {d.eventId}
                              </Mono>
                            </div>
                          </TableCell>
                          <TableCell className="hidden min-w-56 max-w-80 whitespace-normal xl:table-cell">
                            <EndpointLabel id={d.endpointId} />
                          </TableCell>
                          <TableCell>
                            <div className="flex flex-col items-start gap-1">
                              <StatusBadge tone={webhookDeliveryStatusTone[d.status]}>{webhookDeliveryStatusLabel[d.status]}</StatusBadge>
                              {d.status === 'pending' && d.nextAttemptAt && (
                                <span className="text-xs text-muted-foreground">
                                  تلاش بعدی <DateTime value={d.nextAttemptAt} relative />
                                </span>
                              )}
                            </div>
                          </TableCell>
                          <TableCell className="hidden lg:table-cell">
                            <div className="flex flex-col">
                              <Num value={d.attempts} />
                              {d.lastStatusCode !== null && (
                                <span className="text-xs text-muted-foreground">
                                  آخرین پاسخ: <Mono>{toPersianDigits(d.lastStatusCode)}</Mono>
                                </span>
                              )}
                            </div>
                          </TableCell>
                          <TableCell className="text-end">
                            <div className="flex justify-end gap-1">
                              {manage && (
                                <Button variant="outline" size="sm" onClick={() => setReplaying(d)} aria-label={`ارسال دوباره رویداد ${d.eventId}`}>
                                  <RepeatIcon /> ارسال دوباره
                                </Button>
                              )}
                              <Button
                                variant="ghost"
                                size="icon-sm"
                                aria-expanded={expanded}
                                aria-controls={detailsId}
                                aria-label="نمایش جزئیات"
                                onClick={() => setOpen(expanded ? null : d.id)}
                              >
                                <ChevronDownIcon className={cn('transition-transform', expanded && 'rotate-180')} />
                              </Button>
                            </div>
                          </TableCell>
                        </TableRow>
                        {expanded && (
                          <TableRow id={detailsId} className="bg-muted/20 hover:bg-muted/20">
                            <TableCell colSpan={6} className="whitespace-normal">
                              <div className="flex flex-col gap-2 py-2 text-sm">
                                {d.lastError && (
                                  <p>
                                    آخرین خطا: <Mono className="text-destructive">{d.lastError}</Mono>
                                  </p>
                                )}
                                {d.deliveredAt && (
                                  <p>
                                    تحویل: <DateTime value={d.deliveredAt} />
                                  </p>
                                )}
                                <DetailGrid className="gap-y-2 lg:grid-cols-2">
                                  <DetailItem label="مشتری">
                                    <TenantName id={d.tenantId} />
                                  </DetailItem>
                                  <DetailItem label="مقصد">
                                    <EndpointLabel id={d.endpointId} />
                                  </DetailItem>
                                  <DetailItem label="شناسه رویداد (webhook-id)">
                                    <Mono className="text-xs">{d.eventId}</Mono>
                                  </DetailItem>
                                  <DetailItem label="شناسه ارسال">
                                    <Mono className="text-xs">{d.id}</Mono>
                                  </DetailItem>
                                </DetailGrid>
                                <pre dir="ltr" className="max-h-72 overflow-auto rounded-md bg-muted p-2 text-start text-xs">
                                  {JSON.stringify(d.payload, null, 2)}
                                </pre>
                              </div>
                            </TableCell>
                          </TableRow>
                        )}
                      </Fragment>
                    );
                  })}
            </TableBody>
          </Table>
        </div>
      )}
      {!q.isPending && !q.error && q.data?.items.length === 0 && <EmptyState title="ارسالی پیدا نشد" />}
      <CursorPager
        page={pager.page}
        hasPrev={pager.hasPrev}
        nextCursor={q.data?.nextCursor}
        onPrev={pager.prev}
        onNext={pager.next}
        isFetching={q.isFetching}
      />
      <ConfirmDialog
        open={!!replaying}
        onOpenChange={(o) => {
          if (!o) {
            setReplaying(null);
            replay.reset();
          }
        }}
        title="ارسال دوباره رویداد"
        description={
          <p>
            یک ارسال تازه با همان شناسه رویداد (<Mono>{replaying?.eventId}</Mono>) و همان محتوا ساخته می‌شود و تا ۷۲ ساعت تلاش می‌شود. گیرنده با سرآیند{' '}
            <Mono>webhook-id</Mono> تکراری‌ها را تشخیص می‌دهد.
          </p>
        }
        confirmLabel="ارسال دوباره"
        pending={replay.isPending}
        error={replay.error}
        onConfirm={() =>
          replaying &&
          replay.mutate(
            { deliveryId: replaying.id },
            {
              onSuccess: () => {
                void queryClient.invalidateQueries({ queryKey: getListWebhookDeliveriesQueryKey() });
                toast.success('رویداد دوباره در صف ارسال قرار گرفت.');
                setReplaying(null);
              },
            },
          )
        }
      />
    </div>
  );
}

const TABS = ['endpoints', 'deliveries'] as const;
type Tab = (typeof TABS)[number];

export function WebhooksPage() {
  const { can, me } = useCan();
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  if (!me) return null;
  const visible = TABS.filter((t) => (t === 'endpoints' ? can('tenants.read') : can('messages.read')));
  if (visible.length === 0) return <NoAccess permission="tenants.read" />;
  const requested = params.get('tab') as Tab | null;
  const tab: Tab = requested && visible.includes(requested) ? requested : visible[0]!;

  return (
    <>
      <PageHeader title="وب‌هوک‌ها" description="نشانی‌هایی که رویدادهای هر مشتری (تغییر وضعیت پیام، پیام دریافتی) با امضای HMAC به آن‌ها فرستاده می‌شود." />
      <Tabs
        value={tab}
        onValueChange={(v) => {
          const next = new URLSearchParams(params.toString());
          next.set('tab', v);
          if (v === 'endpoints') {
            next.delete('endpointId');
            next.delete('status');
          }
          router.replace(`${pathname}?${next.toString()}`, { scroll: false });
        }}
        className="gap-4"
      >
        <TabsList>
          {visible.includes('endpoints') && <TabsTrigger value="endpoints">نشانی‌ها</TabsTrigger>}
          {visible.includes('deliveries') && <TabsTrigger value="deliveries">ارسال‌ها</TabsTrigger>}
        </TabsList>
        <TabsContent value="endpoints">{tab === 'endpoints' && <WebhookEndpointsPanel />}</TabsContent>
        <TabsContent value="deliveries">{tab === 'deliveries' && <DeliveriesPanel />}</TabsContent>
      </Tabs>
    </>
  );
}
