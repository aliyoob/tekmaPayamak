'use client';

import { Controller, type UseFormReturn, useWatch } from 'react-hook-form';
import { z } from 'zod';
import { useListPriceLists } from '@/api/core/price-lists/price-lists';
import { useGetSettings } from '@/api/core/settings/settings';
import type { Tenant, TenantCreate } from '@/api/core/model';
import { FormField } from '@/components/forms/form-field';
import { IntegerInput } from '@/components/forms/inputs';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Switch } from '@/components/ui/switch';
import { Textarea } from '@/components/ui/textarea';
import { FieldGroup } from '@/components/ui/field';
import { useCan } from '@/features/auth/session';
import { formatNumber, normalizeMobile, toEnglishDigits } from '@/lib/format';
import { tenantTypeLabel } from '@/lib/labels';

const DEFAULT_LIST = 'default';

export const tenantSchema = z.object({
  name: z.string().trim().min(2, 'نام باید دست‌کم ۲ نویسه باشد.').max(200, 'نام حداکثر ۲۰۰ نویسه است.'),
  type: z.enum(['individual', 'company']),
  nationalId: z
    .string()
    .transform((v) => toEnglishDigits(v).trim())
    .refine((v) => v === '' || /^\d{10,11}$/.test(v), 'کد ملی ۱۰ رقم و شناسه ملی ۱۱ رقم است.'),
  contactName: z.string(),
  contactMobile: z.string().refine((v) => normalizeMobile(v) !== null, 'شماره موبایل معتبر ایرانی وارد کنید (مثلاً ۰۹۱۲۳۴۵۶۷۸۹).'),
  contactEmail: z
    .string()
    .trim()
    .refine((v) => v === '' || z.email().safeParse(v).success, 'ایمیل نامعتبر است.'),
  priceListId: z.string(),
  dailyMessageLimit: z.number().int().min(1, 'حداقل ۱').nullable(),
  maxTps: z.number().int().min(1, 'حداقل ۱').nullable(),
  refundUndelivered: z.boolean(),
  note: z.string(),
});

export type TenantFormInput = z.input<typeof tenantSchema>;
export type TenantFormValues = z.output<typeof tenantSchema>;

export const emptyTenantForm: TenantFormInput = {
  name: '',
  type: 'company',
  nationalId: '',
  contactName: '',
  contactMobile: '',
  contactEmail: '',
  priceListId: DEFAULT_LIST,
  dailyMessageLimit: null,
  maxTps: null,
  refundUndelivered: false,
  note: '',
};

export function tenantToForm(t: Tenant): TenantFormInput {
  return {
    name: t.name,
    type: t.type,
    nationalId: t.nationalId ?? '',
    contactName: t.contactName ?? '',
    contactMobile: t.contactMobile ? `0${t.contactMobile.slice(2)}` : '',
    contactEmail: t.contactEmail ?? '',
    priceListId: t.priceListId ?? DEFAULT_LIST,
    dailyMessageLimit: t.dailyMessageLimit ?? null,
    maxTps: t.maxTps ?? null,
    refundUndelivered: t.refundUndelivered,
    note: t.note ?? '',
  };
}

export function formToCreate(v: TenantFormValues): TenantCreate {
  return {
    name: v.name,
    type: v.type,
    contactMobile: normalizeMobile(v.contactMobile)!,
    refundUndelivered: v.refundUndelivered,
    ...(v.nationalId ? { nationalId: v.nationalId } : {}),
    ...(v.contactName.trim() ? { contactName: v.contactName.trim() } : {}),
    ...(v.contactEmail ? { contactEmail: v.contactEmail } : {}),
    ...(v.priceListId !== DEFAULT_LIST ? { priceListId: v.priceListId } : {}),
    ...(v.dailyMessageLimit ? { dailyMessageLimit: v.dailyMessageLimit } : {}),
    ...(v.maxTps ? { maxTps: v.maxTps } : {}),
    ...(v.note.trim() ? { note: v.note.trim() } : {}),
  };
}

/** Transforms for buildPatch (empty → null where the spec allows it). */
export const tenantPatchOptions = {
  nullable: ['nationalId', 'contactName', 'contactEmail', 'priceListId', 'dailyMessageLimit', 'maxTps', 'note'] as const,
  transform: {
    contactMobile: (v: string) => normalizeMobile(v),
    contactName: (v: string) => v.trim(),
    note: (v: string) => v.trim(),
    priceListId: (v: string) => (v === DEFAULT_LIST ? null : v),
  },
};

