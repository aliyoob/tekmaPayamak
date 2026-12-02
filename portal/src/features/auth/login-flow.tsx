'use client';

import { zodResolver } from '@hookform/resolvers/zod';
import { useQueryClient } from '@tanstack/react-query';
import { Button, Checkbox, Field, FormError, Input, Label, OtpInput, PasswordField, Separator } from '@tekma/ui';
import { ArrowRight, KeyRound, MessageSquareText, Smartphone } from 'lucide-react';
import dynamic from 'next/dynamic';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { Controller, useForm } from 'react-hook-form';
import { isApiError } from '@/api/fetcher';
import { useLogin, useLoginWithOtp, useLoginWithTotp, useStartOtp } from '@/api/generated/auth/auth';
import type { LoginResult, Me, OtpChallenge } from '@/api/generated/model';
import { IS_MOCK } from '@/lib/config';
import { errorMessage } from '@/lib/errors';
import { AuthCard } from './auth-card';
import { OtpCodeStep } from './code-step';
import { MockCodeHint } from './mock-code-hint';
import { canonical, loginSchema, mobileSchema, type LoginValues, type MobileValues } from './schemas';
import { rememberSession } from './session';

// Demo users: downloaded in mock mode only.
const MockLoginHint = IS_MOCK ? dynamic(() => import('./mock-hint').then((m) => m.MockLoginHint), { ssr: false }) : () => null;

type Step =
  { kind: 'password' } | { kind: 'otp-mobile' } | { kind: 'otp-code'; mobile: string; challenge: OtpChallenge } | { kind: 'totp'; challengeId: string };

const mobileInputProps = {
  dir: 'ltr' as const,
  inputMode: 'tel' as const,
  autoComplete: 'tel',
  placeholder: '۰۹۱۲ ۳۴۵ ۶۷۸۹',
  start: <Smartphone />,
  className: 'text-start tabular-nums-fa placeholder:text-end',
};

/**
 * Login: mobile + password (or a one-time SMS code), then the authenticator
 * code when two-step verification is on. Lands on `next`.
 */
