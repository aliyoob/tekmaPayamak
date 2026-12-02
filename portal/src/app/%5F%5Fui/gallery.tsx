'use client';

import {
  AreaChart,
  Avatar,
  Badge,
  Banner,
  BarList,
  Button,
  Card,
  CardAction,
  CardContent,
  CardHeader,
  CardTitle,
  Checkbox,
  ConfirmDialog,
  CopyField,
  createColumnHelper,
  DataTable,
  EmptyState,
  Field,
  FileDrop,
  Input,
  JalaliDate,
  JalaliDatePicker,
  JalaliDateTimePicker,
  JalaliRangePicker,
  KpiCard,
  Label,
  Logo,
  MobileText,
  Money,
  Num,
  OtpInput,
  PageHeader,
  PasswordField,
  RadioCard,
  RadioGroup,
  SegmentedControl,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  SkeletonCard,
  SkeletonText,
  StatusBadge,
  Stepper,
  Switch,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
  Textarea,
  ThemeToggle,
  toast,
  useCursorPagination,
  type JalaliDay,
  type JalaliRange,
} from '@tekma/ui';
import { Building2, Coins, Inbox, Plus, Send, Trash2, UserRound, Wallet } from 'lucide-react';
import { useMemo, useState, type ReactNode } from 'react';

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Card>
      <CardHeader>
        <CardTitle>{title}</CardTitle>
      </CardHeader>
      <CardContent className="flex flex-col gap-5">{children}</CardContent>
    </Card>
  );
}

type Row = { id: string; name: string; mobile: string; status: 'DELIVERED' | 'UNDELIVERED' | 'QUEUED'; price: number; at: string };
const ROWS: Row[] = Array.from({ length: 23 }, (_, i) => ({
  id: String(i),
  name: ['سارا محمدی', 'علی رضایی', 'نگار حسینی', 'امید کریمی'][i % 4]!,
  mobile: `9891${String(20000000 + i * 7919).slice(0, 8)}`,
  status: (['DELIVERED', 'UNDELIVERED', 'QUEUED'] as const)[i % 3]!,
  price: 1180 * ((i % 2) + 1),
  at: new Date(Date.now() - i * 3_600_000).toISOString(),
}));
const col = createColumnHelper<Row>();
const SERIES = Array.from({ length: 30 }, (_, i) => {
  const d = new Date(Date.now() - (29 - i) * 86_400_000);
  const v = Math.round(900 + 400 * Math.sin(i / 3) + (i % 7 === 5 ? -500 : 0) + i * 12);
  return { key: d.toISOString().slice(0, 10), value: v, secondary: Math.round(v * 0.95) };
});

