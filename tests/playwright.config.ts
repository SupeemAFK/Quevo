import { defineConfig, devices } from '@playwright/test'

export default defineConfig({
  testDir: './e2e',
  fullyParallel: true,
  reporter: 'list',
  globalSetup: './global-setup.ts',
  use: {
    baseURL: 'http://127.0.0.1:3000',
    trace: 'retain-on-failure',
  },
  projects: [
    {
      name: 'chromium',
      testIgnore: /manager-catalog\.spec\.ts/,
      use: { ...devices['Desktop Chrome'] },
    },
    {
      // The catalog spec changes services the customer flows rely on, so it
      // runs after the read-only browsing specs finish.
      name: 'catalog',
      testMatch: /manager-catalog\.spec\.ts/,
      dependencies: ['chromium'],
      use: { ...devices['Desktop Chrome'] },
    },
  ],
})
