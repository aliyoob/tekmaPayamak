'use client';

import { zodResolver } from '@hookform/resolvers/zod';
import {
  Button,
  Checkbox,
  cn,
  Field,
  FormError,
  formatJalaliDay,
  Input,
  JalaliDatePicker,
  parseJalali,
  Skeleton,
  toJalali,
  toPersianDigits,
  WizardFooter,
} from '@tekma/ui';
import { CheckCircle2, ChevronLeft, ChevronRight, MapPin, ScanSearch, UserRound } from 'lucide-react';
import { useMemo, useState, type ChangeEvent } from 'react';
import { Controller, useForm, useWatch } from 'react-hook-form';
import { isApiError } from '@/api/fetcher';
import { useLookupPostalCode, useSubmitKycPerson } from '@/api/generated/kyc/kyc';
import type { KycState } from '@/api/generated/model';
import { applyFieldErrors } from '@/lib/errors';
import { INQUIRY_CONSENT, kycErrorMessage } from './labels';
import { isValidNationalCode, maskNationalCode, normalizeIdDigits } from './national-code';
import { PanelHeader, SubSteps } from './panel-header';
import { IDENTITY_PARTS, identityDefaults, identitySchema, toPersonRequest, type IdentityInput, type IdentityValues } from './schema';

const FIELDS = ['nationalCode', 'birthDate', 'postalCode', 'addressConfirmed', 'consent'] as const;
/** Which sub-step shows a field (to jump back to a server error). */
const PART_OF: Record<(typeof FIELDS)[number], number> = { nationalCode: 0, birthDate: 0, postalCode: 1, addressConfirmed: 1, consent: 2 };
const CODE_FIELD: Record<string, (typeof FIELDS)[number]> = {
  invalid_national_code: 'nationalCode',
  invalid_birth_date: 'birthDate',
  under_age: 'birthDate',
  postal_invalid: 'postalCode',
  consent_required: 'consent',
};

