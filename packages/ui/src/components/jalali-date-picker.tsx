'use client';

import { CalendarDays, ChevronLeft, ChevronRight, XIcon } from 'lucide-react';
import { useEffect, useId, useRef, useState, type KeyboardEvent, type ReactNode } from 'react';
import { cn } from '../lib/cn';
import { formatJalaliDay, toPersianDigits } from '../lib/format';
import {
  addJalaliDays,
  compareJalali,
  JALALI_MONTHS,
  jalaliMonthLength,
  jalaliToDate,
  jalaliWeekday,
  sameJalaliDay,
  tehranWallClock,
  toJalali,
  type JalaliDay,
  type JalaliRange,
} from '../lib/jalali';
import { Button } from './button';
import { useFieldControl } from './field';
import { inputClasses } from './input';
import { Popover, PopoverContent, PopoverTrigger } from './popover';

const WEEKDAY_SHORT = ['ش', 'ی', 'د', 'س', 'چ', 'پ', 'ج'];
const WEEKDAY_FULL = ['شنبه', 'یکشنبه', 'دوشنبه', 'سه‌شنبه', 'چهارشنبه', 'پنجشنبه', 'جمعه'];

const todayJalali = () => toJalali(new Date());

interface CalendarBase {
  /** Earliest selectable day (inclusive). */
  min?: JalaliDay;
  /** Latest selectable day (inclusive). */
  max?: JalaliDay;
  /** Extra rule for unselectable days. */
  isDisabled?: (day: JalaliDay) => boolean;
  /** Month shown first when there is no value (default: the current month). */
  defaultMonth?: { jy: number; jm: number };
  /** Year dropdown range (default: min/max years, else 1300 … next year). */
  fromYear?: number;
  toYear?: number;
  /** Focus the selected (or today's) day on mount — used inside popovers. */
  autoFocus?: boolean;
  className?: string;
}

export type JalaliCalendarProps =
  | (CalendarBase & { mode?: 'single'; value: JalaliDay | null | undefined; onChange: (day: JalaliDay) => void })
  | (CalendarBase & { mode: 'range'; value: JalaliRange | null | undefined; onChange: (range: JalaliRange) => void });

/**
 * A Jalali month grid (Saturday first, Persian digits, RTL): month and year
 * dropdowns, today ring, single day or range selection. Keyboard: arrows move
 * a day/week (← is the next day in RTL), PageUp/PageDown a month, Home/End
 * the week, Enter/Space select.
 */
