'use client';

import { useQueryClient } from '@tanstack/react-query';
import { Avatar, Button, formatRelative, toast } from '@tekma/ui';
import { useRouter } from 'next/navigation';
import { useAcceptInvitation, useDeclineInvitation } from '@/api/generated/auth/auth';
import type { PendingInvitation } from '@/api/generated/model';
import { roleLabel } from '@/lib/labels';
import { meQueryKey, rememberSession } from './session';

/**
 * Pending invitations addressed to the user's mobile (Me.invitations):
 * accept makes that account active and opens its dashboard.
 */
export function InvitationList({ invitations }: { invitations: readonly PendingInvitation[] }) {
  const router = useRouter();
  const queryClient = useQueryClient();
  const accept = useAcceptInvitation({
    mutation: {
      onSuccess: (me) => {
        rememberSession(queryClient, me, { reset: true });
        toast.success(`به «${me.account?.name ?? ''}» پیوستید.`);
        router.push('/');
      },
    },
  });
  const decline = useDeclineInvitation({
    mutation: {
      onSuccess: () => {
        toast('دعوت رد شد.');
        void queryClient.invalidateQueries({ queryKey: meQueryKey });
      },
    },
  });
  return (
    <ul className="flex flex-col gap-3">
      {invitations.map((inv) => {
        const busy = (accept.isPending && accept.variables?.invitationId === inv.id) || (decline.isPending && decline.variables?.invitationId === inv.id);
        return (
          <li key={inv.id} className="flex flex-wrap items-center gap-3 rounded-2xl border bg-card p-3.5 shadow-card">
            <Avatar name={inv.accountName} />
            <div className="flex min-w-0 flex-1 flex-col gap-0.5">
              <span className="truncate text-sm font-bold">{inv.accountName}</span>
              <span className="text-xs text-muted-foreground">
                {roleLabel[inv.role]} · از طرف {inv.invitedBy} · {formatRelative(inv.expiresAt).replace('بعد', 'دیگر')} منقضی می‌شود
              </span>
            </div>
            <div className="flex items-center gap-1.5">
              <Button size="sm" variant="ghost" disabled={busy} onClick={() => decline.mutate({ invitationId: inv.id })}>
                رد
              </Button>
              <Button
                size="sm"
                loading={accept.isPending && accept.variables?.invitationId === inv.id}
                disabled={busy}
                onClick={() => accept.mutate({ invitationId: inv.id })}
              >
                پذیرفتن
              </Button>
            </div>
          </li>
        );
      })}
    </ul>
  );
}
