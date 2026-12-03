'use client';

import { Check, ChevronsUpDown } from 'lucide-react';
import type { ReactNode } from 'react';
import { cn } from '../lib/cn';
import { useShell } from './app-shell';
import { Avatar, Badge } from './display';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger } from './dropdown-menu';
import { AppLink } from './link';
import { Spinner } from './spinner';

export interface SwitcherAccount {
  id: string;
  name: string;
  /** e.g. «مالک», «توسعه‌دهنده». */
  roleLabel?: string;
  /** Second line, e.g. «حقوقی · سطح ۱». */
  subtitle?: string;
}

export interface AccountMenuItem {
  key: string;
  label: string;
  icon?: ReactNode;
  href?: string;
  onSelect?: () => void;
  destructive?: boolean;
}

export interface AccountSwitcherProps {
  /** The active account. */
  account: SwitcherAccount;
  /** All accounts of the user (switch section shown when more than one). */
  accounts?: readonly SwitcherAccount[];
  onSwitch?: (accountId: string) => void;
  /** A switch is in flight. */
  switching?: boolean;
  /** Links and actions under the accounts (settings, logout …). */
  menu?: readonly AccountMenuItem[];
  /** Header of the menu, e.g. the user's name and mobile. */
  menuHeader?: ReactNode;
}

/**
 * The account card at the bottom of the sidebar: avatar, name (truncated),
 * role badge, and a chevron opening the account menu.
 */
export function AccountSwitcher({ account, accounts = [], onSwitch, switching = false, menu = [], menuHeader }: AccountSwitcherProps) {
  const { collapsed, closeDrawer, inDrawer } = useShell();
  const others = accounts.length > 1;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button
          type="button"
          aria-label={`حساب ${account.name}${account.roleLabel ? `، ${account.roleLabel}` : ''}`}
          className={cn(
            'group/acct flex w-full items-center gap-3 rounded-2xl text-start transition-colors outline-none focus-visible:ring-3 focus-visible:ring-ring/40',
            collapsed ? 'justify-center p-1' : 'border bg-card p-2.5 shadow-card hover:bg-muted/60 aria-expanded:bg-muted/60',
          )}
        >
          <Avatar name={account.name} />
          {!collapsed && (
            <>
              <span className="flex min-w-0 flex-1 flex-col gap-1">
                <span className="truncate text-sm font-bold">{account.name}</span>
                <span className="flex min-w-0 items-center gap-1.5">
                  {account.roleLabel && (
                    <Badge tone="indigo" className="px-2 py-0 text-[0.6875rem] leading-5">
                      {account.roleLabel}
                    </Badge>
                  )}
                  {account.subtitle && <span className="truncate text-[0.6875rem] text-muted-foreground">{account.subtitle}</span>}
                </span>
              </span>
              {switching ? <Spinner className="text-muted-foreground" /> : <ChevronsUpDown className="size-4 shrink-0 text-muted-foreground" aria-hidden />}
            </>
          )}
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent
        side={collapsed ? 'left' : 'top'}
        align={collapsed ? 'end' : 'start'}
        className={cn(collapsed ? 'w-64' : 'w-(--radix-dropdown-menu-trigger-width) min-w-60')}
      >
        {menuHeader && (
          <>
            <div className="px-2.5 py-2">{menuHeader}</div>
            <DropdownMenuSeparator />
          </>
        )}
        {others && (
          <>
            <DropdownMenuLabel>تغییر حساب</DropdownMenuLabel>
            {accounts.map((a) => (
              <DropdownMenuItem key={a.id} disabled={switching} onSelect={() => a.id !== account.id && onSwitch?.(a.id)} className="gap-2.5">
                <Avatar name={a.name} size="sm" />
                <span className="flex min-w-0 flex-1 flex-col">
                  <span className="truncate font-medium">{a.name}</span>
                  {a.roleLabel && <span className="text-[0.6875rem] text-muted-foreground">{a.roleLabel}</span>}
                </span>
                {a.id === account.id && <Check className="text-primary" />}
              </DropdownMenuItem>
            ))}
            {menu.length > 0 && <DropdownMenuSeparator />}
          </>
        )}
        {menu.map((m) =>
          m.href ? (
            <DropdownMenuItem key={m.key} asChild variant={m.destructive ? 'destructive' : 'default'}>
              <AppLink href={m.href} onClick={inDrawer ? closeDrawer : undefined}>
                {m.icon}
                {m.label}
              </AppLink>
            </DropdownMenuItem>
          ) : (
            <DropdownMenuItem key={m.key} onSelect={m.onSelect} variant={m.destructive ? 'destructive' : 'default'}>
              {m.icon}
              {m.label}
            </DropdownMenuItem>
          ),
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