export function JalaliCalendar(props: JalaliCalendarProps) {
  const { min, max, isDisabled, defaultMonth, autoFocus, className } = props;
  const [today] = useState(todayJalali);
  const anchor: JalaliDay | null = props.mode === 'range' ? (props.value?.from ?? null) : (props.value ?? null);
  const [view, setView] = useState(() => (anchor ? { jy: anchor.jy, jm: anchor.jm } : (defaultMonth ?? { jy: today.jy, jm: today.jm })));
  const [focused, setFocused] = useState<JalaliDay>(() => anchor ?? (defaultMonth ? { ...defaultMonth, jd: 1 } : today));
  const [hover, setHover] = useState<JalaliDay | null>(null);
  const grid = useRef<HTMLDivElement>(null);
  const keyboard = useRef(autoFocus ?? false);
  const labelId = useId();

  const fromYear = props.fromYear ?? min?.jy ?? 1300;
  const toYear = props.toYear ?? max?.jy ?? today.jy + 1;

  useEffect(() => {
    if (!keyboard.current) return;
    keyboard.current = false;
    grid.current?.querySelector<HTMLButtonElement>(`[data-day="${focused.jy}-${focused.jm}-${focused.jd}"]`)?.focus();
  }, [focused, view]);

  const disabled = (d: JalaliDay) => (min && compareJalali(d, min) < 0) || (max && compareJalali(d, max) > 0) || !!isDisabled?.(d);

  const moveFocus = (d: JalaliDay) => {
    keyboard.current = true;
    setFocused(d);
    if (d.jy !== view.jy || d.jm !== view.jm) setView({ jy: d.jy, jm: d.jm });
  };

  const shiftMonth = (delta: number) => {
    let { jy, jm } = view;
    jm += delta;
    while (jm < 1) {
      jm += 12;
      jy -= 1;
    }
    while (jm > 12) {
      jm -= 12;
      jy += 1;
    }
    jy = Math.min(Math.max(jy, fromYear), toYear);
    setView({ jy, jm });
    setFocused((f) => ({ jy, jm, jd: Math.min(f.jd, jalaliMonthLength(jy, jm)) }));
  };

  const select = (d: JalaliDay) => {
    if (disabled(d)) return;
    if (props.mode === 'range') {
      const cur = props.value;
      if (!cur || cur.to) props.onChange({ from: d, to: null });
      else if (compareJalali(d, cur.from) < 0) props.onChange({ from: d, to: cur.from });
      else props.onChange({ from: cur.from, to: d });
    } else {
      props.onChange(d);
    }
    setFocused(d);
  };

  const onKeyDown = (e: KeyboardEvent<HTMLButtonElement>, d: JalaliDay) => {
    const rtl = getComputedStyle(e.currentTarget).direction !== 'ltr';
    const map: Record<string, () => JalaliDay> = {
      ArrowLeft: () => addJalaliDays(d, rtl ? 1 : -1),
      ArrowRight: () => addJalaliDays(d, rtl ? -1 : 1),
      ArrowUp: () => addJalaliDays(d, -7),
      ArrowDown: () => addJalaliDays(d, 7),
      Home: () => addJalaliDays(d, -jalaliWeekday(d)),
      End: () => addJalaliDays(d, 6 - jalaliWeekday(d)),
      PageUp: () => ({ ...d, ...prevMonth(d), jd: Math.min(d.jd, jalaliMonthLength(prevMonth(d).jy, prevMonth(d).jm)) }),
      PageDown: () => ({ ...d, ...nextMonth(d), jd: Math.min(d.jd, jalaliMonthLength(nextMonth(d).jy, nextMonth(d).jm)) }),
    };
    const next = map[e.key];
    if (!next) return;
    e.preventDefault();
    moveFocus(next());
  };

  const first: JalaliDay = { jy: view.jy, jm: view.jm, jd: 1 };
  const offset = jalaliWeekday(first);
  const length = jalaliMonthLength(view.jy, view.jm);
  const cells: (JalaliDay | null)[] = [
    ...Array.from({ length: offset }, () => null),
    ...Array.from({ length }, (_, i) => ({ jy: view.jy, jm: view.jm, jd: i + 1 })),
  ];
  while (cells.length % 7) cells.push(null);
  const weeks = Array.from({ length: cells.length / 7 }, (_, w) => cells.slice(w * 7, w * 7 + 7));
  const focusInView = focused.jy === view.jy && focused.jm === view.jm ? focused : first;

  const range = props.mode === 'range' ? props.value : null;
  const rangeEnd = range ? (range.to ?? hover) : null;
  const [lo, hi] = range && rangeEnd ? (compareJalali(range.from, rangeEnd) <= 0 ? [range.from, rangeEnd] : [rangeEnd, range.from]) : [null, null];

  const years = Array.from({ length: toYear - fromYear + 1 }, (_, i) => toYear - i);
  const selectClass =
    'h-8 cursor-pointer appearance-none rounded-lg border-0 bg-transparent ps-2 pe-2 text-sm font-bold outline-none hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring/40';

  return (
    <div className={cn('w-[18.5rem] select-none', className)} data-slot="jalali-calendar">
      <div className="mb-3 flex items-center justify-between gap-2">
        <button
          type="button"
          onClick={() => shiftMonth(-1)}
          aria-label="ماه قبل"
          className="grid size-8 place-items-center rounded-lg text-muted-foreground outline-none hover:bg-muted hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/40"
        >
          <ChevronRight className="size-4 ltr:rotate-180" />
        </button>
        <div id={labelId} className="flex items-center gap-0.5" aria-live="polite">
          <label className="sr-only" htmlFor={`${labelId}-m`}>
            ماه
          </label>
          <select id={`${labelId}-m`} className={selectClass} value={view.jm} onChange={(e) => setView((v) => ({ ...v, jm: Number(e.target.value) }))}>
            {JALALI_MONTHS.map((m, i) => (
              <option key={m} value={i + 1}>
                {m}
              </option>
            ))}
          </select>
          <label className="sr-only" htmlFor={`${labelId}-y`}>
            سال
          </label>
          <select id={`${labelId}-y`} className={selectClass} value={view.jy} onChange={(e) => setView((v) => ({ ...v, jy: Number(e.target.value) }))}>
            {years.map((y) => (
              <option key={y} value={y}>
                {toPersianDigits(y)}
              </option>
            ))}
          </select>
        </div>
        <button
          type="button"
          onClick={() => shiftMonth(1)}
          aria-label="ماه بعد"
          className="grid size-8 place-items-center rounded-lg text-muted-foreground outline-none hover:bg-muted hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/40"
        >
          <ChevronLeft className="size-4 ltr:rotate-180" />
        </button>
      </div>
      <div ref={grid} role="grid" aria-labelledby={labelId} onMouseLeave={() => setHover(null)}>
        <div role="row" className="mb-1 grid grid-cols-7">
          {WEEKDAY_SHORT.map((w, i) => (
            <span
              key={w}
              role="columnheader"
              aria-label={WEEKDAY_FULL[i]}
              className={cn('grid h-8 place-items-center text-xs text-muted-foreground', i === 6 && 'text-tone-rose')}
            >
              {w}
            </span>
          ))}
        </div>
        {weeks.map((week, wi) => (
          <div role="row" key={wi} className="grid grid-cols-7">
            {week.map((d, di) => {
              if (!d) return <span key={`e${di}`} role="gridcell" aria-hidden className="h-10" />;
              const isSel = props.mode === 'range' ? sameJalaliDay(range?.from, d) || sameJalaliDay(range?.to, d) : sameJalaliDay(props.value, d);
              const inRange = !!(lo && hi && compareJalali(d, lo) > 0 && compareJalali(d, hi) < 0);
              const isToday = sameJalaliDay(today, d);
              const off = disabled(d);
              const friday = di === 6;
              return (
                <div
                  key={d.jd}
                  role="gridcell"
                  aria-selected={isSel || inRange || undefined}
                  className={cn(
                    'relative grid h-10 place-items-center',
                    inRange && 'bg-primary-soft',
                    lo && hi && !sameJalaliDay(lo, hi) && sameJalaliDay(d, lo) && 'bg-primary-soft ltr:rounded-l-xl rtl:rounded-r-xl',
                    lo && hi && !sameJalaliDay(lo, hi) && sameJalaliDay(d, hi) && 'bg-primary-soft ltr:rounded-r-xl rtl:rounded-l-xl',
                  )}
                >
                  <button
                    type="button"
                    data-day={`${d.jy}-${d.jm}-${d.jd}`}
                    tabIndex={sameJalaliDay(d, focusInView) ? 0 : -1}
                    disabled={off}
                    aria-label={`${WEEKDAY_FULL[di]} ${formatJalaliDay(d)}${isToday ? '، امروز' : ''}`}
                    aria-pressed={isSel}
                    onClick={() => select(d)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter' || e.key === ' ') {
                        e.preventDefault();
                        select(d);
                        return;
                      }
                      onKeyDown(e, d);
                    }}
                    onFocus={() => setFocused(d)}
                    onMouseEnter={() => range && !range.to && setHover(d)}
                    className={cn(
                      'grid size-9 place-items-center rounded-xl text-sm tabular-nums-fa transition-colors outline-none',
                      'hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring/50 disabled:pointer-events-none disabled:opacity-30',
                      friday && !isSel && 'text-tone-rose',
                      isToday && !isSel && 'font-bold text-primary ring-1 ring-primary/40',
                      isSel && 'bg-primary font-bold text-primary-foreground shadow-primary hover:bg-primary',
                    )}
                  >
                    {toPersianDigits(d.jd)}
                  </button>
                </div>
              );
            })}
          </div>
        ))}
      </div>
    </div>
  );
}

