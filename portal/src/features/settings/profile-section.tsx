'use client';

import { zodResolver } from '@hookform/resolvers/zod';
import { useQueryClient } from '@tanstack/react-query';
import { Avatar, Button, Field, formatCountdown, FormError, Input, MobileText, Skeleton, StatusBadge, toast, useCountdown } from '@tekma/ui';
import { MailCheck, Save } from 'lucide-react';
import { useState } from 'react';
import { useForm } from 'react-hook-form';
import { z } from 'zod';
import { isApiError } from '@/api/fetcher';
import { useResendEmailVerification, useUpdateProfile } from '@/api/generated/auth/auth';
import type { Me } from '@/api/generated/model';
import { rememberSession, useMe } from '@/features/auth/session';
import { applyFieldErrors, errorMessage } from '@/lib/errors';
import { SettingsCard } from './settings-nav';

const schema = z.object({
  name: z.string().trim().min(2, 'نام دست‌کم ۲ حرف است.').max(100, 'نام طولانی است.'),
  email: z
    .string()
    .trim()
    .max(200, 'ایمیل طولانی است.')
    .refine((v) => v === '' || z.email().safeParse(v).success, 'ایمیل معتبر نیست.'),
});
type Values = z.infer<typeof schema>;

/** /settings — name and email (with its verification state). */
export function ProfileSection() {
  const me = useMe();
  if (!me.data) {
    return (
      <SettingsCard title="پروفایل">
        <div className="flex flex-col gap-4" aria-busy>
          <Skeleton className="h-12 w-48 rounded-full" />
          <Skeleton className="h-11" />
          <Skeleton className="h-11" />
        </div>
      </SettingsCard>
    );
  }
  return <ProfileForm me={me.data} key={me.data.user.id} />;
}

function ProfileForm({ me }: { me: Me }) {
  const queryClient = useQueryClient();
  const [formError, setFormError] = useState<string | null>(null);
  const { register, handleSubmit, setError, reset, formState } = useForm<Values>({
    resolver: zodResolver(schema),
    defaultValues: { name: me.user.name, email: me.user.email ?? '' },
  });
  const update = useUpdateProfile({ mutation: { meta: { inlineErrors: true } } });
  const cooldown = useCountdown(0);
  const resend = useResendEmailVerification({
    mutation: {
      meta: { inlineErrors: true },
      onSuccess: () => {
        toast.success('پیوند تأیید به ایمیل شما ارسال شد.');
        cooldown.restart(60);
      },
      onError: (e) => {
        toast.error(errorMessage(e));
        if (isApiError(e) && e.retryAfter) cooldown.restart(e.retryAfter);
      },
    },
  });
  const user = me.user;

  const onSubmit = handleSubmit((v) => {
    setFormError(null);
    const emailChanged = (v.email || null) !== (user.email ?? null);
    update.mutate(
      { data: { name: v.name, ...(emailChanged ? { email: v.email || null } : {}) } },
      {
        onSuccess: (next) => {
          rememberSession(queryClient, next);
          reset({ name: next.user.name, email: next.user.email ?? '' });
          toast.success(emailChanged && next.user.email ? 'ذخیره شد؛ پیوند تأیید به ایمیل تازه ارسال شد.' : 'ذخیره شد.');
        },
        onError: (e) => {
          const rest = applyFieldErrors(e, setError, { fields: ['name', 'email'] });
          if (!isApiError(e) || e.fieldErrors.length === 0 || rest.length) setFormError(errorMessage(e));
        },
      },
    );
  });

  return (
    <SettingsCard title="پروفایل" description="نام شما در فعالیت‌ها و دعوت‌ها دیده می‌شود.">
      <form onSubmit={onSubmit} noValidate className="flex flex-col gap-5">
        <div className="flex items-center gap-4 rounded-2xl bg-muted/40 p-4">
          <Avatar name={user.name} size="lg" />
          <div className="min-w-0">
            <p className="truncate font-bold">{user.name}</p>
            <MobileText value={user.mobile} className="text-[0.8125rem] text-muted-foreground" />
          </div>
        </div>
        <div className="grid gap-5 sm:grid-cols-2">
          <Field label="نام و نام خانوادگی" error={formState.errors.name?.message} required>
            <Input {...register('name')} autoComplete="name" />
          </Field>
          <Field
            label="ایمیل"
            error={formState.errors.email?.message}
            labelEnd={
              user.email ? (
                user.emailVerified ? (
                  <StatusBadge tone="success">تأیید شده</StatusBadge>
                ) : (
                  <StatusBadge tone="warning">تأیید نشده</StatusBadge>
                )
              ) : undefined
            }
            description={!user.email ? 'برای رسیدها و هشدارها (اختیاری)' : undefined}
          >
            <Input {...register('email')} type="email" dir="ltr" className="text-end" autoComplete="email" placeholder="name@example.com" />
          </Field>
        </div>
        {user.email && !user.emailVerified && (
          <div className="flex flex-col gap-3 rounded-2xl border border-tone-orange/25 bg-tone-amber-soft/50 p-4 sm:flex-row sm:items-center">
            <MailCheck className="size-5 shrink-0 text-tone-orange" aria-hidden />
            <p className="min-w-0 flex-1 text-[0.8125rem] leading-6">پیوند تأیید را در ایمیل خود باز کنید.</p>
            <Button type="button" variant="secondary" size="sm" onClick={() => resend.mutate()} loading={resend.isPending} disabled={!cooldown.done}>
              {cooldown.done ? 'ارسال دوباره' : `ارسال دوباره (${formatCountdown(cooldown.left)})`}
            </Button>
          </div>
        )}
        <FormError>{formError}</FormError>
        <div className="flex justify-end">
          <Button type="submit" loading={update.isPending} disabled={!formState.isDirty}>
            <Save />
            ذخیره
          </Button>
        </div>
      </form>
    </SettingsCard>
  );
}
