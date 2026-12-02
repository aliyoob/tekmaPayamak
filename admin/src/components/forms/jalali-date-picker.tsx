'use client';

import { CalendarIcon, XIcon } from 'lucide-react';
import { useState } from 'react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { JalaliCalendar } from '@/components/ui/jalali-calendar';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { formatDate, toEnglishDigits, toPersianDigits } from '@/lib/format';
import { isoToPickedDay, parseTimeOfDay, pickedDayToIso, tehranTimeOf } from '@/lib/tehran-time';
import { cn } from '@/lib/utils';

/**
 * Jalali day picker. `value` is an RFC 3339 instant; the chosen day maps to
 * 00:00 Tehran (or `endOfDay` → the start of the next Tehran day, for
 * exclusive `to` bounds).
 */
export function JalaliDatePicker({
  id,
  value,
  onChange,
  placeholder = 'انتخاب تاریخ',
  clearable = true,
  disabled,
  fromToday,
  invalid,
  className,
  'aria-label': ariaLabel,
}: {
  id?: string;
  value: string | null | undefined;
  onChange: (iso: string | null) => void;
  placeholder?: string;
  clearable?: boolean;
  disabled?: boolean;
  /** Disable days before today (Tehran). */
  fromToday?: boolean;
  invalid?: boolean;
  className?: string;
  'aria-label'?: string;
}) {
  const [open, setOpen] = useState(false);
  const selected = value ? isoToPickedDay(value) : undefined;
  const today = new Date();
  today.setHours(0, 0, 0, 0);

  return (
    <div className={cn('flex items-center gap-1', className)}>
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger asChild>
          <Button
            id={id}
            type="button"
            variant="outline"
            disabled={disabled}
            aria-invalid={invalid}
            aria-label={ariaLabel}
            className={cn('h-9 flex-1 justify-start gap-2 font-normal', !value && 'text-muted-foreground')}
          >
            <CalendarIcon className="size-4 opacity-70" />
            {value ? formatDate(value) : placeholder}
          </Button>
        </PopoverTrigger>
        <PopoverContent className="w-auto p-0" align="start">
          <JalaliCalendar
            mode="single"
            selected={selected}
            defaultMonth={selected}
            captionLayout="dropdown"
            disabled={fromToday ? { before: today } : undefined}
            onSelect={(day) => {
              if (!day) return;
              const time = value ? parseTimeOfDay(tehranTimeOf(value)) : null;
              onChange(pickedDayToIso(day, time?.hour ?? 0, time?.minute ?? 0));
              setOpen(false);
            }}
          />
        </PopoverContent>
      </Popover>
      {clearable && value && !disabled && (
        <Button type="button" variant="ghost" size="icon-sm" aria-label="پاک کردن تاریخ" onClick={() => onChange(null)}>
          <XIcon />
        </Button>
      )}
    </div>
  );
}

/**
 * Jalali date + Tehran wall-clock time (for effectiveFrom and expiries).
 * `value` is an RFC 3339 instant or null.
 */
export function JalaliDateTimePicker({
  id,
  value,
  onChange,
  disabled,
  fromToday,
  invalid,
  placeholder,
}: {
  id?: string;
  value: string | null | undefined;
  onChange: (iso: string | null) => void;
  disabled?: boolean;
  fromToday?: boolean;
  invalid?: boolean;
  placeholder?: string;
}) {
  const time = value ? tehranTimeOf(value) : '00:00';
  const [timeText, setTimeText] = useState(toPersianDigits(time));
  const [lastValue, setLastValue] = useState(value);
  if (value !== lastValue) {
    setLastValue(value);
    setTimeText(toPersianDigits(value ? tehranTimeOf(value) : '00:00'));
  }

  return (
    <div className="flex flex-wrap items-center gap-2">
      <JalaliDatePicker
        id={id}
        value={value}
        onChange={onChange}
        disabled={disabled}
        fromToday={fromToday}
        invalid={invalid}
        placeholder={placeholder}
        className="min-w-44 flex-1"
      />
      <Input
        aria-label="ساعت (تهران)"
        dir="ltr"
        inputMode="numeric"
        className="h-9 w-24 text-center tabular-nums"
        placeholder="۰۰:۰۰"
        value={timeText}
        disabled={disabled || !value}
        onChange={(e) => setTimeText(e.target.value)}
        onBlur={() => {
          const t = parseTimeOfDay(toEnglishDigits(timeText));
          if (!value) return;
          if (!t) {
            setTimeText(toPersianDigits(tehranTimeOf(value)));
            return;
          }
          onChange(pickedDayToIso(isoToPickedDay(value), t.hour, t.minute));
        }}
      />
      <span className="text-xs text-muted-foreground">به وقت تهران</span>
    </div>
  );
}
