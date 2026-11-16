import { test, expect, type Page, type BrowserContext, type Locator } from './fixtures';
import { getCsrfToken } from '../helpers';

// One size slider, five stops (Small, Small+, Medium, Medium+, Large) for a tile, a closed
// folder and a folder's contents. On a 1920 px screen the tab grid is 48 cells across its drawn width (1856 px,
// less a classic scrollbar's reserved gutter), so a size of `span` cells is span x that width / 48 px square.
// Synthetic data only.

test.use({ viewport: { width: 1920, height: 1100 } });

const SIZES = [
  { key: 'small', name: 'Small', span: 2 },
  { key: 'smallplus', name: 'Small+', span: 3 },
  { key: 'medium', name: 'Medium', span: 4 },
  { key: 'mediumplus', name: 'Medium+', span: 6 },
  { key: 'large', name: 'Large', span: 8 }
] as const;

const made: string[] = [];
type Child = Record<string, unknown>;
let seq = 0;

const kid = (id: string, name: string, extra: Child = {}): Child => ({
  id, kind: 'tile', type: 'link', name, url: `https://${name.toLowerCase().replace(/[^a-z0-9]+/g, '-')}.example.lan/`,
  icon: 'mdi:lan', openMode: 'newtab', size: 'medium', order: 0, ...extra
});

async function importDash(page: Page, context: BrowserContext, children: (id: (s: string) => string) => Child[]) {
  const p = `sz${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  // The layout version the running server writes, never a hard-coded one.
  const cfg = await (await page.request.get('/api/config')).json();
  const layoutVersion = cfg.layoutVersion;
  expect(typeof layoutVersion, 'GET /api/config names its layoutVersion').toBe('number');
  const dash = {
    id: id('dash'), name: `sizes ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: {
      statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null,
      editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null
    },
    tabs: [{ id: id('tab'), name: 'Main', order: 0, root: { columns: 48, children: children(id) } }]
  };
  const doc = {
    format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard',
    config: { layoutVersion, dashboards: [dash] }
  };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'sz.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  made.push(id('dash'));
  return { path: `/${p}`, id };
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
async function size(l: Locator) {
  const b = await l.boundingBox();
  if (!b) throw new Error('no box');
  return b;
}
// An edit glides each changed box from its old place to its new one (the editor's flourish, GLIDE_MS 1.5 s): measure
// once every finite animation on the page has finished, never mid-glide. (Waiting two frames first lets a glide that
// starts on the next frame be counted.)
async function settled(page: Page) {
  await page.evaluate(async () => {
    await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));
    const finite = document.getAnimations().filter((a) => a.effect?.getComputedTiming().endTime !== Infinity);
    await Promise.allSettled(finite.map((a) => a.finished));
  });
}

/**
 * The tab grid's cell, from the grid's own drawn width (48 cells): the page's usable width, which a classic
 * scrollbar's reserved gutter (html scrollbar-gutter: stable) narrows, never the window's.
 */
async function cellOf(page: Page) {
  const w = (await page.locator('.tab-canvas').first().boundingBox())!.width;
  return w / 48;
}

async function expectSquare(page: Page, b: { width: number; height: number }, cells: number, what: string) {
  const px = cells * (await cellOf(page));
  expect(Math.abs(b.width - px), `${what}: width ${b.width} vs ${px}`).toBeLessThanOrEqual(0.5);
  expect(Math.abs(b.height - px), `${what}: height ${b.height} vs ${px}`).toBeLessThanOrEqual(0.5);
}

async function enterEdit(page: Page) {
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
}
async function saveDraft(page: Page) {
  const save = page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: /Save/ });
  await expect(save).toBeEnabled();
  const saved = page.waitForResponse((r) => r.request().method() === 'PUT' && /\/api\/dashboards\//.test(r.url()));
  await save.click();
  const r = await saved;
  expect(r.status(), await r.text()).toBe(200);
  await expect(page.getByRole('status').filter({ hasText: 'Unsaved changes' })).toHaveCount(0);
}
async function openEdit(page: Page, id: string, dialogName: string) {
  await node(page, id).click({ button: 'right', position: { x: 12, y: 12 } });
  await page.getByRole('menuitem', { name: 'Edit' }).click();
  const dlg = page.getByRole('dialog', { name: dialogName });
  await expect(dlg).toBeVisible();
  return dlg;
}

