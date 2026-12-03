/**
 * Mock state for support.yaml (customer tickets with attachments, line
 * requests), seeded from the core mock data so tenant ids link to their
 * pages. Called at the end of db.ts seed(), after messaging, so it never
 * shifts the deterministic values seeded before it.
 */
import { fakerFA as faker } from '@faker-js/faker';
import type { Line, Tenant } from '@/api/core/model';
import type {
  ChecklistKey,
  LineRequest,
  LineRequestChecklistItem,
  StoredFile,
  TicketCategory,
  TicketDetail,
  TicketMessage,
  TicketStatus,
} from '@/api/support/model';
import type { MockAdmin } from './db';

/** An uploaded file: customers' attach on creation; staff uploads wait (24h) for a reply. */
export interface MockSupportFile extends StoredFile {
  author: 'customer' | 'staff';
  attached: boolean;
}

export interface MockSupport {
  tickets: TicketDetail[];
  files: MockSupportFile[];
  lineRequests: LineRequest[];
}

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;
const iso = (t: number) => new Date(t).toISOString().replace(/\.\d{3}Z$/, 'Z');

const SUBJECTS: Record<TicketCategory, { subject: string; body: string; reply: string }[]> = {
  technical: [
    {
      subject: 'خطای ۴۰۱ در وب‌سرویس ارسال',
      body: 'از دیروز همه درخواست‌های ما با خطای 401 برمی‌گردد. کلید را عوض نکرده‌ایم.',
      reply: 'سلام، کلید شما به‌دلیل محدودیت IP رد می‌شود. IP جدید سرورتان را در تنظیمات کلید اضافه کنید.',
    },
    {
      subject: 'گزارش تحویل برای برخی پیام‌ها نمی‌رسد',
      body: 'برای حدود ۲۰٪ پیام‌های امروز وضعیت تحویل نیامده و همچنان «ارسال‌شده» است.',
      reply: 'گزارش تحویل اپراتور با تأخیر می‌رسد؛ تا ۲۴ ساعت به‌روز می‌شود.',
    },
    { subject: 'وب‌هوک‌ها ارسال نمی‌شوند', body: 'نشانی وب‌هوک ما درست است ولی هیچ رویدادی دریافت نمی‌کنیم.', reply: 'گواهی SSL نشانی شما منقضی شده است.' },
  ],
  billing: [
    {
      subject: 'شارژ آنلاین انجام شد ولی موجودی افزایش نیافت',
      body: 'مبلغ از حساب کسر شد ولی کیف پول شارژ نشد. تصویر رسید پیوست است.',
      reply: 'پرداخت شما پس از تأیید بانک ثبت شد و موجودی اکنون افزایش یافته است.',
    },
    {
      subject: 'درخواست فاکتور رسمی به نام شرکت',
      body: 'لطفاً فاکتور ماه گذشته را با کد اقتصادی شرکت صادر کنید.',
      reply: 'فاکتور رسمی صادر و در بخش صورتحساب‌ها قرار گرفت.',
    },
  ],
  kyc: [
    {
      subject: 'استعلام شاهکار رد شد',
      body: 'شماره موبایل به نام همسرم است. چطور احراز هویت را کامل کنم؟',
      reply: 'می‌توانید با موبایلی که به نام خودتان است وارد شوید یا مسیر بارگذاری مدارک را ادامه دهید.',
    },
    { subject: 'بارگذاری روزنامه رسمی', body: 'آخرین روزنامه رسمی تغییرات شرکت را پیوست کردم.', reply: 'مدرک دریافت شد و در صف بررسی است.' },
  ],
  lines: [
    {
      subject: 'پیگیری درخواست خط اختصاصی',
      body: 'درخواست خط ۳۰۰۰ ما دو هفته است در انتظار است.',
      reply: 'درخواست شما نزد اپراتور است؛ نتیجه را اطلاع می‌دهیم.',
    },
    { subject: 'تبدیل خط به خدماتی', body: 'مدارک تبدیل خط ۲۰۰۰ به خدماتی را از کجا بفرستیم؟', reply: 'فهرست مدارک در صفحه درخواست خط آمده است.' },
  ],
  other: [
    {
      subject: 'پیشنهاد افزودن زمان‌بندی تکرارشونده',
      body: 'امکان ارسال هفتگی خودکار یک پیام به گروه را اضافه کنید.',
      reply: 'پیشنهاد شما ثبت شد. ممنون از همراهی‌تان.',
    },
  ],
};

