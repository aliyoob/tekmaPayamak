'use client';

import { Button, Card, EmptyState } from '@tekma/ui';
import { Lock } from 'lucide-react';
import Link from 'next/link';

/** A page the member's role may not use (the nav hides it; direct links land here). */
export function NoAccess({ title = 'نقش شما به این بخش دسترسی ندارد.' }: { title?: string }) {
  return (
    <Card>
      <EmptyState
        icon={<Lock />}
        tone="slate"
        title={title}
        description="از مالک یا مدیر حساب بخواهید نقش شما را تغییر دهد."
        action={
          <Button asChild variant="secondary">
            <Link href="/">پیشخوان</Link>
          </Button>
        }
      />
    </Card>
  );
}
