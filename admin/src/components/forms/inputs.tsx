'use client';

import { useState } from 'react';
import { Input } from '@/components/ui/input';
import { InputGroup, InputGroupAddon, InputGroupInput, InputGroupText } from '@/components/ui/input-group';
import { formatRial, parseLocalizedNumber, rialToToman, toPersianDigits, tomanToRial } from '@/lib/format';
import { JalaliDatePicker } from './jalali-date-picker';
import { pickedDayEndExclusiveIso, isoToPickedDay } from '@/lib/tehran-time';

const groupFmt = new Intl.NumberFormat('fa-IR', { maximumFractionDigits: 1 });

function display(rial: number | null | undefined) {
  if (rial === null || rial === undefined) return '';
  return groupFmt.format(rialToToman(rial));
}

/**
 * Money input in toman (what admins think in); the value is integer rial
 * (what the API stores). Persian/Arabic digits and separators are accepted.
 */
export function TomanInput({
  id,
  value,
  onChange,
  onBlur,
  allowNegative,
  invalid,
  disabled,
  placeholder,
  name,
  showRial = true,
}: {
  id?: string;
  value: number | null | undefined;
  onChange: (rial: number | null) => void;
  onBlur?: () => void;
  allowNegative?: boolean;
  invalid?: boolean;
  disabled?: boolean;
  placeholder?: string;
  name?: string;
  showRial?: boolean;
}) {
  const [text, setText] = useState(display(value));
  const [last, setLast] = useState(value);
  if (value !== last) {
    setLast(value);
    const parsed = parseLocalizedNumber(text);
    if ((parsed === null ? null : tomanToRial(parsed)) !== value) setText(display(value));
  }

  return (
    <div className="flex flex-col gap-1">
      <InputGroup>
        <InputGroupInput
          id={id}
          name={name}
          inputMode="decimal"
          dir="ltr"
          className="text-end tabular-nums"
          aria-invalid={invalid}
          disabled={disabled}
          placeholder={placeholder}
          value={text}
          onChange={(e) => {
            const raw = e.target.value;
            setText(raw);
            const n = parseLocalizedNumber(raw);
            if (n === null || (!allowNegative && n < 0)) {
              onChange(null);
              return;
            }
            onChange(tomanToRial(n));
          }}
          onBlur={() => {
            if (value !== null && value !== undefined) setText(display(value));
            onBlur?.();
          }}
        />
        <InputGroupAddon align="inline-end">
          <InputGroupText>تومان</InputGroupText>
        </InputGroupAddon>
      </InputGroup>
      {showRial && value !== null && value !== undefined && (
        <span className="text-xs text-muted-foreground" aria-live="polite">
          معادل {formatRial(value)}
        </span>
      )}
    </div>
  );
}

/** Integer input accepting Persian digits; value is a number or null (empty). */
export function IntegerInput({
  id,
  value,
  onChange,
  onBlur,
  invalid,
  disabled,
  placeholder,
  min,
  name,
}: {
  id?: string;
  value: number | null | undefined;
  onChange: (n: number | null) => void;
  onBlur?: () => void;
  invalid?: boolean;
  disabled?: boolean;
  placeholder?: string;
  min?: number;
  name?: string;
}) {
  const [text, setText] = useState(value === null || value === undefined ? '' : toPersianDigits(value));
  const [last, setLast] = useState(value);
  if (value !== last) {
    setLast(value);
    if (parseLocalizedNumber(text) !== value) setText(value === null || value === undefined ? '' : toPersianDigits(value));
  }
  return (
    <Input
      id={id}
      name={name}
      inputMode="numeric"
      dir="ltr"
      className="text-end tabular-nums"
      aria-invalid={invalid}
      disabled={disabled}
      placeholder={placeholder}
      value={text}
      onBlur={onBlur}
      onChange={(e) => {
        setText(e.target.value);
        const n = parseLocalizedNumber(e.target.value);
        if (n === null || !Number.isInteger(n) || (min !== undefined && n < min)) {
          onChange(n === null ? null : Number.isInteger(n) ? n : null);
          return;
        }
        onChange(n);
      }}
    />
  );
}

export interface DayRange {
  /** Day-start instants (Tehran) of the first and last included days. */
  from?: string | null;
  to?: string | null;
}

/** API `from` (inclusive) / `to` (exclusive) for a picked day range. */
export function dayRangeToParams(range: DayRange): { from?: string; to?: string } {
  return {
    ...(range.from ? { from: range.from } : {}),
    ...(range.to ? { to: pickedDayEndExclusiveIso(isoToPickedDay(range.to)) } : {}),
  };
}

export function DateRangeFilter({ value, onChange }: { value: DayRange; onChange: (r: DayRange) => void }) {
  return (
    <div className="flex flex-wrap items-center gap-2">
      <JalaliDatePicker aria-label="از تاریخ" placeholder="از تاریخ" value={value.from} onChange={(from) => onChange({ ...value, from })} className="w-44" />
      <JalaliDatePicker aria-label="تا تاریخ" placeholder="تا تاریخ" value={value.to} onChange={(to) => onChange({ ...value, to })} className="w-44" />
    </div>
  );
}
