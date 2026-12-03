'use client';

import { Field, IconTile, JalaliDateTimePicker, jalaliToDate, RadioCard, RadioGroup, addJalaliDays, toJalali, cn } from '@tekma/ui';
import { CalendarClock, Zap } from 'lucide-react';
import { useState } from 'react';
import { MAX_SCHEDULE_MS, MIN_SCHEDULE_MS, type SendDraft } from './draft';

/** Quick picks for scheduling. */
function presets(now: Date): { label: string; at: Date }[] {
  const tomorrow = addJalaliDays(toJalali(now), 1);
  const inAnHour = new Date(Math.ceil((now.getTime() + 3_600_000) / 300_000) * 300_000);
  return [
    { label: 'یک ساعت بعد', at: inAnHour },
    { label: 'فردا ۹ صبح', at: jalaliToDate(tomorrow, 9, 0) },
    { label: 'فردا ۱۸', at: jalaliToDate(tomorrow, 18, 0) },
  ];
}

export function TimingStep({ draft, update }: { draft: SendDraft; update: (patch: Partial<SendDraft>) => void }) {
  // The bounds are fixed when the step opens so the picker does not re-render every second.
  const [now] = useState(() => new Date());
  const min = new Date(now.getTime() + MIN_SCHEDULE_MS);
  const max = new Date(now.getTime() + MAX_SCHEDULE_MS);
  return (
    <div className="flex flex-col gap-5">
      <RadioGroup
        aria-label="زمان ارسال"
        value={draft.when}
        onValueChange={(v) => update({ when: v as SendDraft['when'], ...(v === 'later' && !draft.sendAt ? { sendAt: presets(now)[1]!.at } : {}) })}
        className="grid gap-3 sm:grid-cols-2"
      >
        <RadioCard value="now">
          <IconTile tone="green">
            <Zap />
          </IconTile>
          <span className="flex flex-col gap-0.5">
            <span className="font-bold">همین حالا</span>
            <span className="text-xs text-muted-foreground">بلافاصله پس از تأیید</span>
          </span>
        </RadioCard>
        <RadioCard value="later">
          <IconTile tone="violet">
            <CalendarClock />
          </IconTile>
          <span className="flex flex-col gap-0.5">
            <span className="font-bold">زمان‌بندی</span>
            <span className="text-xs text-muted-foreground">تا ۳۰ روز آینده</span>
          </span>
        </RadioCard>
      </RadioGroup>

      {draft.when === 'later' && (
        <div className="flex animate-fade-up flex-col gap-3">
          <Field label="تاریخ و ساعت ارسال" error={draft.sendAt && draft.sendAt.getTime() < now.getTime() ? 'این زمان گذشته است.' : undefined}>
            <JalaliDateTimePicker value={draft.sendAt} onChange={(sendAt) => update({ sendAt })} min={min} max={max} minuteStep={5} />
          </Field>
          <div className="flex flex-wrap gap-2">
            {presets(now).map((p) => {
              const on = draft.sendAt?.getTime() === p.at.getTime();
              return (
                <button
                  key={p.label}
                  type="button"
                  onClick={() => update({ sendAt: p.at })}
                  className={cn(
                    'h-8 rounded-full border px-3.5 text-xs font-medium transition-colors outline-none focus-visible:ring-3 focus-visible:ring-ring/40',
                    on ? 'border-primary bg-primary text-primary-foreground' : 'bg-card hover:bg-muted',
                  )}
                >
                  {p.label}
                </button>
              );
            })}
          </div>
        </div>
      )}
    </div>
  );
}
