/**
 * Mock helpers shared by the kyc, wallet and team handlers: who is in an
 * account, in-panel notifications to its members and activity entries.
 */
import type { NotificationKind, Permission } from '@/api/generated/model';
import { db, newId, nowIso, type MockAccount, type MockUser } from './db';
import { ROLE_PERMISSIONS } from './http';

/** The account's members whose role holds `permission` (every member when omitted). */
export function membersOf(account: MockAccount, permission?: Permission): MockUser[] {
  return db.memberships
    .filter((m) => m.accountId === account.id && (!permission || ROLE_PERMISSIONS[m.role].includes(permission)))
    .map((m) => db.users.find((u) => u.id === m.userId))
    .filter((u): u is MockUser => !!u);
}

/** The owner of an account (its legal holder). */
export function ownerOf(account: MockAccount): MockUser | undefined {
  const m = db.memberships.find((x) => x.accountId === account.id && x.role === 'owner');
  return m ? db.users.find((u) => u.id === m.userId) : undefined;
}

/** An in-panel notification to every member allowed to see it (like notify.Audience on the server). */
export function notifyMembers(
  account: MockAccount,
  n: { kind: NotificationKind; title: string; body?: string | null; link?: string | null },
  permission?: Permission,
) {
  const at = nowIso();
  for (const u of membersOf(account, permission)) {
    db.notifications.unshift({
      id: newId(),
      accountId: account.id,
      userId: u.id,
      kind: n.kind,
      title: n.title,
      body: n.body ?? null,
      link: n.link ?? null,
      readAt: null,
      createdAt: at,
    });
  }
}

/** An activity entry («who did what») by a customer, or the system when `user` is null. */
export function recordActivity(account: MockAccount, user: MockUser | null, action: string, entityType: string, entityId: string | null = null) {
  db.activity.unshift({
    id: newId(),
    accountId: account.id,
    actorType: user ? 'customer' : 'system',
    actorName: user?.name ?? null,
    action,
    entityType,
    entityId,
    ip: user ? '127.0.0.1' : null,
    createdAt: nowIso(),
  });
}
