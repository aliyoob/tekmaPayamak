/**
 * What the KYC wizard shows, derived from KycState (pure, tested): the panel
 * of the step to do now, the steps of the stepper, the documents a manual
 * case needs and whether a background check is running (poll GET /kyc).
 */
import type { KycDocumentType, KycReasonCode, KycState, KycStep, KycStepKey } from '@/api/generated/model';

export type Panel =
  | { kind: 'checking' }
  | { kind: 'identity' }
  | { kind: 'identity-rejected'; reason: KycReasonCode }
  | { kind: 'company' }
  | { kind: 'company-checking' }
  | { kind: 'company-rejected'; reason: KycReasonCode }
  | { kind: 'documents'; level: number; reason: KycReasonCode | null }
  | { kind: 'liveness' }
  | { kind: 'commitment' }
  | { kind: 'review'; level: number }
  | { kind: 'in-review'; level: number }
  | { kind: 'done' };

const step = (s: KycState, key: KycStepKey) => s.steps.find((x) => x.key === key);

/** The person check is running (identity waiting while the account is `checking`). */
export const personChecking = (s: KycState) => s.status === 'checking' || (step(s, 'identity')?.status === 'waiting' && !step(s, 'review'));

/** The company check is running (company waiting and the registry has not answered yet). */
export const companyChecking = (s: KycState) => step(s, 'company')?.status === 'waiting' && !!s.company && s.company.status === null;

/** Poll GET /kyc every 2s while a background check runs. */
export const shouldPoll = (s: KycState | undefined) => !!s && (personChecking(s) || companyChecking(s));

function panelOf(st: KycStep, s: KycState): Panel {
  switch (st.key) {
    case 'identity':
      return st.status === 'failed' && st.reason ? { kind: 'identity-rejected', reason: st.reason } : { kind: 'identity' };
    case 'company':
      return st.status === 'failed' && st.reason ? { kind: 'company-rejected', reason: st.reason } : { kind: 'company' };
    case 'documents':
      return { kind: 'documents', level: st.level, reason: st.reason ?? documentsContext(s) };
    case 'liveness':
      return { kind: 'liveness' };
    case 'commitment':
      return { kind: 'commitment' };
    case 'review':
      return st.status === 'waiting' ? { kind: 'in-review', level: st.level } : { kind: 'review', level: st.level };
    default:
      return { kind: 'done' };
  }
}

/** Why the case went manual (shown above the documents): a failed identity, liveness or signatory match. */
function documentsContext(s: KycState): KycReasonCode | null {
  const failed = s.steps.find((x) => x.status === 'failed' && x.reason && x.key !== 'documents');
  if (failed?.reason) return failed.reason;
  if (s.company && s.company.signatoryMatch === false) return 'not_signatory';
  return null;
}

/** The panel of the step to do now. */
export function activePanel(s: KycState): Panel {
  if (personChecking(s)) return { kind: 'checking' };
  const current = s.steps.find((x) => x.status === 'current');
  if (current) return panelOf(current, s);
  // A failed step the customer can redo (identity or company rejected, a rejected document).
  const failed = s.steps.find((x) => x.status === 'failed' && (x.key === 'identity' ? s.status === 'rejected' : x.key !== 'liveness'));
  if (failed) return panelOf(failed, s);
  if (companyChecking(s)) return { kind: 'company-checking' };
  const review = s.steps.find((x) => x.key === 'review' && x.status === 'waiting');
  if (review) return { kind: 'in-review', level: review.level };
  if (s.level >= 2) return { kind: 'done' };
  // Something is waiting on our side without a review (e.g. a company case under review).
  const waiting = s.steps.find((x) => x.status === 'waiting');
  if (waiting) return { kind: 'in-review', level: waiting.level };
  return { kind: 'done' };
}

/** The level the customer works towards now. */
export const targetLevel = (s: KycState) => (s.level >= 1 ? 2 : 1);

/** The steps of the stepper: the whole path before level 1 is done (so the journey is visible), then identity + level 2. */
export function wizardSteps(s: KycState): KycStep[] {
  if (targetLevel(s) === 1) return s.steps;
  return s.steps.filter((x) => x.level === 2 || x.key === 'identity');
}

/** Share of the whole path that is done (0–1), for the progress ring. */
export function progressOf(s: KycState): number {
  if (s.level >= 2) return 1;
  const steps = s.steps.filter((x) => x.key !== 'mobile');
  if (steps.length === 0) return 0;
  const done = steps.filter((x) => x.status === 'done').length;
  return Math.min(1, (done + 0.15) / (steps.length + 0.15));
}

/** Document types a manual case needs at a level (mirrors internal/kyc/state.go requiredDocs). */
export function requiredDocTypes(s: KycState, level: number): KycDocumentType[] {
  const out: KycDocumentType[] = [];
  if (level <= 1 || !s.livenessPassed) out.push('national_card', 'selfie');
  if (level === 2 && s.accountType === 'company' && s.company?.signatoryMatch !== true) out.push('official_gazette', 'letterhead_introduction');
  return out;
}

export const OPTIONAL_DOC_TYPES: KycDocumentType[] = ['business_license', 'enamad', 'other'];