/** Level 1: national code + birth date → postal code and address → consent → inquiries. */
export function IdentityPanel({ state, onSubmitted, onCancel }: { state: KycState; onSubmitted: (s: KycState) => void; onCancel?: () => void }) {
  const today = useMemo(() => toJalali(new Date()), []);
  const [part, setPart] = useState(0);
  const [formError, setFormError] = useState<string | null>(null);
  const form = useForm<IdentityInput, unknown, IdentityValues>({
    resolver: zodResolver(identitySchema()),
    defaultValues: { ...identityDefaults, birthDate: state.person?.birthDate ? parseJalali(state.person.birthDate) : null },
    mode: 'onTouched',
  });
  const { register, control, handleSubmit, trigger, setError, setValue, formState } = form;
  const [nationalCode, postalCode, addressConfirmed, birthDate] = useWatch({ control, name: ['nationalCode', 'postalCode', 'addressConfirmed', 'birthDate'] });
  const lookup = useLookupPostalCode({ mutation: { meta: { inlineErrors: true } } });
  const submit = useSubmitKycPerson({ mutation: { meta: { inlineErrors: true } } });

  const postal = normalizeIdDigits(postalCode ?? '');
  const address = lookup.data && lookup.variables?.data.postalCode === postal ? lookup.data : null;
  const codeOk = isValidNationalCode(nationalCode ?? '');

  const runLookup = (raw: string) => {
    const code = normalizeIdDigits(raw);
    setValue('addressConfirmed', false);
    if (!/^\d{10}$/.test(code) || lookup.variables?.data.postalCode === code) return;
    lookup.mutate(
      { data: { postalCode: code } },
      {
        onError: (e) =>
          setError('postalCode', { type: 'server', message: isApiError(e) && e.code === 'validation_failed' ? 'کد پستی ۱۰ رقم است.' : kycErrorMessage(e) }),
      },
    );
  };

  const next = async () => {
    const ok = await trigger([...IDENTITY_PARTS[part]!.fields]);
    if (ok) setPart((p) => Math.min(p + 1, IDENTITY_PARTS.length - 1));
  };

  const onSubmit = handleSubmit((values) => {
    setFormError(null);
    submit.mutate(
      { data: toPersonRequest(values) },
      {
        onSuccess: onSubmitted,
        onError: (e) => {
          const byCode = isApiError(e) ? CODE_FIELD[e.code] : undefined;
          if (byCode) {
            setError(byCode, { type: 'server', message: kycErrorMessage(e) });
            setPart(PART_OF[byCode]);
            return;
          }
          const rest = applyFieldErrors(e, setError, { fields: FIELDS });
          const first = isApiError(e) ? e.fieldErrors.find((f) => f.field in PART_OF) : undefined;
          if (first) setPart(PART_OF[first.field as (typeof FIELDS)[number]]);
          if (!first || rest.length) setFormError(kycErrorMessage(e));
        },
      },
    );
  });

  const err = formState.errors;
  return (
    <form onSubmit={onSubmit} noValidate className="flex flex-col gap-6">
      <PanelHeader icon={<UserRound />} title="مشخصات هویتی" subtitle="با ثبت احوال و شاهکار تطبیق داده می‌شود." />
      <SubSteps labels={IDENTITY_PARTS.map((p) => p.label)} current={part} />

      {part === 0 && (
        <div key="person" className="grid animate-fade-up gap-5 sm:grid-cols-2">
          <Field label="کد ملی" error={err.nationalCode?.message} required>
            <Input
              {...register('nationalCode')}
              dir="ltr"
              inputMode="numeric"
              autoComplete="off"
              maxLength={14}
              placeholder="۱۰ رقم"
              className="text-end tracking-[0.2em] tabular-nums-fa placeholder:tracking-normal"
              autoFocus
              end={codeOk ? <CheckCircle2 className="me-1.5 text-tone-green" aria-label="کد ملی معتبر است" /> : undefined}
            />
          </Field>
          <Field label="تاریخ تولد" error={err.birthDate?.message} required>
            <Controller
              control={control}
              name="birthDate"
              render={({ field }) => (
                <JalaliDatePicker
                  value={field.value}
                  onChange={(d) => {
                    field.onChange(d);
                    field.onBlur();
                  }}
                  max={today}
                  fromYear={1300}
                  toYear={today.jy}
                  defaultMonth={{ jy: today.jy - 30, jm: 1 }}
                  placeholder="روز، ماه و سال تولد"
                />
              )}
            />
          </Field>
        </div>
      )}

      {part === 1 && (
        <div key="address" className="flex animate-fade-up flex-col gap-4">
          <Field label="کد پستی محل سکونت" error={err.postalCode?.message} required className="sm:max-w-xs">
            <Input
              {...register('postalCode', { onChange: (e: ChangeEvent<HTMLInputElement>) => runLookup(e.target.value) })}
              dir="ltr"
              inputMode="numeric"
              autoComplete="postal-code"
              maxLength={14}
              placeholder="۱۰ رقم، بدون خط تیره"
              className="text-end tracking-[0.2em] tabular-nums-fa placeholder:tracking-normal"
              autoFocus
            />
          </Field>
          {lookup.isPending && (
            <div className="flex gap-3 rounded-2xl border p-4" aria-busy>
              <Skeleton className="size-10 rounded-xl" />
              <div className="flex flex-1 flex-col gap-2">
                <Skeleton className="h-4 w-32" />
                <Skeleton className="h-3.5 w-3/4" />
              </div>
            </div>
          )}
          {address && (
            <div
              className={cn(
                'flex animate-fade-up flex-col gap-4 rounded-2xl border p-4 transition-colors sm:flex-row sm:items-center',
                addressConfirmed ? 'border-tone-green/40 bg-tone-green-soft/50' : 'bg-muted/30',
              )}
            >
              <div className="flex min-w-0 flex-1 items-start gap-3">
                <span className="grid size-10 shrink-0 place-items-center rounded-xl bg-card text-primary shadow-card">
                  <MapPin className="size-5" />
                </span>
                <div className="min-w-0">
                  <p className="text-sm font-bold">
                    {address.province}، {address.city}
                  </p>
                  <p className="mt-1 text-[0.8125rem] leading-6 text-muted-foreground">{address.line}</p>
                </div>
              </div>
              <Button
                type="button"
                variant={addressConfirmed ? 'soft' : 'outline'}
                size="sm"
                aria-pressed={!!addressConfirmed}
                onClick={() => setValue('addressConfirmed', !addressConfirmed, { shouldValidate: true })}
                className="shrink-0"
              >
                {addressConfirmed ? <CheckCircle2 className="text-tone-green" /> : null}
                {addressConfirmed ? 'تأیید شد' : 'نشانی درست است'}
              </Button>
            </div>
          )}
          {err.addressConfirmed?.message && address && <p className="text-[0.8125rem] text-destructive">{err.addressConfirmed.message}</p>}
          {!address && !lookup.isPending && !err.postalCode && (
            <p className="text-[0.8125rem] text-muted-foreground">نشانی از روی کد پستی پیدا می‌شود؛ فقط تأییدش کنید.</p>
          )}
        </div>
      )}

      {part === 2 && (
        <div key="consent" className="flex animate-fade-up flex-col gap-4">
          <dl className="grid gap-3 rounded-2xl border bg-muted/30 p-4 text-sm sm:grid-cols-3">
            <div className="flex flex-col gap-1">
              <dt className="text-xs text-muted-foreground">کد ملی</dt>
              <dd dir="ltr" className="text-end font-medium tabular-nums-fa">
                {toPersianDigits(maskNationalCode(nationalCode ?? ''))}
              </dd>
            </div>
            <div className="flex flex-col gap-1">
              <dt className="text-xs text-muted-foreground">تاریخ تولد</dt>
              <dd className="font-medium">{formatJalaliDay(birthDate ?? null)}</dd>
            </div>
            <div className="flex flex-col gap-1">
              <dt className="text-xs text-muted-foreground">نشانی</dt>
              <dd className="truncate font-medium">{address ? `${address.city}، ${address.line}` : toPersianDigits(postal)}</dd>
            </div>
          </dl>
          <Controller
            control={control}
            name="consent"
            render={({ field }) => (
              <label
                className={cn(
                  'flex cursor-pointer items-start gap-3 rounded-2xl border p-4 transition-colors',
                  field.value ? 'border-primary/40 bg-primary-soft/30' : 'hover:bg-muted/40',
                  err.consent && 'border-destructive/50',
                )}
              >
                <Checkbox checked={field.value} onCheckedChange={(v) => field.onChange(v === true)} aria-invalid={!!err.consent} className="mt-1" />
                <span className="flex flex-col gap-1.5">
                  <span className="text-sm font-medium">با استعلام هویتم موافقم</span>
                  <span className="text-xs leading-6 text-muted-foreground">{INQUIRY_CONSENT}</span>
                </span>
              </label>
            )}
          />
          {err.consent?.message && <p className="-mt-2 text-[0.8125rem] text-destructive">{err.consent.message}</p>}
          <FormError>{formError}</FormError>
          {state.attemptsLeft < 3 && (
            <p className="text-xs text-muted-foreground">{toPersianDigits(state.attemptsLeft)} تلاش خودکار دیگر برای امروز باقی است.</p>
          )}
        </div>
      )}

      <WizardFooter>
        {part > 0 ? (
          <Button type="button" variant="secondary" onClick={() => setPart((p) => p - 1)} disabled={submit.isPending}>
            <ChevronRight className="ltr:rotate-180" />
            قبلی
          </Button>
        ) : onCancel ? (
          <Button type="button" variant="ghost" onClick={onCancel}>
            انصراف
          </Button>
        ) : (
          <span />
        )}
        {part < IDENTITY_PARTS.length - 1 ? (
          // Distinct keys: the click on «بعدی» must not land on the submit button that replaces it.
          <Button key="next" type="button" onClick={() => void next()} disabled={part === 1 && lookup.isPending}>
            بعدی
            <ChevronLeft className="ltr:rotate-180" />
          </Button>
        ) : (
          <Button key="submit" type="submit" loading={submit.isPending}>
            <ScanSearch />
            استعلام هویت
          </Button>
        )}
      </WizardFooter>
    </form>
  );
}
