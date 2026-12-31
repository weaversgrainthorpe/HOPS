import { test, expect, type BrowserContext } from './fixtures';
import { hopsCommand } from '../hops-bin';
import { getCsrfToken, closeContext, saveDashboard, seedSettings } from '../helpers';
import type { WireConfig } from '../../../frontend/src/lib/generated/wire';
import { ADMIN_INITIAL_PASSWORD, ADMIN_TEST_PASSWORD } from '../constants';
import { spawn, type ChildProcess } from 'node:child_process';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';

// The server goes away: the next page opened shows the app with its offline banner, from the
// service worker's own copy, and picks up by itself when the server is back. This stops a real HOPS
// instead of using setOffline: that emulation does not hold for a service worker's fetches, which
// reach the server after the first one, and it also sets navigator.onLine, which hides whether the
// app itself noticed.

const PORT = String(Number(process.env.HOPS_TEST_PORT || '18080') + 12);
const BASE = `http://localhost:${PORT}`;
// The heartbeat is every 30 s, so that is how long the app may take to notice the server is back.
const RECOVERY = { timeout: 40_000 };

test.describe.configure({ timeout: 120_000 });

let dataDir = '';
let child: ChildProcess | null = null;

async function startServer() {
  child = spawn(...hopsCommand(dataDir), { stdio: 'ignore' });
  const deadline = Date.now() + 20_000;
  for (;;) {
    try {
      if ((await fetch(`${BASE}/api/health`)).ok) return;
    } catch { /* not up yet */ }
    if (Date.now() > deadline) throw new Error('the offline-test HOPS did not start');
    await new Promise((r) => setTimeout(r, 200));
  }
}

function stopServer() {
  child?.kill('SIGKILL');
  child = null;
}

test.beforeEach(async () => {
  dataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'hops-offline-'));
  seedSettings(path.join(dataDir, 'hops.db'), { 'server.port': PORT });
  await startServer();
});

test.afterEach(() => {
  stopServer();
  fs.rmSync(dataDir, { recursive: true, force: true });
});

async function signIn(context: BrowserContext) {
  const post = (url: string, data: object, headers = {}) => context.request.post(url, { data, headers });
  expect((await post('/api/auth/login', { password: ADMIN_INITIAL_PASSWORD })).ok()).toBeTruthy();
  const changed = await post('/api/auth/change-password',
    { oldPassword: ADMIN_INITIAL_PASSWORD, newPassword: ADMIN_TEST_PASSWORD },
    { 'X-CSRF-Token': await getCsrfToken(context) });
  expect(changed.ok(), await changed.text()).toBeTruthy();
}

/** Renames the first dashboard the way the editor saves it (helpers' saveDashboard: the current form). */
async function rename(context: BrowserContext, name: string) {
  const cfg = (await (await context.request.get('/api/config')).json()) as WireConfig;
  await saveDashboard(await context.newPage(), context, cfg.dashboards[0].id, { name });
}

const newContext = (browser: import('@playwright/test').Browser, serviceWorkers: 'allow' | 'block' = 'allow') =>
  browser.newContext({ baseURL: BASE, serviceWorkers, storageState: { cookies: [], origins: [] } });

/** Open `url` until the worker controls the page: the first load isn't kept, the reload is. */
async function underWorker(page: import('@playwright/test').Page, url: string) {
  await page.goto(url);
  await page.evaluate(() => navigator.serviceWorker.ready);
  await expect.poll(() => page.evaluate(() => !!navigator.serviceWorker.controller)).toBe(true);
  await page.reload();
}

test('a page opened with the server down shows the app and the banner, then updates by itself', async ({ browser }) => {
  const ctx = await newContext(browser);
  const admin = await newContext(browser, 'block');
  try {
    const page = await ctx.newPage();
    await underWorker(page, '/sample-3-2');
    const firstTile = page.getByRole('button', { name: /^Open / }).first();
    await expect(firstTile).toBeVisible();
    const offline = page.getByRole('status').filter({ hasText: "Can't reach the HOPS server" });
    const savedCopy = page.getByRole('status').filter({ hasText: 'saved copy' });
    await expect(offline).toHaveCount(0);
    const tileName = await firstTile.getAttribute('aria-label');

    // Changed somewhere else: this browser's kept copy is now out of date.
    await signIn(admin);
    await rename(admin, 'Renamed while away');

    stopServer();

    // A query string no one has opened: the browser's own cache can't answer, only the worker can.
    const res = await page.goto('/sample-3-2?first-offline-page');
    expect(res?.status()).toBe(200);
    await expect(offline).toBeVisible();
    await expect(page.getByRole('button', { name: "Can't reach HOPS" })).toBeVisible();
    await expect(page.getByRole('button', { name: tileName! }).first()).toBeVisible();
    await expect(page.getByText('Renamed while away')).toHaveCount(0);

    await startServer();

    // No reload here: the page notices, reads again, and only then drops the warning.
    await expect(page.getByText('Renamed while away').first()).toBeVisible(RECOVERY);
    await expect(offline).toHaveCount(0);
    await expect(savedCopy).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Connected to HOPS' })).toBeVisible(RECOVERY);
  } finally {
    await closeContext(ctx);
    await closeContext(admin);
  }
});

