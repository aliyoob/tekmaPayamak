'use client';

import { ShieldAlertIcon } from 'lucide-react';
import type { KycReasonCode, KycRiskFlag } from '@/api/kyc/model';
import { Badge } from '@/components/ui/badge';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { kycReasonCustomerText, kycReasonLabel, kycRiskFlagHint, kycRiskFlagLabel } from '@/lib/labels-kyc';
import { cn } from '@/lib/utils';

export function RiskFlagChips({ flags, className }: { flags: KycRiskFlag[]; className?: string }) {
  if (flags.length === 0) return null;
  return (
    <ul className={cn('flex flex-wrap gap-1', className)} aria-label="پرچم‌های ریسک">
      {flags.map((f) => (
        <li key={f}>
          <Tooltip>
            <TooltipTrigger asChild>
              <Badge variant="outline" tabIndex={0} className="gap-1 border-destructive/40 bg-destructive/5 font-normal text-destructive">
                <ShieldAlertIcon className="size-3" aria-hidden />
                {kycRiskFlagLabel[f]}
              </Badge>
            </TooltipTrigger>
            <TooltipContent className="max-w-64">{kycRiskFlagHint[f]}</TooltipContent>
          </Tooltip>
        </li>
      ))}
    </ul>
  );
}

/** A reason code as the reviewer reads it, with the customer's wording in the tooltip. */
export function ReasonText({ reason, className }: { reason: KycReasonCode | null | undefined; className?: string }) {
  if (!reason) return <span className="text-muted-foreground">—</span>;
  return (
    <span className={cn('text-sm', className)} title={`متن مشتری: ${kycReasonCustomerText[reason]}`}>
      {kycReasonLabel[reason]}
    </span>
  );
}
