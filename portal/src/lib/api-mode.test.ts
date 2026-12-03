import { mockBuildError, resolveApiMode } from './api-mode';

describe('resolveApiMode', () => {
  it('uses the configured mode', () => {
    expect(resolveApiMode('real', 'development')).toBe('real');
    expect(resolveApiMode('mock', 'production')).toBe('mock');
  });
  it('defaults to mock in dev and tests, real in production builds', () => {
    expect(resolveApiMode(undefined, 'development')).toBe('mock');
    expect(resolveApiMode(undefined, 'test')).toBe('mock');
    expect(resolveApiMode(undefined, 'production')).toBe('real');
    expect(resolveApiMode('', 'production')).toBe('real');
  });
});

describe('mockBuildError', () => {
  it('allows real and unset builds', () => {
    expect(mockBuildError('real', undefined)).toBeNull();
    expect(mockBuildError(undefined, undefined)).toBeNull();
  });
  it('refuses a mock build unless explicitly allowed', () => {
    expect(mockBuildError('mock', undefined)).toMatch(/ALLOW_MOCK_BUILD/);
    expect(mockBuildError('mock', '1')).toBeNull();
  });
  it('refuses an unknown mode', () => {
    expect(mockBuildError('staging', undefined)).toMatch(/must be "real" or "mock"/);
  });
});
