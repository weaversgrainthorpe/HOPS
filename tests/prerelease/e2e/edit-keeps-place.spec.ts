import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, flourishesDone, storeFolderBox, setSetting } from '../helpers';
import * as fs from 'node:fs';
import * as path from 'node:path';
import { fileURLToPath } from 'node:url';

// Entering or leaving edit mode keeps your place (the owner's finding, 2026-11-15): on a long
// dashboard, scrolled down, turning edit mode on or off (the pencil), saving, discarding or the idle
// timeout must leave the tile under your eyes where it was, not jump the view back to the top.
// A folder open on the page keeps the page of its items it shows, too.
//
// What is checked is the tile's place on screen (its bounding box), not the scroll offset: the
// edit toolbar floats and takes no layout room, so the tile stays put within a few pixels.

// Real (classic) scrollbars that take room on the page, as on a Windows or Linux desktop: Playwright's
// headless default hides them (see "nothing moves sideways" below). A launch option is per file.
test.use({ launchOptions: { ignoreDefaultArgs: ['--hide-scrollbars'] } });

let seq = 0;
const TOLERANCE_PX = 4;

interface Fixture {
  path: string;
  id: (s: string) => string;
}

function kid(id: string, name: string, order = 0) {
  return {
    id, kind: 'tile', type: 'link', name, url: `https://${name.toLowerCase().replace(/\s+/g, '-')}.example.lan/`, icon: 'mdi:lan',
    openMode: 'newtab', size: 'medium', order
  };
}

function tile(id: string, name: string, x: number, y: number, order: number) {
  return { ...kid(id, name, order), placement: { x, y, w: 2, h: 2 } };
}

/** A tall dashboard: 40 rows of tiles, the target tile and an open folder with two pages far down. */
async function importTall(page: Page, context: BrowserContext): Promise<Fixture> {
  const p = `ekp${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const children: unknown[] = [];
  let order = 0;
  for (let row = 0; row < 40; row++) {
    for (let col = 0; col < 3; col++) {
      const name = row === 30 && col === 1 ? 'Target' : `R${row}C${col}`;
      const tid = row === 30 && col === 1 ? id('target') : id(`r${row}c${col}`);
      children.push(tile(tid, name, col * 2, row * 2, order++));
    }
  }
  // An open folder beside the target, with more items than one page holds.
  const kids = Array.from({ length: 40 }, (_, i) => kid(id(`k${i}`), `Kid ${i}`, i));
  children.push({
    id: id('fold'), kind: 'folder', name: 'Paged', display: 'expanded', shape: 'rounded', size: 'medium', contentSize: 'medium',
    showTitle: true, placement: { x: 8, y: 56, w: 6, h: 6 }, content: { children: kids }
  });
  const dash = {
    id: id('dash'), name: `keep place ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: {
      statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null,
      editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null
    },
    tabs: [{ id: id('tab'), name: 'Long', order: 0, root: { columns: 24, children } }]
  };
  const doc = {
    format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard',
    config: { layoutVersion: 2, dashboards: [dash] }
  };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'keep-place.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  made = { id: id('dash') };
  return { path: `/${p}`, id };
}

let made: { id: string } | null = null;

test.afterEach(async ({ page, context }) => {
  if (!made) return;
  const id = made.id;
  made = null;
  const cfg = await (await page.request.get('/api/config')).json();
  const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
  expect(typeof rev, `cleanup: dashboard ${id} has a revision`).toBe('number');
  const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) }
  });
  expect(r.ok(), `cleanup: delete dashboard ${id}: ${r.status()} ${await r.text()}`).toBeTruthy();
});

const node = (page: Page, id: string) => page.locator(`[data-node-id="${id}"]`).first();
const pencilOn = (page: Page) => page.locator('[aria-label="Enter edit mode"]');
const pencilOff = (page: Page) => page.locator('[aria-label="Exit edit mode"]');
const toolbar = (page: Page) => page.getByRole('toolbar', { name: 'Editing' });

/** The target's top on screen, once the page is at rest. */
async function targetTop(page: Page, f: Fixture): Promise<number> {
  await flourishesDone(page);
  // Two frames: anything a mount schedules has landed.
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
  const b = await node(page, f.id('target')).boundingBox();
  if (!b) throw new Error('the target tile has no box');
  return b.y;
}

/** Open the dashboard and scroll the target tile to about a third of the way down the screen. */
async function openScrolled(page: Page, f: Fixture): Promise<number> {
  await page.goto(f.path);
  await expect(node(page, f.id('target'))).toBeVisible();
  await flourishesDone(page);
  const vh = page.viewportSize()!.height;
  await page.evaluate(
    ({ sel, at }) => {
      const el = document.querySelector(sel)!;
      window.scrollBy(0, el.getBoundingClientRect().top - at);
    },
    { sel: `[data-node-id="${f.id('target')}"]`, at: Math.round(vh / 3) }
  );
  const scrolled = await page.evaluate(() => window.scrollY);
  expect(scrolled, 'the page scrolled down').toBeGreaterThan(500);
  return targetTop(page, f);
}

async function expectInPlace(page: Page, f: Fixture, before: number, what: string) {
  const after = await targetTop(page, f);
  expect(Math.abs(after - before), `${what}: the target tile moved from ${before} to ${after} on screen`).toBeLessThanOrEqual(TOLERANCE_PX);
}

async function enterEdit(page: Page) {
  await pencilOn(page).click();
  await expect(pencilOff(page)).toBeVisible();
  await expect(toolbar(page)).toBeVisible();
}

/** A draft change that moves nothing on the tab: the dashboard's name, through its dialog. */
async function makeDirty(page: Page) {
  await toolbar(page).getByRole('button', { name: 'Edit dashboard' }).click();
  const dlg = page.getByRole('dialog', { name: 'Edit dashboard' });
  await expect(dlg).toBeVisible();
  const name = dlg.locator('#dash-edit-name');
  await name.fill(`${await name.inputValue()} edited`);
  await dlg.getByRole('button', { name: /^Save/ }).click();
  await expect(dlg).toBeHidden();
  await expect(page.getByRole('status').filter({ hasText: 'Unsaved changes' })).toBeVisible();
}

