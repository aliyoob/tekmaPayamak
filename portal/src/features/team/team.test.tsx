import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import type { Member } from '@/api/generated/model';
import { DEMO } from '@/mocks/db';
import { ROLE_PERMISSIONS } from '@/mocks/http';
import { renderWithProviders } from '@/test/utils';
import { memberActions } from './rules';
import { TeamPage } from './team-page';

const member = (over: Partial<Member>): Member => ({
  userId: 'u',
  name: 'x',
  mobile: '989121111111',
  role: 'sender',
  joinedAt: '2026-01-01T00:00:00Z',
  isYou: false,
  ...over,
});

describe('team owner rules', () => {
  const owner = ROLE_PERMISSIONS.owner;
  it('never lets anyone change or remove the owner', () => {
    const a = memberActions(member({ role: 'owner' }), owner);
    expect(a).toMatchObject({ canChangeRole: false, canRemove: false });
    expect(a.roleReason).toMatch('مالک');
  });

  it('does not let members change their own role or remove themselves', () => {
    const a = memberActions(member({ role: 'admin', isYou: true }), ROLE_PERMISSIONS.admin);
    expect(a).toMatchObject({ canChangeRole: false, canRemove: false });
    expect(a.roleReason).toMatch('خودتان');
  });

  it('lets owners and admins manage the other members', () => {
    expect(memberActions(member({ role: 'viewer' }), owner)).toMatchObject({ canChangeRole: true, canRemove: true });
    expect(memberActions(member({ role: 'finance' }), ROLE_PERMISSIONS.admin)).toMatchObject({ canChangeRole: true, canRemove: true });
  });

  it('keeps roles without team.manage read-only', () => {
    const a = memberActions(member({ role: 'viewer' }), ROLE_PERMISSIONS.finance);
    expect(a).toMatchObject({ canChangeRole: false, canRemove: false });
  });
});

describe('/team', () => {
  it('shows the owner as a fixed badge and other roles as selects', async () => {
    renderWithProviders(<TeamPage />, { as: DEMO.owner.mobile });
    const ownerRow = (await screen.findByText('سارا محمدی')).closest('li')!;
    expect(within(ownerRow).getByText('شما')).toBeInTheDocument();
    expect(within(ownerRow).queryByRole('combobox')).toBeNull();
    expect(within(ownerRow).getByRole('button', { name: /حذف/ })).toBeDisabled();
    expect(screen.getByRole('combobox', { name: 'نقش رضا احمدی' })).toBeInTheDocument();
    expect(await screen.findByText('دعوت‌های در انتظار')).toBeInTheDocument();
  });

  it('explains an invitation to an existing member on the mobile field', async () => {
    renderWithProviders(<TeamPage />, { as: DEMO.owner.mobile });
    await userEvent.click(await screen.findByRole('button', { name: /دعوت عضو/ }));
    await userEvent.type(screen.getByLabelText(/موبایل/), '09122223344');
    await userEvent.click(screen.getByRole('button', { name: /ارسال دعوت/ }));
    expect(await screen.findByText('این موبایل از قبل عضو حساب است.')).toBeInTheDocument();
  });
});
