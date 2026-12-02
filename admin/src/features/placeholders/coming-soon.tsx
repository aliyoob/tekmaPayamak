'use client';

import { ConstructionIcon } from 'lucide-react';
import type { Permission } from '@/api/core/model';
import { EmptyState, RequirePermission } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';

/** Clearly marked placeholder for a section planned for a later sprint. */
export function ComingSoon({
  title,
  permission,
  sprint,
  features,
  dependsOn,
}: {
  title: string;
  permission: Permission;
  sprint: string;
  features: string[];
  dependsOn: string;
}) {
  return (
    <RequirePermission permission={permission}>
      <PageHeader title={title} description={`این بخش در ${sprint} ساخته می‌شود.`} />
      <EmptyState icon={ConstructionIcon} title="در دست ساخت" description={`وابسته به: ${dependsOn}`}>
        <ul className="list-disc ps-5 text-start text-sm text-muted-foreground">
          {features.map((f) => (
            <li key={f}>{f}</li>
          ))}
        </ul>
      </EmptyState>
    </RequirePermission>
  );
}