function prevMonth(d: { jy: number; jm: number }) {
  return d.jm === 1 ? { jy: d.jy - 1, jm: 12 } : { jy: d.jy, jm: d.jm - 1 };
}
function nextMonth(d: { jy: number; jm: number }) {
  return d.jm === 12 ? { jy: d.jy + 1, jm: 1 } : { jy: d.jy, jm: d.jm + 1 };
}

// ------------------------------------------------------------- pickers

interface TriggerProps {
  id?: string;
  'aria-invalid'?: boolean;
  'aria-describedby'?: string;
  placeholder: string;
  text: string | null;
  disabled?: boolean;
  onClear?: () => void;
  className?: string;
}

function PickerTrigger({ placeholder, text, disabled, onClear, className, ...rest }: TriggerProps) {
  const a11y = useFieldControl(rest);
  return (
    <div className={cn('relative', className)}>
      <PopoverTrigger asChild>
        <button
          type="button"
          disabled={disabled}
          {...a11y}
          className={cn(inputClasses, 'flex items-center gap-2.5 text-start', !text && 'text-muted-foreground/80', onClear && text && 'pe-10')}
        >
          <CalendarDays className="size-4 shrink-0 text-muted-foreground" aria-hidden />
          <span className="min-w-0 flex-1 truncate tabular-nums-fa">{text ?? placeholder}</span>
        </button>
      </PopoverTrigger>
      {onClear && text && !disabled && (
        <button
          type="button"
          onClick={onClear}
          aria-label="پاک کردن تاریخ"
          className="absolute inset-y-0 end-1.5 my-auto grid size-8 place-items-center rounded-lg text-muted-foreground outline-none hover:bg-muted hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/40"
        >
          <XIcon className="size-4" />
        </button>
      )}
    </div>
  );
}

