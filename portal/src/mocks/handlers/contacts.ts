/**
 * Contacts (minimal): search, groups and custom fields over the seed.
 * TODO(contacts agent): create/update/delete, import/export, group and field
 * management — faker handlers answer those until then.
 */
import type { Contact } from '@/api/generated/model';
import { db, scoped, strip } from '../db';
import { bounded, json, notFound, paginate, route } from '../http';

export const contactHandlers = [
  route('get', '/contacts', 'contacts.read', ({ account, url }) => {
    const q = (url.searchParams.get('q') ?? '').trim().replace(/[۰-۹]/g, (c) => String('۰۱۲۳۴۵۶۷۸۹'.indexOf(c)));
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

  route<unknown, { contactId: string }>('get', '/contacts/:contactId', 'contacts.read', ({ account, params }) => {
    const c = scoped(db.contacts, account.id).find((x) => x.id === params.contactId);
    return c ? json<Contact>(strip(c)) : notFound();
  }),

  route('get', '/contact-groups', 'contacts.read', ({ account }) => json(bounded(scoped(db.groups, account.id).map((g) => strip(g))))),

  route('get', '/contact-fields', 'contacts.read', ({ account }) => json(bounded(scoped(db.fields, account.id).map((f) => strip(f))))),
];
