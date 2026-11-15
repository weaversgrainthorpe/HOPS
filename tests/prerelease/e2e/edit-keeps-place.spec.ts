import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, flourishesDone } from '../helpers';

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
  // The touch layout (a stacked tab, under 768 px), still wide enough for the pencil (hidden at 480 px
  // and under; the phone-width case is the idle-timeout test below).
  { label: 'touch layout', size: { width: 600, height: 900 } }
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

test.describe('edit mode keeps your place (phone width)', () => {
  test.use({ viewport: { width: 600, height: 900 } });

  // A phone has no pencil (hidden at 480 px and under): edit mode started on a wider screen ends there
  // by the idle timeout, which must keep the place too.
  test('the idle timeout on a phone-width screen keeps the tile where it was', async ({ page, context }) => {
    await page.clock.install();
    const f = await importTall(page, context);
    await page.goto(f.path);
    await expect(node(page, f.id('target'))).toBeVisible();
    await enterEdit(page);
    await page.setViewportSize({ width: 390, height: 844 });
    await flourishesDone(page);
    await page.evaluate((sel) => {
      const el = document.querySelector(sel)!;
      window.scrollBy(0, el.getBoundingClientRect().top - 280);
    }, `[data-node-id="${f.id('target')}"]`);
    expect(await page.evaluate(() => window.scrollY), 'the page scrolled down').toBeGreaterThan(500);
    const before = await targetTop(page, f);
    await page.clock.fastForward('16:00');
    await expect(toolbar(page)).toHaveCount(0);
    await expectInPlace(page, f, before, 'the idle timeout at phone width');
  });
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
    // The touch layout (a stacked tab, under 768 px), wide enough for the pencil.
    { label: 'touch layout 600 px', size: { width: 600, height: 900 } }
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
    await openLevel2(page, f);
    const before = await folderLook(page, f.id('l1'));
    await enterEdit(page);
    expectSameLook(before, await folderLook(page, f.id('l1')), 'entering edit mode');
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
      await openLevel2(page, f);
      const before = await folderLook(page, f.id('l1'));
      // Drawn at its stored rows (as the server keeps it: the import may have raised it to its minimum), not taller.
      const cfg = await (await page.request.get('/api/config')).json();
      const dash = cfg.dashboards.find((d: { path: string }) => d.path === f.path);
      const rows: number = dash.tabs[0].root.children.find((n: { id: string }) => n.id === f.id('l1')).placement.h;
      const cell = (await page.locator('.tab-canvas').first().boundingBox())!.width / 48;
      expect(Math.abs(before.box.height - rows * cell), `drawn at its stored ${rows} rows (${rows * cell} px), not taller`).toBeLessThanOrEqual(2);
      await enterEdit(page);
      expectSameLook(before, await folderLook(page, f.id('l1')), 'entering edit mode');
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
