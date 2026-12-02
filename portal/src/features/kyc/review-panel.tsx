'use client';

import { Button, cn, FormError, WizardFooter } from '@tekma/ui';
import { CheckIcon, CircleDashed, Send, ShieldCheck } from 'lucide-react';
import { useState } from 'react';
import { isApiError } from '@/api/fetcher';
import { useSubmitKycReview } from '@/api/generated/kyc/kyc';
import type { KycState } from '@/api/generated/model';
import { documentLabel, kycErrorMessage, missingFromDetail, missingLabel } from './labels';
import { PanelHeader } from './panel-header';
import { requiredDocTypes } from './steps';

/** The manual path's last step: a checklist of what goes to the reviewer, then submit. */
export function ReviewPanel({ state, level, onSubmitted }: { state: KycState; level: number; onSubmitted: (s: KycState) => void }) {
  const [missing, setMissing] = useState<string[]>([]);
  const [error, setError] = useState<string | null>(null);
  const submit = useSubmitKycReview({ mutation: { meta: { inlineErrors: true } } });
  const items: { label: string; done: boolean }[] = [
    ...requiredDocTypes(state, level).map((t) => ({
      label: documentLabel[t].label,
      done: state.documents.some((d) => d.type === t && d.status !== 'rejected'),
    })),
    ...(level >= 2 && state.accountType === 'company' ? [{ label: 'اطلاعات شرکت', done: !!state.company && state.company.status === 'active' }] : []),
    ...(level >= 2 ? [{ label: 'تعهدنامه امضاشده', done: state.commitmentSigned }] : []),
  ];

  const send = () => {
    setError(null);
    setMissing([]);
    submit.mutate(undefined, {
      onSuccess: onSubmitted,
      onError: (e) => {
        if (isApiError(e) && e.code === 'kyc_incomplete') setMissing(missingFromDetail(e.problem?.detail));
        setError(kycErrorMessage(e));
      },
    });
  };

  return (
    <div className="flex flex-col gap-6">
      <PanelHeader icon={<ShieldCheck />} tone="green" title="ارسال برای بررسی" subtitle="کارشناس پرونده را معمولاً تا یک روز کاری بررسی می‌کند." />
      <ul className="flex flex-col gap-2">
        {items.map((i) => (
          <li
            key={i.label}
            className={cn(
              'flex items-center gap-3 rounded-xl border px-4 py-3 text-sm',
              i.done ? 'bg-card' : 'border-dashed bg-muted/30 text-muted-foreground',
            )}
          >
            <span className={cn('grid size-6 place-items-center rounded-full', i.done ? 'bg-tone-green-soft text-tone-green' : 'bg-muted')}>
              {i.done ? <CheckIcon className="size-3.5" strokeWidth={3} /> : <CircleDashed className="size-3.5" />}
            </span>
            {i.label}
          </li>
        ))}
      </ul>
      {error && (
        <FormError>
          {error}
          {missing.length > 0 && <span className="mt-1 block">کم است: {missing.map(missingLabel).join('، ')}</span>}
        </FormError>
      )}
      <WizardFooter>
        <span />
        <Button onClick={send} loading={submit.isPending} disabled={items.some((i) => !i.done)}>
          <Send />
          ارسال برای بررسی
        </Button>
      </WizardFooter>
    </div>
  );
}
