'use client';

import { zodResolver } from '@hookform/resolvers/zod';
import { useQueryClient, type QueryClient } from '@tanstack/react-query';
import { KeyRoundIcon, ShieldCheckIcon, ShieldOffIcon, UserRoundIcon } from 'lucide-react';
import Link from 'next/link';
import { useEffect, useId, useRef, useState } from 'react';
import { useForm } from 'react-hook-form';
import { toast } from 'sonner';
import { z } from 'zod';
import { useConfirmOwnTotp, useDisableOwnTotp, useSetupOwnTotp } from '@/api/core/auth/auth';
import type { Me } from '@/api/core/model';
import { getGetSettingsQueryKey, useGetSettings } from '@/api/core/settings/settings';
import { isApiError } from '@/api/fetcher';
import { ErrorAlert } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { DetailGrid, DetailItem, Phone, StatusBadge } from '@/components/common/values';
import { FormField } from '@/components/forms/form-field';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Skeleton } from '@/components/ui/skeleton';
import { Spinner } from '@/components/ui/spinner';
import { meQueryKey, useCan, useMe } from '@/features/auth/session';
import { isCompleteTotpCode, TOTP_LENGTH_ERROR, TotpCodeField, TotpEnrollmentPanel } from '@/features/auth/totp';
import { applyFieldErrors, problemMessages } from '@/lib/errors';
import { roleLabel } from '@/lib/labels';

const refreshMe = (queryClient: QueryClient) => queryClient.invalidateQueries({ queryKey: meQueryKey });

// ------------------------------------------------------------ enable

/** Mounted only while the dialog is open: every opening asks for a fresh secret. */
function EnableTotpBody({ onDone, onCancel }: { onDone: () => void; onCancel: () => void }) {
  const queryClient = useQueryClient();
  const setup = useSetupOwnTotp({ mutation: { meta: { inlineErrors: true } } });
  const confirm = useConfirmOwnTotp({ mutation: { meta: { inlineErrors: true } } });
  const [code, setCode] = useState('');
  const [touched, setTouched] = useState(false);
  const inputRef = useRef<HTMLInputElement>(null);
  const { mutate: startSetup } = setup;

  useEffect(() => {
    startSetup(undefined, {
      onError: (e) => {
        if (isApiError(e) && e.code === 'totp_already_enabled') void refreshMe(queryClient);
      },
    });
  }, [startSetup, queryClient]);

  const restart = () => {
    confirm.reset();
    setCode('');
    setTouched(false);
    startSetup(undefined);
  };

  const wrongCode = isApiError(confirm.error) && confirm.error.code === 'invalid_code';
  const codeError = touched && !isCompleteTotpCode(code) ? TOTP_LENGTH_ERROR : wrongCode ? problemMessages.invalid_code! : null;

  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    setTouched(true);
    if (!isCompleteTotpCode(code)) return;
    confirm.mutate(
      { data: { code } },
      {
        onSuccess: () => {
          void refreshMe(queryClient);
          toast.success('تأیید دومرحله‌ای روشن شد؛ از ورود بعدی، کد برنامه هم پرسیده می‌شود.');
          onDone();
        },
        onError: (err) => {
          if (!isApiError(err)) return;
          if (err.code === 'invalid_code') {
            setCode('');
            setTouched(false);
            inputRef.current?.focus();
          } else if (err.code === 'totp_already_enabled') {
            void refreshMe(queryClient);
          }
        },
      },
    );
  };

  if (setup.error) {
    const alreadyOn = isApiError(setup.error) && setup.error.code === 'totp_already_enabled';
    return (
      <div className="flex flex-col gap-4">
        <ErrorAlert error={setup.error} title="راه‌اندازی شروع نشد" onRetry={alreadyOn ? undefined : restart} />
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onCancel}>
            بستن
          </Button>
        </DialogFooter>
      </div>
    );
  }
  if (!setup.data || setup.isPending) {
    return (
      <div className="flex flex-col items-center gap-3" aria-busy aria-label="در حال ساختن کلید">
        <Skeleton className="size-48" />
        <Skeleton className="h-4 w-56" />
      </div>
    );
  }

  const setupLost = isApiError(confirm.error) && confirm.error.code === 'totp_setup_not_started';
  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <ol className="ms-5 list-decimal space-y-1 text-sm text-muted-foreground">
        <li>یک برنامه احراز هویت (مانند Google Authenticator یا Microsoft Authenticator) روی گوشی خود نصب کنید.</li>
        <li>کد QR زیر را با آن اسکن کنید یا کلید را دستی وارد کنید.</li>
        <li>کد شش‌رقمی‌ای را که برنامه نشان می‌دهد این‌جا وارد کنید.</li>
      </ol>
      <TotpEnrollmentPanel enrollment={setup.data} />
      <TotpCodeField
        label="کد شش‌رقمی برنامه"
        value={code}
        onChange={(v) => {
          setCode(v);
          if (wrongCode) confirm.reset();
        }}
        error={codeError}
        inputRef={inputRef}
      />
      {confirm.error && !wrongCode ? <ErrorAlert error={confirm.error} onRetry={setupLost ? restart : undefined} /> : null}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onCancel} disabled={confirm.isPending}>
          انصراف
        </Button>
        <Button type="submit" disabled={confirm.isPending}>
          {confirm.isPending && <Spinner />}
          تأیید و روشن کردن
        </Button>
      </DialogFooter>
    </form>
  );
}

