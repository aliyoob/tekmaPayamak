import { describe, expect, it } from 'vitest';
import { formatRecipientList, parseP2pRows, parseRecipients } from './recipients';

describe('parseRecipients', () => {
  it('accepts new lines, commas, Persian commas, semicolons and spaces', () => {
    const r = parseRecipients('09121234567\n09351112233, 09191234567،09011234567;09901234567 09361234567');
    expect(r.valid).toHaveLength(6);
    expect(r.invalid).toEqual([]);
    expect(r.total).toBe(6);
  });

  it('normalizes Persian digits and international forms', () => {
    const r = parseRecipients('۰۹۱۲۱۲۳۴۵۶۷\n+989351112233\n00989191234567\n9011234567');
    expect(r.valid).toEqual(['989121234567', '989351112233', '989191234567', '989011234567']);
  });

  it('keeps a number written with spaces as one', () => {
    expect(parseRecipients('0912 123 4567\n۰۹۳۵ ۱۱۱ ۲۲۳۳').valid).toEqual(['989121234567', '989351112233']);
  });

  it('dedupes across forms and counts duplicates', () => {
    const r = parseRecipients('09121234567\n989121234567\n+98 912 123 4567\n۰۹۱۲۱۲۳۴۵۶۷');
    expect(r.valid).toEqual(['989121234567']);
    expect(r.duplicates).toBe(3);
  });

  it('lists invalid tokens (landlines, short numbers, words)', () => {
    const r = parseRecipients('02188776655\n0912123\nسلام\n09121234567');
    expect(r.valid).toEqual(['989121234567']);
    expect(r.invalid).toEqual(['02188776655', '0912123', 'سلام']);
  });

  it('returns nothing for blank input', () => {
    expect(parseRecipients('  \n , ')).toEqual({ valid: [], invalid: [], duplicates: 0, total: 0 });
  });

  it('formats a clean list back to local numbers', () => {
    expect(formatRecipientList(['989121234567', '989351112233'])).toBe('09121234567\n09351112233');
  });
});

describe('parseP2pRows', () => {
  it('reads tab- or comma-separated rows pasted from a spreadsheet', () => {
    expect(parseP2pRows('09121234567\tسلام سارا\n۰۹۳۵۱۱۱۲۲۳۳, سفارش شما رسید\nبدون جداکننده')).toEqual([
      { recipient: '09121234567', body: 'سلام سارا' },
      { recipient: '09351112233', body: 'سفارش شما رسید' },
    ]);
  });
});
