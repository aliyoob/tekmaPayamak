import { fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { jalaliRangeToInstants, type JalaliDay, type JalaliRange } from '../lib/jalali';
import { JalaliCalendar, JalaliDatePicker } from './jalali-date-picker';
import { UITestProvider } from './providers';

const AZAR_11: JalaliDay = { jy: 1405, jm: 9, jd: 11 };

function Single({ onChange, min }: { onChange: (d: JalaliDay) => void; min?: JalaliDay }) {
  const [v, setV] = useState<JalaliDay | null>(AZAR_11);
  return (
    <JalaliCalendar
      value={v}
      min={min}
      onChange={(d) => {
        setV(d);
        onChange(d);
      }}
    />
  );
}

describe('JalaliCalendar', () => {
  it('shows the month of the value, Saturday first, with Persian digits', () => {
    render(<Single onChange={() => {}} />, { wrapper: UITestProvider });
    expect(screen.getByLabelText('ماه')).toHaveValue('9');
    expect(screen.getByLabelText('سال')).toHaveValue('1405');
    expect(screen.getAllByRole('columnheader')[0]).toHaveAccessibleName('شنبه');
    expect(screen.getByRole('button', { name: /^چهارشنبه ۱۱ آذر ۱۴۰۵/ })).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getAllByRole('button', { name: /آذر ۱۴۰۵/ })).toHaveLength(30);
  });

  it('selects a day by click and moves with the keyboard (← = next day in RTL)', async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    render(
      <div dir="rtl">
        <Single onChange={onChange} />
      </div>,
      { wrapper: UITestProvider },
    );
    await user.click(screen.getByRole('button', { name: /^شنبه ۱۴ آذر/ }));
    expect(onChange).toHaveBeenLastCalledWith({ jy: 1405, jm: 9, jd: 14 });
    const day14 = screen.getByRole('button', { name: /^شنبه ۱۴ آذر/ });
    fireEvent.keyDown(day14, { key: 'ArrowLeft' });
    expect(screen.getByRole('button', { name: /^یکشنبه ۱۵ آذر/ })).toHaveFocus();
    fireEvent.keyDown(screen.getByRole('button', { name: /^یکشنبه ۱۵ آذر/ }), { key: 'ArrowDown' });
    expect(screen.getByRole('button', { name: /^یکشنبه ۲۲ آذر/ })).toHaveFocus();
    fireEvent.keyDown(screen.getByRole('button', { name: /^یکشنبه ۲۲ آذر/ }), { key: 'PageDown' });
    expect(screen.getByLabelText('ماه')).toHaveValue('10');
    expect(screen.getByRole('button', { name: /۲۲ دی ۱۴۰۵/ })).toHaveFocus();
    fireEvent.keyDown(screen.getByRole('button', { name: /۲۲ دی ۱۴۰۵/ }), { key: 'Enter' });
    expect(onChange).toHaveBeenLastCalledWith({ jy: 1405, jm: 10, jd: 22 });
  });

  it('disables days before min', () => {
    render(<Single onChange={() => {}} min={{ jy: 1405, jm: 9, jd: 10 }} />, { wrapper: UITestProvider });
    expect(screen.getByRole('button', { name: /^دوشنبه ۹ آذر/ })).toBeDisabled();
    expect(screen.getByRole('button', { name: /^سه‌شنبه ۱۰ آذر/ })).toBeEnabled();
  });

  it('picks a range in two clicks, in either order', async () => {
    const user = userEvent.setup();
    const ranges: JalaliRange[] = [];
    function Range() {
      const [v, setV] = useState<JalaliRange | null>(null);
      return (
        <JalaliCalendar
          mode="range"
          defaultMonth={{ jy: 1405, jm: 9 }}
          value={v}
          onChange={(r) => {
            setV(r);
            ranges.push(r);
          }}
        />
      );
    }
    render(<Range />, { wrapper: UITestProvider });
    await user.click(screen.getByRole('button', { name: /^.*\s۲۰ آذر/ }));
    await user.click(screen.getByRole('button', { name: /^.*\s۵ آذر/ }));
    expect(ranges.at(-1)).toEqual({ from: { jy: 1405, jm: 9, jd: 5 }, to: { jy: 1405, jm: 9, jd: 20 } });
    expect(jalaliRangeToInstants(ranges.at(-1)!)).toEqual({ from: new Date('2026-11-25T20:30:00Z'), to: new Date('2026-12-11T20:30:00Z') });
  });
});

describe('JalaliDatePicker', () => {
  it('opens the calendar from an input-like button and closes on pick', async () => {
    const user = userEvent.setup();
    function Picker() {
      const [v, setV] = useState<JalaliDay | null>(null);
      return <JalaliDatePicker value={v} onChange={setV} clearable fromYear={1400} toYear={1406} defaultMonth={{ jy: 1405, jm: 9 }} />;
    }
    render(<Picker />, { wrapper: UITestProvider });
    await user.click(screen.getByRole('button', { name: 'انتخاب تاریخ' }));
    await user.click(screen.getByRole('button', { name: /^.*\s۱۲ آذر ۱۴۰۵/ }));
    expect(screen.queryByRole('grid')).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: '۱۲ آذر ۱۴۰۵' })).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'پاک کردن تاریخ' }));
    expect(screen.getByRole('button', { name: 'انتخاب تاریخ' })).toBeInTheDocument();
  });
});
