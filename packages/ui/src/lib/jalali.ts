/**
 * Jalali (Solar Hijri) calendar arithmetic, Tehran time.
 *
 * Display formatting goes through `Intl` (see ./format.ts); this module covers
 * what Intl cannot do: Jalali → Gregorian, month lengths, and parsing the API's
 * `YYYY/MM/DD` Jalali strings. The conversion is the jalaali-js algorithm
 * (Borkowski's breaks table), valid for Jalali years −61…3177.
 */

export const TEHRAN_TZ = 'Asia/Tehran';

export interface JalaliDay {
  /** Jalali year, e.g. 1405. */
  jy: number;
  /** Month 1–12 (1 = فروردین). */
  jm: number;
  /** Day of month 1–31. */
  jd: number;
}

/** Month names, index 0 = فروردین. */
export const JALALI_MONTHS = ['فروردین', 'اردیبهشت', 'خرداد', 'تیر', 'مرداد', 'شهریور', 'مهر', 'آبان', 'آذر', 'دی', 'بهمن', 'اسفند'] as const;

/** Week day names starting Saturday (the Iranian week). */
export const JALALI_WEEKDAYS = ['شنبه', 'یکشنبه', 'دوشنبه', 'سه‌شنبه', 'چهارشنبه', 'پنجشنبه', 'جمعه'] as const;

const BREAKS = [-61, 9, 38, 199, 426, 686, 756, 818, 1111, 1181, 1210, 1635, 2060, 2097, 2192, 2262, 2324, 2394, 2456, 3178];

const div = (a: number, b: number) => Math.trunc(a / b);
const mod = (a: number, b: number) => a - Math.trunc(a / b) * b;

function jalCal(jy: number, withoutLeap: boolean) {
  const bl = BREAKS.length;
  const gy = jy + 621;
  let leapJ = -14;
  let jp = BREAKS[0]!;
  if (jy < jp || jy >= BREAKS[bl - 1]!) throw new RangeError(`Invalid Jalali year ${jy}`);
  let jump = 0;
  for (let i = 1; i < bl; i += 1) {
    const jm = BREAKS[i]!;
    jump = jm - jp;
    if (jy < jm) break;
    leapJ = leapJ + div(jump, 33) * 8 + div(mod(jump, 33), 4);
    jp = jm;
  }
  let n = jy - jp;
  leapJ = leapJ + div(n, 33) * 8 + div(mod(n, 33) + 3, 4);
  if (mod(jump, 33) === 4 && jump - n === 4) leapJ += 1;
  const leapG = div(gy, 4) - div((div(gy, 100) + 1) * 3, 4) - 150;
  const march = 20 + leapJ - leapG;
  if (withoutLeap) return { gy, march, leap: 0 };
  if (jump - n < 6) n = n - jump + div(jump + 4, 33) * 33;
  let leap = mod(mod(n + 1, 33) - 1, 4);
  if (leap === -1) leap = 4;
  return { gy, march, leap };
}

function g2d(gy: number, gm: number, gd: number) {
  let d = div((gy + div(gm - 8, 6) + 100100) * 1461, 4) + div(153 * mod(gm + 9, 12) + 2, 5) + gd - 34840408;
  d = d - div(div(gy + 100100 + div(gm - 8, 6), 100) * 3, 4) + 752;
  return d;
}

function d2g(jdn: number) {
  let j = 4 * jdn + 139361631;
  j = j + div(div(4 * jdn + 183187720, 146097) * 3, 4) * 4 - 3908;
  const i = div(mod(j, 1461), 4) * 5 + 308;
  const gd = div(mod(i, 153), 5) + 1;
  const gm = mod(div(i, 153), 12) + 1;
  const gy = div(j, 1461) - 100100 + div(8 - gm, 6);
  return { gy, gm, gd };
}

function j2d(jy: number, jm: number, jd: number) {
  const r = jalCal(jy, true);
  return g2d(r.gy, 3, r.march) + (jm - 1) * 31 - div(jm, 7) * (jm - 7) + jd - 1;
}

function d2j(jdn: number): JalaliDay {
  const { gy } = d2g(jdn);
  let jy = gy - 621;
  const r = jalCal(jy, false);
  const jdn1f = g2d(gy, 3, r.march);
  let k = jdn - jdn1f;
  if (k >= 0) {
    if (k <= 185) return { jy, jm: 1 + div(k, 31), jd: mod(k, 31) + 1 };
    k -= 186;
  } else {
    jy -= 1;
    k += 179;
    if (r.leap === 1) k += 1;
  }
  return { jy, jm: 7 + div(k, 30), jd: mod(k, 30) + 1 };
}

/** Gregorian calendar date → Jalali calendar date (no time zone involved). */
export function gregorianToJalali(gy: number, gm: number, gd: number): JalaliDay {
  return d2j(g2d(gy, gm, gd));
}

/** Jalali calendar date → Gregorian calendar date (no time zone involved). */
export function jalaliToGregorian(jy: number, jm: number, jd: number): { gy: number; gm: number; gd: number } {
  return d2g(j2d(jy, jm, jd));
}

export function isJalaliLeapYear(jy: number): boolean {
  return jalCal(jy, false).leap === 0;
}

