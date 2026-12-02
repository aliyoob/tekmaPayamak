'use client';

import { zodResolver } from '@hookform/resolvers/zod';
import { useQueryClient } from '@tanstack/react-query';
import { LockKeyholeIcon, LogOutIcon } from 'lucide-react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useEffect, useId } from 'react';
import { useForm } from 'react-hook-form';
import { toast } from 'sonner';
import { z } from 'zod';
import { useChangePassword, useLogout } from '@/api/core/auth/auth';
import type { Me } from '@/api/core/model';
import { isApiError } from '@/api/fetcher';
import { ErrorAlert } from '@/components/common/feedback';
import { FullPageSpinner } from '@/components/common/full-page-spinner';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Spinner } from '@/components/ui/spinner';
import { applyFieldErrors, problemMessages } from '@/lib/errors';
import { forgetSession, meQueryKey, useMe } from './session';

export const changePasswordSchema = z
  .object({
    currentPassword: z.string().min(1, 'رمز فعلی را وارد کنید.'),
    newPassword: z.string().min(12, 'رمز جدید باید دست‌کم ۱۲ نویسه باشد.').max(128, 'رمز جدید حداکثر ۱۲۸ نویسه است.'),
    confirm: z.string(),
  })
  .refine((v) => v.newPassword === v.confirm, { path: ['confirm'], message: 'تکرار رمز با رمز جدید یکسان نیست.' })
  .refine((v) => v.newPassword !== v.currentPassword, { path: ['newPassword'], message: 'رمز جدید باید با رمز فعلی متفاوت باشد.' });

type Values = z.infer<typeof changePasswordSchema>;

export function ChangePasswordForm() {
  const me = useMe();
  const router = useRouter();
  const queryClient = useQueryClient();
  const forced = !!me.data?.mustChangePassword;
  const ids = { current: useId(), next: useId(), confirm: useId() };

  const form = useForm<Values>({ resolver: zodResolver(changePasswordSchema), defaultValues: { currentPassword: '', newPassword: '', confirm: '' } });
  const change = useChangePassword({ mutation: { meta: { inlineErrors: true } } });
  const logout = useLogout({
    mutation: {
      meta: { inlineErrors: true },
      onSettled: () => {
        forgetSession(queryClient);
        router.replace('/login');
      },
    },
  });

  const unauthorized = me.isError && isApiError(me.error) && me.error.status === 401;
  useEffect(() => {
    if (unauthorized) router.replace('/login?next=/change-password');
  }, [unauthorized, router]);

  if (me.isPending || unauthorized) return <FullPageSpinner />;

  const submit = form.handleSubmit((v) =>
    change.mutate(
      { data: { currentPassword: v.currentPassword, newPassword: v.newPassword } },
      {
        onSuccess: () => {
          queryClient.setQueryData<Me>(meQueryKey, (old) =>
            old ? { ...old, mustChangePassword: false, admin: { ...old.admin, mustChangePassword: false } } : old,
          );
          toast.success('رمز عبور تغییر کرد. نشست‌های دیگر شما بسته شد.');
          router.replace('/');
        },
        onError: (e) => {
          if (!isApiError(e)) return;
          if (e.code === 'invalid_current_password') form.setError('currentPassword', { message: problemMessages.invalid_current_password });
          else if (e.code === 'weak_password' || e.code === 'password_reused') form.setError('newPassword', { message: problemMessages[e.code] });
          else applyFieldErrors(e, form.setError, { fields: ['currentPassword', 'newPassword'] });
        },
      },
    ),
  );

  const err = form.formState.errors;
  const handled = isApiError(change.error) && ['invalid_current_password', 'weak_password', 'password_reused', 'validation_failed'].includes(change.error.code);

  return (
    <Card className="w-full max-w-md">
      <CardHeader className="items-center text-center">
        <span className="mx-auto mb-2 grid size-11 place-items-center rounded-xl bg-primary/10 text-primary">
          <LockKeyholeIcon className="size-5" aria-hidden />
        </span>
        <CardTitle className="text-lg">{forced ? 'تغییر رمز موقت' : 'تغییر رمز عبور'}</CardTitle>
        <CardDescription>
          {forced ? 'با رمز موقت وارد شده‌اید. پیش از استفاده از پنل، رمز عبور تازه‌ای انتخاب کنید.' : 'پس از تغییر، همه نشست‌های دیگر شما بسته می‌شوند.'}
        </CardDescription>
      </CardHeader>
      <CardContent>
        <form onSubmit={submit} noValidate className="flex flex-col gap-5">
          <FieldGroup>
            <Field data-invalid={!!err.currentPassword}>
              <FieldLabel htmlFor={ids.current}>{forced ? 'رمز موقت' : 'رمز فعلی'}</FieldLabel>
              <Input
                id={ids.current}
                type="password"
                dir="ltr"
                autoComplete="current-password"
                aria-invalid={!!err.currentPassword}
                {...form.register('currentPassword')}
              />
              <FieldError errors={[err.currentPassword]} />
            </Field>
            <Field data-invalid={!!err.newPassword}>
              <FieldLabel htmlFor={ids.next}>رمز جدید</FieldLabel>
              <Input id={ids.next} type="password" dir="ltr" autoComplete="new-password" aria-invalid={!!err.newPassword} {...form.register('newPassword')} />
              {err.newPassword ? (
                <FieldError errors={[err.newPassword]} />
              ) : (
                <FieldDescription>دست‌کم ۱۲ نویسه؛ عبارتی طولانی و غیرقابل‌حدس بهتر از ترکیب‌های کوتاه است.</FieldDescription>
              )}
            </Field>
            <Field data-invalid={!!err.confirm}>
              <FieldLabel htmlFor={ids.confirm}>تکرار رمز جدید</FieldLabel>
              <Input id={ids.confirm} type="password" dir="ltr" autoComplete="new-password" aria-invalid={!!err.confirm} {...form.register('confirm')} />
              <FieldError errors={[err.confirm]} />
            </Field>
          </FieldGroup>
          {change.error && !handled ? <ErrorAlert error={change.error} /> : null}
          <Button type="submit" size="lg" disabled={change.isPending}>
            {change.isPending && <Spinner />}
            ذخیره رمز جدید
          </Button>
          {forced ? (
            <Button type="button" variant="ghost" onClick={() => logout.mutate()} disabled={logout.isPending}>
              <LogOutIcon /> خروج
            </Button>
          ) : (
            <Button asChild variant="ghost">
              <Link href="/">بازگشت به پنل</Link>
            </Button>
          )}
        </form>
      </CardContent>
    </Card>
  );
}
