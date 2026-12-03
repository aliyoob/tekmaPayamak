import { cn, IconTile, toPersianDigits, type Tone } from '@tekma/ui';
import type { ReactNode } from 'react';

/** Title row of a wizard panel: icon tile, title, one muted line. */
export function PanelHeader({
  icon,
  title,
  subtitle,
  tone = 'indigo',
  end,
}: {
  icon: ReactNode;
  title: ReactNode;
  subtitle?: ReactNode;
  tone?: Tone;
  end?: ReactNode;
}) {
  return (
    <div className="flex items-start gap-3">
      <IconTile tone={tone}>{icon}</IconTile>
      <div className="min-w-0 flex-1">
        <h2 className="text-base leading-7 font-bold">{title}</h2>
        {subtitle && <p className="text-[0.8125rem] leading-6 text-muted-foreground">{subtitle}</p>}
      </div>
      {end}
    </div>
  );
}

/** A small «۱ مشخصات · ۲ نشانی · ۳ تأیید» indicator for sub-steps inside one panel. */
export function SubSteps({ labels, current }: { labels: readonly string[]; current: number }) {
  return (
    <ol className="flex items-center gap-2" aria-label="بخش‌های این مرحله">
      {labels.map((l, i) => (
        <li key={l} aria-current={i === current ? 'step' : undefined} className="flex min-w-0 flex-1 flex-col gap-1.5">
          <span className={cn('h-1.5 rounded-full transition-colors duration-300', i <= current ? 'bg-primary' : 'bg-muted')} />
          <span className={cn('truncate text-[0.6875rem]', i === current ? 'font-bold text-foreground' : 'text-muted-foreground')}>
            {toPersianDigits(i + 1)}. {l}
          </span>
        </li>
      ))}
    </ol>
  );
}
