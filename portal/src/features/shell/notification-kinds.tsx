import type { Tone } from '@tekma/ui';
import {
  BadgeCheck,
  Banknote,
  Bell,
  CircleX,
  FileCheck2,
  FileX2,
  Hourglass,
  LogIn,
  MessagesSquare,
  RadioTower,
  ShieldAlert,
  UserPlus,
  Wallet,
  Webhook,
  type LucideIcon,
} from 'lucide-react';
import type { NotificationKind } from '@/api/generated/model';

/** Icon and tone of each notification kind (bell popover and /notifications). */
export const notificationVisual: Record<NotificationKind, { icon: LucideIcon; tone: Tone }> = {
  kyc_verified: { icon: BadgeCheck, tone: 'green' },
  kyc_rejected: { icon: ShieldAlert, tone: 'rose' },
  kyc_pending: { icon: Hourglass, tone: 'amber' },
  low_balance: { icon: Wallet, tone: 'orange' },
  payment_paid: { icon: Banknote, tone: 'green' },
  topup_approved: { icon: Banknote, tone: 'green' },
  topup_rejected: { icon: CircleX, tone: 'rose' },
  template_approved: { icon: FileCheck2, tone: 'green' },
  template_rejected: { icon: FileX2, tone: 'rose' },
  webhook_failing: { icon: Webhook, tone: 'rose' },
  ticket_answered: { icon: MessagesSquare, tone: 'sky' },
  line_request_updated: { icon: RadioTower, tone: 'violet' },
  invitation: { icon: UserPlus, tone: 'indigo' },
  login_new_device: { icon: LogIn, tone: 'slate' },
};

export function notificationIcon(kind: NotificationKind): LucideIcon {
  return notificationVisual[kind]?.icon ?? Bell;
}
