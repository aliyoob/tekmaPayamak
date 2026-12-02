import { LoaderCircle } from 'lucide-react';
import { cn } from '../lib/cn';

/** Small inline spinner for buttons and inline actions (pages use skeletons). */
export function Spinner({ className, label = 'در حال بارگذاری' }: { className?: string; label?: string }) {
  return <LoaderCircle role="status" aria-label={label} className={cn('size-4 animate-spin', className)} />;
}
