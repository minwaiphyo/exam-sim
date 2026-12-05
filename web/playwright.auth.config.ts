import { defineConfig } from '@playwright/test'
import base from './playwright.config'

// Run against the real Go API and PostgreSQL, with no mocked auth responses.
export default defineConfig({
  ...base,
  testDir: './tests/integration',
  testIgnore: [],
  workers: 1,
})