test('a tile takes each of the five sizes from the slider, square, and keeps it after a reload', async ({ page, context }) => {
  const f = await importDash(page, context, (id) => [kid(id('t'), 'Sized', { size: 'medium', placement: { x: 4, y: 2, w: 4, h: 4 } })]);
  await page.goto(f.path);
  await expect(node(page, f.id('t'))).toBeVisible();
  await enterEdit(page);
  for (const s of SIZES) {
    const dlg = await openEdit(page, f.id('t'), 'Edit tile');
    const slider = dlg.getByRole('slider', { name: 'Size' });
    await slider.fill(String(SIZES.indexOf(s)));
    await expect(slider).toHaveAttribute('aria-valuetext', s.name);
    await dlg.getByRole('button', { name: /^Save/ }).click();
    await expect(dlg).toBeHidden();
    await settled(page);
    await expectSquare(page, await size(node(page, f.id('t'))), s.span, `${s.name} in edit mode`);
  }
  await saveDraft(page);
  await page.reload();
  await expect(node(page, f.id('t'))).toBeVisible();
  await expectSquare(page, await size(node(page, f.id('t'))), 8, 'Large after reload');
});

test('each size, saved, draws the same square after a reload', async ({ page, context }) => {
  const f = await importDash(page, context, (id) =>
    SIZES.map((s, i) => kid(id(s.key), s.name, { size: s.key, placement: { x: 0, y: i * 9, w: s.span, h: s.span } })));
  await page.goto(f.path);
  for (const s of SIZES) await expectSquare(page, await size(node(page, f.id(s.key))), s.span, s.name);
});

test('arrow keys on the slider step one size, and the names sit under stops 0, 2 and 4', async ({ page, context }) => {
  const f = await importDash(page, context, (id) => [kid(id('t'), 'Keys', { size: 'medium', placement: { x: 0, y: 0, w: 4, h: 4 } })]);
  await page.goto(f.path);
  await enterEdit(page);
  const dlg = await openEdit(page, f.id('t'), 'Edit tile');
  const slider = dlg.getByRole('slider', { name: 'Size' });
  await slider.focus();
  await page.keyboard.press('ArrowRight');
  await expect(slider).toHaveAttribute('aria-valuetext', 'Medium+');
  await page.keyboard.press('ArrowLeft');
  await page.keyboard.press('ArrowLeft');
  await expect(slider).toHaveAttribute('aria-valuetext', 'Small+');
  for (const name of ['Small', 'Medium', 'Large']) await expect(dlg.getByText(name, { exact: true }).first()).toBeVisible();
});

test('a folder: contents at Medium+ draw items 6 cells square; its closed size and contents size are separate sliders', async ({ page, context }) => {
  const f = await importDash(page, context, (id) => [{
    id: id('f'), kind: 'folder', name: 'Box', display: 'expanded', shape: 'rounded', size: 'medium', contentSize: 'medium',
    placement: { x: 0, y: 0, w: 24, h: 16 },
    content: { children: [kid(id('a'), 'Aa'), kid(id('b'), 'Bb')] }
  }]);
  await page.goto(f.path);
  await expect(node(page, f.id('f'))).toBeVisible();
  await enterEdit(page);
  const dlg = await openEdit(page, f.id('f'), 'Edit folder');
  await dlg.getByRole('slider', { name: 'Contents size' }).fill('3');
  await dlg.getByRole('slider', { name: 'Size when minimised' }).fill('1');
  await expect(dlg.getByRole('slider', { name: 'Contents size' })).toHaveAttribute('aria-valuetext', 'Medium+');
  await expect(dlg.getByRole('slider', { name: 'Size when minimised' })).toHaveAttribute('aria-valuetext', 'Small+');
  await dlg.getByRole('button', { name: /^Save/ }).click();
  await expect(dlg).toBeHidden();
  await settled(page);
  await expectSquare(page, await size(node(page, f.id('a'))), 6, 'a Medium+ item in the folder');
  await saveDraft(page);
  await page.reload();
  await expect(node(page, f.id('a'))).toBeVisible();
  await expectSquare(page, await size(node(page, f.id('a'))), 6, 'a Medium+ item after a reload');
  const cfg = await (await page.request.get('/api/config')).json();
  const saved = cfg.dashboards.find((d: { id: string }) => d.id === f.id('dash')).tabs[0].root.children.find((n: { id: string }) => n.id === f.id('f'));
  expect(saved).toMatchObject({ contentSize: 'mediumplus', size: 'smallplus' });
});