export interface JalaliDatePickerProps extends Omit<CalendarBase, 'autoFocus' | 'className'> {
  value: JalaliDay | null | undefined;
  onChange: (day: JalaliDay | null) => void;
  placeholder?: string;
  /** Shows × to clear the value. */
  clearable?: boolean;
  disabled?: boolean;
  id?: string;
  className?: string;
}

/**
 * Input-looking button + Jalali calendar popover; works inside <Field>.
 * API dates: `formatJalaliYmd(day)`; instants: `jalaliToDate(day)`.
 */
export function JalaliDatePicker({ value, onChange, placeholder = 'انتخاب تاریخ', clearable, disabled, id, className, ...calendar }: JalaliDatePickerProps) {
  const [open, setOpen] = useState(false);
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PickerTrigger
        id={id}
        placeholder={placeholder}
        text={value ? formatJalaliDay(value) : null}
        disabled={disabled}
        onClear={clearable ? () => onChange(null) : undefined}
        className={className}
      />
      <PopoverContent align="start" className="w-auto p-3">
        <JalaliCalendar
          {...calendar}
          autoFocus
          value={value}
          onChange={(d) => {
            onChange(d);
            setOpen(false);
          }}
        />
      </PopoverContent>
    </Popover>
  );
}

export interface JalaliDateTimePickerProps {
  /** An instant (shown and picked in Tehran time). */
  value: Date | null | undefined;
  onChange: (value: Date | null) => void;
  /** Earliest instant (e.g. now for scheduling); days before it are disabled. */
  min?: Date;
  /** Latest instant (e.g. now + 30 days). */
  max?: Date;
  minuteStep?: number;
  placeholder?: string;
  clearable?: boolean;
  disabled?: boolean;
  id?: string;
  className?: string;
}