/** Every @tekma/ui component with realistic props — the place to check a change in both themes. */
export function Gallery() {
  const [seg, setSeg] = useState<'count' | 'amount'>('count');
  const [otp, setOtp] = useState('');
  const [day, setDay] = useState<JalaliDay | null>(null);
  const [instant, setInstant] = useState<Date | null>(null);
  const [range, setRange] = useState<JalaliRange | null>(null);
  const [window30] = useState(() => ({ min: new Date(), max: new Date(Date.now() + 30 * 86_400_000) }));
  const [files, setFiles] = useState<File[]>([]);
  const [confirm, setConfirm] = useState(false);
  const [type, setType] = useState('individual');
  const pager = useCursorPagination();
  const pageSize = 8;
  const offset = (pager.page - 1) * pageSize;
  const columns = useMemo(
    () => [
      col.accessor('name', { header: 'نام', meta: { mobileTitle: true } }),
      col.accessor('mobile', { header: 'موبایل', cell: (c) => <MobileText value={c.getValue()} masked /> }),
      col.accessor('status', {
        header: 'وضعیت',
        cell: (c) =>
          c.getValue() === 'DELIVERED' ? (
            <StatusBadge tone="success">تحویل شد</StatusBadge>
          ) : c.getValue() === 'QUEUED' ? (
            <StatusBadge tone="pending">در صف</StatusBadge>
          ) : (
            <StatusBadge tone="danger">تحویل نشد</StatusBadge>
          ),
      }),
      col.accessor('price', { header: 'هزینه', cell: (c) => <Money rial={c.getValue()} /> }),
      col.accessor('at', { header: 'زمان', cell: (c) => <JalaliDate value={c.getValue()} format="relative" /> }),
    ],
    [],
  );

  return (
    <main className="mx-auto flex max-w-6xl flex-col gap-6 p-4 sm:p-8">
      <div className="flex items-center justify-between">
        <Logo />
        <ThemeToggle />
      </div>
      <Banner tone="warning" action={{ label: 'تکمیل احراز', href: '#' }}>
        احراز هویت ناقص است؛ تا تکمیل آن فقط ارسال آزمایشی ممکن است.
      </Banner>
      <Banner tone="info" dismissible>
        مدارک احراز هویت شما در حال بررسی است.
      </Banner>
      <Banner tone="danger" action={{ label: 'مشاهده دلیل', onClick: () => toast.error('دلیل رد: عدم تطابق نام') }}>
        احراز هویت شما رد شد.
      </Banner>
      <Banner tone="success">کیف پول با موفقیت شارژ شد.</Banner>

      <PageHeader
        title="گالری طراحی"
        subtitle="همه اجزای @tekma/ui در یک صفحه"
        breadcrumbs={[{ label: 'خانه', href: '/' }, { label: 'گالری' }]}
        actions={
          <>
            <Button variant="secondary">
              <Wallet />
              افزایش موجودی
            </Button>
            <Button>
              <Send className="rtl:-scale-x-100" />
              ارسال پیامک
            </Button>
          </>
        }
      />

      <section className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <KpiCard title="موجودی کیف پول" value="۲٬۴۵۸٬۰۰۰" unit="تومان" icon={<Wallet />} tone="indigo" link={{ href: '#', label: 'افزایش موجودی' }} />
        <KpiCard title="پیامک‌های امروز" value="۲٬۲۳۴" unit="پیامک" icon={<Send />} tone="sky" comparison={{ current: 2234, previous: 2148 }} />
        <KpiCard title="نرخ تحویل امروز" value="۹۴٫۳٪" icon={<Inbox />} tone="green" comparison={{ current: 0.943, previous: 0.957 }} />
        <KpiCard title="هزینه امروز" value="—" icon={<Coins />} tone="orange" loading comparison={{ current: 0, previous: 0 }} />
      </section>

      <div className="grid gap-6 lg:grid-cols-2">
        <Section title="دکمه‌ها">
          <div className="flex flex-wrap gap-2">
            <Button>اصلی</Button>
            <Button variant="secondary">ثانویه</Button>
            <Button variant="outline">حاشیه‌دار</Button>
            <Button variant="soft">ملایم</Button>
            <Button variant="ghost">شبح</Button>
            <Button variant="destructive">حذف</Button>
            <Button variant="destructive-soft">
              <Trash2 />
              حذف نرم
            </Button>
            <Button loading>در حال ارسال</Button>
            <Button size="icon" aria-label="افزودن">
              <Plus />
            </Button>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Badge tone="indigo">مالک</Badge>
            <Badge tone="amber">آزمایشی</Badge>
            <Badge tone="outline">۱۲ عضو</Badge>
            <StatusBadge tone="success">تحویل شد</StatusBadge>
            <StatusBadge tone="warning">در انتظار</StatusBadge>
            <StatusBadge tone="danger">رد شد</StatusBadge>
            <StatusBadge tone="pending">در صف</StatusBadge>
            <StatusBadge tone="info">ارسال شد</StatusBadge>
            <Avatar name="سارا محمدی" />
            <Avatar name="آژانس آسمان" size="sm" />
          </div>
          <SegmentedControl
            aria-label="نوع نمودار"
            value={seg}
            onValueChange={setSeg}
            options={[
              { value: 'count', label: 'تعداد' },
              { value: 'amount', label: 'مبلغ' },
            ]}
          />
          <Tabs defaultValue="a">
            <TabsList>
              <TabsTrigger value="a">پیام‌ها</TabsTrigger>
              <TabsTrigger value="b">درخواست‌ها</TabsTrigger>
              <TabsTrigger value="c">دریافتی</TabsTrigger>
            </TabsList>
            <TabsContent value="a" className="text-sm text-muted-foreground">
              <Num value={12500} /> پیام · <Money rial={1_250_000} /> · <JalaliDate value={new Date()} format="long" />
            </TabsContent>
          </Tabs>
        </Section>

        <Section title="فرم">
          <Field label="موبایل" description="با ۰۹ شروع شود.">
            <Input dir="ltr" inputMode="tel" placeholder="۰۹۱۲ ۳۴۵ ۶۷۸۹" className="text-end" />
          </Field>
          <Field label="رمز عبور" error="رمز عبور دست‌کم ۸ نویسه باشد.">
            <PasswordField showStrength defaultValue="abc123" />
          </Field>
          <Field label="خط فرستنده">
            <Select defaultValue="3000">
              <SelectTrigger>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="3000">۳۰۰۰۱۲۳۴ (تبلیغاتی)</SelectItem>
                <SelectItem value="2000">۲۰۰۰۶۶۰۱۱۰ (خدماتی)</SelectItem>
              </SelectContent>
            </Select>
          </Field>
          <Field label="متن">
            <Textarea placeholder="متن پیامک…" />
          </Field>
          <RadioGroup value={type} onValueChange={setType} className="grid grid-cols-2">
            <RadioCard value="individual">
              <UserRound className="size-5 text-primary" />
              حقیقی
            </RadioCard>
            <RadioCard value="company">
              <Building2 className="size-5 text-primary" />
              حقوقی
            </RadioCard>
          </RadioGroup>
          <div className="flex items-center gap-6">
            <div className="flex items-center gap-2">
              <Checkbox id="g-c" defaultChecked />
              <Label htmlFor="g-c">مرا به خاطر بسپار</Label>
            </div>
            <div className="flex items-center gap-2">
              <Switch id="g-s" defaultChecked />
              <Label htmlFor="g-s">اعلان پیامکی</Label>
            </div>
          </div>
        </Section>

        <Section title="تاریخ شمسی">
          <Field label="تاریخ تولد">
            <JalaliDatePicker value={day} onChange={setDay} clearable fromYear={1300} toYear={1390} defaultMonth={{ jy: 1370, jm: 1 }} />
          </Field>
          <Field label="زمان ارسال">
            <JalaliDateTimePicker value={instant} onChange={setInstant} min={window30.min} max={window30.max} clearable />
          </Field>
          <Field label="بازه گزارش">
            <JalaliRangePicker value={range} onChange={setRange} />
          </Field>
        </Section>

        <Section title="کد، کپی، فایل">
          <OtpInput value={otp} onChange={setOtp} onComplete={(c) => toast.success(`کد ${c}`)} aria-label="کد" />
          <CopyField value="sk_live_7Hq2xQ9mPZ4tLk2wE8rN" secret label="کلید API" onCopied={() => toast.success('کپی شد')} />
          <FileDrop
            accept="image/jpeg,image/png,application/pdf"
            maxSize={10 * 1024 * 1024}
            hint="JPG، PNG یا PDF تا ۱۰ مگابایت"
            files={files}
            onFiles={(f) => setFiles((x) => [...x, ...f])}
            onRemove={(i) => setFiles((x) => x.filter((_, j) => j !== i))}
            onError={(m) => toast.error(m)}
            multiple
          />
          <Button variant="destructive-soft" onClick={() => setConfirm(true)}>
            حذف کلید
          </Button>
          <ConfirmDialog
            open={confirm}
            onOpenChange={setConfirm}
            tone="danger"
            title="کلید حذف شود؟"
            description="درخواست‌هایی که با این کلید ارسال می‌شوند رد خواهند شد. این کار برگشت‌پذیر نیست."
            confirmLabel="حذف کلید"
            onConfirm={() => new Promise((r) => setTimeout(r, 800))}
          />
        </Section>
      </div>

      <Section title="مراحل">
        <Stepper
          current={1}
          variant="compact"
          steps={[
            { key: 'a', label: 'موبایل' },
            { key: 'b', label: 'هویت' },
            { key: 'c', label: 'مدارک', state: 'waiting' },
            { key: 'd', label: 'تعهدنامه', state: 'failed' },
          ]}
        />
      </Section>

      <div className="grid gap-6 lg:grid-cols-3">
        <Card className="lg:col-span-2">
          <CardHeader>
            <CardTitle>نمودار</CardTitle>
            <CardAction>
              <Badge tone="slate">۳۰ روز</Badge>
            </CardAction>
          </CardHeader>
          <CardContent>
            <AreaChart data={SERIES} aria-label="نمونه نمودار" valueLabel="ارسال‌شده" secondaryLabel="تحویل‌شده" formatLabel={(k) => k} />
          </CardContent>
        </Card>
        <Section title="میله‌ها">
          <BarList
            items={[
              { key: 'mci', label: 'همراه اول', value: 4603, rate: 0.97, tone: 'sky' },
              { key: 'irancell', label: 'ایرانسل', value: 3548, rate: 0.95, tone: 'amber' },
              { key: 'rightel', label: 'رایتل', value: 959, rate: 0.93, tone: 'violet' },
            ]}
          />
        </Section>
      </div>

      <Section title="جدول">
        <DataTable
          columns={columns}
          data={ROWS.slice(offset, offset + pageSize)}
          getRowId={(r) => r.id}
          onRowClick={(r) => toast(r.name)}
          pagination={{ ...pager, nextCursor: offset + pageSize < ROWS.length ? 'more' : null }}
        />
      </Section>

      <div className="grid gap-6 lg:grid-cols-3">
        <Card>
          <EmptyState
            icon={<Inbox />}
            title="هنوز پیامی ندارید"
            description="اولین ارسال را انجام دهید."
            action={<Button>ارسال پیامک</Button>}
            size="compact"
          />
        </Card>
        <SkeletonCard height="h-32" />
        <Card className="p-6">
          <SkeletonText lines={5} />
        </Card>
      </div>
    </main>
  );
}
