'use client';

import { useQueryClient } from '@tanstack/react-query';
import { CheckIcon, GavelIcon, LockIcon, UsersIcon, XIcon } from 'lucide-react';
import { useId, useState } from 'react';
import { toast } from 'sonner';
import { getGetTenantQueryKey, getListTenantsQueryKey } from '@/api/core/tenants/tenants';
import { isApiError } from '@/api/fetcher';
import { getGetKycCaseQueryKey, getListKycCasesQueryKey, useDecideKycCase } from '@/api/kyc/kyc/kyc';
import type { KycCase, KycDecision, KycReasonCode } from '@/api/kyc/model';
import { ConfirmDialog } from '@/components/common/dialogs';
import { ErrorAlert } from '@/components/common/feedback';
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Field, FieldDescription, FieldError, FieldLabel } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Spinner } from '@/components/ui/spinner';
import { Textarea } from '@/components/ui/textarea';
import { useCan } from '@/features/auth/session';
import { kycLevelHint, kycLevelLabel, permissionLabel } from '@/lib/labels';
import { CASE_REJECT_REASONS, fourEyesText, kycReasonCustomerText, kycReasonLabel, missingStepsText } from '@/lib/labels-kyc';
import { requestedLevel } from './kyc-queue';

/** Name of the admin who gave the first company level-2 approval (from the case's reviews). */
export function firstApproverName(c: KycCase): string | null {
  const id = c.summary.firstApprovalBy;
  if (!id) return null;
  return c.reviews.find((r) => r.decision === 'first_approval' && r.adminId === id)?.adminName ?? null;
}

/** Extra Persian line for decision errors whose detail matters (missing steps, four-eyes link). */
function decisionErrorDetail(error: unknown): string | null {
  if (!isApiError(error)) return null;
  if (error.code === 'kyc_incomplete') {
    const steps = missingStepsText(error.problem?.detail);
    return steps ? `هنوز لازم است: ${steps}.` : null;
  }
  if (error.code === 'four_eyes_violation') return fourEyesText(error.problem?.detail);
  return null;
}

