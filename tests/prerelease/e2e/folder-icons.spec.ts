import { test, expect, type Page, type BrowserContext, type Locator } from './fixtures';
import { getCsrfToken, flourishesDone, folderButtonName, seedDashboard } from '../helpers';
import type { Folder, Item as WireItem, Placement } from '../../../frontend/src/lib/generated/wire';

// A folder opened inside another shows its own icon in its header (tab and rounded looks); a very long
// name still ellipsises inside the tab with the icon in view. Synthetic data; needs real layout.

let seq = 0;
const made: string[] = [];

// The wire form (data rework §4.1), seeded through seedDashboard: a tab's 48-column grid, a tab-level folder's
// placement its open box (closed too); a folder's items are an ordered list with no placements.
const kid = (id: string, name: string, extra: Partial<WireItem> = {}): WireItem => ({
  id, kind: 'link', name, icon: 'mdi:lan', size: 'medium', link: { statusCheck: false, url: `https://${name.toLowerCase()}.example.lan/`, openMode: 'newtab' }, ...extra
});
/** A folder: `item` sets its own look (icon, size, colour), `part` its folder settings (open, shape, ...). */
const folder = (id: string, name: string, box: Required<Placement> | null, items: WireItem[], item: Partial<WireItem> = {}, part: Partial<Folder> = {}): WireItem => ({
  id, kind: 'folder', name, size: 'medium', ...(box ? { placement: box } : {}),
  folder: { open: true, shape: 'rounded', showTitle: true, stopsStatusChecks: false, contentSize: 'medium', items, ...part }, ...item
});

