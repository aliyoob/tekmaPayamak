import {
  delta,
  formatCompactNumber,
  formatCountdown,
  formatDate,
  formatDateTime,
  formatDayMonth,
  formatIsoDay,
  formatMobile,
  formatNumber,
  formatPercent,
  formatRelative,
  formatTime,
  formatToman,
  initials,
  maskMobile,
  normalizeMobile,
  parseLocalizedNumber,
  toEnglishDigits,
  toPersianDigits,
  tomanToRial,
} from './format';

describe('digits', () => {
  it('converts both ways', () => {
    expect(toPersianDigits('09121234567')).toBe('۰۹۱۲۱۲۳۴۵۶۷');
    expect(toPersianDigits(1405)).toBe('۱۴۰۵');
    expect(toEnglishDigits('۰۹۱۲-٣٤٥')).toBe('0912-345');
    expect(toEnglishDigits('۱۲٬۵۰۰٫۵')).toBe('12,500.5');
  });
  it('parses localized numbers', () => {
    expect(parseLocalizedNumber('۱۲٬۵۰۰')).toBe(12500);
    expect(parseLocalizedNumber(' 1,250.5 ')).toBe(1250.5);
    expect(parseLocalizedNumber('−۲۰')).toBe(-20);
    expect(parseLocalizedNumber('abc')).toBeNull();
    expect(parseLocalizedNumber('')).toBeNull();
  });
});

describe('numbers', () => {
  it('formats with Persian digits and separators', () => {
    expect(formatNumber(12500)).toBe('۱۲٬۵۰۰');
    expect(formatNumber(null)).toBe('—');
    expect(formatPercent(0.964)).toBe('۹۶٫۴٪');
    expect(formatPercent(null)).toBe('—');
    expect(formatCompactNumber(1_250_000)).toMatch(/^۱٫۳\s?میلیون$/);
  });
  it('computes deltas for comparison chips', () => {
    expect(delta(120, 100)).toEqual({ trend: 'up', diff: 20, percent: 0.2 });
    expect(delta(80, 100).trend).toBe('down');
    expect(delta(5, 0)).toEqual({ trend: 'up', diff: 5, percent: null });
    expect(delta(0, 0).trend).toBe('flat');
  });
});

describe('money', () => {
  it('shows toman from rial', () => {
    expect(formatToman(125000)).toBe('۱۲٬۵۰۰ تومان');
    expect(formatToman(125000, { unit: false })).toBe('۱۲٬۵۰۰');
    expect(formatToman(-5000)).toBe('−۵۰۰ تومان');
    expect(formatToman(5000, { signed: true })).toBe('+۵۰۰ تومان');
    expect(formatToman(15)).toBe('۱٫۵ تومان');
    expect(formatToman(undefined)).toBe('—');
  });
  it('turns typed toman into integer rial', () => {
    expect(tomanToRial(12500)).toBe(125000);
    expect(tomanToRial(1.55)).toBe(16);
  });
});

describe('dates (Asia/Tehran, Jalali)', () => {
  const instant = '2026-12-02T10:30:00Z'; // 14:00 in Tehran, 11 Azar 1405

  it('formats in Tehran whatever the host zone is', () => {
    expect(formatDate(instant)).toBe('۱۴۰۵/۰۹/۱۱');
    expect(formatDateTime(instant)).toContain('۱۴:۰۰');
    expect(formatTime(instant)).toBe('۱۴:۰۰');
    expect(formatDayMonth(instant)).toBe('۱۱ آذر');
    // 22:00 UTC is already the next day in Tehran.
    expect(formatDate('2026-12-02T22:00:00Z')).toBe('۱۴۰۵/۰۹/۱۲');
  });
  it('labels API calendar days without shifting them', () => {
    expect(formatIsoDay('2026-12-02')).toBe('۱۱ آذر');
    expect(formatIsoDay('2026-03-21', { year: true })).toBe('۱ فروردین ۱۴۰۵');
    expect(formatIsoDay('nope')).toBe('—');
  });
  it('says how long ago', () => {
    const now = new Date(instant);
    expect(formatRelative(new Date(now.getTime() - 10_000), now)).toBe('لحظاتی پیش');
    expect(formatRelative(new Date(now.getTime() - 5 * 60_000), now)).toBe('۵ دقیقه پیش');
    expect(formatRelative(new Date(now.getTime() - 2 * 86_400_000), now)).toBe('پریروز');
    expect(formatRelative(null)).toBe('—');
  });
  it('formats countdowns', () => {
    expect(formatCountdown(119)).toBe('۰۱:۵۹');
    expect(formatCountdown(-3)).toBe('۰۰:۰۰');
  });
});

describe('mobiles', () => {
  it('normalizes the usual forms', () => {
    for (const v of ['09121234567', '+989121234567', '00989121234567', '9121234567', '۰۹۱۲ ۱۲۳ ۴۵۶۷', '0912-123-4567']) {
      expect(normalizeMobile(v)).toBe('989121234567');
    }
    expect(normalizeMobile('02112345678')).toBeNull();
    expect(normalizeMobile('0912123456')).toBeNull();
    expect(normalizeMobile(undefined)).toBeNull();
  });
  it('formats and masks', () => {
    expect(formatMobile('989121234567')).toBe('۰۹۱۲ ۱۲۳ ۴۵۶۷');
    expect(maskMobile('989121234567')).toBe('۰۹۱۲•••۴۵۶۷');
    expect(maskMobile('02188776655')).toBe('۰۲۱۸•••۶۶۵۵');
    expect(maskMobile('123')).toBe('•••');
  });
});

describe('initials', () => {
  it('takes the first letters of the first and last words', () => {
    expect(initials('سارا محمدی')).toBe('سم');
    expect(initials('  نارنج ')).toBe('ن');
    expect(initials('')).toBe('؟');
  });
});
