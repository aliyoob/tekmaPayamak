'use client';

import { Button, formatCountdown, maskMobile, OtpInput, toast, useCountdown } from '@tekma/ui';
import { useState, type ReactNode } from 'react';
import { useStartOtp } from '@/api/generated/auth/auth';
import type { OtpChallenge, OtpPurpose } from '@/api/generated/model';
import { errorMessage } from '@/lib/errors';
import { DevCodePeek } from './dev-code-peek';
import { MockCodeHint } from './mock-code-hint';

export interface OtpCodeStepProps {
  /** Canonical mobile the code was sent to. */
  mobile: string;
  purpose: OtpPurpose;
  challenge: OtpChallenge;
  /** A new challenge after «ارسال دوباره» (its id replaces the old one). */
  onChallenge: (c: OtpChallenge) => void;
  /** Called with the full code (auto-submitted when the last digit arrives). */
  onSubmit: (code: string) => void;
  pending?: boolean;
  /** Persian error under the boxes; the boxes shake and clear. */
  error?: string | null;
  onEditMobile: () => void;
  /** Extra controls (e.g. the remember-me checkbox) above the button. */
  children?: ReactNode;
  submitLabel?: string;
}

/** «Code sent to 0912•••4567»: OTP boxes, resend countdown, dev/mock helpers. */
export function OtpCodeStep({
  mobile,
  purpose,
  challenge,
  onChallenge,
  onSubmit,
  pending,
  error,
  onEditMobile,
  children,
  submitLabel = 'تأیید',
}: OtpCodeStepProps) {
  const [code, setCode] = useState('');
  const [sentAt, setSentAt] = useState(() => Date.now());
  const { left, restart } = useCountdown(challenge.resendInSeconds);
  const resend = useStartOtp({
    mutation: {
      meta: { inlineErrors: true },
      onSuccess: (c) => {
        onChallenge(c);
        setSentAt(Date.now());
        setCode('');
        restart(c.resendInSeconds);
        toast.success('کد تازه ارسال شد.');
      },
      onError: (e) => toast.error(errorMessage(e)),
    },
  });
  const length = challenge.codeLength || 5;
  const [shownError, setShownError] = useState<string | null>(null);
  if ((error ?? null) !== shownError) {
    setShownError(error ?? null);
    if (error) setCode('');
  }

  return (
    <form
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault();
        if (code.length === length) onSubmit(code);
      }}
    >
      <p className="text-center text-sm leading-7 text-muted-foreground">
        کد {length === 5 ? '۵' : length} رقمی به{' '}
        <span dir="ltr" className="font-medium text-foreground tabular-nums-fa">
          {maskMobile(mobile)}
        </span>{' '}
        ارسال شد.{' '}
        <button type="button" onClick={onEditMobile} className="font-medium text-primary outline-none hover:underline focus-visible:underline">
          ویرایش
        </button>
      </p>
      <div className="flex flex-col items-center gap-3">
        <OtpInput
          length={length}
          value={code}
          onChange={setCode}
          onComplete={(c) => !pending && onSubmit(c)}
          invalid={!!error}
          disabled={pending}
          autoFocus
          aria-label="کد تأیید"
        />
        {error && (
          <p role="alert" className="text-[0.8125rem] text-destructive">
            {error}
          </p>
        )}
      </div>
      <DevCodePeek mobile={mobile} sentAt={sentAt} onUse={setCode} />
      <MockCodeHint digits={length} />
      {children}
      <Button type="submit" size="lg" loading={pending} disabled={code.length !== length}>
        {submitLabel}
      </Button>
      <div className="text-center text-[0.8125rem]">
        {left > 0 ? (
          <span className="text-muted-foreground">
            ارسال دوباره تا <span className="tabular-nums-fa">{formatCountdown(left)}</span>
          </span>
        ) : (
          <button
            type="button"
            disabled={resend.isPending}
            onClick={() => resend.mutate({ data: { mobile, purpose } })}
            className="font-medium text-primary outline-none hover:underline focus-visible:underline disabled:opacity-60"
          >
            {resend.isPending ? 'در حال ارسال…' : 'ارسال دوباره کد'}
          </button>
        )}
      </div>
    </form>
  );
}
