'use client';

import { zodResolver } from '@hookform/resolvers/zod';
import { useQueryClient } from '@tanstack/react-query';
import { useId, useState } from 'react';
import { Controller, useForm, useWatch } from 'react-hook-form';
import { toast } from 'sonner';
import { z } from 'zod';
import { getListLinesQueryKey, useAssignLine, useCreateLine, useSyncProviderLines, useUpdateLine } from '@/api/core/lines/lines';
import type { Line, LineClass, LineSyncResult } from '@/api/core/model';
import { ErrorAlert } from '@/components/common/feedback';
import { Mono } from '@/components/common/values';
import { FormField } from '@/components/forms/form-field';
import { JalaliDateTimePicker } from '@/components/forms/jalali-date-picker';
import { TenantPicker } from '@/components/forms/tenant-picker';
import { Button } from '@/components/ui/button';
import { DialogFooter } from '@/components/ui/dialog';
import { FieldGroup } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Spinner } from '@/components/ui/spinner';
import { Switch } from '@/components/ui/switch';
import { Textarea } from '@/components/ui/textarea';
import { applyFieldErrors } from '@/lib/errors';
import { toEnglishDigits, toPersianDigits } from '@/lib/format';
import { lineClassLabel, lineStatusLabel, lineTypeLabel, optionsOf } from '@/lib/labels';
import { buildPatch } from '@/lib/patch';
import { ProviderAccountsOrderSelect, useProviderAccountsMap } from './provider-accounts-select';

const lineSchema = z
  .object({
    number: z
      .string()
      .transform((v) => toEnglishDigits(v).replace(/\s/g, ''))
      .pipe(z.string().regex(/^\d{3,20}$/, 'فقط رقم، بین ۳ تا ۲۰ رقم.')),
    type: z.enum(['sms', 'voice']),
    class: z.enum(['advertising', 'service', 'otp']),
    status: z.enum(['active', 'inactive', 'expired']),
    inbound: z.boolean(),
    providerAccountIds: z.array(z.string()).min(1, 'دست‌کم یک ارائه‌دهنده انتخاب کنید.'),
    expiresAt: z.string().nullable(),
    note: z.string().max(1000),
  })
  .refine((v) => !(v.type === 'voice' && v.inbound), { path: ['inbound'], message: 'خط صوتی پیام دریافتی ندارد.' });
type LineInput = z.input<typeof lineSchema>;
type LineValues = z.output<typeof lineSchema>;

function lineToForm(l?: Line): LineInput {
  return {
    number: l?.number ?? '',
    type: l?.type ?? 'sms',
    class: l?.class ?? 'service',
    status: l?.status ?? 'active',
    inbound: l?.inbound ?? true,
    providerAccountIds: l?.providerAccountIds ?? [],
    expiresAt: l?.expiresAt ?? null,
    note: l?.note ?? '',
  };
}

const FIELDS = ['number', 'type', 'class', 'status', 'inbound', 'providerAccountIds', 'expiresAt', 'note'];

