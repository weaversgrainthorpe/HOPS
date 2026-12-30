import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, closeContext, seedDashboard } from '../helpers';
import type { Item as WireItem } from '../../../frontend/src/lib/generated/wire';

// "Recently used": an optional per-browser row of the tiles this viewer opens most, above the tabs.
// Kept in localStorage only (no accounts, nothing sent to the server). Off until turned on in
// Theme settings (or hidden again from the row's own menu). A slim one-line strip of chips; in edit
// mode it stays (dimmed, inert) so nothing below it moves.

const madeIds: string[] = [];

test.afterEach(async ({ page, context }) => {
  for (const id of madeIds.splice(0)) {
    const cfg = await (await page.request.get('/api/config')).json();
    const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
    if (rev === undefined) continue;
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
      headers: { 'X-CSRF-Token': await getCsrfToken(context) }
    });
    expect(r.ok(), `cleanup ${id}: ${r.status()}`).toBeTruthy();
  }
});

const NAMES = ['Alpha', 'Bravo', 'Charlie', 'Delta', 'Echo', 'Foxtrot'];
const urlOf = (name: string) => `http://${name.toLowerCase()}.hops-recent.test/`;

const tileNamed = (page: Page, name: string) => page.locator('[data-node-id]', { hasText: name });
const row = (page: Page) => page.locator('[data-recent-row]');
const rowNames = (page: Page) => row(page).locator('[data-recent-id] .title').allInnerTexts();

async function fakeHosts(context: BrowserContext) {
  await context.route(/hops-recent\.test/, (r) => r.fulfill({ status: 200, contentType: 'text/html', body: '<title>x</title>ok' }));
}

/** Seed one dashboard through seedDashboard, the wire form: tiles placed by their corner on the 48-column grid
 *  (3.1's 24-column cells doubled). */
async function importDash(page: Page, context: BrowserContext) {
  const p = `recent${Date.now().toString(36)}`;
  const d = await seedDashboard(page, context, `Recent ${p}`, `/${p}`, [{
    id: `${p}-tab`, name: 'Main', stopsStatusChecks: false,
    items: NAMES.map((name, i): WireItem => ({
      id: `${p}-${name.toLowerCase()}`, kind: 'link', name, icon: 'mdi:server', size: 'medium',
      placement: { x: (i % 4) * 6, y: Math.floor(i / 4) * 6 },
      link: { url: urlOf(name), openMode: 'newtab', statusCheck: false }
    }))
  }]);
  madeIds.push(d.id);
  return { path: d.path, id: d.id };
}

/** Click a tile (grid or row) and return the address its new tab opened. */
async function open(page: Page, target: ReturnType<Page['locator']>): Promise<string> {
  const popup = page.waitForEvent('popup');
  await target.click();
  const p = await popup;
  const u = p.url();
  await p.close();
  return u;
}
const openTile = (page: Page, name: string) => open(page, tileNamed(page, name).locator('button.entry'));

async function setShowRecent(page: Page, on: boolean) {
  // On a phone, Theme is in the bar's ☰ menu (Task 91).
  const menu = page.locator('.navbar').getByRole('button', { name: 'Menu', exact: true });
  if (await menu.isVisible()) {
    await menu.click();
    await page.locator('.navbar').getByRole('menuitem', { name: 'Theme' }).click();
  } else await page.getByRole('button', { name: 'Theme settings' }).click();
  const dlg = page.getByRole('dialog', { name: 'Theme settings' });
  const box = dlg.getByRole('checkbox', { name: 'Recently used' });
  if (on) await box.check();
  else await box.uncheck();
  await dlg.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(dlg).toHaveCount(0);
}

test('off by default (nothing recorded); on: shows opened tiles by frecency, opens from the row, drops deleted ones', async ({ page, context }) => {
  await fakeHosts(context);
  const f = await importDash(page, context);
  await page.goto(f.path);
  await expect(tileNamed(page, 'Alpha')).toBeVisible();
  await openTile(page, 'Delta');
  await setShowRecent(page, true);
  await expect(row(page)).toHaveCount(0); // nothing was recorded while it was off

  // A stale entry for a tile that no longer exists is silently left out.
  await page.evaluate((dashId) => {
    const raw = JSON.parse(localStorage.getItem('hops_recent_tiles') || '{"v":1,"d":{}}');
    raw.d[dashId] = [{ id: 'ghost-tile', count: 50, last: Date.now() }];
    localStorage.setItem('hops_recent_tiles', JSON.stringify(raw));
  }, f.id);

  for (const n of ['Alpha', 'Bravo', 'Charlie']) await openTile(page, n);
  await expect(row(page)).toBeVisible();
  await expect(row(page).getByRole('heading', { name: 'Recently used' })).toBeVisible();
  expect(await rowNames(page)).toEqual(['Charlie', 'Bravo', 'Alpha']);
  // Row chips are the ordinary tile in chip form: same name, same open.
  await expect(row(page).locator('button.recent-chip')).toHaveCount(3);

  expect(await open(page, row(page).locator('[data-recent-id] button.recent-chip', { hasText: 'Bravo' }))).toBe(urlOf('Bravo'));
  await expect.poll(() => rowNames(page)).toEqual(['Bravo', 'Charlie', 'Alpha']);

  // Search's Enter opens a tile too, and counts.
  await page.keyboard.press('/');
  await page.getByRole('textbox', { name: /search tiles/i }).fill('Echo');
  const pop = page.waitForEvent('popup');
  await page.keyboard.press('Enter');
  expect((await pop).url()).toBe(urlOf('Echo'));
  // Bravo (opened twice) stays first; Echo, the newest single open, comes next.
  await expect.poll(() => rowNames(page)).toEqual(['Bravo', 'Echo', 'Charlie', 'Alpha']);
});

