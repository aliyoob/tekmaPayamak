import { describe, expect, it } from 'vitest';
import {
  KycCheckKind,
  KycCheckOutcome,
  KycDocumentStatus,
  KycDocumentType,
  KycQueueFilter,
  KycReasonCode,
  KycReviewDecision,
  KycRiskFlag,
  KycSubjectStatus,
  PaymentStatus,
} from '@/api/kyc/model';
import { requestedLevel } from '@/features/kyc/kyc-queue';
import {
  CASE_REJECT_REASONS,
  DOCUMENT_REJECT_REASONS,
  fourEyesText,
  kycCaseDocumentTypeLabel,
  kycCheckKindLabel,
  kycCheckOutcomeLabel,
  kycDocumentStatusLabel,
  kycQueueFilterLabel,
  kycReasonCustomerText,
  kycReasonLabel,
  kycReviewDecisionLabel,
  kycRiskFlagHint,
  kycRiskFlagLabel,
  kycSubjectStatusLabel,
  maskNationalCode,
  missingStepsText,
  paymentStatusLabel,
} from './labels-kyc';

const persian = /[؀-ۿ]/;

describe('kyc labels', () => {
  it('labels every enum value of kyc.yaml in Persian', () => {
    for (const [values, labels] of [
      [Object.values(KycReasonCode), kycReasonLabel],
      [Object.values(KycReasonCode), kycReasonCustomerText],
      [Object.values(KycRiskFlag), kycRiskFlagLabel],
      [Object.values(KycRiskFlag), kycRiskFlagHint],
      [Object.values(KycQueueFilter), kycQueueFilterLabel],
      [Object.values(KycCheckKind), kycCheckKindLabel],
      [Object.values(KycCheckOutcome), kycCheckOutcomeLabel],
      [Object.values(KycSubjectStatus), kycSubjectStatusLabel],
      [Object.values(KycDocumentType), kycCaseDocumentTypeLabel],
      [Object.values(KycDocumentStatus), kycDocumentStatusLabel],
      [Object.values(KycReviewDecision), kycReviewDecisionLabel],
      [Object.values(PaymentStatus), paymentStatusLabel],
    ] as [string[], Record<string, string>][]) {
      for (const v of values) expect(labels[v], v).toMatch(persian);
    }
  });

  it('offers only defined reason codes to reviewers', () => {
    for (const r of [...DOCUMENT_REJECT_REASONS, ...CASE_REJECT_REASONS]) expect(Object.values(KycReasonCode)).toContain(r);
    // An outage is never a reason an admin gives.
    expect(CASE_REJECT_REASONS).not.toContain('provider_unavailable');
  });

  it('turns the kyc_incomplete detail into Persian steps', () => {
    expect(missingStepsText('missing: commitment, company, documents.official_gazette')).toBe('امضای تعهدنامه، ثبت و استعلام شرکت، مدرک «روزنامه رسمی»');
    expect(missingStepsText('something else')).toBeNull();
    expect(missingStepsText(undefined)).toBeNull();
  });

  it('explains four-eyes refusals by the server detail', () => {
    expect(fourEyesText('you gave the first approval yourself')).toMatch(/خودتان/);
    expect(fourEyesText('the same admin issued the credentials of both approvers')).toMatch(/یک ادمین/);
    expect(fourEyesText('')).toBeNull();
  });

  it('masks a national code but keeps its ends', () => {
    expect(maskNationalCode('0012345679')).toBe('0012•••679');
    expect(maskNationalCode('123')).toBe('•••');
  });

  it('derives the level a case asks for', () => {
    expect(requestedLevel({ reviewLevel: 2, kycStatus: 'verified', kycLevel: 1 })).toBe(2);
    expect(requestedLevel({ reviewLevel: null, kycStatus: 'pending', kycLevel: 0 })).toBe(1);
    expect(requestedLevel({ reviewLevel: null, kycStatus: 'verified', kycLevel: 2 })).toBeNull();
  });
});
