'use client';

import { useQueryClient } from '@tanstack/react-query';
import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Field,
  FileDrop,
  FormError,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  toast,
} from '@tekma/ui';
import { Upload } from 'lucide-react';
import { useState } from 'react';
import { useImportContacts } from '@/api/generated/contacts/contacts';
import type { ContactGroup, ContactImportResult } from '@/api/generated/model';
import { ImportReport } from './import-report';
import { errorMessage } from '@/lib/errors';
import { ALL, invalidateContacts } from './shared';

/** CSV/Excel → the phone book (optionally into a group), then the report. */
export function ImportDialog({
  open,
  onOpenChange,
  groups,
  defaultGroupId,
}: {
  open: boolean;
  onOpenChange: (o: boolean) => void;
  groups: ContactGroup[];
  defaultGroupId: string;
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        {open && <ImportForm groups={groups} defaultGroupId={defaultGroupId} onDone={() => onOpenChange(false)} />}
      </DialogContent>
    </Dialog>
  );
}

function ImportForm({ groups, defaultGroupId, onDone }: { groups: ContactGroup[]; defaultGroupId: string; onDone: () => void }) {
  const queryClient = useQueryClient();
  const [file, setFile] = useState<File | null>(null);
  const [groupId, setGroupId] = useState(defaultGroupId);
  const [result, setResult] = useState<ContactImportResult | null>(null);
  const run = useImportContacts({
    mutation: {
      meta: { inlineErrors: true },
      onSuccess: (r) => {
        setResult(r);
        toast.success('ورود مخاطبان انجام شد.');
        void invalidateContacts(queryClient);
      },
    },
  });

  if (result) {
    return (
      <div className="flex flex-col gap-5">
        <DialogHeader>
          <DialogTitle>نتیجه ورود</DialogTitle>
          <DialogDescription dir="auto">{file?.name}</DialogDescription>
        </DialogHeader>
        <ImportReport report={result} />
        <DialogFooter>
          <Button onClick={onDone}>بستن</Button>
        </DialogFooter>
      </div>
    );
  }

  return (
    <form
      noValidate
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault();
        if (file) run.mutate({ data: { file, ...(groupId !== ALL ? { groupId } : {}) } });
      }}
    >
      <DialogHeader>
        <DialogTitle>ورود از فایل</DialogTitle>
        <DialogDescription>ستون «موبایل» لازم است؛ «نام» و فیلدهای سفارشی اختیاری‌اند.</DialogDescription>
      </DialogHeader>
      <FileDrop
        accept=".csv,.xlsx,.txt"
        maxSize={10 * 1024 * 1024}
        onFiles={(f) => setFile(f[0] ?? null)}
        onError={(m) => toast.error(m)}
        hint="CSV یا Excel تا ۱۰ مگابایت و ۲۰ هزار ردیف"
        files={file ? [file] : undefined}
        onRemove={() => setFile(null)}
      />
      <Field label="افزودن به گروه">
        <Select value={groupId} onValueChange={setGroupId}>
          <SelectTrigger>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={ALL}>بدون گروه</SelectItem>
            {groups.map((g) => (
              <SelectItem key={g.id} value={g.id}>
                {g.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </Field>
      <FormError>{run.error ? errorMessage(run.error) : null}</FormError>
      <DialogFooter>
        <Button type="button" variant="secondary" onClick={onDone}>
          انصراف
        </Button>
        <Button type="submit" disabled={!file} loading={run.isPending}>
          <Upload />
          ورود مخاطبان
        </Button>
      </DialogFooter>
    </form>
  );
}
