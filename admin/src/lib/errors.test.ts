import { describe, expect, it, vi } from 'vitest';
import { ApiError } from '@/api/fetcher';
import { applyFieldErrors, errorMessage } from './errors';

const problem = (status: number, code: string, extra: object = {}) =>
  new ApiError(status, { type: `https://docs.tekmapayamak.ir/errors/${code}`, title: 'x', status, code, ...extra });

describe('errorMessage', () => {
  it('maps stable codes to Persian', () => {
    expect(errorMessage(problem(409, 'four_eyes_violation'))).toContain('چهارچشم');
    expect(errorMessage(problem(401, 'invalid_credentials'))).toBe('نام کاربری یا رمز عبور نادرست است.');
    expect(errorMessage(problem(409, 'kyc_required'))).toContain('KYC');
  });

  it('names the missing permission on 403 forbidden', () => {
    expect(errorMessage(problem(403, 'forbidden', { detail: 'missing permission wallet.topup.approve' }))).toBe('شما مجوز «تأیید شارژ دستی» را ندارید.');
  });

  it('adds Retry-After to rate limits', () => {
    const e = new ApiError(429, { type: '', title: '', status: 429, code: 'too_many_attempts' }, 60);
    expect(errorMessage(e)).toContain('۶۰ ثانیه');
  });

  it('falls back for unknown codes and network failures', () => {
    expect(errorMessage(problem(418, 'teapot'))).toContain('teapot');
    expect(errorMessage(new ApiError(0, null))).toContain('ارتباط با سرور');
    expect(errorMessage(problem(503, 'unavailable'))).toContain('خطای داخلی');
  });
});

describe('applyFieldErrors', () => {
  it('puts server field errors on form fields and returns the rest', () => {
    const setError = vi.fn();
    const err = problem(422, 'validation_failed', {
      errors: [
        { field: 'contactMobile', code: 'invalid_mobile', message: 'invalid mobile' },
        { field: 'config.port', code: 'out_of_range', message: '1..65535' },
        { field: 'alertMobiles.1', code: 'invalid_mobile', message: 'bad' },
      ],
    });
    const rest = applyFieldErrors(err, setError, { fields: ['contactMobile', 'mobiles'], fieldMap: { 'alertMobiles.1': 'mobiles' } });
    expect(setError).toHaveBeenCalledWith('contactMobile', { type: 'server', message: 'شماره موبایل نامعتبر است.' });
    expect(setError).toHaveBeenCalledWith('mobiles', expect.objectContaining({ type: 'server' }));
    expect(rest).toEqual([{ field: 'config.port', code: 'out_of_range', message: '1..65535' }]);
  });
});
