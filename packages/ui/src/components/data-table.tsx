'use client';

import { flexRender, getCoreRowModel, useReactTable, type ColumnDef, type Row, type RowData } from '@tanstack/react-table';
import { ChevronLeft, ChevronRight } from 'lucide-react';
import { useCallback, useMemo, useState, type KeyboardEvent, type ReactNode } from 'react';
import { cn } from '../lib/cn';
import { toPersianDigits } from '../lib/format';
import { Button } from './button';
import { Skeleton } from './skeleton';

declare module '@tanstack/react-table' {
  // eslint-disable-next-line @typescript-eslint/no-unused-vars
  interface ColumnMeta<TData extends RowData, TValue> {
    /** Classes of the header and body cells (widths, `text-end` for numbers). */
    className?: string;
    /** Card mode (small screens): leave this column out. */
    hideOnMobile?: boolean;
    /** Card mode: render this column as the card's title line (no label). */
    mobileTitle?: boolean;
  }
}

export { createColumnHelper, type ColumnDef } from '@tanstack/react-table';

// ------------------------------------------------------------ pagination

/**
 * Cursor pagination state for `{items, nextCursor}` lists: pass `cursor` to
 * the query, then `<DataTable pagination={{ ...pager, nextCursor: data?.nextCursor }} />`.
 * Call `reset()` when filters change.
 */
export function useCursorPagination() {
  const [stack, setStack] = useState<(string | undefined)[]>([undefined]);
  const cursor = stack[stack.length - 1];
  const next = useCallback((nextCursor: string) => setStack((s) => [...s, nextCursor]), []);
  const prev = useCallback(() => setStack((s) => (s.length > 1 ? s.slice(0, -1) : s)), []);
  const reset = useCallback(() => setStack([undefined]), []);
  return { cursor, page: stack.length, hasPrev: stack.length > 1, next, prev, reset };
}

export interface DataTablePagination {
  page: number;
  hasPrev: boolean;
  /** The list's `nextCursor` (null/undefined on the last page). */
  nextCursor?: string | null;
  next: (cursor: string) => void;
  prev: () => void;
}

// ----------------------------------------------------------------- table

export interface DataTableProps<T> {
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  columns: ColumnDef<T, any>[];
  data: T[] | undefined;
  /** First load: skeleton rows instead of data. */
  loading?: boolean;
  /** A refetch is running (keeps rows, dims them). */
  fetching?: boolean;
  skeletonRows?: number;
  /** Shown when `data` is empty (an <EmptyState size="compact" />). */
  empty?: ReactNode;
  getRowId?: (row: T) => string;
  /** Makes rows clickable (keyboard: Enter). */
  onRowClick?: (row: T) => void;
  /** Card renderer for small screens; default lists every column as label/value. */
  mobileCard?: (row: T) => ReactNode;
  pagination?: DataTablePagination;
  /** Screen-reader caption. */
  caption?: string;
  className?: string;
}

/**
 * TanStack table in the card style: hairline rows, muted header, skeleton
 * rows while loading, an empty state, clickable rows, cursor pagination; under
 * `md` every row becomes a stacked card.
 */
