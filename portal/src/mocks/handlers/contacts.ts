/**
 * Contacts: the phone book with groups (sizes computed on read), custom
 * fields, bulk delete, CSV export and import. CSV/TXT files are parsed like
 * the backend (first row = headers; mobile/موبایل/شماره required, name/نام
 * optional, headers matching a field key or label fill it; existing mobiles
 * are updated, in-file duplicates counted once). An .xlsx file cannot be read
 * in the browser: the mock imports a few generated rows instead.
 */
import type {
  Contact,
  ContactCreate,
  ContactField,
  ContactFieldList,
  ContactGroup,
  ContactGroupInput,
  ContactImportResult,
  ContactUpdate,
  IdList,
  ProblemFieldError,
} from '@/api/generated/model';
import { HttpResponse } from 'msw';
import { db, newId, nowIso, scoped, strip, type Scoped } from '../db';
import { bounded, canonicalMobile, json, noContent, notFound, paginate, problem, route, validation } from '../http';

const MAX_IMPORT_BYTES = 10 * 1024 * 1024;
const MAX_FIELDS = 20;
const toLatin = (s: string) => s.replace(/[۰-۹]/g, (c) => String('۰۱۲۳۴۵۶۷۸۹'.indexOf(c)));

function groupView(g: Scoped<ContactGroup>): ContactGroup {
  const size = db.contacts.filter((c) => c.accountId === g.accountId && c.groupIds.includes(g.id)).length;
  return { ...strip(g), size };
}

function checkFields(accountId: string, fields: Record<string, string> | undefined, errors: ProblemFieldError[]) {
  if (!fields) return;
  const keys = new Set(scoped(db.fields, accountId).map((f) => f.key));
  for (const [k, v] of Object.entries(fields)) {
    if (!keys.has(k)) errors.push({ field: `fields.${k}`, code: 'unknown_field', message: 'not a custom field' });
    else if (typeof v !== 'string' || v.length > 200) errors.push({ field: `fields.${k}`, code: 'too_long', message: 'at most 200 characters' });
  }
}

function checkGroups(accountId: string, ids: string[] | undefined, errors: ProblemFieldError[]) {
  if (!ids) return;
  const own = new Set(scoped(db.groups, accountId).map((g) => g.id));
  ids.forEach((id, i) => {
    if (!own.has(id)) errors.push({ field: `groupIds[${i}]`, code: 'invalid_value', message: 'unknown group' });
  });
}

/** Removes empty values (an empty input clears the field). */
const cleanFields = (fields: Record<string, string> | undefined) => Object.fromEntries(Object.entries(fields ?? {}).filter(([, v]) => v.trim() !== ''));

// ------------------------------------------------------------------- CSV

export function parseCsv(text: string): string[][] {
  const rows: string[][] = [];
  let row: string[] = [];
  let cell = '';
  let quoted = false;
  const src = text.replace(/^﻿/, '');
  const first = src.split(/\r?\n/, 1)[0] ?? '';
  const delimiter = first.includes(',') ? ',' : first.includes('\t') ? '\t' : first.includes(';') ? ';' : ',';
  for (let i = 0; i < src.length; i++) {
    const ch = src[i]!;
    if (quoted) {
      if (ch === '"' && src[i + 1] === '"') {
        cell += '"';
        i++;
      } else if (ch === '"') quoted = false;
      else cell += ch;
    } else if (ch === '"') quoted = true;
    else if (ch === delimiter) {
      row.push(cell);
      cell = '';
    } else if (ch === '\n' || ch === '\r') {
      if (ch === '\r' && src[i + 1] === '\n') i++;
      row.push(cell);
      rows.push(row);
      row = [];
      cell = '';
    } else cell += ch;
  }
  if (cell || row.length) {
    row.push(cell);
    rows.push(row);
  }
  return rows.filter((r) => r.some((c) => c.trim() !== ''));
}