const FOLLOW_UPS = ['ممنون، بررسی کردم ولی مشکل هنوز هست.', 'متوجه شدم، فقط یک سؤال دیگر: این کار چقدر زمان می‌برد؟', 'مشکل حل شد، سپاس.'];

function file(fileName: string, contentType: StoredFile['contentType'], createdAt: string, author: 'customer' | 'staff'): MockSupportFile {
  return {
    id: faker.string.uuid(),
    fileName,
    contentType,
    size: faker.number.int({ min: 40_000, max: 1_800_000 }),
    createdAt,
    author,
    attached: true,
  };
}

function checklistFor(kind: LineRequest['kind'], prefix: string | null, t: Tenant, level2: boolean): LineRequestChecklistItem[] {
  const company = t.type === 'company';
  const items: LineRequestChecklistItem[] = [{ key: 'kyc_level2', done: level2 }];
  if (company || prefix === '1000' || prefix === '3000') items.push({ key: 'company', done: company });
  items.push({ key: 'commitment_letter', done: false });
  if (kind === 'service_conversion') {
    items.push({ key: 'consent_list', done: false }, { key: 'promissory_note', done: false });
    if (!company) items.push({ key: 'enamad', done: false });
  }
  items.push({ key: 'operator_approval', done: false });
  return items;
}

