import { vi } from 'vitest';

/** Shared stand-ins for next/navigation (see setup.ts). */
export const mockRouter = {
  push: vi.fn(),
  replace: vi.fn(),
  back: vi.fn(),
  refresh: vi.fn(),
  prefetch: vi.fn(),
};

export const navigationState = {
  pathname: '/',
  searchParams: new URLSearchParams(),
};
