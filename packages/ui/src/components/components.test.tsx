import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Wallet } from 'lucide-react';
import { useState } from 'react';
import { Banner } from './banner';
import { KpiCard } from './kpi-card';
import { OtpInput } from './otp-input';
import { passwordStrength } from './password-field';
import { UITestProvider } from './providers';
import { Stepper } from './stepper';

const wrap = (ui: React.ReactElement) => render(<UITestProvider>{ui}</UITestProvider>);

describe('KpiCard', () => {
  it('shows the value, unit and a green chip when rising', () => {
    wrap(<KpiCard title="پیامک‌های امروز" value="۱٬۲۰۰" unit="پیامک" icon={<Wallet />} comparison={{ current: 1200, previous: 1000 }} />);
    const card = screen.getByRole('heading', { name: 'پیامک‌های امروز' }).closest('section')!;
    expect(within(card).getByText('۱٬۲۰۰')).toBeInTheDocument();
    expect(within(card).getByText('پیامک')).toBeInTheDocument();
    expect(within(card).getByText(/دیروز/)).toHaveTextContent('دیروز ۱٬۰۰۰');
    const chip = within(card).getByText('۲۰٪').closest('span[class*="rounded-lg"]')!;
    expect(chip.className).toContain('text-tone-green');
    expect(chip).toHaveTextContent('افزایش');
  });

  it('treats a rising cost as bad news when goodDirection is down', () => {
    wrap(<KpiCard title="هزینه امروز" value="۵۰" icon={<Wallet />} comparison={{ current: 150, previous: 100, goodDirection: 'down' }} />);
    expect(screen.getByText('۵۰٪').closest('span[class*="rounded-lg"]')!.className).toContain('text-tone-rose');
  });

  it('shows «-» without a previous value and skeletons while loading', () => {
    const { rerender } = wrap(<KpiCard title="نرخ تحویل" value="—" icon={<Wallet />} comparison={{ current: 5, previous: 0 }} />);
    expect(screen.getByLabelText('بدون تغییر')).toHaveTextContent('-');
    rerender(
      <UITestProvider>
        <KpiCard title="نرخ تحویل" value="۹۶٪" icon={<Wallet />} loading comparison={{ current: 5, previous: 0 }} />
      </UITestProvider>,
    );
    expect(screen.queryByText('۹۶٪')).not.toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'نرخ تحویل' }).closest('section')).toHaveAttribute('aria-busy', 'true');
  });

  it('renders a footer link', () => {
    wrap(<KpiCard title="موجودی" value="۱۰" icon={<Wallet />} link={{ href: '/wallet', label: 'افزایش موجودی' }} />);
    expect(screen.getByRole('link', { name: 'افزایش موجودی' })).toHaveAttribute('href', '/wallet');
  });
});

describe('Banner', () => {
  beforeEach(() => window.sessionStorage.clear());

  it('renders the text, the action link and the tone', () => {
    wrap(
      <Banner tone="warning" action={{ label: 'تکمیل احراز', href: '/kyc' }}>
        احراز هویت ناقص است.
      </Banner>,
    );
    const banner = screen.getByRole('alert');
    expect(banner).toHaveAttribute('data-tone', 'warning');
    expect(banner).toHaveTextContent('احراز هویت ناقص است.');
    expect(within(banner).getByRole('link', { name: 'تکمیل احراز' })).toHaveAttribute('href', '/kyc');
  });

  it('is dismissed for the session when it has a dismissKey', async () => {
    const user = userEvent.setup();
    const { unmount } = wrap(
      <Banner tone="info" dismissible dismissKey="email">
        ایمیل شما تأیید نشده است.
      </Banner>,
    );
    await user.click(screen.getByRole('button', { name: 'بستن' }));
    expect(screen.queryByRole('status')).not.toBeInTheDocument();
    unmount();
    wrap(
      <Banner tone="info" dismissible dismissKey="email">
        ایمیل شما تأیید نشده است.
      </Banner>,
    );
    expect(screen.queryByRole('status')).not.toBeInTheDocument();
  });
});

describe('OtpInput', () => {
  function Harness({ onComplete, length = 5 }: { onComplete: (v: string) => void; length?: number }) {
    const [v, setV] = useState('');
    return <OtpInput length={length} value={v} onChange={setV} onComplete={onComplete} aria-label="کد تأیید" />;
  }

  it('accepts typed digits, ignores letters and completes once', async () => {
    const user = userEvent.setup();
    const done = vi.fn();
    wrap(<Harness onComplete={done} />);
    const input = screen.getByLabelText('کد تأیید');
    await user.type(input, '12a34');
    expect(input).toHaveValue('1234');
    expect(done).not.toHaveBeenCalled();
    await user.type(input, '5');
    expect(done).toHaveBeenCalledTimes(1);
    expect(done).toHaveBeenCalledWith('12345');
    await user.type(input, '9');
    expect(input).toHaveValue('12345');
    expect(done).toHaveBeenCalledTimes(1);
  });

  it('takes a pasted code with Persian digits', async () => {
    const user = userEvent.setup();
    const done = vi.fn();
    wrap(<Harness onComplete={done} length={6} />);
    const input = screen.getByLabelText('کد تأیید');
    await user.click(input);
    await user.paste('۱۲۳ ۴۵۶');
    expect(input).toHaveValue('123456');
    expect(done).toHaveBeenCalledWith('123456');
  });

  it('goes back with Backspace', async () => {
    const user = userEvent.setup();
    wrap(<Harness onComplete={() => {}} />);
    const input = screen.getByLabelText('کد تأیید');
    await user.type(input, '123{Backspace}');
    expect(input).toHaveValue('12');
  });
});

describe('Stepper', () => {
  it('marks done, current and upcoming steps', () => {
    wrap(
      <Stepper
        current={1}
        steps={[
          { key: 'a', label: 'موبایل' },
          { key: 'b', label: 'کد' },
          { key: 'c', label: 'مشخصات' },
        ]}
      />,
    );
    const items = screen.getAllByRole('listitem');
    expect(items[1]).toHaveAttribute('aria-current', 'step');
    expect(items[2]).toHaveTextContent('۳');
  });
});

describe('passwordStrength', () => {
  it('scores length and variety', () => {
    expect(passwordStrength('').score).toBe(0);
    expect(passwordStrength('12345678').score).toBe(1);
    expect(passwordStrength('abcdefgh').score).toBe(1);
    expect(passwordStrength('abcd1234').score).toBe(2);
    expect(passwordStrength('Abcd1234!').score).toBe(3);
    expect(passwordStrength('Abcd1234!xyz-Q').score).toBe(4);
  });
});
