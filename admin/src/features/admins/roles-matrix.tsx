'use client';

import { CheckIcon, MinusIcon } from 'lucide-react';
import type { Permission, Role } from '@/api/core/model';
import { QueryError } from '@/components/common/feedback';
import { Skeleton } from '@/components/ui/skeleton';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { permissionLabel, roleDescription, roleLabel } from '@/lib/labels';

const PERMISSIONS = Object.keys(permissionLabel) as Permission[];

export function RolesMatrix({ roles, isLoading, error, onRetry }: { roles: Role[] | undefined; isLoading: boolean; error: unknown; onRetry: () => void }) {
  if (error) return <QueryError error={error} onRetry={onRetry} />;
  if (isLoading || !roles) return <Skeleton className="h-96 w-full" />;
  return (
    <div className="overflow-x-auto rounded-xl border bg-card">
      <Table>
        <caption className="sr-only">ماتریس نقش‌ها و مجوزها</caption>
        <TableHeader>
          <TableRow className="bg-muted/40 hover:bg-muted/40">
            <TableHead scope="col" className="sticky start-0 z-10 bg-muted/90">
              مجوز
            </TableHead>
            {roles.map((r) => (
              <TableHead key={r.name} scope="col" className="text-center" title={roleDescription[r.name]}>
                {roleLabel[r.name]}
              </TableHead>
            ))}
          </TableRow>
        </TableHeader>
        <TableBody>
          {PERMISSIONS.map((p) => (
            <TableRow key={p}>
              <TableHead scope="row" className="sticky start-0 z-10 bg-card font-normal">
                <div className="flex flex-col">
                  <span>{permissionLabel[p]}</span>
                  <span dir="ltr" className="text-end font-mono text-[11px] text-muted-foreground">
                    {p}
                  </span>
                </div>
              </TableHead>
              {roles.map((r) => {
                const has = r.permissions.includes(p);
                return (
                  <TableCell key={r.name} className="text-center">
                    {has ? (
                      <CheckIcon className="mx-auto size-4 text-success" aria-label="دارد" />
                    ) : (
                      <MinusIcon className="mx-auto size-4 text-muted-foreground/40" aria-label="ندارد" />
                    )}
                  </TableCell>
                );
              })}
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}
