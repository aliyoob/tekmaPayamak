'use client';

import { cn } from '@tekma/ui';
import { Building2, Fingerprint, MapPin, ScanFace, ShieldCheck, Smartphone, Users } from 'lucide-react';
import { useEffect, useState, type ReactNode } from 'react';
import { HeroIllustration } from './status-hero';

const PERSON_ROWS = [
  { icon: <Fingerprint />, label: 'ثبت احوال' },
  { icon: <Smartphone />, label: 'شاهکار (مالکیت موبایل)' },
  { icon: <MapPin />, label: 'کد پستی و نشانی' },
];
const COMPANY_ROWS = [
  { icon: <Building2 />, label: 'سامانه اشخاص حقوقی' },
  { icon: <Users />, label: 'صاحبان امضای مجاز' },
];

/**
 * The calm «checking» state while the inquiries run in the background (the
 * page polls GET /kyc every 2s): a slowly breathing shield, an indeterminate
 * bar and the registries being asked, highlighted in turn.
 */
export function CheckingView({ kind = 'person' }: { kind?: 'person' | 'company' }) {
  const rows = kind === 'person' ? PERSON_ROWS : COMPANY_ROWS;
  const [tick, setTick] = useState(0);
  useEffect(() => {
    const t = setInterval(() => setTick((x) => x + 1), 1400);
    return () => clearInterval(t);
  }, []);
  const active = tick % rows.length;
  return (
    <div className="flex animate-fade-up flex-col items-center gap-6 py-6 text-center sm:py-10" role="status" aria-live="polite">
      <HeroIllustration tone="indigo" icon={kind === 'person' ? <ScanFace /> : <ShieldCheck />} pulse />
      <div className="flex flex-col gap-2">
        <h2 className="text-xl font-black">{kind === 'person' ? 'در حال استعلام هویت…' : 'در حال استعلام شرکت…'}</h2>
        <p className="text-sm text-muted-foreground">معمولاً چند ثانیه طول می‌کشد؛ لازم نیست صفحه را ترک کنید.</p>
      </div>
      <div className="h-1.5 w-full max-w-xs overflow-hidden rounded-full bg-muted" aria-hidden>
        <div className="h-full w-1/3 rounded-full bg-primary motion-safe:animate-[kyc-indeterminate_1.6s_ease-in-out_infinite]" />
      </div>
      <ul className="flex w-full max-w-sm flex-col gap-2">
        {rows.map((r, i) => (
          <Row key={r.label} icon={r.icon} label={r.label} active={i === active} />
        ))}
      </ul>
      <style>{`@keyframes kyc-indeterminate { 0% { transform: translateX(160%); } 100% { transform: translateX(-320%); } }`}</style>
    </div>
  );
}

function Row({ icon, label, active }: { icon: ReactNode; label: string; active: boolean }) {
  return (
    <li
      className={cn(
        'flex items-center gap-3 rounded-xl border px-3.5 py-2.5 text-sm transition-[background-color,border-color,color] duration-500',
        active ? 'border-primary/30 bg-primary-soft/50 text-foreground' : 'bg-card text-muted-foreground',
      )}
    >
      <span className={cn('grid size-8 place-items-center rounded-lg [&_svg]:size-4', active ? 'bg-card text-primary shadow-card' : 'bg-muted')}>{icon}</span>
      <span className="flex-1 text-start">{label}</span>
      <span className="flex gap-1" aria-hidden>
        {[0, 1, 2].map((d) => (
          <span
            key={d}
            className={cn('size-1.5 rounded-full', active ? 'bg-primary motion-safe:animate-bounce' : 'bg-muted-foreground/30')}
            style={{ animationDelay: `${d * 120}ms` }}
          />
        ))}
      </span>
    </li>
  );
}
