'use client';

import { Button, Checkbox, cn, Field, formatCountdown, FormError, OtpInput, Skeleton, SkeletonText, toast, useCountdown, WizardFooter } from '@tekma/ui';
import { ChevronRight, FileSignature, MessageSquareText, PenLine } from 'lucide-react';
import { useState } from 'react';
import { isApiError } from '@/api/fetcher';
import { useAcceptCommitment, useGetCommitment } from '@/api/generated/kyc/kyc';
import type { KycState, OtpChallenge } from '@/api/generated/model';
import { kycErrorMessage } from './labels';
import { PanelHeader } from './panel-header';

const isChallenge = (x: KycState | OtpChallenge): x is OtpChallenge => 'challengeId' in x;

/** Level 2: read the commitment letter, then sign it with the code sent to the owner's mobile. */
export function CommitmentPanel({ onSigned }: { onSigned: (s: KycState) => void }) {
  const letter = useGetCommitment();
  const [read, setRead] = useState(false);
  const [agree, setAgree] = useState(false);
  const [challenge, setChallenge] = useState<OtpChallenge | null>(null);
  const [code, setCode] = useState('');
  const [error, setError] = useState<string | null>(null);
  const resend = useCountdown(0);
  const accept = useAcceptCommitment({ mutation: { meta: { inlineErrors: true } } });

  const requestCode = () => {
    setError(null);
    accept.mutate(
      { data: undefined },
      {
        onSuccess: (r) => {
          if (isChallenge(r)) {
            setChallenge(r);
            setCode('');
            resend.restart(r.resendInSeconds);
          } else onSigned(r);
        },
        onError: (e) => setError(kycErrorMessage(e)),
      },
    );
  };

  const sign = (value: string) => {
    if (!challenge || value.length !== challenge.codeLength || accept.isPending) return;
    setError(null);
    accept.mutate(
      { data: { challengeId: challenge.challengeId, code: value } },
      {
        onSuccess: (r) => {
          if (isChallenge(r)) return;
          toast.success('تعهدنامه امضا شد.');
          onSigned(r);
        },
        onError: (e) => {
          setError(kycErrorMessage(e));
          setCode('');
          if (isApiError(e) && e.code === 'challenge_expired') setChallenge(null);
        },
      },
    );
  };

  if (challenge) {
    return (
      <div className="flex flex-col gap-6">
        <PanelHeader icon={<MessageSquareText />} title="امضا با کد پیامکی" subtitle="کد به موبایل صاحب حساب فرستاده شد." />
        <Field label="کد تأیید" error={error ?? undefined} className="items-center">
          <OtpInput length={challenge.codeLength} value={code} onChange={setCode} onComplete={sign} invalid={!!error} autoFocus disabled={accept.isPending} />
        </Field>
        <p className="text-center text-[0.8125rem] text-muted-foreground">
          {resend.done ? (
            <button type="button" onClick={requestCode} className="font-medium text-primary outline-none hover:underline focus-visible:underline">
              ارسال دوباره کد
            </button>
          ) : (
            <>ارسال دوباره تا {formatCountdown(resend.left)}</>
          )}
        </p>
        <WizardFooter>
          <Button variant="secondary" onClick={() => setChallenge(null)} disabled={accept.isPending}>
            <ChevronRight className="ltr:rotate-180" />
            متن تعهدنامه
          </Button>
          <Button onClick={() => sign(code)} loading={accept.isPending} disabled={code.length !== challenge.codeLength}>
            <PenLine />
            تأیید و امضا
          </Button>
        </WizardFooter>
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-5">
      <PanelHeader icon={<FileSignature />} tone="orange" title="تعهدنامه" subtitle="متن را بخوانید و با کد پیامکی امضا کنید." />
      <div className="relative">
        <div
          tabIndex={0}
          aria-label="متن تعهدنامه"
          onScroll={(e) => {
            const el = e.currentTarget;
            if (el.scrollTop + el.clientHeight >= el.scrollHeight - 24) setRead(true);
          }}
          className="thin-scrollbar max-h-80 overflow-y-auto rounded-2xl border bg-muted/20 p-5 text-sm leading-8 whitespace-pre-line outline-none focus-visible:ring-3 focus-visible:ring-ring/25"
        >
          {letter.data ? letter.data.text : <SkeletonText lines={8} />}
        </div>
        <span
          aria-hidden
          className={cn(
            'pointer-events-none absolute inset-x-px bottom-px h-16 rounded-b-2xl bg-linear-to-t from-card to-transparent transition-opacity',
            read && 'opacity-0',
          )}
        />
      </div>
      {letter.isPending ? (
        <Skeleton className="h-6 w-60" />
      ) : (
        <label className="flex cursor-pointer items-center gap-3 text-sm">
          <Checkbox checked={agree} onCheckedChange={(v) => setAgree(v === true)} />
          متن تعهدنامه را خواندم و می‌پذیرم.
        </label>
      )}
      <FormError>{error}</FormError>
      <WizardFooter>
        <span />
        <Button onClick={requestCode} disabled={!agree || !letter.data} loading={accept.isPending}>
          <MessageSquareText />
          امضا با کد پیامکی
        </Button>
      </WizardFooter>
    </div>
  );
}