export function LoginFlow({ next }: { next: string }) {
  const router = useRouter();
  const queryClient = useQueryClient();
  const [step, setStep] = useState<Step>({ kind: 'password' });
  const [remember, setRemember] = useState(true);
  const [codeError, setCodeError] = useState<string | null>(null);

  const finish = (me: Me) => {
    rememberSession(queryClient, me);
    router.replace(me.account ? next : '/welcome');
  };
  const onResult = (r: LoginResult) => {
    if (r.next === 'totp' && r.challengeId) {
      setCodeError(null);
      setStep({ kind: 'totp', challengeId: r.challengeId });
    } else if (r.me) finish(r.me);
  };

  const pwForm = useForm<LoginValues>({ resolver: zodResolver(loginSchema), defaultValues: { mobile: '', password: '', remember: true } });
  const [pwError, setPwError] = useState<string | null>(null);
  const login = useLogin({
    mutation: {
      meta: { inlineErrors: true },
      onSuccess: onResult,
      onError: (e) => setPwError(errorMessage(e)),
    },
  });

  const mobileForm = useForm<MobileValues>({ resolver: zodResolver(mobileSchema), defaultValues: { mobile: '' } });
  const startOtp = useStartOtp({
    mutation: {
      meta: { inlineErrors: true },
      onSuccess: (challenge, { data }) => {
        setCodeError(null);
        setStep({ kind: 'otp-code', mobile: data.mobile, challenge });
      },
      onError: (e) => mobileForm.setError('mobile', { message: errorMessage(e) }),
    },
  });
  const loginOtp = useLoginWithOtp({
    mutation: {
      meta: { inlineErrors: true },
      onSuccess: onResult,
      onError: (e) => {
        if (isApiError(e) && e.code === 'challenge_expired') setStep({ kind: 'otp-mobile' });
        setCodeError(errorMessage(e));
      },
    },
  });

  const [totp, setTotp] = useState('');
  const loginTotp = useLoginWithTotp({
    mutation: {
      meta: { inlineErrors: true },
      onSuccess: finish,
      onError: (e) => {
        setTotp('');
        if (isApiError(e) && e.code === 'challenge_expired') {
          setStep({ kind: 'password' });
          setPwError(errorMessage(e));
        } else setCodeError(errorMessage(e));
      },
    },
  });

  const footer = (
    <>
      حساب ندارید؟{' '}
      <Link href="/signup" className="font-bold text-primary outline-none hover:underline focus-visible:underline">
        ثبت‌نام
      </Link>
    </>
  );

  if (step.kind === 'totp') {
    return (
      <AuthCard title="تأیید دومرحله‌ای" subtitle="کد ۶ رقمی برنامه احراز هویت را وارد کنید.">
        <form
          className="flex flex-col gap-5"
          onSubmit={(e) => {
            e.preventDefault();
            if (totp.length === 6) loginTotp.mutate({ data: { challengeId: step.challengeId, code: totp } });
          }}
        >
          <div className="flex flex-col items-center gap-3">
            <OtpInput
              length={6}
              value={totp}
              onChange={(v) => {
                setTotp(v);
                if (codeError) setCodeError(null);
              }}
              onComplete={(c) => !loginTotp.isPending && loginTotp.mutate({ data: { challengeId: step.challengeId, code: c } })}
              invalid={!!codeError}
              disabled={loginTotp.isPending}
              autoFocus
              aria-label="کد برنامه احراز هویت"
            />
            {codeError && (
              <p role="alert" className="text-[0.8125rem] text-destructive">
                {codeError}
              </p>
            )}
          </div>
          <MockCodeHint digits={6} />
          <Button type="submit" size="lg" loading={loginTotp.isPending} disabled={totp.length !== 6}>
            ورود
          </Button>
          <Button type="button" variant="ghost" onClick={() => setStep({ kind: 'password' })}>
            <ArrowRight className="ltr:rotate-180" />
            بازگشت
          </Button>
        </form>
      </AuthCard>
    );
  }

  if (step.kind === 'otp-code') {
    return (
      <AuthCard title="کد تأیید" footer={footer}>
        <OtpCodeStep
          mobile={step.mobile}
          purpose="login"
          challenge={step.challenge}
          onChallenge={(challenge) => setStep({ ...step, challenge })}
          onSubmit={(code) => {
            setCodeError(null);
            loginOtp.mutate({ data: { challengeId: step.challenge.challengeId, code, remember } });
          }}
          pending={loginOtp.isPending}
          error={codeError}
          onEditMobile={() => setStep({ kind: 'otp-mobile' })}
          submitLabel="ورود"
        >
          <RememberMe checked={remember} onChange={setRemember} />
        </OtpCodeStep>
      </AuthCard>
    );
  }

  if (step.kind === 'otp-mobile') {
    return (
      <AuthCard title="ورود با کد یکبارمصرف" subtitle="کد ورود به موبایل شما پیامک می‌شود." footer={footer}>
        <form
          className="flex flex-col gap-5"
          noValidate
          onSubmit={mobileForm.handleSubmit((v) => startOtp.mutate({ data: { mobile: canonical(v.mobile), purpose: 'login' } }))}
        >
          <Field label="موبایل" error={mobileForm.formState.errors.mobile?.message}>
            <Input {...mobileForm.register('mobile')} {...mobileInputProps} autoFocus />
          </Field>
          <Button type="submit" size="lg" loading={startOtp.isPending}>
            ارسال کد
          </Button>
          <OrSeparator />
          <Button type="button" variant="secondary" onClick={() => setStep({ kind: 'password' })}>
            <KeyRound />
            ورود با رمز عبور
          </Button>
        </form>
      </AuthCard>
    );
  }

  return (
    <AuthCard title="ورود به پنل" subtitle="خوش برگشتید" footer={footer}>
      <form
        className="flex flex-col gap-5"
        noValidate
        onSubmit={pwForm.handleSubmit((v) => {
          setPwError(null);
          setRemember(v.remember);
          login.mutate({ data: { mobile: canonical(v.mobile), password: v.password, remember: v.remember } });
        })}
      >
        <MockLoginHint
          onPick={(mobile, password) => {
            pwForm.setValue('mobile', mobile, { shouldValidate: true });
            pwForm.setValue('password', password, { shouldValidate: true });
          }}
        />
        <Field label="موبایل" error={pwForm.formState.errors.mobile?.message}>
          <Input {...pwForm.register('mobile')} {...mobileInputProps} autoFocus />
        </Field>
        <Field
          label="رمز عبور"
          error={pwForm.formState.errors.password?.message}
          labelEnd={
            <Link href="/forgot-password" className="text-[0.8125rem] text-primary outline-none hover:underline focus-visible:underline">
              فراموشی رمز
            </Link>
          }
        >
          <PasswordField {...pwForm.register('password')} autoComplete="current-password" placeholder="••••••••" />
        </Field>
        <Controller control={pwForm.control} name="remember" render={({ field }) => <RememberMe checked={field.value} onChange={field.onChange} />} />
        <FormError>{pwError}</FormError>
        <Button type="submit" size="lg" loading={login.isPending}>
          ورود
        </Button>
        <OrSeparator />
        <Button
          type="button"
          variant="secondary"
          onClick={() => {
            const m = pwForm.getValues('mobile');
            if (m) mobileForm.setValue('mobile', m);
            setStep({ kind: 'otp-mobile' });
          }}
        >
          <MessageSquareText />
          ورود با کد یکبارمصرف
        </Button>
      </form>
    </AuthCard>
  );
}

function RememberMe({ checked, onChange }: { checked: boolean; onChange: (v: boolean) => void }) {
  return (
    <div className="flex items-center gap-2.5">
      <Checkbox id="remember" checked={checked} onCheckedChange={(v) => onChange(v === true)} />
      <Label htmlFor="remember" className="font-normal text-muted-foreground">
        مرا به خاطر بسپار
      </Label>
    </div>
  );
}

function OrSeparator() {
  return (
    <div className="flex items-center gap-3 text-xs text-muted-foreground" aria-hidden>
      <Separator className="flex-1" />
      یا
      <Separator className="flex-1" />
    </div>
  );
}
