import { test, expect, type Page, type BrowserContext, type Locator } from './fixtures';
import { getCsrfToken, flourishesDone, seedDashboard } from '../helpers';
import type { Item as WireItem } from '../../../frontend/src/lib/generated/wire';

// Task 130 (owner 2026-11-22): ONE editing bar, floating at the bottom. The usual row (Add tile … Save) is
// always there; the ticked row (the ticked items' actions) shows above it only while something is ticked, so
// the bar grows upward and the top of the dashboard stays clear. Checked at 720 (the narrowest editing width),
// 1280 and 1920 px, light and dark:
//  - no strip under the tabs, and nothing on the canvas moves when ticking starts;
//  - both rows inside the bar and the window, the count whole (never cut off), the usual row never spilling;
//  - Size ▾ opens upward and stays on screen;
//  - Tab order: the ticked row first, then the usual row;
//  - the page can scroll the bottom row clear of the taller bar.
// Screenshots ({nothing,ticked}-<width>-<theme>.png and size-menu-<width>.png) go to each test's folder under
// test-results.

let seq = 0;
const made: string[] = [];
// The wire form (data rework §4.1), as the server holds it: a tab's 48-column grid, a Medium tile 4 x 4 cells
// and placed by its corner only; a folder's items are an ordered list with no placements.
type Child = WireItem;

const kid = (id: string, name: string): Child => ({
  id, kind: 'link', name, icon: 'mdi:lan', link: { url: `https://${name.toLowerCase()}.example.lan/`, statusCheck: false }
});
const tile = (id: string, name: string, x: number, y: number): Child => ({ ...kid(id, name), placement: { x, y } });