for (const viewport of [
  { label: 'desktop', size: { width: 1280, height: 800 } },
  // The touch layout (a stacked tab, under 768 px), still wide enough for the pencil (hidden under 720 px,
  // Task 109; the narrowest-width case is the idle-timeout test below).
  { label: 'touch layout', size: { width: 720, height: 900 } }
]) {
  test.describe(`edit mode keeps your place (${viewport.label})`, () => {
    test.use({ viewport: viewport.size });

    test('the pencil on, then off, keeps the tile where it was', async ({ page, context }) => {
      const f = await importTall(page, context);
      const before = await openScrolled(page, f);
      await enterEdit(page);
      await expectInPlace(page, f, before, 'entering edit mode');
      await pencilOff(page).click();
      await expect(pencilOn(page)).toBeVisible();
      await expectInPlace(page, f, before, 'leaving edit mode (the pencil)');
    });

    test('Save in the toolbar, then leaving, keeps the tile where it was', async ({ page, context }) => {
      const f = await importTall(page, context);
      const before = await openScrolled(page, f);
      await enterEdit(page);
      await expectInPlace(page, f, before, 'entering edit mode');
      await makeDirty(page);
      await expectInPlace(page, f, before, 'a change in the draft');
      const saved = page.waitForResponse((r) => r.request().method() === 'PUT' && /\/api\/dashboards\//.test(r.url()));
      await toolbar(page).getByRole('button', { name: /^Save/ }).click();
      expect((await saved).status()).toBe(200);
      await expect(page.getByRole('status').filter({ hasText: 'Unsaved changes' })).toHaveCount(0);
      await expectInPlace(page, f, before, 'saving');
      await pencilOff(page).click();
      await expect(pencilOn(page)).toBeVisible();
      await expectInPlace(page, f, before, 'leaving edit mode after saving');
    });

    test('leaving with unsaved changes: Save in the question keeps the tile where it was', async ({ page, context }) => {
      const f = await importTall(page, context);
      const before = await openScrolled(page, f);
      await enterEdit(page);
      await makeDirty(page);
      await pencilOff(page).click();
      const saved = page.waitForResponse((r) => r.request().method() === 'PUT' && /\/api\/dashboards\//.test(r.url()));
      await page.getByRole('dialog').getByRole('button', { name: 'Save', exact: true }).click();
      expect((await saved).status()).toBe(200);
      await expect(pencilOn(page)).toBeVisible();
      await expectInPlace(page, f, before, 'leaving through Save');
    });

    test('leaving with unsaved changes: Discard in the question keeps the tile where it was', async ({ page, context }) => {
      const f = await importTall(page, context);
      const before = await openScrolled(page, f);
      await enterEdit(page);
      await makeDirty(page);
      await pencilOff(page).click();
      await page.getByRole('dialog').getByRole('button', { name: 'Discard', exact: true }).click();
      await expect(pencilOn(page)).toBeVisible();
      await expectInPlace(page, f, before, 'leaving through Discard');
    });

    test('Discard in the toolbar keeps the tile where it was', async ({ page, context }) => {
      const f = await importTall(page, context);
      const before = await openScrolled(page, f);
      await enterEdit(page);
      await makeDirty(page);
      await toolbar(page).getByRole('button', { name: /Discard/ }).click();
      const confirm = page.getByRole('dialog').getByRole('button', { name: 'Discard', exact: true });
      if (await confirm.isVisible().catch(() => false)) await confirm.click();
      await expect(page.getByRole('status').filter({ hasText: 'Unsaved changes' })).toHaveCount(0);
      await expectInPlace(page, f, before, 'discarding in the toolbar');
    });

    test('the idle timeout keeps the tile where it was', async ({ page, context }) => {
      await page.clock.install();
      const f = await importTall(page, context);
      const before = await openScrolled(page, f);
      await enterEdit(page);
      await expectInPlace(page, f, before, 'entering edit mode');
      await page.clock.fastForward('16:00'); // past the 15-minute default
      await expect(pencilOn(page)).toBeVisible();
      await expectInPlace(page, f, before, 'the idle timeout');
    });

    test('a folder open on the page keeps the page of items it shows', async ({ page, context }) => {
      const f = await importTall(page, context);
      await openScrolled(page, f);
      const fold = node(page, f.id('fold'));
      await fold.scrollIntoViewIfNeeded();
      const next = fold.locator('[data-page-bar="next"]').first();
      await expect(next).toBeVisible();
      await next.click();
      const nav = fold.getByRole('navigation').first();
      await expect(nav).toContainText(/Page 2 of/);
      const top = async () => (await fold.boundingBox())!.y;
      await flourishesDone(page);
      const before = await top();
      await enterEdit(page);
      await flourishesDone(page);
      await expect(nav).toContainText(/Page 2 of/);
      expect(Math.abs((await top()) - before), 'the folder stays put entering edit mode').toBeLessThanOrEqual(TOLERANCE_PX);
      await pencilOff(page).click();
      await expect(pencilOn(page)).toBeVisible();
      await flourishesDone(page);
      await expect(nav).toContainText(/Page 2 of/);
      expect(Math.abs((await top()) - before), 'the folder stays put leaving edit mode').toBeLessThanOrEqual(TOLERANCE_PX);
    });
  });
}

test.describe('edit mode keeps your place (the narrowest window that edits)', () => {
  test.use({ viewport: { width: 720, height: 900 } });

  // The narrowest window that edits (720 px: narrower windows can't edit, Task 109): edit
  // mode started on a wider screen ends there by the idle timeout, which must keep the place too.
  test('the idle timeout on the narrowest editing screen keeps the tile where it was', async ({ page, context }) => {
    await page.clock.install();
    const f = await importTall(page, context);
    await page.goto(f.path);
    await expect(node(page, f.id('target'))).toBeVisible();
    await enterEdit(page);
    await page.setViewportSize({ width: 720, height: 844 });
    await flourishesDone(page);
    await page.evaluate((sel) => {
      const el = document.querySelector(sel)!;
      window.scrollBy(0, el.getBoundingClientRect().top - 280);
    }, `[data-node-id="${f.id('target')}"]`);
    expect(await page.evaluate(() => window.scrollY), 'the page scrolled down').toBeGreaterThan(500);
    const before = await targetTop(page, f);
    await page.clock.fastForward('16:00');
    await expect(toolbar(page)).toHaveCount(0);
    await expectInPlace(page, f, before, 'the idle timeout at 720 px');
  });
});

// ---------------------------------------------------------------- the tabs kept at the top (Task 64)
//
// "Keep the tabs and Recently used at the top while scrolling" (On by default): scrolled down, the stuck
// tabs, the stuck Recently used row (a tall screen) and the tile under your eyes stay exactly where they
// are as edit mode turns on and off. 720 x 667 is a short screen (only the tabs stick) with the pencil.

test.describe('edit mode on or off moves nothing with the tabs kept at the top', () => {
  for (const size of [{ width: 1920, height: 1080 }, { width: 720, height: 667 }]) {
    test(`${size.width}x${size.height}: the stuck bars and the tile keep their place`, async ({ page, context }) => {
      await page.setViewportSize(size);
      await setSetting(page, 'display.sticky_bars', 'true');
      const f = await importTall(page, context);
      await context.addInitScript(
        ({ dashId, tiles }) => {
          localStorage.setItem('hops_recent_on', 'on');
          localStorage.setItem('hops_recent_tiles', JSON.stringify({ v: 1, d: { [dashId]: tiles.map((id) => ({ id, count: 2, last: Date.now() })) } }));
        },
        { dashId: f.id('dash'), tiles: [f.id('r0c0'), f.id('r1c1')] }
      );
      const before = await openScrolled(page, f);
      const bars = () =>
        page.evaluate(() => {
          const top = (sel: string) => document.querySelector(sel)?.getBoundingClientRect().top ?? null;
          return {
            tabs: top('.dashboard-header'),
            recent: top('[data-recent-row]'),
            tabsStuck: !!document.querySelector('.dashboard-header.stuck'),
            recentStuck: !!document.querySelector('.recent-band.stuck')
          };
        });
      const was = await bars();
      expect(was.tabsStuck, 'the tabs are stuck').toBe(true);
      expect(was.recentStuck, 'Recently used is stuck only on a tall screen').toBe(size.height >= 700);
      const same = async (what: string) => {
        await expectInPlace(page, f, before, what);
        const now = await bars();
        expect(now.tabsStuck, `${what}: the tabs stay stuck`).toBe(true);
        expect(now.recentStuck, `${what}: Recently used`).toBe(was.recentStuck);
        expect(Math.abs((now.tabs ?? 0) - (was.tabs ?? 0)), `${what}: the tabs moved`).toBeLessThanOrEqual(TOLERANCE_PX);
        if (was.recentStuck) expect(Math.abs((now.recent ?? 0) - (was.recent ?? 0)), `${what}: Recently used moved`).toBeLessThanOrEqual(TOLERANCE_PX);
      };
      await enterEdit(page);
      await same('entering edit mode');
      await pencilOff(page).click();
      await expect(pencilOn(page)).toBeVisible();
      await same('leaving edit mode');
      // With a tile ticked (the selection bar shows), leaving edit mode moves nothing either.
      await enterEdit(page);
      await same('entering edit mode again');
      await node(page, f.id('target')).hover();
      const box = node(page, f.id('target')).locator(':scope > [data-tick-box]');
      await box.click();
      await expect(box).toHaveAttribute('aria-checked', 'true');
      await expect(page.getByRole('toolbar', { name: 'Selection' })).toBeVisible();
      await same('ticking a tile');
      await pencilOff(page).click();
      await expect(pencilOn(page)).toBeVisible();
      await same('leaving edit mode with a tile ticked');
    });
  }
});

// ---------------------------------------------------------------- nothing moves sideways (Task 38)
//
// The owner's finding (2026-11-15): turning edit mode on moved the logo and the top-level folders
// sideways. Two causes: the navbar's compaction levels took its side padding (the logo's place) when edit
// mode widened the bar's right side, and a page a screen tall in one mode and taller in the other gained
// or lost the scrollbar, which narrowed the page and re-laid out the tab's grid. So for the same window,
// the logo, a top-level folder and a tile in it keep their x across edit on and off (1440, 1280, 1024 and
// 600 px), on a dashboard tall
// enough to scroll and on one that is not tall enough in view mode but is in edit mode.
//
// Playwright's headless Chromium hides scrollbars (--hide-scrollbars), which would hide the very case
// that matters, so this file runs with real (classic) scrollbars that take room on the page (the use()
// at the top: a launch option can only be set for a whole file).

const X_TOLERANCE_PX = 1;

/**
 * A dashboard with folders side by side on the tab: Left (x 0), Right (x 12 of the export's 24 columns), each with tiles, and a tall
 * folder Below them. `tall`: Below is tall enough that the page scrolls in both modes; otherwise the page
 * fits the window once this viewer has minimised Below in view mode (a per-browser view: edit mode shows
 * the saved layout, Below open, and the page scrolls there).
 */
async function importSideways(page: Page, context: BrowserContext, tall: boolean): Promise<Fixture> {
  const p = `eks${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const folder = (fid: string, name: string, placement: { x: number; y: number; w: number; h: number }, n: number) => ({
    id: id(fid), kind: 'folder', name, display: 'expanded', shape: 'rounded', size: 'medium', contentSize: 'medium',
    showTitle: true, placement, content: { children: Array.from({ length: n }, (_, i) => kid(id(`${fid}-k${i}`), `${name} ${i}`, i)) }
  });
  const children = [
    folder('left', 'Left', { x: 0, y: 0, w: 10, h: 5 }, 4),
    folder('right', 'Right', { x: 12, y: 0, w: 10, h: 5 }, 4),
    folder('below', 'Below', { x: 0, y: 6, w: 12, h: tall ? 30 : 12 }, 30)
  ];
  const dash = {
    id: id('dash'), name: `sideways ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: {
      statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null,
      editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null
    },
    tabs: [{ id: id('tab'), name: 'Main', order: 0, root: { columns: 24, children } }]
  };
  const doc = {
    format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard',
    config: { layoutVersion: 2, dashboards: [dash] }
  };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'sideways.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  made = { id: id('dash') };
  return { path: `/${p}`, id };
}

type Xs = Record<string, number>;

/** The left edges of the logo, the tab bar, both top folders and a tile in each, at rest. */
async function lefts(page: Page, f: Fixture): Promise<Xs> {
  await flourishesDone(page);
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
  return page.evaluate((ids) => {
    const out: Record<string, number> = {};
    const left = (what: string, el: Element | null) => {
      if (!el) throw new Error(`${what} is not on the page`);
      out[what] = el.getBoundingClientRect().left;
    };
    left('the logo', document.querySelector('.navbar .logo'));
    left('the tab bar', document.querySelector('.dashboard-header'));
    for (const [what, sel] of ids) left(what, document.querySelector(sel));
    return out;
  }, [
    ['folder Left', `.tab-canvas [data-node-id="${f.id('left')}"]`],
    ['a tile in Left', `.tab-canvas [data-node-id="${f.id('left-k1')}"]`],
    ['folder Right', `.tab-canvas [data-node-id="${f.id('right')}"]`],
    ['a tile in Right', `.tab-canvas [data-node-id="${f.id('right-k1')}"]`]
  ] as [string, string][]);
}

function expectSameXs(before: Xs, after: Xs, what: string) {
  for (const k of Object.keys(before)) {
    expect(Math.abs(after[k] - before[k]), `${what}: ${k} moved sideways from x ${before[k]} to ${after[k]}`).toBeLessThanOrEqual(X_TOLERANCE_PX);
  }
}

const scrolls = (page: Page) => page.evaluate(() => document.documentElement.scrollHeight > window.innerHeight);

test.describe('edit mode on or off moves nothing sideways', () => {
  for (const viewport of [
    { label: '1440 px', size: { width: 1440, height: 900 } },
    { label: '1280 px', size: { width: 1280, height: 900 } },
    { label: '1024 px', size: { width: 1024, height: 900 } },
    // The touch layout (a stacked tab, under 768 px), wide enough for the pencil (720 px and wider, Task 109).
    { label: 'touch layout 720 px', size: { width: 720, height: 900 } }
  ]) {
    for (const tall of [true, false]) {
      const kind = tall ? 'a dashboard that scrolls' : 'a dashboard that scrolls only in edit mode';
      test(`${viewport.label}, ${kind}: the logo, the folders and their tiles keep their x`, async ({ page, context }) => {
        await page.setViewportSize(viewport.size);
        const f = await importSideways(page, context, tall);
        await page.goto(f.path);
        await expect(node(page, f.id('right-k1'))).toBeVisible();
        if (!tall) {
          // This viewer minimises Below (a per-browser view): view mode then fits the window.
          await node(page, f.id('below')).getByRole('button', { name: 'Minimise Below' }).first().click();
          await flourishesDone(page);
          // On the touch layout the stacked tab is taller than the window anyway.
          if (viewport.size.width > 768) expect(await scrolls(page), 'view mode fits the window').toBe(false);
        }
        const before = await lefts(page, f);
        await enterEdit(page);
        expect(await scrolls(page), 'edit mode scrolls (Below is open there)').toBe(true);
        expectSameXs(before, await lefts(page, f), 'entering edit mode');
        await pencilOff(page).click();
        await expect(pencilOn(page)).toBeVisible();
        expectSameXs(before, await lefts(page, f), 'leaving edit mode');
      });
    }
  }
});

// ---------------------------------------------------------------- a folder is the same size (Task 38 B)
//
// The rule: the same folder is the same size, with the same items on the same page, in view and edit
// mode, for the same browser state (here: a sub-folder this viewer opened in place). Edit mode may only
// add chrome that does not change the layout.

/** A tab with one open folder: three tiles and a closed sub-folder (shape folder-open) holding tiles and a folder. */
async function importNested(page: Page, context: BrowserContext): Promise<Fixture> {
  const p = `ekn${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const l2 = {
    id: id('l2'), kind: 'folder', name: 'Level 2 folder', display: 'collapsed', shape: 'folder-open', showTitle: true,
    size: 'medium', contentSize: 'medium', order: 3,
    content: {
      children: [
        kid(id('l2t1'), 'L2 tile 1', 0), kid(id('l2t2'), 'L2 tile 2', 1),
        {
          id: id('l3'), kind: 'folder', name: 'Level 3', display: 'collapsed', shape: 'rounded', showTitle: true, size: 'medium',
          contentSize: 'medium', order: 2, content: { children: [kid(id('l3t1'), 'L3 tile', 0)] }
        }
      ]
    }
  };
  const l1 = {
    id: id('l1'), kind: 'folder', name: 'Level 1 folder', display: 'expanded', shape: 'simple-tab', showTitle: true,
    size: 'medium', contentSize: 'medium', placement: { x: 0, y: 2, w: 7, h: 4 },
    content: { children: [kid(id('t1'), 'L1 tile 1', 0), kid(id('t2'), 'L1 tile 2', 1), kid(id('t3'), 'L1 tile 3', 2), l2] }
  };
  const dash = {
    id: id('dash'), name: `nested ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: {
      statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null,
      editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null
    },
    tabs: [{ id: id('tab'), name: 'Grid', order: 0, root: { columns: 24, children: [l1] } }]
  };
  const doc = {
    format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard',
    config: { layoutVersion: 2, dashboards: [dash] }
  };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'nested.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  made = { id: id('dash') };
  return { path: `/${p}`, id };
}

