'use strict';
// Parcours navigateur contre le vrai serveur Go (harnais graphdev) et une base fictive neuve.
const path = require('node:path');
const { defineConfig, devices } = require('@playwright/test');

const port = Number(process.env.WEB_E2E_PORT || 13111);
const runtime = path.resolve(__dirname, '.e2e');
process.env.WEB_E2E_PORT = String(port);
process.env.WEB_E2E_METADATA = path.join(runtime, 'server.json');
process.env.WEB_E2E_STATE = path.join(runtime, 'state.json');

module.exports = defineConfig({
  testDir: 'web-tests/e2e',
  testMatch: '**/*.spec.cjs',
  // Une seule base partagée : les tests qui écrivent créent leurs propres données.
  workers: 1,
  fullyParallel: false,
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 1 : 0,
  timeout: 20_000,
  expect: { timeout: 7_000 },
  reporter: process.env.CI ? [['list'], ['html', { open: 'never' }]] : 'list',
  globalSetup: require.resolve('./web-tests/e2e/global-setup.cjs'),
  use: {
    baseURL: `http://127.0.0.1:${port}`,
    storageState: process.env.WEB_E2E_STATE,
    locale: 'fr-FR',
    timezoneId: 'Europe/Paris',
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
  },
  projects: [
    { name: 'desktop', use: { ...devices['Desktop Chrome'], viewport: { width: 1440, height: 900 } } },
    { name: 'mobile', grep: /@mobile/, use: { ...devices['Pixel 7'] } },
  ],
  webServer: {
    command: 'web-tests/e2e/server.sh',
    url: `http://127.0.0.1:${port}/health/ready`,
    timeout: 180_000,
    reuseExistingServer: false,
    stdout: 'ignore',
    stderr: 'pipe',
  },
});
