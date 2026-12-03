'use client';

import { AppLink, Badge, Button, StatusBadge, toPersianDigits } from '@tekma/ui';
import { BadgeCheck, Building2, Clock3, FileStack, Hourglass, PartyPopper, RotateCcw, Send, ShieldCheck, ShieldX, Wallet } from 'lucide-react';
import type { ReactNode } from 'react';
import type { KycReasonCode, KycState } from '@/api/generated/model';
import { documentLabel, documentStatusLabel, LEVELS, reasonText } from './labels';
import { StatusHero } from './status-hero';

function Unlocks({ level }: { level: 1 | 2 }) {
  return (
    <ul className="grid gap-2 text-start sm:grid-cols-3">
      {LEVELS[level]!.unlocks.map((u) => {
        const Icon = u.icon;
        return (
          <li
            key={u.text}
            className="flex items-center gap-2 rounded-xl border bg-card px-3 py-2.5 text-[0.8125rem] shadow-card sm:flex-col sm:items-start sm:gap-2"
          >
            <span className="grid size-7 shrink-0 place-items-center rounded-lg bg-tone-green-soft text-tone-green">
              <Icon className="size-4" aria-hidden />
            </span>
            {u.text}
          </li>
        );
      })}
    </ul>
  );
}

function ReasonBox({ reason, children }: { reason: KycReasonCode; children?: ReactNode }) {
  const r = reasonText[reason];
  return (
    <div className="flex flex-col gap-1.5 rounded-2xl border bg-muted/30 p-4 text-start">
      <p className="text-sm font-bold">{r.text}</p>
      <p className="text-[0.8125rem] leading-6 text-muted-foreground">{r.fix}</p>
      {children}
    </div>
  );
}

/** Level 1 reached (shown once, right after the check). */
export function Level1Verified({ state, canPay, onContinue }: { state: KycState; canPay: boolean; onContinue: () => void }) {
  return (
    <StatusHero
      tone="green"
      icon={<BadgeCheck />}
      title="احراز هویت پایه انجام شد"
      description={state.person?.fullName ? `به نام ${state.person.fullName}؛ این امکانات برایتان باز شد:` : 'این امکانات برایتان باز شد:'}
      actions={
        <>
          {canPay && (
            <Button variant="secondary" asChild>
              <AppLink href="/wallet?topup=1">
                <Wallet />
                افزایش موجودی
              </AppLink>
            </Button>
          )}
          <Button onClick={onContinue}>
            ادامه احراز کامل
            <ShieldCheck />
          </Button>
        </>
      }
    >
      <Unlocks level={1} />
    </StatusHero>
  );
}

/** The person check needs a human (Shahkar mismatch, provider down): continue with documents. */
export function ManualReviewNeeded({ reason, onContinue }: { reason: KycReasonCode | null; onContinue: () => void }) {
  return (
    <StatusHero
      tone="amber"
      icon={<Hourglass />}
      title="نیاز به بررسی کارشناس"
      description="احراز خودکار کامل نشد؛ با بارگذاری مدارک، پرونده را کارشناس بررسی می‌کند."
      actions={
        <Button onClick={onContinue}>
          <FileStack />
          بارگذاری مدارک
        </Button>
      }
    >
      {reason && <ReasonBox reason={reason} />}
    </StatusHero>
  );
}

/** A rejected person or company check: the reason, the fix, attempts left, retry. */
export function Rejected({
  reason,
  attemptsLeft,
  subject,
  onRetry,
}: {
  reason: KycReasonCode;
  attemptsLeft?: number;
  subject: 'person' | 'company';
  onRetry?: () => void;
}) {
  const noAttempts = attemptsLeft !== undefined && attemptsLeft <= 0;
  return (
    <StatusHero
      tone="rose"
      icon={<ShieldX />}
      title={subject === 'person' ? 'احراز هویت تأیید نشد' : 'اطلاعات شرکت تأیید نشد'}
      actions={
        onRetry && (
          <Button onClick={onRetry} disabled={noAttempts}>
            <RotateCcw />
            اصلاح و تلاش دوباره
          </Button>
        )
      }
    >
      <ReasonBox reason={reason}>
        {attemptsLeft !== undefined && (
          <p className="mt-1 text-xs text-muted-foreground">
            {noAttempts ? 'سقف تلاش امروز پر شده است؛ فردا دوباره امتحان کنید.' : `${toPersianDigits(attemptsLeft)} تلاش دیگر برای امروز باقی است.`}
          </p>
        )}
      </ReasonBox>
    </StatusHero>
  );
}

