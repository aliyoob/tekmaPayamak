'use client';

import { useQueryClient } from '@tanstack/react-query';
import { Button, Card, CardContent, cn, EmptyState, formatJalaliDay, PageHeader, parseJalali, Skeleton, Stepper, toPersianDigits } from '@tekma/ui';
import { ShieldAlert } from 'lucide-react';
import { useEffect, useState, type ReactNode } from 'react';
import { getGetKycQueryKey, useGetKyc } from '@/api/generated/kyc/kyc';
import type { KycState } from '@/api/generated/model';
import { meQueryKey, useCan } from '@/features/auth/session';
import { errorMessage } from '@/lib/errors';
import { CheckingView } from './checking-view';
import { CommitmentPanel } from './commitment-panel';
import { CompanyPanel } from './company-panel';
import { DocumentsPanel } from './documents-panel';
import { IdentityPanel } from './identity-panel';
import { stepLabel } from './labels';
import { LevelOverview } from './level-overview';
import { LivenessPanel } from './liveness-panel';
import { AllDone, CompanyVerified, InReview, Level1Verified, ManualReviewNeeded, ReadOnlyNotice, Rejected } from './results';
import { ReviewPanel } from './review-panel';
import { activePanel, companyChecking, personChecking, shouldPoll, targetLevel, wizardSteps } from './steps';

/** /kyc — level overview, then the wizard driven by KycState.steps. */
export function KycPage() {
  const queryClient = useQueryClient();
  const { me, can } = useCan();
  const kyc = useGetKyc({ query: { refetchInterval: (q) => (shouldPoll(q.state.data) ? 2000 : false), refetchOnWindowFocus: true } });
  const state = kyc.data;

  // The account's level and status live in Me too (banners, nav, switcher): refresh it when KYC moves.
  const account = me?.account;
  useEffect(() => {
    if (state && account && (state.level !== account.kycLevel || state.status !== account.kycStatus)) {
      void queryClient.invalidateQueries({ queryKey: meQueryKey });
      void queryClient.invalidateQueries({ queryKey: ['/portal/v1/dashboard'] });
    }
  }, [state, account, queryClient]);

  return (
    <>
      <PageHeader title="احراز هویت" subtitle="هر سطح، امکانات بیشتری از پنل را باز می‌کند." />
      {kyc.isError ? (
        <Card>
          <EmptyState
            icon={<ShieldAlert />}
            tone="rose"
            title="وضعیت احراز بارگذاری نشد"
            description={errorMessage(kyc.error)}
            action={<Button onClick={() => void kyc.refetch()}>تلاش دوباره</Button>}
          />
        </Card>
      ) : (
        <>
          <LevelOverview state={state} />
          {state ? <KycWizard state={state} canManage={can('kyc.manage')} canPay={can('wallet.pay')} /> : <WizardSkeleton />}
          {state && state.level >= 1 && <VerifiedFacts state={state} />}
        </>
      )}
    </>
  );
}

function WizardSkeleton() {
  return (
    <Card className="flex flex-col gap-6 p-4 sm:p-6" aria-busy>
      <div className="flex justify-between gap-4">
        {[0, 1, 2, 3].map((i) => (
          <div key={i} className="flex flex-1 flex-col items-center gap-2">
            <Skeleton className="size-8 rounded-full" />
            <Skeleton className="h-3 w-14" />
          </div>
        ))}
      </div>
      <Skeleton className="h-6 w-48" />
      <div className="grid gap-4 sm:grid-cols-2">
        <Skeleton className="h-11 rounded-xl" />
        <Skeleton className="h-11 rounded-xl" />
      </div>
    </Card>
  );
}

type Shown = 'person' | 'company' | null;

