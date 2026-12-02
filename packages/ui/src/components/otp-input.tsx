'use client';

import { useEffect, useRef, useState, type ComponentProps } from 'react';
import { cn } from '../lib/cn';
import { toEnglishDigits, toPersianDigits } from '../lib/format';
import { useFieldControl } from './field';

export interface OtpInputProps extends Omit<ComponentProps<'input'>, 'value' | 'onChange' | 'maxLength' | 'size'> {
  /** Digits of the code (SMS codes: 5, authenticator: 6). */
  length?: number;
  value: string;
  /** Latin digits only, at most `length` of them. */
  onChange: (value: string) => void;
  /** Called once when the last digit is entered or a full code is pasted. */
  onComplete?: (value: string) => void;
  invalid?: boolean;
}

/**
 * One-time code boxes. A single real input (so SMS autofill, paste, screen
 * readers and password managers work) under `length` visual boxes; typing
 * advances, Backspace goes back, Persian digits are accepted.
 */
export function OtpInput({ length = 5, value, onChange, onComplete, invalid = false, className, disabled, autoFocus, ...props }: OtpInputProps) {
  const ref = useRef<HTMLInputElement>(null);
  const [focused, setFocused] = useState(false);
  const [caret, setCaret] = useState(value.length);
  const a11y = useFieldControl(props);
  const completedRef = useRef<string | null>(null);

  useEffect(() => {
    if (value.length === length && completedRef.current !== value) {
      completedRef.current = value;
      onComplete?.(value);
    }
    if (value.length < length) completedRef.current = null;
  }, [value, length, onComplete]);

  const sync = () => {
    const el = ref.current;
    if (el) setCaret(Math.min(el.selectionStart ?? el.value.length, length - 1));
  };

  const active = focused ? Math.min(caret, length - 1) : -1;

  return (
    <div className={cn('relative mx-auto w-fit', className)} dir="ltr">
      <input
        ref={ref}
        type="text"
        inputMode="numeric"
        autoComplete="one-time-code"
        pattern={`[0-9]{${length}}`}
        spellCheck={false}
        disabled={disabled}
        autoFocus={autoFocus}
        aria-label={props['aria-label'] ?? `کد ${toPersianDigits(length)} رقمی`}
        {...props}
        {...a11y}
        aria-invalid={invalid || a11y['aria-invalid'] || undefined}
        value={value}
        onChange={(e) => {
          const digits = toEnglishDigits(e.target.value).replace(/\D/g, '').slice(0, length);
          onChange(digits);
          requestAnimationFrame(sync);
        }}
        onKeyUp={sync}
        onClick={sync}
        onSelect={sync}
        onFocus={(e) => {
          setFocused(true);
          // Continue where the code stops.
          const end = e.currentTarget.value.length;
          e.currentTarget.setSelectionRange(end, end);
          setCaret(Math.min(end, length - 1));
        }}
        onBlur={() => setFocused(false)}
        className="absolute inset-0 z-10 size-full cursor-text bg-transparent text-transparent caret-transparent outline-none selection:bg-transparent disabled:cursor-not-allowed"
      />
      <div aria-hidden className={cn('flex gap-2 sm:gap-2.5', invalid && 'animate-shake')}>
        {Array.from({ length }, (_, i) => {
          const ch = value[i];
          const isActive = i === active && (value.length < length || i === length - 1);
          return (
            <span
              key={i}
              className={cn(
                'relative grid size-12 place-items-center rounded-xl border bg-card text-xl font-bold shadow-card transition-[border-color,box-shadow] sm:size-13',
                ch ? 'border-[color-mix(in_oklch,var(--input),var(--foreground)_18%)]' : 'border-input',
                isActive && 'border-ring ring-3 ring-ring/25',
                invalid && 'border-destructive text-destructive ring-destructive/15',
                disabled && 'opacity-60',
              )}
            >
              {ch ? toPersianDigits(ch) : isActive ? <span className="h-6 w-0.5 animate-pulse rounded-full bg-primary" /> : null}
            </span>
          );
        })}
      </div>
    </div>
  );
}