interface FolderLook { box: { x: number; y: number; width: number; height: number }; page: string | null; ids: string[] }

/** The folder's box, its page bars ("Page n of m", or none) and the ids of the items it shows. */
async function folderLook(page: Page, fid: string): Promise<FolderLook> {
  await flourishesDone(page);
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
  return page.evaluate((fid) => {
    const f = document.querySelector(`.tab-canvas [data-node-id="${fid}"]`);
    if (!f) throw new Error(`folder ${fid} is not on the page`);
    const b = f.getBoundingClientRect();
    // Every page bar in it (its own, and an open sub-folder's): "<name> pages: Page n of m".
    const navs = [...f.querySelectorAll('nav')].map((n) => `${n.getAttribute('aria-label')}: ${n.querySelector('[aria-live]')?.textContent?.trim()}`);
    const ids = [...f.querySelectorAll('[data-node-id]')]
      .filter((e) => e !== f && (e as HTMLElement).getClientRects().length > 0)
      .map((e) => e.getAttribute('data-node-id')!);
    return { box: { x: b.left, y: b.top, width: b.width, height: b.height }, page: navs.length > 0 ? navs.join('; ') : null, ids };
  }, fid);
}

function expectSameLook(a: FolderLook, b: FolderLook, what: string) {
  for (const k of ['x', 'y', 'width', 'height'] as const) {
    expect(Math.abs(b.box[k] - a.box[k]), `${what}: the folder's ${k} went from ${a.box[k]} to ${b.box[k]}`).toBeLessThanOrEqual(1);
  }
  expect(b.page, `${what}: the page it shows`).toBe(a.page);
  expect(b.ids, `${what}: the items it shows`).toEqual(a.ids);
}

/** Open the sub-folder in place (this browser's view), from whichever page of the folder shows it. */
async function openLevel2(page: Page, f: Fixture) {
  const l1 = node(page, f.id('l1'));
  const sub = node(page, f.id('l2')).locator('.folder-collapsed-tile');
  if (!(await sub.isVisible())) {
    await l1.locator('[data-page-bar="next"]').first().click();
    await expect(sub).toBeVisible();
  }
  await sub.click();
  await expect(node(page, f.id('l2t1'))).toBeVisible();
}

