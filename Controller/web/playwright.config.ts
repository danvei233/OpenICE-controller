import { defineConfig } from '@playwright/test';

export default defineConfig({
  testDir: 'tests', workers: 1, reporter: 'list',
  expect: { timeout: 3500 },
  use: {
    baseURL: 'http://127.0.0.1:5184', viewport: { width: 1440, height: 900 },
    launchOptions: { executablePath: process.env.OPENICE_TEST_BROWSER || undefined },
  },
  webServer: { command: 'npm run dev -- --port 5184', url: 'http://127.0.0.1:5184', reuseExistingServer: false },
});
