import { Button, EmptyState } from '@tekma/ui';
import { Compass } from 'lucide-react';
import Link from 'next/link';

export default function NotFound() {
  return (
    <main className="grid min-h-svh place-items-center p-6">
      <EmptyState
        icon={<Compass />}
        title="این صفحه پیدا نشد"
        description="نشانی را بررسی کنید یا به پیشخوان برگردید."
        action={
          <Button asChild>
            <Link href="/">پیشخوان</Link>
          </Button>
        }
      />
    </main>
  );
}
