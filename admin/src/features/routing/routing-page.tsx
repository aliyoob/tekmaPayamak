'use client';

import { zodResolver } from '@hookform/resolvers/zod';
import { useQueryClient } from '@tanstack/react-query';
import type { ColumnDef } from '@tanstack/react-table';
import { PencilIcon, PlusIcon, RotateCcwIcon, Trash2Icon } from 'lucide-react';
import { useId, useState } from 'react';
import { Controller, useForm } from 'react-hook-form';
import { toast } from 'sonner';
import { z } from 'zod';
import { getListProviderAccountsQueryKey } from '@/api/core/provider-accounts/provider-accounts';
import type { Circuit, RoutingRule, RoutingRuleCreate, RoutingRuleUpdate } from '@/api/messaging/model';
import {
  getListCircuitsQueryKey,
  getListRoutingRulesQueryKey,
  useCreateRoutingRule,
  useDeleteRoutingRule,
  useListCircuits,
  useListRoutingRules,
  useResetCircuit,
  useUpdateRoutingRule,
} from '@/api/messaging/routing/routing';
import { ConfirmDialog } from '@/components/common/dialogs';
import { Can, ErrorAlert, RequirePermission } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { DateTime, Mono, Num, StatusBadge } from '@/components/common/values';
import { DataTable } from '@/components/data-table/data-table';
import { FormField } from '@/components/forms/form-field';
import { IntegerInput } from '@/components/forms/inputs';
import { TenantName, TenantPicker } from '@/components/forms/tenant-picker';
import { Button } from '@/components/ui/button';
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { FieldGroup } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Spinner } from '@/components/ui/spinner';
import { Switch } from '@/components/ui/switch';
import { useCan } from '@/features/auth/session';
import { ProviderAccountNames, ProviderAccountsOrderSelect } from '@/features/lines/provider-accounts-select';
import { ProviderAccountName } from '@/features/messages/common';
import { applyFieldErrors } from '@/lib/errors';
import { formatNumber, shortId, toEnglishDigits, toPersianDigits } from '@/lib/format';
import { optionsOf, providerErrorScopeLabel } from '@/lib/labels';
import { operatorLabel, routingCircuitStateLabel, routingCircuitStateTone, trafficClassLabel } from '@/lib/labels-messaging';
import { buildPatch } from '@/lib/patch';

const ANY = 'any';

const ruleSchema = z.object({
  name: z.string().trim().min(1, 'نام قاعده را وارد کنید.').max(200, 'حداکثر ۲۰۰ حرف.'),
  priority: z
    .number({ error: 'اولویت را وارد کنید.' })
    .int('عدد صحیح وارد کنید.')
    .min(0, 'حداقل ۰.')
    .max(10000, 'حداکثر ۱۰۰۰۰.')
    .nullable()
    .refine((v) => v !== null, 'اولویت را وارد کنید.'),
  tenantId: z.string(),
  trafficClass: z.enum([ANY, 'otp', 'transactional', 'bulk']),
  operator: z.enum([ANY, 'mci', 'irancell', 'rightel', 'mvno']),
  lineNumber: z
    .string()
    .transform((v) => toEnglishDigits(v).replace(/\s/g, ''))
    .pipe(z.string().regex(/^\d{0,32}$/, 'فقط رقم، حداکثر ۳۲ رقم.')),
  accountIds: z.array(z.string()).min(1, 'دست‌کم یک حساب ارائه‌دهنده انتخاب کنید.').max(20, 'حداکثر ۲۰ حساب.'),
  exclusive: z.boolean(),
  enabled: z.boolean(),
});
type RuleInput = z.input<typeof ruleSchema>;
type RuleValues = z.output<typeof ruleSchema>;
const FIELDS = ['name', 'priority', 'tenantId', 'trafficClass', 'operator', 'lineNumber', 'accountIds', 'exclusive', 'enabled'];

function ruleToForm(r?: RoutingRule): RuleInput {
  return {
    name: r?.name ?? '',
    priority: r?.priority ?? 100,
    tenantId: r?.tenantId ?? '',
    trafficClass: r?.trafficClass ?? ANY,
    operator: r?.operator ?? ANY,
    lineNumber: r?.lineNumber ?? '',
    accountIds: r?.accountIds ?? [],
    exclusive: r?.exclusive ?? false,
    enabled: r?.enabled ?? true,
  };
}

