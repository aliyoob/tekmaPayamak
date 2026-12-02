/**
 * Messaging (minimal): read-only lists and details over the seeded traffic.
 * TODO(messaging agent): quote/send (Idempotency-Key, sandbox), OTP test,
 * cancel, export, template create — faker handlers answer those until then.
 */
import type { MessageDetail, MessageRequest, Template } from '@/api/generated/model';
import { db, scoped, strip } from '../db';
import { bounded, inRange, json, notFound, paginate, route } from '../http';

export const messagingHandlers = [
  route('get', '/messages', 'messages.read', ({ account, url }) => {
    const q = url.searchParams;
    const recipient = q.get('recipient')?.replace(/\D/g, '');
    const items = scoped(db.messages, account.id)
      .filter((m) => inRange(m.createdAt, url))
      .filter((m) => !q.get('status') || m.status === q.get('status'))
      .filter((m) => !q.get('requestId') || m.requestId === q.get('requestId'))
      .filter((m) => !q.get('sandbox') || String(m.sandbox) === q.get('sandbox'))
      .filter((m) => !recipient || m.recipient.includes(recipient.replace(/^0/, '98')))
      .map((m) => strip(m, 'body', 'events'));
    return json(paginate(items, url));
  }),

  route<unknown, { messageId: string }>('get', '/messages/:messageId', 'messages.read', ({ account, params }) => {
    const m = scoped(db.messages, account.id).find((x) => x.id === params.messageId);
    return m ? json<MessageDetail>(strip(m)) : notFound();
  }),

  route('get', '/message-requests', 'messages.read', ({ account, url }) =>
    json(
      paginate(
        scoped(db.requests, account.id)
          .filter((r) => inRange(r.createdAt, url))
          .map((r) => strip(r)),
        url,
      ),
    ),
  ),

  route<unknown, { requestId: string }>('get', '/message-requests/:requestId', 'messages.read', ({ account, params }) => {
    const r = scoped(db.requests, account.id).find((x) => x.id === params.requestId);
    return r ? json<MessageRequest>(strip(r)) : notFound();
  }),

  route('get', '/inbound', 'messages.read', ({ account, url }) => {
    const line = url.searchParams.get('line');
    return json(
      paginate(
        scoped(db.inbound, account.id)
          .filter((i) => (!line || i.line === line) && inRange(i.receivedAt, url))
          .map((i) => strip(i)),
        url,
      ),
    );
  }),

  route('get', '/templates', 'messages.read', ({ account }) => json(bounded(scoped(db.templates, account.id).map((t) => strip(t))))),

  route<unknown, { templateId: string }>('get', '/templates/:templateId', 'messages.read', ({ account, params }) => {
    const t = scoped(db.templates, account.id).find((x) => x.id === params.templateId);
    return t ? json<Template>(strip(t)) : notFound();
  }),
];
