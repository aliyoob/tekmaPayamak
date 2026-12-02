'use client';

import { zodResolver } from '@hookform/resolvers/zod';
import { useQueryClient } from '@tanstack/react-query';
import type { ColumnDef } from '@tanstack/react-table';
import { BanIcon, FlaskConicalIcon, MoreHorizontalIcon, PencilIcon, PlusIcon } from 'lucide-react';
import { useId, useState } from 'react';
import { Controller, useForm } from 'react-hook-form';
import { toast } from 'sonner';
import { z } from 'zod';
import { getListApiKeysQueryKey, useCreateApiKey, useListApiKeys, useRevokeApiKey, useUpdateApiKey } from '@/api/core/api-keys/api-keys';
import type { ApiKey, ApiKeyCreated, ApiScope, Tenant } from '@/api/core/model';
import { ConfirmDialog, OneTimeSecretDialog } from '@/components/common/dialogs';
import { Can, ErrorAlert } from '@/components/common/feedback';
import { DateTime, Mono, StatusBadge } from '@/components/common/values';
import { DataTable } from '@/components/data-table/data-table';
import { FormField } from '@/components/forms/form-field';
import { JalaliDateTimePicker } from '@/components/forms/jalali-date-picker';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Checkbox } from '@/components/ui/checkbox';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu';
import { FieldGroup, FieldSet, FieldLegend } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Spinner } from '@/components/ui/spinner';
import { Switch } from '@/components/ui/switch';
import { Textarea } from '@/components/ui/textarea';
import { useCan } from '@/features/auth/session';
import { applyFieldErrors } from '@/lib/errors';
import { toPersianDigits } from '@/lib/format';
import { apiScopeLabel, optionsOf } from '@/lib/labels';
import { buildPatch } from '@/lib/patch';

const IP_RE =
  /^(?:(?:25[0-5]|2[0-4]\d|1?\d?\d)(?:\.(?:25[0-5]|2[0-4]\d|1?\d?\d)){3}(?:\/(?:3[0-2]|[12]?\d))?|[0-9a-fA-F:]+:[0-9a-fA-F:]*(?:\/(?:12[0-8]|1[01]\d|\d?\d))?)$/;

export function parseIpList(text: string): { ips: string[]; invalid: string[] } {
  const ips = text
    .split(/[\s,،]+/)
    .map((s) => s.trim())
    .filter(Boolean);
  return { ips, invalid: ips.filter((ip) => !IP_RE.test(ip)) };
}

const keySchema = z.object({
  name: z.string().trim().min(1, 'نام کلید را وارد کنید.').max(100, 'حداکثر ۱۰۰ نویسه.'),
  scopes: z.array(z.enum(['sms:send', 'otp:send', 'voice:send', 'messages:read', 'inbound:read', 'account:read'])).min(1, 'دست‌کم یک دسترسی انتخاب کنید.'),
  allowedIps: z.string().superRefine((v, ctx) => {
    const invalid = parseIpList(v).invalid;
    if (invalid.length) ctx.addIssue({ code: 'custom', message: `نشانی نامعتبر: ${invalid.join('، ')}` });
  }),
  live: z.boolean(),
  expiresAt: z.string().nullable(),
});
type KeyValues = z.infer<typeof keySchema>;

function keyToForm(k?: ApiKey): KeyValues {
  return {
    name: k?.name ?? '',
    scopes: k?.scopes ?? ['sms:send', 'messages:read'],
    allowedIps: k?.allowedIps.join('\n') ?? '',
    live: k?.live ?? true,
    expiresAt: k?.expiresAt ?? null,
  };
}

