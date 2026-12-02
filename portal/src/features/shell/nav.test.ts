import { ROLE_PERMISSIONS } from '@/mocks/http';
import { activeHref, visibleNav } from './nav';

const labels = (role: keyof typeof ROLE_PERMISSIONS) =>
  visibleNav(ROLE_PERMISSIONS[role])
    .flat()
    .map((e) => e.label);

describe('nav', () => {
  it('shows everything to owners', () => {
    expect(labels('owner')).toEqual([
      'پیشخوان',
      'ارسال پیامک',
      'گزارش‌ها',
      'الگوها',
      'دفترچه تلفن',
      'خطوط',
      'کیف پول',
      'احراز هویت',
      'توسعه‌دهندگان',
      'تیم',
      'پشتیبانی',
      'تنظیمات',
    ]);
  });
  it('hides what a role cannot use', () => {
    expect(labels('finance')).toEqual(['پیشخوان', 'گزارش‌ها', 'الگوها', 'خطوط', 'کیف پول', 'تیم', 'پشتیبانی', 'تنظیمات']);
    expect(labels('developer')).not.toContain('کیف پول');
    expect(labels('developer')).toContain('توسعه‌دهندگان');
    expect(labels('viewer')).not.toContain('ارسال پیامک');
  });
  it('highlights the section of nested pages', () => {
    expect(activeHref('/')).toBe('/');
    expect(activeHref('/wallet/payments/abc/return')).toBe('/wallet');
    expect(activeHref('/messages')).toBe('/messages');
    expect(activeHref('/unknown')).toBeNull();
  });
});
