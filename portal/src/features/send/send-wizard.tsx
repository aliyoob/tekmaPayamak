'use client';

import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Badge,
  Button,
  Card,
  CardContent,
  formatNumber,
  Money,
  PageHeader,
  Stepper,
  toPersianDigits,
  useDebouncedValue,
  useWizard,
  WizardFooter,
} from '@tekma/ui';
import { ChevronLeft, ChevronRight, Send } from 'lucide-react';
import { useMemo, useRef, useState } from 'react';
import { useListContactFields, useListContactGroups, useListContacts } from '@/api/generated/contacts/contacts';
import { useListLines } from '@/api/generated/lines/lines';
import { quoteSms, useSendSms } from '@/api/generated/messaging/messaging';
import type { SmsSendResult } from '@/api/generated/model';
import { useCan } from '@/features/auth/session';
import { NoAccess } from '@/features/messages/no-access';
import { errorMessage } from '@/lib/errors';
import { AudienceStep } from './audience-step';
import { audienceSummary, buildRequest, emptyDraft, filledRows, messageReady, timingReady, type SendDraft } from './draft';
import { MessageStep } from './message-step';
import { PhonePreview } from './phone-preview';
import { ReviewStep } from './review-step';
import { SendSuccess } from './send-success';
import { fillPlaceholders, smsInfo } from './sms';
import { TimingStep } from './timing-step';

const STEPS = [
  { key: 'audience', label: 'گیرندگان' },
  { key: 'message', label: 'متن پیام' },
  { key: 'timing', label: 'زمان ارسال' },
  { key: 'review', label: 'بازبینی و ارسال' },
] as const;

/** Invalidates what a send changes: requests, messages, dashboard, wallet. */
const AFFECTED = ['/portal/v1/message', '/portal/v1/dashboard', '/portal/v1/wallet'];

/**
 * «ارسال پیامک»: audience → message → timing → review, with a sticky phone
 * preview. The draft survives every step and error; the quote is debounced
 * and the send carries an Idempotency-Key tied to the exact request, so a
 * retry or double click never sends twice.
 */
