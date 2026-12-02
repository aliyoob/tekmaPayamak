import { describe, expect, it } from 'vitest';
import { buildPatch } from './patch';

describe('buildPatch (PATCH = absent / null / value)', () => {
  const values = { name: 'شرکت', note: '', dailyMessageLimit: null as number | null, maxTps: 20, priceListId: 'default', allowedIps: [] as string[] };

  it('sends only dirty fields', () => {
    expect(buildPatch(values, { maxTps: true })).toEqual({ maxTps: 20 });
  });

  it('sends explicit null for a cleared nullable field and skips a cleared non-nullable one', () => {
    expect(buildPatch(values, { note: true, dailyMessageLimit: true, name: false }, { nullable: ['note', 'dailyMessageLimit'] })).toEqual({
      note: null,
      dailyMessageLimit: null,
    });
    expect(buildPatch({ ...values, name: '' }, { name: true })).toEqual({});
  });

  it('applies transforms (e.g. the default price list sentinel → null)', () => {
    expect(
      buildPatch(values, { priceListId: true }, { nullable: ['priceListId'], transform: { priceListId: (v: string) => (v === 'default' ? null : v) } }),
    ).toEqual({ priceListId: null });
  });

  it('keeps an empty array for non-nullable list fields (empty = any IP)', () => {
    expect(buildPatch(values, { allowedIps: true })).toEqual({ allowedIps: [] });
  });
});
