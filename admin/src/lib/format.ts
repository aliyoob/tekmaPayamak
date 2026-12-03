/**
 * Display formatting for the Persian UI: Persian digits, toman from rial,
 * Jalali dates in Asia/Tehran, canonical phone numbers.
 */

const PERSIAN_DIGITS = '۰۱۲۳۴۵۶۷۸۹';
const ARABIC_DIGITS = '٠١٢٣٤٥٦٧٨٩';

export const TEHRAN_TZ = 'Asia/Tehran';

/** 0-9 → ۰-۹ (leaves every other character alone). */
export function toPersianDigits(value: string | number): string {
  return String(value).replace(/[0-9]/g, (d) => PERSIAN_DIGITS[Number(d)] ?? d);
}

/** ۰-۹ and ٠-٩ → 0-9, Persian/Arabic decimal and thousands separators normalized. */
export function toEnglishDigits(value: string): string {
  return value
    .replace(/[۰-۹]/g, (d) => String(PERSIAN_DIGITS.indexOf(d)))
    .replace(/[٠-٩]/g, (d) => String(ARABIC_DIGITS.indexOf(d)))
    .replace(/[٫]/g, '.')
    .replace(/[٬،]/g, ',');
}

const numberFmt = new Intl.NumberFormat('fa-IR');

export function formatNumber(value: number | null | undefined): string {
  if (value === null || value === undefined || Number.isNaN(value)) return '—';
  return numberFmt.format(value);
}

/** Parses user input with Persian/Arabic digits and separators; null if not a finite number. */
export function parseLocalizedNumber(input: string): number | null {
  const cleaned = toEnglishDigits(input).replace(/[,\s]/g, '').replace(/[−–]/g, '-');
  if (cleaned === '' || cleaned === '-' || cleaned === '.') return null;
  if (!/^-?\d*(\.\d*)?$/.test(cleaned)) return null;
  const n = Number(cleaned);
  return Number.isFinite(n) ? n : null;
}

// ------------------------------------------------------------------ money

const tomanFmt = new Intl.NumberFormat('fa-IR', { maximumFractionDigits: 1 });

/** Rial (API) → toman with Persian digits: 125000 → «۱۲٬۵۰۰ تومان». */
export function formatToman(rial: number | null | undefined, opts: { unit?: boolean; signed?: boolean } = {}): string {
  if (rial === null || rial === undefined) return '—';
  const { unit = true, signed = false } = opts;
  const toman = rial / 10;
  const abs = tomanFmt.format(Math.abs(toman));
  const sign = toman < 0 ? '−' : signed && toman > 0 ? '+' : '';
  return `${sign}${abs}${unit ? ' تومان' : ''}`;
}

export function formatRial(rial: number | null | undefined): string {
  if (rial === null || rial === undefined) return '—';
  return `${numberFmt.format(rial)} ریال`;
}

/** Toman typed by the admin → integer rial for the API (one decimal place of toman allowed). */
export function tomanToRial(toman: number): number {
  return Math.round(toman * 10);
}

export function rialToToman(rial: number): number {
  return rial / 10;
}

// ------------------------------------------------------------------ dates

const dateTimeFmt = new Intl.DateTimeFormat('fa-IR-u-ca-persian', {
  timeZone: TEHRAN_TZ,
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
  hourCycle: 'h23',
});

const dateFmt = new Intl.DateTimeFormat('fa-IR-u-ca-persian', {
  timeZone: TEHRAN_TZ,
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
});

const longDateFmt = new Intl.DateTimeFormat('fa-IR-u-ca-persian', {
  timeZone: TEHRAN_TZ,
  year: 'numeric',
  month: 'long',
  day: 'numeric',
  weekday: 'long',
});

function toDate(value: string | Date | null | undefined): Date | null {
  if (!value) return null;
  const d = value instanceof Date ? value : new Date(value);
  return Number.isNaN(d.getTime()) ? null : d;
}

/** «۱۴۰۵/۰۹/۱۱، ۱۴:۳۰» (Tehran). */
export function formatDateTime(value: string | Date | null | undefined): string {
  const d = toDate(value);
  return d ? dateTimeFmt.format(d) : '—';
}

/** «۱۴۰۵/۰۹/۱۱» (Tehran). */
export function formatDate(value: string | Date | null | undefined): string {
  const d = toDate(value);
  return d ? dateFmt.format(d) : '—';
}

