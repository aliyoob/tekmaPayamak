'use client';

import { Label as LabelPrimitive } from 'radix-ui';
import { createContext, useContext, useId, type ComponentProps, type ReactNode } from 'react';
import { cn } from '../lib/cn';

interface FieldContextValue {
  id: string;
  invalid: boolean;
  describedBy: string | undefined;
  required: boolean;
}

const FieldContext = createContext<FieldContextValue | null>(null);

/**
 * Inside a <Field>, controls (Input, Textarea, SelectTrigger, PasswordField,
 * OtpInput …) take their id, aria-invalid and aria-describedby from here.
 */
export function useFieldControl(props: { id?: string; 'aria-invalid'?: ComponentProps<'input'>['aria-invalid']; 'aria-describedby'?: string }) {
  const field = useContext(FieldContext);
  return {
    id: props.id ?? field?.id,
    'aria-invalid': props['aria-invalid'] ?? (field?.invalid || undefined),
    'aria-describedby': [props['aria-describedby'], field?.describedBy].filter(Boolean).join(' ') || undefined,
    'aria-required': field?.required || undefined,
  };
}

export function Label({ className, ...props }: ComponentProps<typeof LabelPrimitive.Root>) {
  return (
    <LabelPrimitive.Root
      data-slot="label"
      className={cn('flex items-center gap-1.5 text-sm leading-none font-medium select-none peer-disabled:opacity-60', className)}
      {...props}
    />
  );
}

export interface FieldProps {
  /** Visible label (short). */
  label?: ReactNode;
  /** One short helper line under the control; only where it prevents a mistake. */
  description?: ReactNode;
  /** Error message (react-hook-form `errors.x?.message`); marks the control invalid. */
  error?: ReactNode;
  required?: boolean;
  /** Content at the end of the label row (e.g. «فراموشی رمز» link). */
  labelEnd?: ReactNode;
  /** Defaults to a generated id passed to the control. */
  id?: string;
  className?: string;
  children: ReactNode;
}

/**
 * Label + control + description/error, wired for accessibility:
 * `<Field label="موبایل" error={errors.mobile?.message}><Input {...register('mobile')} /></Field>`
 */
export function Field({ label, description, error, required = false, labelEnd, id, className, children }: FieldProps) {
  const auto = useId();
  const controlId = id ?? `field-${auto}`;
  const descId = description ? `${controlId}-desc` : undefined;
  const errId = error ? `${controlId}-error` : undefined;
  return (
    <FieldContext.Provider value={{ id: controlId, invalid: !!error, describedBy: [errId, descId].filter(Boolean).join(' ') || undefined, required }}>
      <div data-slot="field" data-invalid={!!error || undefined} className={cn('group/field flex flex-col gap-2', className)}>
        {(label || labelEnd) && (
          <div className="flex min-h-4 items-center justify-between gap-2">
            {label && (
              <Label htmlFor={controlId}>
                {label}
                {required && (
                  <span aria-hidden className="text-destructive">
                    *
                  </span>
                )}
              </Label>
            )}
            {labelEnd}
          </div>
        )}
        {children}
        {error ? (
          <p id={errId} role="alert" className="animate-fade-up text-[0.8125rem] text-destructive">
            {error}
          </p>
        ) : description ? (
          <p id={descId} className="text-[0.8125rem] text-muted-foreground">
            {description}
          </p>
        ) : null}
      </div>
    </FieldContext.Provider>
  );
}

/** A form-level error (problem without a field), shown above the submit button. */
export function FormError({ children, className }: { children?: ReactNode; className?: string }) {
  if (!children) return null;
  return (
    <div
      role="alert"
      className={cn('animate-fade-up rounded-xl border border-destructive/20 bg-tone-rose-soft px-3.5 py-2.5 text-[0.8125rem] text-tone-rose', className)}
    >
      {children}
    </div>
  );
}
