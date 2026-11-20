// Task 93: an "Admin only" dashboard. The admin ticks Admin only in Edit dashboard › Settings. Someone not
// signed in never gets it: it isn't in the switcher (a narrow screen, where everyone has the switcher), and its
// address shows "There's no dashboard at this address, or it's for the admin only." (Sign in on a wider screen
// only). The admin still sees it, with the "Admin only" mark in the switcher and in Settings › Dashboards.
import { test, expect, type Page, type BrowserContext, type Browser } from './fixtures';
import { getCsrfToken, closeContext } from '../helpers';

const NOT_HERE = "There's no dashboard at this address, or it's for the admin only.";

let made: string | null = null;

test.afterEach(async ({ page, context }) => {
  if (!made) return;
  const id = made;
  made = null;
  const cfg = await (await page.request.get('/api/config')).json();
  const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
  expect(typeof rev, `cleanup: dashboard ${id} has a revision`).toBe('number');
  const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) }
  });
  expect(r.status(), await r.text()).toBe(200);
});

/** A small one-tab dashboard called `name`, brought in by import (as dashboard-switcher.spec does). */
async function plainDash(page: Page, context: BrowserContext, name: string) {
  const p = `ao${Date.now().toString(36)}`;
  const dash = {
    id: `${p}-dash`, name, order: 99, path: `/${p}`, revision: 1,
    settings: {
      statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null,
      editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null
    },
    tabs: [{ id: `${p}-tab`, name: 'Main', order: 0, root: { columns: 24, children: [
      { kind: 'tile', id: `${p}-a`, name: 'Secret tile', url: 'http://secret.example.lan', icon: 'mdi:home', openMode: 'newtab', size: 'medium', order: 0, placement: { x: 0, y: 0, w: 2, h: 2 } }
    ] } }]
  };
  const doc = { format: 'hops-export', schemaVersion: 3, exportType: 'single-dashboard', config: { layoutVersion: 2, dashboards: [dash] } };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'ao.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  made = dash.id;
  return { path: dash.path, id: dash.id };
}

/** A signed-out browser (no session at all) of the given width. */
async function viewer(browser: Browser, width: number): Promise<{ ctx: BrowserContext; page: Page }> {
  const ctx = await browser.newContext({
    baseURL: test.info().project.use.baseURL,
    serviceWorkers: 'block',
    storageState: { cookies: [], origins: [] },
    viewport: { width, height: 812 }
  });
  return { ctx, page: await ctx.newPage() };
}

test('an admin marks a dashboard Admin only: viewers never get it, the admin sees it with the mark', async ({ page, context, browser }) => {
  const name = `Admin only test ${Date.now().toString(36)}`;
  const d = await plainDash(page, context, name);

  // The admin ticks Admin only (Settings › Dashbo… › Edit dashboard › Settings) and saves.
  await page.goto('/settings/dashboards');
  await page.getByRole('button', { name: `Edit dashboard ${name}` }).click();
  const dialog = page.getByRole('dialog', { name: 'Edit dashboard' });
  await dialog.getByRole('tab', { name: 'Settings' }).click();
  const box = dialog.getByRole('checkbox', { name: 'Admin only' });
  await expect(box).not.toBeChecked();
  await expect(dialog.getByText('Shown only to the admin, signed in on a tablet or computer.')).toBeVisible();
  await box.check();
  await dialog.getByRole('button', { name: 'Save' }).click();
  await expect(dialog).toHaveCount(0);
  const stored = (await (await page.request.get(`/api/config/dashboard/${d.id}`)).json()).dashboard;
  expect(stored.adminOnly).toBe(true);
  // Settings › Dashboards: the mark beside its name.
  const title = page.locator('.dashboard-item .row-title', { hasText: name });
  await expect(title.locator('.badge')).toHaveText('Admin only');

  // A signed-out browser: HOPS sends nothing of it (the raw answers).
  const narrow = await viewer(browser, 375);
  try {
    for (const url of ['/api/config', '/api/config?dashboard=', `/api/config?dashboard=${d.path}`, `/api/config/dashboard/${d.id}`]) {
      const body = await (await narrow.ctx.request.get(url)).text();
      for (const secret of [name, d.id, 'secret.example.lan', 'Secret tile']) expect(body, `${url} carries ${secret}`).not.toContain(secret);
    }

    // Narrow: everyone has the switcher, and it doesn't list it.
    await narrow.page.goto('/');
    await expect(narrow.page.locator('.tab-canvas [data-node-id]').first()).toBeVisible();
    await narrow.page.getByRole('button', { name: /switch dashboard$/ }).click();
    const list = narrow.page.getByRole('menu', { name: 'Dashboards' });
    await expect(list.getByRole('menuitem').first()).toBeVisible();
    await expect(list.getByRole('menuitem', { name })).toHaveCount(0);
    await expect(list.locator('[data-admin-only]')).toHaveCount(0);
    await narrow.page.keyboard.press('Escape');

    // Its address: the one sentence, See the dashboards you can open, and no Sign in on a narrow screen.
    await narrow.page.goto(d.path);
    await expect(narrow.page.getByText(NOT_HERE)).toBeVisible();
    await expect(narrow.page.getByText('Secret tile')).toHaveCount(0);
    await expect(narrow.page.getByRole('button', { name: 'Sign in' })).toHaveCount(0);
    await narrow.page.getByRole('button', { name: 'See the dashboards you can open' }).click();
    await expect(narrow.page.locator('.tab-canvas [data-node-id]').first()).toBeVisible();
    expect(new URL(narrow.page.url()).pathname).not.toBe(d.path);
  } finally {
    await closeContext(narrow.ctx);
  }

  // A wider signed-out browser: the same page, with Sign in.
  const wide = await viewer(browser, 1280);
  try {
    await wide.page.goto(d.path);
    await expect(wide.page.getByText(NOT_HERE)).toBeVisible();
    await expect(wide.page.getByRole('button', { name: 'See the dashboards you can open' })).toBeVisible();
    await wide.page.getByRole('button', { name: 'Sign in' }).click();
    await expect(wide.page.getByRole('dialog', { name: 'Sign in' })).toBeVisible();
  } finally {
    await closeContext(wide.ctx);
  }

  // The admin still opens it, and the switcher marks it.
  await page.goto(d.path);
  await expect(page.getByText('Secret tile')).toBeVisible();
  await page.getByRole('button', { name: /switch dashboard$/ }).click();
  const item = page.getByRole('menu', { name: 'Dashboards' }).getByRole('menuitem').filter({ hasText: name });
  await expect(item.locator('.badge')).toHaveText('Admin only');
  await page.keyboard.press('Escape');
});