function KeyForm({ tenant, apiKey, onCreated, onDone }: { tenant: Tenant; apiKey?: ApiKey; onCreated?: (c: ApiKeyCreated) => void; onDone: () => void }) {
  const queryClient = useQueryClient();
  const form = useForm<KeyValues>({ resolver: zodResolver(keySchema), defaultValues: keyToForm(apiKey) });
  const create = useCreateApiKey({ mutation: { meta: { inlineErrors: true } } });
  const update = useUpdateApiKey({ mutation: { meta: { inlineErrors: true } } });
  const mutation = apiKey ? update : create;
  const [unmatched, setUnmatched] = useState<ReturnType<typeof applyFieldErrors>>([]);
  const ids = { name: useId(), ips: useId(), live: useId(), exp: useId() };
  const e = form.formState.errors;
  // Read during render: react-hook-form only tracks dirtyFields once subscribed (PATCH sends only these).
  const { dirtyFields } = form.formState;
  const fields = ['name', 'scopes', 'allowedIps', 'live', 'expiresAt'];
  const fieldMap = Object.fromEntries(Array.from({ length: 20 }, (_, i) => [`allowedIps.${i}`, 'allowedIps']));

  const done = () => {
    void queryClient.invalidateQueries({ queryKey: getListApiKeysQueryKey(tenant.id) });
    onDone();
  };

  const submit = form.handleSubmit((v) => {
    const onError = (err: unknown) => setUnmatched(applyFieldErrors(err, form.setError, { fields, fieldMap }));
    if (apiKey) {
      const patch = buildPatch(v, dirtyFields, {
        nullable: ['expiresAt'],
        transform: { allowedIps: (t: string) => parseIpList(t).ips, name: (n: string) => n.trim() },
      });
      if (!Object.keys(patch).length) return onDone();
      update.mutate(
        { apiKeyId: apiKey.id, data: patch },
        {
          onSuccess: () => {
            toast.success('کلید به‌روز شد.');
            done();
          },
          onError,
        },
      );
    } else {
      create.mutate(
        {
          tenantId: tenant.id,
          data: {
            name: v.name.trim(),
            scopes: v.scopes,
            live: v.live,
            allowedIps: parseIpList(v.allowedIps).ips,
            ...(v.expiresAt ? { expiresAt: v.expiresAt } : {}),
          },
        },
        {
          onSuccess: (created) => {
            onCreated?.(created);
            done();
          },
          onError,
        },
      );
    }
  });

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <FieldGroup>
        <FormField label="نام کلید" htmlFor={ids.name} error={e.name} required description="برای شناسایی؛ مثلاً «سرور اصلی».">
          <Input id={ids.name} aria-invalid={!!e.name} {...form.register('name')} />
        </FormField>
        <Controller
          control={form.control}
          name="scopes"
          render={({ field }) => (
            <FieldSet data-invalid={!!e.scopes}>
              <FieldLegend variant="label">دسترسی‌ها</FieldLegend>
              <div className="grid gap-2 sm:grid-cols-2">
                {optionsOf(apiScopeLabel).map((o) => {
                  const checked = field.value.includes(o.value);
                  const cid = `${ids.name}-scope-${o.value}`;
                  return (
                    <div key={o.value} className="flex items-center gap-2">
                      <Checkbox
                        id={cid}
                        checked={checked}
                        onCheckedChange={(c) => field.onChange(c ? [...field.value, o.value] : field.value.filter((s: ApiScope) => s !== o.value))}
                      />
                      <Label htmlFor={cid} className="font-normal">
                        {o.label} <Mono className="text-muted-foreground">{o.value}</Mono>
                      </Label>
                    </div>
                  );
                })}
              </div>
              {e.scopes && <p className="text-sm text-destructive">{e.scopes.message}</p>}
            </FieldSet>
          )}
        />
        <FormField label="IPهای مجاز" htmlFor={ids.ips} error={e.allowedIps} description="هر IP یا CIDR در یک خط؛ خالی = همه IPها.">
          <Textarea
            id={ids.ips}
            dir="ltr"
            rows={3}
            placeholder={'185.112.36.0/24\n2.144.10.5'}
            aria-invalid={!!e.allowedIps}
            {...form.register('allowedIps')}
          />
        </FormField>
        {!apiKey && (
          <Controller
            control={form.control}
            name="live"
            render={({ field }) => (
              <FormField
                label="کلید واقعی (live)"
                htmlFor={ids.live}
                orientation="horizontal"
                className="rounded-lg border p-3"
                description={
                  field.value
                    ? 'sk_live_: پیام‌ها واقعاً ارسال و از کیف پول کسر می‌شوند.'
                    : 'sk_test_ (sandbox): در هیچ محیطی به ارائه‌دهنده واقعی نمی‌رسد، هزینه‌ای کسر نمی‌شود و در سقف‌ها حساب نمی‌شود.'
                }
              >
                <Switch id={ids.live} checked={field.value} onCheckedChange={field.onChange} />
              </FormField>
            )}
          />
        )}
        <Controller
          control={form.control}
          name="expiresAt"
          render={({ field }) => (
            <FormField label="تاریخ انقضا" htmlFor={ids.exp} description="خالی = بدون انقضا">
              <JalaliDateTimePicker id={ids.exp} value={field.value} onChange={field.onChange} fromToday placeholder="بدون انقضا" />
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
          {apiKey ? 'ذخیره' : 'صدور کلید'}
        </Button>
      </DialogFooter>
    </form>
  );
}

export function ApiKeysTab({ tenant }: { tenant: Tenant }) {
  const { can } = useCan();
  const queryClient = useQueryClient();
  const keys = useListApiKeys(tenant.id);
  const [dialog, setDialog] = useState<{ mode: 'create' } | { mode: 'edit'; key: ApiKey } | null>(null);
  const [created, setCreated] = useState<ApiKeyCreated | null>(null);
  const [revoking, setRevoking] = useState<ApiKey | null>(null);
  const revoke = useRevokeApiKey({ mutation: { meta: { inlineErrors: true } } });
  const manage = can('apikeys.manage');

  const columns: ColumnDef<ApiKey>[] = [
    {
      header: 'کلید',
      cell: ({ row: { original: k } }) => (
        <div className="flex flex-col gap-0.5">
          <span className="font-medium">{k.name}</span>
          <Mono className="text-xs text-muted-foreground">{k.prefix}…</Mono>
        </div>
      ),
    },
    {
      header: 'نوع',
      cell: ({ row: { original: k } }) =>
        k.live ? (
          <Badge variant="secondary">واقعی</Badge>
        ) : (
          <Badge variant="outline" className="gap-1">
            <FlaskConicalIcon /> آزمایشی
          </Badge>
        ),
    },
    {
      header: 'دسترسی‌ها',
      cell: ({ row: { original: k } }) => (
        <div className="flex max-w-64 flex-wrap gap-1">
          {k.scopes.map((s) => (
            <Badge key={s} variant="outline" className="font-normal">
              {apiScopeLabel[s]}
            </Badge>
          ))}
        </div>
      ),
      meta: { className: 'hidden lg:table-cell' },
    },
    {
      header: 'IPهای مجاز',
      cell: ({ row: { original: k } }) =>
        k.allowedIps.length ? (
          <span title={k.allowedIps.join('\n')}>
            <Mono>{k.allowedIps[0]}</Mono>
            {k.allowedIps.length > 1 && <span className="text-muted-foreground"> و {toPersianDigits(k.allowedIps.length - 1)} مورد دیگر</span>}
          </span>
        ) : (
          <span className="text-muted-foreground">همه</span>
        ),
      meta: { className: 'hidden md:table-cell' },
    },
    { header: 'آخرین استفاده', cell: ({ row }) => <DateTime value={row.original.lastUsedAt} relative />, meta: { className: 'hidden sm:table-cell' } },
    {
      header: 'وضعیت',
      cell: ({ row: { original: k } }) =>
        k.revokedAt ? (
          <StatusBadge tone="neutral">ابطال‌شده</StatusBadge>
        ) : k.expiresAt && new Date(k.expiresAt) < new Date() ? (
          <StatusBadge tone="danger">منقضی</StatusBadge>
        ) : (
          <div className="flex flex-col gap-0.5">
            <StatusBadge tone="success">فعال</StatusBadge>
            {k.expiresAt && (
              <span className="text-xs text-muted-foreground">
                تا <DateTime value={k.expiresAt} dateOnly />
              </span>
            )}
          </div>
        ),
    },
    {
      id: 'actions',
      header: () => <span className="sr-only">عملیات</span>,
      cell: ({ row: { original: k } }) =>
        manage && !k.revokedAt ? (
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant="ghost" size="icon-sm" aria-label={`عملیات کلید ${k.name}`}>
                <MoreHorizontalIcon />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem onSelect={() => setDialog({ mode: 'edit', key: k })}>
                <PencilIcon /> ویرایش
              </DropdownMenuItem>
              <DropdownMenuItem variant="destructive" onSelect={() => setRevoking(k)}>
                <BanIcon /> ابطال
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        ) : null,
      meta: { className: 'w-12' },
    },
  ];

  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-base">کلیدهای API</CardTitle>
        <CardDescription>رمز هر کلید فقط هنگام صدور یک بار نمایش داده می‌شود و فقط hash آن ذخیره می‌شود.</CardDescription>
        <Can permission="apikeys.manage">
          <CardAction>
            <Button size="sm" onClick={() => setDialog({ mode: 'create' })} disabled={tenant.status === 'closed'}>
              <PlusIcon /> صدور کلید
            </Button>
          </CardAction>
        </Can>
      </CardHeader>
      <CardContent>
        <DataTable
          caption="کلیدهای API مشتری"
          columns={columns}
          data={keys.data?.items}
          isLoading={keys.isPending}
          error={keys.error}
          onRetry={() => void keys.refetch()}
          getRowId={(k) => k.id}
          emptyTitle="کلیدی صادر نشده است"
          rowClassName={(k) => (k.revokedAt ? 'opacity-60' : undefined)}
        />
      </CardContent>

      <Dialog open={!!dialog} onOpenChange={(o) => !o && setDialog(null)}>
        <DialogContent className="max-h-[90svh] overflow-y-auto sm:max-w-xl">
          <DialogHeader>
            <DialogTitle>{dialog?.mode === 'edit' ? `ویرایش «${dialog.key.name}»` : 'صدور کلید API'}</DialogTitle>
            <DialogDescription>
              {dialog?.mode === 'edit' ? 'تغییرات از درخواست بعدیِ این کلید اعمال می‌شود؛ رمز کلید تغییر نمی‌کند.' : `برای «${tenant.name}»`}
            </DialogDescription>
          </DialogHeader>
          {dialog && <KeyForm tenant={tenant} apiKey={dialog.mode === 'edit' ? dialog.key : undefined} onCreated={setCreated} onDone={() => setDialog(null)} />}
        </DialogContent>
      </Dialog>

      <OneTimeSecretDialog
        open={!!created}
        onClose={() => setCreated(null)}
        title="کلید API صادر شد"
        description={created ? `${created.apiKey.name} — ${created.apiKey.live ? 'واقعی' : 'آزمایشی (sandbox)'}` : undefined}
        secret={created?.secret ?? ''}
      />

      <ConfirmDialog
        open={!!revoking}
        onOpenChange={(o) => {
          if (!o) {
            setRevoking(null);
            revoke.reset();
          }
        }}
        title="ابطال کلید API"
        description={revoking ? `کلید «${revoking.name}» (${revoking.prefix}…) فوراً از کار می‌افتد و قابل بازگشت نیست.` : undefined}
        confirmLabel="ابطال کلید"
        destructive
        pending={revoke.isPending}
        error={revoke.error}
        onConfirm={() =>
          revoking &&
          revoke.mutate(
            { apiKeyId: revoking.id },
            {
              onSuccess: () => {
                toast.success('کلید ابطال شد.');
                setRevoking(null);
                void queryClient.invalidateQueries({ queryKey: getListApiKeysQueryKey(tenant.id) });
              },
            },
          )
        }
      />
    </Card>
  );
}
