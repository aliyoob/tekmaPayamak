import { describe, expect, it } from 'vitest';
import { fillTemplate, nextParam, paramsProblem, templateParams, templateSegments } from './params';

describe('template params', () => {
  it('splits a body into text and param chips', () => {
    expect(templateSegments('{0} عزیز، سفارش {1} ارسال شد')).toEqual([
      { text: '{0}', param: 0 },
      { text: ' عزیز، سفارش ' },
      { text: '{1}', param: 1 },
      { text: ' ارسال شد' },
    ]);
    expect(templateSegments('بدون متغیر')).toEqual([{ text: 'بدون متغیر' }]);
  });

  it('lists distinct params and the next free one', () => {
    expect(templateParams('{1} {0} {1}')).toEqual([0, 1]);
    expect(nextParam('کد: {0}')).toBe(1);
    expect(nextParam('بدون متغیر')).toBe(0);
  });

  it('requires params from {0} without gaps', () => {
    expect(paramsProblem('{0} و {1}')).toBeNull();
    expect(paramsProblem('بدون متغیر')).toBeNull();
    expect(paramsProblem('{1}')).toMatch('{0}');
    expect(paramsProblem('{0} {2}')).toMatch('{1}');
  });

  it('fills params for previews', () => {
    expect(fillTemplate('کد شما {0} است، {1}', ['۱۲۳۴'])).toBe('کد شما ۱۲۳۴ است، {1}');
  });
});
