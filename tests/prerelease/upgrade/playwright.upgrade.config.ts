import { defineConfig, devices } from '@playwright/test';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';

// Each run's data folders (synthetic, disposable) go under RUN_ROOT, never /tmp. The runner
// names this run's folder once and removes earlier runs; workers inherit the name.
const RUN_ROOT = path.join(os.homedir(), 'dev/hops-upgrade-runs');
if (!process.env.HOPS_UPGRADE_RUN) {
  if (fs.existsSync(RUN_ROOT)) {
    for (const n of fs.readdirSync(RUN_ROOT)) if (n.startsWith('run-')) fs.rmSync(path.join(RUN_ROOT, n), { recursive: true, force: true });
  }
  process.env.HOPS_UPGRADE_RUN = path.join(RUN_ROOT, `run-${new Date().toISOString().replace(/[:.]/g, '-')}`);
  fs.mkdirSync(process.env.HOPS_UPGRADE_RUN, { recursive: true });
}

// The upgrade proof (upgrade.spec.ts): its own config because it starts and stops its own HOPS
// processes (old releases and the candidate) and needs no shared test server. Chromium only.
// Run: upgrade/prepare-old.sh && npm run test:upgrade   (see upgrade/README.md)
export default defineConfig({
  testDir: '.',
  testMatch: ['upgrade.spec.ts'],
  fullyParallel: false,
  workers: 1,
  retries: 0,
  reporter: 'list',
  timeout: 15 * 60_000,
  expect: { timeout: 10_000 },
  outputDir: '../test-results/upgrade',
  use: { trace: 'off', screenshot: 'off', video: 'off' },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }]
});
