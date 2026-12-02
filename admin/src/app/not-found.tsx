import Link from 'next/link';
import { Button } from '@/components/ui/button';

export default function NotFound() {
  return (
    <main className="flex min-h-svh flex-col items-center justify-center gap-4 p-6 text-center">
      <p className="text-5xl font-bold text-primary">۴۰۴</p>
      <h1 className="text-xl font-bold">صفحه پیدا نشد</h1>
      <p className="text-muted-foreground">نشانی را بررسی کنید یا به داشبورد برگردید.</p>
      <Button asChild>
        <Link href="/">بازگشت به داشبورد</Link>
      </Button>
    </main>
  );
}
