'use client';

import type { ReactNode } from 'react';
import { Field, FieldDescription, FieldError, FieldLabel } from '@/components/ui/field';

/** Label + control + error/description, wired for screen readers via `htmlFor`. */
export function FormField({
  label,
  htmlFor,
  error,
  description,
  required,
  children,
  className,
  orientation,
}: {
  label: ReactNode;
  htmlFor?: string;
  error?: { message?: string } | string;
  description?: ReactNode;
  required?: boolean;
  children: ReactNode;
  className?: string;
  orientation?: 'vertical' | 'horizontal';
}) {
  const message = typeof error === 'string' ? error : error?.message;
  return (
    <Field data-invalid={!!message} className={className} orientation={orientation}>
      <FieldLabel htmlFor={htmlFor}>
        {label}
        {required && (
          <span className="text-destructive" aria-hidden>
            *
          </span>
        )}
      </FieldLabel>
      {children}
      {message ? <FieldError>{message}</FieldError> : description ? <FieldDescription>{description}</FieldDescription> : null}
    </Field>
  );
}
