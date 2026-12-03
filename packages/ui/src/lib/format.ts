/**
 * Display formatting for the Persian UI: Persian digits everywhere, toman from
 * the API's rial, Jalali dates in Tehran, masked and canonical mobiles.
 *
 * Pure functions (no React): safe in server components, tests and mocks.
 * Every function accepts null/undefined and renders «—» for it.
 */
import { JALALI_MONTHS, TEHRAN_TZ, toJalali, type JalaliDay } from './jalali';

export { TEHRAN_TZ } from './jalali';

const PERSIAN_DIGITS = '۰۱۲۳۴۵۶۷۸۹';
const ARABIC_DIGITS = '٠١٢٣٤٥٦٧٨٩';

/** Rendered for a missing value. */
export const EMPTY = '—';

type Maybe<T> = T | null | undefined;

// ---------------------------------------------------------------- digits

/** 0-9 → ۰-۹ (every other character unchanged). */
export function toPersianDigits(value: string | number): string {
  return String(value).replace(/[0-9]/g, (d) => PERSIAN_DIGITS[Number(d)] ?? d);
}

/** ۰-۹ and ٠-٩ → 0-9; Persian decimal/thousands separators → `.` / `,`. */
export function toEnglishDigits(value: string): string {
  return value
    .replace(/[۰-۹]/g, (d) => String(PERSIAN_DIGITS.indexOf(d)))
    .replace(/[٠-٩]/g, (d) => String(ARABIC_DIGITS.indexOf(d)))
    .replace(/[٫]/g, '.')
    .replace(/[٬،]/g, ',');
}

// --------------------------------------------------------------- numbers

const numberFmt = new Intl.NumberFormat('fa-IR');
const compactFmt = new Intl.NumberFormat('fa-IR', { notation: 'compact', maximumFractionDigits: 1 });

/** 12500 → «۱۲٬۵۰۰». */
export function formatNumber(value: Maybe<number>, opts: { maximumFractionDigits?: number } = {}): string {
  if (value === null || value === undefined || Number.isNaN(value)) return EMPTY;
  if (opts.maximumFractionDigits !== undefined) {
    return new Intl.NumberFormat('fa-IR', { maximumFractionDigits: opts.maximumFractionDigits }).format(value);
  }
  return numberFmt.format(value);
}

/** 1250000 → «۱٫۳ میلیون» (axis labels, tight spaces). */
export function formatCompactNumber(value: Maybe<number>): string {
  if (value === null || value === undefined || Number.isNaN(value)) return EMPTY;
  return compactFmt.format(value);
}

/** Parses user input with Persian/Arabic digits and separators; null when not a finite number. */
export function parseLocalizedNumber(input: string): number | null {
  const cleaned = toEnglishDigits(input).replace(/[,\s]/g, '').replace(/[−–]/g, '-');
  if (cleaned === '' || cleaned === '-' || cleaned === '.') return null;
  if (!/^-?\d*(\.\d*)?$/.test(cleaned)) return null;
  const n = Number(cleaned);
  return Number.isFinite(n) ? n : null;
}

/** A ratio 0–1 → «۹۶٫۴٪». */
export function formatPercent(ratio: Maybe<number>, fractionDigits = 1): string {
  if (ratio === null || ratio === undefined || Number.isNaN(ratio)) return EMPTY;
  return `${new Intl.NumberFormat('fa-IR', { maximumFractionDigits: fractionDigits }).format(ratio * 100)}٪`;
}

/** part / total as a ratio, or null when total is 0. */
export function ratio(part: number, total: number): number | null {
  return total > 0 ? part / total : null;
}

export type Trend = 'up' | 'down' | 'flat';

/**
 * Change of `current` against `previous` for comparison chips:
 * `percent` is null when there is nothing to compare with (previous = 0).
 */
export function delta(current: number, previous: number): { trend: Trend; percent: number | null; diff: number } {
  const diff = current - previous;
  const trend: Trend = diff > 0 ? 'up' : diff < 0 ? 'down' : 'flat';
  return { trend, diff, percent: previous !== 0 ? Math.abs(diff / previous) : null };
}

// ----------------------------------------------------------------- money

const tomanFmt = new Intl.NumberFormat('fa-IR', { maximumFractionDigits: 1 });

export function rialToToman(rial: number): number {
  return rial / 10;
}

/** Toman typed by the user → integer rial for the API (one decimal of toman allowed). */
export function tomanToRial(toman: number): number {
  return Math.round(toman * 10);
}

