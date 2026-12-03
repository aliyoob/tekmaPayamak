import { isMobile, normalizeMobile } from '@tekma/ui/format';
import { z } from 'zod';

/** An Iranian mobile in any common form (Persian digits ok); the value stays as typed. */
export const mobileField = z
  .string()
  .trim()
  .min(1, 'موبایل را وارد کنید.')
  .refine((v) => isMobile(v), 'شماره موبایل ایران را درست وارد کنید.');

/** A new password; the server's weak_password stays the authority. */
export const newPasswordField = z
  .string()
  .min(8, 'رمز عبور دست‌کم ۸ نویسه باشد.')
  .max(128, 'رمز عبور حداکثر ۱۲۸ نویسه است.')
  .refine((v) => !/^\d+$/.test(v), 'رمز عبور فقط از عدد نباشد.');

export const loginSchema = z.object({
  mobile: mobileField,
  password: z.string().min(1, 'رمز عبور را وارد کنید.'),
  remember: z.boolean(),
});
export type LoginValues = z.infer<typeof loginSchema>;

export const mobileSchema = z.object({ mobile: mobileField });
export type MobileValues = z.infer<typeof mobileSchema>;

export const signupDetailsSchema = z
  .object({
    name: z.string().trim().min(2, 'نام و نام خانوادگی را کامل بنویسید.').max(100, 'نام طولانی است.'),
    password: newPasswordField,
    accountType: z.enum(['individual', 'company']),
    accountName: z.string().trim().max(150, 'نام شرکت طولانی است.'),
    acceptTerms: z.boolean().refine((v) => v, 'برای ساخت حساب، قوانین را بپذیرید.'),
  })
  .superRefine((v, ctx) => {
    if (v.accountType === 'company' && v.accountName.length < 2) {
      ctx.addIssue({ code: 'custom', path: ['accountName'], message: 'نام شرکت را بنویسید.' });
    }
  });
export type SignupDetailsValues = z.infer<typeof signupDetailsSchema>;

export const resetSchema = z.object({ newPassword: newPasswordField });
export type ResetValues = z.infer<typeof resetSchema>;

/** The canonical 989… form for the API (validated before). */
export const canonical = (mobile: string) => normalizeMobile(mobile) ?? mobile;
