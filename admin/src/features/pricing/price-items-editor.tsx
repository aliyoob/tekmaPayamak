'use client';

import { PlusIcon, Trash2Icon } from 'lucide-react';
import { Controller, useFieldArray, type Control, type FieldErrors } from 'react-hook-form';
import { z } from 'zod';
import type { PriceChannel, PriceEncoding, PriceItem, PriceLineClass, PriceOperator, ProviderCostItem, TaxRate } from '@/api/core/model';
import { Money } from '@/components/common/values';
import { TomanInput } from '@/components/forms/inputs';
import { Button } from '@/components/ui/button';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { toPersianDigits } from '@/lib/format';
import { optionsOf, priceChannelLabel, priceEncodingLabel, priceLineClassLabel, priceOperatorLabel } from '@/lib/labels';

export const itemRowSchema = z.object({
  channel: z.enum(['sms', 'otp', 'voice_tts', 'voice_file', 'voice_otp', 'smart']),
  operator: z.enum(['any', 'mci', 'irancell', 'rightel', 'mvno']),
  encoding: z.enum(['any', 'gsm7', 'ucs2']),
  lineClass: z.enum(['any', 'advertising', 'service', 'otp']),
  unit: z
    .number({ error: 'الزامی' })
    .int()
    .min(0, 'منفی مجاز نیست')
    .nullable()
    .refine((v) => v !== null, 'مبلغ را وارد کنید.'),
});
export type ItemRow = z.output<typeof itemRowSchema>;
export type ItemRowInput = z.input<typeof itemRowSchema>;

const rowKey = (r: Pick<ItemRowInput, 'channel' | 'operator' | 'encoding' | 'lineClass'>) => `${r.channel}|${r.operator}|${r.encoding}|${r.lineClass}`;

/** Rows array with the server's uniqueness rule (duplicate_price_item). */
export const itemRowsSchema = z
  .array(itemRowSchema)
  .min(1, 'دست‌کم یک ردیف لازم است.')
  .superRefine((rows, ctx) => {
    const seen = new Map<string, number>();
    rows.forEach((r, i) => {
      const k = rowKey(r);
      if (seen.has(k)) ctx.addIssue({ code: 'custom', path: [i, 'channel'], message: `تکرار ردیف ${toPersianDigits(seen.get(k)! + 1)}` });
      else seen.set(k, i);
    });
  });

export const newRow = (): ItemRowInput => ({ channel: 'sms', operator: 'any', encoding: 'any', lineClass: 'any', unit: null });

export const fromPriceItems = (items: PriceItem[]): ItemRowInput[] => items.map(({ unitNet, ...r }) => ({ ...r, unit: unitNet }));
export const fromCostItems = (items: ProviderCostItem[]): ItemRowInput[] => items.map(({ unitCost, ...r }) => ({ ...r, unit: unitCost }));
export const toPriceItems = (rows: ItemRow[]): PriceItem[] => rows.map(({ unit, ...r }) => ({ ...r, unitNet: unit! }));
export const toCostItems = (rows: ItemRow[]): ProviderCostItem[] => rows.map(({ unit, ...r }) => ({ ...r, unitCost: unit! }));

/** Gross per part = net + VAT on net + levy (levy applies to SMS-like channels per part). */
export function grossOf(net: number, tax: Pick<TaxRate, 'vatBasisPoints' | 'levyPerPart'> | undefined, channel: PriceChannel) {
  if (!tax) return null;
  const levy = channel === 'voice_tts' || channel === 'voice_file' || channel === 'voice_otp' ? 0 : tax.levyPerPart;
  return Math.round(net + (net * tax.vatBasisPoints) / 10_000) + levy;
}

