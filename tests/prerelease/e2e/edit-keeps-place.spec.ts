import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, flourishesDone } from '../helpers';

// Entering or leaving edit mode keeps your place (the owner's finding, 2026-11-15): on a long
// dashboard, scrolled down, turning edit mode on or off (the pencil), saving, discarding or the idle
// timeout must leave the tile under your eyes where it was, not jump the view back to the top.
// A folder open on the page keeps the page of its items it shows, too.
//
// What is checked is the tile's place on screen (its bounding box), not the scroll offset: the
// edit toolbar floats and takes no layout room, so the tile stays put within a few pixels.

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
