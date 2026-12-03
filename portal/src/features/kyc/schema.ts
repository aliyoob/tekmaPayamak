/** Form schemas of the KYC wizard (Persian messages) and their API payloads. */
import { formatJalaliYmd, toJalali, type JalaliDay } from '@tekma/ui/jalali';
import { z } from 'zod';
import type { KycCompanyRequest, KycPersonRequest } from '@/api/generated/model';
import { isValidCompanyId, isValidNationalCode, jalaliAge, normalizeIdDigits } from './national-code';

const digitsField = (check: (v: string, ctx: z.RefinementCtx) => void) =>
  z
    .string()
    .transform((v) => normalizeIdDigits(v))
    .superRefine((v, ctx) => check(v, ctx));

export const nationalCodeField = digitsField((v, ctx) => {
  if (v === '') ctx.addIssue({ code: 'custom', message: 'کد ملی را وارد کنید.' });
  else if (!/^\d{10}$/.test(v)) ctx.addIssue({ code: 'custom', message: 'کد ملی ۱۰ رقم است.' });
  else if (!isValidNationalCode(v)) ctx.addIssue({ code: 'custom', message: 'این کد ملی معتبر نیست؛ رقم‌ها را بررسی کنید.' });
});

export const postalCodeField = digitsField((v, ctx) => {
  if (v === '') ctx.addIssue({ code: 'custom', message: 'کد پستی را وارد کنید.' });
  else if (!/^\d{10}$/.test(v)) ctx.addIssue({ code: 'custom', message: 'کد پستی ۱۰ رقم است.' });
});

/** Birth day: required, in the past, 18+ (Tehran calendar). `today` is injectable for tests. */
export const birthDateField = (today: () => JalaliDay = () => toJalali(new Date())) =>
  z.custom<JalaliDay | null>().superRefine((v, ctx) => {
    if (!v) ctx.addIssue({ code: 'custom', message: 'تاریخ تولد را انتخاب کنید.' });
    else if (jalaliAge(v, today()) < 18) ctx.addIssue({ code: 'custom', message: 'برای احراز باید دست‌کم ۱۸ سال داشته باشید.' });
  });

const consentField = z.boolean().refine((v) => v, 'برای ادامه، رضایت را تأیید کنید.');

export const identitySchema = (today?: () => JalaliDay) =>
  z.object({
    nationalCode: nationalCodeField,
    birthDate: birthDateField(today),
    postalCode: postalCodeField,
    /** The address card of the postal lookup was confirmed by the user. */
    addressConfirmed: z.boolean().refine((v) => v, 'نشانی را تأیید کنید.'),
    consent: consentField,
  });

export type IdentityInput = z.input<ReturnType<typeof identitySchema>>;
export type IdentityValues = z.output<ReturnType<typeof identitySchema>>;

export const identityDefaults: IdentityInput = { nationalCode: '', birthDate: null, postalCode: '', addressConfirmed: false, consent: false };

/** The identity sub-steps and the fields each validates before moving on. */
export const IDENTITY_PARTS = [
  { key: 'person', label: 'مشخصات', fields: ['nationalCode', 'birthDate'] },
  { key: 'address', label: 'نشانی', fields: ['postalCode', 'addressConfirmed'] },
  { key: 'consent', label: 'تأیید', fields: ['consent'] },
] as const;

export function toPersonRequest(v: IdentityValues): KycPersonRequest {
  return { nationalCode: v.nationalCode, birthDate: formatJalaliYmd(v.birthDate!), postalCode: v.postalCode, consent: true };
}

export const companySchema = z.object({
  nationalId: digitsField((v, ctx) => {
    if (v === '') ctx.addIssue({ code: 'custom', message: 'شناسه ملی شرکت را وارد کنید.' });
    else if (!/^\d{11}$/.test(v)) ctx.addIssue({ code: 'custom', message: 'شناسه ملی شرکت ۱۱ رقم است.' });
    else if (!isValidCompanyId(v)) ctx.addIssue({ code: 'custom', message: 'این شناسه ملی معتبر نیست؛ رقم‌ها را بررسی کنید.' });
  }),
  economicCode: digitsField((v, ctx) => {
    if (v !== '' && !/^\d{12}$/.test(v)) ctx.addIssue({ code: 'custom', message: 'کد اقتصادی ۱۲ رقم است.' });
  }),
  consent: consentField,
});

export type CompanyInput = z.input<typeof companySchema>;
export type CompanyValues = z.output<typeof companySchema>;

export function toCompanyRequest(v: CompanyValues): KycCompanyRequest {
  return { nationalId: v.nationalId, ...(v.economicCode ? { economicCode: v.economicCode } : {}), consent: true };
}