function csvOut(rows: (string | null | undefined)[][]) {
  const cell = (v: string | null | undefined) => {
    const s = v ?? '';
    return /[",\n]/.test(s) ? `"${s.replaceAll('"', '""')}"` : s;
  };
  return `﻿${rows.map((r) => r.map(cell).join(',')).join('\r\n')}\r\n`;
}

type Issue = ContactImportResult['issues'][number];

function importRows(accountId: string, rows: string[][], groupId: string | null): ContactImportResult | Response {
  const [header, ...data] = rows;
  if (!header) return problem(422, 'no_mobile_column');
  const norm = header.map((h) => h.trim().toLowerCase());
  const mobileCol = norm.findIndex((h) => ['mobile', 'phone', 'موبایل', 'شماره', 'شماره موبایل', 'تلفن همراه'].includes(h));
  if (mobileCol === -1) return problem(422, 'no_mobile_column');
  const nameCol = norm.findIndex((h) => ['name', 'نام', 'نام و نام خانوادگی'].includes(h));
  const fields = scoped(db.fields, accountId);
  const fieldCols = fields.map((f) => ({ key: f.key, col: norm.findIndex((h) => h === f.key || h === f.label.toLowerCase()) })).filter((f) => f.col !== -1);

  const result: ContactImportResult = { rows: data.length, created: 0, updated: 0, duplicates: 0, invalid: 0, issues: [] };
  const seen = new Set<string>();
  const issue = (i: Issue) => {
    result.invalid += 1;
    if (result.issues.length < 100) result.issues.push(i);
  };
  data.forEach((r, i) => {
    const row = i + 2;
    const raw = (r[mobileCol] ?? '').trim();
    if (!raw) return issue({ row, value: '', reason: 'empty' });
    const mobile = canonicalMobile(raw);
    if (!mobile) {
      const d = toLatin(raw).replace(/\D/g, '');
      return issue({ row, value: raw, reason: /^0[1-8]\d{9}$/.test(d) ? 'landline' : /^(00|\+)/.test(raw) ? 'foreign' : 'invalid_mobile' });
    }
    if (seen.has(mobile)) {
      result.duplicates += 1;
      return;
    }
    seen.add(mobile);
    const name = nameCol === -1 ? '' : (r[nameCol] ?? '').trim();
    const values = Object.fromEntries(fieldCols.map((f) => [f.key, (r[f.col] ?? '').trim()]).filter(([, v]) => v));
    const existing = db.contacts.find((c) => c.accountId === accountId && c.mobile === mobile);
    if (existing) {
      if (name) existing.name = name;
      existing.fields = { ...existing.fields, ...values };
      if (groupId && !existing.groupIds.includes(groupId)) existing.groupIds.push(groupId);
      existing.updatedAt = nowIso();
      result.updated += 1;
    } else {
      const at = nowIso();
      db.contacts.unshift({
        id: newId(),
        accountId,
        mobile,
        name: name || null,
        fields: values,
        groupIds: groupId ? [groupId] : [],
        optedOut: false,
        createdAt: at,
        updatedAt: at,
      });
      result.created += 1;
    }
  });
  return result;
}

const FIRST = ['نگار', 'امید', 'پریسا', 'آرش', 'شیما', 'سینا', 'مینا', 'پویا', 'هانیه', 'کامران'];
const LAST = ['کریمی', 'موسوی', 'صادقی', 'نوری', 'شریفی', 'طاهری', 'باقری', 'یوسفی'];

/** What an .xlsx import looks like in mock mode: generated rows and two bad ones. */
function fakeSpreadsheet(size: number): string[][] {
  const n = 12 + (size % 18);
  const rows: string[][] = [['mobile', 'name']];
  for (let i = 0; i < n; i++) {
    rows.push([
      `09${['12', '35', '19', '01', '36'][i % 5]}${String((size * 7919 + i * 104_729) % 10_000_000).padStart(7, '0')}`,
      `${FIRST[i % FIRST.length]} ${LAST[(i * 3) % LAST.length]}`,
    ]);
  }
  rows.push(['02188776655', 'دفتر مرکزی'], ['0912', 'ناقص'], [rows[1]![0]!, 'تکراری']);
  return rows;
}

// --------------------------------------------------------------- handlers

export const contactHandlers = [
  route('get', '/contacts', 'contacts.read', ({ account, url }) => {
    const q = toLatin((url.searchParams.get('q') ?? '').trim());
    const groupId = url.searchParams.get('groupId');
    const digits = q.replace(/\D/g, '').replace(/^0/, '98');
    const matches = scoped(db.contacts, account.id).filter(
      (c) => (!groupId || c.groupIds.includes(groupId)) && (!q || (c.name ?? '').includes(q) || (digits.length > 2 && c.mobile.includes(digits))),
    );
    return json({
      ...paginate(
        matches.map((c) => strip(c)),
        url,
      ),
      total: matches.length,
    });
  }),

  route<ContactCreate>('post', '/contacts', 'contacts.manage', ({ account, body }) => {
    const mobile = canonicalMobile(body?.mobile);
    if (!mobile) return problem(422, 'invalid_mobile', { errors: [{ field: 'mobile', code: 'invalid_mobile', message: 'not an Iranian mobile' }] });
    const errors: ProblemFieldError[] = [];
    if ((body.name ?? '').length > 100) errors.push({ field: 'name', code: 'too_long', message: 'at most 100 characters' });
    checkFields(account.id, body.fields, errors);
    checkGroups(account.id, body.groupIds, errors);
    if (errors.length) return validation(errors);
    if (db.contacts.some((c) => c.accountId === account.id && c.mobile === mobile)) return problem(409, 'contact_exists');
    const at = nowIso();
    const c: Scoped<Contact> = {
      id: newId(),
      accountId: account.id,
      mobile,
      name: body.name?.trim() || null,
      fields: cleanFields(body.fields),
      groupIds: [...new Set(body.groupIds ?? [])],
      optedOut: false,
      createdAt: at,
      updatedAt: at,
    };
    db.contacts.unshift(c);
    return json<Contact>(strip(c), 201);
  }),

  route<IdList>('post', '/contacts/delete', 'contacts.manage', ({ account, body }) => {
    const ids = new Set(body?.ids ?? []);
    if (!ids.size || ids.size > 1000) return validation([{ field: 'ids', code: ids.size ? 'too_long' : 'required', message: '1 to 1000 ids' }]);
    const before = db.contacts.length;
    db.contacts = db.contacts.filter((c) => !(c.accountId === account.id && ids.has(c.id)));
    return json({ count: before - db.contacts.length });
  }),

  route('post', '/contacts/import', 'contacts.manage', async ({ account, request }) => {
    let form: FormData;
    try {
      form = await request.formData();
    } catch {
      return problem(400, 'invalid_request');
    }
    const file = form.get('file');
    if (!(file instanceof Blob)) return validation([{ field: 'file', code: 'required', message: 'file is required' }]);
    if (file.size > MAX_IMPORT_BYTES) return problem(413, 'payload_too_large');
    const groupId = (form.get('groupId') as string | null) || null;
    if (groupId && !scoped(db.groups, account.id).some((g) => g.id === groupId)) {
      return validation([{ field: 'groupId', code: 'invalid_value', message: 'unknown group' }]);
    }
    const name = (file as File).name?.toLowerCase() ?? '';
    let rows: string[][];
    if (name.endsWith('.xlsx')) rows = fakeSpreadsheet(file.size);
    else if (name.endsWith('.csv') || name.endsWith('.txt') || file.type.startsWith('text/')) rows = parseCsv(await file.text());
    else return problem(422, 'unsupported_file');
    if (rows.length > 20_001) return validation([{ field: 'file', code: 'too_long', message: 'at most 20000 rows' }]);
    const result = importRows(account.id, rows, groupId);
    return result instanceof Response ? result : json<ContactImportResult>(result);
  }),

  route('get', '/contacts/export', 'contacts.read', ({ account, url }) => {
    const groupId = url.searchParams.get('groupId');
    if (groupId && !scoped(db.groups, account.id).some((g) => g.id === groupId)) return notFound();
    const fields = scoped(db.fields, account.id);
    const groups = new Map(scoped(db.groups, account.id).map((g) => [g.id, g.name]));
    const rows = scoped(db.contacts, account.id)
      .filter((c) => !groupId || c.groupIds.includes(groupId))
      .map((c) => [
        `0${c.mobile.slice(2)}`,
        c.name,
        ...fields.map((f) => c.fields[f.key]),
        c.groupIds.map((g) => groups.get(g)).join('؛ '),
        c.optedOut ? 'بله' : '',
      ]);
    const body = csvOut([['موبایل', 'نام', ...fields.map((f) => f.label), 'گروه‌ها', 'لغو۱۱'], ...rows]);
    return new HttpResponse(body, { headers: { 'Content-Type': 'text/csv; charset=utf-8', 'Content-Disposition': 'attachment; filename="contacts.csv"' } });
  }),

  route<unknown, { contactId: string }>('get', '/contacts/:contactId', 'contacts.read', ({ account, params }) => {
    const c = scoped(db.contacts, account.id).find((x) => x.id === params.contactId);
    return c ? json<Contact>(strip(c)) : notFound();
  }),

  route<ContactUpdate, { contactId: string }>('patch', '/contacts/:contactId', 'contacts.manage', ({ account, params, body }) => {
    const c = scoped(db.contacts, account.id).find((x) => x.id === params.contactId);
    if (!c) return notFound();
    const errors: ProblemFieldError[] = [];
    if ((body?.name ?? '').length > 100) errors.push({ field: 'name', code: 'too_long', message: 'at most 100 characters' });
    checkFields(account.id, body?.fields, errors);
    checkGroups(account.id, body?.groupIds, errors);
    if (errors.length) return validation(errors);
    if (body && 'name' in body) c.name = body.name?.trim() || null;
    if (body?.fields) c.fields = cleanFields(body.fields);
    if (body?.groupIds) c.groupIds = [...new Set(body.groupIds)];
    c.updatedAt = nowIso();
    return json<Contact>(strip(c));
  }),

  route<unknown, { contactId: string }>('delete', '/contacts/:contactId', 'contacts.manage', ({ account, params }) => {
    const i = db.contacts.findIndex((x) => x.accountId === account.id && x.id === params.contactId);
    if (i === -1) return notFound();
    db.contacts.splice(i, 1);
    return noContent();
  }),

  route('get', '/contact-groups', 'contacts.read', ({ account }) =>
    json(
      bounded(
        scoped(db.groups, account.id)
          .sort((a, b) => a.name.localeCompare(b.name, 'fa'))
          .map(groupView),
      ),
    ),
  ),

  route<ContactGroupInput>('post', '/contact-groups', 'contacts.manage', ({ account, body }) => {
    const name = (body?.name ?? '').trim();
    if (!name || name.length > 80) return validation([{ field: 'name', code: name ? 'too_long' : 'required', message: '1 to 80 characters' }]);
    if (scoped(db.groups, account.id).some((g) => g.name === name)) return problem(409, 'group_exists');
    const g: Scoped<ContactGroup> = { id: newId(), accountId: account.id, name, size: 0, createdAt: nowIso() };
    db.groups.push(g);
    return json<ContactGroup>(groupView(g), 201);
  }),

  route<ContactGroupInput, { groupId: string }>('patch', '/contact-groups/:groupId', 'contacts.manage', ({ account, params, body }) => {
    const g = scoped(db.groups, account.id).find((x) => x.id === params.groupId);
    if (!g) return notFound();
    const name = (body?.name ?? '').trim();
    if (!name || name.length > 80) return validation([{ field: 'name', code: name ? 'too_long' : 'required', message: '1 to 80 characters' }]);
    if (scoped(db.groups, account.id).some((x) => x.name === name && x.id !== g.id)) return problem(409, 'group_exists');
    g.name = name;
    return json<ContactGroup>(groupView(g));
  }),

  route<unknown, { groupId: string }>('delete', '/contact-groups/:groupId', 'contacts.manage', ({ account, params }) => {
    const i = db.groups.findIndex((x) => x.accountId === account.id && x.id === params.groupId);
    if (i === -1) return notFound();
    db.groups.splice(i, 1);
    for (const c of scoped(db.contacts, account.id)) c.groupIds = c.groupIds.filter((g) => g !== params.groupId);
    return noContent();
  }),

  route('get', '/contact-fields', 'contacts.read', ({ account }) => json(bounded(scoped(db.fields, account.id).map((f) => strip(f))))),

  route<ContactFieldList>('put', '/contact-fields', 'contacts.manage', ({ account, body }) => {
    const items: ContactField[] = body?.items ?? [];
    const errors: ProblemFieldError[] = [];
    if (items.length > MAX_FIELDS) errors.push({ field: 'items', code: 'too_long', message: 'at most 20 fields' });
    const keys = new Set<string>();
    items.forEach((f, i) => {
      if (!/^[a-z][a-z0-9_]{0,29}$/.test(f.key ?? '')) errors.push({ field: `items[${i}].key`, code: 'invalid_format', message: 'a-z, 0-9, _' });
      else if (['name', 'mobile'].includes(f.key) || keys.has(f.key)) errors.push({ field: `items[${i}].key`, code: 'duplicate', message: 'duplicate key' });
      keys.add(f.key);
      const label = (f.label ?? '').trim();
      if (!label || label.length > 50) errors.push({ field: `items[${i}].label`, code: label ? 'too_long' : 'required', message: '1 to 50 characters' });
    });
    if (errors.length) return validation(errors);
    db.fields = [...db.fields.filter((f) => f.accountId !== account.id), ...items.map((f) => ({ accountId: account.id, key: f.key, label: f.label.trim() }))];
    for (const c of scoped(db.contacts, account.id)) c.fields = Object.fromEntries(Object.entries(c.fields).filter(([k]) => keys.has(k)));
    return json(bounded(items.map((f) => ({ key: f.key, label: f.label.trim() }))));
  }),
];
