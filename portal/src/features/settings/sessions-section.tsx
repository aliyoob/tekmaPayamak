'use client';

import { useQueryClient } from '@tanstack/react-query';
import { Badge, Button, ConfirmDialog, EmptyState, formatRelative, IconTile, JalaliDate, Skeleton, toast, toPersianDigits } from '@tekma/ui';
import { LogOut, Monitor, MonitorSmartphone, Smartphone, Tablet } from 'lucide-react';
import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { getListSessionsQueryKey, revokeSession, useListSessions, useRevokeSession } from '@/api/generated/auth/auth';
import type { Session } from '@/api/generated/model';
import { forgetSession } from '@/features/auth/session';
import { errorMessage } from '@/lib/errors';
import { describeAgent } from './labels';
import { SettingsCard } from './settings-nav';

const DEVICE_ICON = { mobile: Smartphone, tablet: Tablet, desktop: Monitor };

/** /settings/sessions — the user's signed-in devices; end one or all the others. */
export function SessionsSection() {
  const queryClient = useQueryClient();
  const router = useRouter();
  const list = useListSessions();
  const [target, setTarget] = useState<Session | null>(null);
  const [allOpen, setAllOpen] = useState(false);
  const revoke = useRevokeSession({ mutation: { meta: { inlineErrors: true } } });
  const others = list.data?.items.filter((s) => !s.current) ?? [];

  const end = async (s: Session) => {
    try {
      await revoke.mutateAsync({ sessionId: s.id });
    } catch (e) {
      toast.error(errorMessage(e));
      throw e;
    }
    if (s.current) {
      forgetSession(queryClient);
      router.replace('/login');
      return;
    }
    toast.success('نشست بسته شد.');
    await queryClient.invalidateQueries({ queryKey: getListSessionsQueryKey() });
  };

  const endOthers = async () => {
    const results = await Promise.allSettled(others.map((s) => revokeSession(s.id)));
    const failed = results.filter((r) => r.status === 'rejected').length;
    await queryClient.invalidateQueries({ queryKey: getListSessionsQueryKey() });
    if (failed) toast.error(`${toPersianDigits(failed)} نشست بسته نشد؛ دوباره تلاش کنید.`);
    else toast.success('از همه دستگاه‌های دیگر خارج شدید.');
  };

  return (
    <SettingsCard
      title="نشست‌های فعال"
      description="دستگاه ناآشنا دیدید؟ آن را ببندید و رمز را عوض کنید."
      action={
        others.length > 0 && (
          <Button variant="destructive-soft" size="sm" onClick={() => setAllOpen(true)}>
            <LogOut />
            خروج از دستگاه‌های دیگر
          </Button>
        )
      }
    >
      {list.isPending ? (
        <ul className="flex flex-col gap-3" aria-busy>
          {[0, 1, 2].map((i) => (
            <li key={i} className="flex items-center gap-3 rounded-2xl border p-4">
              <Skeleton className="size-11 rounded-xl" />
              <div className="flex flex-1 flex-col gap-2">
                <Skeleton className="h-4 w-40" />
                <Skeleton className="h-3 w-24" />
              </div>
            </li>
          ))}
        </ul>
      ) : list.data && list.data.items.length > 0 ? (
        <ul className="flex flex-col gap-3">
          {list.data.items.map((s) => {
            const a = describeAgent(s.userAgent);
            const Icon = DEVICE_ICON[a.device];
            return (
              <li key={s.id} className="flex flex-wrap items-center gap-3 rounded-2xl border p-4 sm:flex-nowrap">
                <IconTile tone={s.current ? 'indigo' : 'slate'}>
                  <Icon />
                </IconTile>
                <div className="min-w-0 flex-1">
                  <p className="flex flex-wrap items-center gap-2 text-sm font-bold">
                    {a.label}
                    {s.current && <Badge tone="indigo">این دستگاه</Badge>}
                    {s.remember && <Badge tone="slate">ماندگار</Badge>}
                  </p>
                  <p className="mt-1 flex flex-wrap items-center gap-x-2 text-xs text-muted-foreground">
                    <span dir="ltr" className="tabular-nums-fa">
                      {toPersianDigits(s.ip)}
                    </span>
                    <span aria-hidden>·</span>
                    <span>{s.current ? 'هم‌اکنون' : `آخرین فعالیت ${formatRelative(s.lastSeenAt)}`}</span>
                    <span aria-hidden>·</span>
                    <span>
                      ورود <JalaliDate value={s.createdAt} format="date" />
                    </span>
                  </p>
                </div>
                <Button variant={s.current ? 'ghost' : 'outline'} size="sm" onClick={() => setTarget(s)} className="max-sm:w-full">
                  {s.current ? 'خروج' : 'بستن'}
                </Button>
              </li>
            );
          })}
        </ul>
      ) : (
        <EmptyState size="compact" icon={<MonitorSmartphone />} title="نشستی پیدا نشد" />
      )}

      <ConfirmDialog
        open={!!target}
        onOpenChange={(o) => !o && setTarget(null)}
        tone="danger"
        title={target?.current ? 'خروج از این دستگاه؟' : 'بستن این نشست؟'}
        description={target?.current ? 'برای ادامه باید دوباره وارد شوید.' : 'آن دستگاه باید دوباره وارد شود.'}
        confirmLabel={target?.current ? 'خروج' : 'بستن نشست'}
        onConfirm={() => target && end(target)}
      />
      <ConfirmDialog
        open={allOpen}
        onOpenChange={setAllOpen}
        tone="danger"
        title="خروج از همه دستگاه‌های دیگر؟"
        description={`${toPersianDigits(others.length)} نشست دیگر بسته می‌شود؛ این دستگاه وارد می‌ماند.`}
        confirmLabel="خروج از همه"
        onConfirm={endOthers}
      />
    </SettingsCard>
  );
}
