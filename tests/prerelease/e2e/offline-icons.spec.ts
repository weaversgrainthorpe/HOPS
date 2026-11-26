import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken } from '../helpers';
import { HOPS_ICON_ROUTE, parseHopsIconRequest, refuseOutsideHops } from './outsideHops';

// TENETS 3 and 10, Ruling R1 (Task 171): every icon HOPS draws comes from HOPS itself, so the UI
// draws every built-in set with no internet. HOPS's own screens' icons are in the page (the offline
// bundle, scripts/generate-icon-bundle.mjs); every other built-in icon (Material Design, Simple Icons,
// Font Awesome) is sent by HOPS (GET /api/icons/iconify/<prefix>.json). These tests refuse every
// request that leaves HOPS, and fail on any attempt.

test('UI icons render with every address outside HOPS refused (no internet)', async ({ page }, testInfo) => {
  const outside = await refuseOutsideHops(page, String(testInfo.project.use.baseURL));

  await page.goto('/settings/global');
  await expect(page.getByRole('heading', { name: 'Global settings', level: 2 })).toBeVisible();

  // @iconify/svelte renders each icon as an inline <svg>. The logo is an <img>, not inline svg, so
  // inline <svg> count ≈ icons drawn.
  await expect.poll(() => page.locator('svg').count(), { timeout: 5_000 }).toBeGreaterThan(5);

  // Every Settings sidebar item (Backups=mdi:backup-restore, Discovery=mdi:radar, …), the
  // section pages' buttons and the navbar gear (mdi:cog) must each have drawn their icon.
  const side = page.getByRole('navigation', { name: 'Settings sections' });
  // The section items only (sub-lists under Global settings / Discovery have no icons and
  // are .sub-item, not .side-item).
  // Eleven sections (Dashboards, Icons, Backgrounds, Global settings, Discovery, HOPS helpers,
  // Backups, Database (its own page since Task 172), Logs, Password, Factory reset) and Sign out.
  const items = side.locator('.side-item');
  await expect(items).toHaveCount(12);
  for (let i = 0; i < 12; i++) {
    await expect(items.nth(i).locator('svg')).toBeVisible();
  }
  for (const [item, button] of [['Icons', 'Upload icons'], ['Backups', 'Create backup'], ['Database', 'Check database'], ['Logs', 'Refresh'], ['Password', 'Change password'], ['Factory reset', 'Factory reset']]) {
    await side.getByRole('link', { name: item, exact: true }).click();
    await expect(page.getByRole('button', { name: button }).locator('svg')).toBeVisible();
  }
  await expect(page.getByRole('link', { name: "Settings (you're signed in)", exact: true }).locator('svg')).toBeVisible();

  expect(outside, `requests left HOPS: ${outside.join(', ')}`).toEqual([]);
});

// One icon of every built-in set that is NOT in the page's own bundle, so each must be sent by HOPS.
const EVERY_SET = [
  { key: 'mdi', icon: 'mdi:test-tube' },
  { key: 'si', icon: 'simple-icons:forgejo' },
  { key: 'fas', icon: 'fa6-solid:gauge-high' },
  { key: 'far', icon: 'fa6-regular:file-lines' },
  { key: 'fab', icon: 'fa6-brands:github' },
] as const;

let made = '';

/** A dashboard with a tile per set (plus one drawing HOPS's generic icon, to compare with). */
async function seedEverySet(page: Page, context: BrowserContext): Promise<{ path: string; tileId: (k: string) => string }> {
  const p = `t171o${Date.now().toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const tiles = [...EVERY_SET, { key: 'generic', icon: 'mdi:application' }].map((t, i) => ({
    id: id(t.key), kind: 'tile', type: 'link', name: `Tile ${t.key}`, url: `https://${t.key}.example.lan/`, icon: t.icon,
    openMode: 'newtab', size: 'medium', order: i, placement: { x: (i % 6) * 2, y: Math.floor(i / 6) * 2, w: 2, h: 2 },
  }));
  const dash = {
    id: id('dash'), name: `Every set ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
    tabs: [{ id: id('tab'), name: 'Main', order: 0, root: { columns: 24, children: tiles } }],
  };
  const doc = { format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard', config: { layoutVersion: 2, dashboards: [dash] } };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'every-set.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } },
  });
  expect(r.status(), await r.text()).toBe(200);
  made = id('dash');
  return { path: `/${p}`, tileId: id };
}

test.afterEach(async ({ page, context }) => {
  if (!made) return;
  const id = made;
  made = '';
  const cfg = await (await page.request.get('/api/config')).json();
  const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
  const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
  });
  expect(r.ok(), await r.text()).toBe(true);
});

test('every built-in set draws on a dashboard with no internet: Material Design, Simple Icons and Font Awesome, sent by HOPS', async ({ page, context }, testInfo) => {
  const outside = await refuseOutsideHops(page, String(testInfo.project.use.baseURL));
  const asked: string[] = [];
  await page.route(HOPS_ICON_ROUTE, (route) => {
    const r = parseHopsIconRequest(route.request().url());
    for (const n of r.names) asked.push(`${r.prefix}:${n}`);
    return route.continue();
  });
  const { path, tileId } = await seedEverySet(page, context);
  await page.goto(path);
  const svgOf = (k: string) => page.locator(`[data-node-id="${tileId(k)}"] svg`).first();
  await expect(svgOf('generic')).toBeVisible();
  const generic = await svgOf('generic').innerHTML();
  for (const t of EVERY_SET) {
    await expect(svgOf(t.key), `${t.icon} drew`).toBeVisible({ timeout: 10_000 });
    // Its own picture, not the generic stand-in.
    expect(await svgOf(t.key).innerHTML(), `${t.icon} is its own picture`).not.toBe(generic);
    expect(asked, `${t.icon} was asked of HOPS`).toContain(t.icon);
  }
  expect(outside, `requests left HOPS: ${outside.join(', ')}`).toEqual([]);
});

test("HOPS's icon address failing: each tile draws HOPS's generic icon, never a blank or a broken picture", async ({ page, context }, testInfo) => {
  const outside = await refuseOutsideHops(page, String(testInfo.project.use.baseURL));
  await page.route(HOPS_ICON_ROUTE, (route) => route.fulfill({ status: 500, contentType: 'application/json', body: '{"error":"boom"}' }));
  const { path, tileId } = await seedEverySet(page, context);
  await page.goto(path);
  const svgOf = (k: string) => page.locator(`[data-node-id="${tileId(k)}"] svg`).first();
  await expect(svgOf('generic')).toBeVisible();
  const generic = await svgOf('generic').innerHTML();
  for (const t of EVERY_SET) {
    await expect(svgOf(t.key), `${t.icon} shows something`).toBeVisible({ timeout: 10_000 });
    await expect.poll(() => svgOf(t.key).innerHTML(), { message: `${t.icon} shows the generic icon` }).toBe(generic);
  }
  expect(outside, `requests left HOPS: ${outside.join(', ')}`).toEqual([]);
});
