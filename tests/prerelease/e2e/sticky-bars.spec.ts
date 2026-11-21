import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, setSetting, flourishesDone } from '../helpers';
import * as path from 'node:path';

// "Keep the tabs and Recently used at the top while scrolling" (Settings › Global settings › Look &
// motion, On by default; Task 64). On: the tab bar stays under the navbar while a long dashboard
// scrolls, and Recently used stays above it only on a screen 700 px tall or more. Off: both scroll
// away, as before. A Locate never leaves its tile under the bars, and in edit mode a tile dragged up
// to just under the bars scrolls the page. In a REAL browser (sticky layout, scrolling, dragging).
// Synthetic dashboards only, deleted afterwards; the setting is put back. HOPS_SHOTS_DIR (test tooling
// only) saves the stuck screenshots for review.

const KEY = 'display.sticky_bars';
const SHOTS = process.env.HOPS_SHOTS_DIR;
let seq = 0;
let made: string | null = null;

interface Fixture {
  path: string;
  dashId: string;
  id: (s: string) => string;
}

/** A tall dashboard: 40 rows of three tiles on the first of two tabs. */
async function importTall(page: Page, context: BrowserContext): Promise<Fixture> {
  const p = `stk${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const children: unknown[] = [];
  let order = 0;
  for (let row = 0; row < 40; row++) {
    for (let col = 0; col < 3; col++) {
      children.push({
        id: id(`r${row}c${col}`), kind: 'tile', type: 'link', name: `Tile ${row}x${col} ${p}`, url: `https://r${row}c${col}.example.lan/`,
        icon: 'mdi:lan', openMode: 'newtab', size: 'medium', order: order++, placement: { x: col * 2, y: row * 2, w: 2, h: 2 }
      });
    }
  }
  const dash = {
    id: id('dash'), name: `Sticky ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
    tabs: [
      { id: id('long'), name: 'Long', order: 0, root: { columns: 24, children } },
      { id: id('other'), name: 'Other', order: 1, root: { columns: 24, children: [] } }
    ]
  };
  const doc = {
    format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard',
    config: { layoutVersion: 2, dashboards: [dash] }
  };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'sticky.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  made = dash.id;
  return { path: `/${p}`, dashId: dash.id, id };
}

/** Recently used on in this browser, with two of the dashboard's tiles in it (as if opened). */
async function seedRecent(context: BrowserContext, f: Fixture) {
  const tiles = [f.id('r0c0'), f.id('r1c1')];
  await context.addInitScript(
    ({ dashId, tiles }) => {
      localStorage.setItem('hops_recent_on', 'on');
      localStorage.setItem('hops_recent_tiles', JSON.stringify({ v: 1, d: { [dashId]: tiles.map((id) => ({ id, count: 3, last: Date.now() })) } }));
    },
    { dashId: f.dashId, tiles }
  );
}

test.afterEach(async ({ page, context }) => {
  await setSetting(page, KEY, 'true'); // the default: later specs share this server
  if (!made) return;
  const id = made;
  made = null;
  const cfg = await (await page.request.get('/api/config')).json();
  const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
  expect(typeof rev, `cleanup: dashboard ${id} has a revision`).toBe('number');
  const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) }
  });
  expect(r.ok(), `cleanup: ${r.status()} ${await r.text()}`).toBeTruthy();
});

const frames = (page: Page) => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));

interface Boxes {
  navBottom: number;
  recent: { top: number; bottom: number } | null;
  tabs: { top: number; bottom: number };
  recentStuck: boolean;
  tabsStuck: boolean;
}

async function boxes(page: Page): Promise<Boxes> {
  await frames(page);
  return page.evaluate(() => {
    const box = (sel: string) => {
      const el = document.querySelector(sel);
      if (!el) return null;
      const r = el.getBoundingClientRect();
      return { top: r.top, bottom: r.bottom };
    };
    return {
      navBottom: document.querySelector('nav.navbar')!.getBoundingClientRect().bottom,
      recent: box('[data-recent-row]'),
      tabs: box('.dashboard-header')!,
      recentStuck: !!document.querySelector('.recent-band.stuck'),
      tabsStuck: !!document.querySelector('.dashboard-header.stuck')
    };
  });
}

async function open(page: Page, f: Fixture) {
  await page.goto(f.path);
  await expect(page.locator(`[data-node-id="${f.id('r39c2')}"]`)).toBeAttached();
  await expect(page.locator('[data-recent-row]')).toBeVisible();
  await flourishesDone(page);
}

async function scrollTo(page: Page, y: number) {
  await page.evaluate((y) => window.scrollTo(0, y), y);
  await frames(page);
}

for (const vp of [
  { label: '1920x1080', size: { width: 1920, height: 1080 }, tall: true },
  { label: '375x667', size: { width: 375, height: 667 }, tall: false }
]) {
  test.describe(`the tabs kept at the top (${vp.label})`, () => {
    test.use({ viewport: vp.size });

    test(`on: scrolled down, the tabs stay; Recently used stays ${vp.tall ? 'too' : 'only on a tall screen, so not here'}`, async ({ page, context }) => {
      const f = await importTall(page, context);
      await seedRecent(context, f);
      await setSetting(page, KEY, 'false');
      await open(page, f);
      const offTop = await boxes(page);
      await setSetting(page, KEY, 'true');
      await open(page, f);
      // At the top of the page nothing differs from the setting off: no stuck look, nothing moved.
      const atTop = await boxes(page);
      expect(atTop.tabsStuck || atTop.recentStuck, 'not stuck at the top of the page').toBe(false);
      expect(Math.abs(atTop.tabs.top - offTop.tabs.top)).toBeLessThanOrEqual(1);
      expect(Math.abs(atTop.recent!.top - offTop.recent!.top)).toBeLessThanOrEqual(1);

      await scrollTo(page, 2000);
      expect(await page.evaluate(() => window.scrollY)).toBeGreaterThan(1000);
      const b = await boxes(page);
      expect(b.tabsStuck, 'the tab bar is stuck').toBe(true);
      if (vp.tall) {
        expect(b.recentStuck, 'Recently used is stuck').toBe(true);
        expect(Math.abs(b.recent!.top - b.navBottom), 'Recently used sits right under the navbar').toBeLessThanOrEqual(10);
        expect(b.tabs.top, 'the tabs sit under Recently used').toBeGreaterThanOrEqual(b.recent!.bottom - 1);
        expect(b.tabs.top - b.recent!.bottom).toBeLessThanOrEqual(2);
      } else {
        expect(b.recentStuck).toBe(false);
        expect(b.recent!.bottom, 'Recently used scrolled away').toBeLessThanOrEqual(b.navBottom);
        expect(Math.abs(b.tabs.top - b.navBottom), 'the tabs sit right under the navbar').toBeLessThanOrEqual(1);
      }
      await expect(page.getByRole('tab', { name: 'Switch to Other tab' })).toBeVisible();
      // The theme background behind the stuck tabs, so no tile shows through.
      const bg = await page.evaluate(() => getComputedStyle(document.querySelector('.dashboard-header')!).backgroundColor);
      expect(bg, 'a solid background').toMatch(/^rgb\(/);
      if (SHOTS) await page.screenshot({ path: path.join(SHOTS, `task-64-${vp.label}-stuck.png`) });
      // The tabs work while stuck.
      await page.getByRole('tab', { name: 'Switch to Other tab' }).click();
      await expect(page.getByRole('tab', { name: 'Switch to Other tab' })).toHaveAttribute('aria-selected', 'true');
    });

    test('the Recently used "…" menu opens over the tabs and its items take the click, at the top and scrolled', async ({ page, context }) => {
      const f = await importTall(page, context);
      await seedRecent(context, f); // on again at every load
      const row = page.locator('[data-recent-row]');
      for (const y of [0, 2000]) {
        await open(page, f);
        await scrollTo(page, y);
        await row.getByRole('button', { name: 'Recently used options' }).click();
        const hide = page.getByRole('menuitem', { name: 'Hide recently used' });
        await expect(hide).toBeVisible();
        if (SHOTS && vp.tall && y > 0) await page.screenshot({ path: path.join(SHOTS, `task-64-${vp.label}-stuck-menu.png`) });
        if (SHOTS && !vp.tall && y === 0) await page.screenshot({ path: path.join(SHOTS, `task-64-${vp.label}-menu.png`) });
        // Playwright's actionability check fails if the tab bar would take the click.
        await hide.click();
        await expect(row).toHaveCount(0);
        if (y > 0 && vp.tall) {
          // Hidden while stuck (a tall screen: on a short one the row scrolled away, so the click
          // scrolled it back into view first): the tabs close up under the navbar, with no gap left by the row.
          const b = await boxes(page);
          expect(b.tabsStuck).toBe(true);
          expect(Math.abs(b.tabs.top - b.navBottom), `the tabs sit right under the navbar (${b.tabs.top} vs ${b.navBottom})`).toBeLessThanOrEqual(1);
          const stuck = await page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue('--stuck-bars').trim());
          expect(parseFloat(stuck)).toBeCloseTo(b.tabs.bottom - b.tabs.top, 0);
        }
      }
    });

    test('off: the tabs and Recently used scroll away, as before', async ({ page, context }) => {
      const f = await importTall(page, context);
      await seedRecent(context, f);
      await setSetting(page, KEY, 'false');
      await open(page, f);
      await scrollTo(page, 2000);
      const b = await boxes(page);
      expect(b.tabsStuck || b.recentStuck).toBe(false);
      expect(b.tabs.bottom, 'the tabs scrolled away').toBeLessThanOrEqual(b.navBottom);
      expect(b.recent!.bottom, 'Recently used scrolled away').toBeLessThanOrEqual(b.navBottom);
    });

    test('Locate never leaves the tile under the bars', async ({ page, context }) => {
      const f = await importTall(page, context);
      await seedRecent(context, f);
      await open(page, f);
      const locate = async (key: string) => {
        const name = `Tile ${key} ${f.path.slice(1)}`;
        await page.keyboard.press('/');
        const input = page.getByRole('textbox', { name: /search tiles/i });
        await expect(input).toBeVisible();
        await input.fill(name);
        const hit = page.getByRole('dialog', { name: /^search (this|all|the loaded) dashboard/i }).getByRole('button', { name: new RegExp(name) });
        await hit.click({ modifiers: ['Shift'] }); // Shift-click: Locate (show it, don't open it)
        const [row, col] = key.split('x');
        const tile = page.locator(`[data-node-id="${f.id(`r${row}c${col}`)}"]`);
        await expect(tile).toHaveAttribute('data-search-hit', /pulse|still/);
        await page.waitForFunction(() => {
          const y = window.scrollY;
          return new Promise((r) => setTimeout(() => r(window.scrollY === y), 150));
        });
        const b = await boxes(page);
        const t = (await tile.boundingBox())!;
        const covered = Math.max(b.navBottom, b.tabsStuck ? b.tabs.bottom : 0, b.recentStuck && b.recent ? b.recent.bottom : 0);
        expect(t.y, `${key}: its top (${t.y}) is below the bars (${covered})`).toBeGreaterThanOrEqual(covered - 1);
        expect(t.y + t.height).toBeLessThanOrEqual(vp.size.height + 1);
      };
      // Far down, from the top of the page.
      await locate('36x1');
      // Above, from the bottom of the page: the scroll stops below the stuck bars.
      await scrollTo(page, 100000);
      await locate('14x1');
    });
  });
}

// Edit mode: the pencil shows from 720 px wide (Task 109), so the short screen here is 720 x 667.
for (const vp of [
  { label: '1920x1080', size: { width: 1920, height: 1080 } },
  { label: '720x667', size: { width: 720, height: 667 } }
]) {
  test.describe(`edit mode with the tabs kept at the top (${vp.label})`, () => {
    test.use({ viewport: vp.size });

    test('a tile dragged up to just under the bars scrolls the page up', async ({ page, context }) => {
      const f = await importTall(page, context);
      await seedRecent(context, f);
      await open(page, f);
      await page.locator('[aria-label="Enter edit mode"]').click();
      await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
      await scrollTo(page, 2500);
      const b = await boxes(page);
      expect(b.tabsStuck).toBe(true);
      // A tile in the middle of the screen.
      const mid = vp.size.height / 2;
      const key = await page.evaluate((mid) => {
        const els = Array.from(document.querySelectorAll<HTMLElement>('.tab-canvas [data-node-id]'));
        const dist = (e: HTMLElement) => {
          const r = e.getBoundingClientRect();
          return Math.abs((r.top + r.bottom) / 2 - mid);
        };
        const el = els.sort((a, b) => dist(a) - dist(b))[0];
        return el && dist(el) < 150 ? el.getAttribute('data-node-id') : null;
      }, mid);
      expect(key, 'a tile mid-screen').not.toBeNull();
      const t = (await page.locator(`[data-node-id="${key}"]`).boundingBox())!;
      const x = t.x + t.width / 2;
      const y0 = t.y + t.height / 2;
      const before = await page.evaluate(() => window.scrollY);
      await page.mouse.move(x, y0);
      await page.mouse.down();
      const yEnd = b.tabs.bottom + 10; // just under the stuck tabs: the page's top edge now
      for (let i = 1; i <= 20; i++) {
        await page.mouse.move(x, y0 + ((yEnd - y0) * i) / 20);
        await page.waitForTimeout(16);
      }
      await expect
        .poll(() => page.evaluate(() => window.scrollY), { message: 'held under the bars, the page scrolls up by itself' })
        .toBeLessThan(before - 100);
      await page.keyboard.press('Escape');
      await page.mouse.up();
    });

    test('a tile held over a stuck tab switches to that tab', async ({ page, context }) => {
      const f = await importTall(page, context);
      await seedRecent(context, f);
      await open(page, f);
      await page.locator('[aria-label="Enter edit mode"]').click();
      await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
      await scrollTo(page, 2500);
      expect((await boxes(page)).tabsStuck).toBe(true);
      // A tile in the middle of the screen (the grid reflows by width, so found by place, not name).
      const mid = vp.size.height / 2;
      const key = await page.evaluate((mid) => {
        const els = Array.from(document.querySelectorAll<HTMLElement>('.tab-canvas [data-node-id]'));
        const dist = (e: HTMLElement) => {
          const r = e.getBoundingClientRect();
          return Math.abs((r.top + r.bottom) / 2 - mid);
        };
        const el = els.sort((a, b) => dist(a) - dist(b))[0];
        return el && dist(el) < 150 ? el.getAttribute('data-node-id') : null;
      }, mid);
      expect(key, 'a tile mid-screen').not.toBeNull();
      const t = (await page.locator(`[data-node-id="${key}"]`).boundingBox())!;
      const other = (await page.getByRole('tab', { name: 'Switch to Other tab' }).boundingBox())!;
      const x0 = t.x + t.width / 2;
      const y0 = t.y + t.height / 2;
      const x1 = other.x + other.width / 2;
      const y1 = other.y + other.height / 2;
      await page.mouse.move(x0, y0);
      await page.mouse.down();
      for (let i = 1; i <= 20; i++) {
        await page.mouse.move(x0 + ((x1 - x0) * i) / 20, y0 + ((y1 - y0) * i) / 20);
        await page.waitForTimeout(16);
      }
      await expect(page.getByRole('tab', { name: 'Switch to Other tab' })).toHaveAttribute('aria-selected', 'true', { timeout: 3000 });
      await page.keyboard.press('Escape');
      await page.mouse.up();
    });
  });
}