test('after one visit, About HOPS says ready only once the dashboards are kept, and they open with the server down', async ({ browser }) => {
  const ctx = await newContext(browser);
  try {
    const page = await ctx.newPage();
    await page.goto('/sample-3-2');
    await page.getByRole('button', { name: 'About HOPS' }).click();
    await expect(page.getByTestId('offline-copy')).toContainText('ready. If the HOPS server is down, this browser can still open your dashboards.');
    // At once, with no wait: what "ready" promises must already hold.
    expect(await page.evaluate(async () => !!(await caches.match('/api/config')))).toBe(true);
    await page.close();

    stopServer();

    const later = await ctx.newPage();
    await later.goto('/sample-3-2');
    await expect(later.getByRole('status').filter({ hasText: "Can't reach the HOPS server" })).toBeVisible();
    await expect(later.getByRole('button', { name: /^Open / }).first()).toBeVisible();
  } finally {
    await closeContext(ctx);
  }
});

test("a signed-in admin opening Settings with the server down isn't asked to sign in", async ({ browser }) => {
  const ctx = await newContext(browser);
  try {
    await signIn(ctx);
    const page = await ctx.newPage();
    await underWorker(page, '/settings/global');
    const sections = page.getByRole('navigation', { name: 'Settings sections' });
    await expect(sections).toBeVisible();

    stopServer();

    await page.goto('/settings/global?first-offline-page');
    await expect(page.getByRole('alert').filter({ hasText: "Can't reach the HOPS server" })).toBeVisible();
    await expect(page.getByRole('dialog', { name: 'Sign in' })).toHaveCount(0);
    await expect(sections).toHaveCount(0);
    // One notice, one Retry: not the general banner and Settings' own as well.
    await expect(page.getByRole('status').filter({ hasText: "Can't reach the HOPS server" })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Retry' })).toHaveCount(1);

    await startServer();

    await expect(sections).toBeVisible(RECOVERY);
    await expect(page.getByRole('heading', { name: 'Global settings', level: 2 })).toBeVisible();
    await expect(page.getByRole('dialog', { name: 'Sign in' })).toHaveCount(0);
  } finally {
    await closeContext(ctx);
  }
});

test('signed out with the server up, Settings still asks for the password', async ({ browser }) => {
  const ctx = await newContext(browser);
  try {
    const page = await ctx.newPage();
    await page.goto('/settings/global');
    await expect(page.getByRole('dialog', { name: 'Sign in' })).toBeVisible();
  } finally {
    await closeContext(ctx);
  }
});

test("the sign-in check fails with the server reached: its words, and a way to sign in", async ({ browser }) => {
  const ctx = await newContext(browser, 'block');
  try {
    const page = await ctx.newPage();
    await page.route('**/api/auth/check', (route) =>
      route.fulfill({ status: 500, contentType: 'application/json', body: JSON.stringify({ error: 'Could not issue a CSRF token.' }) }));
    await page.goto('/settings/global');
    const notice = page.getByRole('alert').filter({ hasText: 'Could not issue a CSRF token.' });
    await expect(notice).toBeVisible();
    await expect(notice).not.toContainText('reach');

    await notice.getByRole('button', { name: 'Sign in' }).click();
    const dialog = page.getByRole('dialog', { name: 'Sign in' });
    await dialog.getByLabel('Password', { exact: true }).fill(ADMIN_INITIAL_PASSWORD);
    await dialog.getByLabel('Password', { exact: true }).press('Enter');
    await expect(page.getByRole('heading', { name: 'Set a new password' })).toBeVisible();
  } finally {
    await closeContext(ctx);
  }
});

test("Add to HOPS opened with the server down shows one notice, not the general banner as well", async ({ browser }) => {
  const ctx = await newContext(browser);
  try {
    const page = await ctx.newPage();
    await underWorker(page, '/add?url=https%3A%2F%2Fexample.lan%2F&title=Example');
    await expect(page.getByRole('heading', { name: 'Add to HOPS' })).toBeVisible();

    stopServer();

    await page.goto('/add?url=https%3A%2F%2Fexample.lan%2F&title=Example&first-offline-page');
    await expect(page.getByRole('alert').filter({ hasText: "Can't reach the HOPS server" })).toBeVisible();
    // Long enough for the app to notice it is offline: the banner would be up by then.
    await expect(page.getByRole('button', { name: "Can't reach HOPS" })).toBeVisible({ timeout: 15_000 });
    await expect(page.getByRole('status').filter({ hasText: "Can't reach the HOPS server" })).toHaveCount(0);
  } finally {
    await closeContext(ctx);
  }
});

test("Add to HOPS with the server out of reach says so, and Retry carries on", async ({ browser }) => {
  const ctx = await newContext(browser, 'block');
  try {
    const page = await ctx.newPage();
    await page.route('**/api/auth/check', (route) => route.abort());
    await page.goto('/add?url=https%3A%2F%2Fexample.lan%2F&title=Example');
    const notice = page.getByRole('alert').filter({ hasText: "Can't reach the HOPS server" });
    await expect(notice).toBeVisible();
    await expect(page.getByRole('dialog', { name: 'Sign in' })).toHaveCount(0);

    await page.unroute('**/api/auth/check');
    await notice.getByRole('button', { name: 'Retry' }).click();
    await expect(notice).toHaveCount(0);
    await expect(page.getByRole('dialog', { name: 'Sign in' })).toBeVisible();
  } finally {
    await closeContext(ctx);
  }
});
