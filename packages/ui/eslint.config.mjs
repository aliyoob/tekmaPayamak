import { defineConfig, globalIgnores } from 'eslint/config';
import nextVitals from 'eslint-config-next/core-web-vitals';
import nextTs from 'eslint-config-next/typescript';

// Same rules as the apps (React, hooks, a11y, TypeScript); the Next-only page rules do not apply to a library.
export default defineConfig([
  ...nextVitals,
  ...nextTs,
  globalIgnores(['node_modules/**']),
  {
    settings: { next: { rootDir: '.' } },
    rules: {
      '@next/next/no-html-link-for-pages': 'off',
      '@next/next/no-img-element': 'off',
      '@typescript-eslint/no-unused-vars': ['error', { argsIgnorePattern: '^_', varsIgnorePattern: '^_', destructuredArrayIgnorePattern: '^_' }],
      // Shared code never imports app code (relative imports only, no `@/`).
      'no-restricted-imports': [
        'error',
        {
          patterns: [
            { group: ['@/*'], message: '@tekma/ui uses relative imports only.' },
            { group: ['next', 'next/*'], message: '@tekma/ui is framework-agnostic: take links through LinkProvider.' },
          ],
        },
      ],
    },
  },
]);