export interface TomanOptions {
  /** Append «تومان» (default true). */
  unit?: boolean;
  /** Prefix «+» for positive amounts (ledger entries). */
  signed?: boolean;
  /** «۱٫۲ میلیون تومان» for big numbers in tight places. */
  compact?: boolean;
}

/** Rial (API) → toman with Persian digits: 125000 → «۱۲٬۵۰۰ تومان». */
export function formatToman(rial: Maybe<number>, opts: TomanOptions = {}): string {
  if (rial === null || rial === undefined || Number.isNaN(rial)) return EMPTY;
  const { unit = true, signed = false, compact = false } = opts;
  const toman = rialToToman(rial);
  const abs = compact ? compactFmt.format(Math.abs(toman)) : tomanFmt.format(Math.abs(toman));
  const sign = toman < 0 ? '−' : signed && toman > 0 ? '+' : '';
  return `${sign}${abs}${unit ? ' تومان' : ''}`;
}

export function formatRial(rial: Maybe<number>): string {
  if (rial === null || rial === undefined) return EMPTY;
  return `${numberFmt.format(rial)} ریال`;
}

// ----------------------------------------------------------------- dates

function toDate(value: Maybe<string | Date>): Date | null {
  if (!value) return null;
  const d = value instanceof Date ? value : new Date(value);
  return Number.isNaN(d.getTime()) ? null : d;
}

const dateTimeFmt = new Intl.DateTimeFormat('fa-IR-u-ca-persian', {
  timeZone: TEHRAN_TZ,
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
  hourCycle: 'h23',
});
const dateFmt = new Intl.DateTimeFormat('fa-IR-u-ca-persian', { timeZone: TEHRAN_TZ, year: 'numeric', month: '2-digit', day: '2-digit' });
const timeFmt = new Intl.DateTimeFormat('fa-IR', { timeZone: TEHRAN_TZ, hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });
const longDateFmt = new Intl.DateTimeFormat('fa-IR-u-ca-persian', {
  timeZone: TEHRAN_TZ,
  year: 'numeric',
  month: 'long',
  day: 'numeric',
  weekday: 'long',
});

/** «۱۴۰۵/۰۹/۱۱، ۱۴:۳۰» (Tehran). */
export function formatDateTime(value: Maybe<string | Date>): string {
  const d = toDate(value);
  return d ? dateTimeFmt.format(d) : EMPTY;
}

/** «۱۴۰۵/۰۹/۱۱» (Tehran). */
export function formatDate(value: Maybe<string | Date>): string {
  const d = toDate(value);
  return d ? dateFmt.format(d) : EMPTY;
}

/** «۱۴:۳۰» (Tehran). */
export function formatTime(value: Maybe<string | Date>): string {
  const d = toDate(value);
  return d ? timeFmt.format(d) : EMPTY;
}

/** «سه‌شنبه ۱۱ آذر ۱۴۰۵» (Tehran). */
export function formatLongDate(value: Maybe<string | Date>): string {
  const d = toDate(value);
  return d ? longDateFmt.format(d) : EMPTY;
}

/** «۱۱ آذر» (Tehran) — chart axes and compact lists. */
export function formatDayMonth(value: Maybe<string | Date>): string {
  const d = toDate(value);
  if (!d) return EMPTY;
  const j = toJalali(d);
  return `${toPersianDigits(j.jd)} ${JALALI_MONTHS[j.jm - 1]}`;
}

/**
 * A calendar day from the API (`2026-12-02`, Gregorian ISO date of a Tehran
 * day, e.g. dashboard series) → «۱۱ آذر». No zone shift: the date is a label.
 */
export function formatIsoDay(isoDate: Maybe<string>, opts: { year?: boolean } = {}): string {
  if (!isoDate) return EMPTY;
  const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(isoDate);
  if (!m) return EMPTY;
  // Noon UTC is the same calendar day in Tehran.
  const d = new Date(Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3]), 12));
  const j = toJalali(d);
  return `${toPersianDigits(j.jd)} ${JALALI_MONTHS[j.jm - 1]}${opts.year ? ` ${toPersianDigits(j.jy)}` : ''}`;
}

/** A Jalali calendar day → «۱۲ آذر ۱۴۰۵» (`year: false` → «۱۲ آذر»). */
export function formatJalaliDay(j: Maybe<JalaliDay>, opts: { year?: boolean } = {}): string {
  if (!j) return EMPTY;
  const { year = true } = opts;
  return `${toPersianDigits(j.jd)} ${JALALI_MONTHS[j.jm - 1]}${year ? ` ${toPersianDigits(j.jy)}` : ''}`;
}

