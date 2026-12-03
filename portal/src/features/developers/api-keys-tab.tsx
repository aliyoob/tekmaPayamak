'use client';

import { useQueryClient } from '@tanstack/react-query';
import {
  Badge,
  Button,
  Card,
  Checkbox,
  cn,
  ConfirmDialog,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  EmptyState,
  Field,
  FormError,
  Hint,
  IconTile,
  Input,
  JalaliDate,
  Label,
  RadioCard,
  RadioGroup,
  Skeleton,
  toast,
  toPersianDigits,
} from '@tekma/ui';
import { FlaskConical, KeyRound, Pencil, Plus, ShieldCheck, Trash2, Zap } from 'lucide-react';
import { useState } from 'react';
import { getListApiKeysQueryKey, useCreateApiKey, useListApiKeys, useRevokeApiKey, useUpdateApiKey } from '@/api/generated/developers/developers';
import type { ApiKey, ApiScope } from '@/api/generated/model';
import { useCan } from '@/features/auth/session';
import { errorMessage } from '@/lib/errors';
import { scopeLabel, SCOPES } from './labels';
import { IpChips, SecretDialog } from './shared';

export function ApiKeysTab() {
  const queryClient = useQueryClient();
  const list = useListApiKeys();
  const [editing, setEditing] = useState<ApiKey | 'new' | null>(null);
  const [revoking, setRevoking] = useState<ApiKey | null>(null);
  const [secret, setSecret] = useState<string | null>(null);
  const revoke = useRevokeApiKey({
    mutation: {
      onSuccess: () => {
        toast.success('کلید باطل شد.');
        void queryClient.invalidateQueries({ queryKey: getListApiKeysQueryKey() });
      },
    },
  });
  const items = list.data?.items ?? [];

  return (
    <Card className="flex flex-col">
      <div className="flex items-center justify-between gap-3 border-b p-4 sm:px-6">
        <div>
          <h2 className="text-[0.9375rem] font-bold">کلیدهای API</h2>
          <p className="text-xs text-muted-foreground">آزمایشی (sk_test) بدون هزینه و بدون ارسال واقعی است.</p>
        </div>
        <Button onClick={() => setEditing('new')}>
          <Plus />
          کلید جدید
        </Button>
      </div>
      {list.isPending ? (
        <div className="flex flex-col gap-3 p-4 sm:p-6">
          {Array.from({ length: 3 }, (_, i) => (
            <Skeleton key={i} className="h-20 rounded-2xl" />
          ))}
        </div>
      ) : !items.length ? (
        <EmptyState
          icon={<KeyRound />}
          title="هنوز کلیدی نساخته‌اید"
          action={
            <Button onClick={() => setEditing('new')}>
              <Plus />
              کلید جدید
            </Button>
          }
        />
      ) : (
        <ul className="divide-y">
          {items.map((k) => (
            <KeyRow key={k.id} apiKey={k} onEdit={() => setEditing(k)} onRevoke={() => setRevoking(k)} />
          ))}
        </ul>
      )}

      <KeyDialog
        apiKey={editing}
        onClose={() => setEditing(null)}
        onCreated={(s) => {
          setEditing(null);
          setSecret(s);
        }}
      />
      <SecretDialog secret={secret} title="کلید ساخته شد" onClose={() => setSecret(null)} />
      <ConfirmDialog
        open={!!revoking}
        onOpenChange={(o) => !o && setRevoking(null)}
        tone="danger"
        title={`باطل کردن «${revoking?.name ?? ''}»؟`}
        description="درخواست‌های این کلید از همین لحظه رد می‌شوند و قابل بازگشت نیست."
        confirmLabel="باطل کن"
        onConfirm={() => revoking && revoke.mutateAsync({ apiKeyId: revoking.id })}
      />
    </Card>
  );
}

