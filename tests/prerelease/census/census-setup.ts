// The census's own sign-in and fixtures. It runs once before the census (its own Playwright
// project) against the harness's fresh HOPS, and saves the session to census-out/auth.json, never to
// tests/prerelease/auth.json (the main suite's), so a census can't disturb the suite.
//
// Then it seeds, through the test server's own API, what the Sample doesn't have, so the census can
// reach those states (all synthetic: .example.lan addresses, a 1×1 picture):
//   - an uploaded icon in its own category, used by a tile (the in-use and category delete questions)
//   - a second icon in that category
//   - a "Census" dashboard (/census): that tile, an "inside HOPS" tile and an "ask each time" tile,
//     an SSH script tile on the harness's paired dev helper (its run is stubbed in the browser), and
//     tiles for Recently used
//   - a folder the census serves (in the browser) as stored below its minimum, as an older HOPS left
//     it: its edit-mode warning and pop-up
// Each item's outcome is written to census-out/seed.json. A failed item
// is listed at the top of the report and the states that need it fail with its reason, never a quiet gap.

import * as fs from 'node:fs';
import { test as setup, expect, type Page } from '@playwright/test';
import { ADMIN_USERNAME, ADMIN_INITIAL_PASSWORD, ADMIN_TEST_PASSWORD } from '../constants';
import { AUTH_FILE, SEED_FILE, type Seed } from './paths';

const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==', 'base64');
const SETTINGS = { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null };

async function csrf(page: Page) {
  const c = (await page.context().cookies()).find((x) => x.name === 'hops_csrf');
  if (!c) throw new Error('no hops_csrf cookie after signing in');
  return { 'X-CSRF-Token': c.value };
}

async function ok(r: { status(): number; text(): Promise<string> }, what: string) {
  if (r.status() < 200 || r.status() >= 300) throw new Error(`${what}: HTTP ${r.status()} ${(await r.text()).slice(0, 300)}`);
}

