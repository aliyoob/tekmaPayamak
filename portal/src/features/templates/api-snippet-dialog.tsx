'use client';

import { Button, CopyField, Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, Label } from '@tekma/ui';
import { BookOpen } from 'lucide-react';
import Link from 'next/link';
import type { Template } from '@/api/generated/model';
import { CodeBlock, PUBLIC_API_URL } from '@/features/developers/code-block';

const SAMPLE_PARAMS = ['12345', 'Sara', '1405/09/12', 'A-1024', 'ok', 'x', 'y', 'z', 'w', 'v'];

export function otpCurl(t: Pick<Template, 'id' | 'paramCount'>) {
  const params = JSON.stringify(SAMPLE_PARAMS.slice(0, t.paramCount));
  return [
    `curl -X POST ${PUBLIC_API_URL}/otp \\`,
    `  -H "Authorization: Bearer $TEKMA_API_KEY" \\`,
    `  -H "Content-Type: application/json" \\`,
    `  -H "Idempotency-Key: $(uuidgen)" \\`,
    `  -d '{"templateId":"${t.id}","recipient":"09121234567","params":${params}}'`,
  ].join('\n');
}

/** How to send this template with the Public API (POST /v1/otp). */
export function ApiSnippetDialog({ template, onOpenChange }: { template: Template | null; onOpenChange: (o: boolean) => void }) {
  return (
    <Dialog open={!!template} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>ارسال با API</DialogTitle>
          <DialogDescription>با یک کلید دارای دسترسی «ارسال کد تأیید».</DialogDescription>
        </DialogHeader>
        {template && (
          <div className="flex min-w-0 flex-col gap-4">
            <div className="flex flex-col gap-2">
              <Label>شناسه الگو</Label>
              <CopyField value={template.id} label="شناسه الگو" />
            </div>
            <CodeBlock code={otpCurl(template)} label="نمونه curl" />
            <Button asChild variant="link" className="self-start">
              <Link href="/developers?tab=docs">
                <BookOpen />
                مستندات و کلیدهای API
              </Link>
            </Button>
          </div>
        )}
      </DialogContent>
    </Dialog>
  );
}
