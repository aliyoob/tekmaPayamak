import type { Tone } from '@tekma/ui';
import { CreditCard, HelpCircle, RadioTower, ShieldCheck, Wrench, type LucideIcon } from 'lucide-react';
import type { TicketCategory } from '@/api/generated/model';

export const CATEGORY_ICON: Record<TicketCategory, LucideIcon> = {
  technical: Wrench,
  billing: CreditCard,
  kyc: ShieldCheck,
  lines: RadioTower,
  other: HelpCircle,
};

export const CATEGORY_TONE: Record<TicketCategory, Tone> = {
  technical: 'sky',
  billing: 'green',
  kyc: 'violet',
  lines: 'orange',
  other: 'slate',
};