export function SendWizard() {
  const { me, can } = useCan();
  const account = me?.account;
  const canSendLive = !!account && account.canSend && account.kycLevel >= 1 && account.status === 'active';
  const queryClient = useQueryClient();
  const wizard = useWizard(STEPS.length);
  const [draft, setDraft] = useState<SendDraft>(emptyDraft);
  const [result, setResult] = useState<SmsSendResult | null>(null);
  const attempt = useRef<{ request: string; key: string } | null>(null);
  const update = (patch: Partial<SendDraft>) => setDraft((d) => ({ ...d, ...patch }));

  const canContacts = can('contacts.read');
  const lines = useListLines({ query: { staleTime: 60_000 } });
  const groups = useListContactGroups({ query: { enabled: canContacts, staleTime: 30_000 } });
  const fields = useListContactFields({ query: { enabled: canContacts, staleTime: 60_000 } });

  const smsLines = useMemo(() => lines.data?.items.filter((l) => l.status === 'active' && l.type === 'sms'), [lines.data]);
  const defaultLine = smsLines?.find((l) => l.isDefault) ?? smsLines?.[0];
  // Derived, not stored: the default line until the user picks one; sandbox forced without live sending.
  const effective: SendDraft = { ...draft, sender: draft.sender ?? defaultLine?.number ?? null, sandbox: !canSendLive || draft.sandbox };
  const line = smsLines?.find((l) => l.number === effective.sender);

  const groupSizes = useMemo(() => new Map((groups.data?.items ?? []).map((g) => [g.id, g.size])), [groups.data]);
  const summary = audienceSummary(effective, groupSizes);
  const request = buildRequest(effective, summary.parsed);
  const requestKey = request ? JSON.stringify(request) : null;
  const debouncedKey = useDebouncedValue(requestKey, 450);

  const quoteEnabled = !!debouncedKey && wizard.step >= 1 && summary.ready && messageReady(effective) && timingReady(effective) && can('messages.send');
  const quote = useQuery({
    queryKey: ['sms-quote', debouncedKey],
    queryFn: ({ signal }) => quoteSms(JSON.parse(debouncedKey!), { signal }),
    enabled: quoteEnabled,
    placeholderData: keepPreviousData,
    staleTime: 20_000,
    retry: false,
  });
  const quoteFresh = quoteEnabled && debouncedKey === requestKey && !quote.isFetching && !quote.isPlaceholderData;

  // A personal preview for groups: the first contact of the first group.
  const sampleGroup = effective.mode === 'file' ? effective.fileGroup?.id : effective.mode === 'groups' ? effective.groupIds[0] : undefined;
  const sample = useListContacts({ groupId: sampleGroup, limit: 1 }, { query: { enabled: !!sampleGroup && canContacts, staleTime: 60_000 } });
  const sampleContact = sampleGroup ? sample.data?.items[0] : undefined;
  const previewBody =
    effective.mode === 'p2p'
      ? (filledRows(effective.p2p)[0]?.body ?? '')
      : sampleContact
        ? fillPlaceholders(effective.body, { name: sampleContact.name ?? '', ...sampleContact.fields })
        : effective.body;

  const send = useSendSms({
    mutation: {
      meta: { inlineErrors: true },
      onSuccess: (r) => {
        setResult(r);
        void queryClient.invalidateQueries({
          predicate: (q) => typeof q.queryKey[0] === 'string' && AFFECTED.some((p) => (q.queryKey[0] as string).startsWith(p)),
        });
      },
    },
  });

  const submit = () => {
    if (!request || !requestKey) return;
    // One key per exact request: a retry of the same request replays, an edited one is a new send.
    if (attempt.current?.request !== requestKey) attempt.current = { request: requestKey, key: crypto.randomUUID() };
    send.mutate({ data: request, headers: { 'Idempotency-Key': attempt.current.key } });
  };

  const reset = () => {
    setDraft(emptyDraft());
    setResult(null);
    attempt.current = null;
    send.reset();
    wizard.reset();
  };

  if (me && !can('messages.send')) return <NoAccess />;

  const ready = [summary.ready, messageReady(effective), timingReady(effective), quoteFresh && !!quote.data && (effective.sandbox || quote.data.sufficient)][
    wizard.step
  ];
  const recipients = quote.data && quoteFresh ? quote.data.recipients : summary.count;
  const submitLabel = effective.sandbox ? 'ارسال آزمایشی' : effective.when === 'later' ? 'زمان‌بندی ارسال' : `ارسال به ${formatNumber(recipients)} گیرنده`;

  return (
    <>
      <PageHeader title="ارسال پیامک" subtitle="تکی، گروهی، از فایل یا نظیربه‌نظیر">
        {!result && <Stepper steps={STEPS} current={wizard.step} variant="compact" />}
      </PageHeader>

      {result ? (
        <SendSuccess result={result} onNew={reset} />
      ) : (
        <div className="grid items-start gap-4 sm:gap-6 lg:grid-cols-[minmax(0,1fr)_19rem] xl:grid-cols-[minmax(0,1fr)_21rem]">
          <Card className="min-w-0">
            <CardContent className="flex flex-col gap-6">
              <div key={wizard.step} className="animate-fade-up">
                {wizard.step === 0 && (
                  <AudienceStep
                    draft={effective}
                    update={update}
                    parsed={summary.parsed}
                    groups={groups.data?.items}
                    groupsLoading={canContacts && groups.isPending}
                    canImport={can('contacts.manage')}
                  />
                )}
                {wizard.step === 1 && (
                  <MessageStep
                    draft={effective}
                    update={update}
                    lines={smsLines}
                    linesLoading={lines.isPending}
                    fields={fields.data?.items}
                    previewBody={previewBody}
                  />
                )}
                {wizard.step === 2 && <TimingStep draft={effective} update={update} />}
                {wizard.step === 3 && (
                  <ReviewStep
                    draft={effective}
                    update={update}
                    quote={quote.data}
                    quoteLoading={!quoteFresh}
                    quoteError={quote.error ? errorMessage(quote.error) : null}
                    line={line}
                    canSendLive={canSendLive}
                    canPay={can('wallet.pay')}
                    sendError={send.error ? errorMessage(send.error) : null}
                  />
                )}
              </div>
              <WizardFooter>
                {wizard.isFirst ? (
                  <span />
                ) : (
                  <Button variant="secondary" onClick={wizard.back} disabled={send.isPending}>
                    <ChevronRight className="ltr:rotate-180" />
                    قبلی
                  </Button>
                )}
                {wizard.isLast ? (
                  <Button onClick={submit} disabled={!ready} loading={send.isPending} className="max-sm:flex-1">
                    <Send className="rtl:-scale-x-100" />
                    {submitLabel}
                  </Button>
                ) : (
                  <Button onClick={wizard.next} disabled={!ready} className="max-sm:flex-1">
                    ادامه
                    <ChevronLeft className="ltr:rotate-180" />
                  </Button>
                )}
              </WizardFooter>
            </CardContent>
          </Card>

          <aside aria-label="پیش‌نمایش زنده" className="sticky top-20 hidden lg:block">
            <Card className="p-5">
              <PhonePreview
                sender={effective.sender}
                body={previewBody}
                time={effective.when === 'later' ? effective.sendAt : null}
                footer={
                  <dl className="grid grid-cols-3 gap-2 text-center">
                    <PreviewStat label="گیرنده">
                      {summary.approximate && !(quote.data && quoteFresh) ? '≈' : ''}
                      {formatNumber(recipients)}
                    </PreviewStat>
                    <PreviewStat label="بخش">
                      {toPersianDigits(effective.mode === 'p2p' ? (quote.data?.partsPerMessage ?? 0) : smsInfo(effective.body).parts)}
                    </PreviewStat>
                    <PreviewStat label="هزینه">
                      {effective.sandbox ? (
                        <Badge tone="violet">آزمایشی</Badge>
                      ) : quote.data && quoteEnabled ? (
                        <Money rial={quote.data.total} compact className="text-[0.8125rem]" />
                      ) : (
                        '—'
                      )}
                    </PreviewStat>
                  </dl>
                }
              />
            </Card>
          </aside>
        </div>
      )}
    </>
  );
}

function PreviewStat({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="flex flex-col items-center gap-1 rounded-xl bg-muted/50 px-2 py-2.5">
      <dd className="text-sm font-black tabular-nums-fa">{children}</dd>
      <dt className="text-[0.6875rem] text-muted-foreground">{label}</dt>
    </div>
  );
}
