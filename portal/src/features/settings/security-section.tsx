'use client';

import { zodResolver } from '@hookform/resolvers/zod';
import { useQueryClient } from '@tanstack/react-query';
import {
  Button,
  CopyField,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Field,
  FormError,
  IconTile,
  OtpInput,
  PasswordField,
  Skeleton,
  StatusBadge,
  toast,
} from '@tekma/ui';
import { KeyRound, ScanLine, ShieldCheck, ShieldOff, Smartphone } from 'lucide-react';
import { QRCodeSVG } from 'qrcode.react';
import { useState } from 'react';
import { useForm } from 'react-hook-form';
import { z } from 'zod';
import { isApiError } from '@/api/fetcher';
import { getListSessionsQueryKey, useChangePassword, useConfirmTotp, useDisableTotp, useSetupTotp } from '@/api/generated/auth/auth';
import type { TotpSetup } from '@/api/generated/model';
import { meQueryKey, useMe } from '@/features/auth/session';
import { applyCodeToField, applyFieldErrors, errorMessage } from '@/lib/errors';
import { SettingsCard } from './settings-nav';

const passwordSchema = z
  .object({
    currentPassword: z.string().min(1, 'رمز فعلی را وارد کنید.'),
    newPassword: z.string().min(8, 'رمز تازه دست‌کم ۸ نویسه است.').max(128, 'رمز طولانی است.'),
    confirm: z.string(),
  })
  .refine((v) => v.newPassword === v.confirm, { path: ['confirm'], message: 'تکرار رمز یکسان نیست.' })
  .refine((v) => v.newPassword !== v.currentPassword, { path: ['newPassword'], message: 'رمز تازه باید با رمز فعلی فرق کند.' });
type PasswordValues = z.infer<typeof passwordSchema>;

/** /settings/security — change password and two-step verification. */
export function SecuritySection() {
  return (
    <>
      <PasswordCard />
      <TotpCard />
    </>
  );
}

function PasswordCard() {
  const queryClient = useQueryClient();
  const [formError, setFormError] = useState<string | null>(null);
  const { register, handleSubmit, setError, reset, formState } = useForm<PasswordValues>({
    resolver: zodResolver(passwordSchema),
    defaultValues: { currentPassword: '', newPassword: '', confirm: '' },
  });
  const change = useChangePassword({ mutation: { meta: { inlineErrors: true } } });
  const onSubmit = handleSubmit((v) => {
    setFormError(null);
    change.mutate(
      { data: { currentPassword: v.currentPassword, newPassword: v.newPassword } },
      {
        onSuccess: () => {
          reset();
          toast.success('رمز عبور تغییر کرد؛ نشست‌های دیگر بسته شد.');
          void queryClient.invalidateQueries({ queryKey: getListSessionsQueryKey() });
        },
        onError: (e) => {
          if (applyCodeToField(e, setError, { invalid_credentials: 'currentPassword', weak_password: 'newPassword' })) return;
          const rest = applyFieldErrors(e, setError, { fields: ['currentPassword', 'newPassword'] });
          if (!isApiError(e) || e.fieldErrors.length === 0 || rest.length) setFormError(errorMessage(e));
        },
      },
    );
  });
  const err = formState.errors;
  return (
    <SettingsCard title="رمز عبور" description="پس از تغییر، از دستگاه‌های دیگر خارج می‌شوید.">
      <form onSubmit={onSubmit} noValidate className="flex flex-col gap-5">
        <Field label="رمز فعلی" error={err.currentPassword?.message} className="sm:max-w-sm">
          <PasswordField {...register('currentPassword')} autoComplete="current-password" />
        </Field>
        <div className="grid gap-5 sm:grid-cols-2">
          <Field label="رمز تازه" error={err.newPassword?.message}>
            <PasswordField {...register('newPassword')} autoComplete="new-password" showStrength />
          </Field>
          <Field label="تکرار رمز تازه" error={err.confirm?.message}>
            <PasswordField {...register('confirm')} autoComplete="new-password" />
          </Field>
        </div>
        <FormError>{formError}</FormError>
        <div className="flex justify-end">
          <Button type="submit" loading={change.isPending}>
            <KeyRound />
            تغییر رمز
          </Button>
        </div>
      </form>
    </SettingsCard>
  );
}

