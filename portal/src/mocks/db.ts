/**
 * In-memory Portal API state for mock mode (browser) and tests (node).
 * Seeded deterministically (src/mocks/seed.ts) relative to "now", so the
 * dashboard always shows the last 30 days; resetDb() restores the seed.
 *
 * Every per-account record carries `accountId`: handlers must filter by the
 * session's active account (ids of another account answer 404, like the API).
 */
import type {
  Account,
  ActivityEntry,
  ApiKey,
  ApiLog,
  ContactField,
  Contact,
  ContactGroup,
  InboundMessage,
  Invoice,
  KycDocument,
  LedgerEntry,
  Line,
  LineRequest,
  Message,
  MessageEvent,
  MessageRequest,
  Notification,
  NotificationPreferences,
  Payment,
  Role,
  Template,
  Ticket,
  TicketMessage,
  Topup,
  User,
  Webhook,
  WebhookDelivery,
} from '@/api/generated/model';
import { seed } from './seed';

export type Scoped<T> = T & { accountId: string };

export interface MockUser extends User {
  password: string;
}

export interface MockAccount extends Account {
  /** Rial balances of the wallet. */
  available: number;
  held: number;
  lowBalanceThreshold: number;
  emailUnverifiedAlert?: boolean;
  /** Level-2 step progress for the KYC wizard. */
  commitmentSigned: boolean;
  livenessPassed: boolean;
}

export interface MockMembership {
  userId: string;
  accountId: string;
  role: Role;
  joinedAt: string;
}

export interface MockInvitation {
  id: string;
  accountId: string;
  mobile: string;
  role: Role;
  invitedBy: string;
  createdAt: string;
  expiresAt: string;
  status: 'pending' | 'accepted' | 'declined' | 'revoked';
}

export interface MockOtpChallenge {
  mobile: string;
  purpose: 'signup' | 'login' | 'reset' | 'commitment';
  expiresAt: number;
  attempts: number;
}

export interface MockMessage extends Scoped<Message> {
  body: string;
  events: MessageEvent[];
}

export interface MockTicket extends Scoped<Ticket> {
  messages: TicketMessage[];
}

export interface MockNotification extends Scoped<Notification> {
  userId: string;
}

export interface MockDb {
  users: MockUser[];
  accounts: MockAccount[];
  memberships: MockMembership[];
  invitations: MockInvitation[];
  /** Sessions of other devices, for the sessions list (the current one is the mock session). */
  otherSessions: { id: string; userId: string; ip: string; userAgent: string; remember: boolean; createdAt: string; lastSeenAt: string }[];
  otpChallenges: Map<string, MockOtpChallenge>;
  totpChallenges: Map<string, { userId: string; remember: boolean; expiresAt: number }>;
  pendingTotpSecrets: Map<string, string>;
  preferences: Map<string, NotificationPreferences>;

  ledger: Scoped<LedgerEntry>[];
  payments: Scoped<Payment>[];
  invoices: Scoped<Invoice>[];
  topups: Scoped<Topup>[];
  kycDocuments: Scoped<KycDocument>[];
  templates: Scoped<Template>[];
  lines: Scoped<Line>[];
  lineRequests: Scoped<LineRequest>[];
  requests: Scoped<MessageRequest>[];
  messages: MockMessage[];
  inbound: Scoped<InboundMessage>[];
  contacts: Scoped<Contact>[];
  groups: Scoped<ContactGroup>[];
  fields: Scoped<ContactField>[];
  apiKeys: Scoped<ApiKey>[];
  webhooks: Scoped<Webhook>[];
  deliveries: (Scoped<WebhookDelivery> & { webhookId: string })[];
  apiLogs: Scoped<ApiLog>[];
  tickets: MockTicket[];
  notifications: MockNotification[];
  activity: Scoped<ActivityEntry>[];
}

/** The seeded demo users (mock login hint and tests). */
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

export let db: MockDb = seed();

export function resetDb() {
  db = seed();
}

export const nowIso = () => new Date().toISOString().replace(/\.\d{3}Z$/, 'Z');
export const newId = () => crypto.randomUUID();

export function scoped<T extends { accountId: string }>(items: readonly T[], accountId: string): T[] {
  return items.filter((i) => i.accountId === accountId);
}

/** Strips the mock-only `accountId` (and other given keys) from a record. */
export function strip<T extends { accountId: string }, K extends keyof T = never>(item: T, ...keys: K[]): Omit<T, 'accountId' | K> {
  const copy: Record<string, unknown> = { ...item };
  delete copy.accountId;
  for (const k of keys) delete copy[k as string];
  return copy as Omit<T, 'accountId' | K>;
}

export function publicUser(u: MockUser): User {
  const { password: _p, ...rest } = u;
  return rest;
}

export function publicAccount(a: MockAccount): Account {
  const { available: _a, held: _h, lowBalanceThreshold: _l, emailUnverifiedAlert: _e, commitmentSigned: _c, livenessPassed: _v, ...rest } = a;
  return rest;
}
