'use client';

import { useGetAdmin } from '@/api/core/admins/admins';
import { Skeleton } from '@/components/ui/skeleton';
import { useCan } from '@/features/auth/session';
import { shortId } from '@/lib/format';

/** Admin name by id; «شما» for the current admin; the short id without admins.read. */
export function AdminName({ id }: { id: string | null | undefined }) {
  const { me, can } = useCan();
  const allowed = can('admins.read');
  const isMe = !!id && me?.admin.id === id;
  const q = useGetAdmin(id ?? '', { query: { enabled: !!id && allowed && !isMe, staleTime: 5 * 60_000 } });
  if (!id) return <span className="text-muted-foreground">—</span>;
  if (isMe) return <span className="font-medium">شما</span>;
  if (!allowed)
    return (
      <span dir="ltr" className="font-mono text-xs">
        {shortId(id)}
      </span>
    );
  if (q.isPending) return <Skeleton className="inline-block h-4 w-20 align-middle" />;
  return <span>{q.data?.name ?? shortId(id)}</span>;
}
