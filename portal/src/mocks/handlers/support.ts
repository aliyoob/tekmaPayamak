/**
 * Support (minimal): ticket list and thread.
 * TODO(support agent): create, reply, close and attachments — faker handlers
 * answer those until then.
 */
import type { TicketDetail } from '@/api/generated/model';
import { db, scoped, strip } from '../db';
import { json, notFound, paginate, route } from '../http';

export const supportHandlers = [
  route('get', '/tickets', 'support.use', ({ account, url }) => {
    const status = url.searchParams.get('status');
    const items = scoped(db.tickets, account.id)
      .filter((t) => !status || t.status === status)
      .sort((a, b) => b.lastMessageAt.localeCompare(a.lastMessageAt))
      .map((t) => strip(t, 'messages'));
    return json(paginate(items, url));
  }),

  route<unknown, { ticketId: string }>('get', '/tickets/:ticketId', 'support.use', ({ account, params }) => {
    const t = scoped(db.tickets, account.id).find((x) => x.id === params.ticketId);
    return t ? json<TicketDetail>(strip(t)) : notFound();
  }),
];
