'use client';

import { CheckIcon, MinusIcon } from 'lucide-react';
import { Checkbox as CheckboxPrimitive, RadioGroup as RadioGroupPrimitive, Switch as SwitchPrimitive, Tabs as TabsPrimitive } from 'radix-ui';
import type { ComponentProps } from 'react';
import { cn } from '../lib/cn';
import { useFieldControl } from './field';

// ------------------------------------------------------------------ Tabs

/** Underline tabs for page sections (e.g. پیام‌ها / درخواست‌ها / دریافتی). For 2–3 view modes prefer SegmentedControl. */
export function Tabs({ className, ...props }: ComponentProps<typeof TabsPrimitive.Root>) {
  return <TabsPrimitive.Root data-slot="tabs" className={cn('flex flex-col gap-4', className)} {...props} />;
}

export function TabsList({ className, ...props }: ComponentProps<typeof TabsPrimitive.List>) {
  return (
    <TabsPrimitive.List data-slot="tabs-list" className={cn('no-scrollbar flex w-full items-center gap-1 overflow-x-auto border-b', className)} {...props} />
  );
}

export function TabsTrigger({ className, ...props }: ComponentProps<typeof TabsPrimitive.Trigger>) {
  return (
    <TabsPrimitive.Trigger
      data-slot="tabs-trigger"
      className={cn(
        'relative -mb-px inline-flex h-11 shrink-0 items-center gap-2 border-b-2 border-transparent px-3 text-sm font-medium whitespace-nowrap text-muted-foreground transition-colors outline-none',
        'hover:text-foreground focus-visible:rounded-md focus-visible:ring-3 focus-visible:ring-ring/40 data-active:border-primary data-active:text-foreground disabled:opacity-50 [&_svg]:size-4',
        className,
      )}
      {...props}
    />
  );
}

export function TabsContent({ className, ...props }: ComponentProps<typeof TabsPrimitive.Content>) {
  return <TabsPrimitive.Content data-slot="tabs-content" className={cn('outline-none', className)} {...props} />;
}

// ---------------------------------------------------------------- Switch

export function Switch({ className, ...props }: ComponentProps<typeof SwitchPrimitive.Root>) {
  const a11y = useFieldControl(props);
  return (
    <SwitchPrimitive.Root
      data-slot="switch"
      {...props}
      {...a11y}
      className={cn(
        'peer inline-flex h-6 w-11 shrink-0 items-center rounded-full border border-transparent p-0.5 transition-colors outline-none',
        'bg-input data-checked:bg-primary focus-visible:ring-3 focus-visible:ring-ring/40 disabled:cursor-not-allowed disabled:opacity-50',
        className,
      )}
    >
      <SwitchPrimitive.Thumb className="pointer-events-none block size-5 rounded-full bg-white shadow-sm ring-0 transition-transform data-checked:-translate-x-5 ltr:data-checked:translate-x-5" />
    </SwitchPrimitive.Root>
  );
}

// -------------------------------------------------------------- Checkbox

export function Checkbox({ className, ...props }: ComponentProps<typeof CheckboxPrimitive.Root>) {
  const a11y = useFieldControl(props);
  return (
    <CheckboxPrimitive.Root
      data-slot="checkbox"
      {...props}
      {...a11y}
      className={cn(
        'peer grid size-5 shrink-0 place-items-center rounded-md border border-input bg-card shadow-card transition-colors outline-none',
        'data-checked:border-primary data-checked:bg-primary data-checked:text-primary-foreground data-[state=indeterminate]:border-primary data-[state=indeterminate]:bg-primary data-[state=indeterminate]:text-primary-foreground',
        'focus-visible:ring-3 focus-visible:ring-ring/40 aria-invalid:border-destructive disabled:cursor-not-allowed disabled:opacity-50',
        className,
      )}
    >
      <CheckboxPrimitive.Indicator className="grid place-items-center">
        {props.checked === 'indeterminate' ? <MinusIcon className="size-3.5" strokeWidth={3} /> : <CheckIcon className="size-3.5" strokeWidth={3} />}
      </CheckboxPrimitive.Indicator>
    </CheckboxPrimitive.Root>
  );
}

// ------------------------------------------------------------ RadioGroup

export function RadioGroup({ className, ...props }: ComponentProps<typeof RadioGroupPrimitive.Root>) {
  return <RadioGroupPrimitive.Root data-slot="radio-group" className={cn('grid gap-3', className)} {...props} />;
}

export function RadioGroupItem({ className, ...props }: ComponentProps<typeof RadioGroupPrimitive.Item>) {
  return (
    <RadioGroupPrimitive.Item
      data-slot="radio-group-item"
      className={cn(
        'peer grid aspect-square size-5 shrink-0 place-items-center rounded-full border border-input bg-card shadow-card transition-colors outline-none',
        'data-checked:border-primary focus-visible:ring-3 focus-visible:ring-ring/40 disabled:cursor-not-allowed disabled:opacity-50',
        className,
      )}
      {...props}
    >
      <RadioGroupPrimitive.Indicator className="size-2.5 rounded-full bg-primary" />
    </RadioGroupPrimitive.Item>
  );
}

/**
 * A large selectable card (radio semantics) for one-decision steps, e.g.
 * account type «حقیقی / حقوقی». Use inside <RadioGroup>.
 */
export function RadioCard({ className, children, ...props }: ComponentProps<typeof RadioGroupPrimitive.Item>) {
  return (
    <RadioGroupPrimitive.Item
      data-slot="radio-card"
      className={cn(
        'group/radio-card relative flex w-full items-center gap-3 rounded-2xl border bg-card p-4 text-start shadow-card transition-[border-color,box-shadow,background-color] outline-none',
        'hover:border-[color-mix(in_oklch,var(--border),var(--primary)_35%)] focus-visible:ring-3 focus-visible:ring-ring/40',
        'data-checked:border-primary data-checked:bg-primary-soft/40 data-checked:ring-1 data-checked:ring-primary disabled:opacity-50',
        className,
      )}
      {...props}
    >
      {children}
      <span className="ms-auto grid size-5 shrink-0 place-items-center rounded-full border border-input bg-card group-data-checked/radio-card:border-primary group-data-checked/radio-card:bg-primary">
        <CheckIcon className="size-3 text-primary-foreground opacity-0 group-data-checked/radio-card:opacity-100" strokeWidth={3} />
      </span>
    </RadioGroupPrimitive.Item>
  );
}
