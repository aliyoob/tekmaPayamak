'use client';

import { zodResolver } from '@hookform/resolvers/zod';
import { useQueryClient } from '@tanstack/react-query';
import { PlusIcon, SaveIcon, Trash2Icon, Undo2Icon } from 'lucide-react';
import { useEffect, useId, useState } from 'react';
import { Controller, useFieldArray, useForm, useWatch } from 'react-hook-form';
import { toast } from 'sonner';
import { z } from 'zod';
import { getGetSettingsQueryKey, useGetSettings, useUpdateSettings } from '@/api/core/settings/settings';
import type { Settings } from '@/api/core/model';
import { ErrorAlert, QueryError, RequirePermission } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { FormField } from '@/components/forms/form-field';
import { IntegerInput } from '@/components/forms/inputs';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { FieldGroup } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Skeleton } from '@/components/ui/skeleton';
import { Spinner } from '@/components/ui/spinner';
import { Switch } from '@/components/ui/switch';
import { useCan } from '@/features/auth/session';
import { applyFieldErrors } from '@/lib/errors';
import { formatMobile, formatMinutesOfDay, normalizeMobile, toEnglishDigits, toPersianDigits } from '@/lib/format';
import { minutesToTime, timeToMinutes } from '@/lib/tehran-time';

const timeField = (max: number) =>
  z
    .string()
    .transform((v) => toEnglishDigits(v).trim())
    .refine((v) => {
      const m = timeToMinutes(v);
      return m !== null && m <= max;
    }, 'ساعت را به شکل ۰۸:۰۰ وارد کنید.');

const settingsSchema = z.object({
  start: timeField(1439),
  end: timeField(1440),
  defaultDailyMessageLimit: z
    .number({ error: 'الزامی' })
    .int()
    .min(1, 'حداقل ۱')
    .nullable()
    .refine((v) => v !== null, 'الزامی'),
  defaultMaxTps: z
    .number({ error: 'الزامی' })
    .int()
    .min(1, 'حداقل ۱')
    .nullable()
    .refine((v) => v !== null, 'الزامی'),
  blockLinksOnAdvertising: z.boolean(),
  requireAdminTotp: z.boolean(),
  alertMobiles: z.array(z.object({ value: z.string().refine((v) => normalizeMobile(v) !== null, 'شماره موبایل معتبر نیست.') })),
});
type SettingsInput = z.input<typeof settingsSchema>;
type SettingsValues = z.output<typeof settingsSchema>;

function toForm(s: Settings): SettingsInput {
  return {
    start: toPersianDigits(minutesToTime(s.advertisingWindow.start)),
    end: toPersianDigits(minutesToTime(s.advertisingWindow.end)),
    defaultDailyMessageLimit: s.defaultDailyMessageLimit,
    defaultMaxTps: s.defaultMaxTps,
    blockLinksOnAdvertising: s.blockLinksOnAdvertising,
    requireAdminTotp: s.requireAdminTotp,
    alertMobiles: s.alertMobiles.map((m) => ({ value: `0${m.slice(2)}` })),
  };
}

export function describeWindow(start: number, end: number) {
  if (start === end) return 'ارسال تبلیغاتی همیشه بسته است.';
  if (start === 0 && end === 1440) return 'ارسال تبلیغاتی در تمام شبانه‌روز مجاز است.';
  const wraps = start > end;
  return `ارسال تبلیغاتی از ${formatMinutesOfDay(start)} تا ${formatMinutesOfDay(end)}${wraps ? ' (روز بعد)' : ''} به وقت تهران مجاز است.`;
}