test.describe('a folder is the same size in view and edit mode', () => {
  // 1920: the stored box is big enough at this screen's cell, so view mode draws it as stored too.
  test('1920 px: a folder with tiles and an open sub-folder keeps its box, page and items', async ({ page, context }) => {
    await page.setViewportSize({ width: 1920, height: 1000 });
    const f = await importNested(page, context);
    await page.goto(f.path);
    await expect(node(page, f.id('l1'))).toBeVisible();
    const view = await folderLook(page, f.id('l1'));
    await enterEdit(page);
    expectSameLook(view, await folderLook(page, f.id('l1')), 'entering edit mode');
    // The sub-folder opened in edit mode (a view-mode open closes on entering it: one state), kept on leaving.
    await openLevel2(page, f);
    const before = await folderLook(page, f.id('l1'));
    await pencilOff(page).click();
    await expect(pencilOn(page)).toBeVisible();
    expectSameLook(before, await folderLook(page, f.id('l1')), 'leaving edit mode');
  });

  // 1440 and 1280: the owner's case. The stored box (7×4 of 24) is too short at these cells for its sub-folder
  // to open with a row of tiles at their size. 3.1's render growth drew it taller in view mode only; now both
  // modes draw the stored box and page it (Task 38, the owner's ruling).
  for (const width of [1440, 1280]) {
    test(`${width} px: a folder too short at this screen keeps its box, page and items`, async ({ page, context }) => {
      await page.setViewportSize({ width, height: 1000 });
      const f = await importNested(page, context);
      await page.goto(f.path);
      await expect(node(page, f.id('l1'))).toBeVisible();
      const view = await folderLook(page, f.id('l1'));
      await enterEdit(page);
      expectSameLook(view, await folderLook(page, f.id('l1')), 'entering edit mode');
      // The sub-folder opened in edit mode (a view-mode open closes on entering it: one state), kept on leaving.
      await openLevel2(page, f);
      const before = await folderLook(page, f.id('l1'));
      // Drawn at its stored rows (as the server keeps it: the import may have raised it to its minimum), not taller.
      const cfg = await (await page.request.get('/api/config')).json();
      const dash = cfg.dashboards.find((d: { path: string }) => d.path === f.path);
      const rows: number = dash.tabs[0].root.children.find((n: { id: string }) => n.id === f.id('l1')).placement.h;
      const cell = (await page.locator('.tab-canvas').first().boundingBox())!.width / 48;
      expect(Math.abs(before.box.height - rows * cell), `drawn at its stored ${rows} rows (${rows * cell} px), not taller`).toBeLessThanOrEqual(2);
      await pencilOff(page).click();
      await expect(pencilOn(page)).toBeVisible();
      expectSameLook(before, await folderLook(page, f.id('l1')), 'leaving edit mode');
    });
  }
});

// Task 38 review 2 (I1): the page's themed scrollbar colours (app.css html scrollbar-color) stay on the page's
// own scrollbar. scrollbar-color inherits, and a non-auto value turns off ::-webkit-scrollbar rules, so the
// selection bar's thin 4 px scrollbar (SelectionBar .row) must still be its own (real scrollbars in this file).
test('the selection bar keeps its own 4 px scrollbar; the page scrollbar has the theme colours', async ({ page, context }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const f = await importSideways(page, context, true);
  await page.goto(f.path);
  await expect(node(page, f.id('right-k1'))).toBeVisible();
  await enterEdit(page);
  // Ticking items (their tick boxes) opens the selection bar.
  for (const k of ['right-k1', 'right-k2']) {
    await node(page, f.id(k)).hover();
    const t = node(page, f.id(k)).locator(':scope > [data-tick-box]');
    await t.click();
    await expect(t).toHaveAttribute('aria-checked', 'true');
  }
  const row = page.getByRole('toolbar', { name: 'Selection' });
  await expect(row).toBeVisible();
  const m = await row.evaluate((el) => {
    const r = el as HTMLElement;
    r.style.width = '80px'; // narrower than its buttons: it scrolls sideways
    return {
      overflows: r.scrollWidth > r.clientWidth,
      bar: r.offsetHeight - r.clientHeight,
      own: getComputedStyle(r).scrollbarColor,
      root: getComputedStyle(document.documentElement).scrollbarColor
    };
  });
  expect(m.overflows, 'the row scrolls sideways').toBe(true);
  expect(m.own, 'the row does not inherit the page scrollbar colours').toBe('auto');
  expect(m.bar, "the row's scrollbar is its own 4 px one").toBe(4);
  expect(m.root, 'the page scrollbar has the theme colours').not.toBe('auto');
});

// ---------------------------------------------------------------- nothing inside moves (Task 40)
//
// The owner's finding (2026-11-16, after Task 38): the tiles and the folder frames stayed put, but the text
// and the title-bar contents inside folders moved when edit mode turned on: each open folder's name 12 px
// right (the tick box took the bar's left padding), a tab-shaped title 33 px (its tick box in the tab, in
// the flow), a nested folder's name ~31 px ("max 4 × 2" ahead of it in the bar, and its "−" moved). The
// rule: edit mode only adds things in room both modes keep, or over what is there; it never moves a
// folder's title, its icon, its buttons, a tile's name, a note or the Recently used row. So every one of
// them is measured, in both modes, at 1920 and 1280 px, on a copy of the Sample (every tab) and on the
// Showcase Grid tab as shipped and with its nested folders drawn tab-shaped (the owner's copy).

const SAME_PX = 0.5;

interface Place { x: number; y: number }
type Places = Record<string, Place>;

/** Every title, icon, button, tile name, note and page arrow on the tab, keyed by what it is. */
async function insidePlaces(page: Page): Promise<Places> {
  // The pointer off the dashboard: a hovered tile lifts (its hover look), which is not edit mode moving it.
  await page.mouse.move(0, 0);
  await flourishesDone(page);
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
  return page.evaluate(() => {
    const out: Record<string, { x: number; y: number }> = {};
    const seen: Record<string, number> = {};
    const shown = (el: Element) => {
      const r = el.getBoundingClientRect();
      if (r.width < 0.5 || r.height < 0.5) return false;
      const cs = getComputedStyle(el);
      return cs.visibility !== 'hidden' && Number(cs.opacity) > 0;
    };
    /** Where its text starts: the first line box of its text (a name's letters, not its padded box). */
    const textPlace = (el: Element) => {
      const range = document.createRange();
      range.selectNodeContents(el);
      const rects = [...range.getClientRects()].filter((r) => r.width > 0.5);
      return rects.length ? rects[0] : el.getBoundingClientRect();
    };
    const add = (what: string, el: Element, text: boolean) => {
      if (!shown(el)) return;
      const owner = el.closest('[data-node-id]')?.getAttribute('data-node-id') ?? 'page';
      const base = `${owner} ${what}`;
      const n = (seen[base] = (seen[base] ?? 0) + 1);
      const r = text ? textPlace(el) : el.getBoundingClientRect();
      out[n > 1 ? `${base} #${n}` : base] = { x: r.left, y: r.top };
    };
    const root = document.querySelector('main') ?? document.body;
    const each = (sel: string, what: string, text: boolean) => root.querySelectorAll(sel).forEach((el) => add(what, el, text));
    // A folder's title. Where no icon is drawn before it (none set, or given way in a narrow bar), edit mode puts
    // the tick box there and the name starts after it (owner ruling 2026-11-19): then the name's start in view
    // mode is measured against the tick box's slot in edit mode (the same key), so the name moves by exactly the
    // slot and its gap, and nothing else.
    root.querySelectorAll('[data-folder-bar] .title-text, [data-folder-tab] .title-text').forEach((el) => {
      const holder = el.closest('[data-folder-tab], [data-folder-bar]')!;
      const slot = holder.querySelector(':scope > .icon-slot');
      const icon = slot?.querySelector(':scope > .folder-icon-backing, :scope > .tab-icon');
      // A folder open in place on a tab's cells: its icon is narrower than the tick box, so edit mode widens its
      // slot to 24 px and the name starts after it (no text covered, owner ruling): its slot's start and the gap
      // from the slot to the name are measured instead (both the same in both modes).
      if (icon && slot && holder.matches('.folder.inplace.cells > .inplace-header')) {
        const owner = el.closest('[data-node-id]')?.getAttribute('data-node-id') ?? 'page';
        const sr = slot.getBoundingClientRect();
        // Where its room starts in the bar's flow (edit mode may move it right of its parent's tick box: its margin).
        const ml = parseFloat(getComputedStyle(slot).marginLeft) || 0;
        out[`${owner} icon slot start`] = { x: sr.left - ml, y: sr.top + sr.height / 2 };
        out[`${owner} gap to name`] = { x: textPlace(el).left - sr.right, y: textPlace(el).top };
        return;
      }
      if (icon && icon.getBoundingClientRect().width > 0.5) return add('folder title', el, true);
      const tick = slot?.querySelector(':scope > .tick-box');
      if (tick) {
        // Its slot (24 px across, the tick box drawn out of the flow; hidden until hover): where its room starts
        // in the bar's flow (a narrow bar's slot reaches left over the bar's padding: its negative margin).
        // The name itself is measured (R8): where it starts, less the slot's room before it (the slot, its
        // margins and the bar's gap), must be where the name started in view mode. A name anywhere else after
        // the slot (too far, or under the −) fails.
        const owner = el.closest('[data-node-id]')?.getAttribute('data-node-id') ?? 'page';
        const ss = getComputedStyle(slot!);
        const room = slot!.getBoundingClientRect().width + (parseFloat(ss.marginLeft) || 0) + (parseFloat(ss.marginRight) || 0) +
          (parseFloat(getComputedStyle(holder).columnGap) || 0);
        out[`${owner} unslotted title`] = { x: textPlace(el).left - room, y: textPlace(el).top };
        return;
      }
      add('unslotted title', el, true);
    });
    // A folder's icon slot (its icon in view mode, its tick box in edit mode: owner ruling 2026-11-19). A folder
    // with no icon has a slot in edit mode only (its name then starts after it, accepted): not measured.
    each('[data-folder-bar] .icon-slot:not(.no-icon), [data-folder-tab] .icon-slot:not(.no-icon)', 'folder icon', false);
    each('[data-folder-bar] .folder-controls button', 'folder button', false);
    each('[data-folder-bar] nav button, [data-page-bar]', 'page arrow', false);
    each('.tc-name', 'tile name', true);
    // A note tile with no icon draws its text as its title and body (Entry.svelte), not as a tile name.
    each('.tab-canvas .note-title', 'note tile title', true);
    each('.tab-canvas .note-body', 'note tile text', true);
    each('.tab-canvas [data-node-id]', 'tile or folder', false);
    each('.folder-collapsed-tile', 'minimised folder', false);
    each('.folder-collapsed-tile .collapsed-name', 'minimised folder name', true);
    each('[data-folder-notes-in-bar], .note-icon, .look-note, .bar-note', 'note', false);
    document.querySelectorAll('[data-recent-row] .recent-title, [data-recent-row] li, [data-recent-row] .recent-menu-btn').forEach((el) => add('recently used', el, false));
    return out;
  });
}

