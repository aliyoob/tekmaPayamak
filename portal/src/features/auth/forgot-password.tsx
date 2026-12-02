'use client';

import { zodResolver } from '@hookform/resolvers/zod';
import { Button, Field, FormError, Input, PasswordField, toast } from '@tekma/ui';
import { ArrowRight, Smartphone } from 'lucide-react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { useForm } from 'react-hook-form';
import { isApiError } from '@/api/fetcher';
import { useResetPassword, useStartOtp } from '@/api/generated/auth/auth';
import type { OtpChallenge } from '@/api/generated/model';
import { errorMessage } from '@/lib/errors';
import { AuthCard } from './auth-card';
import { OtpCodeStep } from './code-step';
import { canonical, mobileSchema, resetSchema, type MobileValues, type ResetValues } from './schemas';

/** Forgot password: mobile → SMS code → new password, then back to login. */
export function ForgotPassword() {
  const router = useRouter();
  const [step, setStep] = useState<0 | 1 | 2>(0);
  const [mobile, setMobile] = useState('');
  const [challenge, setChallenge] = useState<OtpChallenge | null>(null);
  const [code, setCode] = useState('');
  const [codeError, setCodeError] = useState<string | null>(null);
  const [formError, setFormError] = useState<string | null>(null);

  const mobileForm = useForm<MobileValues>({ resolver: zodResolver(mobileSchema), defaultValues: { mobile: '' } });
  const startOtp = useStartOtp({
    mutation: {
      meta: { inlineErrors: true },
      onSuccess: (c, { data }) => {
        setMobile(data.mobile);
        setChallenge(c);
        setStep(1);
      },
      onError: (e) => mobileForm.setError('mobile', { message: errorMessage(e) }),
    },
  });

  const pwForm = useForm<ResetValues>({ resolver: zodResolver(resetSchema), defaultValues: { newPassword: '' } });
  const reset = useResetPassword({
    mutation: {
      meta: { inlineErrors: true },
      onSuccess: () => {
        toast.success('رمز عبور تازه ثبت شد. وارد شوید.');
        router.replace('/login');
      },
      onError: (e) => {
        if (isApiError(e) && e.code === 'invalid_code') {
          setCodeError(errorMessage(e));
          setStep(1);
        } else if (isApiError(e) && (e.code === 'challenge_expired' || e.code === 'too_many_attempts')) {
          mobileForm.setError('mobile', { message: errorMessage(e) });
          setStep(0);
        } else if (isApiError(e) && e.code === 'weak_password') {
          pwForm.setError('newPassword', { message: errorMessage(e) });
        } else setFormError(errorMessage(e));
      },
    },
  });

  const footer = (
    <Link href="/login" className="font-bold text-primary outline-none hover:underline focus-visible:underline">
      بازگشت به ورود
    </Link>
  );

  if (step === 1 && challenge) {
    return (
      <AuthCard title="کد بازیابی" footer={footer}>
        <OtpCodeStep
          mobile={mobile}
          purpose="reset"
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
      </AuthCard>
    );
  }

  if (step === 2 && challenge) {
    return (
      <AuthCard title="رمز عبور تازه" subtitle="پس از ثبت، از دستگاه‌های دیگر خارج می‌شوید." footer={footer}>
        <form
          className="flex flex-col gap-5"
          noValidate
          onSubmit={pwForm.handleSubmit((v) => {
            setFormError(null);
            reset.mutate({ data: { challengeId: challenge.challengeId, code, newPassword: v.newPassword } });
          })}
        >
          <Field label="رمز عبور تازه" error={pwForm.formState.errors.newPassword?.message}>
            <PasswordField {...pwForm.register('newPassword')} autoComplete="new-password" showStrength autoFocus placeholder="حداقل ۸ نویسه" />
          </Field>
          <FormError>{formError}</FormError>
          <div className="flex items-center gap-3">
            <Button type="button" variant="secondary" size="lg" onClick={() => setStep(1)} aria-label="مرحله قبل" className="px-4">
              <ArrowRight className="ltr:rotate-180" />
            </Button>
            <Button type="submit" size="lg" loading={reset.isPending} className="flex-1">
              ثبت رمز تازه
            </Button>
          </div>
        </form>
      </AuthCard>
    );
  }

  return (
    <AuthCard title="فراموشی رمز عبور" subtitle="کد بازیابی به موبایل شما پیامک می‌شود." footer={footer}>
      <form
        className="flex flex-col gap-5"
        noValidate
        onSubmit={mobileForm.handleSubmit((v) => startOtp.mutate({ data: { mobile: canonical(v.mobile), purpose: 'reset' } }))}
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
          ارسال کد
        </Button>
      </form>
    </AuthCard>
  );
}
