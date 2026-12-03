'use client';

import { CheckIcon, XIcon } from 'lucide-react';
import { useCallback, useMemo, useState, type ReactNode } from 'react';
import { cn } from '../lib/cn';
import { toPersianDigits } from '../lib/format';

export type StepState = 'done' | 'current' | 'todo' | 'failed' | 'waiting';

export interface StepItem {
  key: string;
  label: ReactNode;
  /** Overrides the state derived from `current` (e.g. KYC step statuses from the API). */
  state?: StepState;
}

export interface StepperProps {
  steps: readonly StepItem[];
  /** Index of the current step; earlier steps are done. Ignored for steps with an explicit `state`. */
  current?: number;
  /** `compact` hides labels on small screens and shows «مرحله ۲ از ۳» instead. */
  variant?: 'default' | 'compact';
  className?: string;
}

function stateOf(step: StepItem, i: number, current: number): StepState {
  if (step.state) return step.state;
  if (i < current) return 'done';
  if (i === current) return 'current';
  return 'todo';
}

/**
 * Horizontal step indicator for wizards (signup, KYC, send, top-up):
 * numbered circles joined by a line, done = check, current = indigo ring.
 */
export function Stepper({ steps, current = 0, variant = 'default', className }: StepperProps) {
  const currentIndex = Math.max(
    0,
    steps.findIndex((s, i) => stateOf(s, i, current) === 'current'),
  );
  return (
    <nav aria-label="مراحل" className={cn('w-full', className)}>
      {variant === 'compact' && (
        <p className="mb-3 text-center text-xs text-muted-foreground sm:hidden">
          مرحله {toPersianDigits(currentIndex + 1)} از {toPersianDigits(steps.length)}
          <span className="mx-1.5">·</span>
          <span className="font-medium text-foreground">{steps[currentIndex]?.label}</span>
        </p>
      )}
      <ol className="flex w-full items-start">
        {steps.map((step, i) => {
          const state = stateOf(step, i, current);
          const last = i === steps.length - 1;
          return (
            <li
              key={step.key}
              aria-current={state === 'current' ? 'step' : undefined}
              className={cn('relative flex flex-1 flex-col items-center gap-2', last && 'flex-none sm:flex-1')}
            >
              {!last && (
                <span
                  aria-hidden
                  className={cn(
                    'absolute top-4 start-[calc(50%+1.25rem)] h-0.5 w-[calc(100%-2.5rem)] rounded-full transition-colors',
                    state === 'done' ? 'bg-primary' : 'bg-border',
                  )}
                />
              )}
              <span
                className={cn(
                  'relative z-10 grid size-8 place-items-center rounded-full text-[0.8125rem] font-bold transition-[background-color,box-shadow,color]',
                  state === 'done' && 'bg-primary text-primary-foreground',
                  state === 'current' && 'bg-card text-primary ring-2 ring-primary ring-offset-2 ring-offset-card',
                  state === 'todo' && 'bg-muted text-muted-foreground',
                  state === 'waiting' && 'bg-tone-amber-soft text-tone-amber',
                  state === 'failed' && 'bg-tone-rose-soft text-tone-rose',
                )}
              >
                {state === 'done' ? (
                  <CheckIcon className="size-4" strokeWidth={3} />
                ) : state === 'failed' ? (
                  <XIcon className="size-4" strokeWidth={3} />
                ) : (
                  toPersianDigits(i + 1)
                )}
              </span>
              <span
                className={cn(
                  'max-w-28 text-center text-xs leading-5',
                  variant === 'compact' && 'max-sm:sr-only',
                  state === 'current' ? 'font-bold text-foreground' : 'text-muted-foreground',
                )}
              >
                {step.label}
              </span>
            </li>
          );
        })}
      </ol>
    </nav>
  );
}

/**
 * Wizard step state: `const w = useWizard(3)`, render `w.step`, call
 * `w.next()` / `w.back()`; `w.goTo(i)` only moves backwards or to visited steps.
 */
export function useWizard(count: number, initial = 0) {
  const [step, setStep] = useState(initial);
  const [furthest, setFurthest] = useState(initial);
  const next = useCallback(() => {
    const n = Math.min(step + 1, count - 1);
    setStep(n);
    setFurthest((f) => Math.max(f, n));
  }, [step, count]);
  const back = useCallback(() => setStep((s) => Math.max(s - 1, 0)), []);
  const goTo = useCallback((i: number) => setStep((s) => (i <= furthest && i >= 0 ? i : s)), [furthest]);
  const reset = useCallback(() => {
    setStep(initial);
    setFurthest(initial);
  }, [initial]);
  return useMemo(() => ({ step, count, isFirst: step === 0, isLast: step === count - 1, next, back, goTo, reset }), [step, count, next, back, goTo, reset]);
}

/**
 * Footer of a wizard step: back on the start side, the primary action on the
 * end. On mobile it sticks to the bottom of the screen (`sticky`).
 */
export function WizardFooter({ children, className, sticky = true }: { children: ReactNode; className?: string; sticky?: boolean }) {
  return (
    <div
      className={cn(
        'flex items-center justify-between gap-3 pt-2',
        sticky &&
          'max-sm:sticky max-sm:bottom-0 max-sm:z-10 max-sm:-mx-4 max-sm:border-t max-sm:bg-card/95 max-sm:px-4 max-sm:py-3 max-sm:pb-[max(0.75rem,env(safe-area-inset-bottom))] max-sm:backdrop-blur',
        className,
      )}
    >
      {children}
    </div>
  );
}
