import type { Metadata } from 'next';
import { Suspense } from 'react';
import { TemplateDetail } from '@/features/templates/template-detail';

export const metadata: Metadata = { title: 'الگو' };

export default async function Page({ params }: { params: Promise<{ templateId: string }> }) {
  const { templateId } = await params;
  return (
    <Suspense>
      <TemplateDetail templateId={templateId} />
    </Suspense>
  );
}