function expectSamePlaces(view: Places, edit: Places, what: string, editOnly?: RegExp) {
  const moved: string[] = [];
  const gone: string[] = [];
  for (const [k, a] of Object.entries(view)) {
    const b = edit[k];
    // (Comparing edit mode to view mode: what only edit mode draws, its notes, is not missed.)
    if (!b && editOnly?.test(k)) continue;
    if (!b) gone.push(k);
    else if (Math.abs(b.x - a.x) > SAME_PX || Math.abs(b.y - a.y) > SAME_PX)
      moved.push(`${k}: (${a.x.toFixed(1)}, ${a.y.toFixed(1)}) → (${b.x.toFixed(1)}, ${b.y.toFixed(1)})`);
  }
  expect(Object.keys(view).length, `${what}: something was measured`).toBeGreaterThan(0);
  expect.soft(moved, `${what}: moved between view and edit mode`).toEqual([]);
  expect.soft(gone, `${what}: shown in view mode, gone in edit mode`).toEqual([]);
}

/**
 * Open every sub-folder on the tab in place (this browser's view, kept in edit mode), level by level: a
 * closed folder inside an open one. A top-level closed folder stays as it is.
 */
async function openSubFolders(page: Page) {
  const opened = new Set<string>();
  for (let round = 0; round < 6; round++) {
    const next = await page.evaluate((done) => {
      for (const t of document.querySelectorAll('.tab-canvas .folder-collapsed-tile')) {
        const host = t.closest('[data-node-id]');
        const id = host?.getAttribute('data-node-id');
        if (!id || done.includes(id) || !host!.parentElement?.closest('[data-node-id]')) continue;
        if ((t as HTMLElement).getClientRects().length === 0) continue;
        return id;
      }
      return null;
    }, [...opened]);
    if (!next) return;
    opened.add(next);
    await page.locator(`.tab-canvas [data-node-id="${next}"] .folder-collapsed-tile`).first().click();
    // In edit mode the open waits out the double-click window: wait for it to be drawn open.
    await expect(page.locator(`.tab-canvas [data-open-in-place="${next}"]`).first()).toBeVisible();
    await flourishesDone(page);
  }
}

type DashDoc = { id: string; name: string; path: string; tabs: { id: string; name: string; root: { children: unknown[] } }[]; [k: string]: unknown };
type NodeDoc = { id: string; kind: string; shape?: string; content?: { children: NodeDoc[] }; root?: { children: NodeDoc[] } };

/** Import `dash` as a copy: every id prefixed, its own path and name. */
async function importCopy(page: Page, context: BrowserContext, dash: DashDoc, name: string, layoutVersion: number): Promise<Fixture & { tabs: string[] }> {
  const p = `eki${Date.now().toString(36)}${(seq++).toString(36)}`;
  const prefix = (n: NodeDoc) => {
    n.id = `${p}-${n.id}`;
    for (const c of (n.content ?? n.root)?.children ?? []) prefix(c);
  };
  prefix(dash as unknown as NodeDoc);
  for (const t of dash.tabs) prefix(t as unknown as NodeDoc);
  dash.path = `/${p}`;
  dash.name = name;
  const doc = {
    format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard',
    config: { layoutVersion, dashboards: [dash] }
  };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'copy.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  made = { id: dash.id };
  return { path: dash.path, id: (s: string) => `${p}-${s}`, tabs: dash.tabs.map((t) => t.name) };
}

