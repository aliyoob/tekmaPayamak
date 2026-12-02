import { MockBadgeStatic } from '@/components/layout/mock-badge-static';

export default function AuthLayout({ children }: { children: React.ReactNode }) {
  return (
    <main className="relative flex min-h-svh flex-col items-center justify-center gap-6 bg-gradient-to-b from-primary/5 to-background p-4">
      <div className="flex flex-col items-center gap-2 text-center">
        <span className="grid size-12 place-items-center rounded-2xl bg-primary text-xl font-bold text-primary-foreground" aria-hidden>
          ت
        </span>
        <p className="font-bold">تکما پیامک</p>
        <MockBadgeStatic />
      </div>
      {children}
      <p className="text-xs text-muted-foreground">دسترسی فقط برای کارکنان مجاز؛ همه فعالیت‌ها ثبت می‌شود.</p>
    </main>
  );
}
