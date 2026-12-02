'use client';

import { zodResolver } from '@hookform/resolvers/zod';
import { useQueryClient } from '@tanstack/react-query';
import { Button, Checkbox, Field, FormError, Input, Label, PasswordField, RadioCard, RadioGroup, Stepper } from '@tekma/ui';
import { ArrowRight, Building2, Smartphone, UserRound } from 'lucide-react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useState, type ReactNode } from 'react';
import { Controller, useForm, useWatch } from 'react-hook-form';
import { isApiError } from '@/api/fetcher';
import { useSignup, useStartOtp } from '@/api/generated/auth/auth';
import type { OtpChallenge } from '@/api/generated/model';
import { applyFieldErrors, errorMessage } from '@/lib/errors';
import { AuthCard } from './auth-card';
import { OtpCodeStep } from './code-step';
import { canonical, mobileSchema, signupDetailsSchema, type MobileValues, type SignupDetailsValues } from './schemas';
import { rememberSession } from './session';

const STEPS = [
  { key: 'mobile', label: 'موبایل' },
  { key: 'code', label: 'کد تأیید' },
  { key: 'details', label: 'مشخصات' },
];

/**
 * Signup in three steps: mobile → SMS code → name, password, account type
 * and terms. The code is checked by /auth/signup itself, so a wrong code
 * sends the user back to step 2 with the error.
 */