function KycWizard({ state, canManage, canPay }: { state: KycState; canManage: boolean; canPay: boolean }) {
  const queryClient = useQueryClient();
  /** A result screen to show once a check the customer started here finishes. */
  const [result, setResult] = useState<Shown>(null);
  const [retry, setRetry] = useState<Shown>(null);
  /** Stay on the documents panel after an upload until «ادامه». */
  const [holdDocs, setHoldDocs] = useState(false);

  const put = (s: KycState) => queryClient.setQueryData(getGetKycQueryKey(), s);
  const refresh = () => queryClient.invalidateQueries({ queryKey: getGetKycQueryKey() });
  const started = (kind: 'person' | 'company') => (s: KycState) => {
    put(s);
    setRetry(null);
    setResult(kind);
  };

  const panel = activePanel(state);
  const docsStep = state.steps.find((s) => s.key === 'documents');
  let body: ReactNode;

  if (state.level >= 2) body = <AllDone state={state} />;
  else if (!canManage) body = panel.kind === 'in-review' ? <InReview state={state} level={panel.level} /> : <ReadOnlyNotice />;
  else if (result === 'person' && !personChecking(state)) {
    const done = () => setResult(null);
    body =
      state.level >= 1 ? (
        <Level1Verified state={state} canPay={canPay} onContinue={done} />
      ) : state.status === 'rejected' && state.rejection ? (
        <Rejected
          subject="person"
          reason={state.rejection}
          attemptsLeft={state.attemptsLeft}
          onRetry={() => {
            setResult(null);
            setRetry('person');
          }}
        />
      ) : (
        <ManualReviewNeeded reason={state.rejection} onContinue={done} />
      );
  } else if (result === 'company' && !companyChecking(state) && state.company) {
    const failed = state.steps.find((s) => s.key === 'company' && s.status === 'failed');
    body = failed?.reason ? (
      <Rejected
        subject="company"
        reason={failed.reason}
        onRetry={() => {
          setResult(null);
          setRetry('company');
        }}
      />
    ) : (
      <CompanyVerified state={state} onContinue={() => setResult(null)} />
    );
  } else if (retry === 'person' && !personChecking(state))
    body = <IdentityPanel state={state} onSubmitted={started('person')} onCancel={() => setRetry(null)} />;
  else if (retry === 'company' && !companyChecking(state))
    body = <CompanyPanel state={state} onSubmitted={started('company')} onCancel={() => setRetry(null)} />;
  else if (holdDocs && docsStep)
    body = (
      <DocumentsPanel
        state={state}
        level={docsStep.level}
        reason={null}
        onUploaded={() => setHoldDocs(true)}
        onContinue={() => {
          setHoldDocs(false);
          void refresh();
        }}
      />
    );
  else {
    switch (panel.kind) {
      case 'checking':
        body = <CheckingView kind="person" />;
        break;
      case 'company-checking':
        body = <CheckingView kind="company" />;
        break;
      case 'identity':
        body = <IdentityPanel state={state} onSubmitted={started('person')} />;
        break;
      case 'identity-rejected':
        body = <Rejected subject="person" reason={panel.reason} attemptsLeft={state.attemptsLeft} onRetry={() => setRetry('person')} />;
        break;
      case 'company':
        body = <CompanyPanel state={state} onSubmitted={started('company')} />;
        break;
      case 'company-rejected':
        body = <Rejected subject="company" reason={panel.reason} onRetry={() => setRetry('company')} />;
        break;
      case 'documents':
        body = (
          <DocumentsPanel
            state={state}
            level={panel.level}
            reason={panel.reason}
            onUploaded={() => setHoldDocs(true)}
            onContinue={() => {
              setHoldDocs(false);
              void refresh();
            }}
          />
        );
        break;
      case 'liveness':
        body = <LivenessPanel onDone={() => void refresh()} />;
        break;
      case 'commitment':
        body = <CommitmentPanel onSigned={put} />;
        break;
      case 'review':
        body = <ReviewPanel state={state} level={panel.level} onSubmitted={put} />;
        break;
      case 'in-review':
        body = <InReview state={state} level={panel.level} />;
        break;
      default:
        body = <AllDone state={state} />;
    }
  }

  const steps = wizardSteps(state);
  const target = targetLevel(state);
  return (
    <Card>
      {state.level < 2 && (
        <div className="flex flex-col gap-5 border-b p-4 sm:p-6">
          <div className="flex items-baseline justify-between gap-3">
            <h2 className="text-[0.9375rem] font-bold">
              سطح {toPersianDigits(target)} · {target === 1 ? 'احراز پایه' : 'احراز کامل'}
            </h2>
            <span className="text-xs text-muted-foreground">{target === 1 ? 'حدود ۲ دقیقه' : 'حدود ۵ دقیقه'}</span>
          </div>
          <Stepper variant="compact" steps={steps.map((s) => ({ key: `${s.key}-${s.level}`, label: stepLabel[s.key], state: s.status }))} />
        </div>
      )}
      <CardContent>{body}</CardContent>
    </Card>
  );
}

/** What the registries confirmed (level ≥ 1). */
function VerifiedFacts({ state }: { state: KycState }) {
  const birth = state.person ? parseJalali(state.person.birthDate) : null;
  const facts: { label: string; value: ReactNode; ltr?: boolean }[] = [
    ...(state.person?.fullName ? [{ label: 'نام', value: state.person.fullName }] : []),
    ...(state.person ? [{ label: 'کد ملی', value: toPersianDigits(state.person.nationalCodeMasked), ltr: true }] : []),
    ...(birth ? [{ label: 'تاریخ تولد', value: formatJalaliDay(birth) }] : []),
    ...(state.address ? [{ label: 'نشانی', value: `${state.address.city}، ${state.address.line}` }] : []),
    ...(state.company?.name ? [{ label: 'شرکت', value: state.company.name }] : []),
    ...(state.company?.economicCode ? [{ label: 'کد اقتصادی', value: toPersianDigits(state.company.economicCode), ltr: true }] : []),
  ];
  if (facts.length === 0) return null;
  return (
    <Card className="p-4 sm:p-6">
      <h2 className="mb-4 text-[0.9375rem] font-bold">اطلاعات احرازشده</h2>
      <dl className="grid gap-x-6 gap-y-4 sm:grid-cols-2 lg:grid-cols-3">
        {facts.map((f) => (
          <div key={f.label} className="flex min-w-0 flex-col gap-1">
            <dt className="text-xs text-muted-foreground">{f.label}</dt>
            <dd dir={f.ltr ? 'ltr' : undefined} className={cn('truncate text-sm font-medium tabular-nums-fa', f.ltr && 'text-right')}>
              {f.value}
            </dd>
          </div>
        ))}
      </dl>
    </Card>
  );
}
