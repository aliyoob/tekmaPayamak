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
import { adminHandlers } from './admins';
import { authHandlers } from './auth';
import { lineHandlers } from './lines';
import { miscHandlers } from './misc';
import { providerHandlers } from './providers';
import { tenantHandlers } from './tenants';
import { walletHandlers } from './wallet';

/**
 * Stateful handlers (src/mocks/db.ts) first; the orval-generated faker
 * handlers answer anything they do not cover (e.g. an operation added to
 * core.yaml after the last `pnpm generate`... once regenerated).
 */
export const statefulHandlers = [
  ...authHandlers,
  ...adminHandlers,
  ...tenantHandlers,
  ...lineHandlers,
  ...providerHandlers,
  ...walletHandlers,
  ...miscHandlers,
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
];

export const handlers = [...statefulHandlers, ...generatedHandlers];