test('Clear history empties the row; the toggle persists across reloads (Theme settings and the row menu)', async ({ page, context }) => {
  await fakeHosts(context);
  const f = await importDash(page, context);
  await page.goto(f.path);
  await setShowRecent(page, true);
  await openTile(page, 'Alpha');
  await expect(row(page)).toBeVisible();

  await page.reload();
  await expect(row(page)).toBeVisible();
  expect(await rowNames(page)).toEqual(['Alpha']);

  // The options button is drawn like the chips beside it (owner: "contrast … appalling" over a picture):
  // the chip's surface, border and height, the main text colour, and a visible name on hover.
  const opts = row(page).getByRole('button', { name: 'Recently used options' });
  await expect(opts).toHaveAttribute('title', 'Recently used options');
  const look = await page.evaluate(() => {
    const pick = (el: Element) => {
      const c = getComputedStyle(el);
      return { bg: c.backgroundColor, border: c.borderTopColor, h: (el as HTMLElement).getBoundingClientRect().height };
    };
    const btn = document.querySelector('[data-recent-row] .recent-menu-btn')!;
    const chip = document.querySelector('[data-recent-row] .recent-chip')!;
    return { btn: pick(btn), chip: pick(chip), color: getComputedStyle(btn).color, text: getComputedStyle(document.body).color, icon: btn.querySelector('svg')!.getBoundingClientRect().width };
  });
  // Its icon is drawn at full size (never squeezed by the button's padding).
  expect(look.icon).toBe(20);
  delete (look as { icon?: number }).icon;
  expect(look.btn).toEqual(look.chip);
  expect(look.btn.bg).not.toBe('rgba(0, 0, 0, 0)');
  expect(look.color).toBe(look.text);
  await opts.click();
  await page.getByRole('menuitem', { name: 'Clear history' }).click();
  // It asks first; Cancel keeps the history.
  const question = page.getByRole('dialog', { name: 'Clear the Recently used history?' });
  await question.getByRole('button', { name: 'Cancel' }).click();
  await expect(row(page)).toBeVisible();
  await opts.click();
  await page.getByRole('menuitem', { name: 'Clear history' }).click();
  await question.getByRole('button', { name: 'Clear history' }).click();
  await expect(row(page)).toHaveCount(0);
  await page.reload();
  await expect(tileNamed(page, 'Alpha')).toBeVisible();
  await expect(row(page)).toHaveCount(0);

  // Still on: a new open shows the row again. Hide it from the row's menu: stays off after reload.
  await openTile(page, 'Bravo');
  await expect(row(page)).toBeVisible();
  await row(page).getByRole('button', { name: 'Recently used options' }).click();
  await page.getByRole('menuitem', { name: 'Hide recently used' }).click();
  await expect(row(page)).toHaveCount(0);
  await page.reload();
  await expect(tileNamed(page, 'Alpha')).toBeVisible();
  await expect(row(page)).toHaveCount(0);
  await page.getByRole('button', { name: 'Theme settings' }).click();
  await expect(page.getByRole('checkbox', { name: 'Recently used' })).not.toBeChecked();
  // Theme settings' Clear history works too.
  await page.getByRole('dialog', { name: 'Theme settings' }).getByRole('button', { name: 'Clear history' }).click();
  await question.getByRole('button', { name: 'Clear history' }).click();
  await expect(question).toHaveCount(0);
  await page.keyboard.press('Escape');
  await setShowRecent(page, true);
  await expect(row(page)).toHaveCount(0);
});

async function topOf(page: Page, sel: string) {
  return page.evaluate((q) => document.querySelector(q)!.getBoundingClientRect().top, sel);
}

