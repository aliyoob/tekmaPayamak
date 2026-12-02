'use client';

import { zodResolver } from '@hookform/resolvers/zod';
import { useQueryClient } from '@tanstack/react-query';
import { PlusIcon, ShieldAlertIcon, Trash2Icon } from 'lucide-react';
import { useId, useState } from 'react';
import { Controller, useFieldArray, useForm, type Control, type FieldErrors, type UseFormRegister, useWatch } from 'react-hook-form';
import { toast } from 'sonner';
import { z } from 'zod';
import {
  getGetProviderAccountQueryKey,
  getListProviderAccountsQueryKey,
  useCreateProviderAccount,
  useListProviderKinds,
  useUpdateProviderAccount,
} from '@/api/core/provider-accounts/provider-accounts';
import type { ProviderAccount, ProviderAccountUpdate, ProviderKind } from '@/api/core/model';
import { isApiError } from '@/api/fetcher';
import { ErrorAlert } from '@/components/common/feedback';
import { FormField } from '@/components/forms/form-field';
import { IntegerInput } from '@/components/forms/inputs';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { FieldGroup, FieldLegend, FieldSet } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Spinner } from '@/components/ui/spinner';
import { Switch } from '@/components/ui/switch';
import { Textarea } from '@/components/ui/textarea';
import { applyFieldErrors, problemMessages } from '@/lib/errors';
import { optionsOf, providerKindLabel, providerPlacementLabel, providerRejectionStatusLabel, smppBindTypeLabel, smppConcatModeLabel } from '@/lib/labels';
import { configFormSchema, configToForm, emptyConfig, endpointOf, formToConfig, OFFICIAL_PISHGAM_URL, secretLabel, type ConfigForm } from './provider-config';

const accountSchema = z.object({
  name: z.string().trim().min(2, 'دست‌کم ۲ نویسه.').max(100, 'حداکثر ۱۰۰ نویسه.'),
  secret: z.string(),
  maxQps: z.number().int().min(1, 'حداقل ۱').nullable(),
  maxConcurrency: z.number().int().min(1, 'حداقل ۱').nullable(),
  config: configFormSchema,
});
type AccountValues = z.infer<typeof accountSchema>;

type Ctl = Control<AccountValues>;
type Errs = FieldErrors<AccountValues>;

function IntField({
  control,
  name,
  label,
  error,
  description,
  id,
  placeholder,
}: {
  control: Ctl;
  name: string;
  label: string;
  error?: { message?: string };
  description?: string;
  id: string;
  placeholder?: string;
}) {
  return (
    <Controller
      control={control}
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
      name={name as any}
      render={({ field }) => (
        <FormField label={label} htmlFor={id} error={error} description={description}>
          <IntegerInput
            id={id}
            value={field.value as number | null}
            onChange={field.onChange}
            onBlur={field.onBlur}
            invalid={!!error}
            placeholder={placeholder}
          />
        </FormField>
      )}
    />
  );
}

function PishgamFields({ register, control, errors, p }: { register: UseFormRegister<AccountValues>; control: Ctl; errors: Errs; p: string }) {
  const e = errors.config as FieldErrors<Extract<ConfigForm, { kind: 'pishgamrayan_ws' }>> | undefined;
  return (
    <>
      <FormField
        label="نشانی وب‌سرویس"
        htmlFor={`${p}-url`}
        error={e?.baseUrl}
        className="sm:col-span-2"
        description={`خالی = نشانی رسمی ${OFFICIAL_PISHGAM_URL}. نشانی دیگر باید در فهرست مجاز سرور (PROVIDER_BASE_URL_ALLOWLIST) باشد.`}
      >
        <Input id={`${p}-url`} dir="ltr" placeholder={OFFICIAL_PISHGAM_URL} aria-invalid={!!e?.baseUrl} {...register('config.baseUrl')} />
      </FormField>
      <IntField
        control={control}
        name="config.timeoutSeconds"
        id={`${p}-to`}
        label="مهلت هر درخواست (ثانیه)"
        error={e?.timeoutSeconds}
        description="۱ تا ۶۰؛ پیش‌فرض ۳۰. سقف سرور (PROVIDER_HTTP_TIMEOUT) هم اعمال می‌شود."
      />
    </>
  );
}