export function DataTable<T>({
  columns,
  data,
  loading = false,
  fetching = false,
  skeletonRows = 6,
  empty,
  getRowId,
  onRowClick,
  mobileCard,
  pagination,
  caption,
  className,
}: DataTableProps<T>) {
  const rows = useMemo(() => data ?? [], [data]);
  // eslint-disable-next-line react-hooks/incompatible-library
  const table = useReactTable({
    data: rows,
    columns,
    getCoreRowModel: getCoreRowModel(),
    getRowId: getRowId ? (r) => getRowId(r) : undefined,
  });
  const showSkeleton = loading && rows.length === 0;
  const isEmpty = !loading && rows.length === 0;
  const visibleColumns = table.getVisibleLeafColumns();

  const rowProps = (row: Row<T>) =>
    onRowClick
      ? {
          tabIndex: 0,
          role: 'link' as const,
          onClick: () => onRowClick(row.original),
          onKeyDown: (e: KeyboardEvent) => {
            if (e.key === 'Enter') onRowClick(row.original);
          },
        }
      : {};

  return (
    <div className={cn('flex flex-col', className)} aria-busy={loading || fetching || undefined}>
      {/* ≥ md: table */}
      <div className={cn('thin-scrollbar hidden overflow-x-auto md:block', fetching && 'opacity-70 transition-opacity')}>
        <table className="w-full border-separate border-spacing-0 text-sm">
          {caption && <caption className="sr-only">{caption}</caption>}
          <thead>
            {table.getHeaderGroups().map((hg) => (
              <tr key={hg.id}>
                {hg.headers.map((h) => (
                  <th
                    key={h.id}
                    scope="col"
                    className={cn(
                      'h-11 border-b bg-muted/50 px-4 text-start text-xs font-medium whitespace-nowrap text-muted-foreground first:rounded-s-xl last:rounded-e-xl',
                      h.column.columnDef.meta?.className,
                    )}
                  >
                    {h.isPlaceholder ? null : flexRender(h.column.columnDef.header, h.getContext())}
                  </th>
                ))}
              </tr>
            ))}
          </thead>
          <tbody>
            {showSkeleton &&
              Array.from({ length: skeletonRows }, (_, i) => (
                <tr key={`sk-${i}`}>
                  {visibleColumns.map((c, j) => (
                    <td key={c.id} className={cn('h-14 border-b px-4', c.columnDef.meta?.className)}>
                      <Skeleton className="h-4" style={{ width: `${45 + ((i * 7 + j * 13) % 45)}%` }} />
                    </td>
                  ))}
                </tr>
              ))}
            {table.getRowModel().rows.map((row) => (
              <tr
                key={row.id}
                {...rowProps(row)}
                className={cn('group/row transition-colors', onRowClick && 'cursor-pointer outline-none hover:bg-muted/40 focus-visible:bg-accent')}
              >
                {row.getVisibleCells().map((cell) => (
                  <td key={cell.id} className={cn('h-14 border-b px-4 py-2 align-middle group-last/row:border-b-0', cell.column.columnDef.meta?.className)}>
                    {flexRender(cell.column.columnDef.cell, cell.getContext())}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {/* < md: stacked cards */}
      <ul className={cn('flex flex-col gap-3 md:hidden', fetching && 'opacity-70')}>
        {showSkeleton &&
          Array.from({ length: Math.min(skeletonRows, 4) }, (_, i) => (
            <li key={`sk-${i}`} className="flex flex-col gap-3 rounded-2xl border bg-card p-4">
              <Skeleton className="h-4 w-1/2" />
              <Skeleton className="h-3.5 w-3/4" />
              <Skeleton className="h-3.5 w-2/5" />
            </li>
          ))}
        {table.getRowModel().rows.map((row) => (
          <li
            key={row.id}
            {...rowProps(row)}
            className={cn(
              'rounded-2xl border bg-card p-4 shadow-card',
              onRowClick && 'cursor-pointer outline-none active:bg-muted/40 focus-visible:ring-3 focus-visible:ring-ring/30',
            )}
          >
            {mobileCard ? (
              mobileCard(row.original)
            ) : (
              <dl className="flex flex-col gap-2.5 text-sm">
                {row.getVisibleCells().map((cell) => {
                  const meta = cell.column.columnDef.meta;
                  if (meta?.hideOnMobile) return null;
                  const content = flexRender(cell.column.columnDef.cell, cell.getContext());
                  if (meta?.mobileTitle) {
                    return (
                      <div key={cell.id} className="font-bold">
                        {content}
                      </div>
                    );
                  }
                  const header = cell.column.columnDef.header;
                  return (
                    <div key={cell.id} className="flex items-center justify-between gap-4">
                      <dt className="shrink-0 text-xs text-muted-foreground">{typeof header === 'string' ? header : cell.column.id}</dt>
                      <dd className="min-w-0 text-end">{content}</dd>
                    </div>
                  );
                })}
              </dl>
            )}
          </li>
        ))}
      </ul>

      {isEmpty && empty}

      {pagination && (pagination.hasPrev || pagination.nextCursor) && (
        <nav aria-label="صفحه‌بندی" className="mt-4 flex items-center justify-between gap-3">
          <span className="text-xs text-muted-foreground">صفحه {toPersianDigits(pagination.page)}</span>
          <div className="flex items-center gap-2">
            <Button variant="outline" size="sm" disabled={!pagination.hasPrev || fetching} onClick={pagination.prev}>
              <ChevronRight className="ltr:rotate-180" />
              قبلی
            </Button>
            <Button
              variant="outline"
              size="sm"
              disabled={!pagination.nextCursor || fetching}
              onClick={() => pagination.nextCursor && pagination.next(pagination.nextCursor)}
            >
              بعدی
              <ChevronLeft className="ltr:rotate-180" />
            </Button>
          </div>
        </nav>
      )}
    </div>
  );
}
