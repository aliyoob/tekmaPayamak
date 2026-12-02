/**
 * Form model for the per-kind ProviderConfig union (core.yaml). Each kind has
 * its own fields; empty optional values are omitted so the server applies
 * the spec defaults (the fake keeps its running value instead).
 */
import { z } from 'zod';
import type { ProviderConfig, ProviderKind, ProviderRejectionStatus } from '@/api/core/model';
import { normalizeMobile } from '@/lib/format';

export const OFFICIAL_PISHGAM_URL = 'https://smsapi.pishgamrayan.com';

const optInt = (min: number, max: number) => z.number().int().min(min, `حداقل ${min}`).max(max, `حداکثر ${max}`).nullable();

const pishgam = {
  baseUrl: z
    .string()
    .trim()
    .refine((v) => v === '' || /^https?:\/\/[^\s/$.?#].[^\s]*$/i.test(v), 'نشانی معتبر http(s) وارد کنید.'),
  timeoutSeconds: optInt(1, 60),
};

export const configFormSchema = z.discriminatedUnion('kind', [
  z.object({ kind: z.literal('pishgamrayan_ws'), ...pishgam }),
  z.object({ kind: z.literal('pishgamrayan_smart'), ...pishgam }),
  z.object({
    kind: z.literal('smpp'),
    host: z.string().trim().min(1, 'میزبان را وارد کنید.').max(253),
    // Required in core.yaml (default 2775); superRefine keeps the form type `number | null`.
    port: optInt(1, 65535).superRefine((v, ctx) => {
      if (v === null) ctx.addIssue({ code: 'custom', message: 'پورت را وارد کنید.' });
    }),
    systemId: z.string().trim().min(1, 'system_id را وارد کنید.').max(15, 'حداکثر ۱۵ نویسه.'),
    systemType: z.string().max(12, 'حداکثر ۱۲ نویسه.'),
    bindType: z.enum(['trx', 'tx_rx']),
    binds: optInt(1, 16),
    tps: optInt(1, 10000),
    windowSize: optInt(1, 1000),
    enquireLinkSeconds: optInt(5, 300),
    sourceTon: optInt(0, 6),
    sourceNpi: optInt(0, 18),
    destTon: optInt(0, 6),
    destNpi: optInt(0, 18),
    concatMode: z.enum(['udh8', 'udh16', 'sar', 'payload']),
    egressNote: z.string().max(500),
  }),
  z.object({
    kind: z.literal('fake'),
    autoDeliver: z.boolean(),
    autoDeliverAfter: z
      .string()
      .trim()
      .refine((v) => v === '' || /^(\d+(\.\d+)?(ns|us|µs|ms|s|m|h))+$/.test(v), 'مدت Go مثل 10s یا 1m30s.'),
    reject: z.array(
      z.object({
        msisdn: z.string().refine((v) => normalizeMobile(v) !== null, 'شماره نامعتبر'),
        status: z.enum(['REJECTED_BLACKLIST', 'REJECTED_CONTENT', 'REJECTED_SENDER', 'REJECTED_INVALID', 'FAILED_PROVIDER', 'FAILED']),
      }),
    ),
    maxRecipientsPerCall: optInt(0, 1_000_000),
    maxTotalParts: optInt(0, 1_000_000),
    inboundPageSize: optInt(0, 1_000_000),
  }),
]);

export type ConfigForm = z.infer<typeof configFormSchema>;

export function emptyConfig(kind: ProviderKind): ConfigForm {
  switch (kind) {
    case 'pishgamrayan_ws':
    case 'pishgamrayan_smart':
      return { kind, baseUrl: '', timeoutSeconds: 30 };
    case 'smpp':
      return {
        kind,
        host: '',
        port: 2775,
        systemId: '',
        systemType: '',
        bindType: 'trx',
        binds: 1,
        tps: 50,
        windowSize: 10,
        enquireLinkSeconds: 30,
        sourceTon: 0,
        sourceNpi: 0,
        destTon: 1,
        destNpi: 1,
        concatMode: 'udh8',
        egressNote: '',
      };
    case 'fake':
      return { kind, autoDeliver: true, autoDeliverAfter: '5s', reject: [], maxRecipientsPerCall: 100, maxTotalParts: 100, inboundPageSize: 100 };
  }
}

export function configToForm(c: ProviderConfig): ConfigForm {
  switch (c.kind) {
    case 'pishgamrayan_ws':
    case 'pishgamrayan_smart':
      return { kind: c.kind, baseUrl: c.baseUrl ?? '', timeoutSeconds: c.timeoutSeconds ?? 30 };
    case 'smpp':
      return {
        kind: 'smpp',
        host: c.host,
        port: c.port ?? 2775,
        systemId: c.systemId,
        systemType: c.systemType ?? '',
        bindType: c.bindType ?? 'trx',
        binds: c.binds ?? 1,
        tps: c.tps ?? 50,
        windowSize: c.windowSize ?? 10,
        enquireLinkSeconds: c.enquireLinkSeconds ?? 30,
        sourceTon: c.sourceTon ?? 0,
        sourceNpi: c.sourceNpi ?? 0,
        destTon: c.destTon ?? 1,
        destNpi: c.destNpi ?? 1,
        concatMode: c.concatMode ?? 'udh8',
        egressNote: c.egressNote ?? '',
      };
    case 'fake':
      return {
        kind: 'fake',
        autoDeliver: c.autoDeliver ?? false,
        autoDeliverAfter: c.autoDeliverAfter ?? '',
        reject: Object.entries(c.reject ?? {}).map(([msisdn, status]) => ({ msisdn: `0${msisdn.slice(2)}`, status: status as ProviderRejectionStatus })),
        maxRecipientsPerCall: c.maxRecipientsPerCall ?? null,
        maxTotalParts: c.maxTotalParts ?? null,
        inboundPageSize: c.inboundPageSize ?? null,
      };
  }
}

function defined<T extends Record<string, unknown>>(o: T): T {
  return Object.fromEntries(Object.entries(o).filter(([, v]) => v !== null && v !== undefined && v !== '')) as T;
}

export function formToConfig(f: ConfigForm): ProviderConfig {
  switch (f.kind) {
    case 'pishgamrayan_ws':
    case 'pishgamrayan_smart':
      return defined({ kind: f.kind, baseUrl: f.baseUrl.replace(/\/+$/, ''), timeoutSeconds: f.timeoutSeconds }) as ProviderConfig;
    case 'smpp':
      return defined({
        kind: 'smpp' as const,
        host: f.host,
        port: f.port,
        systemId: f.systemId,
        systemType: f.systemType,
        bindType: f.bindType,
        binds: f.binds,
        tps: f.tps,
        windowSize: f.windowSize,
        enquireLinkSeconds: f.enquireLinkSeconds,
        sourceTon: f.sourceTon,
        sourceNpi: f.sourceNpi,
        destTon: f.destTon,
        destNpi: f.destNpi,
        concatMode: f.concatMode,
        egressNote: f.egressNote.trim(),
      }) as ProviderConfig;
    case 'fake': {
      // The fake keeps its running value for absent keys, so booleans are always sent.
      const reject = Object.fromEntries(f.reject.map((r) => [normalizeMobile(r.msisdn)!, r.status]));
      return {
        ...defined({
          kind: 'fake' as const,
          autoDeliverAfter: f.autoDeliverAfter,
          maxRecipientsPerCall: f.maxRecipientsPerCall,
          maxTotalParts: f.maxTotalParts,
          inboundPageSize: f.inboundPageSize,
        }),
        autoDeliver: f.autoDeliver,
        ...(f.reject.length ? { reject } : {}),
      } as ProviderConfig;
    }
  }
}

/**
 * The endpoint a stored secret belongs to (core: baseUrl; host, port,
 * systemId). Changing it requires re-entering the secret in the same request.
 */
export function endpointOf(c: ProviderConfig): string {
  switch (c.kind) {
    case 'pishgamrayan_ws':
    case 'pishgamrayan_smart':
      return (c.baseUrl || OFFICIAL_PISHGAM_URL).replace(/\/+$/, '');
    case 'smpp':
      return `${c.host}:${c.port ?? 2775}/${c.systemId}`;
    case 'fake':
      return 'fake';
  }
}

export const secretLabel: Record<ProviderKind, string> = {
  pishgamrayan_ws: 'توکن وب‌سرویس',
  pishgamrayan_smart: 'توکن وب‌سرویس',
  smpp: 'رمز bind (password)',
  fake: 'رمز (اختیاری؛ fake نیازی ندارد)',
};
