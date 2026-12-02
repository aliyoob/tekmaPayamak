import { getAdminsMock } from '@/api/core/admins/admins.msw';
import { getApiKeysMock } from '@/api/core/api-keys/api-keys.msw';
import { getAuditMock } from '@/api/core/audit/audit.msw';
import { getAuthMock } from '@/api/core/auth/auth.msw';
import { getKycMock } from '@/api/core/kyc/kyc.msw';
import { getLinesMock } from '@/api/core/lines/lines.msw';
import { getPriceListsMock } from '@/api/core/price-lists/price-lists.msw';
import { getProviderAccountsMock } from '@/api/core/provider-accounts/provider-accounts.msw';
import { getSettingsMock } from '@/api/core/settings/settings.msw';
import { getTemplatesMock } from '@/api/core/templates/templates.msw';
import { getTenantsMock } from '@/api/core/tenants/tenants.msw';
import { getWalletMock } from '@/api/core/wallet/wallet.msw';
import { getComplianceMock } from '@/api/messaging/compliance/compliance.msw';
import { getInboundMock } from '@/api/messaging/inbound/inbound.msw';
import { getMessagesMock } from '@/api/messaging/messages/messages.msw';
import { getRoutingMock } from '@/api/messaging/routing/routing.msw';
import { getWebhooksMock } from '@/api/messaging/webhooks/webhooks.msw';
import { getKycMock as getKycReviewMock } from '@/api/kyc/kyc/kyc.msw';
import { getPaymentsMock } from '@/api/kyc/payments/payments.msw';
import { getSmppMock } from '@/api/smpp/smpp/smpp.msw';
import { getLineRequestsMock } from '@/api/support/line-requests/line-requests.msw';
import { getTicketsMock } from '@/api/support/tickets/tickets.msw';
import { adminHandlers } from './admins';
import { authHandlers } from './auth';
import { kycHandlers } from './kyc';
import { lineHandlers } from './lines';
import { messagingHandlers } from './messaging';
import { miscHandlers } from './misc';
import { providerHandlers } from './providers';
import { smppHandlers } from './smpp';
import { supportHandlers } from './support';
import { tenantHandlers } from './tenants';
import { walletHandlers } from './wallet';

/**
 * Stateful handlers (src/mocks/db.ts) first; the orval-generated faker
 * handlers answer anything they do not cover (e.g. an operation added to
 * a spec after the last `pnpm generate`... once regenerated).
 */
export const statefulHandlers = [
  ...authHandlers,
  ...adminHandlers,
  ...tenantHandlers,
  ...lineHandlers,
  ...providerHandlers,
  ...walletHandlers,
  ...miscHandlers,
  ...messagingHandlers,
  ...smppHandlers,
  ...supportHandlers,
  ...kycHandlers,
];

export const generatedHandlers = [
  ...getAuthMock(),
  ...getAdminsMock(),
  ...getTenantsMock(),
  ...getKycMock(),
  ...getApiKeysMock(),
  ...getLinesMock(),
  ...getProviderAccountsMock(),
  ...getWalletMock(),
  ...getPriceListsMock(),
  ...getTemplatesMock(),
  ...getAuditMock(),
  ...getSettingsMock(),
  ...getMessagesMock(),
  ...getInboundMock(),
  ...getComplianceMock(),
  ...getRoutingMock(),
  ...getWebhooksMock(),
  ...getSmppMock(),
  ...getTicketsMock(),
  ...getLineRequestsMock(),
  ...getKycReviewMock(),
  ...getPaymentsMock(),
];

export const handlers = [...statefulHandlers, ...generatedHandlers];
