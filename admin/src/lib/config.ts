import { resolveApiMode } from './api-mode';

/** mock: MSW answers /admin/v1 in the browser. real: Next proxies it to core (src/server/admin-proxy.ts). */
export const API_MODE = resolveApiMode(process.env.NEXT_PUBLIC_API_MODE, process.env.NODE_ENV);
export const IS_MOCK = API_MODE === 'mock';
export const APP_NAME = 'پنل مدیریت تکما پیامک';