test('edit mode: the row stays (dimmed, inert, not in the layout) and nothing below it moves', async ({ page, context }) => {
  await fakeHosts(context);
  const f = await importDash(page, context);
  await page.goto(f.path);
  await setShowRecent(page, true);
  await openTile(page, 'Alpha');
  await expect(row(page)).toBeVisible();
  const tabSel = '[data-dashboard-tabs] [role=tab]';
  const before = { tab: await topOf(page, tabSel), rowBox: await row(page).boundingBox() };
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
  await expect(row(page)).toBeVisible();
  await expect(row(page)).toHaveAttribute('data-recent-editing', '');
  await expect(row(page).locator('[data-recent-note]')).toHaveText('Recently used — not part of the layout');
  // Its heading, tiles and menu button are faded, never the note that says why.
  const opacity = (sel: string) => row(page).evaluate((e, s) => Number(getComputedStyle(s ? e.querySelector(s)! : e).opacity), sel);
  for (const sel of ['.recent-title', '.recent-tiles', '.recent-menu-wrap']) expect(await opacity(sel), sel).toBeLessThan(0.6);
  for (const sel of ['', '[data-recent-note]']) expect(await opacity(sel), sel || 'the row').toBe(1);
  // Inert: no tab stops, and a click does not open the tile.
  expect(await row(page).evaluate((e) => e.matches('[inert]'))).toBe(true);
  await row(page).locator('button.recent-chip').click({ force: true, timeout: 1500 }).catch(() => {}); // inert: swallowed, nothing opens
  const during = { tab: await topOf(page, tabSel), rowBox: await row(page).boundingBox() };
  expect(Math.abs(during.tab - before.tab)).toBeLessThanOrEqual(1);
  expect(Math.abs(during.rowBox!.y - before.rowBox!.y)).toBeLessThanOrEqual(1);
  expect(Math.abs(during.rowBox!.height - before.rowBox!.height)).toBeLessThanOrEqual(1);
  // The canvas top (the editing canvas vs the view canvas) is where it was.
  const canvasTop = await page.evaluate(() => document.querySelector('.canvas-panel')!.getBoundingClientRect().top);
  await page.locator('[aria-label="Exit edit mode"]').click();
  await expect(page.locator('[aria-label="Enter edit mode"]')).toBeVisible();
  await expect(row(page)).toBeVisible();
  await expect(row(page)).not.toHaveAttribute('data-recent-editing', '');
  const after = { tab: await topOf(page, tabSel), canvas: await topOf(page, '.canvas-panel') };
  expect(Math.abs(after.tab - before.tab)).toBeLessThanOrEqual(1);
  expect(Math.abs(after.canvas - canvasTop)).toBeLessThanOrEqual(1);
});

for (const [w, h] of [[1920, 1000], [390, 844]]) {
  test(`${w} px: the strip is one slim line (at most 56px tall)`, async ({ page, context }) => {
    await fakeHosts(context);
    const f = await importDash(page, context);
    await page.setViewportSize({ width: w, height: h });
    await page.goto(f.path);
    await expect(tileNamed(page, 'Alpha')).toBeVisible();
    await setShowRecent(page, true);
    for (const n of NAMES) await openTile(page, n);
    await expect(row(page)).toBeVisible();
    const box = (await row(page).boundingBox())!;
    expect(box.height).toBeLessThanOrEqual(56);
    const chip = (await row(page).locator('button.recent-chip').first().boundingBox())!;
    expect(chip.height).toBeGreaterThanOrEqual(40);
  });
}

test('signed-out viewers can use it', async ({ page, context, browser }) => {
  const f = await importDash(page, context);
  const anon = await browser.newContext({ storageState: { cookies: [], origins: [] } });
  try {
    await fakeHosts(anon);
    const p = await anon.newPage();
    await p.goto(f.path);
    await expect(tileNamed(p, 'Alpha')).toBeVisible();
    await expect(p.locator('nav .logout-btn')).toHaveCount(0);
    await setShowRecent(p, true);
    await openTile(p, 'Charlie');
    await openTile(p, 'Alpha');
    expect(await rowNames(p)).toEqual(['Alpha', 'Charlie']);
    expect(await open(p, row(p).locator('button.recent-chip', { hasText: 'Charlie' }))).toBe(urlOf('Charlie'));
  } finally {
    await closeContext(anon);
  }
});

test('390 px phone: the strip scrolls sideways on one line, the page does not', async ({ page, context }) => {
  await fakeHosts(context);
  const f = await importDash(page, context);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(f.path);
  await expect(tileNamed(page, 'Alpha')).toBeVisible();
  await setShowRecent(page, true);
  for (const n of NAMES) await openTile(page, n);
  await expect(row(page)).toBeVisible();
  const geo = await page.evaluate(() => {
    const r = document.querySelector('[data-recent-row]')!.getBoundingClientRect();
    const strip = document.querySelector('[data-recent-row] ul')!;
    const tops = new Set(Array.from(strip.querySelectorAll('button.recent-chip')).map((e) => Math.round(e.getBoundingClientRect().top)));
    return {
      left: r.left, right: r.right, lines: tops.size,
      scrolls: strip.scrollWidth > strip.clientWidth, page: document.documentElement.scrollWidth
    };
  });
  expect(geo.left).toBeGreaterThanOrEqual(0);
  expect(geo.right).toBeLessThanOrEqual(390);
  expect(geo.lines).toBe(1);
  expect(geo.scrolls).toBe(true);
  expect(geo.page).toBeLessThanOrEqual(390);
});
