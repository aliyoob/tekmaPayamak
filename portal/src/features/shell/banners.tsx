'use client';

import { Banner, toast } from '@tekma/ui';
import { useResendEmailVerification } from '@/api/generated/auth/auth';
import { useGetDashboard } from '@/api/generated/dashboard/dashboard';
import type { DashboardAlert, Me } from '@/api/generated/model';
import { hasPermission } from '@/features/auth/session';

/**
 * State banners above every page, driven by Me and the dashboard's alerts:
 * KYC (incomplete / checking / in review / rejected), email unverified, low
 * balance. At most two show, most important first.
 */
export function ShellBanners({ me }: { me: Me }) {
  const account = me.account;
  const dashboard = useGetDashboard({ query: { staleTime: 60_000, enabled: !!account } });
  const resend = useResendEmailVerification({
    mutation: { onSuccess: () => toast.success('پیوند تأیید دوباره به ایمیل شما ارسال شد.') },
  });
  if (!account) return null;

  const alerts = new Set<DashboardAlert>(dashboard.data?.alerts ?? []);
  const canKyc = hasPermission(me, 'kyc.manage');
  const canPay = hasPermission(me, 'wallet.pay');
  const items: React.ReactNode[] = [];

  if (account.kycStatus === 'rejected' || alerts.has('kyc_rejected')) {
    items.push(
      <Banner key="kyc-rejected" tone="danger" action={canKyc ? { label: 'مشاهده دلیل', href: '/kyc' } : undefined}>
        احراز هویت شما رد شد.
      </Banner>,
    );
  } else if (account.kycStatus === 'pending' || alerts.has('kyc_pending')) {
    items.push(
      <Banner key="kyc-pending" tone="info" dismissible dismissKey={`kyc-pending-${account.id}`}>
        مدارک احراز هویت شما در حال بررسی است.
      </Banner>,
    );
  } else if (account.kycStatus === 'checking' || alerts.has('kyc_checking')) {
    items.push(
      <Banner key="kyc-checking" tone="info">
        استعلام هویت در حال انجام است؛ چند لحظه دیگر نتیجه را می‌بینید.
      </Banner>,
    );
  } else if (account.kycLevel === 0) {
    items.push(
      <Banner key="kyc-required" tone="warning" action={canKyc ? { label: 'تکمیل احراز', href: '/kyc' } : undefined}>
        احراز هویت ناقص است؛ تا تکمیل آن فقط ارسال آزمایشی ممکن است.
      </Banner>,
    );
  }

  // Below level 1 the wallet cannot be topped up yet: the KYC banner says what to do.
  if (alerts.has('low_balance') && account.kycLevel >= 1 && hasPermission(me, 'wallet.read')) {
    items.push(
      <Banner
        key="low-balance"
        tone="warning"
        action={canPay ? { label: 'افزایش موجودی', href: '/wallet' } : undefined}
        dismissible
        dismissKey={`low-balance-${account.id}`}
      >
        موجودی کیف پول کم است.
      </Banner>,
    );
  }

  if (me.user.email && !me.user.emailVerified) {
    items.push(
      <Banner
        key="email"
        tone="warning"
        dismissible
        dismissKey={`email-${me.user.id}`}
        action={{ label: resend.isPending ? 'در حال ارسال…' : 'تأیید ایمیل', onClick: () => !resend.isPending && resend.mutate() }}
      >
        ایمیل شما هنوز تأیید نشده است.
      </Banner>,
    );
  }

  return <>{items.slice(0, 2)}</>;
}
