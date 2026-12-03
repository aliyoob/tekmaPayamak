import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { TemplateBody } from './template-body';

describe('TemplateBody', () => {
  it('renders {n} params as chips between the text', () => {
    const { container } = render(<TemplateBody body="{0} عزیز، سفارش {1} ارسال شد" />);
    const chips = screen.getAllByTitle(/متغیر/);
    expect(chips.map((c) => c.textContent)).toEqual(['{0}', '{1}']);
    expect(chips[0]).toHaveAttribute('title', 'متغیر ۱');
    expect(container.textContent).toBe('{0} عزیز، سفارش {1} ارسال شد');
  });
});