/** Day + time (Tehran) for scheduling, e.g. `sendAt`: `value?.toISOString()` for the API. */
export function JalaliDateTimePicker({
  value,
  onChange,
  min,
  max,
  minuteStep = 5,
  placeholder = 'انتخاب تاریخ و ساعت',
  clearable,
  disabled,
  id,
  className,
}: JalaliDateTimePickerProps) {
  const [open, setOpen] = useState(false);
  const initial = value ?? min ?? new Date();
  const wall = tehranWallClock(initial);
  const [day, setDay] = useState<JalaliDay>(() => toJalali(initial));
  const [hour, setHour] = useState(wall.hour);
  const [minute, setMinute] = useState(Math.ceil(wall.minute / minuteStep) * minuteStep >= 60 ? 0 : Math.ceil(wall.minute / minuteStep) * minuteStep);
  const candidate = jalaliToDate(day, hour, minute);
  const tooEarly = !!min && candidate.getTime() < min.getTime();
  const tooLate = !!max && candidate.getTime() > max.getTime();
  const text = value
    ? `${formatJalaliDay(toJalali(value))}، ساعت ${toPersianDigits(`${String(tehranWallClock(value).hour).padStart(2, '0')}:${String(tehranWallClock(value).minute).padStart(2, '0')}`)}`
    : null;
  const timeSelect =
    'h-10 rounded-xl border border-input bg-card px-3 text-sm tabular-nums-fa shadow-card outline-none focus-visible:ring-3 focus-visible:ring-ring/25';
  return (
    <Popover
      open={open}
      onOpenChange={(o) => {
        if (o) {
          const base = value ?? min ?? new Date();
          setDay(toJalali(base));
          setHour(tehranWallClock(base).hour);
        }
        setOpen(o);
      }}
    >
      <PickerTrigger
        id={id}
        placeholder={placeholder}
        text={text}
        disabled={disabled}
        onClear={clearable ? () => onChange(null) : undefined}
        className={className}
      />
      <PopoverContent align="start" className="w-auto p-3">
        <JalaliCalendar value={day} onChange={setDay} min={min ? toJalali(min) : undefined} max={max ? toJalali(max) : undefined} autoFocus />
        <div className="mt-3 flex items-center gap-2 border-t pt-3">
          <span className="text-sm text-muted-foreground">ساعت</span>
          <div className="flex items-center gap-1.5" dir="ltr">
            <select aria-label="ساعت" className={timeSelect} value={hour} onChange={(e) => setHour(Number(e.target.value))}>
              {Array.from({ length: 24 }, (_, h) => (
                <option key={h} value={h}>
                  {toPersianDigits(String(h).padStart(2, '0'))}
                </option>
              ))}
            </select>
            <span aria-hidden>:</span>
            <select aria-label="دقیقه" className={timeSelect} value={minute} onChange={(e) => setMinute(Number(e.target.value))}>
              {Array.from({ length: Math.ceil(60 / minuteStep) }, (_, i) => i * minuteStep).map((m) => (
                <option key={m} value={m}>
                  {toPersianDigits(String(m).padStart(2, '0'))}
                </option>
              ))}
            </select>
          </div>
          <Button
            size="sm"
            className="ms-auto"
            disabled={tooEarly || tooLate}
            onClick={() => {
              onChange(candidate);
              setOpen(false);
            }}
          >
            تأیید
          </Button>
        </div>
        {(tooEarly || tooLate) && <p className="mt-2 text-xs text-destructive">{tooEarly ? 'این زمان گذشته است.' : 'این زمان خارج از بازه مجاز است.'}</p>}
      </PopoverContent>
    </Popover>
  );
}

