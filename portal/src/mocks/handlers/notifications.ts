/** /notifications (per user in the active account) and /notification-preferences. */
import type { NotificationPage, NotificationPreferences, NotificationReadRequest } from '@/api/generated/model';
import { db, nowIso } from '../db';
import { json, noContent, paginate, route, validation } from '../http';

const PREF_KEYS = ['lowBalance', 'kyc', 'templates', 'webhooks', 'tickets', 'loginAlert'] as const;

export const notificationHandlers = [
  route('get', '/notifications', 'session', ({ account, user, url }) => {
    const mine = db.notifications.filter((n) => n.accountId === account.id && n.userId === user.id).sort((a, b) => b.createdAt.localeCompare(a.createdAt));
    const unreadOnly = url.searchParams.get('unread') === 'true';
    const list = (unreadOnly ? mine.filter((n) => !n.readAt) : mine).map(({ accountId: _a, userId: _u, ...n }) => n);
    const page = paginate(list, url, 20);
    return json<NotificationPage>({ ...page, unread: mine.filter((n) => !n.readAt).length });
  }),

  route<NotificationReadRequest>('post', '/notifications/read', 'session', ({ account, user, body }) => {
    const ids = body?.ids ? new Set(body.ids) : null;
    const at = nowIso();
    for (const n of db.notifications) {
      if (n.accountId === account.id && n.userId === user.id && !n.readAt && (!ids || ids.has(n.id))) n.readAt = at;
    }
    return noContent();
  }),

  route('get', '/notification-preferences', 'session', ({ user }) => json<NotificationPreferences>(db.preferences.get(user.id)!)),

  route<NotificationPreferences>('put', '/notification-preferences', 'session', ({ user, body }) => {
    if (!body || PREF_KEYS.some((k) => typeof body[k]?.sms !== 'boolean' || typeof body[k]?.email !== 'boolean')) {
      return validation([{ field: '', code: 'required', message: 'every channel preference is required' }]);
    }
    if (!Number.isInteger(body.lowBalanceThreshold) || body.lowBalanceThreshold < 0) {
      return validation([{ field: 'lowBalanceThreshold', code: 'too_small', message: 'must be ≥ 0' }]);
    }
    db.preferences.set(user.id, body);
    return json<NotificationPreferences>(body);
  }),
];
