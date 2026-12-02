/**
 * Lines (minimal): the account's lines and line requests.
 * TODO(lines agent): create and cancel line requests — faker handlers answer
 * those until then.
 */
import { db, scoped, strip } from '../db';
import { bounded, json, route } from '../http';

export const lineHandlers = [
  route('get', '/lines', 'session', ({ account }) => json(bounded(scoped(db.lines, account.id).map((l) => strip(l))))),
  route('get', '/line-requests', 'session', ({ account }) => json(bounded(scoped(db.lineRequests, account.id).map((r) => strip(r))))),
];
