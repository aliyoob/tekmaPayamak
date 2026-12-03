/**
 * What the current member may do to a row of the team list (the server's
 * rules, so the UI disables instead of failing): the owner never changes and
 * cannot be removed (owner_immutable), nobody changes their own role
 * (self_change), and only roles with team.manage act at all.
 */
import type { InvitableRole, Member, Permission, Role } from '@/api/generated/model';

export const INVITABLE_ROLES: InvitableRole[] = ['admin', 'finance', 'sender', 'developer', 'viewer'];

/** One line per role: what it can do. */
export const roleDescription: Record<Role, string> = {
  owner: 'صاحب حساب؛ همه دسترسی‌ها',
  admin: 'همه کارها جز تغییر مالک',
  finance: 'کیف پول، پرداخت و گزارش‌ها',
  sender: 'ارسال پیامک، الگوها و دفترچه تلفن',
  developer: 'کلیدهای API، وب‌هوک‌ها و الگوها',
  viewer: 'فقط مشاهده گزارش‌ها و کیف پول',
};

export interface MemberActions {
  canChangeRole: boolean;
  canRemove: boolean;
  /** Why a control is disabled (tooltip), when it is. */
  roleReason: string | null;
  removeReason: string | null;
}

export function memberActions(member: Member, permissions: readonly Permission[]): MemberActions {
  const manage = permissions.includes('team.manage');
  if (!manage) {
    const reason = 'فقط مالک یا مدیر حساب';
    return { canChangeRole: false, canRemove: false, roleReason: reason, removeReason: reason };
  }
  if (member.role === 'owner') {
    return { canChangeRole: false, canRemove: false, roleReason: 'نقش مالک تغییر نمی‌کند', removeReason: 'مالک حساب حذف نمی‌شود' };
  }
  if (member.isYou) {
    return { canChangeRole: false, canRemove: false, roleReason: 'نقش خودتان را نمی‌توانید تغییر دهید', removeReason: 'خودتان را نمی‌توانید حذف کنید' };
  }
  return { canChangeRole: true, canRemove: true, roleReason: null, removeReason: null };
}
