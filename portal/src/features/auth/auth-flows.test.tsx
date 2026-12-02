import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { db, DEMO, DEMO_PASSWORD } from '@/mocks/db';
import { mockRouter } from '@/test/router';
import { renderWithProviders } from '@/test/utils';
import { LoginFlow } from './login-flow';
import { SignupWizard } from './signup-wizard';

// The demo-user hint is lazy-loaded with next/dynamic; not needed here.
vi.mock('next/dynamic', () => ({ default: () => () => null }));

describe('login (mock mode)', () => {
  it('logs in with mobile and password and goes to next', async () => {
    const user = userEvent.setup();
    renderWithProviders(<LoginFlow next="/wallet" />);
    await user.type(screen.getByLabelText('موبایل'), DEMO.owner.local);
    await user.type(screen.getByLabelText('رمز عبور'), DEMO_PASSWORD);
    await user.click(screen.getByRole('button', { name: 'ورود' }));
    await waitFor(() => expect(mockRouter.replace).toHaveBeenCalledWith('/wallet'));
  });

  it('shows a Persian error for a wrong password and keeps the input', async () => {
    const user = userEvent.setup();
    renderWithProviders(<LoginFlow next="/" />);
    await user.type(screen.getByLabelText('موبایل'), DEMO.owner.local);
    await user.type(screen.getByLabelText('رمز عبور'), 'wrong-password');
    await user.click(screen.getByRole('button', { name: 'ورود' }));
    expect(await screen.findByText('موبایل یا رمز عبور نادرست است.')).toBeInTheDocument();
    expect(screen.getByLabelText('موبایل')).toHaveValue(DEMO.owner.local);
    expect(mockRouter.replace).not.toHaveBeenCalled();
  });

  it('validates the mobile before calling the API', async () => {
    const user = userEvent.setup();
    renderWithProviders(<LoginFlow next="/" />);
    await user.type(screen.getByLabelText('موبایل'), '0212345');
    await user.type(screen.getByLabelText('رمز عبور'), 'x');
    await user.click(screen.getByRole('button', { name: 'ورود' }));
    expect(await screen.findByText('شماره موبایل ایران را درست وارد کنید.')).toBeInTheDocument();
  });

  it('logs in with a one-time code', async () => {
    const user = userEvent.setup();
    renderWithProviders(<LoginFlow next="/" />);
    await user.click(screen.getByRole('button', { name: 'ورود با کد یکبارمصرف' }));
    await user.type(screen.getByLabelText('موبایل'), '۰۹۱۲۱۲۳۴۵۶۷');
    await user.click(screen.getByRole('button', { name: 'ارسال کد' }));
    expect(await screen.findByText('۰۹۱۲***۴۵۶۷')).toBeInTheDocument();
    expect(screen.getByText(/ارسال دوباره تا/)).toBeInTheDocument();
    await user.type(screen.getByLabelText('کد تأیید'), '00000');
    expect(await screen.findByText('کد واردشده درست نیست.')).toBeInTheDocument();
    await user.type(screen.getByLabelText('کد تأیید'), '24680');
    await waitFor(() => expect(mockRouter.replace).toHaveBeenCalledWith('/'));
  });

  it('asks for the authenticator code when two-step verification is on', async () => {
    const user = userEvent.setup();
    renderWithProviders(<LoginFlow next="/" />);
    await user.type(screen.getByLabelText('موبایل'), DEMO.totp.local);
    await user.type(screen.getByLabelText('رمز عبور'), DEMO_PASSWORD);
    await user.click(screen.getByRole('button', { name: 'ورود' }));
    expect(await screen.findByRole('heading', { name: 'تأیید دومرحله‌ای' })).toBeInTheDocument();
    await user.type(screen.getByLabelText('کد برنامه احراز هویت'), '000000');
    expect(await screen.findByText('کد واردشده درست نیست.')).toBeInTheDocument();
    await user.type(screen.getByLabelText('کد برنامه احراز هویت'), '135790');
    await waitFor(() => expect(mockRouter.replace).toHaveBeenCalledWith('/'));
  });
});

describe('signup (mock mode)', () => {
  it('creates a company account in three steps', async () => {
    const user = userEvent.setup();
    renderWithProviders(<SignupWizard />);
    await user.type(screen.getByLabelText('موبایل'), '09125550033');
    await user.click(screen.getByRole('button', { name: 'دریافت کد' }));
    await user.type(await screen.findByLabelText('کد تأیید'), '12345');
    // The code auto-submits into the last step.
    await user.type(await screen.findByLabelText('نام و نام خانوادگی'), 'نگار کاظمی');
    await user.type(screen.getByLabelText('رمز عبور'), 'Narenj#2026');
    await user.click(screen.getByRole('radio', { name: /حقوقی/ }));
    await user.type(await screen.findByLabelText('نام شرکت'), 'گل‌فروشی یاس');
    await user.click(screen.getByRole('button', { name: 'ساخت حساب' }));
    expect(await screen.findByText('برای ساخت حساب، قوانین را بپذیرید.')).toBeInTheDocument();
    await user.click(screen.getByRole('checkbox', { name: /قوانین و مقررات/ }));
    await user.click(screen.getByRole('button', { name: 'ساخت حساب' }));
    await waitFor(() => expect(mockRouter.replace).toHaveBeenCalledWith('/'));
    const created = db.users.find((u) => u.mobile === '989125550033');
    expect(created?.name).toBe('نگار کاظمی');
    const account = db.accounts.find((a) => db.memberships.some((m) => m.userId === created?.id && m.accountId === a.id && m.role === 'owner'));
    expect(account).toMatchObject({ name: 'گل‌فروشی یاس', type: 'company', kycLevel: 0 });
  });

  it('sends a wrong code back to the code step', async () => {
    const user = userEvent.setup();
    renderWithProviders(<SignupWizard />);
    await user.type(screen.getByLabelText('موبایل'), '09125550044');
    await user.click(screen.getByRole('button', { name: 'دریافت کد' }));
    await user.type(await screen.findByLabelText('کد تأیید'), '00000');
    await user.type(await screen.findByLabelText('نام و نام خانوادگی'), 'علی');
    await user.type(screen.getByLabelText('رمز عبور'), 'Narenj#2026');
    await user.click(screen.getByRole('checkbox', { name: /قوانین و مقررات/ }));
    await user.click(screen.getByRole('button', { name: 'ساخت حساب' }));
    expect(await screen.findByText('کد واردشده درست نیست.')).toBeInTheDocument();
    expect(screen.getByLabelText('کد تأیید')).toBeInTheDocument();
  });
});
