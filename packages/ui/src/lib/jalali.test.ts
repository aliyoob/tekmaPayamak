import {
  addJalaliDays,
  formatJalaliYmd,
  gregorianToJalali,
  isJalaliLeapYear,
  jalaliMonthLength,
  jalaliToDate,
  jalaliToGregorian,
  jalaliWeekday,
  parseJalali,
  toJalali,
} from './jalali';

const intlJalali = new Intl.DateTimeFormat('en-US-u-ca-persian-nu-latn', { timeZone: 'UTC', year: 'numeric', month: 'numeric', day: 'numeric' });

function viaIntl(d: Date) {
  const parts = Object.fromEntries(intlJalali.formatToParts(d).map((p) => [p.type, p.value]));
  return { jy: parseInt(parts.year!, 10), jm: Number(parts.month), jd: Number(parts.day) };
}

describe('jalali conversion', () => {
  it('matches known dates', () => {
    expect(gregorianToJalali(2026, 3, 21)).toEqual({ jy: 1405, jm: 1, jd: 1 });
    expect(gregorianToJalali(2026, 12, 2)).toEqual({ jy: 1405, jm: 9, jd: 11 });
    expect(jalaliToGregorian(1405, 9, 11)).toEqual({ gy: 2026, gm: 12, gd: 2 });
    expect(jalaliToGregorian(1403, 12, 30)).toEqual({ gy: 2025, gm: 3, gd: 20 });
  });

  it('agrees with Intl over ten years, both ways', () => {
    const start = Date.UTC(2020, 0, 1);
    for (let day = 0; day < 3653; day += 1) {
      const d = new Date(start + day * 86_400_000);
      const expected = viaIntl(d);
      expect(gregorianToJalali(d.getUTCFullYear(), d.getUTCMonth() + 1, d.getUTCDate())).toEqual(expected);
      expect(jalaliToGregorian(expected.jy, expected.jm, expected.jd)).toEqual({ gy: d.getUTCFullYear(), gm: d.getUTCMonth() + 1, gd: d.getUTCDate() });
    }
  });

  it('knows leap years and month lengths', () => {
    expect(isJalaliLeapYear(1403)).toBe(true);
    expect(isJalaliLeapYear(1404)).toBe(false);
    expect(jalaliMonthLength(1403, 12)).toBe(30);
    expect(jalaliMonthLength(1404, 12)).toBe(29);
    expect(jalaliMonthLength(1405, 1)).toBe(31);
    expect(jalaliMonthLength(1405, 7)).toBe(30);
  });

  it('adds days across months and years', () => {
    expect(addJalaliDays({ jy: 1404, jm: 12, jd: 29 }, 1)).toEqual({ jy: 1405, jm: 1, jd: 1 });
    expect(addJalaliDays({ jy: 1405, jm: 9, jd: 11 }, -11)).toEqual({ jy: 1405, jm: 8, jd: 30 });
  });

  it('gives the Iranian weekday (0 = Saturday)', () => {
    // 2026-12-02 is a Wednesday (چهارشنبه = 4).
    expect(jalaliWeekday({ jy: 1405, jm: 9, jd: 11 })).toBe(4);
    expect(jalaliWeekday({ jy: 1405, jm: 9, jd: 8 })).toBe(1);
  });
});

describe('tehran instants', () => {
  it('reads the Jalali day in Tehran', () => {
    expect(toJalali(new Date('2026-12-02T20:29:00Z'))).toEqual({ jy: 1405, jm: 9, jd: 11 });
    expect(toJalali(new Date('2026-12-02T20:31:00Z'))).toEqual({ jy: 1405, jm: 9, jd: 12 });
  });
  it('builds the instant a Tehran day starts', () => {
    expect(jalaliToDate({ jy: 1405, jm: 9, jd: 11 }).toISOString()).toBe('2026-12-01T20:30:00.000Z');
    expect(jalaliToDate({ jy: 1405, jm: 9, jd: 11 }, 14, 30).toISOString()).toBe('2026-12-02T11:00:00.000Z');
  });
});

describe('parse and format', () => {
  it('parses Persian or Latin digits and rejects impossible dates', () => {
    expect(parseJalali('۱۴۰۵/۰۹/۱۱')).toEqual({ jy: 1405, jm: 9, jd: 11 });
    expect(parseJalali('1405-9-1')).toEqual({ jy: 1405, jm: 9, jd: 1 });
    expect(parseJalali('1404/12/30')).toBeNull();
    expect(parseJalali('1405/13/01')).toBeNull();
    expect(parseJalali('2026/12/02')).toBeNull();
    expect(parseJalali('hello')).toBeNull();
  });
  it('formats the API form', () => {
    expect(formatJalaliYmd({ jy: 1405, jm: 9, jd: 1 })).toBe('1405/09/01');
  });
});