function TotpCard() {
  const me = useMe();
  const queryClient = useQueryClient();
  const [setup, setSetup] = useState<TotpSetup | null>(null);
  const [code, setCode] = useState('');
  const [codeError, setCodeError] = useState<string | null>(null);
  const [disableOpen, setDisableOpen] = useState(false);
  const start = useSetupTotp({ mutation: { meta: { inlineErrors: true }, onSuccess: setSetup, onError: (e) => toast.error(errorMessage(e)) } });
  const confirm = useConfirmTotp({ mutation: { meta: { inlineErrors: true } } });
  const enabled = me.data?.user.totpEnabled;

  const submitCode = (value: string) => {
    if (value.length !== 6 || confirm.isPending) return;
    setCodeError(null);
    confirm.mutate(
      { data: { code: value } },
      {
        onSuccess: () => {
          setSetup(null);
          setCode('');
          toast.success('تأیید دومرحله‌ای روشن شد.');
          void queryClient.invalidateQueries({ queryKey: meQueryKey });
        },
        onError: (e) => {
          setCode('');
          setCodeError(errorMessage(e));
          if (isApiError(e) && e.code === 'no_pending_totp') setSetup(null);
        },
      },
    );
  };

  return (
    <SettingsCard
      title="تأیید دومرحله‌ای"
      description="هنگام ورود، کد برنامه Authenticator هم خواسته می‌شود."
      action={
        me.data ? (
          enabled ? (
            <StatusBadge tone="success">روشن</StatusBadge>
          ) : (
            <StatusBadge tone="neutral">خاموش</StatusBadge>
          )
        ) : (
          <Skeleton className="h-6 w-14 rounded-full" />
        )
      }
    >
      {!me.data ? (
        <Skeleton className="h-16 rounded-2xl" />
      ) : enabled ? (
        <div className="flex flex-col gap-4 rounded-2xl bg-tone-green-soft/50 p-4 sm:flex-row sm:items-center">
          <IconTile tone="green">
            <ShieldCheck />
          </IconTile>
          <p className="min-w-0 flex-1 text-sm">حساب کاربری شما با کد برنامه محافظت می‌شود.</p>
          <Button variant="destructive-soft" onClick={() => setDisableOpen(true)}>
            <ShieldOff />
            خاموش کردن
          </Button>
        </div>
      ) : setup ? (
        <div className="grid animate-fade-up gap-6 md:grid-cols-[auto_minmax(0,1fr)] md:items-start">
          <div className="mx-auto rounded-2xl border bg-white p-3 shadow-card">
            <QRCodeSVG value={setup.otpauthUrl} size={168} marginSize={1} title="کد QR تأیید دومرحله‌ای" />
          </div>
          <div className="flex flex-col gap-4">
            <ol className="flex flex-col gap-2 text-[0.8125rem] leading-6 text-muted-foreground">
              <li className="flex gap-2">
                <ScanLine className="mt-1 size-4 shrink-0 text-primary" aria-hidden />
                کد QR را با Google Authenticator یا برنامه مشابه اسکن کنید.
              </li>
              <li className="flex gap-2">
                <Smartphone className="mt-1 size-4 shrink-0 text-primary" aria-hidden />
                کد ۶ رقمی برنامه را وارد کنید.
              </li>
            </ol>
            <CopyField value={setup.secret} label="کلید دستی" />
            <Field label="کد ۶ رقمی" error={codeError ?? undefined}>
              <OtpInput
                length={6}
                value={code}
                onChange={setCode}
                onComplete={submitCode}
                invalid={!!codeError}
                className="mx-0"
                autoFocus
                disabled={confirm.isPending}
              />
            </Field>
            <div className="flex gap-2">
              <Button onClick={() => submitCode(code)} loading={confirm.isPending} disabled={code.length !== 6}>
                روشن کردن
              </Button>
              <Button variant="ghost" onClick={() => setSetup(null)}>
                انصراف
              </Button>
            </div>
          </div>
        </div>
      ) : (
        <div className="flex flex-col gap-4 rounded-2xl border border-dashed p-4 sm:flex-row sm:items-center">
          <IconTile tone="slate">
            <ShieldOff />
          </IconTile>
          <p className="min-w-0 flex-1 text-sm text-muted-foreground">با روشن کردن آن، حتی با داشتن رمز کسی نمی‌تواند وارد حساب شما شود.</p>
          <Button onClick={() => start.mutate()} loading={start.isPending}>
            <ShieldCheck />
            روشن کردن
          </Button>
        </div>
      )}
      <DisableTotpDialog open={disableOpen} onOpenChange={setDisableOpen} />
    </SettingsCard>
  );
}

function DisableTotpDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const queryClient = useQueryClient();
  const [password, setPassword] = useState('');
  const [error, setError] = useState<string | null>(null);
  const disable = useDisableTotp({ mutation: { meta: { inlineErrors: true } } });
  const close = (o: boolean) => {
    if (!o) {
      setPassword('');
      setError(null);
    }
    onOpenChange(o);
  };
  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogContent className="sm:max-w-sm">
        <form
          className="flex flex-col gap-5"
          onSubmit={(e) => {
            e.preventDefault();
            if (!password) return setError('رمز عبور را وارد کنید.');
            disable.mutate(
              { data: { password } },
              {
                onSuccess: () => {
                  toast.success('تأیید دومرحله‌ای خاموش شد.');
                  void queryClient.invalidateQueries({ queryKey: meQueryKey });
                  close(false);
                },
                onError: (e) => setError(isApiError(e) && e.code === 'invalid_credentials' ? 'رمز عبور درست نیست.' : errorMessage(e)),
              },
            );
          }}
        >
          <DialogHeader>
            <DialogTitle>خاموش کردن تأیید دومرحله‌ای</DialogTitle>
            <DialogDescription>برای تأیید، رمز عبور خود را وارد کنید.</DialogDescription>
          </DialogHeader>
          <Field label="رمز عبور" error={error ?? undefined}>
            <PasswordField value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="current-password" autoFocus />
          </Field>
          <DialogFooter>
            <Button type="button" variant="secondary" onClick={() => close(false)}>
              انصراف
            </Button>
            <Button type="submit" variant="destructive" loading={disable.isPending}>
              خاموش کردن
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
