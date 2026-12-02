'use client';

import { zodResolver } from '@hookform/resolvers/zod';
import { useQueryClient } from '@tanstack/react-query';
import { ArrowRightIcon, KeyRoundIcon, ShieldCheckIcon, SmartphoneIcon } from 'lucide-react';
import { useRouter, useSearchParams } from 'next/navigation';
import { useEffect, useId, useRef, useState } from 'react';
import { useForm } from 'react-hook-form';
import { z } from 'zod';
import { useEnrollTotp, useLogin, useVerifyTotp } from '@/api/core/auth/auth';
import type { Me, TotpEnrollment } from '@/api/core/model';
import { isApiError } from '@/api/fetcher';
import { ErrorAlert } from '@/components/common/feedback';
import { Mono } from '@/components/common/values';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Field, FieldError, FieldGroup, FieldLabel } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Skeleton } from '@/components/ui/skeleton';
import { Spinner } from '@/components/ui/spinner';
import { DEMO_ACCOUNTS, MOCK_PASSWORD, MOCK_TEMP_PASSWORD } from '@/mocks/demo-accounts';
import { IS_MOCK } from '@/lib/config';
import { toEnglishDigits } from '@/lib/format';
import { meQueryKey, rememberSession } from './session';
import { isCompleteTotpCode, TOTP_LENGTH_ERROR, TotpCodeField, TotpEnrollmentPanel } from './totp';

const passwordSchema = z.object({
  identifier: z.string().trim().min(1, 'ایمیل یا موبایل را وارد کنید.'),
  password: z.string().min(1, 'رمز عبور را وارد کنید.'),
});
type PasswordValues = z.infer<typeof passwordSchema>;

/** Only same-origin paths are accepted as the post-login destination. */
export function safeNext(next: string | null): string {
  if (!next || !next.startsWith('/') || next.startsWith('//') || next.startsWith('/login')) return '/';
  return next;
}

/** A second-factor step of /auth/login (`next` other than `done`). */
interface TotpChallenge {
  challengeId: string;
  next: 'totp_verify' | 'totp_enroll';
}

/**
 * Enters the panel once the session started: /auth/login answered `done` or
 * /auth/totp/verify accepted the code. Both return the session's Me.
 */
function useFinishLogin() {
  const router = useRouter();
  const params = useSearchParams();
  const queryClient = useQueryClient();
  return (me: Me | undefined) => {
    if (me) {
      rememberSession(queryClient, me);
      router.replace(me.mustChangePassword ? '/change-password' : safeNext(params.get('next')));
    } else {
      // `done` without `me` (not in the contract): the app shell loads /auth/me
      // and still sends a temporary password to /change-password.
      queryClient.removeQueries({ queryKey: meQueryKey });
      router.replace(safeNext(params.get('next')));
    }
  };
}

function PasswordStep({ onChallenge }: { onChallenge: (c: TotpChallenge) => void }) {
  const finish = useFinishLogin();
  const login = useLogin({ mutation: { meta: { inlineErrors: true } } });
  const [badAnswer, setBadAnswer] = useState<Error | null>(null);
  const form = useForm<PasswordValues>({ resolver: zodResolver(passwordSchema), defaultValues: { identifier: '', password: '' } });
  const idId = useId();
  const pwId = useId();
  // `done`: keep the button busy while the router leaves the page.
  const entering = login.isSuccess && login.data.next === 'done';

  const submit = form.handleSubmit((values) => {
    setBadAnswer(null);
    login.mutate(
      { data: { identifier: toEnglishDigits(values.identifier.trim()), password: values.password } },
      {
        onSuccess: (res) => {
          if (res.next === 'done') finish(res.me);
          else if (res.challengeId) onChallenge({ challengeId: res.challengeId, next: res.next });
          else setBadAnswer(new Error(`login answered ${res.next} without challengeId`));
        },
        onError: (e) => {
          if (isApiError(e) && e.code === 'invalid_credentials') form.setFocus('password');
        },
      },
    );
  });

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-5">
      <FieldGroup>
        <Field data-invalid={!!form.formState.errors.identifier}>
          <FieldLabel htmlFor={idId}>ایمیل یا شماره موبایل</FieldLabel>
          <Input id={idId} dir="ltr" autoComplete="username" autoFocus aria-invalid={!!form.formState.errors.identifier} {...form.register('identifier')} />
          <FieldError errors={[form.formState.errors.identifier]} />
        </Field>
        <Field data-invalid={!!form.formState.errors.password}>
          <FieldLabel htmlFor={pwId}>رمز عبور</FieldLabel>
          <Input
            id={pwId}
            type="password"
            dir="ltr"
            autoComplete="current-password"
            aria-invalid={!!form.formState.errors.password}
            {...form.register('password')}
          />
          <FieldError errors={[form.formState.errors.password]} />
        </Field>
      </FieldGroup>
      {login.error || badAnswer ? <ErrorAlert error={login.error ?? badAnswer} title="ورود انجام نشد" /> : null}
      <Button type="submit" size="lg" disabled={login.isPending || entering}>
        {(login.isPending || entering) && <Spinner />}
        ادامه
      </Button>
      {IS_MOCK && <DemoAccounts onPick={(identifier, password) => form.reset({ identifier, password })} />}
    </form>
  );
}

