/**
 * Stateful mock of smpp.yaml. Binds of active accounts are "reported" on
 * every read (fresh updatedAt); binds of disabled accounts keep their last
 * report and turn stale. A rebind drops the account's binds to
 * `connecting`; they are bound again two seconds later.
 */
import type { SmppBind } from '@/api/smpp/model';
import { db, nowIso } from '../db';
import { audit, json, problem, route } from '../http';

const STALE_MS = 15_000;
const REBIND_MS = 2_000;

function refresh(b: SmppBind, now: number) {
  const acc = db.providerAccounts.find((a) => a.id === b.accountId);
  if (acc?.status === 'active') {
    if (b.state === 'connecting' && now - Date.parse(b.stateSince) >= REBIND_MS) {
      b.state = 'bound';
      b.stateSince = new Date(now).toISOString();
      b.smscSystemId = 'SMSC-IR';
      b.counters = { ...b.counters, binds: b.counters.binds + 1 };
    }
    b.updatedAt = new Date(now).toISOString();
  }
  b.stale = now - Date.parse(b.updatedAt) > STALE_MS;
}

export const smppHandlers = [
  route('get', '/smpp/binds', 'providers.read', ({ url }) => {
    const accountId = url.searchParams.get('accountId');
    const now = Date.now();
    const items = db.messaging.smppBinds.filter((b) => !accountId || b.accountId === accountId);
    items.forEach((b) => refresh(b, now));
    const order = { trx: 0, tx: 1, rx: 2 } as const;
    items.sort((a, b) => a.accountId.localeCompare(b.accountId) || order[a.role] - order[b.role] || a.index - b.index);
    return json({ items: items.map((b) => ({ ...b, counters: { ...b.counters } })), nextCursor: null });
  }),

  route<{ providerAccountId: string }>('post', '/provider-accounts/:providerAccountId/smpp/rebind', 'providers.manage', ({ params, admin }) => {
    const acc = db.providerAccounts.find((a) => a.id === params.providerAccountId);
    if (!acc) return problem(404, 'not_found');
    if (acc.kind !== 'smpp') return problem(409, 'not_smpp');
    const requestedAt = nowIso();
    const req = { accountId: acc.id, requestedAt };
    db.messaging.rebinds = [...db.messaging.rebinds.filter((r) => r.accountId !== acc.id), req];
    if (acc.status === 'active') {
      for (const b of db.messaging.smppBinds.filter((x) => x.accountId === acc.id)) {
        b.state = 'connecting';
        b.stateSince = requestedAt;
        b.inFlight = 0;
      }
    }
    audit(admin, 'provider_account.smpp_rebind', 'provider_account', acc.id, null, req);
    return json(req, 202);
  }),
];