function EnumSelect<T extends string>({ value, onChange, labels, label }: { value: T; onChange: (v: T) => void; labels: Record<T, string>; label: string }) {
  return (
    <Select value={value} onValueChange={(v) => onChange(v as T)}>
      <SelectTrigger aria-label={label} className="h-8 min-w-28">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {optionsOf(labels).map((o) => (
          <SelectItem key={o.value} value={o.value}>
            {o.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

/** Rows of (channel, operator, encoding, lineClass) → amount; `any` is a wildcard. */
export function PriceItemsEditor({
  control: controlProp,
  name,
  errors,
  unitLabel,
  tax,
}: {
  /** `form.control` of any form holding an ItemRowInput[] at `name` (typed loosely: RHF's Control is invariant). */
  control: unknown;
  name: string;
  errors?: FieldErrors<{ rows: ItemRowInput[] }>['rows'];
  unitLabel: string;
  tax?: TaxRate;
}) {
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const control = controlProp as Control<any>;
  const { fields, append, remove } = useFieldArray({ control, name });
  const rowErrors = Array.isArray(errors) ? errors : [];
  return (
    <div className="flex flex-col gap-2">
      <div className="overflow-x-auto rounded-lg border">
        <Table>
          <caption className="sr-only">ردیف‌های قیمت</caption>
          <TableHeader>
            <TableRow>
              <TableHead>#</TableHead>
              <TableHead>کانال</TableHead>
              <TableHead>اپراتور</TableHead>
              <TableHead>زبان</TableHead>
              <TableHead>کلاس خط</TableHead>
              <TableHead>{unitLabel}</TableHead>
              {tax && <TableHead className="hidden md:table-cell">با مالیات و عوارض</TableHead>}
              <TableHead>
                <span className="sr-only">حذف</span>
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {fields.map((f, i) => {
              const err = rowErrors[i];
              return (
                <TableRow key={f.id} className="align-top">
                  <TableCell className="pt-3 text-muted-foreground">{toPersianDigits(i + 1)}</TableCell>
                  <TableCell>
                    <Controller
                      control={control}
                      name={`${name}.${i}.channel`}
                      render={({ field }) => (
                        <EnumSelect label="کانال" value={field.value as PriceChannel} onChange={field.onChange} labels={priceChannelLabel} />
                      )}
                    />
                    {err?.channel && <p className="mt-1 text-xs text-destructive">{err.channel.message}</p>}
                  </TableCell>
                  <TableCell>
                    <Controller
                      control={control}
                      name={`${name}.${i}.operator`}
                      render={({ field }) => (
                        <EnumSelect label="اپراتور" value={field.value as PriceOperator} onChange={field.onChange} labels={priceOperatorLabel} />
                      )}
                    />
                  </TableCell>
                  <TableCell>
                    <Controller
                      control={control}
                      name={`${name}.${i}.encoding`}
                      render={({ field }) => (
                        <EnumSelect label="زبان" value={field.value as PriceEncoding} onChange={field.onChange} labels={priceEncodingLabel} />
                      )}
                    />
                  </TableCell>
                  <TableCell>
                    <Controller
                      control={control}
                      name={`${name}.${i}.lineClass`}
                      render={({ field }) => (
                        <EnumSelect label="کلاس خط" value={field.value as PriceLineClass} onChange={field.onChange} labels={priceLineClassLabel} />
                      )}
                    />
                  </TableCell>
                  <TableCell className="min-w-40">
                    <Controller
                      control={control}
                      name={`${name}.${i}.unit`}
                      render={({ field }) => (
                        <TomanInput
                          value={field.value as number | null}
                          onChange={field.onChange}
                          onBlur={field.onBlur}
                          invalid={!!err?.unit}
                          showRial={false}
                        />
                      )}
                    />
                    {err?.unit && <p className="mt-1 text-xs text-destructive">{err.unit.message}</p>}
                  </TableCell>
                  {tax && (
                    <TableCell className="hidden pt-3 md:table-cell">
                      <Controller
                        control={control}
                        name={`${name}.${i}`}
                        render={({ field }) => {
                          const row = field.value as ItemRowInput;
                          return row.unit === null ? <span className="text-muted-foreground">—</span> : <Money rial={grossOf(row.unit, tax, row.channel)} />;
                        }}
                      />
                    </TableCell>
                  )}
                  <TableCell>
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon-sm"
                      aria-label={`حذف ردیف ${toPersianDigits(i + 1)}`}
                      onClick={() => remove(i)}
                      disabled={fields.length === 1}
                    >
                      <Trash2Icon className="text-destructive" />
                    </Button>
                  </TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      </div>
      <p className="text-xs text-muted-foreground">
        «همه» یعنی هر مقدار؛ دقیق‌ترین ردیف منطبق برنده است. مبالغ به ازای هر بخش پیامک (برای صوتی به ازای هر تماس).
      </p>
      <Button type="button" variant="outline" size="sm" className="w-fit" onClick={() => append(newRow())}>
        <PlusIcon /> افزودن ردیف
      </Button>
    </div>
  );
}

export function PriceItemsView({
  items,
  unitLabel,
  tax,
}: {
  items: { channel: PriceChannel; operator: PriceOperator; encoding: PriceEncoding; lineClass: PriceLineClass; unit: number }[];
  unitLabel: string;
  tax?: TaxRate;
}) {
  return (
    <div className="overflow-x-auto rounded-lg border">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>کانال</TableHead>
            <TableHead>اپراتور</TableHead>
            <TableHead>زبان</TableHead>
            <TableHead>کلاس خط</TableHead>
            <TableHead>{unitLabel}</TableHead>
            {tax && <TableHead>با مالیات و عوارض</TableHead>}
          </TableRow>
        </TableHeader>
        <TableBody>
          {items.map((it) => (
            <TableRow key={rowKey(it)}>
              <TableCell>{priceChannelLabel[it.channel]}</TableCell>
              <TableCell>{priceOperatorLabel[it.operator]}</TableCell>
              <TableCell>{priceEncodingLabel[it.encoding]}</TableCell>
              <TableCell>{priceLineClassLabel[it.lineClass]}</TableCell>
              <TableCell>
                <Money rial={it.unit} />
              </TableCell>
              {tax && (
                <TableCell>
                  <Money rial={grossOf(it.unit, tax, it.channel)} />
                </TableCell>
              )}
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}
