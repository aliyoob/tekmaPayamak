import { describe, expect, it } from 'vitest';
import { detectEncoding, fillPlaceholders, hasLink, hasOptOut, placeholdersIn, smsInfo } from './sms';

describe('smsInfo', () => {
  it.each([
    ['', 'gsm7', 0, 0],
    ['Hello', 'gsm7', 5, 1],
    ['a'.repeat(160), 'gsm7', 160, 1],
    ['a'.repeat(161), 'gsm7', 161, 2],
    ['a'.repeat(306), 'gsm7', 306, 2],
    ['a'.repeat(307), 'gsm7', 307, 3],
    ['سلام', 'ucs2', 4, 1],
    ['س'.repeat(70), 'ucs2', 70, 1],
    ['س'.repeat(71), 'ucs2', 71, 2],
    ['س'.repeat(134), 'ucs2', 134, 2],
    ['س'.repeat(135), 'ucs2', 135, 3],
  ] as const)('%#: %s chars → %s, %i units, %i parts', (body, encoding, units, parts) => {
    const info = smsInfo(body);
    expect(info.encoding).toBe(encoding);
    expect(info.units).toBe(units);
    expect(info.parts).toBe(parts);
  });

  it('counts GSM-7 extension characters as two septets and never splits them', () => {
    expect(smsInfo('{}').units).toBe(4);
    // 152 septets + an extension char (2) does not fit the 153 of part one.
    const info = smsInfo(`${'a'.repeat(152)}€${'a'.repeat(10)}`);
    expect(info.units).toBe(164);
    expect(info.parts).toBe(2);
  });

  it('a single Persian letter or emoji forces UCS-2', () => {
    expect(detectEncoding('Code: 1234 ت')).toBe('ucs2');
    expect(smsInfo('ok 👍').units).toBe(5);
  });

  it('reports what is left in the current part', () => {
    expect(smsInfo('سلام').remaining).toBe(66);
    expect(smsInfo('س'.repeat(71)).remaining).toBe(63);
    expect(smsInfo('').remaining).toBe(160);
  });

  it('flags bodies over 10 parts', () => {
    expect(smsInfo('س'.repeat(670)).tooLong).toBe(false);
    expect(smsInfo('س'.repeat(671)).tooLong).toBe(true);
  });
});

describe('content hints', () => {
  it('finds links and opt-out text', () => {
    expect(hasLink('تخفیف narenj.shop/yalda')).toBe(true);
    expect(hasLink('https://x.y')).toBe(true);
    expect(hasLink('سلام دوست من')).toBe(false);
    expect(hasOptOut('حراج! لغو۱۱')).toBe(true);
    expect(hasOptOut('لغو 11')).toBe(true);
    expect(hasOptOut('حراج!')).toBe(false);
  });

  it('lists and fills placeholders', () => {
    expect(placeholdersIn('{name} عزیز، {city} {name}')).toEqual(['name', 'city']);
    expect(fillPlaceholders('{name} عزیز از {city} {x}', { name: 'سارا', city: 'تهران' })).toBe('سارا عزیز از تهران {x}');
  });
});
