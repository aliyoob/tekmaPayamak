/**
 * Conversions between what the admin picks (a Jalali day + a time on the
 * Tehran wall clock) and the RFC 3339 UTC instants the API speaks.
 *
 * Tehran has been fixed at UTC+03:30 since 1401/06/31 (2022-09-21); the
 * backend's jalali.Tehran() uses that fixed offset whatever the host tzdata
 * says, and so do these helpers.
 */

export const TEHRAN_OFFSET_MINUTES = 210;
const OFFSET_MS = TEHRAN_OFFSET_MINUTES * 60_000;

export interface TehranParts {
  /** Gregorian year/month (0-based)/day on the Tehran wall clock. */
  year: number;
  month: number;
  day: number;
  hour: number;
  minute: number;
}

export function tehranParts(value: string | Date): TehranParts {
  const t = (value instanceof Date ? value : new Date(value)).getTime() + OFFSET_MS;
  const d = new Date(t);
  return {
    year: d.getUTCFullYear(),
    month: d.getUTCMonth(),
    day: d.getUTCDate(),
    hour: d.getUTCHours(),
    minute: d.getUTCMinutes(),
  };
}

/** Tehran wall-clock time → instant. */
export function tehranInstant(year: number, month: number, day: number, hour = 0, minute = 0): Date {
  return new Date(Date.UTC(year, month, day, hour, minute) - OFFSET_MS);
}

/**
 * The day pickers hand out a Date at local midnight of the chosen day; read
 * its local calendar fields and pin them to the Tehran wall clock.
 */
export function pickedDayToIso(picked: Date, hour = 0, minute = 0): string {
  return tehranInstant(picked.getFullYear(), picked.getMonth(), picked.getDate(), hour, minute).toISOString();
}

/** Inverse of pickedDayToIso: the local-midnight Date a day picker should show as selected. */
export function isoToPickedDay(iso: string): Date {
  const p = tehranParts(iso);
  return new Date(p.year, p.month, p.day);
}

/** Start of the Tehran day after the picked one (exclusive `to` bounds). */
export function pickedDayEndExclusiveIso(picked: Date): string {
  return tehranInstant(picked.getFullYear(), picked.getMonth(), picked.getDate() + 1).toISOString();
}

/** «HH:mm» on the Tehran wall clock. */
export function tehranTimeOf(iso: string): string {
  const p = tehranParts(iso);
  return `${String(p.hour).padStart(2, '0')}:${String(p.minute).padStart(2, '0')}`;
}

export function parseTimeOfDay(value: string): { hour: number; minute: number } | null {
  const m = /^(\d{1,2}):(\d{2})$/.exec(value.trim());
  if (!m) return null;
  const hour = Number(m[1]);
  const minute = Number(m[2]);
  if (hour > 23 || minute > 59) return null;
  return { hour, minute };
}

/** Minutes after Tehran midnight ↔ «HH:mm» (1440 = «24:00», the end of the day). */
export function minutesToTime(minutes: number): string {
  return `${String(Math.floor(minutes / 60)).padStart(2, '0')}:${String(minutes % 60).padStart(2, '0')}`;
}

export function timeToMinutes(value: string): number | null {
  if (value.trim() === '24:00') return 1440;
  const t = parseTimeOfDay(value);
  return t ? t.hour * 60 + t.minute : null;
}
