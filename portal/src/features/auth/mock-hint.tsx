'use client';

import { Badge, MobileText } from '@tekma/ui';
import { FlaskConical } from 'lucide-react';
import { DEMO, DEMO_PASSWORD } from '@/mocks/demo';
import { IS_MOCK } from '@/lib/config';

/**
 * Mock mode only: the demo users and the code rule. Load it with
 * next/dynamic behind IS_MOCK (see login-flow.tsx) so real-mode pages never
 * download the demo data.
 */
export function MockLoginHint({ onPick }: { onPick?: (mobile: string, password: string) => void }) {
  if (!IS_MOCK) return null;
  const users = [
    { key: 'owner', label: 'حساب فعال', user: DEMO.owner },
    { key: 'fresh', label: 'تازه‌وارد', user: DEMO.fresh },
    { key: 'totp', label: 'دومرحله‌ای', user: DEMO.totp },
  ];
  return (
    <div className="rounded-2xl border border-dashed bg-muted/40 p-3.5 text-[0.8125rem]">
      <p className="mb-2.5 flex items-center gap-1.5 font-medium text-muted-foreground">
        <FlaskConical className="size-4" aria-hidden />
        حالت آزمایشی
        <span className="ms-auto text-xs">
          رمز:{' '}
          <span dir="ltr" className="font-mono text-foreground">
            {DEMO_PASSWORD}
          </span>{' '}
          · کد: هر ۵ رقم
        </span>
      </p>
      <div className="flex flex-wrap gap-1.5">
        {users.map((u) => (
          <button
            key={u.key}
            type="button"
            onClick={() => onPick?.(u.user.local, DEMO_PASSWORD)}
            className="flex items-center gap-1.5 rounded-lg border bg-card px-2.5 py-1.5 transition-colors outline-none hover:border-primary/40 focus-visible:ring-2 focus-visible:ring-ring/40"
          >
            <Badge tone="indigo" className="px-1.5 py-0 text-[0.6875rem]">
              {u.label}
            </Badge>
            <MobileText value={u.user.mobile} className="text-xs" />
          </button>
        ))}
      </div>
    </div>
  );
}
