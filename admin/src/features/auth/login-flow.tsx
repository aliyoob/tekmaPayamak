'use client';

import { zodResolver } from '@hookform/resolvers/zod';
import { useQueryClient } from '@tanstack/react-query';
import { ArrowRightIcon, KeyRoundIcon, ShieldCheckIcon, SmartphoneIcon } from 'lucide-react';
import { QRCodeSVG } from 'qrcode.react';
import { useRouter, useSearchParams } from 'next/navigation';
import { useEffect, useId, useRef, useState } from 'react';
import { useForm } from 'react-hook-form';
import { z } from 'zod';
import { useEnrollTotp, useLogin, useVerifyTotp } from '@/api/core/auth/auth';
import type { LoginChallenge, TotpEnrollment } from '@/api/core/model';
import { isApiError } from '@/api/fetcher';
import { ErrorAlert } from '@/components/common/feedback';
import { CopyButton, Mono } from '@/components/common/values';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Skeleton } from '@/components/ui/skeleton';
import { Spinner } from '@/components/ui/spinner';
import { DEMO_ACCOUNTS, MOCK_PASSWORD, MOCK_TEMP_PASSWORD } from '@/mocks/demo-accounts';
import { IS_MOCK } from '@/lib/config';
import { toEnglishDigits } from '@/lib/format';
import { rememberSession } from './session';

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

function PasswordStep({ onChallenge }: { onChallenge: (c: LoginChallenge) => void }) {
  const login = useLogin({ mutation: { meta: { inlineErrors: true } } });
  const form = useForm<PasswordValues>({ resolver: zodResolver(passwordSchema), defaultValues: { identifier: '', password: '' } });
  const idId = useId();
  const pwId = useId();

  const submit = form.handleSubmit((values) =>
    login.mutate(
      { data: { identifier: toEnglishDigits(values.identifier.trim()), password: values.password } },
      {
        onSuccess: onChallenge,
        onError: (e) => {
          if (isApiError(e) && e.code === 'invalid_credentials') form.setFocus('password');
        },
      },
    ),
  );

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
      {login.error ? <ErrorAlert error={login.error} title="ورود انجام نشد" /> : null}
      <Button type="submit" size="lg" disabled={login.isPending}>
        {login.isPending && <Spinner />}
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
        رمز همه: <Mono>{MOCK_PASSWORD}</Mono> (ادمین جدید: <Mono>{MOCK_TEMP_PASSWORD}</Mono>). کد TOTP: هر شش رقمی به‌جز ۰۰۰۰۰۰.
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
  challenge: LoginChallenge;
  enrollment?: TotpEnrollment;
  onExpired: () => void;
  onBack: () => void;
}) {
  const router = useRouter();
  const params = useSearchParams();
  const queryClient = useQueryClient();
  const verify = useVerifyTotp({ mutation: { meta: { inlineErrors: true } } });
  const [code, setCode] = useState('');
  const [touched, setTouched] = useState(false);
  const inputRef = useRef<HTMLInputElement>(null);
  const codeId = useId();
  const normalized = toEnglishDigits(code).replace(/\D/g, '');
  const invalid = touched && normalized.length !== 6;

  useEffect(() => {
    inputRef.current?.focus();
  }, []);

  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    setTouched(true);
    if (normalized.length !== 6) return;
    verify.mutate(
      { data: { challengeId: challenge.challengeId, code: normalized } },
      {
        onSuccess: (me) => {
          rememberSession(queryClient, me);
          router.replace(me.mustChangePassword ? '/change-password' : safeNext(params.get('next')));
        },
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
      {enrollment && (
        <div className="flex flex-col items-center gap-3 rounded-lg border bg-muted/30 p-4 text-center">
          <p className="text-sm">کد QR را با برنامه احراز هویت (Google Authenticator، Microsoft Authenticator یا مشابه) اسکن کنید.</p>
          <div className="rounded-lg bg-white p-3">
            <QRCodeSVG value={enrollment.otpauthUrl} size={176} level="M" title="کد QR فعال‌سازی تأیید دومرحله‌ای" />
          </div>
          <div className="flex flex-col items-center gap-1">
            <span className="text-xs text-muted-foreground">یا این کلید را دستی وارد کنید:</span>
            <div className="flex items-center gap-1">
              <Mono className="rounded bg-background px-2 py-1 text-sm tracking-wider">{enrollment.secret.replace(/(.{4})/g, '$1 ').trim()}</Mono>
              <CopyButton value={enrollment.secret} label="کپی کلید" />
            </div>
          </div>
        </div>
      )}
      <Field data-invalid={invalid}>
        <FieldLabel htmlFor={codeId}>{enrollment ? 'نخستین کد شش‌رقمی برنامه' : 'کد شش‌رقمی برنامه احراز هویت'}</FieldLabel>
        <Input
          id={codeId}
          ref={inputRef}
          dir="ltr"
          inputMode="numeric"
          autoComplete="one-time-code"
          maxLength={6}
          className="h-12 text-center text-2xl tracking-[0.5em] tabular-nums"
          value={code}
          aria-invalid={invalid}
          onChange={(e) => setCode(toEnglishDigits(e.target.value).replace(/\D/g, '').slice(0, 6))}
        />
        {invalid ? <FieldError>کد باید شش رقم باشد.</FieldError> : <FieldDescription>کد هر ۳۰ ثانیه عوض می‌شود.</FieldDescription>}
      </Field>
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

function EnrollStep({ challenge, onExpired, onBack }: { challenge: LoginChallenge; onExpired: () => void; onBack: () => void }) {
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
  const [challenge, setChallenge] = useState<LoginChallenge | null>(null);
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
    totp_enroll: { icon: ShieldCheckIcon, title: 'فعال‌سازی تأیید دومرحله‌ای', description: 'ورود به پنل بدون تأیید دومرحله‌ای ممکن نیست.' },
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
