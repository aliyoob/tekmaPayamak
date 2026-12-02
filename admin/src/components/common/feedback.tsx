'use client';

import { AlertCircleIcon, InboxIcon, LockIcon, RefreshCwIcon, type LucideIcon } from 'lucide-react';
import type { ReactNode } from 'react';
import type { Permission, ProblemFieldError } from '@/api/core/model';
import { isApiError } from '@/api/fetcher';
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty';
import { useCan } from '@/features/auth/session';
import { errorMessage, fieldErrorMessage } from '@/lib/errors';
import { permissionLabel } from '@/lib/labels';
import { Mono } from './values';

/** Persian message for an API error, with the request id for support. */
export function ErrorAlert({
  error,
  title = 'انجام نشد',
  onRetry,
  extraErrors,
  className,
}: {
  error: unknown;
  title?: string;
  onRetry?: () => void;
  /** Field errors that matched no form field. */
  extraErrors?: ProblemFieldError[];
  className?: string;
}) {
  if (!error) return null;
  const requestId = isApiError(error) ? error.problem?.requestId : undefined;
  return (
    <Alert variant="destructive" className={className}>
      <AlertCircleIcon />
      <AlertTitle>{title}</AlertTitle>
      <AlertDescription>
        <p>{errorMessage(error)}</p>
        {extraErrors && extraErrors.length > 0 && (
          <ul className="ms-4 list-disc">
            {extraErrors.map((fe) => (
              <li key={`${fe.field}-${fe.code}`}>
                <Mono>{fe.field}</Mono>: {fieldErrorMessage(fe)}
              </li>
            ))}
          </ul>
        )}
        {requestId && (
          <p className="text-xs opacity-80">
            شناسه درخواست: <Mono>{requestId}</Mono>
          </p>
        )}
        {onRetry && (
          <Button type="button" size="sm" variant="outline" className="mt-2" onClick={onRetry}>
            <RefreshCwIcon />
            تلاش دوباره
          </Button>
        )}
      </AlertDescription>
    </Alert>
  );
}

export function EmptyState({
  title,
  description,
  icon: Icon = InboxIcon,
  children,
}: {
  title: string;
  description?: ReactNode;
  icon?: LucideIcon;
  children?: ReactNode;
}) {
  return (
    <Empty className="border border-dashed">
      <EmptyHeader>
        <EmptyMedia variant="icon">
          <Icon />
        </EmptyMedia>
        <EmptyTitle>{title}</EmptyTitle>
        {description && <EmptyDescription>{description}</EmptyDescription>}
      </EmptyHeader>
      {children && <EmptyContent>{children}</EmptyContent>}
    </Empty>
  );
}

export function NoAccess({ permission }: { permission?: Permission }) {
  return (
    <EmptyState
      icon={LockIcon}
      title="دسترسی ندارید"
      description={
        permission
          ? `برای دیدن این بخش مجوز «${permissionLabel[permission]}» لازم است. از مدیر سامانه بخواهید نقش مناسب را به شما بدهد.`
          : 'نقش‌های شما اجازه دیدن این بخش را نمی‌دهد.'
      }
    />
  );
}

/** Renders children only when the admin holds the permission (UI hint; the server decides). */
export function Can({ permission, children, fallback = null }: { permission: Permission; children: ReactNode; fallback?: ReactNode }) {
  const { can } = useCan();
  return <>{can(permission) ? children : fallback}</>;
}

/** Page-level guard: shows NoAccess instead of a page the admin cannot load. */
export function RequirePermission({ permission, children }: { permission: Permission; children: ReactNode }) {
  const { can, me } = useCan();
  if (!me) return null;
  return can(permission) ? <>{children}</> : <NoAccess permission={permission} />;
}

export function QueryError({ error, onRetry }: { error: unknown; onRetry?: () => void }) {
  return <ErrorAlert error={error} title="بارگذاری ممکن نشد" onRetry={onRetry} />;
}
