'use client';

import { useQueryClient } from '@tanstack/react-query';
import { Button, Field, formatNumber, Input, Skeleton, Switch, toast, tomanToRial } from '@tekma/ui';
import { Mail, MessageSquare, Save } from 'lucide-react';
import { useState } from 'react';
import {
  getGetNotificationPreferencesQueryKey,
  useGetNotificationPreferences,
  useUpdateNotificationPreferences,
} from '@/api/generated/notifications/notifications';
import type { NotificationPreferences } from '@/api/generated/model';
import { useMe } from '@/features/auth/session';
import { parseTomanInput } from '@/features/wallet/amount';
import { errorMessage } from '@/lib/errors';
import { PREF_EVENTS, type PrefEvent } from './labels';
import { SettingsCard } from './settings-nav';

/** /settings/notifications — which events reach the user by SMS and email, and the low-balance threshold. */
export function NotificationsSection() {
  const queryClient = useQueryClient();
  const me = useMe();
  const prefs = useGetNotificationPreferences();
  const key = getGetNotificationPreferencesQueryKey();
  const save = useUpdateNotificationPreferences({
    mutation: {
      meta: { inlineErrors: true },
      // Optimistic: the switch moves at once; rolled back on error.
      onMutate: async ({ data }) => {
        await queryClient.cancelQueries({ queryKey: key });
        const before = queryClient.getQueryData<NotificationPreferences>(key);
        queryClient.setQueryData(key, data);
        return { before };
      },
      onError: (e, _v, ctx) => {
        if (ctx?.before) queryClient.setQueryData(key, ctx.before);
        toast.error(errorMessage(e));
      },
      onSuccess: (data) => queryClient.setQueryData(key, data),
    },
  });
  const emailOk = !!me.data?.user.email && !!me.data.user.emailVerified;

  const toggle = (event: PrefEvent, channel: 'sms' | 'email', value: boolean) => {
    const p = prefs.data;
    if (!p) return;
    save.mutate({ data: { ...p, [event]: { ...p[event], [channel]: value } } });
  };

  return (
    <>
      <SettingsCard title="اعلان‌ها" description="هر رویداد از کدام راه به شما برسد؛ اعلان درون پنل همیشه روشن است.">
        <div className="overflow-hidden rounded-2xl border">
          <div className="grid grid-cols-[minmax(0,1fr)_4.5rem_4.5rem] items-center gap-2 border-b bg-muted/50 px-4 py-2.5 text-xs font-medium text-muted-foreground">
            <span>رویداد</span>
            <span className="flex items-center justify-center gap-1">
              <MessageSquare className="size-3.5" aria-hidden />
              پیامک
            </span>
            <span className="flex items-center justify-center gap-1">
              <Mail className="size-3.5" aria-hidden />
              ایمیل
            </span>
          </div>
          <ul className="divide-y">
            {PREF_EVENTS.map((e) => (
              <li key={e.key} className="grid grid-cols-[minmax(0,1fr)_4.5rem_4.5rem] items-center gap-2 px-4 py-3.5">
                <div className="min-w-0">
                  <p className="text-sm font-medium">{e.label}</p>
                  <p className="truncate text-xs text-muted-foreground">{e.hint}</p>
                </div>
                {(['sms', 'email'] as const).map((ch) => (
                  <span key={ch} className="flex justify-center">
                    {prefs.data ? (
                      <Switch
                        checked={prefs.data[e.key][ch]}
                        onCheckedChange={(v) => toggle(e.key, ch, v)}
                        disabled={ch === 'email' && !emailOk}
                        aria-label={`${e.label} با ${ch === 'sms' ? 'پیامک' : 'ایمیل'}`}
                      />
                    ) : (
                      <Skeleton className="h-6 w-11 rounded-full" />
                    )}
                  </span>
                ))}
              </li>
            ))}
          </ul>
        </div>
        {me.data && !emailOk && <p className="mt-3 text-xs text-muted-foreground">برای اعلان ایمیلی، ایمیل خود را در پروفایل ثبت و تأیید کنید.</p>}
      </SettingsCard>
      {prefs.data ? (
        <ThresholdCard prefs={prefs.data} onSave={(p) => save.mutateAsync({ data: p })} saving={save.isPending} />
      ) : (
        <SettingsCard title="آستانه موجودی کم">
          <Skeleton className="h-11 max-w-xs" />
        </SettingsCard>
      )}
    </>
  );
}

function ThresholdCard({
  prefs,
  onSave,
  saving,
}: {
  prefs: NotificationPreferences;
  onSave: (p: NotificationPreferences) => Promise<unknown>;
  saving: boolean;
}) {
  const initial = formatNumber(Math.round(prefs.lowBalanceThreshold / 10));
  const [text, setText] = useState(initial);
  const toman = parseTomanInput(text);
  const dirty = text !== initial;
  const error = toman === null ? 'مبلغ را وارد کنید.' : null;
  return (
    <SettingsCard title="آستانه موجودی کم" description="وقتی موجودی از این مبلغ کمتر شد خبرتان می‌کنیم.">
      <form
        className="flex flex-col gap-4 sm:flex-row sm:items-start"
        onSubmit={(e) => {
          e.preventDefault();
          if (toman === null) return;
          onSave({ ...prefs, lowBalanceThreshold: tomanToRial(toman) }).then(
            () => toast.success('آستانه ذخیره شد.'),
            () => undefined,
          );
        }}
      >
        <Field label="مبلغ" error={dirty ? (error ?? undefined) : undefined} className="sm:w-64">
          <Input
            value={text}
            onChange={(e) => {
              const n = parseTomanInput(e.target.value);
              setText(n === null ? '' : formatNumber(n));
            }}
            inputMode="numeric"
            dir="ltr"
            className="text-end tabular-nums-fa"
            end={<span className="pe-2 text-xs text-muted-foreground">تومان</span>}
          />
        </Field>
        <Button type="submit" variant="secondary" className="sm:mt-6" disabled={!dirty || !!error} loading={saving && dirty}>
          <Save />
          ذخیره
        </Button>
      </form>
    </SettingsCard>
  );
}
