/**
 * KYC (minimal): GET /kyc derived from the account's level and status.
 * TODO(kyc agent): person/company inquiries, postal lookup, liveness,
 * documents, commitment and submit — the generated faker handlers answer
 * those until then.
 */
import type { KycState, KycStep } from '@/api/generated/model';
import { db, scoped, strip, type MockAccount } from '../db';
import { json, route } from '../http';

export function kycStateOf(a: MockAccount): KycState {
  const company = a.type === 'company';
  const l1Done = a.kycLevel >= 1;
  const l2Done = a.kycLevel >= 2;
  const inReview = a.kycStatus === 'pending';
  const steps: KycStep[] = [
    { key: 'mobile', level: 1, status: 'done' },
    { key: 'identity', level: 1, status: l1Done ? 'done' : a.kycStatus === 'checking' ? 'waiting' : a.kycStatus === 'rejected' ? 'failed' : 'current' },
    ...(company ? [{ key: 'company' as const, level: 1, status: l1Done ? ('done' as const) : ('todo' as const) }] : []),
    { key: 'liveness', level: 2, status: l2Done || a.livenessPassed ? 'done' : l1Done ? 'current' : 'todo' },
    { key: 'documents', level: 2, status: l2Done ? 'done' : inReview ? 'waiting' : 'todo' },
    { key: 'commitment', level: 2, status: l2Done || a.commitmentSigned ? 'done' : 'todo' },
    { key: 'review', level: 2, status: l2Done ? 'done' : inReview ? 'waiting' : 'todo' },
  ];
  return {
    level: a.kycLevel,
    status: a.kycStatus,
    accountType: a.type,
    steps,
    person: l1Done ? { fullName: a.type === 'individual' ? a.name : 'سارا محمدی', nationalCodeMasked: '00******21', birthDate: '1368/04/12' } : null,
    company:
      company && l1Done
        ? { nationalId: '10320887766', name: a.legalName, registrationNumber: '48211', status: 'active', signatoryMatch: true, economicCode: '411998877665' }
        : null,
    address: l1Done ? { postalCode: '8173645111', province: 'اصفهان', city: 'اصفهان', line: 'خیابان چهارباغ بالا، پلاک ۴۲' } : null,
    rejection: a.kycStatus === 'rejected' ? 'identity_mismatch' : null,
    attemptsLeft: 3,
    commitmentSigned: a.commitmentSigned || l2Done,
    livenessPassed: a.livenessPassed || l2Done,
    documents: scoped(db.kycDocuments, a.id).map((d) => strip(d)),
  };
}

export const kycHandlers = [route('get', '/kyc', 'session', ({ account }) => json<KycState>(kycStateOf(account)))];