/** The company was found and checked (shown once, right after the check). */
export function CompanyVerified({ state, onContinue }: { state: KycState; onContinue: () => void }) {
  const c = state.company!;
  const match = c.signatoryMatch === true;
  return (
    <StatusHero
      tone={match ? 'green' : 'amber'}
      icon={<Building2 />}
      title={match ? 'اطلاعات شرکت تأیید شد' : 'شرکت پیدا شد'}
      description={match ? 'نمایندگی شما با صاحبان امضا تطبیق داده شد.' : 'نام شما در فهرست صاحبان امضا نیست؛ روزنامه رسمی و معرفی‌نامه لازم است.'}
      actions={<Button onClick={onContinue}>ادامه</Button>}
    >
      <dl className="grid grid-cols-2 gap-3 rounded-2xl border bg-muted/30 p-4 text-start text-sm">
        <div className="col-span-2 flex flex-col gap-1">
          <dt className="text-xs text-muted-foreground">نام ثبتی</dt>
          <dd className="font-bold">{c.name ?? '—'}</dd>
        </div>
        <div className="flex flex-col gap-1">
          <dt className="text-xs text-muted-foreground">شماره ثبت</dt>
          <dd className="font-medium tabular-nums-fa">{c.registrationNumber ? toPersianDigits(c.registrationNumber) : '—'}</dd>
        </div>
        <div className="flex flex-col gap-1">
          <dt className="text-xs text-muted-foreground">وضعیت</dt>
          <dd>
            <StatusBadge tone="success">فعال</StatusBadge>
          </dd>
        </div>
      </dl>
    </StatusHero>
  );
}

/** Waiting for an admin: what was sent and its review state. */
export function InReview({ state, level }: { state: KycState; level: number }) {
  return (
    <StatusHero
      tone="sky"
      icon={<Clock3 />}
      title="پرونده شما در صف بررسی است"
      description={`بررسی ${level >= 2 ? 'احراز کامل' : 'احراز پایه'} معمولاً تا یک روز کاری طول می‌کشد؛ نتیجه را با پیامک خبر می‌دهیم.`}
      pulse
    >
      {state.documents.length > 0 && (
        <ul className="flex flex-col divide-y rounded-2xl border bg-card text-start shadow-card">
          {state.documents.map((d) => {
            const st = documentStatusLabel[d.status];
            return (
              <li key={d.id} className="flex items-center gap-3 px-4 py-3 text-sm">
                <FileStack className="size-4 shrink-0 text-muted-foreground" aria-hidden />
                <span className="min-w-0 flex-1 truncate">{documentLabel[d.type].label}</span>
                <StatusBadge tone={st.tone}>{st.label}</StatusBadge>
              </li>
            );
          })}
        </ul>
      )}
    </StatusHero>
  );
}

/** Level 2: everything is open. */
export function AllDone({ state }: { state: KycState }) {
  return (
    <StatusHero
      tone="green"
      icon={<PartyPopper />}
      title="احراز هویت کامل است"
      description={state.company?.name ? `حساب به نام ${state.company.name} در سطح ۲ احراز شده است.` : 'حساب شما در سطح ۲ احراز شده و همه امکانات باز است.'}
      actions={
        <>
          <Button variant="secondary" asChild>
            <AppLink href="/lines">خطوط اختصاصی</AppLink>
          </Button>
          <Button asChild>
            <AppLink href="/send">
              <Send />
              ارسال پیامک
            </AppLink>
          </Button>
        </>
      }
    >
      <Unlocks level={2} />
    </StatusHero>
  );
}

/** For members without kyc.manage. */
export function ReadOnlyNotice() {
  return (
    <div className="flex items-center gap-3 rounded-2xl border border-dashed p-4 text-sm text-muted-foreground">
      <Badge tone="slate">فقط مشاهده</Badge>
      تکمیل احراز با مالک یا مدیر حساب است.
    </div>
  );
}
