'use client';

import { useQueryClient } from '@tanstack/react-query';
import { AppLink, Button, CopyField, Field, formatNumber, Hint, Input, JalaliDate, Skeleton, StatusBadge, toast, toPersianDigits } from '@tekma/ui';
import { ChevronLeft, Save } from 'lucide-react';
import { useState, type ReactNode } from 'react';
import { getGetAccountQueryKey, useGetAccount, useUpdateAccount } from '@/api/generated/account/account';
import type { Account } from '@/api/generated/model';
import { meQueryKey, useCan } from '@/features/auth/session';
import { errorMessage } from '@/lib/errors';
import { accountStatusLabel, accountTypeLabel, kycLevelLabel, kycStatusLabel, roleLabel } from '@/lib/labels';
import { SettingsCard } from './settings-nav';

/** /settings/account — the active account: rename (owner/admin), id, legal and limit facts. */
export function AccountSection() {
  const account = useGetAccount();
  const { can, me } = useCan();
  if (!account.data) {
    return (
      <SettingsCard title="حساب">
        <div className="flex flex-col gap-4" aria-busy>
          <Skeleton className="h-11 max-w-md" />
          <Skeleton className="h-11 max-w-md" />
          <Skeleton className="h-24" />
        </div>
      </SettingsCard>
    );
  }
  return (
    <>
      <RenameCard account={account.data} canRename={can('account.manage')} key={account.data.id + account.data.name} />
      <FactsCard account={account.data} role={me?.role ? roleLabel[me.role] : null} />
    </>
  );
}

function RenameCard({ account, canRename }: { account: Account; canRename: boolean }) {
  const queryClient = useQueryClient();
  const [name, setName] = useState(account.name);
  const [error, setError] = useState<string | null>(null);
  const update = useUpdateAccount({ mutation: { meta: { inlineErrors: true } } });
  const trimmed = name.trim();
  const invalid = trimmed.length < 2 ? 'نام دست‌کم ۲ حرف است.' : trimmed.length > 150 ? 'نام طولانی است.' : null;
  return (
    <SettingsCard title="حساب" description="نام حساب در منو و دعوت‌ها دیده می‌شود؛ نام رسمی از احراز هویت می‌آید.">
      <form
        className="flex flex-col gap-5"
        onSubmit={(e) => {
          e.preventDefault();
          if (invalid) return setError(invalid);
          setError(null);
          update.mutate(
            { data: { name: trimmed } },
            {
              onSuccess: (a) => {
                queryClient.setQueryData(getGetAccountQueryKey(), a);
                void queryClient.invalidateQueries({ queryKey: meQueryKey });
                toast.success('نام حساب ذخیره شد.');
              },
              onError: (err) => setError(errorMessage(err)),
            },
          );
        }}
      >
        <div className="flex flex-col gap-4 sm:flex-row sm:items-start">
          <Field label="نام حساب" error={error ?? undefined} className="sm:max-w-md sm:flex-1">
            {canRename ? (
              <Input value={name} onChange={(e) => setName(e.target.value)} maxLength={150} />
            ) : (
              <Hint label="فقط مالک یا مدیر حساب">
                <span tabIndex={0} className="block">
                  <Input value={account.name} disabled readOnly />
                </span>
              </Hint>
            )}
          </Field>
          {canRename && (
            <Button type="submit" variant="secondary" className="sm:mt-6" disabled={trimmed === account.name} loading={update.isPending}>
              <Save />
              ذخیره
            </Button>
          )}
        </div>
        <Field label="شناسه حساب" description="برای پیگیری با پشتیبانی" className="sm:max-w-md">
          <CopyField value={account.id} label="شناسه حساب" />
        </Field>
      </form>
    </SettingsCard>
  );
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-1.5">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="text-sm font-medium">{children}</dd>
    </div>
  );
}

function FactsCard({ account, role }: { account: Account; role: string | null }) {
  const status = accountStatusLabel[account.status];
  const kyc = kycStatusLabel[account.kycStatus];
  return (
    <SettingsCard title="مشخصات">
      <dl className="grid gap-5 sm:grid-cols-2 lg:grid-cols-3">
        <Fact label="نوع">{accountTypeLabel[account.type]}</Fact>
        <Fact label="نام رسمی">{account.legalName ?? <span className="text-muted-foreground">پس از احراز</span>}</Fact>
        <Fact label="نقش شما">{role ?? '—'}</Fact>
        <Fact label="وضعیت">
          <StatusBadge tone={status.tone}>{status.label}</StatusBadge>
        </Fact>
        <Fact label="احراز هویت">
          <AppLink
            href="/kyc"
            className="inline-flex items-center gap-2 rounded-md outline-none hover:underline focus-visible:ring-2 focus-visible:ring-ring/40"
          >
            {kycLevelLabel(account.kycLevel)}
            <StatusBadge tone={kyc.tone}>{kyc.label}</StatusBadge>
            <ChevronLeft className="size-4 text-muted-foreground ltr:rotate-180" aria-hidden />
          </AppLink>
        </Fact>
        <Fact label="ارسال واقعی">
          {account.canSend ? <StatusBadge tone="success">فعال</StatusBadge> : <StatusBadge tone="neutral">فقط آزمایشی</StatusBadge>}
        </Fact>
        <Fact label="سقف روزانه">{account.dailyMessageLimit > 0 ? `${formatNumber(account.dailyMessageLimit)} پیامک` : '—'}</Fact>
        <Fact label="سرعت ارسال">{`${toPersianDigits(account.maxTps)} پیامک در ثانیه`}</Fact>
        <Fact label="ایجاد">
          <JalaliDate value={account.createdAt} format="long" />
        </Fact>
      </dl>
    </SettingsCard>
  );
}