function KeyRow({ apiKey: k, onEdit, onRevoke }: { apiKey: ApiKey; onEdit: () => void; onRevoke: () => void }) {
  const revoked = !!k.revokedAt;
  return (
    <li className={cn('flex flex-col gap-3 p-4 sm:flex-row sm:items-center sm:px-6', revoked && 'opacity-60')}>
      <div className="flex min-w-0 flex-1 items-start gap-3">
        <IconTile tone={revoked ? 'slate' : k.live ? 'green' : 'violet'} size="sm" className="mt-0.5">
          {k.live ? <Zap /> : <FlaskConical />}
        </IconTile>
        <div className="flex min-w-0 flex-col gap-1.5">
          <div className="flex flex-wrap items-center gap-2">
            <span className="font-bold">{k.name}</span>
            <Badge tone={k.live ? 'green' : 'violet'}>{k.live ? 'واقعی' : 'آزمایشی'}</Badge>
            {revoked && <Badge tone="rose">باطل شده</Badge>}
          </div>
          <code dir="ltr" className="w-fit rounded-md bg-muted px-1.5 py-0.5 font-mono text-xs">
            {k.prefix}••••••••
          </code>
          <div className="flex flex-wrap gap-1">
            {k.scopes.map((s) => (
              <Badge key={s} tone="slate">
                {scopeLabel[s] ?? s}
              </Badge>
            ))}
            <Badge tone="outline">
              <ShieldCheck />
              {k.allowedIps.length ? `${toPersianDigits(k.allowedIps.length)} IP مجاز` : 'همه IPها'}
            </Badge>
          </div>
        </div>
      </div>
      <div className="flex items-center gap-2 sm:flex-col sm:items-end">
        <span className="text-xs text-muted-foreground">
          {revoked ? (
            <>
              باطل: <JalaliDate value={k.revokedAt} format="relative" />
            </>
          ) : k.lastUsedAt ? (
            <>
              آخرین استفاده <JalaliDate value={k.lastUsedAt} format="relative" />
            </>
          ) : (
            'بدون استفاده'
          )}
        </span>
        {!revoked && (
          <span className="ms-auto flex gap-1 sm:ms-0">
            <Hint label="ویرایش">
              <Button variant="ghost" size="icon-sm" aria-label={`ویرایش ${k.name}`} onClick={onEdit}>
                <Pencil />
              </Button>
            </Hint>
            <Hint label="باطل کردن">
              <Button variant="ghost" size="icon-sm" aria-label={`باطل کردن ${k.name}`} onClick={onRevoke} className="text-tone-rose">
                <Trash2 />
              </Button>
            </Hint>
          </span>
        )}
      </div>
    </li>
  );
}

function KeyDialog({ apiKey, onClose, onCreated }: { apiKey: ApiKey | 'new' | null; onClose: () => void; onCreated: (secret: string) => void }) {
  return (
    <Dialog open={!!apiKey} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-lg">
        {apiKey && <KeyForm key={apiKey === 'new' ? 'new' : apiKey.id} apiKey={apiKey} onClose={onClose} onCreated={onCreated} />}
      </DialogContent>
    </Dialog>
  );
}

