'use client';

import { zodResolver } from '@hookform/resolvers/zod';
import { Button, Checkbox, cn, Field, FormError, Input, WizardFooter } from '@tekma/ui';
import { Building2, CheckCircle2, ScanSearch } from 'lucide-react';
import { useState } from 'react';
import { Controller, useForm, useWatch } from 'react-hook-form';
import { isApiError } from '@/api/fetcher';
import { useSubmitKycCompany } from '@/api/generated/kyc/kyc';
import type { KycState } from '@/api/generated/model';
import { applyFieldErrors } from '@/lib/errors';
import { COMPANY_CONSENT, kycErrorMessage } from './labels';
import { isValidCompanyId } from './national-code';
import { PanelHeader } from './panel-header';
import { companySchema, toCompanyRequest, type CompanyInput, type CompanyValues } from './schema';

const FIELDS = ['nationalId', 'economicCode', 'consent'] as const;
const CODE_FIELD: Record<string, (typeof FIELDS)[number]> = { invalid_company_id: 'nationalId', consent_required: 'consent' };

/** Level 2 of a company account: the national ID (and economic code for invoices) → legal entities registry. */
export function CompanyPanel({ state, onSubmitted, onCancel }: { state: KycState; onSubmitted: (s: KycState) => void; onCancel?: () => void }) {
  const [formError, setFormError] = useState<string | null>(null);
  const { register, control, handleSubmit, setError, formState } = useForm<CompanyInput, unknown, CompanyValues>({
    resolver: zodResolver(companySchema),
    defaultValues: { nationalId: '', economicCode: state.company?.economicCode ?? '', consent: false },
    mode: 'onTouched',
  });
  const nationalId = useWatch({ control, name: 'nationalId' });
  const submit = useSubmitKycCompany({ mutation: { meta: { inlineErrors: true } } });
  const err = formState.errors;

  const onSubmit = handleSubmit((values) => {
    setFormError(null);
    submit.mutate(
      { data: toCompanyRequest(values) },
      {
        onSuccess: onSubmitted,
        onError: (e) => {
          const field = isApiError(e) ? CODE_FIELD[e.code] : undefined;
          if (field) return setError(field, { type: 'server', message: kycErrorMessage(e) });
          const rest = applyFieldErrors(e, setError, { fields: FIELDS });
          if (!isApiError(e) || e.fieldErrors.length === 0 || rest.length) setFormError(kycErrorMessage(e));
        },
      },
    );
  });

  return (
    <form onSubmit={onSubmit} noValidate className="flex flex-col gap-6">
      <PanelHeader icon={<Building2 />} tone="violet" title="اطلاعات شرکت" subtitle="از سامانه اشخاص حقوقی استعلام و با صاحبان امضا تطبیق داده می‌شود." />
      <div className="grid gap-5 sm:grid-cols-2">
        <Field label="شناسه ملی شرکت" error={err.nationalId?.message} required>
          <Input
            {...register('nationalId')}
            dir="ltr"
            inputMode="numeric"
            autoComplete="off"
            maxLength={15}
            placeholder="۱۱ رقم"
            className="text-end tracking-[0.15em] tabular-nums-fa placeholder:tracking-normal"
            autoFocus
            end={isValidCompanyId(nationalId ?? '') ? <CheckCircle2 className="me-1.5 text-tone-green" aria-label="شناسه معتبر است" /> : undefined}
          />
        </Field>
        <Field label="کد اقتصادی" description="برای صدور فاکتور رسمی (اختیاری)" error={err.economicCode?.message}>
          <Input
            {...register('economicCode')}
            dir="ltr"
            inputMode="numeric"
            autoComplete="off"
            maxLength={16}
            placeholder="۱۲ رقم"
            className="text-end tracking-[0.15em] tabular-nums-fa placeholder:tracking-normal"
          />
        </Field>
      </div>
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
              <span className="text-sm font-medium">با استعلام شرکت موافقم</span>
              <span className="text-xs leading-6 text-muted-foreground">{COMPANY_CONSENT}</span>
            </span>
          </label>
        )}
      />
      {err.consent?.message && <p className="-mt-3 text-[0.8125rem] text-destructive">{err.consent.message}</p>}
      <FormError>{formError}</FormError>
      <WizardFooter>
        {onCancel ? (
          <Button type="button" variant="ghost" onClick={onCancel}>
            انصراف
          </Button>
        ) : (
          <span />
        )}
        <Button type="submit" loading={submit.isPending}>
          <ScanSearch />
          استعلام شرکت
        </Button>
      </WizardFooter>
    </form>
  );
}
