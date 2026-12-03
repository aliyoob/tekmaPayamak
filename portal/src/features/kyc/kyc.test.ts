import { describe, expect, it } from 'vitest';
import type { KycState } from '@/api/generated/model';
import { isValidCompanyId, isValidNationalCode, jalaliAge, maskNationalCode, normalizeIdDigits } from './national-code';
import { companySchema, identitySchema, toPersonRequest } from './schema';
import { activePanel, requiredDocTypes, shouldPoll, wizardSteps } from './steps';

describe('national code', () => {
  it.each([
    ['0012345679', true],
    ['1234567891', true],
    ['0045678901', true],
    ['0065432101', true],
    ['0012345678', false], // wrong check digit
    ['1111111111', false], // repeated digits
    ['0000000000', false],
    ['001234567', false],
    ['00123456790', false],
    ['00123a5679', false],
    ['', false],
  ])('%s → %s', (code, ok) => expect(isValidNationalCode(code)).toBe(ok));

  it('accepts Persian digits, spaces and dashes', () => {
    expect(normalizeIdDigits(' ۰۰۱-۲۳۴۵۶۷-۹ ')).toBe('0012345679');
    expect(isValidNationalCode('۰۰۱۲۳۴۵۶۷۹')).toBe(true);
  });

  it('masks all but the first and last two digits', () => {
    expect(maskNationalCode('0012345679')).toBe('00******79');
  });

  it.each([
    ['10100000141', true],
    ['10100000160', true],
    ['10100000137', true],
    ['10100000249', true],
    ['10100000142', false],
    ['10100000000', false],
    ['1010000014', false],
  ])('company id %s → %s', (id, ok) => expect(isValidCompanyId(id)).toBe(ok));

  it('computes the Jalali age on the birthday boundary', () => {
    expect(jalaliAge({ jy: 1387, jm: 9, jd: 12 }, { jy: 1405, jm: 9, jd: 12 })).toBe(18);
    expect(jalaliAge({ jy: 1387, jm: 9, jd: 13 }, { jy: 1405, jm: 9, jd: 12 })).toBe(17);
  });
});

describe('identity form schema', () => {
  const today = () => ({ jy: 1405, jm: 9, jd: 12 });
  const schema = identitySchema(today);
  const valid = { nationalCode: '۰۰۱۲۳۴۵۶۷۹', birthDate: { jy: 1370, jm: 5, jd: 12 }, postalCode: '۱۲۳۴۵۶۷۸۹۰', addressConfirmed: true, consent: true };
  const messageOf = (input: object, field: string) => {
    const r = schema.safeParse({ ...valid, ...input });
    return r.success ? null : (r.error.issues.find((i) => i.path[0] === field)?.message ?? null);
  };

  it('normalizes digits and builds the API request', () => {
    const r = schema.parse(valid);
    expect(toPersonRequest(r)).toEqual({ nationalCode: '0012345679', birthDate: '1370/05/12', postalCode: '1234567890', consent: true });
  });

  it('explains a bad national code in Persian', () => {
    expect(messageOf({ nationalCode: '' }, 'nationalCode')).toBe('کد ملی را وارد کنید.');
    expect(messageOf({ nationalCode: '12345' }, 'nationalCode')).toBe('کد ملی ۱۰ رقم است.');
    expect(messageOf({ nationalCode: '0012345678' }, 'nationalCode')).toMatch('معتبر نیست');
  });

  it('requires a birth date of an adult', () => {
    expect(messageOf({ birthDate: null }, 'birthDate')).toBe('تاریخ تولد را انتخاب کنید.');
    expect(messageOf({ birthDate: { jy: 1390, jm: 1, jd: 1 } }, 'birthDate')).toMatch('۱۸ سال');
  });

  it('requires a 10-digit postal code, the address check and consent', () => {
    expect(messageOf({ postalCode: '12345' }, 'postalCode')).toBe('کد پستی ۱۰ رقم است.');
    expect(messageOf({ addressConfirmed: false }, 'addressConfirmed')).toBe('نشانی را تأیید کنید.');
    expect(messageOf({ consent: false }, 'consent')).toMatch('رضایت');
  });

  it('checks the company id and the optional economic code', () => {
    expect(companySchema.safeParse({ nationalId: '10100000141', economicCode: '', consent: true }).success).toBe(true);
    expect(companySchema.safeParse({ nationalId: '10100000142', economicCode: '', consent: true }).success).toBe(false);
    expect(companySchema.safeParse({ nationalId: '10100000141', economicCode: '123', consent: true }).success).toBe(false);
  });
});

describe('wizard derivation', () => {
  const base: KycState = {
    level: 0,
    status: 'not_submitted',
    accountType: 'individual',
    steps: [
      { key: 'mobile', level: 0, status: 'done' },
      { key: 'identity', level: 1, status: 'current' },
      { key: 'liveness', level: 2, status: 'todo' },
      { key: 'commitment', level: 2, status: 'todo' },
    ],
    person: null,
    company: null,
    address: null,
    rejection: null,
    attemptsLeft: 3,
    commitmentSigned: false,
    livenessPassed: false,
    documents: [],
  };

  it('starts with the identity form and shows the whole path', () => {
    expect(activePanel(base)).toEqual({ kind: 'identity' });
    expect(wizardSteps(base).map((s) => s.key)).toEqual(['mobile', 'identity', 'liveness', 'commitment']);
    expect(wizardSteps({ ...base, level: 1 }).map((s) => s.key)).toEqual(['identity', 'liveness', 'commitment']);
    expect(shouldPoll(base)).toBe(false);
  });

  it('polls while the inquiries run', () => {
    const s: KycState = { ...base, status: 'checking', steps: base.steps.map((x) => (x.key === 'identity' ? { ...x, status: 'waiting' } : x)) };
    expect(activePanel(s)).toEqual({ kind: 'checking' });
    expect(shouldPoll(s)).toBe(true);
  });

  it('shows the rejection with its reason', () => {
    const s: KycState = {
      ...base,
      status: 'rejected',
      rejection: 'deceased',
      steps: base.steps.map((x) => (x.key === 'identity' ? { ...x, status: 'failed', reason: 'deceased' } : x)),
    };
    expect(activePanel(s)).toEqual({ kind: 'identity-rejected', reason: 'deceased' });
  });

  it('asks a company without a signatory match for the gazette and letter', () => {
    const s: KycState = {
      ...base,
      level: 1,
      accountType: 'company',
      livenessPassed: true,
      company: { nationalId: '10100000137', name: 'x', registrationNumber: '1', status: 'active', signatoryMatch: false },
    };
    expect(requiredDocTypes(s, 2)).toEqual(['official_gazette', 'letterhead_introduction']);
    expect(requiredDocTypes({ ...s, livenessPassed: false }, 2)).toEqual(['national_card', 'selfie', 'official_gazette', 'letterhead_introduction']);
  });
});
