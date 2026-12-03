import { resolveApiMode } from './api-mode';

/** mock: MSW answers /portal/v1 in the browser. real: Next proxies it to the Portal API (src/server/portal-proxy.ts). */
export const API_MODE = resolveApiMode(process.env.NEXT_PUBLIC_API_MODE, process.env.NODE_ENV);
export const IS_MOCK = API_MODE === 'mock';
/** `next dev` (either mode): dev-only helpers such as the SMS code peek are allowed. */
export const IS_DEV = process.env.NODE_ENV === 'development';
export const APP_NAME = 'تکما پیامک';