export interface RangePreset {
  label: string;
  range: () => JalaliRange;
}

/** Common filter ranges (Tehran days). */
export const DEFAULT_RANGE_PRESETS: RangePreset[] = [
  { label: 'امروز', range: () => ({ from: todayJalali(), to: todayJalali() }) },
  { label: 'دیروز', range: () => ({ from: addJalaliDays(todayJalali(), -1), to: addJalaliDays(todayJalali(), -1) }) },
  { label: '۷ روز اخیر', range: () => ({ from: addJalaliDays(todayJalali(), -6), to: todayJalali() }) },
  { label: '۳۰ روز اخیر', range: () => ({ from: addJalaliDays(todayJalali(), -29), to: todayJalali() }) },
  { label: 'این ماه', range: () => ({ from: { ...todayJalali(), jd: 1 }, to: todayJalali() }) },
  {
    label: 'ماه قبل',
    range: () => {
      const p = prevMonth(todayJalali());
      return { from: { ...p, jd: 1 }, to: { ...p, jd: jalaliMonthLength(p.jy, p.jm) } };
    },
  },
];

export interface JalaliRangePickerProps extends Omit<CalendarBase, 'autoFocus' | 'className'> {
  value: JalaliRange | null | undefined;
  /** Called with a complete range (both ends) or null when cleared. */
  onChange: (range: JalaliRange | null) => void;
  presets?: RangePreset[] | false;
  placeholder?: string;
  clearable?: boolean;
  disabled?: boolean;
  id?: string;
  className?: string;
  /** Extra content under the calendar. */
  footer?: ReactNode;
}

/**
 * Day-range filter (reports): presets + calendar. The API's from/to:
 * `jalaliRangeToInstants(range)` (to = exclusive start of the next day).
 */
export function JalaliRangePicker({
  value,
  onChange,
  presets = DEFAULT_RANGE_PRESETS,
  placeholder = 'بازه زمانی',
  clearable = true,
  disabled,
  id,
  className,
  footer,
  ...calendar
}: JalaliRangePickerProps) {
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState<JalaliRange | null>(value ?? null);
  const text = value
    ? value.to && !sameJalaliDay(value.from, value.to)
      ? `${formatJalaliDay(value.from, { year: value.from.jy !== value.to.jy })} تا ${formatJalaliDay(value.to)}`
      : formatJalaliDay(value.from)
    : null;
  const done = (r: JalaliRange) => {
    onChange({ from: r.from, to: r.to ?? r.from });
    setOpen(false);
  };
  return (
    <Popover
      open={open}
      onOpenChange={(o) => {
        if (o) setDraft(value ?? null);
        setOpen(o);
      }}
    >
      <PickerTrigger
        id={id}
        placeholder={placeholder}
        text={text}
        disabled={disabled}
        onClear={clearable ? () => onChange(null) : undefined}
        className={className}
      />
      <PopoverContent align="start" className="w-auto p-0">
        <div className="flex flex-col sm:flex-row">
          {presets && (
            <ul className="no-scrollbar flex gap-1.5 overflow-x-auto border-b p-3 sm:w-36 sm:flex-col sm:border-e sm:border-b-0">
              {presets.map((p) => (
                <li key={p.label}>
                  <button
                    type="button"
                    onClick={() => done(p.range())}
                    className="w-full rounded-lg px-3 py-2 text-start text-sm whitespace-nowrap outline-none hover:bg-muted focus-visible:bg-accent"
                  >
                    {p.label}
                  </button>
                </li>
              ))}
            </ul>
          )}
          <div className="p-3">
            <JalaliCalendar
              {...calendar}
              mode="range"
              autoFocus
              value={draft}
              onChange={(r) => {
                setDraft(r);
                if (r.to) done(r);
              }}
            />
            {footer}
          </div>
        </div>
      </PopoverContent>
    </Popover>
  );
}
