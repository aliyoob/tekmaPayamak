/** The stateful KYC mock follows the server's fake rules (docs/handoff/portal-progress-kyc.md). */
import { describe, expect, it } from 'vitest';
import type { KycState, OtpChallenge } from '@/api/generated/model';
import { DEMO } from '@/mocks/db';
import { loginAs } from '@/mocks/http';

const API = 'http://localhost:3001/portal/v1';

function client(mobile: string) {
  const s = loginAs(mobile);
  const call = async <T>(method: string, path: string, body?: unknown) => {
    const res = await fetch(`${API}${path}`, {
      method,
      headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': s.csrfToken },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    const text = await res.text();
    return { status: res.status, body: (text ? JSON.parse(text) : null) as T };
  };
  return call;
}

const person = (birthDate: string, extra: Record<string, unknown> = {}) => ({
  nationalCode: '0012345679',
  birthDate,
  postalCode: '1234567890',
  consent: true,
  ...extra,
});

describe('KYC mock', () => {
  it('verifies level 1 for an ordinary birth day', async () => {
    const call = client(DEMO.fresh.mobile);
    const started = await call<KycState>('POST', '/kyc/person', person('1370/05/12'));
    expect(started.status).toBe(202);
    expect(started.body.status).toBe('checking');
    const after = await call<KycState>('GET', '/kyc');
    expect(after.body.level).toBe(1);
    expect(after.body.status).toBe('verified');
    expect(after.body.person?.fullName).toBeTruthy();
    expect(after.body.steps.find((s) => s.key === 'identity')?.status).toBe('done');
  });

  it('sends a Shahkar mismatch (birth day 13) to manual review with documents', async () => {
    const call = client(DEMO.fresh.mobile);
    await call('POST', '/kyc/person', person('1370/05/13'));
    const s = (await call<KycState>('GET', '/kyc')).body;
    expect(s.status).toBe('pending');
    expect(s.rejection).toBe('shahkar_mismatch');
    expect(s.steps.find((x) => x.key === 'documents')?.status).toBe('current');
  });

  it('rejects a deceased person (birth day 14) and counts the attempt', async () => {
    const call = client(DEMO.fresh.mobile);
    await call('POST', '/kyc/person', person('1370/05/14'));
    const s = (await call<KycState>('GET', '/kyc')).body;
    expect(s.status).toBe('rejected');
    expect(s.rejection).toBe('deceased');
    expect(s.attemptsLeft).toBe(2);
  });

  it('validates the national code checksum, age and consent', async () => {
    const call = client(DEMO.fresh.mobile);
    expect((await call<{ code: string }>('POST', '/kyc/person', person('1370/05/12', { nationalCode: '0012345678' }))).body.code).toBe('invalid_national_code');
    expect((await call<{ code: string }>('POST', '/kyc/person', person('1400/01/01'))).body.code).toBe('under_age');
    expect((await call<{ code: string }>('POST', '/kyc/person', person('1370/05/12', { consent: false }))).body.code).toBe('consent_required');
  });

  it('signs the commitment with an SMS code (empty body first)', async () => {
    const call = client(DEMO.owner.mobile);
    const challenge = await call<OtpChallenge>('POST', '/kyc/commitment');
    expect(challenge.status).toBe(202);
    const bad = await call<{ code: string }>('POST', '/kyc/commitment', { challengeId: challenge.body.challengeId, code: '00000' });
    expect(bad.body.code).toBe('invalid_code');
    const ok = await call<KycState>('POST', '/kyc/commitment', { challengeId: challenge.body.challengeId, code: '12345' });
    expect(ok.status).toBe(200);
    expect(ok.body.commitmentSigned).toBe(true);
  });

  it('checks a company and asks for documents when the representative is not a signatory', async () => {
    const call = client(DEMO.owner.mobile);
    expect((await call<KycState>('POST', '/kyc/company', { nationalId: '10100000137', consent: true })).status).toBe(202);
    const s = (await call<KycState>('GET', '/kyc')).body;
    expect(s.company?.signatoryMatch).toBe(false);
    expect(s.steps.find((x) => x.key === 'company')?.status).toBe('done');
    expect(s.steps.some((x) => x.key === 'documents' && x.level === 2)).toBe(true);
  });
});
