import { describe, expect, it } from 'vitest';
import {
  formatDate,
  formatDateTime,
  formatMinutesOfDay,
  formatMobile,
  formatToman,
  normalizeMobile,
  parseLocalizedNumber,
  toEnglishDigits,
  toPersianDigits,
  tomanToRial,
} from './format';

describe('digits', () => {
  it('converts both ways', () => {
    expect(toPersianDigits('0912-345 6789')).toBe('۰۹۱۲-۳۴۵ ۶۷۸۹');
    expect(toEnglishDigits('۰۹۱۲٣٤٥')).toBe('0912345');
  });

  it('parses Persian numbers with separators', () => {
    expect(parseLocalizedNumber('۱۲٬۵۰۰')).toBe(12500);
    expect(parseLocalizedNumber('۴٫۵')).toBe(4.5);
    expect(parseLocalizedNumber('−۲۰')).toBe(-20);
    expect(parseLocalizedNumber('abc')).toBeNull();
    expect(parseLocalizedNumber('')).toBeNull();
  });
});

describe('money', () => {
  it('renders rial as toman with Persian digits', () => {
    expect(formatToman(125_000)).toBe('۱۲٬۵۰۰ تومان');
    expect(formatToman(45)).toBe('۴٫۵ تومان');
    expect(formatToman(-20_000, { signed: true })).toBe('−۲٬۰۰۰ تومان');
    expect(formatToman(20_000, { signed: true, unit: false })).toBe('+۲٬۰۰۰');
    expect(formatToman(null)).toBe('—');
  });

  it('converts typed toman to integer rial', () => {
    expect(tomanToRial(12_500)).toBe(125_000);
    expect(tomanToRial(4.5)).toBe(45);
  });
});

describe('dates (Jalali, Asia/Tehran)', () => {
  it('formats an instant in the Persian calendar on the Tehran clock', () => {
    // 2026-03-20T20:30:00Z = 1405-01-01 00:00 Tehran (Nowruz)
    expect(formatDate('2026-03-20T20:30:00Z')).toBe('۱۴۰۵/۰۱/۰۱');
    expect(formatDateTime('2026-03-20T20:30:00Z')).toContain('۰۰:۰۰');
    expect(formatDate(null)).toBe('—');
  });

  it('formats minutes of day', () => {
    expect(formatMinutesOfDay(480)).toBe('۰۸:۰۰');
    expect(formatMinutesOfDay(1440)).toBe('۲۴:۰۰');
  });
});

describe('phones', () => {
  it('normalizes the usual Iranian forms to 989XXXXXXXXX', () => {
    for (const input of ['09121234567', '+989121234567', '00989121234567', '9121234567', '۰۹۱۲ ۱۲۳ ۴۵۶۷', '0912-123-4567']) {
      expect(normalizeMobile(input)).toBe('989121234567');
    }
    expect(normalizeMobile('02112345678')).toBeNull();
    expect(normalizeMobile('12345')).toBeNull();
  });

  it('displays canonical numbers in the local form', () => {
    expect(formatMobile('989121234567')).toBe('۰۹۱۲ ۱۲۳ ۴۵۶۷');
  });
});
