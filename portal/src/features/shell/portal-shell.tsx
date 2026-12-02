'use client';

import { useQueryClient } from '@tanstack/react-query';
import { AccountSwitcher, AppShell, MobileText, NavItem, NavSection, NotificationBell, ThemeToggle, toast, WalletPill, type BellItem } from '@tekma/ui';
import { LogOut, Settings } from 'lucide-react';
import { usePathname, useRouter } from 'next/navigation';
import { createElement, useState, type ReactNode } from 'react';
import { useLogout, useSwitchAccount } from '@/api/generated/auth/auth';
import type { Me, NotificationPage } from '@/api/generated/model';
import { getListNotificationsQueryKey, useListNotifications, useMarkNotificationsRead } from '@/api/generated/notifications/notifications';
import { useGetWallet } from '@/api/generated/wallet/wallet';
import { forgetSession, hasPermission, rememberSession } from '@/features/auth/session';
import { accountTypeLabel, kycLevelLabel, roleLabel } from '@/lib/labels';
import { ShellBanners } from './banners';
import { activeHref, visibleNav } from './nav';
import { notificationVisual } from './notification-kinds';

const BELL_PARAMS = { limit: 6 } as const;

function ConnectedBell() {
  const router = useRouter();
  const queryClient = useQueryClient();
  const [open, setOpen] = useState(false);
  const key = getListNotificationsQueryKey(BELL_PARAMS);
  const list = useListNotifications(BELL_PARAMS, { query: { refetchInterval: 60_000, staleTime: 20_000 } });
  const markRead = useMarkNotificationsRead({
    mutation: {
      // Optimistic: the dot disappears at once; rolled back on error.
      onMutate: async ({ data }) => {
        await queryClient.cancelQueries({ queryKey: key });
        const before = queryClient.getQueryData<NotificationPage>(key);
        if (before) {
          const ids = data.ids ? new Set(data.ids) : null;
          const now = new Date().toISOString();
          const items = before.items.map((n) => (!n.readAt && (!ids || ids.has(n.id)) ? { ...n, readAt: now } : n));
          const unread = ids ? Math.max(0, before.unread - before.items.filter((n) => !n.readAt && ids.has(n.id)).length) : 0;
          queryClient.setQueryData<NotificationPage>(key, { ...before, items, unread });
        }
        return { before };
      },
      onError: (_e, _v, ctx) => ctx?.before && queryClient.setQueryData(key, ctx.before),
      onSettled: () => queryClient.invalidateQueries({ queryKey: ['/portal/v1/notifications'] }),
    },
  });
  const items: BellItem[] | undefined = list.data?.items.map((n) => {
    const v = notificationVisual[n.kind];
    return {
      id: n.id,
      title: n.title,
      body: n.body,
      createdAt: n.createdAt,
      read: !!n.readAt,
      href: n.link,
      tone: v?.tone,
      icon: v ? createElement(v.icon) : undefined,
    };
  });
  return (
    <NotificationBell
      unread={list.data?.unread ?? 0}
      items={items}
      loading={list.isPending}
      open={open}
      onOpenChange={setOpen}
      onMarkAllRead={() => markRead.mutate({ data: {} })}
      onItemClick={(it) => {
        if (!it.read) markRead.mutate({ data: { ids: [it.id] } });
        setOpen(false);
        if (it.href) router.push(it.href);
      }}
    />
  );
}

function ConnectedWallet() {
  const wallet = useGetWallet({ query: { staleTime: 30_000 } });
  return <WalletPill balance={wallet.data?.available} loading={wallet.isPending} low={wallet.data?.lowBalance} />;
}

/** The signed-in frame: sidebar (permission-filtered), account switcher, top bar, banners. */
export function PortalShell({ me, children }: { me: Me; children: ReactNode }) {
  const pathname = usePathname();
  const router = useRouter();
  const queryClient = useQueryClient();
  const active = activeHref(pathname);
  const account = me.account!;

  const switchAccount = useSwitchAccount({
    mutation: {
      onSuccess: (next) => {
        rememberSession(queryClient, next, { reset: true });
        toast.success(`حساب «${next.account?.name ?? ''}» فعال شد.`);
        router.push('/');
      },
    },
  });
  const logout = useLogout({
    mutation: {
      onSettled: () => {
        forgetSession(queryClient);
        router.replace('/login');
      },
    },
  });

  const nav = visibleNav(me.permissions).map((group, i) => (
    <NavSection key={i}>
      {group.map((e) => (
        <NavItem key={e.href} href={e.href} label={e.label} icon={createElement(e.icon)} active={active === e.href} />
      ))}
    </NavSection>
  ));

  const subtitle = (type: keyof typeof accountTypeLabel, level: number) => `${accountTypeLabel[type]} · ${kycLevelLabel(level)}`;

  return (
    <AppShell
      nav={nav}
      sidebarFooter={
        <AccountSwitcher
          account={{
            id: account.id,
            name: account.name,
            roleLabel: me.role ? roleLabel[me.role] : undefined,
            subtitle: subtitle(account.type, account.kycLevel),
          }}
          accounts={me.accounts.map((a) => ({ id: a.accountId, name: a.name, roleLabel: roleLabel[a.role], subtitle: subtitle(a.type, a.kycLevel) }))}
          switching={switchAccount.isPending}
          onSwitch={(id) => switchAccount.mutate({ data: { accountId: id } })}
          menuHeader={
            <div className="flex flex-col gap-0.5">
              <span className="text-sm font-bold">{me.user.name}</span>
              <MobileText value={me.user.mobile} className="self-start text-xs text-muted-foreground" />
            </div>
          }
          menu={[
            { key: 'settings', label: 'تنظیمات کاربری', icon: <Settings />, href: '/settings' },
            { key: 'logout', label: 'خروج', icon: <LogOut />, destructive: true, onSelect: () => logout.mutate() },
          ]}
        />
      }
      topbarEnd={
        <>
          <ThemeToggle className="max-sm:hidden" />
          <ConnectedBell />
          {hasPermission(me, 'wallet.read') && <ConnectedWallet />}
        </>
      }
      drawerExtra={
        <div className="flex items-center justify-between rounded-2xl border bg-card p-2 ps-3.5">
          <span className="text-sm text-muted-foreground">پوسته</span>
          <ThemeToggle />
        </div>
      }
      banners={<ShellBanners me={me} />}
    >
      {children}
    </AppShell>
  );
}
