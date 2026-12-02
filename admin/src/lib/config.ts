/** mock (default): MSW answers /admin/v1 in the browser. real: Next proxies it to core (next.config.ts). */
export const API_MODE: 'mock' | 'real' = process.env.NEXT_PUBLIC_API_MODE === 'real' ? 'real' : 'mock';
export const IS_MOCK = API_MODE === 'mock';
export const APP_NAME = 'پنل مدیریت تکما پیامک';
