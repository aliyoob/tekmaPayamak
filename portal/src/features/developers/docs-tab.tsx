'use client';

import { Button, Card, CopyField, IconTile, Label, SegmentedControl } from '@tekma/ui';
import { BookOpen, ExternalLink, FlaskConical, Globe, KeyRound } from 'lucide-react';
import { useState } from 'react';
import { CodeBlock, PUBLIC_API_URL } from './code-block';

type Lang = 'curl' | 'js' | 'python';

export function codeSamples(base: string): Record<Lang, string> {
  return {
    curl: [
      '# ارسال پیامک',
      `curl -X POST ${base}/sms \\`,
      '  -H "Authorization: Bearer $TEKMA_API_KEY" \\',
      '  -H "Content-Type: application/json" \\',
      '  -H "Idempotency-Key: $(uuidgen)" \\',
      `  -d '{"recipients":["09121234567"],"body":"سلام از تکما"}'`,
      '',
      '# وضعیت درخواست',
      `curl ${base}/message-requests/REQUEST_ID \\`,
      '  -H "Authorization: Bearer $TEKMA_API_KEY"',
    ].join('\n'),
    js: [
      `const base = '${base}';`,
      "const headers = { Authorization: `Bearer ${process.env.TEKMA_API_KEY}`, 'Content-Type': 'application/json' };",
      '',
      '// ارسال پیامک',
      'const res = await fetch(`${base}/sms`, {',
      "  method: 'POST',",
      "  headers: { ...headers, 'Idempotency-Key': crypto.randomUUID() },",
      "  body: JSON.stringify({ recipients: ['09121234567'], body: 'سلام از تکما' }),",
      '});',
      'const { requestId } = await res.json();',
      '',
      '// وضعیت درخواست',
      'const status = await fetch(`${base}/message-requests/${requestId}`, { headers }).then((r) => r.json());',
    ].join('\n'),
    python: [
      'import os, uuid, requests',
      '',
      `BASE = "${base}"`,
      'HEADERS = {"Authorization": f"Bearer {os.environ[\'TEKMA_API_KEY\']}"}',
      '',
      '# ارسال پیامک',
      'r = requests.post(f"{BASE}/sms",',
      '    headers={**HEADERS, "Idempotency-Key": str(uuid.uuid4())},',
      '    json={"recipients": ["09121234567"], "body": "سلام از تکما"})',
      'request_id = r.json()["requestId"]',
      '',
      '# وضعیت درخواست',
      'status = requests.get(f"{BASE}/message-requests/{request_id}", headers=HEADERS).json()',
    ].join('\n'),
  };
}

export function DocsTab() {
  const [lang, setLang] = useState<Lang>('curl');
  const samples = codeSamples(PUBLIC_API_URL);
  return (
    <div className="grid items-start gap-4 sm:gap-6 xl:grid-cols-[minmax(0,1fr)_20rem]">
      <Card className="flex min-w-0 flex-col gap-4 p-4 sm:p-6">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <h2 className="text-[0.9375rem] font-bold">شروع سریع</h2>
          <SegmentedControl
            aria-label="زبان نمونه کد"
            size="sm"
            value={lang}
            onValueChange={setLang}
            options={[
              { value: 'curl', label: 'cURL' },
              { value: 'js', label: 'JavaScript' },
              { value: 'python', label: 'Python' },
            ]}
          />
        </div>
        <CodeBlock code={samples[lang]} label={`نمونه ${lang}`} />
      </Card>
      <div className="flex flex-col gap-4">
        <Card className="flex flex-col gap-4 p-4 sm:p-5">
          <div className="flex flex-col gap-2">
            <Label className="gap-2">
              <Globe className="size-4 text-muted-foreground" />
              نشانی پایه
            </Label>
            <CopyField value={PUBLIC_API_URL} label="نشانی پایه API" />
          </div>
          <div className="flex flex-col gap-2">
            <Label className="gap-2">
              <KeyRound className="size-4 text-muted-foreground" />
              احراز
            </Label>
            <CopyField value="Authorization: Bearer sk_live_…" label="هدر احراز" />
          </div>
        </Card>
        <Card className="flex items-start gap-3 p-4 sm:p-5">
          <IconTile tone="violet" size="sm">
            <FlaskConical />
          </IconTile>
          <p className="text-[0.8125rem] leading-6 text-muted-foreground">
            با کلید{' '}
            <code dir="ltr" className="font-mono text-foreground">
              sk_test_
            </code>{' '}
            همه‌چیز مثل واقعی پاسخ می‌دهد، بی‌هزینه و بدون ارسال.
          </p>
        </Card>
        <Button asChild variant="secondary" className="justify-between">
          <a href="https://docs.tekmapayamak.ir" target="_blank" rel="noreferrer">
            <span className="flex items-center gap-2">
              <BookOpen />
              مستندات کامل API
            </span>
            <ExternalLink className="rtl:-scale-x-100" />
          </a>
        </Button>
      </div>
    </div>
  );
}
