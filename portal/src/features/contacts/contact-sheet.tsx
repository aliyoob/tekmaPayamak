'use client';

import { zodResolver } from '@hookform/resolvers/zod';
import { useQueryClient } from '@tanstack/react-query';
import {
  Button,
  cn,
  ConfirmDialog,
  Field,
  FormError,
  Input,
  isMobile,
  MobileText,
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
  toast,
} from '@tekma/ui';
import { BellOff, Check, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { Controller, useForm } from 'react-hook-form';
import { z } from 'zod';
import { isApiError } from '@/api/fetcher';
import { useCreateContact, useDeleteContact, useUpdateContact } from '@/api/generated/contacts/contacts';
import type { Contact, ContactField, ContactGroup } from '@/api/generated/model';
import { applyCodeToField, applyFieldErrors, errorMessage } from '@/lib/errors';
import { invalidateContacts } from './shared';

const schema = z.object({
  mobile: z.string().trim(),
  name: z.string().trim().max(100, 'نام حداکثر ۱۰۰ نویسه است.'),
  fields: z.record(z.string(), z.string().max(200, 'حداکثر ۲۰۰ نویسه.')),
  groupIds: z.array(z.string()),
});
type Values = z.infer<typeof schema>;

/** Add (`contact` = 'new') or edit a contact in a side sheet. */
export function ContactSheet({
  contact,
  onClose,
  fields,
  groups,
  defaultGroupId,
  canManage,
}: {
  contact: Contact | 'new' | null;
  onClose: () => void;
  fields: ContactField[];
  groups: ContactGroup[];
  defaultGroupId?: string;
  canManage: boolean;
}) {
  return (
    <Sheet open={!!contact} onOpenChange={(o) => !o && onClose()}>
      <SheetContent side="end" className="data-[side=end]:max-w-md">
        {contact && (
          <ContactForm
            key={contact === 'new' ? 'new' : contact.id}
            contact={contact}
            onClose={onClose}
            fields={fields}
            groups={groups}
            defaultGroupId={defaultGroupId}
            canManage={canManage}
          />
        )}
      </SheetContent>
    </Sheet>
  );
}

function ContactForm({
  contact,
  onClose,
  fields,
  groups,
  defaultGroupId,
  canManage,
}: {
  contact: Contact | 'new';
  onClose: () => void;
  fields: ContactField[];
  groups: ContactGroup[];
  defaultGroupId?: string;
  canManage: boolean;
}) {
  const isNew = contact === 'new';
  const queryClient = useQueryClient();
  const [formError, setFormError] = useState<string | null>(null);
  const [confirm, setConfirm] = useState(false);
  const form = useForm<Values>({
    resolver: zodResolver(
      schema.superRefine((v, ctx) => {
        if (isNew && !isMobile(v.mobile)) ctx.addIssue({ code: 'custom', path: ['mobile'], message: 'شماره موبایل ایران را درست وارد کنید.' });
      }),
    ),
    defaultValues: isNew
      ? { mobile: '', name: '', fields: {}, groupIds: defaultGroupId ? [defaultGroupId] : [] }
      : { mobile: contact.mobile, name: contact.name ?? '', fields: { ...contact.fields }, groupIds: [...contact.groupIds] },
  });
  const done = (msg: string) => {
    toast.success(msg);
    void invalidateContacts(queryClient);
    onClose();
  };
  const onError = (e: unknown) => {
    if (applyCodeToField(e, form.setError, { contact_exists: 'mobile', invalid_mobile: 'mobile' })) return;
    const rest = applyFieldErrors(e, form.setError, { fields: ['mobile', 'name'] });
    if (!isApiError(e) || !e.fieldErrors.length || rest.length) setFormError(errorMessage(e));
  };
  const create = useCreateContact({ mutation: { meta: { inlineErrors: true }, onSuccess: () => done('مخاطب اضافه شد.'), onError } });
  const update = useUpdateContact({ mutation: { meta: { inlineErrors: true }, onSuccess: () => done('تغییرات ذخیره شد.'), onError } });
  const remove = useDeleteContact({ mutation: { onSuccess: () => done('مخاطب حذف شد.') } });
  const errors = form.formState.errors;

  return (
    <form
      noValidate
      className="flex h-full flex-col"
      onSubmit={form.handleSubmit((v) => {
        setFormError(null);
        const values = Object.fromEntries(Object.entries(v.fields).filter(([k]) => fields.some((f) => f.key === k)));
        if (isNew) {
          const filled = Object.fromEntries(Object.entries(values).filter(([, x]) => x.trim()));
          create.mutate({ data: { mobile: v.mobile, ...(v.name ? { name: v.name } : {}), fields: filled, groupIds: v.groupIds } });
        } else {
          update.mutate({ contactId: contact.id, data: { name: v.name || null, fields: values, groupIds: v.groupIds } });
        }
      })}
    >
      <SheetHeader className="border-b">
        <SheetTitle>{isNew ? 'مخاطب جدید' : 'ویرایش مخاطب'}</SheetTitle>
        <SheetDescription className="sr-only">موبایل، نام، فیلدها و گروه‌های مخاطب</SheetDescription>
        {!isNew && <MobileText value={contact.mobile} className="mt-1 text-lg font-black" />}
      </SheetHeader>
      <div className="thin-scrollbar flex flex-1 flex-col gap-5 overflow-y-auto p-5">
        {!isNew && contact.optedOut && (
          <p className="flex items-center gap-2 rounded-xl bg-tone-rose-soft px-3 py-2.5 text-[0.8125rem] text-tone-rose">
            <BellOff className="size-4 shrink-0" />
            <span className="text-foreground/85">لغو۱۱ داده است؛ پیام تبلیغاتی دریافت نمی‌کند.</span>
          </p>
        )}
        {isNew && (
          <Field label="موبایل" required error={errors.mobile?.message}>
            <Input {...form.register('mobile')} dir="ltr" inputMode="tel" placeholder="0912 345 6789" autoFocus className="text-start" />
          </Field>
        )}
        <Field label="نام" error={errors.name?.message}>
          <Input {...form.register('name')} placeholder="نام و نام خانوادگی" disabled={!canManage} />
        </Field>
        {fields.map((f) => (
          <Field key={f.key} label={f.label} error={errors.fields?.[f.key]?.message}>
            <Input {...form.register(`fields.${f.key}`)} disabled={!canManage} />
          </Field>
        ))}
        {groups.length > 0 && (
          <Controller
            control={form.control}
            name="groupIds"
            render={({ field }) => (
              <fieldset className="flex flex-col gap-2.5">
                <legend className="mb-2.5 text-sm font-medium">گروه‌ها</legend>
                <div className="flex flex-wrap gap-2">
                  {groups.map((g) => {
                    const on = field.value.includes(g.id);
                    return (
                      <button
                        key={g.id}
                        type="button"
                        role="checkbox"
                        aria-checked={on}
                        disabled={!canManage}
                        onClick={() => field.onChange(on ? field.value.filter((x) => x !== g.id) : [...field.value, g.id])}
                        className={cn(
                          'inline-flex h-8 items-center gap-1.5 rounded-full border px-3 text-[0.8125rem] font-medium transition-colors outline-none focus-visible:ring-3 focus-visible:ring-ring/40 disabled:opacity-60',
                          on ? 'border-primary bg-primary-soft text-primary' : 'bg-card text-muted-foreground hover:bg-muted',
                        )}
                      >
                        {on && <Check className="size-3.5" />}
                        {g.name}
                      </button>
                    );
                  })}
                </div>
              </fieldset>
            )}
          />
        )}
        <FormError>{formError}</FormError>
      </div>
      {canManage && (
        <div className="flex items-center gap-2 border-t p-4">
          {!isNew && (
            <Button type="button" variant="destructive-soft" size="icon" aria-label="حذف مخاطب" onClick={() => setConfirm(true)}>
              <Trash2 />
            </Button>
          )}
          <Button type="button" variant="secondary" className="ms-auto" onClick={onClose}>
            انصراف
          </Button>
          <Button type="submit" loading={create.isPending || update.isPending}>
            {isNew ? 'افزودن' : 'ذخیره'}
          </Button>
        </div>
      )}
      {!isNew && (
        <ConfirmDialog
          open={confirm}
          onOpenChange={setConfirm}
          tone="danger"
          title="حذف مخاطب؟"
          description="از دفترچه و همه گروه‌ها حذف می‌شود."
          confirmLabel="حذف"
          onConfirm={() => remove.mutateAsync({ contactId: contact.id })}
        />
      )}
    </form>
  );
}