/** Seed one dashboard with one Main tab. */
async function importDash(page: Page, context: BrowserContext, children: (id: (s: string) => string) => WireItem[]) {
  const p = `m5n${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const d = await seedDashboard(page, context, `nested ${p}`, `/${p}`, [{ stopsStatusChecks: false, id: id('tab'), name: 'Main', items: children(id) }]);
  made.push(d.id);
  return { path: d.path, id };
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

const ICON = 'app:1337x';
const node = (page: Page, id: string) => page.locator(`.tab-canvas [data-node-id="${id}"]`).first();

test.describe('a nested folder header shows its icon', () => {
  test.use({ viewport: { width: 1280, height: 900 } });
  const LONG = 'A very long folder name that keeps going well past any tab width ok';

  // 3.2: a folder inside a folder opens in place; a tab shape keeps its tab there (Jonathan 2026-11-09),
  // so its icon and its name live on that tab, in its bar's row. Same intent: the icon shows inside the
  // tab and a 60+ char name ellipsises within it.
  test('folder-paper: open in place, its icon is on its tab; a 60+ char name ellipsises within the tab', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      folder(id('top'), 'Top', { x: 0, y: 0, w: 36, h: 18 }, [
        kid(id('a'), 'A'),
        folder(id('sub'), LONG, null, [kid(id('b'), 'B')], { icon: ICON }, { shape: 'folder-paper' })
      ], {}, { shape: 'folder-paper' })
    ]);
    await page.goto(f.path);
    await page.getByRole('button', { name: /^A very long folder name.*, folder with 1 (?:tile|folder)\b/ }).click();
    const tab = page.locator(`[data-open-in-place="${f.id('sub')}"] > .inplace-header > [data-folder-tab="${f.id('sub')}"]`);
    await expect(tab).toBeVisible();
    await flourishesDone(page);
    const icon = tab.locator('img.tab-icon');
    await expect(icon).toBeVisible();
    const t = (await tab.boundingBox())!;
    const i = (await icon.boundingBox())!;
    expect(i.x, 'icon left inside the tab').toBeGreaterThanOrEqual(t.x - 0.5);
    expect(i.x + i.width, 'icon right inside the tab').toBeLessThanOrEqual(t.x + t.width + 0.5);
    expect(i.y, 'icon top inside the tab').toBeGreaterThanOrEqual(t.y - 0.5);
    expect(i.y + i.height, 'icon bottom inside the tab').toBeLessThanOrEqual(t.y + t.height + 0.5);
    const name = tab.locator('.title-text');
    await expect(name).toHaveText(LONG);
    const ellipsed = await name.evaluate((e) => {
      for (let n: Element | null = e; n; n = n.parentElement) {
        if (getComputedStyle(n).textOverflow === 'ellipsis' && n.scrollWidth > n.clientWidth) return true;
        if (n.classList.contains('inplace-header')) break;
      }
      return false;
    });
    expect(ellipsed, 'the name is ellipsised (actually truncated)').toBe(true);
    const n = (await tab.locator('.tab-name').boundingBox())!;
    expect(n.x + n.width, 'name right edge within the tab').toBeLessThanOrEqual(t.x + t.width + 0.5);
  });

  test('rounded: the icon shows beside the name in the bar of a folder open in place', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      folder(id('top'), 'Top', { x: 0, y: 0, w: 36, h: 18 }, [
        kid(id('a'), 'A'),
        folder(id('sub'), 'Sub', null, [kid(id('b'), 'B')], { icon: ICON, iconBgColor: '#334455' })
      ])
    ]);
    await page.goto(f.path);
    await page.getByRole('button', { name: folderButtonName('Sub', 1) }).click();
    const bar = node(page, f.id('top')).locator(`[data-open-in-place="${f.id('sub')}"] > .inplace-header`);
    await expect(bar.locator('img.folder-icon-img')).toBeVisible();
    await flourishesDone(page);
    const backing = (await bar.locator('.folder-icon-backing.has-bg').boundingBox())!;
    const b = (await bar.boundingBox())!;
    expect(backing.y, 'backing top inside bar').toBeGreaterThanOrEqual(b.y - 0.5);
    expect(backing.y + backing.height, 'backing bottom inside bar').toBeLessThanOrEqual(b.y + b.height + 0.5);
  });
});

test.describe('a minimised folder shows its own icon', () => {
  test.use({ viewport: { width: 1280, height: 900 } });
  const mini = (id: string, name: string, x: number, item: Partial<WireItem> = {}, part: Partial<Folder> = {}) =>
    folder(id, name, { x, y: 0, w: 8, h: 8 }, [kid(`${id}-k`, 'K')], { size: 'large', ...item }, { open: false, ...part });

  test('own icon replaces the previews; an unloadable image still shows the name and a glyph; reload keeps it', async ({ page, context }) => {
    // The unloadable one: a built-in icon whose file can't be fetched (a save refuses a built-in HOPS doesn't have).
    const BROKEN = 'app:github';
    await page.route(/\/api\/icons\/dashboard\/github(-light|-dark)?\.svg/, (r) => r.abort());
    const f = await importDash(page, context, (id) => [
      mini(id('ok'), 'Okay', 0, { icon: ICON }, { minimisedIcon: 'own' }),
      mini(id('bad'), 'Broken', 8, { icon: BROKEN }, { minimisedIcon: 'own' }),
      mini(id('plain'), 'Plain', 16, { icon: ICON })
    ]);
    await page.goto(f.path);
    const tileOf = (k: string) => node(page, f.id(k)).locator('.folder-collapsed-tile');

    const ok = tileOf('ok');
    await expect(ok.locator('[data-own-icon] img')).toBeVisible();
    await expect(ok.locator('.preview-grid')).toHaveCount(0);
    await expect(tileOf('plain').locator('.preview-grid')).toBeVisible();
    await expect(tileOf('plain').locator('[data-own-icon]')).toHaveCount(0);

    // A 404 icon: the name stays, and a visible glyph stands in (never an empty face).
    const bad = tileOf('bad');
    await expect(bad.locator('.collapsed-name')).toHaveText('Broken');
    await expect(bad.locator('[data-own-icon][data-own-icon-fallback] svg')).toBeVisible();
    const box = (await bad.locator('[data-own-icon]').boundingBox())!;
    expect(box.width).toBeGreaterThan(16);
    expect(box.height).toBeGreaterThan(16);

    await page.reload();
    await expect(tileOf('ok').locator('[data-own-icon] img')).toBeVisible();
    await expect(tileOf('bad').locator('.collapsed-name')).toHaveText('Broken');
  });
});

test.describe('at the Small size', () => {
  test.use({ viewport: { width: 1280, height: 800 } });

  test('names take two lines and a Rounded folder keeps everything inside its tile', async ({ page, context }) => {
    // Each closed folder's placement is its open box (a save refuses one below its minimum); drawn closed at Small.
    const box = (x: number) => ({ x, y: 4, w: 12, h: 8 });
    const mini = (id: string, name: string, x: number, item: Partial<WireItem> = {}, part: Partial<Folder> = {}) =>
      folder(id, name, box(x), [kid(`${id}a`, 'A'), kid(`${id}b`, 'B'), kid(`${id}c`, 'C')], { size: 'small', ...item }, { open: false, ...part });
    const d = await importDash(page, context, (id) => [
      kid(id('t'), 'Home Assistant', { size: 'small', placement: { x: 0, y: 0 }, link: { statusCheck: false, url: 'https://ha.example.lan/', openMode: 'newtab' } }),
      mini(id('none'), 'Own none', 0, {}, { minimisedIcon: 'own' }),
      mini(id('has'), 'Own has', 12, { icon: 'mdi:home' }, { minimisedIcon: 'own' }),
      folder(id('empty'), 'Empty one', box(24), [], { size: 'small' }, { open: false })
    ]);
    await page.goto(d.path);
    const cell = (s: string) => page.locator(`.tab-canvas [data-node-id="${d.id(s)}"]`);
    const title = await cell('t').locator('.title').evaluate((t) => t.getBoundingClientRect().height / parseFloat(getComputedStyle(t).lineHeight));
    expect(Math.round(title), 'the name wraps to two lines').toBe(2);
    // One rule with the tiles: its name (on two lines too) above its icon; "A folder icon" with none set
    // shows a plain folder icon, never the icons inside.
    await expect(cell('none').locator('[data-own-icon] svg')).toBeVisible();
    await expect(cell('none').locator('.preview-cell')).toHaveCount(0);
    await expect(cell('none').locator('.collapsed-name')).toBeVisible();
    for (const s of ['t', 'none', 'has', 'empty']) {
      const inside = await cell(s).evaluate((c) => {
        const box = c.getBoundingClientRect();
        return [...c.querySelectorAll('.title, .icon svg, .collapsed-name, .preview-cell, [data-own-icon], .empty-note')].every((e) => {
          const r = e.getBoundingClientRect();
          if (getComputedStyle(e).display === 'none') return true; // not drawn (a Small row shows two icons)
          return r.top >= box.top - 0.5 && r.bottom <= box.bottom + 0.5 && r.left >= box.left - 0.5 && r.right <= box.right + 0.5;
        });
      });
      expect(inside, `${s}: everything inside the tile`).toBe(true);
    }
  });
});
