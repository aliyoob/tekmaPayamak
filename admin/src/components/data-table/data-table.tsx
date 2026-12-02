'use client';

import { flexRender, getCoreRowModel, useReactTable, type ColumnDef } from '@tanstack/react-table';
import { ChevronLeftIcon, ChevronRightIcon } from 'lucide-react';
import { useState, type ReactNode } from 'react';
import { EmptyState, QueryError } from '@/components/common/feedback';
import { Button } from '@/components/ui/button';
import { Skeleton } from '@/components/ui/skeleton';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { toPersianDigits } from '@/lib/format';
import { cn } from '@/lib/utils';

declare module '@tanstack/react-table' {
  // eslint-disable-next-line @typescript-eslint/no-unused-vars
  interface ColumnMeta<TData, TValue> {
    className?: string;
  }
}

export function DataTable<T>({
  columns,
  data,
  isLoading,
  error,
  onRetry,
  emptyTitle = 'موردی پیدا نشد',
  emptyDescription,
  getRowId,
  caption,
  footer,
  rowClassName,
}: {
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  columns: ColumnDef<T, any>[];
  data: T[] | undefined;
  isLoading?: boolean;
  error?: unknown;
  onRetry?: () => void;
  emptyTitle?: string;
  emptyDescription?: ReactNode;
  getRowId?: (row: T) => string;
  /** Accessible name of the table (visually hidden). */
  caption: string;
  footer?: ReactNode;
  rowClassName?: (row: T) => string | undefined;
}) {
  // TanStack Table manages its own memoization; the compiler skips this component.
  // eslint-disable-next-line react-hooks/incompatible-library
  const table = useReactTable({
    data: data ?? [],
    columns,
    getCoreRowModel: getCoreRowModel(),
    getRowId,
  });

  if (error) return <QueryError error={error} onRetry={onRetry} />;

  return (
    <div className="flex flex-col gap-3">
      <div className="overflow-hidden rounded-xl border bg-card">
        <Table>
          <caption className="sr-only">{caption}</caption>
          <TableHeader>
            {table.getHeaderGroups().map((hg) => (
              <TableRow key={hg.id} className="bg-muted/40 hover:bg-muted/40">
                {hg.headers.map((h) => (
                  <TableHead key={h.id} scope="col" className={cn('text-start', h.column.columnDef.meta?.className)}>
                    {h.isPlaceholder ? null : flexRender(h.column.columnDef.header, h.getContext())}
                  </TableHead>
                ))}
              </TableRow>
            ))}
          </TableHeader>
          <TableBody>
            {isLoading
              ? Array.from({ length: 6 }, (_, i) => (
                  <TableRow key={`s-${i}`} aria-hidden>
                    {columns.map((_c, j) => (
                      <TableCell key={j}>
                        <Skeleton className="h-4 w-full max-w-32" />
                      </TableCell>
                    ))}
                  </TableRow>
                ))
              : table.getRowModel().rows.map((row) => (
                  <TableRow key={row.id} className={rowClassName?.(row.original)}>
                    {row.getVisibleCells().map((cell) => (
                      <TableCell key={cell.id} className={cell.column.columnDef.meta?.className}>
                        {flexRender(cell.column.columnDef.cell, cell.getContext())}
                      </TableCell>
                    ))}
                  </TableRow>
                ))}
          </TableBody>
        </Table>
        {isLoading && (
          <span className="sr-only" role="status">
            در حال بارگذاری…
          </span>
        )}
      </div>
      {!isLoading && (data?.length ?? 0) === 0 && <EmptyState title={emptyTitle} description={emptyDescription} />}
      {footer}
    </div>
  );
}

/**
 * Cursor pagination over `{items, nextCursor}`: keeps the cursors of the
 * pages already visited so «قبلی» works without a server-side offset.
 */
export function useCursorPagination(resetKey: string) {
  const [state, setState] = useState<{ key: string; stack: (string | undefined)[] }>({ key: resetKey, stack: [undefined] });
  const stack = state.key === resetKey ? state.stack : [undefined];
  const cursor = stack[stack.length - 1];
  const next = (nextCursor: string | null | undefined) => {
    if (!nextCursor) return;
    setState({ key: resetKey, stack: [...stack, nextCursor] });
  };
  const prev = () => {
    if (stack.length <= 1) return;
    setState({ key: resetKey, stack: stack.slice(0, -1) });
  };
  return { cursor, page: stack.length, next, prev, hasPrev: stack.length > 1 };
}

export function CursorPager({
  page,
  hasPrev,
  nextCursor,
  onPrev,
  onNext,
  isFetching,
}: {
  page: number;
  hasPrev: boolean;
  nextCursor: string | null | undefined;
  onPrev: () => void;
  onNext: (cursor: string | null | undefined) => void;
  isFetching?: boolean;
}) {
  if (!hasPrev && !nextCursor) return null;
  return (
    <nav aria-label="صفحه‌بندی" className="flex items-center justify-between gap-2">
      <span className="text-sm text-muted-foreground" aria-live="polite">
        صفحه {toPersianDigits(page)}
      </span>
      <div className="flex items-center gap-2">
        <Button type="button" variant="outline" size="sm" onClick={onPrev} disabled={!hasPrev || isFetching}>
          <ChevronRightIcon className="rtl:rotate-0 ltr:rotate-180" />
          قبلی
        </Button>
        <Button type="button" variant="outline" size="sm" onClick={() => onNext(nextCursor)} disabled={!nextCursor || isFetching}>
          بعدی
          <ChevronLeftIcon className="rtl:rotate-0 ltr:rotate-180" />
        </Button>
      </div>
    </nav>
  );
}