const showcaseDoc = (): DashDoc =>
  JSON.parse(fs.readFileSync(path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../../backend/internal/configdoc/testdata/v3_showcase_export.json'), 'utf8'))
    .config.dashboards[0];

/** The Showcase with its Grid tab only, its nested folders drawn tab-shaped (the owner's copy) when `tabbed`. */
function showcaseGrid(tabbed: boolean): DashDoc {
  const dash = showcaseDoc();
  dash.tabs = dash.tabs.filter((t) => t.name === 'Grid');
  if (tabbed) {
    const shapes: Record<string, string> = { 'sc-f-l1': 'simple-tab', 'sc-f-l2': 'folder-open', 'sc-f-six': 'folder-flat', 'sc-f-slide': 'simple-tab' };
    const walk = (n: NodeDoc) => {
      if (shapes[n.id]) n.shape = shapes[n.id];
      for (const c of (n.content ?? n.root)?.children ?? []) walk(c);
    };
    for (const t of dash.tabs) walk(t as unknown as NodeDoc);
    // A background that fails to load (the owner's red ⓘ): edit mode's warning in the bar of a top-level
    // folder and of folders open in place, whose room is kept in both modes.
    const failing = { type: 'image', value: '/presets/no-such-picture.jpg', images: [], interval: 0, fit: 'cover', transition: 'fade', transitionDuration: 0, opacity: 1 };
    const withBg = new Set(['sc-f-l1', 'sc-f-l2', 'sc-f-l3']);
    const bg = (n: NodeDoc & { background?: unknown }) => {
      if (withBg.has(n.id)) n.background = failing;
      for (const c of (n.content ?? n.root)?.children ?? []) bg(c);
    };
    for (const t of dash.tabs) bg(t as unknown as NodeDoc);
  }
  return dash;
}

/**
 * Two note tiles with no icon (drawn as a title and body text, not as a tile name), so their text is measured
 * too: one on every tab, below everything on it, and one in the tab's first folder.
 */
function withNoteTiles(dash: DashDoc, layoutVersion: number): DashDoc {
  // A Medium tile is 4 x 4 cells of the 48-column grid: 2 x 2 in a 24-column (layout version 2) export.
  const span = layoutVersion >= 3 ? 4 : 2;
  let n = 0;
  const note = (order: number) => ({
    id: `note-${n++}`, kind: 'tile', type: 'note', name: 'A note', description: 'Text a note tile shows, measured in both modes.',
    size: 'medium', order
  });
  for (const t of dash.tabs) {
    const kids = t.root.children as (NodeDoc & { placement?: { y: number; h: number } })[];
    const bottom = Math.max(0, ...kids.map((k) => (k.placement ? k.placement.y + k.placement.h : 0)));
    kids.push({ ...note(kids.length), placement: { x: 0, y: bottom, w: span, h: span } } as never);
    const folder = kids.find((k) => k.kind === 'folder' && k.content);
    if (folder) folder.content!.children.push(note(folder.content!.children.length) as never);
  }
  return dash;
}

/** The first `n` link tiles of a dashboard document, in order (any tab, any folder depth). */
function linkTiles(dash: DashDoc, n: number): string[] {
  const out: string[] = [];
  const walk = (x: NodeDoc & { type?: string }) => {
    if (x.kind === 'tile' && x.type !== 'note' && x.type !== 'sshScript') out.push(x.id);
    for (const c of (x.content ?? x.root)?.children ?? []) walk(c);
  };
  for (const t of dash.tabs) walk(t as unknown as NodeDoc);
  return out.slice(0, n);
}

/** The seeded Sample, as the server holds it now (its layout version with it). */
async function sampleDoc(page: Page): Promise<{ dash: DashDoc; layoutVersion: number }> {
  const cfg = await (await page.request.get('/api/config')).json();
  const dash = cfg.dashboards.find((d: DashDoc) => d.path === '/sample');
  expect(dash, 'the seeded Sample is on the server').toBeTruthy();
  return { dash, layoutVersion: cfg.layoutVersion };
}

const fixtures: { label: string; doc: (page: Page) => Promise<{ dash: DashDoc; layoutVersion: number }> }[] = [
  { label: 'Sample (Imported)', doc: sampleDoc },
  { label: 'v3 Showcase › Grid', doc: async () => ({ dash: showcaseGrid(false), layoutVersion: 2 }) },
  { label: 'v3 Showcase › Grid, tab-shaped folders', doc: async () => ({ dash: showcaseGrid(true), layoutVersion: 2 }) }
];

test.describe('edit mode on or off moves nothing inside folders', () => {
  for (const fx of fixtures) {
    for (const width of [1920, 1280]) {
      test(`${width} px, ${fx.label}: every title, icon, button, tile name and note keeps its place`, async ({ page, context }) => {
        test.setTimeout(120_000);
        await page.setViewportSize({ width, height: 1080 });
        await page.goto('/');
        const { dash, layoutVersion } = await fx.doc(page);
        const copy = withNoteTiles(structuredClone(dash), layoutVersion);
        const f = await importCopy(page, context, copy, fx.label, layoutVersion);
        // This browser's "Recently used" row, on, with three of its tiles (it must not move either).
        const recent = { v: 1, d: { [copy.id]: linkTiles(copy, 3).map((id, i) => ({ id, count: 3 - i, last: Date.now() })) } };
        await page.evaluate((r) => {
          localStorage.setItem('hops_recent_on', 'on');
          localStorage.setItem('hops_recent_tiles', JSON.stringify(r));
        }, recent);
        await page.goto(f.path);
        await expect(page.locator('[data-recent-row] li')).toHaveCount(3);
        for (const tab of f.tabs) {
          if (f.tabs.length > 1) await page.getByRole('tab', { name: `Switch to ${tab} tab`, exact: true }).click();
          await expect(page.locator('.tab-canvas [data-node-id]').first()).toBeVisible();
          // Entering edit mode shows every folder as it starts (owner ruling 2026-11-19: folders opened inside
          // folders in view mode close first), so the sub-folders are opened in edit mode, and leaving it keeps
          // them open: both ways are measured.
          const view = await insidePlaces(page);
          await enterEdit(page);
          expectSamePlaces(view, await insidePlaces(page), `${tab}: entering edit mode`);
          await openSubFolders(page);
          const edit = await insidePlaces(page);
          await pencilOff(page).click();
          await expect(pencilOn(page)).toBeVisible();
          expectSamePlaces(edit, await insidePlaces(page), `${tab}: leaving edit mode`, / note(?: #\d+)?$/);
        }
      });
    }
  }
});

// Task 40 fix round 1 (I1, M6): a small folder whose bar holds a warning. The bar gives up its icon for its
// warnings when it is narrow; most warnings are drawn in edit mode only, so they are counted from the folder in
// both modes, and the name's start and the icon stay put. Owner ruling 2026-11-20 (Task 107), "Full name when
// viewing": view mode keeps no room for edit mode's warnings or handle (the name has it) and always shows the "−";
// edit mode may give the "−" up for its warnings on a narrow bar. At 1920 px a 4-cell folder's bar is in that range
// (a content box of about 119 px).
async function importSmall(page: Page, context: BrowserContext): Promise<Fixture> {
  const p = `eks${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const failing = { type: 'image', value: '/presets/no-such-picture.jpg', images: [], interval: 0, fit: 'cover', transition: 'fade', transitionDuration: 0, opacity: 1 };
  const folder = (fid: string, name: string, placement: { x: number; y: number; w: number; h: number }, n: number, extra: Record<string, unknown> = {}) => ({
    id: id(fid), kind: 'folder', name, icon: 'mdi:server', display: 'expanded', shape: 'rounded', size: 'medium', contentSize: 'medium',
    showTitle: true, placement, content: { children: Array.from({ length: n }, (_, i) => kid(id(`${fid}-k${i}`), `${name} ${i}`, i)) }, ...extra
  });
  const children = [
    folder('warn', 'Warning folder', { x: 0, y: 0, w: 2, h: 4 }, 3, { background: failing }),
    folder('tiny', 'Tiny folder', { x: 4, y: 0, w: 2, h: 2 }, 8),
    folder('plain', 'Plain folder', { x: 8, y: 0, w: 2, h: 4 }, 3)
  ];
  const dash = {
    id: id('dash'), name: `small ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
    tabs: [{ id: id('tab'), name: 'Main', order: 0, root: { columns: 24, children } }]
  };
  const doc = { format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard', config: { layoutVersion: 2, dashboards: [dash] } };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'small.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  made = { id: id('dash') };
  // The import enlarges a folder below its minimum, so the Tiny folder is then stored below it straight in
  // the database, as an older HOPS leaves one (Task 41: such a folder is kept as stored by every save).
  storeFolderBox(id('dash'), id('tiny'), TINY.w, TINY.h);
  const cfg = await (await page.request.get('/api/config')).json();
  const tiny = cfg.dashboards.find((d: { id: string }) => d.id === id('dash')).tabs[0].root.children.find((n: { id: string }) => n.id === id('tiny'));
  expect([tiny.placement.w, tiny.placement.h], 'the Tiny folder is stored below its minimum').toEqual([TINY.w, TINY.h]);
  return { path: `/${p}`, id };
}

/** The Tiny folder's stored box: well below the minimum of its eight Medium tiles. */
const TINY = { w: 8, h: 4 };

test.describe('a small folder with a warning in its bar moves nothing either', () => {
  for (const width of [1920, 1280]) {
    test(`${width} px: a failed background and a folder stored small keep their name, icon and "−" in place`, async ({ page, context }) => {
      await page.setViewportSize({ width, height: 1000 });
      const f = await importSmall(page, context);
      await page.goto(f.path);
      const warnBar = node(page, f.id('warn')).locator(':scope > .folder-header');
      await expect(warnBar).toBeVisible();
      // The background fails to load: the bar counts that warning in view mode too.
      await expect(warnBar).toHaveClass(/\bw1\b/);
      const view = await insidePlaces(page);
      expect(Object.keys(view).some((k) => /^\S+ (folder|unslotted) title/.test(k) && k.startsWith(`${f.id('warn')} `)), 'the warning folder\'s name is measured').toBe(true);
      // Owner K2: the Tiny folder's bar holds its red mark and its fix (a normal control) in edit mode. View mode
      // keeps no room for them (owner ruling 2026-11-20): nothing of them is laid out, and its "−" shows.
      const tinyBar = node(page, f.id('tiny')).locator(':scope > .folder-header');
      const tinyNotes = tinyBar.locator(':scope > .bar-box-notes').first();
      // (Its red mark itself may show in view mode, where its notes have no room in its body: that is a note, not room.)
      expect(await tinyBar.locator('.bar-notes-room, .bar-fix-room').evaluateAll((els) => els.filter((e) => getComputedStyle(e).display !== 'none').length), 'view mode lays out no room for edit mode\'s notes or fix').toBe(0);
      await expect(tinyBar.locator(':scope > .folder-controls')).toBeVisible();
      await enterEdit(page);
      // Edit mode draws the warning in the bar: the case is really exercised.
      await expect(warnBar.locator('.bg-failed-badge')).toBeVisible();
      // N1: the Tiny folder, stored below its minimum, shows its red note with "Make this folder big enough" in edit
      // mode, and its title, its icon, its "−" and its tiles were measured (the places are compared below).
      await expect(node(page, f.id('tiny')).getByRole('button', { name: 'Make this folder big enough' }).first()).toBeVisible();
      await expect(tinyNotes).toBeVisible();
      // The tick box takes the icon's slot (no view-mode room of its own): the Tiny folder keeps its title's start
      // and its icon at both widths; its "−" keeps its place where edit mode still has room for it.
      for (const what of ['folder title', 'folder icon', 'folder button']) {
        expect(Object.keys(view).some((k) => k.startsWith(`${f.id('tiny')} ${what}`)), `the Tiny folder's ${what} is measured`).toBe(true);
      }
      expect(Object.keys(view).filter((k) => k.startsWith(`${f.id('tiny')}-k`) && k.includes('tile name')).length, 'the Tiny folder\'s tile names are measured').toBeGreaterThan(0);
      // Edit mode may give up a narrow bar's "−" for its warnings (view mode always shows it): only that may be gone,
      // and the Tiny folder's red mark (shown in both modes) may then move right-to-left into the room the "−" had
      // (never more than the "−" and its gap: 24 + 8 px), and nowhere else.
      const edit = await insidePlaces(page);
      const tinyNote = Object.keys(view).filter((k) => k.startsWith(`${f.id('tiny')} note`));
      for (const k of tinyNote) {
        const a = view[k], b = edit[k];
        expect(b, `${k} is shown in edit mode too`).toBeDefined();
        expect(b.x - a.x, `${k}: moves left by at most the "−" and its gap`).toBeLessThanOrEqual(SAME_PX);
        expect(a.x - b.x, `${k}: moves left by at most the "−" and its gap`).toBeLessThanOrEqual(32 + SAME_PX);
        expect(Math.abs(b.y - a.y), `${k}: same height`).toBeLessThanOrEqual(SAME_PX);
        delete view[k]; delete edit[k];
      }
      // Its "−", where edit mode still draws it. Edit mode gives it up where the bar can't hold the icon, the name's
      // least width with the handle's end room, the mark and its fix and the "−" (Task 117: at 1280 px the Tiny
      // folder's bar was 8 px over-full and drew its "−" into its padding; now it gives way there). Where it is
      // drawn it may sit right of its view-mode place by at most the bar's 16 px padding, never outside the
      // folder, and nowhere else.
      const tinyBtn = Object.keys(view).filter((k) => k.startsWith(`${f.id('tiny')} folder button`) && edit[k]);
      // Never vacuous: at 1920 px the Tiny folder's edit-mode bar holds its "−" (checked below); at 1280 px it gives
      // it up (Task 117: its bar was 8 px over-full), and its bar draws no "−".
      if (width === 1920) expect(tinyBtn.length, 'at 1920 px the Tiny folder\'s "−" is drawn in edit mode, and checked').toBeGreaterThan(0);
      else {
        expect(tinyBtn.length, 'at 1280 px the Tiny folder\'s edit-mode bar gives up its "−"').toBe(0);
        await expect(tinyBar.locator(':scope > .folder-controls')).toBeHidden();
      }
      const tinyRight = (await node(page, f.id('tiny')).boundingBox())!;
      for (const k of tinyBtn) {
        const a = view[k], b = edit[k];
        expect(b.x - a.x, `${k}: in edit mode at most the bar's padding right of view mode`).toBeLessThanOrEqual(16 + SAME_PX);
        expect(a.x - b.x, `${k}: never left of its view-mode place`).toBeLessThanOrEqual(SAME_PX);
        expect(b.x + 24, `${k}: inside the folder`).toBeLessThanOrEqual(tinyRight.x + tinyRight.width + SAME_PX);
        expect(Math.abs(b.y - a.y), `${k}: same height`).toBeLessThanOrEqual(SAME_PX);
        delete view[k]; delete edit[k];
      }
      expectSamePlaces(view, edit, 'entering edit mode', /^\S+ folder button(?: #\d+)?$/);
      for (const k of tinyNote) delete view[k];
      await pencilOff(page).click();
      await expect(pencilOn(page)).toBeVisible();
      expectSamePlaces(view, await insidePlaces(page), 'leaving edit mode');
    });
  }

  // M6, changed by the owner's ruling 2026-11-20 (Task 107, "Full name when viewing"): in view mode the "−" always
  // shows, even on a very narrow bar (the name gives way first); the folder is also minimised by its name, whose
  // target stays at least 24 px wide.
  test('a very narrow bar shows its "−" in view mode, and still has a name to click, at least 24 px wide', async ({ page, context }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    const f = await importSmall(page, context);
    await page.goto(f.path);
    const bar = node(page, f.id('plain')).locator(':scope > .folder-header');
    await expect(bar).toBeVisible();
    await bar.evaluate((el) => { (el as HTMLElement).style.width = '90px'; });
    await expect(bar.locator('.folder-controls')).toBeVisible();
    const ctl = (await bar.locator('.folder-controls').boundingBox())!, barBox = (await bar.boundingBox())!;
    expect(ctl.x + ctl.width, 'the "−" is inside the bar').toBeLessThanOrEqual(barBox.x + barBox.width + 0.5);
    const close = bar.locator('.title-close');
    await expect(close).toBeVisible();
    expect((await close.boundingBox())!.width, 'the name\'s target').toBeGreaterThanOrEqual(24);
    await close.click();
    await expect(node(page, f.id('plain')).locator('.folder-collapsed-tile')).toBeVisible();
  });
});

// Task 40 re-review N2 and N4: a tab-shaped folder's tick box (edit mode) is placed outside its tab's text, off the
// tab's left edge for a folder open in place. It must not be clipped by anything around it, nor lie over a
// neighbouring tile or folder; and every folder's tick box keeps a 24 x 24 px target (its ::before), however small
// it is drawn. Measured on the Showcase Grid tab with its nested folders drawn tab-shaped, at 1920 and 1280 px.
// Coordinator ruling 2026-11-19 (R1): swept down to the smallest cells (16, 20 and 24 px: one-cell chrome, bars
// under 24 px), with folders open in place one inside another: no two tick boxes touch, none leaves its folder
// (no rise), none covers a parent's title or controls or an inner item's content.
const TICK_SWEEP: { width: number; cell?: number }[] = [{ width: 1920 }, { width: 1280 }, { width: 1229, cell: 24 }, { width: 1037, cell: 20 }, { width: 900, cell: 16 }];
test.describe('a folder\'s tick box: not clipped, over no neighbour, a 24 px target', () => {
  for (const { width, cell } of TICK_SWEEP) for (const tabbed of [true, false]) {
    test(`${width} px${cell ? ` (${cell} px cells)` : ''}, ${tabbed ? 'tab-shaped ' : ''}folders on a tab and open in place`, async ({ page, context }) => {
      test.setTimeout(90_000);
      await page.setViewportSize({ width, height: 1080 });
      await page.goto('/');
      const f = await importCopy(page, context, showcaseGrid(tabbed), 'tick boxes', 2);
      await page.goto(f.path);
      await expect(page.locator('.tab-canvas [data-node-id]').first()).toBeVisible();
      if (cell === 16) {
        // The narrowest grid (16 px cells): a canvas just over the grid's start (769 px), as folder-drag finds it.
        const canvas = (await page.locator('.tab-canvas').first().boundingBox())!.width;
        await page.setViewportSize({ width: Math.round(width - (canvas - 769)), height: 1080 });
        await expect.poll(async () => (await page.locator('.tab-canvas').first().boundingBox())!.width).toBeLessThan(780);
      }
      // Folders opened inside folders close on entering edit mode (one state): they are opened in edit mode.
      await enterEdit(page);
      await openSubFolders(page);
      await page.mouse.move(0, 0);
      await flourishesDone(page);
      if (cell) {
        const cells = await page.evaluate(() => [...document.querySelectorAll('.folder.inplace.cells')].map((e) => parseFloat(getComputedStyle(e).getPropertyValue('--nest-cell'))));
        expect(cells.length, 'folders open in place on cells were drawn').toBeGreaterThan(0);
        for (const c of cells) expect(Math.abs(c - cell), `the cells are about ${cell} px (${c})`).toBeLessThanOrEqual(1.5);
      }
      const m = await page.evaluate(() => {
        const onTab = [...document.querySelectorAll('.folder.open.tabbed > .folder-header:not(.flat) > .shape-tab > .icon-slot > .tick-box')];
        const inPlace = [...document.querySelectorAll('.inplace-header.tabbed > .shape-tab > .icon-slot > .tick-box')];
        const tabbed = [...onTab, ...inPlace];
        const all = [...document.querySelectorAll('.icon-slot > .tick-box')];
        const minimised = [...document.querySelectorAll('.tab-canvas .folder-slot > .tick-box')];
        const clipped: string[] = [];
        const over: string[] = [];
        const covers: string[] = [];
        const overInner: string[] = [];
        const meets = (a: DOMRect, b: DOMRect) => Math.min(a.right, b.right) - Math.max(a.left, b.left) > 0.5 && Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top) > 0.5;
        const notSized: string[] = [];
        const outside: string[] = [];
        // A tick box's target: its ::before (24 px wide; on a thin in-place bar, from the folder's top edge down to
        // its first inner row at most, as its −'s: review N2), as a page rectangle.
        const targetOf = (e: Element) => {
          const b = e.getBoundingClientRect();
          const cs = getComputedStyle(e, '::before');
          const m = /matrix\(([^)]+)\)/.exec(cs.transform);
          const [tx, ty] = m ? m[1].split(',').slice(4).map(Number) : [0, 0];
          const w = parseFloat(cs.width), h = parseFloat(cs.height);
          // (left / top are from the box's padding edge: inside its border.)
          const own = getComputedStyle(e);
          return new DOMRect(b.left + parseFloat(own.borderLeftWidth) + parseFloat(cs.left) + tx, b.top + parseFloat(own.borderTopWidth) + parseFloat(cs.top) + ty, w, h);
        };
        for (const el of all) {
          const folder = el.closest('[data-node-id]')!;
          const id = folder.getAttribute('data-node-id');
          const r = el.getBoundingClientRect();
          // One size everywhere (24 px, as a tile's), and fully inside its own folder.
          // 24 x 24 px; on phone-sized cells (owner ruling 2026-11-19), a folder open in place's bar too thin for it
          // (under 15.5 px) draws it smaller, square, inside the bar; its target (::before) is always 24 x 24 px.
          const hb = el.closest('.inplace-header')?.getBoundingClientRect();
          const thin = !!hb && el.closest('.folder.inplace.cells') && hb.height < 15.5;
          if (thin) {
            if (Math.abs(r.width - r.height) > 0.5 || r.top < hb!.top - 0.5 || r.bottom > hb!.bottom + 0.5) notSized.push(`${id}: ${r.width.toFixed(1)} x ${r.height.toFixed(1)} not inside its ${hb!.height.toFixed(1)} px bar`);
          } else if (Math.abs(r.width - 24) > 0.5 || Math.abs(r.height - 24) > 0.5) notSized.push(`${id}: ${r.width.toFixed(1)} x ${r.height.toFixed(1)}`);
          const t = targetOf(el);
          const fr = folder.getBoundingClientRect();
          // Its target: 24 px wide. On a folder open in place on cells (a bar under 24 px), as its −'s: from the
          // folder's top edge, 24 px tall or down to where its first inner row starts, whichever is less. Elsewhere
          // 24 x 24 px over the drawn box.
          if (t.width < 23.5) notSized.push(`${id}: target ${t.width.toFixed(1)} px wide`);
          if (el.closest('.folder.inplace.cells')) {
            const firstRow = Math.min(...[...folder.querySelectorAll(':scope > .inplace-body [data-node-id]')].map((n) => n.getBoundingClientRect().top), fr.top + 24);
            if (Math.abs(t.top - fr.top) > 0.5) notSized.push(`${id}: target starts ${(t.top - fr.top).toFixed(1)} px from its folder's top`);
            if (t.height < Math.min(24, firstRow - fr.top) - 0.5) notSized.push(`${id}: target ${t.height.toFixed(1)} px tall`);
          } else {
            if (t.height < 23.5) notSized.push(`${id}: target ${t.height.toFixed(1)} px tall`);
            if (t.left > r.left + 0.5 || t.right < r.right - 0.5 || t.top > r.top + 0.5 || t.bottom < r.bottom - 0.5) notSized.push(`${id}: target does not cover the box`);
          }
          // Inside its folder, on every side, the drawn box and its target (no box rises into its parent: R1, N2).
          if (r.left < fr.left - 0.5 || r.right > fr.right + 0.5 || r.top < fr.top - 0.5 || r.bottom > fr.bottom + 0.5) outside.push(`${id}: tick box outside its folder`);
          if (t.left < fr.left - 0.5 || t.right > fr.right + 0.5 || t.top < fr.top - 0.5 || t.bottom > fr.bottom + 0.5) outside.push(`${id}: its target reaches outside its folder`);
          // Clipped: any ancestor that clips its overflow and does not hold the whole drawn box.
          for (let a = el.parentElement; a && a !== document.body; a = a.parentElement) {
            const cs = getComputedStyle(a);
            if ([cs.overflowX, cs.overflowY].every((o) => o === 'visible')) continue;
            const b = a.getBoundingClientRect();
            const out = Math.max(b.left - r.left, r.right - b.right, b.top - r.top, r.bottom - b.bottom);
            if (out > 0.5) clipped.push(`${id}: ${out.toFixed(1)} px outside ${a.className || a.tagName}`);
          }
          // Over its own name, notes or warnings, or its edit handle: never (measured). Its icon is under it by
          // design (kept unseen in the slot for its width).
          const bar = el.closest('.folder-header, .inplace-header')!;
          for (const part of bar.querySelectorAll('.title-text, .look-note, .bar-box-notes, .bg-failed-badge, .note-icon, .edit-handle, .max-readout')) {
            const q = part.getBoundingClientRect();
            if (q.width === 0 || Math.min(r.bottom, q.bottom) - Math.max(r.top, q.top) <= 0.5) continue;
            const x = Math.min(r.right, q.right) - Math.max(r.left, q.left);
            if (x > 0.5) covers.push(`${id}: ${x.toFixed(1)} px over its ${part.className.toString().split(' ')[0]} tick ${Math.round(r.left)}-${Math.round(r.right)} part ${Math.round(q.left)}-${Math.round(q.right)} ${part.closest('.folder-header, .inplace-header')!.className}`);
          }
          // Over a neighbour: any tile or folder that is not this folder, inside it, or around it.
          for (const n of document.querySelectorAll('.tab-canvas [data-node-id]')) {
            if (n === folder || n.contains(folder) || folder.contains(n)) continue;
            if (meets(r, n.getBoundingClientRect())) over.push(`${id} over ${n.getAttribute('data-node-id')}`);
          }
          // Over its own items (I4, coordinator ruling): a folder open in place on small cells has a bar under
          // 24 px and its chrome is one cell (ruling E), so the box may reach its first inner item's edge (its
          // border or padding), never that item's content: any text, icon, picture or control drawn in it.
          const content = (n: Element) =>
            [...n.querySelectorAll('*')].filter((e) => {
              if (e.closest('[data-tick-box]') === el) return false;
              if (e.matches('svg, img, input, select, [data-edit-handle], [data-tick-box], button:not(.entry):not(.folder-collapsed-tile)')) return true;
              return [...e.childNodes].some((c) => c.nodeType === Node.TEXT_NODE && (c.textContent ?? '').trim() !== '');
            });
          // (The target, which holds the drawn box: no tap meant for the folder lands on an inner item's content.)
          for (const n of folder.querySelectorAll('[data-node-id]')) {
            if (!meets(t, n.getBoundingClientRect())) continue;
            for (const c of content(n)) {
              const cr = c.getBoundingClientRect();
              if (cr.width > 0 && cr.height > 0 && meets(t, cr))
                overInner.push(`${id} over ${n.getAttribute('data-node-id')}'s ${c.tagName.toLowerCase()}.${String(c.getAttribute('class') ?? '').split(' ')[0]} (bar ${bar.getBoundingClientRect().height.toFixed(1)} px)`);
            }
          }
        }
        // A minimised folder's tick box: 24 px as a tile's (I1), clear of its name.
        for (const el of minimised) {
          const host = el.parentElement!;
          const id = host.getAttribute('data-node-id');
          const r = el.getBoundingClientRect();
          if (Math.abs(r.width - 24) > 0.5 || Math.abs(r.height - 24) > 0.5) notSized.push(`${id}: ${r.width.toFixed(1)} x ${r.height.toFixed(1)}`);
          for (const part of host.querySelectorAll('.collapsed-name')) {
            const q = part.getBoundingClientRect();
            if (q.width > 0 && meets(r, q)) covers.push(`${id}: a minimised folder's tick box over its name`);
          }
        }
        // Two tick boxes never touch (they are tap targets on a phone): every tick box on the tab, folders' and tiles'.
        const touching: string[] = [];
        const boxes = [...document.querySelectorAll('.tab-canvas [data-tick-box]')].map((e) => ({ id: e.closest('[data-node-id]')?.getAttribute('data-node-id'), r: e.getBoundingClientRect() }));
        for (let i = 0; i < boxes.length; i++) for (let j = i + 1; j < boxes.length; j++) {
          const a = boxes[i].r, b = boxes[j].r;
          if (Math.min(a.right, b.right) - Math.max(a.left, b.left) > 0 && Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top) > 0) touching.push(`${boxes[i].id} and ${boxes[j].id}`);
        }
        // No target overlaps another target (a tap always lands on one tick box).
        const targets = [...document.querySelectorAll('.tab-canvas [data-tick-box]')].map((e) => ({ id: e.closest('[data-node-id]')?.getAttribute('data-node-id'), r: targetOf(e) }));
        for (let i = 0; i < targets.length; i++) for (let j = i + 1; j < targets.length; j++) {
          if (meets(targets[i].r, targets[j].r)) touching.push(`targets of ${targets[i].id} and ${targets[j].id}`);
        }
        return { onTab: onTab.length, inPlace: inPlace.length, tabbed: tabbed.length, all: all.length, clipped, over, covers, notSized, outside, overInner, touching };
      });
      // Both kinds are measured on their own: N2's fault was in the in-place tab.
      if (tabbed) {
        expect(m.onTab, 'tab-shaped folders\' tick boxes on the tab were measured').toBeGreaterThan(0);
        expect(m.inPlace, 'in-place tab-shaped folders\' tick boxes were measured').toBeGreaterThan(0);
      }
      expect(m.all, 'every tick box was measured').toBeGreaterThan(m.tabbed);
      expect.soft(m.clipped, 'a folder\'s tick box is clipped').toEqual([]);
      expect.soft(m.over, 'a folder\'s tick box lies over a neighbour').toEqual([]);
      expect.soft(m.notSized, 'a folder\'s tick box is not 24 x 24 px').toEqual([]);
      expect.soft(m.outside, 'a folder\'s tick box lies outside its folder').toEqual([]);
      expect.soft(m.touching, 'two tick boxes touch').toEqual([]);
      expect.soft(m.covers, 'a folder\'s tick box lies over its name, notes or handle').toEqual([]);
      expect.soft(m.overInner, 'a folder\'s tick box lies over the content of one of its own items').toEqual([]);
    });
  }
});
