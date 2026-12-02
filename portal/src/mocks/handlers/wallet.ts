/**
 * Wallet: balance, ledger, price list, online payments through the mock
 * gateway (../seed-wallet.ts: /mock-gateway/<token> → return page → verify),
 * bank-transfer top-ups with an uploaded receipt, and invoices.
 */
import type { Invoice, Payment, PaymentCreate, PriceList, StoredFile, Topup, TopupCreate, Wallet } from '@/api/generated/model';
import { db, newId, nowIso, scoped, strip, type MockAccount, type Scoped } from '../db';
import { inRange, json, notFound, paginate, problem, publicRoute, route, validation } from '../http';
import { gatewaySession, openGatewaySession, restoreJournal, setGatewayOutcome, verifyWithGateway, type GatewayOutcome } from '../seed-wallet';
import { recordActivity } from '../seed-team';

export const TOPUP_MIN = 100_000; // 10,000 toman
export const TOPUP_MAX = 500_000_000; // 50M toman
/** Accounts younger than 30 days may top up at most this much online per day (plan §10). */
export const NEW_ACCOUNT_DAILY_LIMIT = 5_000_000; // 500k toman

export function walletOf(a: MockAccount): Wallet {
  return {
    available: a.available,
    held: a.held,
    currency: 'IRR',
    topupMin: TOPUP_MIN,
    topupMax: TOPUP_MAX,
    lowBalance: a.kycLevel >= 1 && a.available < a.lowBalanceThreshold,
  };
}

const row = (r: Omit<PriceList['items'][number], 'unitVat' | 'unitTotal'>) => {
  const unitVat = Math.round(r.unitNet * 0.1);
  return { ...r, unitVat, unitTotal: r.unitNet + unitVat + r.levy };
};

const PRICE_LIST: PriceList = {
  name: 'تعرفه پایه',
  vatPercent: 10,
  levyPerPart: 40,
  items: [
    row({ channel: 'sms', operator: 'any', encoding: 'ucs2', lineClass: 'advertising', unitNet: 1_040, levy: 40 }),
    row({ channel: 'sms', operator: 'any', encoding: 'gsm7', lineClass: 'advertising', unitNet: 1_160, levy: 40 }),
    row({ channel: 'sms', operator: 'mci', encoding: 'any', lineClass: 'service', unitNet: 1_160, levy: 40 }),
    row({ channel: 'sms', operator: 'irancell', encoding: 'any', lineClass: 'service', unitNet: 1_120, levy: 40 }),
    row({ channel: 'sms', operator: 'rightel', encoding: 'any', lineClass: 'service', unitNet: 1_100, levy: 40 }),
    row({ channel: 'otp', operator: 'any', encoding: 'any', lineClass: 'otp', unitNet: 1_250, levy: 40 }),
    row({ channel: 'voice_otp', operator: 'any', encoding: 'any', lineClass: 'any', unitNet: 2_400, levy: 0 }),
    row({ channel: 'voice_tts', operator: 'any', encoding: 'any', lineClass: 'any', unitNet: 3_200, levy: 0 }),
  ],
};

/** Idempotency-Key → payment / top-up, per account (a repeat returns the original). */
const paymentKeys = new WeakMap<MockAccount, Map<string, string>>();
const topupKeys = new WeakMap<MockAccount, Map<string, string>>();
const keysOf = (m: WeakMap<MockAccount, Map<string, string>>, a: MockAccount) => {
  let x = m.get(a);
  if (!x) m.set(a, (x = new Map()));
  return x;
};
/** Receipt files uploaded and not yet attached (id → account). */
const receipts = new Map<string, string>();

const ageDays = (a: MockAccount) => (Date.now() - new Date(a.createdAt).getTime()) / 86_400_000;

function paidToday(a: MockAccount) {
  const since = Date.now() - 86_400_000;
  return scoped(db.payments, a.id)
    .filter((p) => (p.status === 'paid' || p.status === 'pending') && new Date(p.createdAt).getTime() > since)
    .reduce((s, p) => s + p.amount, 0);
}

function findPayment(account: MockAccount, id: string): Scoped<Payment> | undefined {
  restoreJournal(account);
  return scoped(db.payments, account.id).find((x) => x.id === id);
}