async function importDashboard(page: Page, dash: Record<string, unknown>, what: string) {
  const doc = { format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard', config: { layoutVersion: 2, dashboards: [dash] } };
  const r = await page.request.post('/api/config/import', {
    headers: await csrf(page),
    multipart: { file: { name: 'census.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  await ok(r, what);
}

setup('census: sign in and seed the fixtures', async ({ page }) => {
  setup.setTimeout(90_000);
  // ---- sign in (the default admin, then the forced password change), as setup.ts does
  await page.goto('/settings');
  const dlg = page.getByRole('dialog', { name: 'Sign in' });
  await expect(dlg).toBeVisible({ timeout: 10_000 });
  await dlg.getByLabel('Username').fill(ADMIN_USERNAME);
  await dlg.getByLabel('Password', { exact: true }).fill(ADMIN_INITIAL_PASSWORD);
  await dlg.getByLabel('Password', { exact: true }).press('Enter');
  await expect(dlg).toHaveCount(0);
  await expect(page.getByRole('heading', { name: 'Set a new password' })).toBeVisible({ timeout: 10_000 });
  await page.fill('input#current-password', ADMIN_INITIAL_PASSWORD);
  await page.fill('input#new-password', ADMIN_TEST_PASSWORD);
  await page.fill('input#confirm-password', ADMIN_TEST_PASSWORD);
  await page.click('button:has-text("Set password")');
  await expect(page).toHaveURL(/\/settings\/dashboards$/);
  await expect(page.getByRole('heading', { name: 'Dashboards', level: 2 })).toBeVisible({ timeout: 15_000 });
  await page.waitForTimeout(500);
  await page.context().storageState({ path: AUTH_FILE });

  // ---- seed
  const seed: Seed = { items: {} };
  const step = async (name: string, fn: () => Promise<Record<string, string> | void>) => {
    try {
      seed.items[name] = { ok: true, ...(((await fn()) as Record<string, string>) ?? {}) };
    } catch (e) {
      seed.items[name] = { ok: false, error: e instanceof Error ? e.message : String(e) };
    }
  };

  let iconUrl = '';
  await step('icon-category', async () => {
    const r = await page.request.post('/api/icon-categories', { headers: await csrf(page), data: { id: 'census-icons', name: 'Census icons', icon: 'mdi:folder-outline', order: 99 } });
    await ok(r, 'create the "Census icons" category');
    return { id: 'census-icons', name: 'Census icons' };
  });
  await step('icon-in-use', async () => {
    const r = await page.request.post('/api/icons/upload', { headers: await csrf(page), multipart: { categoryId: 'census-icons', name: 'census-icon', file: { name: 'census-icon.png', mimeType: 'image/png', buffer: PNG } } });
    await ok(r, 'upload the icon "census-icon"');
    const body = await r.json();
    iconUrl = body.url;
    return { id: body.id, url: body.url, name: 'census-icon' };
  });
  await step('icon-spare', async () => {
    const r = await page.request.post('/api/icons/upload', { headers: await csrf(page), multipart: { categoryId: 'census-icons', name: 'census-spare', file: { name: 'census-spare.png', mimeType: 'image/png', buffer: PNG } } });
    await ok(r, 'upload the icon "census-spare"');
  });

  await step('discovery-category', async () => {
    const r = await page.request.post('/api/discovery/categories', { headers: await csrf(page), data: { name: 'Census lab', icon: 'mdi:server-network' } });
    await ok(r, 'create the "Census lab" detector category');
    return { name: 'Census lab' };
  });

  let helperId = '';
  await step('helper', async () => {
    const list = (await (await page.request.get('/api/helpers')).json()) as { id: string; name?: string; online: boolean }[];
    const h = list.find((x) => x.online) ?? list[0];
    if (!h) throw new Error('the harness has no HOPS helper paired (start-test-server.sh pairs a dev helper)');
    helperId = h.id;
    return { id: h.id, name: h.name ?? '' };
  });

  const tile = (id: string, name: string, x: number, extra: Record<string, unknown> = {}) => ({
    id: `census-${id}`, kind: 'tile', type: 'link', name, url: `https://census-${id}.example.lan/`, icon: 'mdi:server', openMode: 'newtab',
    size: 'medium', order: x, placement: { x: (x % 6) * 3, y: Math.floor(x / 6) * 3, w: 2, h: 2 }, ...extra
  });
  await step('dashboard', async () => {
    const children = [
      tile('icon', 'Census icon tile', 0, iconUrl ? { iconUrl, icon: undefined } : {}),
      tile('frame', 'Inside HOPS', 1, { openMode: 'iframe' }),
      tile('ask', 'Ask each time', 2, { openMode: 'popup' }),
      tile('alpha', 'Alpha', 3),
      tile('bravo', 'Bravo', 4),
      tile('charlie', 'Charlie', 5)
    ];
    if (helperId) {
      children.push({
        id: 'census-script', kind: 'tile', type: 'sshScript', name: 'Census script', computer: helperId, action: 'census-hello',
        icon: 'mdi:script-text-play-outline', size: 'medium', order: 6, signedInOnly: false, placement: { x: 0, y: 6, w: 2, h: 2 }
      } as never);
    }
    await importDashboard(page, {
      id: 'census-dash', name: 'Census', order: 1, path: '/census', revision: 1, settings: SETTINGS,
      tabs: [{ id: 'census-tab', name: 'Main', order: 0, root: { columns: 24, children } }]
    }, 'import the "Census" dashboard');
    return { id: 'census-dash', path: '/census', tab: 'census-tab' };
  });
  await step('small-folder', async () => {
    const kid = (id: string, name: string, order: number) => {
      const { placement: _p, ...rest } = tile(id, name, order);
      return rest;
    };
    await importDashboard(page, {
      id: 'census-folder-dash', name: 'Census folders', order: 2, path: '/census-folders', revision: 1, settings: SETTINGS,
      tabs: [{ id: 'census-folder-tab', name: 'Main', order: 0, root: { columns: 24, children: [{
        id: 'census-small-folder', kind: 'folder', name: 'Media', display: 'expanded', shape: 'rounded', size: 'medium', contentSize: 'medium',
        placement: { x: 0, y: 0, w: 8, h: 8 }, content: { children: [kid('in-a', 'Plex', 0), kid('in-b', 'Jelly', 1)] }
      }] } }]
    }, 'import the "Census folders" dashboard');
    return { path: '/census-folders', dashboard: 'census-folder-dash', folder: 'census-small-folder' };
  });

  fs.writeFileSync(SEED_FILE, JSON.stringify(seed, null, 2));
  // A failed item doesn't stop the census: the states that need it fail with its reason, and the
  // report lists it at the top.
  for (const [k, v] of Object.entries(seed.items)) if (!v.ok) console.error(`!! census fixture "${k}" could not be seeded: ${v.error}`);
});
