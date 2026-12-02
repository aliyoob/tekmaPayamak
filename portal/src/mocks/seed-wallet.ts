/**
 * The mock payment gateway (dev only): createPayment opens a session whose
 * page is /mock-gateway/<token> (src/app/(mock)); the page records what the
 * "bank" answered and returns to /wallet/payments/<id>/return, where
 * verifyPayment settles the payment by that answer:
 *
 * - `ok`       → paid: wallet credited once, invoice issued, notification;
 * - `canceled` → canceled (failureCode canceled_by_user);
 * - `failed`   → failed (failureCode bank_declined);
 * - `delayed`  → stays pending for ~20s, then paid on the next verify;
 * - no answer  → pending; expired after 30 minutes.
 *
 * Payments and gateway sessions of this browser tab are journaled in
 * sessionStorage, so a full reload (MSW re-seeds the in-memory db) still
 * finds them; tests keep everything in memory.
 */
import type { Invoice, LedgerEntry, Payment } from '@/api/generated/model';
import { db, newId, nowIso, type MockAccount, type Scoped } from './db';
import { kycOf } from './seed-kyc';
import { notifyMembers, recordActivity } from './seed-team';

export type GatewayOutcome = 'ok' | 'canceled' | 'failed' | 'delayed';

export interface GatewaySession {
  token: string;
  paymentId: string;
  accountId: string;
  amount: number;
  createdAt: string;
  outcome: GatewayOutcome | null;
  outcomeAt: number | null;
}

interface Journal {
  sessions: GatewaySession[];
  payments: Scoped<Payment>[];
  invoices: Scoped<Invoice>[];
}

export const DELAYED_SETTLEMENT_MS = process.env.NODE_ENV === 'test' ? 0 : 20_000;
export const PAYMENT_TTL_MS = 30 * 60_000;
const KEY = 'tekma.portal.mock.payments';

function storage(): Storage | null {
  try {
    return typeof window !== 'undefined' && process.env.NODE_ENV !== 'test' ? window.sessionStorage : null;
  } catch {
    return null;
  }
}

let memory: Journal = { sessions: [], payments: [], invoices: [] };

function load(): Journal {
  const raw = storage()?.getItem(KEY);
  if (!raw) return memory;
  try {
    memory = JSON.parse(raw) as Journal;
  } catch {
    // corrupted: start over
  }
  return memory;
}

function save(j: Journal) {
  memory = j;
  storage()?.setItem(KEY, JSON.stringify(j));
}

/** Tests: forget gateway sessions between tests. */
export function resetMockGateway() {
  memory = { sessions: [], payments: [], invoices: [] };
}

/** Opens the "bank page" of a new payment and points its `redirectUrl` at it. */
export function openGatewaySession(p: Scoped<Payment>): GatewaySession {
  const j = load();
  const token = newId().replaceAll('-', '').slice(0, 24);
  p.redirectUrl = `/mock-gateway/${token}`;
  const s: GatewaySession = {
    token,
    paymentId: p.id,
    accountId: p.accountId,
    amount: p.amount,
    createdAt: p.createdAt,
    outcome: null,
    outcomeAt: null,
  };
  save({ ...j, sessions: [...j.sessions.slice(-30), s], payments: [...j.payments.filter((x) => x.id !== p.id).slice(-30), p] });
  return s;
}

export function gatewaySession(token: string): GatewaySession | undefined {
  return load().sessions.find((s) => s.token === token);
}

export function sessionOfPayment(paymentId: string): GatewaySession | undefined {
  return load().sessions.find((s) => s.paymentId === paymentId);
}

export function setGatewayOutcome(token: string, outcome: GatewayOutcome): GatewaySession | undefined {
  const j = load();
  const s = j.sessions.find((x) => x.token === token);
  if (!s) return undefined;
  if (!s.outcome) {
    s.outcome = outcome;
    s.outcomeAt = Date.now();
  }
  save(j);
  return s;
}

function journalPayment(p: Scoped<Payment>, invoice?: Scoped<Invoice>) {
  const j = load();
  save({
    ...j,
    payments: j.payments.map((x) => (x.id === p.id ? { ...p } : x)),
    invoices: invoice ? [...j.invoices.filter((i) => i.id !== invoice.id), invoice] : j.invoices,
  });
}

