/** /account and /account/activity. */
import type { Account, AccountUpdate } from '@/api/generated/model';
import { db, newId, nowIso, publicAccount, scoped, strip } from '../db';
import { json, paginate, route, validation } from '../http';

export const accountHandlers = [
  route('get', '/account', 'session', ({ account }) => json<Account>(publicAccount(account))),

  route<AccountUpdate>('patch', '/account', 'account.manage', ({ body, account, user }) => {
    if (body?.name !== undefined) {
      const name = body.name.trim();
      if (name.length < 2 || name.length > 150)
        return validation([{ field: 'name', code: name.length < 2 ? 'too_short' : 'too_long', message: '2–150 characters' }]);
      account.name = name;
      db.activity.unshift({
        id: newId(),
        accountId: account.id,
        actorType: 'customer',
        actorName: user.name,
        action: 'account.update',
        entityType: 'account',
        entityId: account.id,
        ip: '127.0.0.1',
        createdAt: nowIso(),
      });
    }
    return json<Account>(publicAccount(account));
  }),

  route('get', '/account/activity', 'activity.read', ({ account, url }) => {
    const items = scoped(db.activity, account.id)
      .sort((a, b) => b.createdAt.localeCompare(a.createdAt))
      .map((a) => strip(a));
    return json(paginate(items, url));
  }),
];