export function DecisionPanel({ kycCase: c }: { kycCase: KycCase }) {
  const { can, me } = useCan();
  const queryClient = useQueryClient();
  const ids = { level: useId(), reason: useId(), note: useId(), legal: useId() };
  const s = c.summary;
  const verified = s.kycStatus === 'verified';
  const company = s.accountType === 'company';
  const defaultLevel = requestedLevel(s) ?? Math.min(s.kycLevel + 1, 2);
  const [decision, setDecision] = useState<'approve' | 'reject'>('approve');
  const [level, setLevel] = useState<1 | 2>(defaultLevel === 2 ? 2 : 1);
  const [reason, setReason] = useState<KycReasonCode | ''>('');
  const [note, setNote] = useState('');
  const [legalName, setLegalName] = useState('');
  const [touched, setTouched] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const decide = useDecideKycCase({ mutation: { meta: { inlineErrors: true } } });

  if (!can('kyc.review')) {
    return (
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <LockIcon className="size-4" /> تصمیم
          </CardTitle>
          <CardDescription>برای تأیید یا رد پرونده مجوز «{permissionLabel['kyc.review']}» لازم است.</CardDescription>
        </CardHeader>
      </Card>
    );
  }

  const levelDisabled = (l: number) => verified && s.kycLevel >= l;
  const needsLegalName = decision === 'approve' && !company && (!verified || s.kycLevel < 1) && !c.legalName && !c.person?.fullName;
  const legalNameError = needsLegalName && legalName.trim().length < 2 ? 'نام رسمی را (دست‌کم ۲ نویسه) وارد کنید.' : null;
  const reasonError = decision === 'reject' && !reason ? 'دلیل رد را انتخاب کنید.' : null;
  const fourEyes = company && decision === 'approve' && level === 2;
  const firstByMe = !!s.firstApprovalBy && s.firstApprovalBy === me?.admin.id;
  const firstName = firstApproverName(c);
  const checking = s.kycStatus === 'checking';
  const nothingToDecide = verified && s.kycLevel >= 2 && !s.reviewRequested;

  const body = (): KycDecision =>
    decision === 'approve'
      ? { decision, level, ...(note.trim() ? { note: note.trim() } : {}), ...(needsLegalName ? { legalName: legalName.trim() } : {}) }
      : { decision, reason: reason as KycReasonCode, ...(note.trim() ? { note: note.trim() } : {}) };

  const submit = () =>
    decide.mutate(
      { tenantId: s.tenantId, data: body() },
      {
        onSuccess: (r) => {
          setConfirming(false);
          if (r.awaitingSecondApproval) toast.success('تأیید اول ثبت شد؛ تأیید دوم باید با ادمین مستقل دیگری باشد.');
          else toast.success(decision === 'approve' ? `احراز هویت ${kycLevelLabel(r.kycLevel)} تأیید شد.` : 'پرونده رد شد و به مشتری اطلاع داده شد.');
          setNote('');
          setTouched(false);
          void queryClient.invalidateQueries({ queryKey: getGetKycCaseQueryKey(s.tenantId) });
          void queryClient.invalidateQueries({ queryKey: getListKycCasesQueryKey() });
          void queryClient.invalidateQueries({ queryKey: getGetTenantQueryKey(s.tenantId) });
          void queryClient.invalidateQueries({ queryKey: getListTenantsQueryKey() });
        },
        onError: () => setConfirming(false),
      },
    );

  const summary =
    decision === 'approve'
      ? fourEyes && !s.firstApprovalBy
        ? `تأیید اول ${kycLevelLabel(2)} برای «${s.tenantName}» ثبت می‌شود و پرونده منتظر تأیید ادمین دیگری می‌ماند.`
        : `«${s.tenantName}» به ${kycLevelLabel(level)} می‌رسد${s.tenantStatus === 'pending_kyc' ? ' و حساب فعال می‌شود' : ''}. به مشتری اطلاع داده می‌شود.`
      : `پرونده «${s.tenantName}» با دلیل «${reason ? kycReasonLabel[reason] : ''}» رد می‌شود${verified ? ' (فقط درخواست سطح ۲؛ سطح ۱ می‌ماند)' : ''}. مشتری متن دلیل را می‌بیند.`;

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2 text-base">
          <GavelIcon className="size-4" /> تصمیم
        </CardTitle>
        <CardDescription>تصمیم با کد دلیل ثبت می‌شود؛ مشتری متن فارسی دلیل را می‌بیند و یادداشت فقط برای ادمین‌هاست.</CardDescription>
      </CardHeader>
      <CardContent>
        {checking ? (
          <Alert>
            <AlertTitle>استعلام در جریان است</AlertTitle>
            <AlertDescription>تا پایان استعلام‌های خودکار تصمیم ممکن نیست.</AlertDescription>
          </Alert>
        ) : (
          <form
            noValidate
            className="flex flex-col gap-4"
            onSubmit={(e) => {
              e.preventDefault();
              setTouched(true);
              if (reasonError || legalNameError) return;
              setConfirming(true);
            }}
          >
            {nothingToDecide && (
              <Alert>
                <AlertDescription>
                  این حساب در {kycLevelLabel(2)} است و درخواستی ندارد. لغو تأیید یک حساب از زبانه «احراز هویت» صفحه مشتری انجام می‌شود.
                </AlertDescription>
              </Alert>
            )}
            <div role="radiogroup" aria-label="تصمیم" className="grid grid-cols-2 gap-2">
              {(['approve', 'reject'] as const).map((d) => (
                <Label
                  key={d}
                  className="flex cursor-pointer items-center gap-2 rounded-lg border p-3 has-[:checked]:border-primary has-[:checked]:bg-primary/5"
                >
                  <input
                    type="radio"
                    name="kyc-decision"
                    value={d}
                    checked={decision === d}
                    onChange={() => setDecision(d)}
                    className="accent-[var(--primary)]"
                  />
                  {d === 'approve' ? <CheckIcon className="size-4 text-success" /> : <XIcon className="size-4 text-destructive" />}
                  {d === 'approve' ? 'تأیید' : 'رد'}
                </Label>
              ))}
            </div>

            {decision === 'approve' ? (
              <>
                <Field>
                  <FieldLabel htmlFor={ids.level}>سطح</FieldLabel>
                  <Select value={String(level)} onValueChange={(v) => setLevel(v === '2' ? 2 : 1)}>
                    <SelectTrigger id={ids.level} className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {[1, 2].map((l) => (
                        <SelectItem key={l} value={String(l)} disabled={levelDisabled(l)}>
                          {kycLevelLabel(l)}
                          {levelDisabled(l) ? ' (فعلی)' : ''}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  <FieldDescription>{kycLevelHint[level]}</FieldDescription>
                </Field>
                {needsLegalName && (
                  <Field data-invalid={touched && !!legalNameError}>
                    <FieldLabel htmlFor={ids.legal}>نام رسمی صاحب حساب</FieldLabel>
                    <Input
                      id={ids.legal}
                      value={legalName}
                      maxLength={200}
                      aria-invalid={touched && !!legalNameError}
                      onChange={(e) => setLegalName(e.target.value)}
                    />
                    {touched && legalNameError ? (
                      <FieldError>{legalNameError}</FieldError>
                    ) : (
                      <FieldDescription>ثبت احوال نامی برنگردانده است؛ از روی مدارک وارد کنید.</FieldDescription>
                    )}
                  </Field>
                )}
                {fourEyes && (
                  <Alert className={firstByMe ? 'border-warning/50' : undefined}>
                    <UsersIcon />
                    <AlertTitle>تأیید دومرحله‌ای (چهارچشم)</AlertTitle>
                    <AlertDescription>
                      {!s.firstApprovalBy
                        ? 'سطح ۲ حساب حقوقی دو تأیید مستقل می‌خواهد: تأیید شما «تأیید اول» ثبت می‌شود و ادمین دیگری باید تأیید دوم را بدهد.'
                        : firstByMe
                          ? 'تأیید اول را خودتان ثبت کرده‌اید؛ تأیید دوم باید با ادمین مستقل دیگری باشد.'
                          : `تأیید اول توسط ${firstName ?? 'ادمین دیگری'} ثبت شده است؛ تأیید شما سطح ۲ را می‌دهد. ادمینی که حساب تأییدکننده اول را ساخته یا با او مرتبط است نمی‌تواند تأیید دوم بدهد.`}
                    </AlertDescription>
                  </Alert>
                )}
              </>
            ) : (
              <Field data-invalid={touched && !!reasonError}>
                <FieldLabel htmlFor={ids.reason}>دلیل رد</FieldLabel>
                <Select value={reason} onValueChange={(v) => setReason(v as KycReasonCode)}>
                  <SelectTrigger id={ids.reason} className="w-full" aria-invalid={touched && !!reasonError}>
                    <SelectValue placeholder="انتخاب کنید" />
                  </SelectTrigger>
                  <SelectContent>
                    {CASE_REJECT_REASONS.map((r) => (
                      <SelectItem key={r} value={r}>
                        {kycReasonLabel[r]}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                {touched && reasonError ? (
                  <FieldError>{reasonError}</FieldError>
                ) : (
                  <FieldDescription>
                    {reason
                      ? `مشتری می‌بیند: «${kycReasonCustomerText[reason]}»`
                      : verified
                        ? 'رد، فقط درخواست سطح ۲ را رد می‌کند؛ سطح ۱ حساب می‌ماند.'
                        : 'مشتری می‌تواند اصلاح و دوباره ارسال کند.'}
                  </FieldDescription>
                )}
              </Field>
            )}

            <Field>
              <FieldLabel htmlFor={ids.note}>یادداشت داخلی (اختیاری)</FieldLabel>
              <Textarea id={ids.note} rows={3} maxLength={1000} value={note} onChange={(e) => setNote(e.target.value)} />
              <FieldDescription>فقط ادمین‌ها می‌بینند؛ در لاگ ممیزی ثبت می‌شود.</FieldDescription>
            </Field>

            {decide.error && !confirming ? (
              <div className="flex flex-col gap-1">
                <ErrorAlert error={decide.error} />
                {decisionErrorDetail(decide.error) && <p className="text-sm text-destructive">{decisionErrorDetail(decide.error)}</p>}
              </div>
            ) : null}

            <Button type="submit" variant={decision === 'reject' ? 'destructive' : 'default'} disabled={decide.isPending || (fourEyes && firstByMe)}>
              {decide.isPending && <Spinner />}
              {decision === 'reject'
                ? 'رد پرونده'
                : fourEyes && !s.firstApprovalBy
                  ? 'ثبت تأیید اول'
                  : fourEyes
                    ? 'ثبت تأیید دوم'
                    : `تأیید ${kycLevelLabel(level)}`}
            </Button>
          </form>
        )}
      </CardContent>
      <ConfirmDialog
        open={confirming}
        onOpenChange={(o) => !o && setConfirming(false)}
        title={decision === 'approve' ? 'ثبت تأیید' : 'رد پرونده'}
        description={summary}
        confirmLabel={decision === 'approve' ? 'تأیید' : 'رد پرونده'}
        destructive={decision === 'reject'}
        pending={decide.isPending}
        onConfirm={submit}
      />
    </Card>
  );
}
