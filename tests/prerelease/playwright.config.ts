import { defineConfig, devices } from '@playwright/test';
import * as path from 'node:path';
import * as os from 'node:os';

// Tests run against a fresh HOPS process started by start-test-server.sh,
// not against the LAN deploy-local instance. This keeps the real homelab
// dashboards untouched and makes the suite deterministic.
//
// The server script picks a free port and writes it to a sentinel file
// the helpers read at runtime. The webServer block below waits for
// /api/health to respond before launching tests.

const PORT = process.env.HOPS_TEST_PORT || '18080';
const BASE_URL = `http://localhost:${PORT}`;

export default defineConfig({
  testDir: '.',
  testMatch: ['**/*.spec.ts'],
  // upgrade/ is the upgrade proof with its own config (upgrade/playwright.upgrade.config.ts,
  // `npm run test:upgrade`); only its track-spike (no server of its own) runs with the suite.
  testIgnore: [/upgrade[\\/](?!track-spike\.spec\.ts$)[^\\/]+$/],
  // Serial execution — HOPS has shared SQLite state per process, and
  // parallel tests fighting over the same dashboards yield flakes that
  // are not real bugs.
  fullyParallel: false,
  workers: 1,
  retries: process.env.CI ? 1 : 0,
  reporter: process.env.CI ? [['list'], ['html', { open: 'never' }]] : 'list',
  timeout: 30_000,
  expect: { timeout: 7_000 },

  use: {
    baseURL: BASE_URL,
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
    video: 'retain-on-failure',
    ignoreHTTPSErrors: true,
    // Block PWA service-worker registration in tests. With the SW on,
    // each test inherits whatever cache earlier tests populated, which
    // hides regressions and randomly serves stale shells. The SW is
    // covered by its own dedicated specs; for general E2E, block it.
    serviceWorkers: 'block',
  },

  projects: [
    // Only ./setup.ts: census/census-setup.ts belongs to the census config (npm run census).
    { name: 'setup', testMatch: /(^|[\\/])setup\.ts$/ },
    {
      name: 'chromium',
      use: { ...devices['Desktop Chrome'], storageState: 'auth.json' },
      dependencies: ['setup'],
    },
  ],

  webServer: {
    command: './start-test-server.sh',
    url: `${BASE_URL}/api/health`,
    // start-test-server.sh may build the web pages first (about 25 s on a fast computer), so this has room for that.
    timeout: 180_000,
    reuseExistingServer: false,
    // Stopped with SIGTERM, so start-test-server.sh's clean-up runs and removes its data folder, its helper bundle
    // folder and its two info files (Playwright's own default is SIGKILL, which nothing can catch: every run left
    // them behind). SIGKILL follows only if it hasn't finished in 10 s. Proved by e2e/test-server-cleanup.spec.ts.
    gracefulShutdown: { signal: 'SIGTERM', timeout: 10_000 },
    stdout: 'pipe',
    stderr: 'pipe',
    env: {
      HOPS_TEST_PORT: PORT,
    },
  },
});
