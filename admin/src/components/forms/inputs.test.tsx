import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { TomanInput } from './inputs';

function Harness({ onValue }: { onValue: (v: number | null) => void }) {
  const [v, setV] = useState<number | null>(null);
  return (
    <TomanInput
      id="amount"
      value={v}
      onChange={(n) => {
        setV(n);
        onValue(n);
      }}
    />
  );
}

describe('TomanInput', () => {
  it('turns typed toman (Persian digits) into integer rial', async () => {
    const user = userEvent.setup();
    const onValue = vi.fn();
    render(<Harness onValue={onValue} />);
    await user.type(screen.getByRole('textbox'), '۱۲۵۰۰٫۵');
    expect(onValue).toHaveBeenLastCalledWith(125_005);
    expect(screen.getByText('معادل ۱۲۵٬۰۰۵ ریال')).toBeInTheDocument();
    await user.clear(screen.getByRole('textbox'));
    expect(onValue).toHaveBeenLastCalledWith(null);
  });

  it('rejects negative amounts unless allowed', async () => {
    const user = userEvent.setup();
    const onValue = vi.fn();
    render(<Harness onValue={onValue} />);
    await user.type(screen.getByRole('textbox'), '-5');
    expect(onValue).toHaveBeenLastCalledWith(null);
  });
});
