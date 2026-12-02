'use client';

import { Button, CopyField, Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, Input, toEnglishDigits } from '@tekma/ui';
import { KeyRound, TriangleAlert, X } from 'lucide-react';
import { useState } from 'react';
import { isIpOrCidr } from './labels';

/** The one-time secret of a new key or webhook: highlighted, copyable, with a warning. */
export function SecretDialog({ secret, title, onClose }: { secret: string | null; title: string; onClose: () => void }) {
  return (
    <Dialog open={!!secret} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-lg" onInteractOutside={(e) => e.preventDefault()}>
        <DialogHeader>
          <span aria-hidden className="mb-2 grid size-12 place-items-center rounded-2xl bg-tone-green-soft text-tone-green">
            <KeyRound className="size-6" />
          </span>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription className="sr-only">کلید محرمانه فقط یک بار نمایش داده می‌شود.</DialogDescription>
        </DialogHeader>
        {secret && (
          <div className="rounded-2xl bg-[linear-gradient(135deg,var(--primary),var(--tone-violet))] p-0.5">
            <CopyField value={secret} label="کلید محرمانه" className="h-12 rounded-[0.9rem] border-0 bg-card" />
          </div>
        )}
        <p className="flex items-start gap-2 rounded-xl bg-tone-amber-soft px-3 py-2.5 text-[0.8125rem] leading-6">
          <TriangleAlert className="mt-1 size-4 shrink-0 text-tone-amber" />
          <span className="text-foreground/85">فقط همین یک بار نمایش داده می‌شود؛ آن را جای امنی ذخیره کنید.</span>
        </p>
        <DialogFooter>
          <Button onClick={onClose}>ذخیره کردم</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** IP allowlist editor: type an address or CIDR and press Enter (or comma) to add it. */
export function IpChips({ value, onChange, id }: { value: string[]; onChange: (v: string[]) => void; id?: string }) {
  const [draft, setDraft] = useState('');
  const [error, setError] = useState<string | null>(null);
  const add = () => {
    const parts = toEnglishDigits(draft)
      .split(/[\s,،]+/)
      .map((p) => p.trim())
      .filter(Boolean);
    if (!parts.length) return;
    const bad = parts.find((p) => !isIpOrCidr(p));
    if (bad) return setError(`«${bad}» نشانی IP معتبری نیست.`);
    if (value.length + parts.length > 50) return setError('حداکثر ۵۰ نشانی.');
    setError(null);
    onChange([...new Set([...value, ...parts])]);
    setDraft('');
  };
  return (
    <div className="flex flex-col gap-2">
      <div className="flex gap-2">
        <Input
          id={id}
          dir="ltr"
          value={draft}
          onChange={(e) => {
            setDraft(e.target.value);
            setError(null);
          }}
          onKeyDown={(e) => {
            if (e.key === 'Enter' || e.key === ',') {
              e.preventDefault();
              add();
            }
          }}
          onBlur={() => draft.trim() && add()}
          placeholder="185.143.233.10 یا 10.0.0.0/24"
          aria-invalid={!!error || undefined}
          className="font-mono text-[0.8125rem]"
        />
        <Button type="button" variant="secondary" onClick={add} disabled={!draft.trim()}>
          افزودن
        </Button>
      </div>
      {error && <p className="text-[0.8125rem] text-destructive">{error}</p>}
      {value.length > 0 ? (
        <ul className="flex flex-wrap gap-1.5">
          {value.map((ip) => (
            <li key={ip} className="inline-flex h-7 items-center gap-1 rounded-lg bg-muted ps-2.5 pe-1 font-mono text-xs" dir="ltr">
              {ip}
              <button
                type="button"
                aria-label={`حذف ${ip}`}
                onClick={() => onChange(value.filter((x) => x !== ip))}
                className="grid size-5 place-items-center rounded text-muted-foreground outline-none hover:bg-card hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/40"
              >
                <X className="size-3" />
              </button>
            </li>
          ))}
        </ul>
      ) : (
        <p className="text-xs text-muted-foreground">خالی = همه IPها مجازند.</p>
      )}
    </div>
  );
}
