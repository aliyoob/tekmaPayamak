import { describe, expect, it } from 'vitest';
import { ApiError, setCsrfToken } from '@/api/fetcher';
import { cancelMessageRequest, getMessageRequest, quoteSms, sendSms } from '@/api/generated/messaging/messaging';
import { db, DEMO } from '@/mocks/db';
import { loginAs } from '@/mocks/http';

function asOwner() {
  setCsrfToken(loginAs(DEMO.owner.mobile).csrfToken);
  return db.accounts.find((a) => a.name === 'فروشگاه نارنج')!;
}

describe('messaging mock (panel intake)', () => {
  it('quotes like the backend: parts by encoding, net + 10% VAT + 40 rial levy per part, skipped recipients', async () => {
    asOwner();
    const q = await quoteSms({ sender: '2000660110', recipients: ['09121234567', '۰۹۱۲۱۲۳۴۵۶۷', '02188776655', '0912'], body: 'س'.repeat(71) });
    expect(q).toMatchObject({ recipients: 1, parts: 2, partsPerMessage: 2, encoding: 'ucs2', characters: 71, net: 2_320, vat: 232, levy: 80, total: 2_632 });
    expect(q.issues.map((i) => i.reason)).toEqual(['duplicate', 'landline', 'invalid']);
    expect(q.lineClass).toBe('service');
  });

  it('prices a sandbox quote at zero and warns about opt-out text on advertising lines', async () => {
    asOwner();
    const q = await quoteSms({ sender: '30001234', recipients: ['09121234567'], body: 'حراج زمستانه', sandbox: true });
    expect(q.total).toBe(0);
    expect(q.warnings).toEqual(expect.arrayContaining(['opt_out_missing', 'sandbox']));
  });

  it('replays the same Idempotency-Key and refuses it for another body', async () => {
    asOwner();
    const before = db.requests.length;
    const body = { recipients: ['09121234567'], body: 'سلام' };
    const a = await sendSms(body, { 'Idempotency-Key': 'test-key-0001' });
    const b = await sendSms(body, { 'Idempotency-Key': 'test-key-0001' });
    expect(b.requestIds).toEqual(a.requestIds);
    expect(db.requests.length).toBe(before + 1);
    await expect(sendSms({ ...body, body: 'دیگر' }, { 'Idempotency-Key': 'test-key-0001' })).rejects.toMatchObject({ code: 'idempotency_key_reused' });
  });

  it('cancels a scheduled send and refunds the hold', async () => {
    const account = asOwner();
    const available = account.available;
    const sendAt = new Date(Date.now() + 2 * 86_400_000).toISOString();
    const r = await sendSms(
      { sender: '2000660110', recipients: ['09121234567', '09351112233'], body: 'یادآوری نوبت', sendAt },
      { 'Idempotency-Key': 'test-key-0002' },
    );
    expect(r.status).toBe('scheduled');
    expect(account.available).toBe(available - r.totalPrice);
    expect(account.held).toBeGreaterThanOrEqual(r.totalPrice);
    const canceled = await cancelMessageRequest(r.requestIds[0]!);
    expect(canceled.canceledAt).toBeTruthy();
    expect(canceled.statusCounts).toEqual({ CANCELED: 2 });
    expect(account.available).toBe(available);
    await expect(cancelMessageRequest(r.requestIds[0]!)).rejects.toMatchObject({ code: 'not_cancelable' });
    expect((await getMessageRequest(r.requestIds[0]!)).statusCounts).toEqual({ CANCELED: 2 });
  });

  it('needs KYC level 1 for a live send but always allows sandbox', async () => {
    setCsrfToken(loginAs(DEMO.fresh.mobile).csrfToken);
    const err = await sendSms({ recipients: ['09121234567'], body: 'test' }, { 'Idempotency-Key': 'test-key-0003' }).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe('kyc_required');
    const ok = await sendSms({ recipients: ['09121234567'], body: 'test', sandbox: true }, { 'Idempotency-Key': 'test-key-0004' });
    expect(ok).toMatchObject({ sandbox: true, totalPrice: 0, accepted: 1 });
  });
});
