'use client';

import { Eye, EyeOff } from 'lucide-react';
import { useState } from 'react';
import { cn } from '../lib/cn';
import { Input, type InputProps } from './input';

export interface PasswordStrength {
  /** 0 (empty/very weak) … 4 (strong). */
  score: 0 | 1 | 2 | 3 | 4;
  label: string;
}

const COMMON = ['12345678', '123456789', '1234567890', 'password', 'password1', 'qwerty123', '11111111', '00000000', 'iloveyou', 'tekma123', 'admin123'];
const LABELS = ['', 'ضعیف', 'متوسط', 'خوب', 'قوی'] as const;

/**
 * A quick client-side estimate for the strength meter. The server's
 * `weak_password` stays the authority.
 */
export function passwordStrength(password: string): PasswordStrength {
  if (!password) return { score: 0, label: '' };
  let score = 0;
  if (password.length >= 8) score += 1;
  if (password.length >= 12) score += 1;
  const classes = [/[a-z]/, /[A-Z]/, /\d/, /[^A-Za-z0-9]/].filter((r) => r.test(password)).length;
  if (classes >= 2) score += 1;
  if (classes >= 3) score += 1;
  if (password.length < 8 || COMMON.includes(password.toLowerCase()) || /^(.)\1+$/.test(password) || /^\d+$/.test(password)) score = Math.min(score, 1);
  const s = Math.max(1, Math.min(4, score)) as 1 | 2 | 3 | 4;
  return { score: s, label: LABELS[s] };
}

const BAR = ['', 'bg-tone-rose', 'bg-tone-orange', 'bg-tone-sky', 'bg-tone-green'];
const TEXT = ['', 'text-tone-rose', 'text-tone-orange', 'text-tone-sky', 'text-tone-green'];

export type PasswordFieldProps = Omit<InputProps, 'type' | 'end'> & {
  /** Shows the 4-segment strength meter under the input (new passwords). */
  showStrength?: boolean;
};

/** Password input with show/hide toggle and an optional strength meter. Works with react-hook-form `register`. */
export function PasswordField({ showStrength = false, className, onChange, value, defaultValue, ...props }: PasswordFieldProps) {
  const [visible, setVisible] = useState(false);
  const [current, setCurrent] = useState(String(value ?? defaultValue ?? ''));
  const shown = value !== undefined ? String(value) : current;
  const strength = passwordStrength(shown);
  return (
    <div className="flex flex-col gap-2">
      <Input
        {...props}
        value={value}
        defaultValue={defaultValue}
        onChange={(e) => {
          setCurrent(e.target.value);
          onChange?.(e);
        }}
        type={visible ? 'text' : 'password'}
        dir="ltr"
        className={cn('text-start placeholder:text-end', className)}
        end={
          <button
            type="button"
            onClick={() => setVisible((v) => !v)}
            className="grid size-8 place-items-center rounded-lg text-muted-foreground transition-colors outline-none hover:bg-muted hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/40"
            aria-label={visible ? 'پنهان کردن رمز' : 'نمایش رمز'}
            aria-pressed={visible}
          >
            {visible ? <EyeOff /> : <Eye />}
          </button>
        }
      />
      {showStrength && (
        <div className="flex items-center gap-3" aria-live="polite">
          <div className="grid flex-1 grid-cols-4 gap-1.5" aria-hidden>
            {[1, 2, 3, 4].map((i) => (
              <span key={i} className={cn('h-1.5 rounded-full transition-colors duration-300', strength.score >= i ? BAR[strength.score] : 'bg-muted')} />
            ))}
          </div>
          <span className={cn('min-w-10 text-end text-xs font-medium', TEXT[strength.score])}>
            {strength.label && <span className="sr-only">قدرت رمز: </span>}
            {strength.label}
          </span>
        </div>
      )}
    </div>
  );
}
