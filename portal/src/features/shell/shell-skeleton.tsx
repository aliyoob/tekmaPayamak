import { LogoMark, Skeleton } from '@tekma/ui';

/** First paint while /auth/me loads: the shell's shape, no spinner. */
export function ShellSkeleton() {
  return (
    <div className="min-h-svh bg-background" aria-busy="true">
      <span className="sr-only">در حال بارگذاری…</span>
      <aside className="fixed inset-y-0 start-0 hidden w-[17rem] flex-col border-e border-sidebar-border bg-sidebar lg:flex">
        <div className="flex h-16 items-center gap-2.5 border-b border-sidebar-border ps-6">
          <LogoMark />
          <Skeleton className="h-4 w-24" />
        </div>
        <div className="flex flex-col gap-2 p-4">
          {Array.from({ length: 9 }, (_, i) => (
            <Skeleton key={i} className="h-11 rounded-xl" style={{ opacity: 1 - i * 0.07 }} />
          ))}
        </div>
      </aside>
      <div className="lg:ps-[17rem]">
        <div className="flex h-16 items-center justify-end gap-3 border-b bg-topbar px-4 sm:px-6 lg:px-8">
          <Skeleton className="h-10 w-28 rounded-xl" />
        </div>
        <div className="mx-auto flex max-w-[1400px] flex-col gap-6 p-4 sm:p-6 lg:p-8">
          <Skeleton className="h-36 rounded-card" />
          <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
            {Array.from({ length: 4 }, (_, i) => (
              <Skeleton key={i} className="h-40 rounded-card" />
            ))}
          </div>
          <Skeleton className="h-80 rounded-card" />
        </div>
      </div>
    </div>
  );
}
