'use client';

import { Button, Card, cn, toPersianDigits } from '@tekma/ui';
import { Check, KeyRound, Send, ShieldCheck, Wallet, type LucideIcon } from 'lucide-react';
import Link from 'next/link';
import { createElement } from 'react';

export interface StartStep {
  key: string;
  title: string;
  hint: string;
  icon: LucideIcon;
  done: boolean;
  actions: { label: string; href: string; icon?: LucideIcon }[];
}

/** The three onboarding steps; `null` when everything is done. */
export function startSteps(opts: { kycLevel: number; hasBalance: boolean; hasTraffic: boolean; can: (p: string) => boolean }): StartStep[] | null {
  const steps: StartStep[] = [
    {
      key: 'kyc',
      title: 'احراز هویت',
      hint: 'برای ارسال واقعی لازم است.',
      icon: ShieldCheck,
      done: opts.kycLevel >= 1,
      actions: opts.can('kyc.manage') ? [{ label: 'شروع احراز', href: '/kyc' }] : [],
    },
    {
      key: 'topup',
      title: 'افزایش موجودی',
      hint: 'شارژ آنلاین کیف پول.',
      icon: Wallet,
      done: opts.hasBalance,
      actions: opts.can('wallet.pay') ? [{ label: 'افزایش موجودی', href: '/wallet' }] : [],
    },
    {
      key: 'send',
      title: 'اولین ارسال',
      hint: 'از پنل یا با کلید API.',
      icon: Send,
      done: opts.hasTraffic,
      actions: [
        ...(opts.can('messages.send') ? [{ label: 'ارسال پیامک', href: '/send', icon: Send }] : []),
        ...(opts.can('developers.manage') ? [{ label: 'کلید API', href: '/developers', icon: KeyRound }] : []),
      ],
    },
  ];
  return steps.every((s) => s.done) ? null : steps;
}

/** «شروع کار» checklist for new accounts; disappears when every step is done. */
export function GettingStarted({ steps }: { steps: StartStep[] }) {
  const done = steps.filter((s) => s.done).length;
  const current = steps.findIndex((s) => !s.done);
  return (
    <Card className="overflow-hidden">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b px-4 py-4 sm:px-6">
        <div>
          <h2 className="text-[0.9375rem] font-bold">شروع کار با تکما</h2>
          <p className="text-[0.8125rem] text-muted-foreground">
            {toPersianDigits(done)} از {toPersianDigits(steps.length)} مرحله
          </p>
        </div>
        <div className="flex w-40 gap-1.5" aria-hidden>
          {steps.map((s) => (
            <span key={s.key} className={cn('h-1.5 flex-1 rounded-full', s.done ? 'bg-tone-green' : 'bg-muted')} />
          ))}
        </div>
      </div>
      <ol className="grid divide-y sm:grid-cols-3 sm:divide-x sm:divide-y-0">
        {steps.map((s, i) => {
          const active = i === current;
          return (
            <li key={s.key} className={cn('flex gap-3.5 p-4 sm:flex-col sm:p-6', active && 'bg-primary-soft/40')}>
              <span
                className={cn(
                  'grid size-10 shrink-0 place-items-center rounded-xl [&_svg]:size-5',
                  s.done
                    ? 'bg-tone-green-soft text-tone-green'
                    : active
                      ? 'bg-primary text-primary-foreground shadow-primary'
                      : 'bg-muted text-muted-foreground',
                )}
                aria-hidden
              >
                {s.done ? <Check strokeWidth={3} /> : createElement(s.icon)}
              </span>
              <div className="flex min-w-0 flex-1 flex-col gap-1">
                <p className={cn('text-sm font-bold', s.done && 'text-muted-foreground line-through decoration-1')}>
                  {s.title}
                  {s.done && <span className="sr-only"> (انجام شد)</span>}
                </p>
                <p className="text-[0.8125rem] text-muted-foreground">{s.hint}</p>
                {!s.done && s.actions.length > 0 && (
                  <div className="mt-2.5 flex flex-wrap gap-2">
                    {s.actions.map((a, ai) => (
                      <Button key={a.href} asChild size="sm" variant={active && ai === 0 ? 'default' : 'secondary'}>
                        <Link href={a.href}>
                          {a.icon && createElement(a.icon)}
                          {a.label}
                        </Link>
                      </Button>
                    ))}
                  </div>
                )}
              </div>
            </li>
          );
        })}
      </ol>
    </Card>
  );
}
