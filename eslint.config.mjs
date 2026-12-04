import js from '@eslint/js';
import { defineConfig } from 'eslint/config';
import tseslint from 'typescript-eslint';

export default defineConfig([
  { ignores: ['internal/site/bundle/**', 'playwright-report/**', 'test-results/**'] },
  { files: ['web/**/*.ts', 'web/**/*.tsx'], extends: [js.configs.recommended, ...tseslint.configs.recommended] },
]);
