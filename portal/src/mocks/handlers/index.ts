import { getAccountMock } from '@/api/generated/account/account.msw';
import { getAuthMock } from '@/api/generated/auth/auth.msw';
import { getContactsMock } from '@/api/generated/contacts/contacts.msw';
import { getDashboardMock } from '@/api/generated/dashboard/dashboard.msw';
import { getDevelopersMock } from '@/api/generated/developers/developers.msw';
import { getKycMock } from '@/api/generated/kyc/kyc.msw';
import { getLinesMock } from '@/api/generated/lines/lines.msw';
import { getMessagingMock } from '@/api/generated/messaging/messaging.msw';
import { getNotificationsMock } from '@/api/generated/notifications/notifications.msw';
import { getSupportMock } from '@/api/generated/support/support.msw';
import { getTeamMock } from '@/api/generated/team/team.msw';
import { getWalletMock } from '@/api/generated/wallet/wallet.msw';
import { accountHandlers } from './account';
import { authHandlers } from './auth';
import { contactHandlers } from './contacts';
import { dashboardHandlers } from './dashboard';
import { developerHandlers } from './developers';
import { kycHandlers } from './kyc';
import { lineHandlers } from './lines';
import { messagingHandlers } from './messaging';
import { notificationHandlers } from './notifications';
import { supportHandlers } from './support';
import { teamHandlers } from './team';
import { walletHandlers } from './wallet';

/**
 * Stateful handlers (src/mocks/db.ts), one file per area. They come first;
 * the orval-generated faker handlers answer every operation an area file
 * does not cover yet (random data, no state) — replace them area by area.
 */
export const statefulHandlers = [
  ...authHandlers,
  ...accountHandlers,
  ...teamHandlers,
  ...kycHandlers,
  ...walletHandlers,
  ...messagingHandlers,
  ...contactHandlers,
  ...lineHandlers,
  ...developerHandlers,
  ...supportHandlers,
  ...notificationHandlers,
  ...dashboardHandlers,
];

export const generatedHandlers = [
  ...getAuthMock(),
  ...getAccountMock(),
  ...getTeamMock(),
  ...getKycMock(),
  ...getWalletMock(),
  ...getMessagingMock(),
  ...getContactsMock(),
  ...getLinesMock(),
  ...getDevelopersMock(),
  ...getSupportMock(),
  ...getNotificationsMock(),
  ...getDashboardMock(),
];

export const handlers = [...statefulHandlers, ...generatedHandlers];
