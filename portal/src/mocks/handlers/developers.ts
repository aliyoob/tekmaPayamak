/**
 * Developers (minimal): API keys, webhooks, deliveries and API call logs.
 * TODO(developers agent): create/update/revoke keys (secret shown once),
 * webhook CRUD and replay — faker handlers answer those until then.
 */
import { db, scoped, strip } from '../db';
import { bounded, inRange, json, notFound, paginate, route } from '../http';

export const developerHandlers = [
  route('get', '/api-keys', 'developers.manage', ({ account }) => json(bounded(scoped(db.apiKeys, account.id).map((k) => strip(k))))),

  route('get', '/webhooks', 'developers.manage', ({ account }) => json(bounded(scoped(db.webhooks, account.id).map((w) => strip(w))))),

  route<unknown, { webhookId: string }>('get', '/webhooks/:webhookId/deliveries', 'developers.manage', ({ account, params, url }) => {
    if (!scoped(db.webhooks, account.id).some((w) => w.id === params.webhookId)) return notFound();
    return json(
      paginate(
        scoped(db.deliveries, account.id)
          .filter((d) => d.webhookId === params.webhookId)
          .map((d) => strip(d, 'webhookId')),
        url,
      ),
    );
  }),

  route('get', '/api-logs', 'developers.manage', ({ account, url }) => {
    const keyId = url.searchParams.get('apiKeyId');
    const errorsOnly = url.searchParams.get('errorsOnly') === 'true';
    return json(
      paginate(
        scoped(db.apiLogs, account.id)
          .filter((l) => (!keyId || l.apiKeyId === keyId) && (!errorsOnly || l.status >= 400) && inRange(l.createdAt, url))
          .map((l) => strip(l)),
        url,
      ),
    );
  }),
];