export function TenantFormFields({ form, mode }: { form: UseFormReturn<TenantFormInput, unknown, TenantFormValues>; mode: 'create' | 'edit' }) {
  const { can } = useCan();
  const lists = useListPriceLists({ limit: 200 }, { query: { enabled: can('pricelists.read'), staleTime: 60_000 } });
  const settings = useGetSettings({ query: { enabled: can('settings.read'), staleTime: 60_000 } });
  const e = form.formState.errors;
  const id = (k: string) => `tenant-${mode}-${k}`;
  const priceListId = useWatch({ control: form.control, name: 'priceListId' });
  const knownList = priceListId === DEFAULT_LIST || lists.data?.items.some((l) => l.id === priceListId);

  return (
    <FieldGroup className="grid gap-4 sm:grid-cols-2">
      <FormField label="نام مشتری" htmlFor={id('name')} error={e.name} required className="sm:col-span-2">
        <Input id={id('name')} aria-invalid={!!e.name} {...form.register('name')} />
      </FormField>
      {mode === 'create' && (
        <FormField label="نوع" htmlFor={id('type')}>
          <Controller
            control={form.control}
            name="type"
            render={({ field }) => (
              <Select value={field.value} onValueChange={field.onChange}>
                <SelectTrigger id={id('type')} className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {(['company', 'individual'] as const).map((t) => (
                    <SelectItem key={t} value={t}>
                      {tenantTypeLabel[t]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
          />
        </FormField>
      )}
      <FormField label="کد ملی / شناسه ملی" htmlFor={id('nationalId')} error={e.nationalId} description="۱۰ رقم برای حقیقی، ۱۱ رقم برای حقوقی">
        <Input id={id('nationalId')} dir="ltr" inputMode="numeric" aria-invalid={!!e.nationalId} {...form.register('nationalId')} />
      </FormField>
      <FormField label="نام رابط" htmlFor={id('contactName')}>
        <Input id={id('contactName')} {...form.register('contactName')} />
      </FormField>
      <FormField label="موبایل رابط" htmlFor={id('contactMobile')} error={e.contactMobile} required>
        <Input
          id={id('contactMobile')}
          dir="ltr"
          inputMode="tel"
          placeholder="09121234567"
          aria-invalid={!!e.contactMobile}
          {...form.register('contactMobile')}
        />
      </FormField>
      <FormField label="ایمیل رابط" htmlFor={id('contactEmail')} error={e.contactEmail}>
        <Input id={id('contactEmail')} dir="ltr" type="email" aria-invalid={!!e.contactEmail} {...form.register('contactEmail')} />
      </FormField>
      <FormField label="تعرفه" htmlFor={id('priceListId')} description={can('pricelists.read') ? undefined : 'برای تغییر تعرفه مجوز مشاهده تعرفه‌ها لازم است.'}>
        <Controller
          control={form.control}
          name="priceListId"
          render={({ field }) => (
            <Select value={field.value} onValueChange={field.onChange} disabled={!can('pricelists.read')}>
              <SelectTrigger id={id('priceListId')} className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={DEFAULT_LIST}>تعرفه پیش‌فرض سامانه</SelectItem>
                {!knownList && <SelectItem value={field.value}>تعرفه فعلی</SelectItem>}
                {lists.data?.items.map((l) => (
                  <SelectItem key={l.id} value={l.id}>
                    {l.name}
                    {l.isDefault ? ' (پیش‌فرض)' : ''}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          )}
        />
      </FormField>
      <FormField
        label="سقف پیام روزانه"
        htmlFor={id('dailyMessageLimit')}
        error={e.dailyMessageLimit}
        description={`خالی = پیش‌فرض سامانه${settings.data ? ` (${formatNumber(settings.data.defaultDailyMessageLimit)})` : ''}`}
      >
        <Controller
          control={form.control}
          name="dailyMessageLimit"
          render={({ field }) => (
            <IntegerInput id={id('dailyMessageLimit')} value={field.value} onChange={field.onChange} onBlur={field.onBlur} invalid={!!e.dailyMessageLimit} />
          )}
        />
      </FormField>
      <FormField
        label="حداکثر پیام در ثانیه (TPS)"
        htmlFor={id('maxTps')}
        error={e.maxTps}
        description={`خالی = پیش‌فرض سامانه${settings.data ? ` (${formatNumber(settings.data.defaultMaxTps)})` : ''}`}
      >
        <Controller
          control={form.control}
          name="maxTps"
          render={({ field }) => <IntegerInput id={id('maxTps')} value={field.value} onChange={field.onChange} onBlur={field.onBlur} invalid={!!e.maxTps} />}
        />
      </FormField>
      <Controller
        control={form.control}
        name="refundUndelivered"
        render={({ field }) => (
          <FormField
            label="بازگشت هزینه پیام‌های تحویل‌نشده"
            htmlFor={id('refund')}
            orientation="horizontal"
            className="rounded-lg border p-3 sm:col-span-2"
            description="پیام‌های UNDELIVERED، EXPIRED و UNKNOWN بازپرداخت شوند (پیش‌فرض بازار: خیر). رد شده‌ها و FAILED همیشه بازپرداخت می‌شوند."
          >
            <Switch id={id('refund')} checked={field.value} onCheckedChange={field.onChange} />
          </FormField>
        )}
      />
      <FormField label="یادداشت داخلی" htmlFor={id('note')} className="sm:col-span-2">
        <Textarea id={id('note')} rows={2} {...form.register('note')} />
      </FormField>
    </FieldGroup>
  );
}