function KeyForm({ apiKey, onClose, onCreated }: { apiKey: ApiKey | 'new'; onClose: () => void; onCreated: (secret: string) => void }) {
  const isNew = apiKey === 'new';
  const { me } = useCan();
  const canLive = (me?.account?.kycLevel ?? 0) >= 1;
  const queryClient = useQueryClient();
  const [name, setName] = useState(isNew ? '' : apiKey.name);
  const [live, setLive] = useState(isNew ? canLive : apiKey.live);
  const [scopes, setScopes] = useState<ApiScope[]>(isNew ? ['sms:send', 'messages:read'] : apiKey.scopes);
  const [ips, setIps] = useState<string[]>(isNew ? [] : apiKey.allowedIps);
  const [submitted, setSubmitted] = useState(false);
  const refresh = () => queryClient.invalidateQueries({ queryKey: getListApiKeysQueryKey() });
  const create = useCreateApiKey({
    mutation: {
      meta: { inlineErrors: true },
      onSuccess: (r) => {
        void refresh();
        onCreated(r.secret);
      },
    },
  });
  const update = useUpdateApiKey({
    mutation: {
      meta: { inlineErrors: true },
      onSuccess: () => {
        toast.success('کلید به‌روز شد.');
        void refresh();
        onClose();
      },
    },
  });
  const nameError = submitted && !name.trim() ? 'نامی برای کلید بنویسید.' : null;
  const scopeError = submitted && !scopes.length ? 'دست‌کم یک دسترسی انتخاب کنید.' : null;
  const error = create.error ?? update.error;

  return (
    <form
      noValidate
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault();
        setSubmitted(true);
        if (!name.trim() || !scopes.length) return;
        if (isNew) create.mutate({ data: { name: name.trim(), live, scopes, allowedIps: ips } });
        else update.mutate({ apiKeyId: apiKey.id, data: { name: name.trim(), scopes, allowedIps: ips } });
      }}
    >
      <DialogHeader>
        <DialogTitle>{isNew ? 'کلید جدید' : 'ویرایش کلید'}</DialogTitle>
        <DialogDescription>دسترسی‌ها را به اندازه نیاز بدهید.</DialogDescription>
      </DialogHeader>
      <Field label="نام" error={nameError}>
        <Input value={name} onChange={(e) => setName(e.target.value)} maxLength={80} placeholder="مثلاً سرور اصلی" autoFocus />
      </Field>
      {isNew && (
        <RadioGroup aria-label="نوع کلید" value={live ? 'live' : 'sandbox'} onValueChange={(v) => setLive(v === 'live')} className="grid grid-cols-2 gap-3">
          <RadioCard value="live" disabled={!canLive} className="p-3">
            <IconTile tone="green" size="sm">
              <Zap />
            </IconTile>
            <span className="flex flex-col">
              <span className="text-sm font-bold">واقعی</span>
              <span className="text-[0.6875rem] text-muted-foreground">{canLive ? 'ارسال و هزینه واقعی' : 'پس از احراز هویت'}</span>
            </span>
          </RadioCard>
          <RadioCard value="sandbox" className="p-3">
            <IconTile tone="violet" size="sm">
              <FlaskConical />
            </IconTile>
            <span className="flex flex-col">
              <span className="text-sm font-bold">آزمایشی</span>
              <span className="text-[0.6875rem] text-muted-foreground">رایگان، بدون ارسال</span>
            </span>
          </RadioCard>
        </RadioGroup>
      )}
      <fieldset className="flex flex-col gap-2">
        <legend className="mb-2 text-sm font-medium">دسترسی‌ها</legend>
        <div className="grid grid-cols-2 gap-2">
          {SCOPES.map((s) => {
            const on = scopes.includes(s.value);
            return (
              <label
                key={s.value}
                className={cn(
                  'flex cursor-pointer items-center gap-2.5 rounded-xl border px-3 py-2.5 text-[0.8125rem] transition-colors has-focus-visible:ring-3 has-focus-visible:ring-ring/30',
                  on ? 'border-primary/50 bg-primary-soft/50' : 'hover:bg-muted',
                )}
              >
                <Checkbox checked={on} onCheckedChange={(v) => setScopes(v === true ? [...scopes, s.value] : scopes.filter((x) => x !== s.value))} />
                <span className="flex min-w-0 flex-col">
                  <span className="font-medium">{s.label}</span>
                  <span dir="ltr" className="text-start font-mono text-[0.6875rem] text-muted-foreground">
                    {s.value}
                  </span>
                </span>
              </label>
            );
          })}
        </div>
        {scopeError && <p className="text-[0.8125rem] text-destructive">{scopeError}</p>}
      </fieldset>
      <div className="flex flex-col gap-2">
        <Label htmlFor="key-ips">IPهای مجاز</Label>
        <IpChips id="key-ips" value={ips} onChange={setIps} />
      </div>
      <FormError>{error ? errorMessage(error) : null}</FormError>
      <DialogFooter>
        <Button type="button" variant="secondary" onClick={onClose}>
          انصراف
        </Button>
        <Button type="submit" loading={create.isPending || update.isPending}>
          {isNew ? 'ساخت کلید' : 'ذخیره'}
        </Button>
      </DialogFooter>
    </form>
  );
}
