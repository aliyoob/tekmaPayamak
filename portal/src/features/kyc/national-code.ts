/**
 * Iranian identity numbers, checked on the client before any inquiry (the
 * server checks again: internal/kyc/nationalcode.go is the reference).
 */
import { toEnglishDigits } from '@tekma/ui/format';
import type { JalaliDay } from '@tekma/ui/jalali';

/** Persian/Arabic digits → Latin; drops spaces, dashes and ZWNJ (users paste «۰۰۱-۲۳۴۵۶۷-۹»). */
export function normalizeIdDigits(input: string): string {
  return toEnglishDigits(input).replace(/[\s\-‌_.]/g, '');
}

/**
 * کد ملی: 10 digits whose last digit is the mod-11 check digit, excluding
 * the ten repeated-digit codes.
 */
export function isValidNationalCode(input: string): boolean {
  const s = normalizeIdDigits(input);
  if (!/^\d{10}$/.test(s) || /^(\d)\1{9}$/.test(s)) return false;
  let sum = 0;
  for (let i = 0; i < 9; i += 1) sum += Number(s[i]) * (10 - i);
  const r = sum % 11;
  const check = Number(s[9]);
  return r < 2 ? check === r : check === 11 - r;
}

/**
 * شناسه ملی اشخاص حقوقی: 11 digits, digits 4–9 not all zero, check digit of
 * the weighted sum (weights 29, 27, 23, 19, 17 with the tenth digit + 2 added).
 */
export function isValidCompanyId(input: string): boolean {
  const s = normalizeIdDigits(input);
  if (!/^\d{11}$/.test(s) || s.slice(3, 9) === '000000') return false;
  const d = Number(s[9]) + 2;
  const weights = [29, 27, 23, 19, 17];
  let sum = 0;
  for (let i = 0; i < 10; i += 1) sum += (d + Number(s[i])) * weights[i % 5]!;
  let r = sum % 11;
  if (r === 10) r = 0;
  return Number(s[10]) === r;
}

/** «0012345679» → «00******79». */
export function maskNationalCode(input: string): string {
  const s = normalizeIdDigits(input);
  if (s.length < 5) return '*'.repeat(s.length);
  return `${s.slice(0, 2)}${'*'.repeat(s.length - 4)}${s.slice(-2)}`;
}

/** Whole Jalali years between a birth day and `today` (both Tehran calendar days). */
export function jalaliAge(birth: JalaliDay, today: JalaliDay): number {
  const before = today.jm < birth.jm || (today.jm === birth.jm && today.jd < birth.jd);
  return today.jy - birth.jy - (before ? 1 : 0);
}