export function SignupWizard() {
  const router = useRouter();
  const queryClient = useQueryClient();
  const [step, setStep] = useState(0);
  const [mobile, setMobile] = useState('');
  const [challenge, setChallenge] = useState<OtpChallenge | null>(null);
  const [code, setCode] = useState('');
  const [codeError, setCodeError] = useState<string | null>(null);
  const [formError, setFormError] = useState<ReactNode>(null);

  const mobileForm = useForm<MobileValues>({ resolver: zodResolver(mobileSchema), defaultValues: { mobile: '' } });
  const startOtp = useStartOtp({
    mutation: {
      meta: { inlineErrors: true },
      onSuccess: (c, { data }) => {
        setMobile(data.mobile);
        setChallenge(c);
        setCodeError(null);
        setStep(1);
      },
      onError: (e) => mobileForm.setError('mobile', { message: errorMessage(e) }),
    },
  });

  const details = useForm<SignupDetailsValues>({
    resolver: zodResolver(signupDetailsSchema),
    defaultValues: { name: '', password: '', accountType: 'individual', accountName: '', acceptTerms: false },
  });
  const accountType = useWatch({ control: details.control, name: 'accountType' });
  const signup = useSignup({
    mutation: {
      meta: { inlineErrors: true },
      onSuccess: (me) => {
        rememberSession(queryClient, me);
        router.replace('/');
      },
      onError: (e) => {
        if (!isApiError(e)) return setFormError(errorMessage(e));
        if (e.code === 'invalid_code') {
          setCodeError(errorMessage(e));
          setStep(1);
        } else if (e.code === 'challenge_expired' || e.code === 'too_many_attempts') {
          mobileForm.setError('mobile', { message: errorMessage(e) });
          setStep(0);
        } else if (e.code === 'mobile_registered') {
          setFormError(
            <>
              {errorMessage(e)}{' '}
              <Link href="/login" className="font-bold underline">
                ورود
              </Link>
            </>,
          );
        } else if (e.code === 'weak_password') {
          details.setError('password', { message: errorMessage(e) });
        } else {
          const rest = applyFieldErrors(e, details.setError, { fields: ['name', 'password', 'accountType', 'accountName', 'acceptTerms'] });
          setFormError(rest.length || !e.fieldErrors.length ? errorMessage(e) : null);
        }
      },
    },
  });

  const footer = (
    <>
      حساب دارید؟{' '}
      <Link href="/login" className="font-bold text-primary outline-none hover:underline focus-visible:underline">
        ورود
      </Link>
    </>
  );

  return (
    <AuthCard title="ساخت حساب" subtitle={step === 0 ? 'رایگان؛ در کمتر از یک دقیقه.' : undefined} footer={footer}>
      <Stepper steps={STEPS} current={step} className="mb-7" />

      {step === 0 && (
        <form
          className="flex flex-col gap-5"
          noValidate
          onSubmit={mobileForm.handleSubmit((v) => startOtp.mutate({ data: { mobile: canonical(v.mobile), purpose: 'signup' } }))}
        >
          <Field label="موبایل" error={mobileForm.formState.errors.mobile?.message}>
            <Input
              {...mobileForm.register('mobile')}
              dir="ltr"
              inputMode="tel"
              autoComplete="tel"
              placeholder="۰۹۱۲ ۳۴۵ ۶۷۸۹"
              start={<Smartphone />}
              className="text-start tabular-nums-fa placeholder:text-end"
              autoFocus
            />
          </Field>
          <Button type="submit" size="lg" loading={startOtp.isPending}>
            دریافت کد
          </Button>
        </form>
      )}

      {step === 1 && challenge && (
        <OtpCodeStep
          mobile={mobile}
          purpose="signup"
          challenge={challenge}
          onChallenge={setChallenge}
          onSubmit={(c) => {
            setCode(c);
            setCodeError(null);
            setStep(2);
          }}
          error={codeError}
          onEditMobile={() => setStep(0)}
          submitLabel="ادامه"
        />
      )}

      {step === 2 && challenge && (
        <form
          className="flex flex-col gap-5"
          noValidate
          onSubmit={details.handleSubmit((v) => {
            setFormError(null);
            signup.mutate({
              data: {
                challengeId: challenge.challengeId,
                code,
                name: v.name,
                password: v.password,
                accountType: v.accountType,
                ...(v.accountType === 'company' ? { accountName: v.accountName } : {}),
                acceptTerms: true,
              },
            });
          })}
        >
          <Field label="نام و نام خانوادگی" error={details.formState.errors.name?.message}>
            <Input {...details.register('name')} autoComplete="name" autoFocus />
          </Field>
          <Field label="رمز عبور" error={details.formState.errors.password?.message}>
            <PasswordField {...details.register('password')} autoComplete="new-password" showStrength placeholder="حداقل ۸ نویسه" />
          </Field>
          <Controller
            control={details.control}
            name="accountType"
            render={({ field }) => (
              <fieldset className="flex flex-col gap-2">
                <legend className="mb-2 text-sm font-medium">نوع حساب</legend>
                <RadioGroup value={field.value} onValueChange={field.onChange} className="grid grid-cols-2 gap-3">
                  <RadioCard value="individual" className="p-3.5">
                    <UserRound className="size-5 text-primary" aria-hidden />
                    <span className="text-sm font-medium">حقیقی</span>
                  </RadioCard>
                  <RadioCard value="company" className="p-3.5">
                    <Building2 className="size-5 text-primary" aria-hidden />
                    <span className="text-sm font-medium">حقوقی</span>
                  </RadioCard>
                </RadioGroup>
              </fieldset>
            )}
          />
          {accountType === 'company' && (
            <Field label="نام شرکت" error={details.formState.errors.accountName?.message} className="animate-fade-up">
              <Input {...details.register('accountName')} autoComplete="organization" />
            </Field>
          )}
          <Controller
            control={details.control}
            name="acceptTerms"
            render={({ field, fieldState }) => (
              <div className="flex flex-col gap-1.5">
                <div className="flex items-center gap-2.5">
                  <Checkbox id="terms" checked={field.value} onCheckedChange={(v) => field.onChange(v === true)} aria-invalid={!!fieldState.error} />
                  <Label htmlFor="terms" className="leading-6 font-normal text-muted-foreground">
                    <span>
                      <a href="https://tekmapayamak.ir/terms" target="_blank" rel="noreferrer" className="font-medium text-primary hover:underline">
                        قوانین و مقررات
                      </a>{' '}
                      را می‌پذیرم.
                    </span>
                  </Label>
                </div>
                {fieldState.error && (
                  <p role="alert" className="text-[0.8125rem] text-destructive">
                    {fieldState.error.message}
                  </p>
                )}
              </div>
            )}
          />
          <FormError>{formError}</FormError>
          <div className="flex items-center gap-3">
            <Button type="button" variant="secondary" size="lg" onClick={() => setStep(1)} aria-label="مرحله قبل" className="px-4">
              <ArrowRight className="ltr:rotate-180" />
            </Button>
            <Button type="submit" size="lg" loading={signup.isPending} className="flex-1">
              ساخت حساب
            </Button>
          </div>
        </form>
      )}
    </AuthCard>
  );
}