const relativeFmt = new Intl.RelativeTimeFormat('fa', { numeric: 'auto' });

/** «۵ دقیقه پیش» / «۲ روز بعد» / «لحظاتی پیش». */
export function formatRelative(value: Maybe<string | Date>, now: Date = new Date()): string {
  const d = toDate(value);
  if (!d) return EMPTY;
  const seconds = Math.round((d.getTime() - now.getTime()) / 1000);
  const abs = Math.abs(seconds);
  if (abs < 45) return seconds <= 0 ? 'لحظاتی پیش' : 'چند لحظه بعد';
  if (abs < 3600) return relativeFmt.format(Math.round(seconds / 60), 'minute');
  if (abs < 86400) return relativeFmt.format(Math.round(seconds / 3600), 'hour');
  if (abs < 86400 * 30) return relativeFmt.format(Math.round(seconds / 86400), 'day');
  if (abs < 86400 * 365) return relativeFmt.format(Math.round(seconds / (86400 * 30)), 'month');
  return relativeFmt.format(Math.round(seconds / (86400 * 365)), 'year');
}

/** Seconds → «۰۱:۵۹» (countdowns). */
export function formatCountdown(totalSeconds: number): string {
  const s = Math.max(0, Math.ceil(totalSeconds));
  return toPersianDigits(`${String(Math.floor(s / 60)).padStart(2, '0')}:${String(s % 60).padStart(2, '0')}`);
}

// ---------------------------------------------------------------- phones

/**
 * Normalizes the usual Iranian mobile forms (09…, +989…, 00989…, 9…, with
 * Persian digits, spaces or dashes) to canonical 989XXXXXXXXX, or null.
 * The server normalizes too; this is for client-side validation.
 */
export function normalizeMobile(input: Maybe<string>): string | null {
  if (!input) return null;
  let d = toEnglishDigits(input).replace(/[\s\-()]/g, '');
  if (d.startsWith('+')) d = d.slice(1);
  if (d.startsWith('0098')) d = d.slice(2);
  if (d.startsWith('09')) d = `98${d.slice(1)}`;
  else if (d.startsWith('9') && d.length === 10) d = `98${d}`;
  return /^989\d{9}$/.test(d) ? d : null;
}

export function isMobile(input: Maybe<string>): boolean {
  return normalizeMobile(input) !== null;
}

/** 989123456789 → «۰۹۱۲ ۳۴۵ ۶۷۸۹»; anything else is shown as is (Persian digits). */
export function formatMobile(value: Maybe<string>): string {
  if (!value) return EMPTY;
  const canonical = normalizeMobile(value);
  if (canonical) {
    const local = `0${canonical.slice(2)}`;
    return toPersianDigits(`${local.slice(0, 4)} ${local.slice(4, 7)} ${local.slice(7)}`);
  }
  return toPersianDigits(value);
}

/**
 * 989123456789 → «۰۹۱۲***۶۷۸۹» (privacy in lists and confirmations). Any
 * other phone-like string keeps its first 4 and last 4 digits. Asterisks, not
 * dots: the Persian zero «۰» is a dot.
 */
export function maskMobile(value: Maybe<string>): string {
  if (!value) return EMPTY;
  const canonical = normalizeMobile(value);
  const local = canonical ? `0${canonical.slice(2)}` : toEnglishDigits(value).replace(/\D/g, '');
  if (local.length < 8) return '*'.repeat(local.length);
  return toPersianDigits(`${local.slice(0, 4)}${'*'.repeat(local.length - 8)}${local.slice(-4)}`);
}

// ------------------------------------------------------------------ misc

export function formatBytes(bytes: Maybe<number>): string {
  if (bytes === null || bytes === undefined) return EMPTY;
  if (bytes < 1024) return `${formatNumber(bytes)} بایت`;
  if (bytes < 1024 * 1024) return `${formatNumber(Math.round(bytes / 102.4) / 10)} کیلوبایت`;
  return `${formatNumber(Math.round(bytes / (1024 * 102.4)) / 10)} مگابایت`;
}

/** Two letters for an avatar: «سارا محمدی» → «سم»; «Tekma» → «T». */
export function initials(name: Maybe<string>): string {
  if (!name) return '؟';
  const words = name.trim().split(/\s+/).filter(Boolean);
  if (words.length === 0) return '؟';
  const first = words[0]!.charAt(0);
  const last = words.length > 1 ? words[words.length - 1]!.charAt(0) : '';
  return `${first}${last}`.toUpperCase();
}