/** «سه‌شنبه ۱۱ آذر ۱۴۰۵» (Tehran). */
export function formatLongDate(value: string | Date | null | undefined): string {
  const d = toDate(value);
  return d ? longDateFmt.format(d) : '—';
}

const relativeFmt = new Intl.RelativeTimeFormat('fa', { numeric: 'auto' });

/** «۵ دقیقه پیش» / «۲ روز بعد». */
export function formatRelative(value: string | Date | null | undefined, now: Date = new Date()): string {
  const d = toDate(value);
  if (!d) return '—';
  const seconds = Math.round((d.getTime() - now.getTime()) / 1000);
  const abs = Math.abs(seconds);
  if (abs < 60) return relativeFmt.format(seconds, 'second');
  if (abs < 3600) return relativeFmt.format(Math.round(seconds / 60), 'minute');
  if (abs < 86400) return relativeFmt.format(Math.round(seconds / 3600), 'hour');
  if (abs < 86400 * 30) return relativeFmt.format(Math.round(seconds / 86400), 'day');
  if (abs < 86400 * 365) return relativeFmt.format(Math.round(seconds / (86400 * 30)), 'month');
  return relativeFmt.format(Math.round(seconds / (86400 * 365)), 'year');
}

/**
 * A length of time in at most two units: «۴۵ دقیقه»، «۳ ساعت و ۲۰ دقیقه»،
 * «۲ روز و ۳ ساعت» (negative values count as zero).
 */
export function formatDuration(ms: number): string {
  const minutes = Math.floor(Math.max(ms, 0) / 60_000);
  if (minutes < 1) return 'کمتر از یک دقیقه';
  const days = Math.floor(minutes / 1440);
  const hours = Math.floor((minutes % 1440) / 60);
  const mins = minutes % 60;
  const part = (n: number, unit: string) => `${formatNumber(n)} ${unit}`;
  if (days > 0) return hours > 0 ? `${part(days, 'روز')} و ${part(hours, 'ساعت')}` : part(days, 'روز');
  if (hours > 0) return mins > 0 ? `${part(hours, 'ساعت')} و ${part(mins, 'دقیقه')}` : part(hours, 'ساعت');
  return part(mins, 'دقیقه');
}

/** Minutes after Tehran midnight → «۰۸:۰۰» (1440 → «۲۴:۰۰»). */
export function formatMinutesOfDay(minutes: number): string {
  const h = Math.floor(minutes / 60);
  const m = minutes % 60;
  return toPersianDigits(`${String(h).padStart(2, '0')}:${String(m).padStart(2, '0')}`);
}

// ----------------------------------------------------------------- phones

/** Canonical 989XXXXXXXXX → «۰۹۱۲ ۳۴۵ ۶۷۸۹»; anything else is shown as is. */
export function formatMobile(value: string | null | undefined): string {
  if (!value) return '—';
  const digits = toEnglishDigits(value).replace(/\D/g, '');
  if (/^989\d{9}$/.test(digits)) {
    const local = `0${digits.slice(2)}`;
    return toPersianDigits(`${local.slice(0, 4)} ${local.slice(4, 7)} ${local.slice(7)}`);
  }
  return toPersianDigits(value);
}

/**
 * Normalizes the usual Iranian mobile forms (09…, +989…, 00989…, 9…, with
 * Persian digits, spaces or dashes) to 989XXXXXXXXX. Returns null when the
 * input is not an Iranian mobile number. The server normalizes too; this is
 * for client-side validation and display.
 */
export function normalizeMobile(input: string): string | null {
  let d = toEnglishDigits(input).replace(/[\s\-()]/g, '');
  if (d.startsWith('+')) d = d.slice(1);
  if (d.startsWith('0098')) d = d.slice(2);
  if (d.startsWith('09')) d = `98${d.slice(1)}`;
  else if (d.startsWith('9') && d.length === 10) d = `98${d}`;
  return /^989\d{9}$/.test(d) ? d : null;
}

// --------------------------------------------------------------- misc

export function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${formatNumber(bytes)} بایت`;
  if (bytes < 1024 * 1024) return `${formatNumber(Math.round(bytes / 102.4) / 10)} کیلوبایت`;
  return `${formatNumber(Math.round(bytes / (1024 * 102.4)) / 10)} مگابایت`;
}

export function formatPercentFromBasisPoints(bp: number): string {
  return `${new Intl.NumberFormat('fa-IR', { maximumFractionDigits: 2 }).format(bp / 100)}٪`;
}

export function shortId(id: string | null | undefined): string {
  return id ? id.slice(0, 8) : '—';
}
