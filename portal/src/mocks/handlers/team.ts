/**
 * Team: members (owner first), role changes, removal and invitations, with
 * the server's rules: the owner never changes and nobody becomes owner
 * (409 owner_immutable), members cannot change their own role (409
 * self_change), 409 already_member / already_invited, invitations valid 7 days.
 */
import type { Invitation, InvitableRole, InvitationCreate, Member, MemberUpdate } from '@/api/generated/model';
import { db, newId, nowIso, type MockInvitation, type MockMembership } from '../db';
import { bounded, canonicalMobile, json, noContent, notFound, problem, route, validation } from '../http';
import { recordActivity } from '../seed-team';

const ORDER = ['owner', 'admin', 'finance', 'sender', 'developer', 'viewer'];
const INVITABLE: InvitableRole[] = ['admin', 'finance', 'sender', 'developer', 'viewer'];
const INVITATION_TTL_MS = 7 * 86_400_000;

function memberView(m: MockMembership, youId: string): Member {
  const u = db.users.find((x) => x.id === m.userId)!;
  return { userId: u.id, name: u.name, mobile: u.mobile, role: m.role, joinedAt: m.joinedAt, isYou: u.id === youId };
}

function invitationView(i: MockInvitation): Invitation {
  const { id, mobile, role, invitedBy, createdAt, expiresAt } = i;
  return { id, mobile, role, invitedBy, createdAt, expiresAt };
}

const pendingOf = (accountId: string) =>
  db.invitations.filter((i) => i.accountId === accountId && i.status === 'pending' && new Date(i.expiresAt).getTime() > Date.now());

export const teamHandlers = [
  route('get', '/members', 'session', ({ account, user }) => {
    const items = db.memberships
      .filter((m) => m.accountId === account.id)
      .sort((a, b) => ORDER.indexOf(a.role) - ORDER.indexOf(b.role) || a.joinedAt.localeCompare(b.joinedAt))
      .map((m) => memberView(m, user.id));
    return json(bounded(items));
  }),

  route<MemberUpdate, { userId: string }>('patch', '/members/:userId', 'team.manage', ({ account, user, params, body }) => {
    const m = db.memberships.find((x) => x.accountId === account.id && x.userId === params.userId);
    if (!m) return notFound();
    if (!body?.role || !INVITABLE.includes(body.role)) {
      if ((body?.role as string | undefined) === 'owner') return problem(409, 'owner_immutable');
      return validation([{ field: 'role', code: 'invalid_value', message: 'admin|finance|sender|developer|viewer' }]);
    }
    if (m.role === 'owner') return problem(409, 'owner_immutable');
    if (m.userId === user.id) return problem(409, 'self_change');
    if (m.role !== body.role) {
      m.role = body.role;
      recordActivity(account, user, 'member.role', 'customer_user', m.userId);
    }
    return json<Member>(memberView(m, user.id));
  }),

  route<unknown, { userId: string }>('delete', '/members/:userId', 'team.manage', ({ account, user, params }) => {
    const m = db.memberships.find((x) => x.accountId === account.id && x.userId === params.userId);
    if (!m) return notFound();
    if (m.role === 'owner') return problem(409, 'owner_immutable');
    db.memberships = db.memberships.filter((x) => x !== m);
    recordActivity(account, user, 'member.remove', 'customer_user', m.userId);
    return noContent();
  }),

  route('get', '/invitations', 'team.manage', ({ account }) =>
    json(
      bounded(
        pendingOf(account.id)
          .sort((a, b) => b.createdAt.localeCompare(a.createdAt))
          .map(invitationView),
      ),
    ),
  ),

  route<InvitationCreate>('post', '/invitations', 'team.manage', ({ account, user, body }) => {
    const mobile = canonicalMobile(body?.mobile);
    if (!mobile) return problem(422, 'invalid_mobile', { errors: [{ field: 'mobile', code: 'invalid_mobile', message: 'not an Iranian mobile' }] });
    if (!body?.role || !INVITABLE.includes(body.role))
      return validation([{ field: 'role', code: 'invalid_value', message: 'admin|finance|sender|developer|viewer' }]);
    const existing = db.users.find((u) => u.mobile === mobile);
    if (existing && db.memberships.some((m) => m.accountId === account.id && m.userId === existing.id)) return problem(409, 'already_member');
    if (pendingOf(account.id).some((i) => i.mobile === mobile)) return problem(409, 'already_invited');
    const now = Date.now();
    const inv: MockInvitation = {
      id: newId(),
      accountId: account.id,
      mobile,
      role: body.role,
      invitedBy: user.name,
      createdAt: nowIso(),
      expiresAt: new Date(now + INVITATION_TTL_MS).toISOString().replace(/\.\d{3}Z$/, 'Z'),
      status: 'pending',
    };
    db.invitations.push(inv);
    recordActivity(account, user, 'member.invite', 'invitation', inv.id);
    if (existing) {
      // The invitee sees it in Me.invitations; a bell entry in each of their own accounts too.
      for (const m of db.memberships.filter((x) => x.userId === existing.id)) {
        db.notifications.unshift({
          id: newId(),
          accountId: m.accountId,
          userId: existing.id,
          kind: 'invitation',
          title: `دعوت به حساب «${account.name}»`,
          body: `${user.name} شما را دعوت کرده است.`,
          link: '/',
          readAt: null,
          createdAt: nowIso(),
        });
      }
    }
    return json<Invitation>(invitationView(inv), 201);
  }),

  route<unknown, { invitationId: string }>('delete', '/invitations/:invitationId', 'team.manage', ({ account, user, params }) => {
    const inv = db.invitations.find((i) => i.id === params.invitationId && i.accountId === account.id && i.status === 'pending');
    if (!inv) return notFound();
    inv.status = 'revoked';
    recordActivity(account, user, 'member.invite_revoke', 'invitation', inv.id);
    return noContent();
  }),
];
