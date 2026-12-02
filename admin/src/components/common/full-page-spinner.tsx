import { Spinner } from '@/components/ui/spinner';

export function FullPageSpinner({ label = 'در حال بارگذاری…' }: { label?: string }) {
  return (
    <div className="flex min-h-svh flex-col items-center justify-center gap-3 text-muted-foreground" role="status" aria-live="polite">
      <Spinner className="size-6" aria-hidden />
      <p className="text-sm">{label}</p>
    </div>
  );
}