// ----------------------------------------------------------- disable

const disableSchema = z.object({ currentPassword: z.string().min(1, 'رمز عبور فعلی را وارد کنید.') });
type DisableValues = z.infer<typeof disableSchema>;

function DisableTotpBody({ onDone, onCancel }: { onDone: () => void; onCancel: () => void }) {
  const queryClient = useQueryClient();
  const disable = useDisableOwnTotp({ mutation: { meta: { inlineErrors: true } } });
  const form = useForm<DisableValues>({ resolver: zodResolver(disableSchema), defaultValues: { currentPassword: '' } });
  const [unmatched, setUnmatched] = useState<ReturnType<typeof applyFieldErrors>>([]);
  const pwId = useId();
  const err = form.formState.errors;

  const submit = form.handleSubmit((v) =>
    disable.mutate(
      { data: { currentPassword: v.currentPassword } },
      {
        onSuccess: () => {
          void refreshMe(queryClient);
          toast.success('تأیید دومرحله‌ای خاموش شد؛ از این پس ورود فقط با رمز عبور است.');
          onDone();
        },
        onError: (e) => {
          if (!isApiError(e)) return;
          if (e.code === 'invalid_current_password') {
            form.setError('currentPassword', { message: problemMessages.invalid_current_password }, { shouldFocus: true });
          } else if (e.code === 'totp_not_enabled') {
            void refreshMe(queryClient);
          } else if (e.code === 'totp_required') {
            // The setting changed since the page loaded: the card shows it after this refetch.
            void queryClient.invalidateQueries({ queryKey: getGetSettingsQueryKey() });
          } else {
            setUnmatched(applyFieldErrors(e, form.setError, { fields: ['currentPassword'] }));
          }
        },
      },
    ),
  );

  const required = isApiError(disable.error) && disable.error.code === 'totp_required';
  const handled = isApiError(disable.error) && disable.error.code === 'invalid_current_password';
  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <FormField label="رمز عبور فعلی" htmlFor={pwId} error={err.currentPassword} description="برای اطمینان از این‌که خودتان هستید.">
        <Input
          id={pwId}
          type="password"
          dir="ltr"
          autoComplete="current-password"
          autoFocus
          aria-invalid={!!err.currentPassword}
          {...form.register('currentPassword')}
        />
      </FormField>
      {disable.error && !handled ? (
        <ErrorAlert error={disable.error} title={required ? 'تأیید دومرحله‌ای اجباری است' : undefined} extraErrors={unmatched} />
      ) : null}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onCancel} disabled={disable.isPending}>
          انصراف
        </Button>
        <Button type="submit" variant="destructive" disabled={disable.isPending || required}>
          {disable.isPending && <Spinner />}
          خاموش کردن
        </Button>
      </DialogFooter>
    </form>
  );
}

// -------------------------------------------------------------- card