function SmppFields({ register, control, errors, p }: { register: UseFormRegister<AccountValues>; control: Ctl; errors: Errs; p: string }) {
  const e = errors.config as FieldErrors<Extract<ConfigForm, { kind: 'smpp' }>> | undefined;
  return (
    <>
      <FormField label="میزبان (host)" htmlFor={`${p}-host`} error={e?.host} required>
        <Input id={`${p}-host`} dir="ltr" aria-invalid={!!e?.host} {...register('config.host')} />
      </FormField>
      <IntField control={control} name="config.port" id={`${p}-port`} label="پورت" error={e?.port} description="پیش‌فرض ۲۷۷۵" />
      <FormField label="system_id" htmlFor={`${p}-sid`} error={e?.systemId} required>
        <Input id={`${p}-sid`} dir="ltr" maxLength={15} aria-invalid={!!e?.systemId} {...register('config.systemId')} />
      </FormField>
      <FormField label="system_type" htmlFor={`${p}-stype`} error={e?.systemType}>
        <Input id={`${p}-stype`} dir="ltr" maxLength={12} {...register('config.systemType')} />
      </FormField>
      <Controller
        control={control}
        name="config.bindType"
        render={({ field }) => (
          <FormField label="نوع bind" htmlFor={`${p}-bt`}>
            <Select value={field.value as string} onValueChange={field.onChange}>
              <SelectTrigger id={`${p}-bt`} className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {optionsOf(smppBindTypeLabel).map((o) => (
                  <SelectItem key={o.value} value={o.value}>
                    {o.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </FormField>
        )}
      />
      <IntField control={control} name="config.binds" id={`${p}-binds`} label="تعداد bind" error={e?.binds} description="۱ تا ۱۶ (برای TX+RX در هر جهت)" />
      <IntField control={control} name="config.tps" id={`${p}-tps`} label="حداکثر submit در ثانیه" error={e?.tps} description="در مجموع همه bindها" />
      <IntField control={control} name="config.windowSize" id={`${p}-win`} label="اندازه پنجره" error={e?.windowSize} description="PDUهای بی‌پاسخ در هر bind" />
      <IntField control={control} name="config.enquireLinkSeconds" id={`${p}-el`} label="فاصله enquire_link (ثانیه)" error={e?.enquireLinkSeconds} />
      <Controller
        control={control}
        name="config.concatMode"
        render={({ field }) => (
          <FormField label="پیام چندبخشی" htmlFor={`${p}-cm`}>
            <Select value={field.value as string} onValueChange={field.onChange}>
              <SelectTrigger id={`${p}-cm`} className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {optionsOf(smppConcatModeLabel).map((o) => (
                  <SelectItem key={o.value} value={o.value}>
                    {o.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </FormField>
        )}
      />
      <FieldSet className="sm:col-span-2">
        <FieldLegend variant="label">TON / NPI</FieldLegend>
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
          <IntField control={control} name="config.sourceTon" id={`${p}-st`} label="TON مبدأ" error={e?.sourceTon} />
          <IntField control={control} name="config.sourceNpi" id={`${p}-sn`} label="NPI مبدأ" error={e?.sourceNpi} />
          <IntField control={control} name="config.destTon" id={`${p}-dt`} label="TON مقصد" error={e?.destTon} />
          <IntField control={control} name="config.destNpi" id={`${p}-dn`} label="NPI مقصد" error={e?.destNpi} />
        </div>
      </FieldSet>
      <FormField label="یادداشت IP خروجی" htmlFor={`${p}-eg`} className="sm:col-span-2" description="مثلاً کدام IP یا VPN نزد اپراتور ثبت شده است.">
        <Textarea id={`${p}-eg`} rows={2} maxLength={500} {...register('config.egressNote')} />
      </FormField>
    </>
  );
}

function FakeFields({ register, control, errors, p }: { register: UseFormRegister<AccountValues>; control: Ctl; errors: Errs; p: string }) {
  const e = errors.config as FieldErrors<Extract<ConfigForm, { kind: 'fake' }>> | undefined;
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const rejects = useFieldArray({ control, name: 'config.reject' as any });
  return (
    <>
      <Alert className="sm:col-span-2">
        <ShieldAlertIcon />
        <AlertDescription>فقط در محیط dev/test وجود دارد؛ گزینه‌ای که خالی بماند، مقدار فعلی نمونه در حال اجرا را نگه می‌دارد.</AlertDescription>
      </Alert>
      <Controller
        control={control}
        name="config.autoDeliver"
        render={({ field }) => (
          <FormField
            label="تحویل خودکار"
            htmlFor={`${p}-ad`}
            orientation="horizontal"
            className="rounded-lg border p-3"
            description="پس از مهلت زیر، وضعیت DELIVERED گزارش می‌شود."
          >
            <Switch id={`${p}-ad`} checked={field.value as boolean} onCheckedChange={field.onChange} />
          </FormField>
        )}
      />
      <FormField label="مهلت تحویل" htmlFor={`${p}-ada`} error={e?.autoDeliverAfter} description="مدت Go، مثلاً 10s یا 1m30s">
        <Input id={`${p}-ada`} dir="ltr" {...register('config.autoDeliverAfter')} />
      </FormField>
      <IntField
        control={control}
        name="config.maxRecipientsPerCall"
        id={`${p}-mr`}
        label="حداکثر گیرنده در هر فراخوانی"
        error={e?.maxRecipientsPerCall}
        description="۰ = نامحدود"
      />
      <IntField
        control={control}
        name="config.maxTotalParts"
        id={`${p}-mp`}
        label="حداکثر بخش در هر فراخوانی"
        error={e?.maxTotalParts}
        description="۰ = نامحدود"
      />
      <IntField
        control={control}
        name="config.inboundPageSize"
        id={`${p}-ip`}
        label="اندازه صفحه پیام دریافتی"
        error={e?.inboundPageSize}
        description="۰ = نامحدود"
      />
      <FieldSet className="sm:col-span-2">
        <FieldLegend variant="label">گیرنده‌هایی که رد می‌شوند</FieldLegend>
        <ul className="flex flex-col gap-2">
          {rejects.fields.map((f, i) => (
            <li key={f.id} className="flex flex-wrap items-start gap-2">
              <div className="flex flex-col gap-1">
                <Input dir="ltr" aria-label="شماره" placeholder="09120000000" className="w-44" {...register(`config.reject.${i}.msisdn` as 'name')} />
                {e?.reject?.[i]?.msisdn && <p className="text-xs text-destructive">{e.reject[i]!.msisdn!.message}</p>}
              </div>
              <Controller
                control={control}
                // eslint-disable-next-line @typescript-eslint/no-explicit-any
                name={`config.reject.${i}.status` as any}
                render={({ field }) => (
                  <Select value={field.value as string} onValueChange={field.onChange}>
                    <SelectTrigger aria-label="وضعیت رد" className="w-52">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {optionsOf(providerRejectionStatusLabel).map((o) => (
                        <SelectItem key={o.value} value={o.value}>
                          {o.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                )}
              />
              <Button type="button" variant="ghost" size="icon" aria-label="حذف" onClick={() => rejects.remove(i)}>
                <Trash2Icon className="text-destructive" />
              </Button>
            </li>
          ))}
        </ul>
        <Button type="button" variant="outline" size="sm" className="w-fit" onClick={() => rejects.append({ msisdn: '', status: 'REJECTED_BLACKLIST' })}>
          <PlusIcon /> افزودن گیرنده
        </Button>
      </FieldSet>
    </>
  );
}

/** Create (no `account`) or edit a provider account; config is typed per kind. */
export function ProviderAccountForm({ account, onDone }: { account?: ProviderAccount; onDone: (a?: ProviderAccount) => void }) {
  const queryClient = useQueryClient();
  const kinds = useListProviderKinds({ query: { staleTime: 5 * 60_000 } });
  const form = useForm<AccountValues>({
    resolver: zodResolver(accountSchema),
    defaultValues: {
      name: account?.name ?? '',
      secret: '',
      maxQps: account?.maxQps ?? null,
      maxConcurrency: account?.maxConcurrency ?? null,
      config: account ? configToForm(account.config) : emptyConfig('pishgamrayan_ws'),
    },
  });
  const create = useCreateProviderAccount({ mutation: { meta: { inlineErrors: true } } });
  const update = useUpdateProviderAccount({ mutation: { meta: { inlineErrors: true } } });
  const mutation = account ? update : create;
  const [unmatched, setUnmatched] = useState<ReturnType<typeof applyFieldErrors>>([]);
  const p = useId();
  const e = form.formState.errors;
  // Read during render: react-hook-form only tracks dirtyFields once subscribed (PATCH sends only these).
  const { dirtyFields } = form.formState;
  const kind = useWatch({ control: form.control, name: 'config.kind' });
  const placement = kinds.data?.items.find((k) => k.kind === kind)?.placement;

  const onError = (err: unknown) => {
    if (isApiError(err) && err.code === 'secret_required_on_endpoint_change') {
      form.setError('secret', { message: problemMessages.secret_required_on_endpoint_change });
      return;
    }
    if (isApiError(err) && err.code === 'base_url_not_allowed') {
      form.setError('config.baseUrl' as 'name', { message: problemMessages.base_url_not_allowed });
      return;
    }
    const configFields = Object.keys(form.getValues('config')).map((k) => `config.${k}`);
    setUnmatched(applyFieldErrors(err, form.setError, { fields: ['name', 'secret', 'maxQps', 'maxConcurrency', ...configFields] }));
  };

  const submit = form.handleSubmit((v) => {
    const config = formToConfig(v.config);
    if (account) {
      const dirty = dirtyFields;
      const patch: ProviderAccountUpdate = {};
      if (dirty.name) patch.name = v.name.trim();
      if (dirty.maxQps) patch.maxQps = v.maxQps;
      if (dirty.maxConcurrency) patch.maxConcurrency = v.maxConcurrency;
      if (dirty.config) patch.config = config;
      if (v.secret) patch.secret = v.secret;
      if (patch.config && !patch.secret && endpointOf(config) !== endpointOf(account.config)) {
        form.setError('secret', { message: problemMessages.secret_required_on_endpoint_change });
        return;
      }
      if (!Object.keys(patch).length) return onDone();
      update.mutate(
        { providerAccountId: account.id, data: patch },
        {
          onSuccess: (a) => {
            queryClient.setQueryData(getGetProviderAccountQueryKey(a.id), a);
            void queryClient.invalidateQueries({ queryKey: getListProviderAccountsQueryKey() });
            toast.success('حساب به‌روز شد.');
            onDone(a);
          },
          onError,
        },
      );
    } else {
      create.mutate(
        {
          data: {
            name: v.name.trim(),
            config,
            ...(v.secret ? { secret: v.secret } : {}),
            ...(v.maxQps ? { maxQps: v.maxQps } : {}),
            ...(v.maxConcurrency ? { maxConcurrency: v.maxConcurrency } : {}),
          },
        },
        {
          onSuccess: (a) => {
            void queryClient.invalidateQueries({ queryKey: getListProviderAccountsQueryKey() });
            toast.success(`حساب «${a.name}» ساخته شد.`);
            onDone(a);
          },
          onError,
        },
      );
    }
  });

  const fieldProps = { register: form.register, control: form.control, errors: e, p };

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <FieldGroup className="grid gap-4 sm:grid-cols-2">
        <FormField label="نوع ارائه‌دهنده" htmlFor={`${p}-kind`} description={placement ? `ساخته می‌شود: ${providerPlacementLabel[placement]}` : undefined}>
          <Select value={kind} disabled={!!account} onValueChange={(k) => form.setValue('config', emptyConfig(k as ProviderKind), { shouldDirty: true })}>
            <SelectTrigger id={`${p}-kind`} className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {(kinds.data?.items ?? [{ kind }]).map((k) => (
                <SelectItem key={k.kind} value={k.kind}>
                  {providerKindLabel[k.kind]}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </FormField>
        <FormField label="نام حساب" htmlFor={`${p}-name`} error={e.name} required>
          <Input id={`${p}-name`} aria-invalid={!!e.name} {...form.register('name')} />
        </FormField>

        {(kind === 'pishgamrayan_ws' || kind === 'pishgamrayan_smart') && <PishgamFields {...fieldProps} />}
        {kind === 'smpp' && <SmppFields {...fieldProps} />}
        {kind === 'fake' && <FakeFields {...fieldProps} />}

        <FormField
          label={account ? `${secretLabel[kind]} جدید` : secretLabel[kind]}
          htmlFor={`${p}-secret`}
          error={e.secret}
          className="sm:col-span-2"
          description={
            account
              ? `${account.hasSecret ? 'مقدار ذخیره‌شده هرگز نمایش داده نمی‌شود؛ خالی = بدون تغییر.' : 'هنوز ثبت نشده است.'} با تغییر نشانی/میزبان/پورت/system_id باید دوباره وارد شود.`
              : 'فقط‌نوشتنی: رمزنگاری‌شده ذخیره می‌شود و دیگر قابل مشاهده نیست.'
          }
        >
          <Input id={`${p}-secret`} type="password" dir="ltr" autoComplete="new-password" aria-invalid={!!e.secret} {...form.register('secret')} />
        </FormField>
        <IntField control={form.control} name="maxQps" id={`${p}-qps`} label="حداکثر درخواست در ثانیه" error={e.maxQps} description="خالی = پیش‌فرض" />
        <IntField
          control={form.control}
          name="maxConcurrency"
          id={`${p}-conc`}
          label="حداکثر درخواست هم‌زمان"
          error={e.maxConcurrency}
          description="خالی = پیش‌فرض"
        />
      </FieldGroup>
      {mutation.error && !isApiError(mutation.error) ? <ErrorAlert error={mutation.error} /> : null}
      {mutation.error && isApiError(mutation.error) && !['secret_required_on_endpoint_change', 'base_url_not_allowed'].includes(mutation.error.code) ? (
        <ErrorAlert error={mutation.error} extraErrors={unmatched} />
      ) : null}
      <div className="flex flex-wrap justify-end gap-2">
        <Button type="button" variant="outline" onClick={() => onDone()}>
          انصراف
        </Button>
        <Button type="submit" disabled={mutation.isPending}>
          {mutation.isPending && <Spinner />}
          {account ? 'ذخیره تغییرات' : 'ایجاد حساب'}
        </Button>
      </div>
    </form>
  );
}
