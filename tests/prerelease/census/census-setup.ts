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
import { seedDashboard, uniquePng } from '../helpers';
import type { CategoryAddedAnswer, Item as WireItem, Link, PictureAdded } from '../../../frontend/src/lib/generated/wire';

const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==', 'base64');

async function csrf(page: Page) {
  const c = (await page.context().cookies()).find((x) => x.name === 'hops_csrf');
  if (!c) throw new Error('no hops_csrf cookie after signing in');
  return { 'X-CSRF-Token': c.value };
}

async function ok(r: { status(): number; text(): Promise<string> }, what: string) {
  if (r.status() < 200 || r.status() >= 300) throw new Error(`${what}: HTTP ${r.status()} ${(await r.text()).slice(0, 300)}`);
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

  // The pictures tables (rework 3.4): a category is added by name (and its icon's pointer) and answers its ref; an
  // upload goes into that category and answers its entry (its pointer, "yours:<id>"). The same bytes twice would be
  // one picture (no second copy), so the spare is a different picture.
  let iconRef = '';
  let categoryRef = '';
  await step('icon-category', async () => {
    const r = await page.request.post('/api/icon-categories', { headers: await csrf(page), data: { name: 'Census icons', icon: 'mdi:folder-outline' } });
    await ok(r, 'create the "Census icons" category');
    categoryRef = ((await r.json()) as CategoryAddedAnswer).ref;
    if (!categoryRef) throw new Error('create the "Census icons" category: the answer has no ref');
    return { id: categoryRef, name: 'Census icons' };
  });
  const upload = async (name: string, buffer: Buffer): Promise<PictureAdded> => {
    if (!categoryRef) throw new Error(`upload the icon "${name}": the "Census icons" category wasn't made`);
    const r = await page.request.post('/api/icons/upload', { headers: await csrf(page), multipart: { category: categoryRef, name, file: { name: `${name}.png`, mimeType: 'image/png', buffer } } });
    await ok(r, `upload the icon "${name}"`);
    const body = (await r.json()) as PictureAdded;
    if (body.reused) throw new Error(`upload the icon "${name}": HOPS used an icon already there (${body.entry.ref}), not a new one`);
    return body;
  };
  await step('icon-in-use', async () => {
    const body = await upload('census-icon', PNG);
    iconRef = body.entry.ref;
    return { id: body.entry.ref, url: body.entry.address ?? '', name: 'census-icon' };
  });
  await step('icon-spare', async () => {
    await upload('census-spare', uniquePng());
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

  // The wire form (data rework §4.1), seeded through seedDashboard: a tab's 48-column grid, a tile placed by its
  // corner (its Size its span); a folder's items are an ordered list with no placements.
  const tile = (id: string, name: string, x: number, extra: Partial<WireItem> = {}, link: Partial<Link> = {}): WireItem => ({
    id: `census-${id}`, kind: 'link', name, icon: 'mdi:server', size: 'medium', placement: { x: (x % 6) * 6, y: Math.floor(x / 6) * 6 },
    link: { url: `https://census-${id}.example.lan/`, openMode: 'newtab', statusCheck: false, ...link }, ...extra
  });
  await step('dashboard', async () => {
    const items: WireItem[] = [
      tile('icon', 'Census icon tile', 0, iconRef ? { icon: iconRef } : {}),
      tile('frame', 'Inside HOPS', 1, {}, { openMode: 'iframe' }),
      tile('ask', 'Ask each time', 2, {}, { openMode: 'popup' }),
      tile('alpha', 'Alpha', 3),
      tile('bravo', 'Bravo', 4),
      tile('charlie', 'Charlie', 5)
    ];
    if (helperId) {
      items.push({
        id: 'census-script', kind: 'script', name: 'Census script', icon: 'mdi:script-text-play-outline', size: 'medium', placement: { x: 0, y: 12 },
        script: { computer: helperId, action: 'census-hello', showOutput: true, whenClicked: 'run', signedInOnly: false }
      });
    }
    const d = await seedDashboard(page, page.context(), 'Census', '/census', [{ stopsStatusChecks: false, id: 'census-tab', name: 'Main', items }]);
    return { id: d.id, path: d.path, tab: 'census-tab' };
  });
  await step('small-folder', async () => {
    const kid = (id: string, name: string): WireItem => {
      const { placement: _p, ...rest } = tile(id, name, 0);
      return rest;
    };
    const d = await seedDashboard(page, page.context(), 'Census folders', '/census-folders', [{ stopsStatusChecks: false, id: 'census-folder-tab', name: 'Main', items: [{
      id: 'census-small-folder', kind: 'folder', name: 'Media', size: 'medium', placement: { x: 0, y: 0, w: 16, h: 16 },
      folder: { stopsStatusChecks: false, open: true, shape: 'rounded', showTitle: true, contentSize: 'medium', items: [kid('in-a', 'Plex'), kid('in-b', 'Jelly')] }
    }] }]);
    return { path: d.path, dashboard: d.id, folder: 'census-small-folder' };
  });

  fs.writeFileSync(SEED_FILE, JSON.stringify(seed, null, 2));
  // A failed item doesn't stop the census: the states that need it fail with its reason, and the
  // report lists it at the top.
  for (const [k, v] of Object.entries(seed.items)) if (!v.ok) console.error(`!! census fixture "${k}" could not be seeded: ${v.error}`);
});
