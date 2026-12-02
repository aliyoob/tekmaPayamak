import { describe, expect, it } from 'vitest';
import { niceStep } from './charts';

describe('niceStep', () => {
  it.each([
    [0, 1],
    [3, 1],
    [5, 2],
    [9, 3],
    [100, 25],
    [8160, 2500],
    [37_500, 10_000],
  ])('covers %d in four whole steps of %d', (v, step) => {
    expect(niceStep(v)).toBe(step);
    expect(niceStep(v) * 4).toBeGreaterThanOrEqual(v);
  });
});