export const walletHandlers = [
  route('get', '/wallet', 'wallet.read', ({ account }) => {
    restoreJournal(account);
    return json<Wallet>(walletOf(account));
  }),

  route('get', '/wallet/ledger', 'wallet.read', ({ account, url }) => {
    restoreJournal(account);
    return json(
      paginate(
        scoped(db.ledger, account.id)
          .filter((e) => inRange(e.createdAt, url))
          .sort((a, b) => b.createdAt.localeCompare(a.createdAt))
          .map((e) => strip(e)),
        url,
        25,
      ),
    );
  }),

  route('get', '/price-list', 'session', () => json<PriceList>(PRICE_LIST)),

  route('get', '/payments', 'wallet.read', ({ account, url }) => {
    restoreJournal(account);
    return json(
      paginate(
        scoped(db.payments, account.id)
          .sort((a, b) => b.createdAt.localeCompare(a.createdAt))
          .map((p) => strip(p)),
        url,
        25,
      ),
    );
  }),

  route<PaymentCreate>('post', '/payments', 'wallet.pay', ({ body, account, request, user }) => {
    const key = request.headers.get('Idempotency-Key');
    if (!key || key.length < 8) return problem(400, 'invalid_request', { detail: 'Idempotency-Key header is required' });
    const amount = Number(body?.amount);
    const seen = keysOf(paymentKeys, account).get(key);
    if (seen) {
      const p = scoped(db.payments, account.id).find((x) => x.id === seen);
      if (p && p.amount === amount) return json<Payment>(strip(p), 201);
      return problem(422, 'idempotency_key_reused');
    }
    if (account.kycLevel < 1) return problem(409, 'kyc_required');
    if (!Number.isInteger(amount) || amount < TOPUP_MIN || amount > TOPUP_MAX) {
      return problem(422, 'amount_out_of_range', { errors: [{ field: 'amount', code: 'out_of_range', message: 'outside topupMin..topupMax' }] });
    }
    if (ageDays(account) < 30 && paidToday(account) + amount > NEW_ACCOUNT_DAILY_LIMIT) return problem(422, 'daily_topup_limit');
    const id = newId();
    const p: Scoped<Payment> = {
      id,
      accountId: account.id,
      amount,
      status: 'pending',
      gateway: 'fake',
      redirectUrl: null,
      refNumber: null,
      cardMasked: null,
      failureCode: null,
      invoiceId: null,
      createdAt: nowIso(),
      paidAt: null,
    };
    openGatewaySession(p);
    db.payments.unshift(p);
    keysOf(paymentKeys, account).set(key, id);
    recordActivity(account, user, 'payment.create', 'payment', id);
    return json<Payment>(strip(p), 201);
  }),

  route<unknown, { paymentId: string }>('get', '/payments/:paymentId', 'wallet.read', ({ account, params }) => {
    const p = findPayment(account, params.paymentId);
    return p ? json<Payment>(strip(p)) : notFound();
  }),

  route<unknown, { paymentId: string }>('post', '/payments/:paymentId/verify', 'wallet.read', ({ account, params }) => {
    const p = findPayment(account, params.paymentId);
    if (!p) return notFound();
    verifyWithGateway(p, account);
    return json<Payment>(strip(p));
  }),

  route('get', '/topups', 'wallet.read', ({ account, url }) =>
    json(
      paginate(
        scoped(db.topups, account.id)
          .sort((a, b) => b.createdAt.localeCompare(a.createdAt))
          .map((t) => strip(t)),
        url,
        25,
      ),
    ),
  ),

  route<TopupCreate>('post', '/topups', 'wallet.pay', ({ body, account, request, user }) => {
    const key = request.headers.get('Idempotency-Key');
    if (!key || key.length < 8) return problem(400, 'invalid_request', { detail: 'Idempotency-Key header is required' });
    const seen = keysOf(topupKeys, account).get(key);
    if (seen) {
      const t = scoped(db.topups, account.id).find((x) => x.id === seen);
      if (t) return json<Topup>(strip(t), 201);
    }
    const errors = [];
    const amount = Number(body?.amount);
    if (!Number.isInteger(amount) || amount < TOPUP_MIN || amount > TOPUP_MAX) errors.push({ field: 'amount', code: 'out_of_range', message: 'out of range' });
    if (!body?.reference || body.reference.trim().length < 3) errors.push({ field: 'reference', code: 'too_short', message: 'at least 3' });
    const paidAt = body?.paidAt ? new Date(body.paidAt) : null;
    if (!paidAt || Number.isNaN(paidAt.getTime()) || paidAt.getTime() > Date.now() + 60_000)
      errors.push({ field: 'paidAt', code: 'invalid_value', message: 'in the past' });
    if (!body?.receiptFileId || receipts.get(body.receiptFileId) !== account.id)
      errors.push({ field: 'receiptFileId', code: 'required', message: 'upload the receipt first' });
    if (errors.length) return validation(errors);
    const reference = body.reference.trim();
    if (scoped(db.topups, account.id).some((t) => t.reference === reference)) return problem(409, 'duplicate_reference');
    receipts.delete(body.receiptFileId);
    const t: Scoped<Topup> = {
      id: newId(),
      accountId: account.id,
      amount,
      reference,
      paidAt: paidAt!.toISOString(),
      status: 'pending',
      note: null,
      createdAt: nowIso(),
    };
    db.topups.unshift(t);
    keysOf(topupKeys, account).set(key, t.id);
    recordActivity(account, user, 'topup.request', 'topup', t.id);
    return json<Topup>(strip(t), 201);
  }),

  route('post', '/topups/receipts', 'wallet.pay', async ({ request, account }) => {
    const form = await request.formData().catch(() => null);
    const file = form?.get('file');
    if (!(file instanceof File)) return validation([{ field: 'file', code: 'required', message: 'file is required' }]);
    if (file.size > 10 * 1024 * 1024) return problem(413, 'payload_too_large');
    if (!['image/jpeg', 'image/png', 'application/pdf'].includes(file.type)) return problem(422, 'unsupported_file');
    const stored: StoredFile = { id: newId(), fileName: file.name, contentType: file.type as StoredFile['contentType'], size: file.size, createdAt: nowIso() };
    receipts.set(stored.id, account.id);
    return json<StoredFile>(stored, 201);
  }),

  route('get', '/invoices', 'wallet.read', ({ account, url }) => {
    restoreJournal(account);
    return json(
      paginate(
        scoped(db.invoices, account.id)
          .sort((a, b) => b.issuedAt.localeCompare(a.issuedAt))
          .map((i) => strip(i)),
        url,
        25,
      ),
    );
  }),

  route<unknown, { invoiceId: string }>('get', '/invoices/:invoiceId', 'wallet.read', ({ account, params }) => {
    restoreJournal(account);
    const i = scoped(db.invoices, account.id).find((x) => x.id === params.invoiceId);
    return i ? json<Invoice>(strip(i)) : notFound();
  }),

  // ---- the mock gateway's own endpoints (no portal session: the "bank" page)
  publicRoute('get', '/_mock/gateway/:token', ({ url }) => {
    const token = url.pathname.split('/').pop() ?? '';
    const s = gatewaySession(token);
    if (!s) return notFound();
    const p = db.payments.find((x) => x.id === s.paymentId);
    return json({
      token: s.token,
      paymentId: s.paymentId,
      amount: s.amount,
      createdAt: s.createdAt,
      outcome: s.outcome,
      status: p?.status ?? 'pending',
      returnUrl: `/wallet/payments/${s.paymentId}/return`,
    });
  }),

  publicRoute<{ outcome?: GatewayOutcome }>('post', '/_mock/gateway/:token', ({ url, body }) => {
    const token = url.pathname.split('/').pop() ?? '';
    const outcome = body?.outcome;
    if (!outcome || !['ok', 'canceled', 'failed', 'delayed'].includes(outcome))
      return validation([{ field: 'outcome', code: 'invalid_value', message: 'ok|canceled|failed|delayed' }]);
    const s = setGatewayOutcome(token, outcome);
    if (!s) return notFound();
    const status = outcome === 'ok' ? 'ok' : outcome === 'delayed' ? 'pending' : outcome;
    return json({ returnUrl: `/wallet/payments/${s.paymentId}/return?status=${status}` });
  }),
];