export function seedSupport({ tenants, lines, admins }: { tenants: Tenant[]; lines: Line[]; admins: MockAdmin[] }, now: number): MockSupport {
  const staff = admins.filter((a) => a.roles.includes('support') || a.roles.includes('super_admin'));
  const customers = tenants.filter((t) => t.status !== 'closed');
  const files: MockSupportFile[] = [];

  // ----------------------------------------------------------- tickets
  const categories = Object.keys(SUBJECTS) as TicketCategory[];
  let number = 1001;
  const tickets: TicketDetail[] = Array.from({ length: 24 }, (_, i) => {
    const tenant = customers[i % customers.length]!;
    const category = categories[i % categories.length]!;
    const topic = faker.helpers.arrayElement(SUBJECTS[category]);
    // The first eight are waiting for staff, from minutes to days (waiting-time colors).
    const status: TicketStatus = i < 8 ? 'open' : i < 17 ? 'answered' : 'closed';
    const waitedMs = i < 8 ? [12 * MINUTE, 50 * MINUTE, 3 * HOUR, 5 * HOUR, 9 * HOUR, 26 * HOUR, 3 * DAY, 20 * MINUTE][i]! : 0;
    const customerName = tenant.contactName ?? tenant.name;
    const agent = faker.helpers.arrayElement(staff);
    const turns = status === 'open' ? faker.helpers.arrayElement([1, 1, 3]) : status === 'answered' ? faker.helpers.arrayElement([2, 2, 4]) : 3;
    const lastAt = status === 'open' ? now - waitedMs : now - faker.number.int({ min: 2 * HOUR, max: 20 * DAY });
    // Gaps between consecutive messages, so times increase towards lastAt.
    const gaps = Array.from({ length: turns }, (_, k) => (k === 0 ? 0 : faker.number.int({ min: 40 * MINUTE, max: 9 * HOUR })));
    const messages: TicketMessage[] = [];
    for (let k = 0; k < turns; k++) {
      const at = iso(lastAt - gaps.slice(k + 1).reduce((a, b) => a + b, 0));
      const fromCustomer = k % 2 === 0;
      const attachments: StoredFile[] = [];
      if (fromCustomer && k === 0 && (category === 'billing' || category === 'kyc' || i % 5 === 0)) {
        const f =
          category === 'kyc'
            ? file('روزنامه-رسمی.pdf', 'application/pdf', at, 'customer')
            : category === 'billing'
              ? file('رسید-پرداخت.jpg', 'image/jpeg', at, 'customer')
              : file('screenshot.png', 'image/png', at, 'customer');
        files.push(f);
        const { author: _a, attached: _t, ...stored } = f;
        attachments.push(stored);
      }
      messages.push({
        id: faker.string.uuid(),
        author: fromCustomer ? 'customer' : 'staff',
        authorId: fromCustomer ? faker.string.uuid() : agent.id,
        authorName: fromCustomer ? customerName : agent.name,
        body: k === 0 ? topic.body : fromCustomer ? FOLLOW_UPS[(i + k) % FOLLOW_UPS.length]! : topic.reply,
        attachments,
        createdAt: at,
      });
    }
    return {
      id: faker.string.uuid(),
      number: number++,
      tenantId: tenant.id,
      subject: topic.subject,
      category,
      status,
      createdAt: messages[0]!.createdAt,
      lastMessageAt: messages[messages.length - 1]!.createdAt,
      messages,
    };
  }).sort((a, b) => b.lastMessageAt.localeCompare(a.lastMessageAt));

  // ----------------------------------------------------- line requests
  const verified = tenants.filter((t) => t.kycStatus === 'verified');
  const statuses: LineRequest['status'][] = [
    'submitted',
    'submitted',
    'in_review',
    'waiting_operator',
    'in_review',
    'approved',
    'rejected',
    'canceled',
    'waiting_operator',
    'submitted',
  ];
  const lineRequests: LineRequest[] = statuses.map((status, i) => {
    const t = verified[(i * 3) % verified.length]!;
    const kind: LineRequest['kind'] = i % 3 === 2 ? 'service_conversion' : 'dedicated';
    const prefix = kind === 'dedicated' ? faker.helpers.arrayElement(['1000', '2000', '3000', '9000', '5000']) : null;
    const tenantLine = lines.find((l) => l.tenantId === t.id && l.type === 'sms' && l.class !== 'service');
    const createdAt = now - faker.number.int({ min: 2 * HOUR, max: 40 * DAY });
    const checklist = checklistFor(kind, prefix, t, i % 4 !== 3);
    const progressed = status === 'in_review' || status === 'waiting_operator' || status === 'approved';
    for (const item of checklist) {
      if (progressed && (item.key === 'commitment_letter' || item.key === 'consent_list')) item.done = true;
      if (status === 'approved') item.done = true;
    }
    const closed = status === 'approved' || status === 'rejected' || status === 'canceled';
    return {
      id: faker.string.uuid(),
      tenantId: t.id,
      kind,
      prefix,
      preferredNumber: prefix && i % 2 === 0 ? `${prefix}${faker.string.numeric(5)}` : null,
      lineId: kind === 'service_conversion' ? (tenantLine?.id ?? null) : null,
      note:
        faker.helpers.maybe(() => faker.helpers.arrayElement(['برای ارسال رمز یک‌بارمصرف مشتریان', 'شماره رند در صورت امکان', 'نیاز فوری برای کمپین']), {
          probability: 0.7,
        }) ?? null,
      status,
      adminNote:
        status === 'rejected'
          ? 'اپراتور خط ۱۰۰۰ را برای حساب حقیقی نمی‌پذیرد.'
          : status === 'waiting_operator'
            ? 'مدارک برای اپراتور ارسال شد.'
            : status === 'approved'
              ? 'خط تخصیص داده شد.'
              : null,
      checklist,
      createdBy: faker.string.uuid(),
      createdAt: iso(createdAt),
      updatedAt: iso(closed || progressed ? createdAt + faker.number.int({ min: HOUR, max: 3 * DAY }) : createdAt),
    };
  });
  lineRequests.sort((a, b) => b.createdAt.localeCompare(a.createdAt));

  return { tickets, files, lineRequests };
}

/** Checklist keys in display order (internal/lines ChecklistKeys). */
export const CHECKLIST_KEYS: ChecklistKey[] = ['kyc_level2', 'company', 'commitment_letter', 'consent_list', 'promissory_note', 'enamad', 'operator_approval'];