function SettingsForm({ settings }: { settings: Settings }) {
  const { can } = useCan();
  const queryClient = useQueryClient();
  const editable = can('settings.manage');
  const form = useForm<SettingsInput, unknown, SettingsValues>({ resolver: zodResolver(settingsSchema), defaultValues: toForm(settings) });
  const mobiles = useFieldArray({ control: form.control, name: 'alertMobiles' });
  const update = useUpdateSettings({ mutation: { meta: { inlineErrors: true } } });
  const [unmatched, setUnmatched] = useState<ReturnType<typeof applyFieldErrors>>([]);
  const p = useId();
  const e = form.formState.errors;

  useEffect(() => {
    if (!form.formState.isDirty) form.reset(toForm(settings));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [settings]);

  const [startText, endText] = useWatch({ control: form.control, name: ['start', 'end'] });
  const start = timeToMinutes(toEnglishDigits(startText));
  const end = timeToMinutes(toEnglishDigits(endText));

  const submit = form.handleSubmit((v) => {
    const body: Settings = {
      advertisingWindow: { start: timeToMinutes(v.start)!, end: timeToMinutes(v.end)! },
      defaultDailyMessageLimit: v.defaultDailyMessageLimit!,
      defaultMaxTps: v.defaultMaxTps!,
      blockLinksOnAdvertising: v.blockLinksOnAdvertising,
      requireAdminTotp: v.requireAdminTotp,
      alertMobiles: v.alertMobiles.map((m) => normalizeMobile(m.value)!),
    };
    update.mutate(
      { data: body },
      {
        onSuccess: (s) => {
          queryClient.setQueryData(getGetSettingsQueryKey(), s);
          form.reset(toForm(s));
          toast.success('تنظیمات ذخیره شد.');
        },
        onError: (err) =>
          setUnmatched(
            applyFieldErrors(err, form.setError, {
              fields: ['start', 'end', 'defaultDailyMessageLimit', 'defaultMaxTps', ...v.alertMobiles.map((_, i) => `alertMobiles.${i}.value`)],
              fieldMap: {
                'advertisingWindow.start': 'start',
                'advertisingWindow.end': 'end',
                ...Object.fromEntries(v.alertMobiles.map((_, i) => [`alertMobiles.${i}`, `alertMobiles.${i}.value`])),
              },
            }),
          ),
      },
    );
  });

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <fieldset disabled={!editable} className="contents">
        <Card>
          <CardHeader>
            <CardTitle className="text-base">بازه ارسال تبلیغاتی</CardTitle>
            <CardDescription>خطوط کلاس تبلیغاتی فقط در این بازه (به وقت تهران) ارسال می‌کنند.</CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-4">
            <FieldGroup className="grid gap-4 sm:grid-cols-2">
              <FormField label="از ساعت" htmlFor={`${p}-s`} error={e.start} description="۰۰:۰۰ تا ۲۳:۵۹">
                <Input id={`${p}-s`} dir="ltr" inputMode="numeric" className="text-center tabular-nums" aria-invalid={!!e.start} {...form.register('start')} />
              </FormField>
              <FormField label="تا ساعت" htmlFor={`${p}-e`} error={e.end} description="۰۰:۰۰ تا ۲۴:۰۰ (پایان بازه، خود این لحظه بیرون است)">
                <Input id={`${p}-e`} dir="ltr" inputMode="numeric" className="text-center tabular-nums" aria-invalid={!!e.end} {...form.register('end')} />
              </FormField>
            </FieldGroup>
            {start !== null && end !== null && (
              <p className="rounded-md bg-muted/60 p-2 text-sm" aria-live="polite">
                {describeWindow(start, end)}
              </p>
            )}
            <Controller
              control={form.control}
              name="blockLinksOnAdvertising"
              render={({ field }) => (
                <FormField
                  label="رد پیام تبلیغاتی دارای لینک"
                  htmlFor={`${p}-links`}
                  orientation="horizontal"
                  className="rounded-lg border p-3"
                  description="پیام‌های کلاس تبلیغاتی که نشانی اینترنتی دارند پیش از ارسال به ارائه‌دهنده رد می‌شوند."
                >
                  <Switch id={`${p}-links`} checked={field.value} onCheckedChange={field.onChange} />
                </FormField>
              )}
            />
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">سقف‌های پیش‌فرض مشتریان</CardTitle>
            <CardDescription>برای مشتریانی که سقف اختصاصی ندارند.</CardDescription>
          </CardHeader>
          <CardContent>
            <FieldGroup className="grid gap-4 sm:grid-cols-2">
              <Controller
                control={form.control}
                name="defaultDailyMessageLimit"
                render={({ field }) => (
                  <FormField label="سقف پیام روزانه" htmlFor={`${p}-d`} error={e.defaultDailyMessageLimit} description="در هر روز تقویمی تهران">
                    <IntegerInput id={`${p}-d`} value={field.value} onChange={field.onChange} onBlur={field.onBlur} invalid={!!e.defaultDailyMessageLimit} />
                  </FormField>
                )}
              />
              <Controller
                control={form.control}
                name="defaultMaxTps"
                render={({ field }) => (
                  <FormField label="حداکثر پیام در ثانیه" htmlFor={`${p}-t`} error={e.defaultMaxTps}>
                    <IntegerInput id={`${p}-t`} value={field.value} onChange={field.onChange} onBlur={field.onBlur} invalid={!!e.defaultMaxTps} />
                  </FormField>
                )}
              />
            </FieldGroup>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">امنیت ورود ادمین‌ها</CardTitle>
            <CardDescription>تأیید دومرحله‌ای (کد شش‌رقمی برنامه احراز هویت پس از رمز عبور) را هر ادمین در «حساب من» روشن یا خاموش می‌کند.</CardDescription>
          </CardHeader>
          <CardContent>
            <Controller
              control={form.control}
              name="requireAdminTotp"
              render={({ field }) => (
                <FormField
                  label="اجبار تأیید دومرحله‌ای برای همه ادمین‌ها"
                  htmlFor={`${p}-totp`}
                  orientation="horizontal"
                  className="rounded-lg border p-3"
                  description="پیش‌فرض خاموش است. با روشن کردن، ادمین‌هایی که تأیید دومرحله‌ای ندارند در ورود بعدی باید آن را راه‌اندازی کنند و هیچ ادمینی نمی‌تواند آن را برای خودش خاموش کند."
                >
                  <Switch id={`${p}-totp`} checked={field.value} onCheckedChange={field.onChange} />
                </FormField>
              )}
            />
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">موبایل‌های هشدار تیم</CardTitle>
            <CardDescription>هشدارهای عملیاتی به این شماره‌ها می‌رود؛ ارسال آزمایشی ارائه‌دهنده‌ها هم فقط به همین شماره‌ها مجاز است.</CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-3">
            {mobiles.fields.length === 0 && <p className="text-sm text-muted-foreground">شماره‌ای ثبت نشده است.</p>}
            <ul className="flex flex-col gap-2">
              {mobiles.fields.map((f, i) => {
                const err = e.alertMobiles?.[i]?.value;
                return (
                  <li key={f.id} className="flex items-start gap-2">
                    <div className="flex flex-1 flex-col gap-1">
                      <Input
                        dir="ltr"
                        inputMode="tel"
                        aria-label={`موبایل هشدار ${toPersianDigits(i + 1)}`}
                        aria-invalid={!!err}
                        className="sm:max-w-64"
                        {...form.register(`alertMobiles.${i}.value`)}
                      />
                      {err && (
                        <p role="alert" className="text-sm text-destructive">
                          {err.message}
                        </p>
                      )}
                    </div>
                    {editable && (
                      <Button type="button" variant="ghost" size="icon" aria-label={`حذف ${formatMobile(f.value)}`} onClick={() => mobiles.remove(i)}>
                        <Trash2Icon className="text-destructive" />
                      </Button>
                    )}
                  </li>
                );
              })}
            </ul>
            {editable && (
              <Button type="button" variant="outline" size="sm" className="w-fit" onClick={() => mobiles.append({ value: '' })}>
                <PlusIcon /> افزودن شماره
              </Button>
            )}
          </CardContent>
        </Card>
      </fieldset>
      {update.error ? <ErrorAlert error={update.error} extraErrors={unmatched} /> : null}
      {editable && (
        <div className="sticky bottom-0 -mx-1 flex gap-2 border-t bg-background/90 px-1 py-3 backdrop-blur">
          <Button type="submit" disabled={!form.formState.isDirty || update.isPending}>
            {update.isPending ? <Spinner /> : <SaveIcon />}
            ذخیره تنظیمات
          </Button>
          <Button type="button" variant="outline" disabled={!form.formState.isDirty} onClick={() => form.reset(toForm(settings))}>
            <Undo2Icon /> بازنشانی
          </Button>
        </div>
      )}
    </form>
  );
}

export function SettingsPage() {
  const { can } = useCan();
  const q = useGetSettings({ query: { enabled: can('settings.read') } });
  return (
    <RequirePermission permission="settings.read">
      <PageHeader
        title="تنظیمات سامانه"
        description={can('settings.manage') ? 'همه تنظیمات با هم ذخیره و در لاگ ممیزی ثبت می‌شوند.' : 'فقط مشاهده؛ برای تغییر، مجوز «تغییر تنظیمات» لازم است.'}
      />
      {q.isPending ? (
        <Skeleton className="h-96 w-full" />
      ) : q.error ? (
        <QueryError error={q.error} onRetry={() => void q.refetch()} />
      ) : (
        <SettingsForm settings={q.data} />
      )}
    </RequirePermission>
  );
}
