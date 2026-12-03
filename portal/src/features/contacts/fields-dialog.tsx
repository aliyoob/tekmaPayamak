'use client';

import { useQueryClient } from '@tanstack/react-query';
import { Button, Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, FormError, Input, toast, toPersianDigits } from '@tekma/ui';
import { Plus, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { useReplaceContactFields } from '@/api/generated/contacts/contacts';
import type { ContactField } from '@/api/generated/model';
import { errorMessage } from '@/lib/errors';
import { invalidateContacts } from './shared';

const KEY_RE = /^[a-z][a-z0-9_]{0,29}$/;
const MAX = 20;

/** Custom contact fields (usable as `{key}` in messages); at most 20. */
export function FieldsDialog({ open, onOpenChange, fields }: { open: boolean; onOpenChange: (o: boolean) => void; fields: ContactField[] }) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">{open && <FieldsForm fields={fields} onDone={() => onOpenChange(false)} />}</DialogContent>
    </Dialog>
  );
}

function FieldsForm({ fields, onDone }: { fields: ContactField[]; onDone: () => void }) {
  const queryClient = useQueryClient();
  const [rows, setRows] = useState(() => fields.map((f, i) => ({ id: i, ...f })));
  const [nextId, setNextId] = useState(fields.length);
  const [submitted, setSubmitted] = useState(false);
  const save = useReplaceContactFields({
    mutation: {
      meta: { inlineErrors: true },
      onSuccess: () => {
        toast.success('فیلدها ذخیره شد.');
        void invalidateContacts(queryClient);
        onDone();
      },
    },
  });
  const keyError = (key: string, i: number) =>
    !KEY_RE.test(key) ? 'فقط حروف کوچک انگلیسی، عدد و _' : ['name', 'mobile'].includes(key) || rows.findIndex((r) => r.key === key) !== i ? 'تکراری است' : null;
  const invalid = rows.some((r, i) => !r.label.trim() || keyError(r.key, i));
  const removed = fields.filter((f) => !rows.some((r) => r.key === f.key));

  return (
    <form
      noValidate
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault();
        setSubmitted(true);
        if (!invalid) save.mutate({ data: { items: rows.map((r) => ({ key: r.key, label: r.label.trim() })) } });
      }}
    >
      <DialogHeader>
        <DialogTitle>فیلدهای سفارشی</DialogTitle>
        <DialogDescription>در متن پیام با {'{کلید}'} جایگزین می‌شوند.</DialogDescription>
      </DialogHeader>
      <ul className="flex flex-col gap-2.5">
        {rows.map((r, i) => {
          const kErr = submitted || r.key ? keyError(r.key, i) : null;
          const lErr = submitted && !r.label.trim();
          return (
            <li key={r.id} className="grid grid-cols-[1fr_1fr_auto] items-start gap-2">
              <div className="flex flex-col gap-1">
                <Input
                  aria-label={`عنوان فیلد ${toPersianDigits(i + 1)}`}
                  aria-invalid={lErr || undefined}
                  placeholder="عنوان (شهر)"
                  value={r.label}
                  maxLength={50}
                  onChange={(e) => setRows((rs) => rs.map((x) => (x.id === r.id ? { ...x, label: e.target.value } : x)))}
                  className="h-10"
                />
              </div>
              <div className="flex flex-col gap-1">
                <Input
                  dir="ltr"
                  aria-label={`کلید فیلد ${toPersianDigits(i + 1)}`}
                  aria-invalid={!!kErr || undefined}
                  placeholder="city"
                  value={r.key}
                  maxLength={30}
                  onChange={(e) => setRows((rs) => rs.map((x) => (x.id === r.id ? { ...x, key: e.target.value.toLowerCase().replace(/\s+/g, '_') } : x)))}
                  className="h-10 font-mono text-[0.8125rem]"
                />
                {kErr && <span className="text-xs text-destructive">{kErr}</span>}
              </div>
              <Button type="button" variant="ghost" size="icon" aria-label="حذف فیلد" onClick={() => setRows((rs) => rs.filter((x) => x.id !== r.id))}>
                <Trash2 />
              </Button>
            </li>
          );
        })}
      </ul>
      <Button
        type="button"
        variant="soft"
        size="sm"
        className="self-start"
        disabled={rows.length >= MAX}
        onClick={() => {
          setRows((rs) => [...rs, { id: nextId, key: '', label: '' }]);
          setNextId((n) => n + 1);
        }}
      >
        <Plus />
        فیلد تازه
      </Button>
      {removed.length > 0 && (
        <p className="rounded-xl bg-tone-amber-soft px-3 py-2.5 text-[0.8125rem] text-foreground/85">
          مقدار {removed.map((f) => `«${f.label}»`).join('، ')} از همه مخاطبان پاک می‌شود.
        </p>
      )}
      <FormError>{save.error ? errorMessage(save.error) : null}</FormError>
      <DialogFooter>
        <Button type="button" variant="secondary" onClick={onDone}>
          انصراف
        </Button>
        <Button type="submit" loading={save.isPending}>
          ذخیره
        </Button>
      </DialogFooter>
    </form>
  );
}
