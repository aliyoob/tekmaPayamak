/** The seeded demo users of mock mode (login hint, tests). Tiny on purpose: the login page loads it lazily in mock mode only. */
export const DEMO_PASSWORD = 'Tekma1234';
export const DEMO = {
  /** Owner of an active company account with 30 days of traffic (and a developer seat elsewhere). */
  owner: { mobile: '989121234567', local: '09121234567', name: 'سارا محمدی' },
  /** Just signed up: KYC level 0, empty wallet — the getting-started state. */
  fresh: { mobile: '989129876543', local: '09129876543', name: 'علی رضایی' },
  /** Two-step verification on; level 2 in review; low balance. */
  totp: { mobile: '989351112233', local: '09351112233', name: 'مریم کاظمی' },
} as const;

/** OTP codes: any 5 digits works in mock mode except this one (→ invalid_code). */
export const MOCK_BAD_OTP = '00000';
/** Authenticator codes: any 6 digits except this one. */
export const MOCK_BAD_TOTP = '000000';
