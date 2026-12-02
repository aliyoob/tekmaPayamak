/**
 * Team (minimal): members (owner first) and pending invitations.
 * TODO(team agent): invite, change role, remove, revoke — faker handlers
 * answer those until then.
 */
import type { Member } from '@/api/generated/model';
import { db } from '../db';
import { bounded, json, route } from '../http';

const ORDER = ['owner', 'admin', 'finance', 'sender', 'developer', 'viewer'];

export const teamHandlers = [
  route('get', '/members', 'session', ({ account, user }) => {
    const items: Member[] = db.memberships
      .filter((m) => m.accountId === account.id)
      .sort((a, b) => ORDER.indexOf(a.role) - ORDER.indexOf(b.role))
      .map((m) => {
        const u = db.users.find((x) => x.id === m.userId)!;
        return { userId: u.id, name: u.name, mobile: u.mobile, role: m.role, joinedAt: m.joinedAt, isYou: u.id === user.id };
      });
    return json(bounded(items));
  }),

  route('get', '/invitations', 'team.manage', ({ account }) =>
    json(
      bounded(
        db.invitations
          .filter((i) => i.accountId === account.id && i.status === 'pending')
          .map(({ id, mobile, role, invitedBy, createdAt, expiresAt }) => ({ id, mobile, role, invitedBy, createdAt, expiresAt })),
      ),
    ),
  ),
];