function TwoStepCard({ me }: { me: Me }) {
  const { can } = useCan();
  // Only admins who may read settings know in advance whether 2FA is mandatory;
  // for the others the server's 409 `totp_required` says so.
  const settings = useGetSettings({ query: { enabled: can('settings.read') } });
  const required = settings.data?.requireAdminTotp === true;
  const on = me.admin.totpEnrolled;
  const [dialog, setDialog] = useState<'enable' | 'disable' | null>(null);
  const close = () => setDialog(null);

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2 text-base">
          <ShieldCheckIcon className="size-4 text-primary" aria-hidden />
          تأیید دومرحله‌ای
        </CardTitle>
        <CardDescription>
          پس از رمز عبور، یک کد شش‌رقمی هم پرسیده می‌شود که برنامه احراز هویت گوشی شما (مانند Google Authenticator) هر ۳۰ ثانیه می‌سازد. اگر رمز عبورتان لو
          برود، بدون گوشی شما نمی‌توان وارد حساب شد.
        </CardDescription>
        <CardAction>
          <StatusBadge tone={on ? 'success' : 'neutral'}>{on ? 'روشن' : 'خاموش'}</StatusBadge>
        </CardAction>
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
        <p className="text-sm" data-testid="totp-status">
          {on
            ? 'تأیید دومرحله‌ای برای حساب شما روشن است: در هر ورود، پس از رمز عبور کد برنامه احراز هویت پرسیده می‌شود.'
            : 'تأیید دومرحله‌ای برای حساب شما خاموش است: ورود فقط با رمز عبور انجام می‌شود.'}
        </p>
        {required && (
          <p role="note" className="rounded-md bg-info/10 p-2 text-sm">
            {on
              ? 'تنظیمات سامانه تأیید دومرحله‌ای را برای همه ادمین‌ها اجباری کرده است؛ خاموش کردن آن ممکن نیست.'
              : 'تنظیمات سامانه تأیید دومرحله‌ای را برای همه ادمین‌ها اجباری کرده است؛ اگر اکنون روشن نکنید، در ورود بعدی باید آن را راه‌اندازی کنید.'}
          </p>
        )}
        <div className="flex flex-wrap items-center gap-2">
          {!on && (
            <Button onClick={() => setDialog('enable')}>
              <ShieldCheckIcon /> روشن کردن تأیید دومرحله‌ای
            </Button>
          )}
          {on && !required && (
            <Button variant="outline" className="text-destructive" onClick={() => setDialog('disable')}>
              <ShieldOffIcon /> خاموش کردن تأیید دومرحله‌ای
            </Button>
          )}
        </div>
        {on && (
          <p className="text-xs text-muted-foreground">
            اگر گوشی یا برنامه احراز هویت را گم کردید، مدیری با مجوز «مدیریت ادمین‌ها» می‌تواند تأیید دومرحله‌ای شما را خاموش کند.
          </p>
        )}
      </CardContent>

      <Dialog open={dialog === 'enable'} onOpenChange={(o) => !o && close()}>
        <DialogContent className="max-h-[90svh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>روشن کردن تأیید دومرحله‌ای</DialogTitle>
            <DialogDescription>تا کد اول را تأیید نکنید چیزی تغییر نمی‌کند.</DialogDescription>
          </DialogHeader>
          {dialog === 'enable' && <EnableTotpBody onDone={close} onCancel={close} />}
        </DialogContent>
      </Dialog>

      <Dialog open={dialog === 'disable'} onOpenChange={(o) => !o && close()}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>خاموش کردن تأیید دومرحله‌ای</DialogTitle>
            <DialogDescription>پس از خاموش کردن، ورود فقط با رمز عبور انجام می‌شود و اگر رمزتان لو برود، حساب شما محافظت کمتری دارد.</DialogDescription>
          </DialogHeader>
          {dialog === 'disable' && <DisableTotpBody onDone={close} onCancel={close} />}
        </DialogContent>
      </Dialog>
    </Card>
  );
}

// -------------------------------------------------------------- page

function ProfileCard({ me }: { me: Me }) {
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2 text-base">
          <UserRoundIcon className="size-4 text-primary" aria-hidden />
          مشخصات
        </CardTitle>
        <CardDescription>برای تغییر نام، موبایل یا نقش‌ها با مدیری که مجوز «مدیریت ادمین‌ها» دارد هماهنگ کنید.</CardDescription>
      </CardHeader>
      <CardContent>
        <DetailGrid>
          <DetailItem label="نام">{me.admin.name}</DetailItem>
          <DetailItem label="ایمیل">
            <span dir="ltr">{me.admin.email}</span>
          </DetailItem>
          <DetailItem label="موبایل">
            <Phone value={me.admin.mobile} />
          </DetailItem>
          <DetailItem label="نقش‌ها" className="sm:col-span-2 lg:col-span-3">
            <span className="flex flex-wrap gap-1">
              {me.admin.roles.map((r) => (
                <Badge key={r} variant="secondary" className="font-normal">
                  {roleLabel[r]}
                </Badge>
              ))}
            </span>
          </DetailItem>
        </DetailGrid>
      </CardContent>
    </Card>
  );
}

function PasswordCard() {
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2 text-base">
          <KeyRoundIcon className="size-4 text-primary" aria-hidden />
          رمز عبور
        </CardTitle>
        <CardDescription>پس از تغییر رمز، همه نشست‌های دیگر شما بسته می‌شوند.</CardDescription>
      </CardHeader>
      <CardContent>
        <Button asChild variant="outline">
          <Link href="/change-password">
            <KeyRoundIcon /> تغییر رمز عبور
          </Link>
        </Button>
      </CardContent>
    </Card>
  );
}

/** The signed-in admin's own account: profile, two-step verification, password. */
export function AccountPage() {
  const me = useMe();
  return (
    <>
      <PageHeader title="حساب من" description="مشخصات و امنیت ورود حساب شما." />
      {me.data ? (
        <div className="flex max-w-3xl flex-col gap-4">
          <ProfileCard me={me.data} />
          <TwoStepCard me={me.data} />
          <PasswordCard />
        </div>
      ) : (
        <Skeleton className="h-96 w-full max-w-3xl" />
      )}
    </>
  );
}
