import { normalizeMobile } from '@tekma/ui/format';
import type { SmsSendRequest } from '@/api/generated/model';
import { parseRecipients, type ParsedRecipients } from './recipients';
import { smsInfo } from './sms';

export type AudienceMode = 'numbers' | 'groups' | 'file' | 'p2p';

export interface P2pRow {
  id: string;
  recipient: string;
  body: string;
}

/** A group created from an uploaded file (the «فایل» audience). */
export interface FileGroup {
  id: string;
  name: string;
  size: number;
  fileName: string;
}

/** Everything the send wizard collects; kept whole across steps and errors. */
export interface SendDraft {
  mode: AudienceMode;
  numbersText: string;
  groupIds: string[];
  fileGroup: FileGroup | null;
  p2p: P2pRow[];
  /** Line number; null until the lines load (then the default line). */
  sender: string | null;
  body: string;
  when: 'now' | 'later';
  sendAt: Date | null;
  /** The user's choice; forced on when the account cannot send live. */
  sandbox: boolean;
}

let rowSeq = 0;
export const newRow = (recipient = '', body = ''): P2pRow => ({ id: `row-${++rowSeq}`, recipient, body });

export const emptyDraft = (): SendDraft => ({
  mode: 'numbers',
  numbersText: '',
  groupIds: [],
  fileGroup: null,
  p2p: [newRow(), newRow()],
  sender: null,
  body: '',
  when: 'now',
  sendAt: null,
  sandbox: false,
});

/** P2P rows the user actually filled in. */
export const filledRows = (rows: readonly P2pRow[]) => rows.filter((r) => r.recipient.trim() || r.body.trim());

export interface AudienceSummary {
  /** Recipients known on the client (exact for numbers and P2P, group sizes summed otherwise). */
  count: number;
  /** Group sizes may overlap: the count is an upper bound. */
  approximate: boolean;
  parsed: ParsedRecipients | null;
  ready: boolean;
}

export function audienceSummary(d: SendDraft, groupSizes: ReadonlyMap<string, number>): AudienceSummary {
  switch (d.mode) {
    case 'numbers': {
      const parsed = parseRecipients(d.numbersText);
      return { count: parsed.valid.length, approximate: false, parsed, ready: parsed.valid.length > 0 };
    }
    case 'groups': {
      const count = d.groupIds.reduce((n, id) => n + (groupSizes.get(id) ?? 0), 0);
      return { count, approximate: d.groupIds.length > 1, parsed: null, ready: d.groupIds.length > 0 };
    }
    case 'file':
      return { count: d.fileGroup?.size ?? 0, approximate: false, parsed: null, ready: !!d.fileGroup && d.fileGroup.size > 0 };
    case 'p2p': {
      const rows = filledRows(d.p2p);
      const ok = rows.length > 0 && rows.every((r) => normalizeMobile(r.recipient) && r.body.trim() && !smsInfo(r.body).tooLong);
      return { count: rows.length, approximate: false, parsed: null, ready: ok };
    }
  }
}

/** The message step is complete. */
export function messageReady(d: SendDraft): boolean {
  if (!d.sender) return false;
  if (d.mode === 'p2p') return true;
  return d.body.trim().length > 0 && !smsInfo(d.body).tooLong;
}

export const MIN_SCHEDULE_MS = 5 * 60_000;
export const MAX_SCHEDULE_MS = 30 * 86_400_000;

export function timingReady(d: SendDraft, now = Date.now()): boolean {
  if (d.when === 'now') return true;
  return !!d.sendAt && d.sendAt.getTime() > now && d.sendAt.getTime() <= now + MAX_SCHEDULE_MS;
}

/** The API request of a draft (null while the audience is empty). */
export function buildRequest(d: SendDraft, parsed: ParsedRecipients | null): SmsSendRequest | null {
  const base: SmsSendRequest = {
    ...(d.sender ? { sender: d.sender } : {}),
    ...(d.when === 'later' && d.sendAt ? { sendAt: d.sendAt.toISOString() } : {}),
    sandbox: d.sandbox,
  };
  switch (d.mode) {
    case 'numbers':
      // Invalid tokens go too: the server lists them as skipped, the client already counted them.
      return parsed && parsed.valid.length ? { ...base, recipients: [...parsed.valid, ...parsed.invalid], body: d.body } : null;
    case 'groups':
      return d.groupIds.length ? { ...base, groupIds: d.groupIds, body: d.body } : null;
    case 'file':
      return d.fileGroup ? { ...base, groupIds: [d.fileGroup.id], body: d.body } : null;
    case 'p2p': {
      const rows = filledRows(d.p2p);
      return rows.length ? { ...base, p2p: rows.map((r) => ({ recipient: r.recipient.trim(), body: r.body })) } : null;
    }
  }
}