/** Create (no `line`) or edit a line. Edits send only changed fields. */
export function LineForm({ line, onDone }: { line?: Line; onDone: () => void }) {
  const queryClient = useQueryClient();
  const form = useForm<LineInput, unknown, LineValues>({ resolver: zodResolver(lineSchema), defaultValues: lineToForm(line) });
  const create = useCreateLine({ mutation: { meta: { inlineErrors: true } } });
  const update = useUpdateLine({ mutation: { meta: { inlineErrors: true } } });
  const mutation = line ? update : create;
  const [unmatched, setUnmatched] = useState<ReturnType<typeof applyFieldErrors>>([]);
  const p = useId();
  const e = form.formState.errors;
  // Read during render: react-hook-form only tracks dirtyFields once subscribed (PATCH sends only these).
  const { dirtyFields } = form.formState;
  const type = useWatch({ control: form.control, name: 'type' });

  const onSuccess = (l: Line) => {
    void queryClient.invalidateQueries({ queryKey: getListLinesQueryKey() });
    toast.success(line ? 'خط به‌روز شد.' : `خط ${toPersianDigits(l.number)} اضافه شد.`);
    onDone();
  };
  const onError = (err: unknown) => setUnmatched(applyFieldErrors(err, form.setError, { fields: FIELDS }));

  const submit = form.handleSubmit((v) => {
    if (line) {
      const patch = buildPatch(v, dirtyFields, { nullable: ['expiresAt', 'note'], transform: { note: (n: string) => n.trim() } });
      delete patch.number;
      delete patch.type;
      if (!Object.keys(patch).length) return onDone();
      update.mutate({ lineId: line.id, data: patch }, { onSuccess, onError });
    } else {
      create.mutate(
        {
          data: {
            number: v.number,
            type: v.type,
            class: v.class,
            providerAccountIds: v.providerAccountIds,
            inbound: v.type === 'voice' ? false : v.inbound,
            ...(v.expiresAt ? { expiresAt: v.expiresAt } : {}),
            ...(v.note.trim() ? { note: v.note.trim() } : {}),
          },
        },
        { onSuccess, onError },
      );
    }
  });

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <FieldGroup className="grid gap-4 sm:grid-cols-2">
        <FormField label="شماره خط" htmlFor={`${p}-number`} error={e.number} required description="دقیقاً همان‌طور که ارائه‌دهنده می‌شناسد، مثلاً 50002123.">
          <Input id={`${p}-number`} dir="ltr" inputMode="numeric" disabled={!!line} aria-invalid={!!e.number} {...form.register('number')} />
        </FormField>
        <Controller
          control={form.control}
          name="type"
          render={({ field }) => (
            <FormField label="نوع" htmlFor={`${p}-type`}>
              <Select
                value={field.value}
                disabled={!!line}
                onValueChange={(v) => {
                  field.onChange(v);
                  form.setValue('inbound', v === 'sms', { shouldDirty: true });
                }}
              >
                <SelectTrigger id={`${p}-type`} className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {optionsOf(lineTypeLabel).map((o) => (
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
          name="class"
          render={({ field }) => (
            <FormField label="کلاس" htmlFor={`${p}-class`} description="خطوط تبلیغاتی فقط در بازه مجاز ارسال می‌کنند.">
              <Select value={field.value} onValueChange={(v) => field.onChange(v as LineClass)}>
                <SelectTrigger id={`${p}-class`} className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {optionsOf(lineClassLabel).map((o) => (
                    <SelectItem key={o.value} value={o.value}>
                      {o.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </FormField>
          )}
        />
        {line && (
          <Controller
            control={form.control}
            name="status"
            render={({ field }) => (
              <FormField label="وضعیت" htmlFor={`${p}-status`}>
                <Select value={field.value} onValueChange={field.onChange}>
                  <SelectTrigger id={`${p}-status`} className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {optionsOf(lineStatusLabel).map((o) => (
                      <SelectItem key={o.value} value={o.value}>
                        {o.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </FormField>
            )}
          />
        )}
        <Controller
          control={form.control}
          name="inbound"
          render={({ field }) => (
            <FormField
              label="دریافت پیام (MO)"
              htmlFor={`${p}-inbound`}
              orientation="horizontal"
              error={e.inbound}
              className="rounded-lg border p-3 sm:col-span-2"
              description={
                type === 'voice'
                  ? 'خط صوتی پیام دریافتی ندارد.'
                  : 'پیام‌های ارسالی به این شماره، از جمله «لغو۱۱» برای انصراف از تبلیغات، جمع‌آوری می‌شوند. خاموش کردن آن روی خط تبلیغاتی، پردازش لغو را متوقف می‌کند.'
              }
            >
              <Switch id={`${p}-inbound`} checked={field.value} onCheckedChange={field.onChange} disabled={type === 'voice'} />
            </FormField>
          )}
        />
        <Controller
          control={form.control}
          name="providerAccountIds"
          render={({ field }) => (
            <FormField label="ارائه‌دهنده‌ها (به ترتیب اولویت)" error={e.providerAccountIds} required className="sm:col-span-2">
              <ProviderAccountsOrderSelect idPrefix={`${p}-pa`} value={field.value} onChange={field.onChange} />
            </FormField>
          )}
        />
        <Controller
          control={form.control}
          name="expiresAt"
          render={({ field }) => (
            <FormField label="تاریخ انقضای خط" htmlFor={`${p}-exp`} className="sm:col-span-2">
              <JalaliDateTimePicker id={`${p}-exp`} value={field.value} onChange={field.onChange} placeholder="بدون انقضا" />
            </FormField>
          )}
        />
        <FormField label="یادداشت" htmlFor={`${p}-note`} className="sm:col-span-2">
          <Textarea id={`${p}-note`} rows={2} {...form.register('note')} />
        </FormField>
      </FieldGroup>
      {mutation.error ? <ErrorAlert error={mutation.error} extraErrors={unmatched} /> : null}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          انصراف
        </Button>
        <Button type="submit" disabled={mutation.isPending}>
          {mutation.isPending && <Spinner />}
          {line ? 'ذخیره' : 'افزودن خط'}
        </Button>
      </DialogFooter>
    </form>
  );
}

type AssignMode = 'dedicated' | 'shared' | 'none';

export function AssignForm({ line, onDone }: { line: Line; onDone: () => void }) {
  const queryClient = useQueryClient();
  const [mode, setMode] = useState<AssignMode>(line.tenantId ? 'dedicated' : line.shared ? 'shared' : 'none');
  const [tenantId, setTenantId] = useState<string | null>(line.tenantId ?? null);
  const [touched, setTouched] = useState(false);
  const assign = useAssignLine({ mutation: { meta: { inlineErrors: true } } });
  const p = useId();
  const tenantMissing = mode === 'dedicated' && !tenantId;

  return (
    <form
      noValidate
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        setTouched(true);
        if (tenantMissing) return;
        assign.mutate(
          { lineId: line.id, data: { tenantId: mode === 'dedicated' ? tenantId : null, shared: mode === 'shared' } },
          {
            onSuccess: () => {
              void queryClient.invalidateQueries({ queryKey: getListLinesQueryKey() });
              toast.success('تخصیص خط به‌روز شد.');
              onDone();
            },
          },
        );
      }}
    >
      <RadioGroup value={mode} onValueChange={(v) => setMode(v as AssignMode)} aria-label="نوع تخصیص">
        {(
          [
            ['dedicated', 'اختصاصی یک مشتری'],
            ['shared', 'مخزن اشتراکی'],
            ['none', 'بدون تخصیص'],
          ] as const
        ).map(([v, label]) => (
          <div key={v} className="flex items-center gap-2">
            <RadioGroupItem id={`${p}-${v}`} value={v} />
            <Label htmlFor={`${p}-${v}`} className="font-normal">
              {label}
            </Label>
          </div>
        ))}
      </RadioGroup>
      {mode === 'dedicated' && (
        <FormField label="مشتری" htmlFor={`${p}-tenant`} error={touched && tenantMissing ? 'مشتری را انتخاب کنید.' : undefined} required>
          <TenantPicker id={`${p}-tenant`} value={tenantId} onChange={setTenantId} invalid={touched && tenantMissing} />
        </FormField>
      )}
      {assign.error ? <ErrorAlert error={assign.error} /> : null}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          انصراف
        </Button>
        <Button type="submit" disabled={assign.isPending}>
          {assign.isPending && <Spinner />}
          ذخیره تخصیص
        </Button>
      </DialogFooter>
    </form>
  );
}

function SyncResultView({ result }: { result: LineSyncResult }) {
  const groups = [
    { title: 'خطوط جدید (غیرفعال اضافه می‌شوند)', items: result.created },
    { title: 'خطوط موجود که به این حساب متصل می‌شوند', items: result.linked },
    { title: 'متصل به این حساب ولی در فهرست ارائه‌دهنده نیست (بدون تغییر)', items: result.missing },
  ];
  return (
    <div className="flex flex-col gap-3 rounded-lg border p-3 text-sm" aria-live="polite">
      <p className="font-medium">{result.dryRun ? 'پیش‌نمایش (هنوز چیزی ذخیره نشده)' : 'همگام‌سازی انجام شد'}</p>
      {groups.map((g) => (
        <div key={g.title}>
          <p className="text-muted-foreground">
            {g.title}: {toPersianDigits(g.items.length)}
          </p>
          {g.items.length > 0 && (
            <ul className="mt-1 flex flex-wrap gap-1.5">
              {g.items.map((i) => (
                <li key={i.number} className="rounded bg-muted px-1.5 py-0.5">
                  <Mono>{i.number}</Mono> <span className="text-xs text-muted-foreground">{lineTypeLabel[i.type]}</span>
                </li>
              ))}
            </ul>
          )}
        </div>
      ))}
      <p className="text-muted-foreground">بدون تغییر: {toPersianDigits(result.unchanged)}</p>
    </div>
  );
}

export function SyncLinesForm({ initialAccountId, onDone }: { initialAccountId?: string; onDone: () => void }) {
  const queryClient = useQueryClient();
  const { accounts, allowed } = useProviderAccountsMap();
  const [accountId, setAccountId] = useState(initialAccountId ?? '');
  const [defaultClass, setDefaultClass] = useState<LineClass>('service');
  const sync = useSyncProviderLines({ mutation: { meta: { inlineErrors: true } } });
  const p = useId();
  const eligible = accounts.filter((a) => a.kind !== 'smpp');

  const run = (dryRun: boolean) =>
    sync.mutate(
      { providerAccountId: accountId, data: { defaultClass, dryRun } },
      {
        onSuccess: (r) => {
          if (!r.dryRun) {
            void queryClient.invalidateQueries({ queryKey: getListLinesQueryKey() });
            toast.success('خطوط همگام شد.');
          }
        },
      },
    );

  return (
    <div className="flex flex-col gap-4">
      {!allowed ? (
        <p className="text-sm text-muted-foreground">برای همگام‌سازی، مجوز مشاهده ارائه‌دهنده‌ها لازم است.</p>
      ) : (
        <div className="grid gap-4 sm:grid-cols-2">
          <FormField label="حساب ارائه‌دهنده" htmlFor={`${p}-acc`} description="حساب‌های SMPP فقط در درگاه ساخته می‌شوند و از اینجا همگام نمی‌شوند.">
            <Select
              value={accountId}
              onValueChange={(v) => {
                setAccountId(v);
                sync.reset();
              }}
            >
              <SelectTrigger id={`${p}-acc`} className="w-full">
                <SelectValue placeholder="انتخاب کنید" />
              </SelectTrigger>
              <SelectContent>
                {eligible.map((a) => (
                  <SelectItem key={a.id} value={a.id}>
                    {a.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </FormField>
          <FormField label="کلاس خطوط جدید" htmlFor={`${p}-cls`}>
            <Select value={defaultClass} onValueChange={(v) => setDefaultClass(v as LineClass)}>
              <SelectTrigger id={`${p}-cls`} className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {optionsOf(lineClassLabel).map((o) => (
                  <SelectItem key={o.value} value={o.value}>
                    {o.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </FormField>
        </div>
      )}
      {sync.data && <SyncResultView result={sync.data} />}
      {sync.error ? <ErrorAlert error={sync.error} /> : null}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          بستن
        </Button>
        <Button type="button" variant="secondary" disabled={!accountId || sync.isPending} onClick={() => run(true)}>
          {sync.isPending && sync.variables?.data.dryRun && <Spinner />}
          پیش‌نمایش
        </Button>
        <Button type="button" disabled={!accountId || sync.isPending || !sync.data?.dryRun} onClick={() => run(false)}>
          {sync.isPending && !sync.variables?.data.dryRun && <Spinner />}
          اعمال همگام‌سازی
        </Button>
      </DialogFooter>
    </div>
  );
}
