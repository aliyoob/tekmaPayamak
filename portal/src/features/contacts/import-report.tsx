'use client';

import { cn, formatNumber, toPersianDigits } from '@tekma/ui';
import type { ContactImportResult } from '@/api/generated/model';

const IMPORT_REASON: Record<string, string> = { invalid_mobile: 'نامعتبر', landline: 'تلفن ثابت', foreign: 'خارجی', empty: 'خالی' };

export function ImportReport({ report }: { report: ContactImportResult }) {
  const stats = [
    { label: 'ردیف', value: report.rows, cls: 'text-foreground' },
    { label: 'جدید', value: report.created, cls: 'text-tone-green' },
    { label: 'به‌روز', value: report.updated, cls: 'text-tone-sky' },
    { label: 'تکراری', value: report.duplicates, cls: 'text-tone-amber' },
    { label: 'نامعتبر', value: report.invalid, cls: 'text-tone-rose' },
  ];
  return (
    <div className="flex flex-col gap-3 rounded-2xl border p-4">
      <dl className="grid grid-cols-5 gap-2 text-center">
        {stats.map((s) => (
          <div key={s.label} className="flex flex-col gap-0.5">
            <dd className={cn('text-lg font-black tabular-nums-fa', s.cls)}>{formatNumber(s.value)}</dd>
            <dt className="text-[0.6875rem] text-muted-foreground">{s.label}</dt>
          </div>
        ))}
      </dl>
      {report.issues.length > 0 && (
        <ul className="flex flex-col divide-y rounded-xl border text-xs">
          {report.issues.slice(0, 5).map((i) => (
            <li key={i.row} className="flex items-center justify-between gap-3 px-3 py-2">
              <span className="text-muted-foreground">ردیف {toPersianDigits(i.row)}</span>
              <span dir="ltr" className="min-w-0 flex-1 truncate font-mono">
                {i.value || '—'}
              </span>
              <span className="text-tone-rose">{IMPORT_REASON[i.reason] ?? i.reason}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