/** Form values → API body: `any`/empty conditions mean "match any" (absent on create, null on update). */
export function ruleFormToCreate(v: RuleValues): RoutingRuleCreate {
  return {
    name: v.name,
    priority: v.priority!,
    accountIds: v.accountIds,
    exclusive: v.exclusive,
    enabled: v.enabled,
    ...(v.tenantId ? { tenantId: v.tenantId } : {}),
    ...(v.trafficClass !== ANY ? { trafficClass: v.trafficClass } : {}),
    ...(v.operator !== ANY ? { operator: v.operator } : {}),
    ...(v.lineNumber ? { lineNumber: v.lineNumber } : {}),
  };
}

export function ruleFormToPatch(v: RuleValues, dirty: Partial<Record<keyof RuleValues, unknown>>): RoutingRuleUpdate {
  const anyToEmpty = (x: string) => (x === ANY ? '' : x);
  return buildPatch(v, dirty, {
    nullable: ['tenantId', 'trafficClass', 'operator', 'lineNumber'],
    transform: { trafficClass: anyToEmpty, operator: anyToEmpty },
  }) as RoutingRuleUpdate;
}

function RoutingRuleForm({ rule, onDone }: { rule?: RoutingRule; onDone: () => void }) {
  const queryClient = useQueryClient();
  const form = useForm<RuleInput, unknown, RuleValues>({ resolver: zodResolver(ruleSchema), defaultValues: ruleToForm(rule) });
  const create = useCreateRoutingRule({ mutation: { meta: { inlineErrors: true } } });
  const update = useUpdateRoutingRule({ mutation: { meta: { inlineErrors: true } } });
  const mutation = rule ? update : create;
  const [unmatched, setUnmatched] = useState<ReturnType<typeof applyFieldErrors>>([]);
  const p = useId();
  const e = form.formState.errors;
  const { dirtyFields } = form.formState;

  const onSuccess = () => {
    void queryClient.invalidateQueries({ queryKey: getListRoutingRulesQueryKey() });
    toast.success(rule ? 'قاعده مسیریابی به‌روز شد.' : 'قاعده مسیریابی اضافه شد.');
    onDone();
  };
  const onError = (err: unknown) => setUnmatched(applyFieldErrors(err, form.setError, { fields: FIELDS }));

  const submit = form.handleSubmit((v) => {
    if (rule) {
      const patch = ruleFormToPatch(v, dirtyFields);
      if (!Object.keys(patch).length) return onDone();
      update.mutate({ ruleId: rule.id, data: patch }, { onSuccess, onError });
    } else {
      create.mutate({ data: ruleFormToCreate(v) }, { onSuccess, onError });
    }
  });

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <FieldGroup className="grid gap-4 sm:grid-cols-2">
        <FormField label="نام" htmlFor={`${p}-name`} error={e.name} required>
          <Input id={`${p}-name`} aria-invalid={!!e.name} {...form.register('name')} />
        </FormField>
        <Controller
          control={form.control}
          name="priority"
          render={({ field }) => (
            <FormField label="اولویت" htmlFor={`${p}-priority`} error={e.priority} required description="عدد کمتر زودتر سنجیده می‌شود (۰ تا ۱۰۰۰۰).">
              <IntegerInput id={`${p}-priority`} value={field.value} onChange={field.onChange} onBlur={field.onBlur} invalid={!!e.priority} min={0} />
            </FormField>
          )}
        />
        <p className="text-sm font-medium sm:col-span-2">شرط‌ها (خالی یعنی هر مقدار)</p>
        <Controller
          control={form.control}
          name="tenantId"
          render={({ field }) => (
            <FormField label="مشتری" htmlFor={`${p}-tenant`} error={e.tenantId}>
              <div className="flex items-center gap-1">
                <TenantPicker id={`${p}-tenant`} value={field.value || null} onChange={(v) => field.onChange(v ?? '')} placeholder="همه مشتریان" />
                {field.value && (
                  <Button type="button" variant="ghost" size="sm" onClick={() => field.onChange('')}>
                    همه
                  </Button>
                )}
              </div>
            </FormField>
          )}
        />
        <Controller
          control={form.control}
          name="trafficClass"
          render={({ field }) => (
            <FormField label="نوع ترافیک" htmlFor={`${p}-class`}>
              <Select value={field.value} onValueChange={field.onChange}>
                <SelectTrigger id={`${p}-class`} className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={ANY}>همه</SelectItem>
                  {optionsOf(trafficClassLabel).map((o) => (
                    <SelectItem key={o.value} value={o.value}>
                      {o.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </FormField>
          )}
        />
        <Controller
          control={form.control}
          name="operator"
          render={({ field }) => (
            <FormField label="اپراتور گیرنده" htmlFor={`${p}-operator`} description="بر اساس پیش‌شماره؛ با ترابرد شماره فقط یک حدس است.">
              <Select value={field.value} onValueChange={field.onChange}>
                <SelectTrigger id={`${p}-operator`} className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={ANY}>همه</SelectItem>
                  {optionsOf(operatorLabel).map((o) => (
                    <SelectItem key={o.value} value={o.value}>
                      {o.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </FormField>
          )}
        />
        <FormField label="خط فرستنده" htmlFor={`${p}-line`} error={e.lineNumber}>
          <Input id={`${p}-line`} dir="ltr" inputMode="numeric" placeholder="همه خطوط" aria-invalid={!!e.lineNumber} {...form.register('lineNumber')} />
        </FormField>
        <Controller
          control={form.control}
          name="accountIds"
          render={({ field }) => (
            <FormField
              label="حساب‌های ارائه‌دهنده (به ترتیب ترجیح)"
              error={e.accountIds}
              required
              className="sm:col-span-2"
              description="فقط حساب‌هایی به کار می‌روند که روی خط فرستنده هم تعریف شده‌اند؛ این قاعده حسابی به خط اضافه نمی‌کند."
            >
              <ProviderAccountsOrderSelect idPrefix={`${p}-acc`} value={field.value} onChange={field.onChange} />
            </FormField>
          )}
        />
        <Controller
          control={form.control}
          name="exclusive"
          render={({ field }) => (
            <FormField
              label="فقط همین حساب‌ها"
              htmlFor={`${p}-exclusive`}
              orientation="horizontal"
              className="rounded-lg border p-3"
              description="خاموش: سایر حساب‌های خط پس از این‌ها امتحان می‌شوند."
            >
              <Switch id={`${p}-exclusive`} checked={field.value} onCheckedChange={field.onChange} />
            </FormField>
          )}
        />
        <Controller
          control={form.control}
          name="enabled"
          render={({ field }) => (
            <FormField label="فعال" htmlFor={`${p}-enabled`} orientation="horizontal" className="rounded-lg border p-3">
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
          {rule ? 'ذخیره تغییرات' : 'افزودن قاعده'}
        </Button>
      </DialogFooter>
    </form>
  );
}

function Conditions({ r }: { r: RoutingRule }) {
  const parts = [
    r.tenantId ? (
      <span key="t">
        مشتری: <TenantName id={r.tenantId} />
      </span>
    ) : null,
    r.trafficClass ? <span key="c">ترافیک: {trafficClassLabel[r.trafficClass]}</span> : null,
    r.operator ? <span key="o">اپراتور: {operatorLabel[r.operator]}</span> : null,
    r.lineNumber ? (
      <span key="l">
        خط: <Mono>{toPersianDigits(r.lineNumber)}</Mono>
      </span>
    ) : null,
  ].filter(Boolean);
  if (parts.length === 0) return <span className="text-muted-foreground">همه پیام‌ها</span>;
  return <span className="flex flex-col gap-0.5 text-sm">{parts}</span>;
}

function RoutingRulesCard() {
  const { can } = useCan();
  const queryClient = useQueryClient();
  const q = useListRoutingRules();
  const remove = useDeleteRoutingRule({ mutation: { meta: { inlineErrors: true } } });
  const [editing, setEditing] = useState<RoutingRule | 'new' | null>(null);
  const [removing, setRemoving] = useState<RoutingRule | null>(null);
  const manage = can('providers.manage');

  const columns: ColumnDef<RoutingRule>[] = [
    { header: 'اولویت', cell: ({ row: { original: r } }) => <Num value={r.priority} className="font-medium" /> },
    {
      header: 'قاعده',
      cell: ({ row: { original: r } }) => (
        <div className="flex flex-col gap-1">
          <span className="font-medium">{r.name}</span>
          {!r.enabled && <StatusBadge tone="neutral">غیرفعال</StatusBadge>}
        </div>
      ),
    },
    { header: 'شرط‌ها', cell: ({ row: { original: r } }) => <Conditions r={r} />, meta: { className: 'hidden md:table-cell' } },
    {
      header: 'حساب‌ها',
      cell: ({ row: { original: r } }) => (
        <div className="flex flex-col gap-0.5">
          <ProviderAccountNames ids={r.accountIds} />
          <span className="text-xs text-muted-foreground">{r.exclusive ? 'فقط همین حساب‌ها' : 'سپس سایر حساب‌های خط'}</span>
        </div>
      ),
    },
    ...(manage
      ? [
          {
            id: 'actions',
            header: () => <span className="sr-only">عملیات</span>,
            cell: ({ row: { original: r } }) => (
              <div className="flex justify-end gap-1">
                <Button variant="ghost" size="icon-sm" aria-label={`ویرایش ${r.name}`} onClick={() => setEditing(r)}>
                  <PencilIcon />
                </Button>
                <Button variant="ghost" size="icon-sm" aria-label={`حذف ${r.name}`} onClick={() => setRemoving(r)}>
                  <Trash2Icon />
                </Button>
              </div>
            ),
          } satisfies ColumnDef<RoutingRule>,
        ]
      : []),
  ];

  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-base">قواعد مسیریابی</CardTitle>
        <CardDescription>
          اولین قاعده فعالی که همه شرط‌هایش برقرار باشد، ترتیب حساب‌های خط فرستنده را تعیین می‌کند. حساب‌هایی که مدارشان باز است آخر امتحان می‌شوند.
        </CardDescription>
        <Can permission="providers.manage">
          <CardAction>
            <Button size="sm" onClick={() => setEditing('new')}>
              <PlusIcon /> قاعده جدید
            </Button>
          </CardAction>
        </Can>
      </CardHeader>
      <CardContent>
        <DataTable
          caption="قواعد مسیریابی"
          columns={columns}
          data={q.data?.items}
          isLoading={q.isPending}
          error={q.error}
          onRetry={() => void q.refetch()}
          getRowId={(r) => r.id}
          emptyTitle="قاعده‌ای تعریف نشده است"
          emptyDescription="بدون قاعده، حساب‌ها به ترتیب تعریف‌شده روی هر خط امتحان می‌شوند."
          rowClassName={(r) => (r.enabled ? undefined : 'opacity-60')}
        />
      </CardContent>
      <Dialog open={!!editing} onOpenChange={(o) => !o && setEditing(null)}>
        <DialogContent className="max-h-[90svh] overflow-y-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>{editing === 'new' ? 'قاعده مسیریابی جدید' : 'ویرایش قاعده مسیریابی'}</DialogTitle>
            <DialogDescription>تغییر در چند ثانیه در همه فرایندها اعمال می‌شود.</DialogDescription>
          </DialogHeader>
          {editing && <RoutingRuleForm rule={editing === 'new' ? undefined : editing} onDone={() => setEditing(null)} />}
        </DialogContent>
      </Dialog>
      <ConfirmDialog
        open={!!removing}
        onOpenChange={(o) => {
          if (!o) {
            setRemoving(null);
            remove.reset();
          }
        }}
        title="حذف قاعده مسیریابی"
        description={removing ? `قاعده «${removing.name}» حذف می‌شود؛ برای توقف موقت آن را غیرفعال کنید.` : undefined}
        confirmLabel="حذف"
        destructive
        pending={remove.isPending}
        error={remove.error}
        onConfirm={() =>
          removing &&
          remove.mutate(
            { ruleId: removing.id },
            {
              onSuccess: () => {
                void queryClient.invalidateQueries({ queryKey: getListRoutingRulesQueryKey() });
                toast.success('قاعده حذف شد.');
                setRemoving(null);
              },
            },
          )
        }
      />
    </Card>
  );
}

function CircuitSubject({ c }: { c: Circuit }) {
  if (c.scope === 'account' || !c.subject) return <span className="text-muted-foreground">—</span>;
  if (c.scope === 'sender_line') return <Mono>{toPersianDigits(c.subject)}</Mono>;
  if (c.scope === 'template') return <Mono title={c.subject}>{shortId(c.subject)}</Mono>;
  return <Mono>{c.subject}</Mono>;
}

function CircuitsCard() {
  const { can } = useCan();
  const queryClient = useQueryClient();
  const q = useListCircuits({ query: { refetchInterval: 15_000 } });
  const reset = useResetCircuit({ mutation: { meta: { inlineErrors: true } } });
  const [resetting, setResetting] = useState<Circuit | null>(null);

  const columns: ColumnDef<Circuit>[] = [
    { header: 'حساب', cell: ({ row: { original: c } }) => <ProviderAccountName id={c.accountId} /> },
    {
      header: 'دامنه',
      cell: ({ row: { original: c } }) => (
        <div className="flex flex-col gap-0.5">
          <span>{providerErrorScopeLabel[c.scope]}</span>
          <CircuitSubject c={c} />
        </div>
      ),
    },
    {
      header: 'وضعیت',
      cell: ({ row: { original: c } }) => <StatusBadge tone={routingCircuitStateTone[c.state]}>{routingCircuitStateLabel[c.state]}</StatusBadge>,
    },
    { header: 'خطای پیاپی', cell: ({ row: { original: c } }) => <Num value={c.failures} />, meta: { className: 'hidden sm:table-cell' } },
    {
      header: 'آزمون بعدی',
      cell: ({ row: { original: c } }) =>
        c.state === 'open' && c.openUntil ? <DateTime value={c.openUntil} relative /> : <span className="text-muted-foreground">—</span>,
      meta: { className: 'hidden md:table-cell' },
    },
    { header: 'آخرین تغییر', cell: ({ row: { original: c } }) => <DateTime value={c.updatedAt} relative />, meta: { className: 'hidden lg:table-cell' } },
    ...(can('providers.manage')
      ? [
          {
            id: 'actions',
            header: () => <span className="sr-only">عملیات</span>,
            cell: ({ row: { original: c } }) =>
              c.state !== 'closed' || c.failures > 0 ? (
                <Button size="sm" variant="outline" onClick={() => setResetting(c)}>
                  <RotateCcwIcon /> بستن مدار
                </Button>
              ) : null,
            meta: { className: 'text-end' },
          } satisfies ColumnDef<Circuit>,
        ]
      : []),
  ];

  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-base">مدارشکن‌ها</CardTitle>
        <CardDescription>
          پس از خطاهای پیاپی، مدار یک حساب (یا یک خط، الگو یا قابلیت روی آن) باز می‌شود و ترافیک به حساب بعدی می‌رود؛ پس از مدتی یک درخواست آزمایشی عبور می‌کند
          (نیمه‌باز). فقط مدارهای باز، نیمه‌باز یا دارای خطای اخیر نمایش داده می‌شوند.
        </CardDescription>
      </CardHeader>
      <CardContent>
        <DataTable
          caption="مدارشکن‌ها"
          columns={columns}
          data={q.data?.items}
          isLoading={q.isPending}
          error={q.error}
          onRetry={() => void q.refetch()}
          getRowId={(c) => `${c.accountId}|${c.scope}|${c.subject}`}
          emptyTitle="همه مدارها سالم‌اند"
        />
      </CardContent>
      <ConfirmDialog
        open={!!resetting}
        onOpenChange={(o) => {
          if (!o) {
            setResetting(null);
            reset.reset();
          }
        }}
        title="بستن دستی مدار"
        description={
          resetting ? (
            <p>
              ترافیک دوباره بی‌درنگ به این {providerErrorScopeLabel[resetting.scope]} فرستاده می‌شود (پس از {formatNumber(resetting.failures)} خطای پیاپی). اگر
              مشکل ارائه‌دهنده برطرف نشده باشد، مدار دوباره باز می‌شود.
            </p>
          ) : undefined
        }
        confirmLabel="بستن مدار"
        pending={reset.isPending}
        error={reset.error}
        onConfirm={() =>
          resetting &&
          reset.mutate(
            { data: { accountId: resetting.accountId, scope: resetting.scope, subject: resetting.subject } },
            {
              onSuccess: () => {
                void queryClient.invalidateQueries({ queryKey: getListCircuitsQueryKey() });
                void queryClient.invalidateQueries({ queryKey: getListProviderAccountsQueryKey() });
                toast.success('مدار بسته شد؛ در چند ثانیه در همه فرایندها اعمال می‌شود.');
                setResetting(null);
              },
            },
          )
        }
      />
    </Card>
  );
}

export function RoutingPage() {
  return (
    <RequirePermission permission="providers.read">
      <PageHeader title="مسیریابی" description="ترتیب انتخاب حساب‌های ارائه‌دهنده برای هر پیام و وضعیت مدارشکن‌ها." />
      <RoutingRulesCard />
      <CircuitsCard />
    </RequirePermission>
  );
}
