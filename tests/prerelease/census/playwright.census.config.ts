import { defineConfig, devices } from '@playwright/test';
import { AUTH_FILE } from './paths';

// The screen census (Task 79): visits every state in census/states.ts at two sizes in a dark and a
// light theme, measures every element by role and writes a report and a screenshot gallery to
// tests/prerelease/census-out/ (gitignored). Test tooling only: never part of the product.
//
// It runs ONLY against the harness's own HOPS (start-test-server.sh: a fresh, disposable data
// folder on 127.0.0.1 with the seeded Sample), never the dev box, prod or any other host. Its own port
// (18090) and its own signed-in session (census-out/auth.json, written by census-setup.ts, which also
// seeds the census fixtures) keep it apart from the main suite (18080, tests/prerelease/auth.json). Every request to any other host is refused in
// the browser (census.census.ts) and counted in the report.
//
// Run: cd tests/prerelease && npm run census   (see CONTRIBUTING.md, "Screen census")

const PORT = process.env.HOPS_TEST_PORT || '18090';
const BASE_URL = `http://localhost:${PORT}`;

export default defineConfig({
  testDir: '..',
  // The census file is named *.census.ts so the main suite (testMatch **/*.spec.ts) never runs it.
  testMatch: ['census/census.census.ts', 'census/census-setup.ts'],
  fullyParallel: false,
  workers: 1,
  retries: 0,
  reporter: [['list']],
  // One test is one state in one theme, at both sizes.
  timeout: 90_000,
  expect: { timeout: 5_000 },
  outputDir: '../test-results/census',
  globalSetup: './globalSetup.ts',
  globalTeardown: './globalTeardown.ts',
  use: {
    baseURL: BASE_URL,
    actionTimeout: 5_000,
    navigationTimeout: 15_000,
    trace: 'off',
    screenshot: 'off',
    video: 'off',
    serviceWorkers: 'block'
  },
  projects: [
    { name: 'census-setup', testMatch: /census[\\/]census-setup\.ts$/ },
    {
      name: 'census',
      testMatch: /census\.census\.ts$/,
      use: { ...devices['Desktop Chrome'], storageState: AUTH_FILE },
      dependencies: ['census-setup']
    }
  ],
  webServer: {
    command: './start-test-server.sh',
    cwd: '..',
    url: `${BASE_URL}/api/health`,
    timeout: 120_000,
    reuseExistingServer: false,
    // SIGTERM, so start-test-server.sh removes what it made (as playwright.config.ts; SIGKILL only after 10 s).
    gracefulShutdown: { signal: 'SIGTERM', timeout: 10_000 },
    stdout: 'pipe',
    stderr: 'pipe',
    env: { HOPS_TEST_PORT: PORT }
  }
});