function DemoAccounts({ onPick }: { onPick: (identifier: string, password: string) => void }) {
  return (
    <div className="rounded-lg border border-dashed p-3 text-sm">
      <p className="mb-2 font-medium">حساب‌های آزمایشی (فقط حالت Mock)</p>
      <p className="mb-2 text-xs text-muted-foreground">
        رمز همه: <Mono>{MOCK_PASSWORD}</Mono> (ادمین جدید: <Mono>{MOCK_TEMP_PASSWORD}</Mono>). تأیید دومرحله‌ای فقط برای حساب‌هایی که آن را روشن کرده‌اند (یا
        وقتی در تنظیمات اجباری شود) پرسیده می‌شود؛ کد: هر شش رقمی به‌جز ۰۰۰۰۰۰.
      </p>
      <ul className="flex flex-wrap gap-1.5">
        {DEMO_ACCOUNTS.map((a) => (
          <li key={a.email}>
            <Button
              type="button"
              variant="secondary"
              size="xs"
              onClick={() => onPick(a.email, a.email === 'new@tekma.dev' ? MOCK_TEMP_PASSWORD : MOCK_PASSWORD)}
            >
              {a.label}
            </Button>
          </li>
        ))}
      </ul>
    </div>
  );
}

function CodeStep({
  challenge,
  enrollment,
  onExpired,
  onBack,
}: {
  challenge: TotpChallenge;
  enrollment?: TotpEnrollment;
  onExpired: () => void;
  onBack: () => void;
}) {
  const finish = useFinishLogin();
  const verify = useVerifyTotp({ mutation: { meta: { inlineErrors: true } } });
  const [code, setCode] = useState('');
  const [touched, setTouched] = useState(false);
  const inputRef = useRef<HTMLInputElement>(null);
  const invalid = touched && !isCompleteTotpCode(code);

  useEffect(() => {
    inputRef.current?.focus();
  }, []);

  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    setTouched(true);
    if (!isCompleteTotpCode(code)) return;
    verify.mutate(
      { data: { challengeId: challenge.challengeId, code } },
      {
        onSuccess: finish,
        onError: (err) => {
          if (isApiError(err) && err.code === 'challenge_expired') onExpired();
          setCode('');
          inputRef.current?.focus();
        },
      },
    );
  };

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-5">
      {enrollment && <TotpEnrollmentPanel enrollment={enrollment} />}
      <TotpCodeField
        label={enrollment ? 'نخستین کد شش‌رقمی برنامه' : 'کد شش‌رقمی برنامه احراز هویت'}
        value={code}
        onChange={setCode}
        error={invalid ? TOTP_LENGTH_ERROR : null}
        inputRef={inputRef}
      />
      {verify.error ? <ErrorAlert error={verify.error} title="تأیید انجام نشد" /> : null}
      <Button type="submit" size="lg" disabled={verify.isPending}>
        {verify.isPending && <Spinner />}
        {enrollment ? 'فعال‌سازی و ورود' : 'ورود'}
      </Button>
      <Button type="button" variant="ghost" onClick={onBack}>
        <ArrowRightIcon /> بازگشت
      </Button>
    </form>
  );
}

function EnrollStep({ challenge, onExpired, onBack }: { challenge: TotpChallenge; onExpired: () => void; onBack: () => void }) {
  const enroll = useEnrollTotp({ mutation: { meta: { inlineErrors: true } } });
  const { mutate } = enroll;
  useEffect(() => {
    mutate({ data: { challengeId: challenge.challengeId } }, { onError: (e) => isApiError(e) && e.code === 'challenge_expired' && onExpired() });
  }, [challenge.challengeId, mutate, onExpired]);

  if (enroll.error) return <ErrorAlert error={enroll.error} onRetry={() => mutate({ data: { challengeId: challenge.challengeId } })} />;
  if (!enroll.data) {
    return (
      <div className="flex flex-col items-center gap-3" aria-busy>
        <Skeleton className="size-48" />
        <Skeleton className="h-4 w-56" />
      </div>
    );
  }
  return <CodeStep challenge={challenge} enrollment={enroll.data} onExpired={onExpired} onBack={onBack} />;
}

export function LoginFlow() {
  const [challenge, setChallenge] = useState<TotpChallenge | null>(null);
  const [expired, setExpired] = useState(false);
  const onExpired = () => {
    setChallenge(null);
    setExpired(true);
  };
  const back = () => setChallenge(null);

  const step = !challenge ? 'password' : challenge.next;
  const header = {
    password: { icon: KeyRoundIcon, title: 'ورود به پنل مدیریت', description: 'ایمیل یا موبایل و رمز عبور خود را وارد کنید.' },
    totp_verify: { icon: SmartphoneIcon, title: 'تأیید دومرحله‌ای', description: 'کد برنامه احراز هویت را وارد کنید.' },
    totp_enroll: {
      icon: ShieldCheckIcon,
      title: 'فعال‌سازی تأیید دومرحله‌ای',
      description: 'تنظیمات سامانه تأیید دومرحله‌ای را برای همه ادمین‌ها اجباری کرده است؛ پیش از ورود آن را راه‌اندازی کنید.',
    },
  }[step];

  return (
    <Card className="w-full max-w-md">
      <CardHeader className="items-center text-center">
        <span className="mx-auto mb-2 grid size-11 place-items-center rounded-xl bg-primary/10 text-primary">
          <header.icon className="size-5" aria-hidden />
        </span>
        <CardTitle className="text-lg">{header.title}</CardTitle>
        <CardDescription>{header.description}</CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        {expired && step === 'password' && (
          <p role="status" className="rounded-md bg-warning/10 p-2 text-center text-sm">
            مهلت ورود تمام شد؛ دوباره رمز عبور را وارد کنید.
          </p>
        )}
        {step === 'password' && (
          <PasswordStep
            onChallenge={(c) => {
              setExpired(false);
              setChallenge(c);
            }}
          />
        )}
        {step === 'totp_verify' && challenge && <CodeStep challenge={challenge} onExpired={onExpired} onBack={back} />}
        {step === 'totp_enroll' && challenge && <EnrollStep challenge={challenge} onExpired={onExpired} onBack={back} />}
      </CardContent>
    </Card>
  );
}
