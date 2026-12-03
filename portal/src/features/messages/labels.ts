import type { MessageRequest, MessageRequestKind, MessageRequestSource, MessageStatus } from '@/api/generated/model';
import { messageStatusGroup, messageStatusLabel } from '@/lib/labels';

/** Status filter chips of the messages report (one status at a time, as the API). */
export const STATUS_FILTERS: { value: MessageStatus | 'all'; label: string }[] = [
  { value: 'all', label: 'همه' },
  { value: 'DELIVERED', label: messageStatusLabel.DELIVERED.label },
  { value: 'SENT_TO_OPERATOR', label: messageStatusLabel.SENT_TO_OPERATOR.label },
  { value: 'ACCEPTED', label: messageStatusLabel.ACCEPTED.label },
  { value: 'DEFERRED', label: messageStatusLabel.DEFERRED.label },
  { value: 'UNDELIVERED', label: messageStatusLabel.UNDELIVERED.label },
  { value: 'EXPIRED', label: messageStatusLabel.EXPIRED.label },
  { value: 'REJECTED_BLACKLIST', label: messageStatusLabel.REJECTED_BLACKLIST.label },
  { value: 'CANCELED', label: messageStatusLabel.CANCELED.label },
];

export const requestKindLabel: Record<MessageRequestKind, string> = { sms: 'پیامک', p2p: 'نظیربه‌نظیر', otp: 'کد تأیید' };
export const requestSourceLabel: Record<MessageRequestSource, string> = { panel: 'پنل', api: 'API' };

/** Statuses that have not reached a final state. */
export const isPending = (s: MessageStatus) => messageStatusGroup(s) === 'pending';

/** Statuses a cancel still stops. */
export const NOT_SENT: MessageStatus[] = ['ACCEPTED', 'DEFERRED', 'QUEUED'];

export interface RequestProgress {
  delivered: number;
  pending: number;
  failed: number;
  canceled: number;
  /** Accepted messages (recipients − rejected). */
  total: number;
  /** Messages a cancel would stop. */
  waiting: number;
}

export function requestProgress(r: Pick<MessageRequest, 'statusCounts' | 'recipients' | 'rejected'>): RequestProgress {
  const p: RequestProgress = { delivered: 0, pending: 0, failed: 0, canceled: 0, total: Math.max(0, r.recipients - r.rejected), waiting: 0 };
  for (const [status, n] of Object.entries(r.statusCounts)) {
    const s = status as MessageStatus;
    if (!messageStatusLabel[s]) continue;
    p[messageStatusGroup(s)] += n;
    if (NOT_SENT.includes(s)) p.waiting += n;
  }
  return p;
}