async function importDash(page: Page, context: BrowserContext, children: (id: (s: string) => string) => Child[]) {
  const p = `ebar${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const d = await seedDashboard(page, context, `Bar ${p}`, `/${p}`,
    [{ id: id('tab'), name: 'Main', stopsStatusChecks: false, items: children(id) }]);
  made.push(d.id);
  return { path: d.path, id, dashId: d.id };
}

test.afterEach(async ({ page, context }) => {
  while (made.length) {
    const id = made.pop()!;
    const cfg = await (await page.request.get('/api/config')).json();
    const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
    expect(typeof rev, `cleanup: dashboard ${id} has a revision`).toBe('number');
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
      headers: { 'X-CSRF-Token': await getCsrfToken(context) }
    });
    expect(r.ok(), `cleanup: delete dashboard ${id}: ${r.status()} ${await r.text()}`).toBeTruthy();
  }
});

const node = (page: Page, id: string) => page.locator(`.tab-canvas [data-node-id="${id}"]`).first();
const tickBox = (page: Page, id: string) => node(page, id).locator(':scope > [data-tick-box]');
const tickedRow = (page: Page) => page.getByRole('toolbar', { name: 'Ticked items' });
const editBar = (page: Page) => page.getByRole('toolbar', { name: 'Editing' });
const box = async (l: Locator) => {
  const b = await l.boundingBox();
  if (!b) throw new Error('no box');
  return b;
};

async function tick(page: Page, id: string) {
  await node(page, id).hover();
  const t = tickBox(page, id);
  await t.click();
  await expect(t).toHaveAttribute('aria-checked', 'true');
}

/** Every rectangle of `inner` lies inside `outer` (1 px slack for rounding). */
function inside(outer: { x: number; y: number; width: number; height: number }, inner: { x: number; y: number; width: number; height: number }) {
  return inner.x >= outer.x - 1 && inner.y >= outer.y - 1 &&
    inner.x + inner.width <= outer.x + outer.width + 1 && inner.y + inner.height <= outer.y + outer.height + 1;
}

const RUNS: { width: number; theme: 'dark' | 'light' }[] = [
  { width: 720, theme: 'dark' }, { width: 720, theme: 'light' },
  { width: 1280, theme: 'dark' }, { width: 1280, theme: 'light' },
  { width: 1920, theme: 'dark' }, { width: 1920, theme: 'light' }
];

for (const { width, theme } of RUNS) {
  test(`${width} px, ${theme}: one bar at the bottom; the ticked row above the usual row, whole, with Size ▾ opening upward`, async ({ page, context }) => {
    await page.addInitScript((t) => localStorage.setItem('hops_theme', t), theme);
    await page.setViewportSize({ width, height: 800 });
    // Rows of tiles down to well below the fold, and a folder holding two tiles.
    const f = await importDash(page, context, (id) => {
      const out: Child[] = [
        { id: id('svc'), kind: 'folder', name: 'Services', placement: { x: 16, y: 0, w: 16, h: 8 },
          folder: { open: true, showTitle: true, stopsStatusChecks: false, items: [kid(id('k1'), 'Kilo'), kid(id('k2'), 'Lima')] } }
      ];
      for (let r = 0; r < 8; r++) for (let c = 0; c < 4; c++) out.push(tile(id(`t${r}${c}`), `T${r}${c}`, c * 4, r * 4));
      return out;
    });
    const errors: string[] = [];
    page.on('pageerror', (e) => errors.push(e.message));
    await page.goto(f.path);
    await expect(node(page, f.id('t00'))).toBeVisible();
    await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
    await page.locator('[aria-label="Enter edit mode"]').click();
    const bar = editBar(page);
    await expect(bar).toBeVisible();
    await flourishesDone(page);

    // Nothing ticked: no ticked row anywhere (and no strip under the tabs).
    await expect(tickedRow(page)).toHaveCount(0);
    await expect(page.locator('.selection-anchor')).toHaveCount(0);
    const vw = await page.evaluate(() => document.documentElement.clientWidth);
    const plain = await box(bar);
    expect(plain.x, 'the bar is inside the window').toBeGreaterThanOrEqual(0);
    expect(plain.x + plain.width).toBeLessThanOrEqual(vw);
    await page.screenshot({ path: test.info().outputPath(`nothing-${width}-${theme}.png`) });

    // Tick two tiles and the folder: the ticked row shows ABOVE the usual row, in the same bar.
    const before = await box(node(page, f.id('t00')));
    await tick(page, f.id('t00'));
    await tick(page, f.id('t01'));
    await tick(page, f.id('svc'));
    const row = tickedRow(page);
    await expect(row).toBeVisible();
    expect(await row.evaluate((el) => !!el.closest('[role="toolbar"][aria-label="Editing"]')), 'the ticked row is part of the editing bar').toBe(true);
    // Nothing on the canvas moved when ticking started (the old strip took no room either).
    const after = await box(node(page, f.id('t00')));
    expect(Math.abs(after.y - before.y)).toBeLessThanOrEqual(0.5);
    expect(Math.abs(after.x - before.x)).toBeLessThanOrEqual(0.5);

    const grown = await box(bar);
    const rowBox = await box(row);
    const addTile = await box(bar.getByRole('button', { name: 'Add tile' }));
    const save = await box(bar.getByRole('button', { name: /Save/ }));
    expect(grown.y + grown.height, 'the bar keeps its bottom: it grows upward').toBeCloseTo(plain.y + plain.height, 0);
    expect(grown.height).toBeGreaterThan(plain.height);
    expect(rowBox.y + rowBox.height, 'the ticked row is above the usual row').toBeLessThanOrEqual(Math.min(addTile.y, save.y));
    expect(inside(grown, rowBox), 'the ticked row is inside the bar').toBe(true);
    expect(grown.x).toBeGreaterThanOrEqual(0);
    expect(grown.x + grown.width, 'the bar never spills out of the window').toBeLessThanOrEqual(vw);
    // The bar keeps its centring (the same centre as with nothing ticked).
    expect(Math.abs(grown.x + grown.width / 2 - (plain.x + plain.width / 2))).toBeLessThanOrEqual(1);
    // The usual row spills nowhere: every one of its buttons is inside the bar.
    for (const b of await bar.locator('.controls button').all()) expect(inside(grown, await box(b)), 'a usual-row button is inside the bar').toBe(true);

    // The count says what's ticked and is whole: inside the row, not clipped by it.
    const count = row.locator('[data-ticked-count]');
    await expect(count).toBeVisible();
    const c = await box(count);
    expect(inside(rowBox, c), 'the count is whole').toBe(true);
    // The total ("3 ticked:") always shows whole; what follows may be cut with … but is said in full on hover.
    await expect(count).toHaveAttribute('title', '3 ticked: 2 tiles and Services (and the 2 tiles in it)');
    const total = count.locator('.tally-total');
    await expect(total).toHaveText('3 ticked:');
    expect(inside(c, await box(total)), 'the total is whole').toBe(true);
    expect(await total.evaluate((el) => el.scrollWidth <= el.clientWidth + 1), 'the total is not cut').toBe(true);
    if (width >= 1280) expect(await count.locator('.tally-what').evaluate((el) => el.scrollWidth <= el.clientWidth + 1), 'wide: nothing is cut').toBe(true);

    // The last button (Untick all) is reachable: either in view, or the row scrolls to it (the existing
    // sideways-scroll pattern, with an edge marker on the side that has more).
    const untick = row.getByRole('button', { name: 'Untick all (Esc)' });
    await expect(untick).toHaveCount(1);
    const fits = await row.locator('.row').evaluate((el) => el.scrollWidth <= el.clientWidth + 1);
    if (!fits) await expect(row.locator('.strip')).toHaveClass(/more-right/);
    await page.screenshot({ path: test.info().outputPath(`ticked-${width}-${theme}.png`) });

    // Size ▾ opens upward and stays on screen.
    const size = row.getByRole('button', { name: /Size/ });
    await size.scrollIntoViewIfNeeded();
    await size.click();
    const menu = page.getByRole('menu', { name: 'Size' });
    await expect(menu).toBeVisible();
    const m = await box(menu);
    const s = await box(size);
    expect(m.y + m.height, 'the menu opens above its button').toBeLessThanOrEqual(s.y + 0.5);
    expect(m.y).toBeGreaterThanOrEqual(0);
    expect(m.x).toBeGreaterThanOrEqual(0);
    expect(m.x + m.width).toBeLessThanOrEqual(vw);
    if (theme === 'dark') await page.screenshot({ path: test.info().outputPath(`size-menu-${width}.png`) });
    await page.keyboard.press('Escape');
    await expect(menu).toHaveCount(0);
    await expect(size).toBeFocused();

    // Tab order: the ticked row first (its one roving stop), then the usual row.
    const order = await page.evaluate(() => {
      const bar = document.querySelector('[role="toolbar"][aria-label="Editing"]')!;
      return [...bar.querySelectorAll<HTMLElement>('button')]
        .filter((b) => b.tabIndex >= 0 && !b.hasAttribute('disabled') && b.offsetParent !== null)
        .map((b) => (b.closest('[aria-label="Ticked items"]') ? 'ticked' : 'usual'));
    });
    expect(order[0]).toBe('ticked');
    expect(order.lastIndexOf('ticked')).toBeLessThan(order.indexOf('usual'));
    await row.getByRole('button').first().focus();
    await page.keyboard.press('Tab');
    expect(await page.evaluate(() => !!document.activeElement?.closest('.controls'))).toBe(true);

    // The bottom row can be scrolled clear of the taller bar.
    await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
    const last = await box(node(page, f.id('t73')));
    const barNow = await box(bar);
    expect(last.y + last.height, 'the bottom row clears the bar').toBeLessThanOrEqual(barNow.y);

    // Untick all (Esc) unticks everything; the bar shrinks back to its usual row.
    await untick.scrollIntoViewIfNeeded();
    await untick.click();
    await expect(tickedRow(page)).toHaveCount(0);
    await expect(tickBox(page, f.id('t00'))).toBeFocused();
    expect((await box(bar)).height).toBeCloseTo(plain.height, 0);
    expect(errors).toEqual([]);
  });
}
