'use client';

import { QRCodeSVG } from 'qrcode.react';
import { useId, type Ref } from 'react';
import type { TotpEnrollment } from '@/api/core/model';
import { CopyButton, Mono } from '@/components/common/values';
import { Field, FieldDescription, FieldError, FieldLabel } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { toEnglishDigits } from '@/lib/format';
import { cn } from '@/lib/utils';

/** Keeps the digits of a typed or pasted code (Persian digits included), at most six. */
export function normalizeTotpCode(raw: string) {
  return toEnglishDigits(raw).replace(/\D/g, '').slice(0, 6);
}

export const isCompleteTotpCode = (code: string) => /^\d{6}$/.test(code);

/** QR code and the base32 secret for manual entry (login enrollment and the account page). */
export function TotpEnrollmentPanel({ enrollment, className }: { enrollment: TotpEnrollment; className?: string }) {
  return (
    <div className={cn('flex flex-col items-center gap-3 rounded-lg border bg-muted/30 p-4 text-center', className)}>
      <p className="text-sm">کد QR را با برنامه احراز هویت (Google Authenticator، Microsoft Authenticator یا مشابه) اسکن کنید.</p>
      <div className="rounded-lg bg-white p-3">
        <QRCodeSVG value={enrollment.otpauthUrl} size={176} level="M" title="کد QR فعال‌سازی تأیید دومرحله‌ای" />
      </div>
      <div className="flex flex-col items-center gap-1">
        <span className="text-xs text-muted-foreground">یا این کلید را دستی وارد کنید:</span>
        <div className="flex items-center gap-1">
          <Mono className="rounded bg-background px-2 py-1 text-sm tracking-wider">{enrollment.secret.replace(/(.{4})/g, '$1 ').trim()}</Mono>
          <CopyButton value={enrollment.secret} label="کپی کلید" />
        </div>
      </div>
    </div>
  );
}

/** Six-digit code input; `onChange` receives the normalized digits. */
export function TotpCodeField({
  label,
  value,
  onChange,
  error,
  inputRef,
  disabled,
}: {
  label: string;
  value: string;
  onChange: (code: string) => void;
  /** Shown instead of the hint (local length check or the server's `invalid_code`). */
  error?: string | null;
  inputRef?: Ref<HTMLInputElement>;
  disabled?: boolean;
}) {
  const id = useId();
  return (
    <Field data-invalid={!!error}>
      <FieldLabel htmlFor={id}>{label}</FieldLabel>
      <Input
        id={id}
        ref={inputRef}
        dir="ltr"
        inputMode="numeric"
        autoComplete="one-time-code"
        maxLength={6}
        className="h-12 text-center text-2xl tracking-[0.5em] tabular-nums"
        value={value}
        disabled={disabled}
        aria-invalid={!!error}
        onChange={(e) => onChange(normalizeTotpCode(e.target.value))}
      />
      {error ? <FieldError>{error}</FieldError> : <FieldDescription>کد هر ۳۰ ثانیه عوض می‌شود.</FieldDescription>}
    </Field>
  );
}

export const TOTP_LENGTH_ERROR = 'کد باید شش رقم باشد.';
