/**
 * Wallet: balance (complete), ledger, price list, online payments (a fake
 * gateway that settles on /verify), bank receipts and invoices.
 * TODO(wallet agent): receipts upload validation, invoice details polish.
 */
import type { Invoice, Payment, PaymentCreate, PriceList, Topup, TopupCreate, Wallet } from '@/api/generated/model';
import { db, newId, nowIso, scoped, strip, type MockAccount } from '../db';
import { inRange, json, notFound, paginate, problem, route } from '../http';

export const TOPUP_MIN = 100_000; // 10,000 toman
export const TOPUP_MAX = 1_000_000_000; // 100M toman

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

const PRICE_LIST: PriceList = {
  name: 'تعرفه پایه',
  vatPercent: 10,
  levyPerPart: 40,
  items: [
    { channel: 'sms', operator: 'any', encoding: 'ucs2', lineClass: 'advertising', unitNet: 1_040, unitVat: 104, levy: 40, unitTotal: 1_184 },
    { channel: 'sms', operator: 'any', encoding: 'gsm7', lineClass: 'advertising', unitNet: 1_040, unitVat: 104, levy: 40, unitTotal: 1_184 },
    { channel: 'sms', operator: 'any', encoding: 'any', lineClass: 'service', unitNet: 1_160, unitVat: 116, levy: 40, unitTotal: 1_316 },
    { channel: 'otp', operator: 'any', encoding: 'any', lineClass: 'otp', unitNet: 1_250, unitVat: 125, levy: 40, unitTotal: 1_415 },
  ],
};

function settle(p: Payment & { accountId: string }, account: MockAccount) {
  p.status = 'paid';
  p.paidAt = nowIso();
  p.refNumber = String(Math.floor(100_000_000 + Math.random() * 899_999_999));
  p.cardMasked = '6037-99**-****-4421';
  p.redirectUrl = null;
  const invoice: Invoice & { accountId: string } = {
    id: newId(),
    accountId: account.id,
    number: `TK-1405-${String(1100 + db.invoices.length).padStart(5, '0')}`,
    kind: 'prepayment',
    amount: p.amount,
    description: 'پیش‌پرداخت شارژ کیف پول پیامک',
    paymentId: p.id,
    refNumber: p.refNumber,
    seller: {
      name: 'شرکت فناوری پیام‌رسان تکما',
      nationalId: '14012345678',
      economicCode: '411112223334',
      address: 'تهران، خیابان ولیعصر، پلاک ۱۲۰۰',
      postalCode: '1966843311',
    },
    buyer: { name: account.legalName ?? account.name, nationalId: null, economicCode: null, address: null, postalCode: null },
    issuedAt: nowIso(),
  };
  p.invoiceId = invoice.id;
  db.invoices.unshift(invoice);
  account.available += p.amount;
  db.ledger.unshift({
    id: newId(),
    accountId: account.id,
    account: 'available',
    amount: p.amount,
    kind: 'topup_online',
    ref: p.id,
    memo: 'شارژ آنلاین',
    createdAt: nowIso(),
  });
}

export const walletHandlers = [
  route('get', '/wallet', 'wallet.read', ({ account }) => json<Wallet>(walletOf(account))),

  route('get', '/wallet/ledger', 'wallet.read', ({ account, url }) =>
    json(
      paginate(
        scoped(db.ledger, account.id)
          .filter((e) => inRange(e.createdAt, url))
          .map((e) => strip(e)),
        url,
      ),
    ),
  ),

  route('get', '/price-list', 'session', () => json<PriceList>(PRICE_LIST)),

  route('get', '/payments', 'wallet.read', ({ account, url }) =>
    json(
      paginate(
        scoped(db.payments, account.id).map((p) => strip(p)),
        url,
      ),
    ),
  ),

  route<PaymentCreate>('post', '/payments', 'wallet.pay', ({ body, account, request }) => {
    if (!request.headers.get('Idempotency-Key')) return problem(400, 'invalid_request', { detail: 'Idempotency-Key header is required' });
    if (account.kycLevel < 1) return problem(409, 'kyc_required');
    const amount = Number(body?.amount);
    if (!Number.isInteger(amount) || amount < TOPUP_MIN || amount > TOPUP_MAX) {
      return problem(422, 'amount_out_of_range', { errors: [{ field: 'amount', code: 'out_of_range', message: 'outside topupMin..topupMax' }] });
    }
    const id = newId();
    const p: Payment & { accountId: string } = {
      id,
      accountId: account.id,
      amount,
      status: 'pending',
      gateway: 'fake',
      // The fake gateway "redirects" straight back to the portal's return page.
      redirectUrl: `/wallet/payments/${id}/return`,
      refNumber: null,
      cardMasked: null,
      failureCode: null,
      invoiceId: null,
      createdAt: nowIso(),
      paidAt: null,
    };
    db.payments.unshift(p);
    return json<Payment>(strip(p), 201);
  }),

  route<unknown, { paymentId: string }>('get', '/payments/:paymentId', 'wallet.read', ({ account, params }) => {
    const p = scoped(db.payments, account.id).find((x) => x.id === params.paymentId);
    return p ? json<Payment>(strip(p)) : notFound();
  }),

  route<unknown, { paymentId: string }>('post', '/payments/:paymentId/verify', 'wallet.read', ({ account, params }) => {
    const p = scoped(db.payments, account.id).find((x) => x.id === params.paymentId);
    if (!p) return notFound();
    if (p.status === 'pending') settle(p, account);
    return json<Payment>(strip(p));
  }),

  route('get', '/topups', 'wallet.read', ({ account, url }) =>
    json(
      paginate(
        scoped(db.topups, account.id).map((t) => strip(t)),
        url,
      ),
    ),
  ),

  route<TopupCreate>('post', '/topups', 'wallet.pay', ({ body, account, request }) => {
    if (!request.headers.get('Idempotency-Key')) return problem(400, 'invalid_request', { detail: 'Idempotency-Key header is required' });
    if (!body?.reference || body.reference.length < 3)
      return problem(422, 'validation_failed', { errors: [{ field: 'reference', code: 'too_short', message: 'at least 3' }] });
    if (scoped(db.topups, account.id).some((t) => t.reference === body.reference)) return problem(409, 'duplicate_reference');
    const t: Topup & { accountId: string } = {
      id: newId(),
      accountId: account.id,
      amount: body.amount,
      reference: body.reference,
      paidAt: body.paidAt,
      status: 'pending',
      note: null,
      createdAt: nowIso(),
    };
    db.topups.unshift(t);
    return json<Topup>(strip(t), 201);
  }),

  route('post', '/topups/receipts', 'wallet.pay', async ({ request }) => {
    const form = await request.formData().catch(() => null);
    const file = form?.get('file');
    if (!(file instanceof File)) return problem(422, 'validation_failed', { errors: [{ field: 'file', code: 'required', message: 'file is required' }] });
    if (!['image/jpeg', 'image/png', 'application/pdf'].includes(file.type)) return problem(422, 'unsupported_file');
    return json({ id: newId(), fileName: file.name, contentType: file.type, size: file.size, createdAt: nowIso() }, 201);
  }),

  route('get', '/invoices', 'wallet.read', ({ account, url }) =>
    json(
      paginate(
        scoped(db.invoices, account.id).map((i) => strip(i)),
        url,
      ),
    ),
  ),

  route<unknown, { invoiceId: string }>('get', '/invoices/:invoiceId', 'wallet.read', ({ account, params }) => {
    const i = scoped(db.invoices, account.id).find((x) => x.id === params.invoiceId);
    return i ? json<Invoice>(strip(i)) : notFound();
  }),
];