/** After a full reload: puts this tab's payments (and their effects) back into the fresh db. */
export function restoreJournal(account: MockAccount) {
  const j = load();
  for (const p of j.payments) {
    if (p.accountId !== account.id || db.payments.some((x) => x.id === p.id)) continue;
    db.payments.unshift({ ...p });
    if (p.status === 'paid') {
      const inv = j.invoices.find((i) => i.paymentId === p.id);
      if (inv && !db.invoices.some((i) => i.id === inv.id)) db.invoices.unshift({ ...inv });
      creditLedger(account, p);
    }
  }
}

function creditLedger(account: MockAccount, p: Scoped<Payment>) {
  account.available += p.amount;
  const entry: Scoped<LedgerEntry> = {
    id: newId(),
    accountId: account.id,
    account: 'available',
    amount: p.amount,
    kind: 'topup_online',
    ref: p.id,
    memo: 'شارژ آنلاین',
    createdAt: p.paidAt ?? nowIso(),
  };
  db.ledger.unshift(entry);
}

const SELLER = {
  name: 'شرکت فناوری پیام‌رسان تکما',
  nationalId: '14012345678',
  economicCode: '411112223334',
  address: 'تهران، خیابان ولیعصر، پلاک ۱۲۰۰',
  postalCode: '1966843311',
};

function nextInvoiceNumber() {
  const max = db.invoices.reduce((m, i) => Math.max(m, Number(/(\d+)$/.exec(i.number)?.[1] ?? 0)), 1040);
  return `TK-1405-${String(max + 1).padStart(5, '0')}`;
}

/** Credits the wallet exactly once, issues the invoice and tells the members. */
export function settlePayment(p: Scoped<Payment>, account: MockAccount) {
  if (p.status !== 'pending') return;
  const k = kycOf(account);
  p.status = 'paid';
  p.paidAt = nowIso();
  p.refNumber = String(Math.floor(100_000_000 + Math.random() * 899_999_999));
  p.cardMasked = '6037-99**-****-4421';
  p.redirectUrl = null;
  const invoice: Scoped<Invoice> = {
    id: newId(),
    accountId: account.id,
    number: nextInvoiceNumber(),
    kind: 'prepayment',
    amount: p.amount,
    description: 'پیش‌پرداخت شارژ کیف پول پیامک',
    paymentId: p.id,
    refNumber: p.refNumber,
    seller: SELLER,
    buyer: {
      name: account.legalName ?? account.name,
      nationalId: k.company?.status === 'verified' ? k.company.nationalId : null,
      economicCode: k.company?.status === 'verified' ? k.company.economicCode : null,
      address: k.address ? `${k.address.province}، ${k.address.city}، ${k.address.line}` : null,
      postalCode: k.address?.postalCode ?? null,
    },
    issuedAt: nowIso(),
  };
  p.invoiceId = invoice.id;
  db.invoices.unshift(invoice);
  creditLedger(account, p);
  const toman = new Intl.NumberFormat('fa-IR').format(p.amount / 10);
  notifyMembers(account, { kind: 'payment_paid', title: `پرداخت ${toman} تومانی موفق بود`, body: 'کیف پول شارژ شد.', link: '/wallet' }, 'wallet.read');
  recordActivity(account, null, 'payment.paid', 'payment', p.id);
  journalPayment(p, invoice);
}

/** verifyPayment: settles a pending payment by what the gateway answered. */
export function verifyWithGateway(p: Scoped<Payment>, account: MockAccount, now = Date.now()) {
  if (p.status !== 'pending') return;
  const s = sessionOfPayment(p.id);
  const outcome = s?.outcome ?? null;
  if (outcome === 'ok') settlePayment(p, account);
  else if (outcome === 'delayed') {
    if (now - (s?.outcomeAt ?? now) >= DELAYED_SETTLEMENT_MS) settlePayment(p, account);
  } else if (outcome === 'canceled' || outcome === 'failed') {
    p.status = outcome;
    p.failureCode = outcome === 'canceled' ? 'canceled_by_user' : 'bank_declined';
    p.redirectUrl = null;
    if (outcome === 'failed') p.cardMasked = '6219-86**-****-1203';
    journalPayment(p);
  } else if (now - new Date(p.createdAt).getTime() > PAYMENT_TTL_MS) {
    p.status = 'expired';
    p.redirectUrl = null;
    journalPayment(p);
  }
}