export function jalaliMonthLength(jy: number, jm: number): number {
  if (jm <= 6) return 31;
  if (jm <= 11) return 30;
  return isJalaliLeapYear(jy) ? 30 : 29;
}

export function isValidJalali(jy: number, jm: number, jd: number): boolean {
  return Number.isInteger(jy) && jy >= 1300 && jy <= 1500 && jm >= 1 && jm <= 12 && jd >= 1 && jd <= jalaliMonthLength(jy, jm);
}

const tehranParts = new Intl.DateTimeFormat('en-US', {
  timeZone: TEHRAN_TZ,
  year: 'numeric',
  month: 'numeric',
  day: 'numeric',
  hour: 'numeric',
  minute: 'numeric',
  hourCycle: 'h23',
});

/** The wall-clock fields of an instant in Tehran. */
export function tehranWallClock(date: Date): { gy: number; gm: number; gd: number; hour: number; minute: number } {
  const parts = Object.fromEntries(tehranParts.formatToParts(date).map((p) => [p.type, p.value]));
  return { gy: Number(parts.year), gm: Number(parts.month), gd: Number(parts.day), hour: Number(parts.hour) % 24, minute: Number(parts.minute) };
}

/** The Jalali date of an instant, in Tehran. */
export function toJalali(date: Date): JalaliDay {
  const w = tehranWallClock(date);
  return gregorianToJalali(w.gy, w.gm, w.gd);
}

/** Minutes Tehran is ahead of UTC at an instant (+210 since 2022-09-21). */
export function tehranOffsetMinutes(date: Date): number {
  const w = tehranWallClock(date);
  const asUtc = Date.UTC(w.gy, w.gm - 1, w.gd, w.hour, w.minute);
  return Math.round((asUtc - Math.floor(date.getTime() / 60_000) * 60_000) / 60_000);
}

/** The instant a Jalali day (plus optional Tehran wall-clock time) starts. */
export function jalaliToDate(j: JalaliDay, hour = 0, minute = 0): Date {
  const { gy, gm, gd } = jalaliToGregorian(j.jy, j.jm, j.jd);
  const guess = new Date(Date.UTC(gy, gm - 1, gd, hour, minute));
  const offset = tehranOffsetMinutes(new Date(guess.getTime() - 210 * 60_000));
  return new Date(guess.getTime() - offset * 60_000);
}

const PERSIAN = '۰۱۲۳۴۵۶۷۸۹';
const ARABIC = '٠١٢٣٤٥٦٧٨٩';

/**
 * Parses «۱۴۰۵/۰۹/۱۱», «1405-9-11» or «1405/09/11» (Persian, Arabic or Latin
 * digits; `/`, `-` or `.`). Returns null for anything that is not a real
 * Jalali date in 1300–1500.
 */
export function parseJalali(input: string): JalaliDay | null {
  const latin = input
    .trim()
    .replace(/[۰-۹]/g, (d) => String(PERSIAN.indexOf(d)))
    .replace(/[٠-٩]/g, (d) => String(ARABIC.indexOf(d)));
  const m = /^(\d{4})[/.-](\d{1,2})[/.-](\d{1,2})$/.exec(latin);
  if (!m) return null;
  const j = { jy: Number(m[1]), jm: Number(m[2]), jd: Number(m[3]) };
  return isValidJalali(j.jy, j.jm, j.jd) ? j : null;
}

/** The API's Jalali date string: `YYYY/MM/DD` with Latin digits. */
export function formatJalaliYmd(j: JalaliDay): string {
  return `${j.jy}/${String(j.jm).padStart(2, '0')}/${String(j.jd).padStart(2, '0')}`;
}

/** Adds whole days to a Jalali date. */
export function addJalaliDays(j: JalaliDay, days: number): JalaliDay {
  return d2j(j2d(j.jy, j.jm, j.jd) + days);
}

/** Day of week of a Jalali date, 0 = شنبه … 6 = جمعه. */
export function jalaliWeekday(j: JalaliDay): number {
  // JDN mod 7: 0 = Monday … 5 = Saturday.
  return mod(j2d(j.jy, j.jm, j.jd) + 2, 7);
}

/** Sort key of a Jalali day (YYYYMMDD as a number). */
export function jalaliKey(j: JalaliDay): number {
  return j.jy * 10000 + j.jm * 100 + j.jd;
}

/** <0, 0 or >0 like a comparator. */
export function compareJalali(a: JalaliDay, b: JalaliDay): number {
  return jalaliKey(a) - jalaliKey(b);
}

export function sameJalaliDay(a: JalaliDay | null | undefined, b: JalaliDay | null | undefined): boolean {
  return !!a && !!b && a.jy === b.jy && a.jm === b.jm && a.jd === b.jd;
}

/** A range of whole Tehran days; `to` is inclusive (null while picking). */
export interface JalaliRange {
  from: JalaliDay;
  to: JalaliDay | null;
}

/**
 * The API's `from`/`to` instants for a day range: from = start of the first
 * day, to = start of the day after the last one (exclusive bound).
 */
export function jalaliRangeToInstants(r: JalaliRange): { from: Date; to: Date } {
  return { from: jalaliToDate(r.from), to: jalaliToDate(addJalaliDays(r.to ?? r.from, 1)) };
}
