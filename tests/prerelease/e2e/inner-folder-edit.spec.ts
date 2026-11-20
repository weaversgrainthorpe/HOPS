import { test, expect, type Page, type BrowserContext, type Locator } from './fixtures';
import { getCsrfToken, flourishesDone, folderButtonName } from '../helpers';

// 3.2 batch D3 (R3, R1, R4, R5): edit mode draws a folder inside a folder at its maximum — a dashed
// outline with handles that set it (snapped to its tiles, stopping at its minimum and at its parent,
// never a "too small" or "no room" message); pencils work at every open depth; a tile dragged from the
// tab drops into an open inner folder, between its items or onto its next page. Saved and reloaded,
// view mode draws the stored maximum. In a REAL browser at 1280 and 1024, animations On.

let seq = 0;
const made: string[] = [];
type Child = Record<string, unknown>;
type AnyNode = { id: string; maxTiles?: { cols: number; rows: number }; content?: { children: AnyNode[] } };

const kid = (id: string, name: string, extra: Child = {}): Child => ({
  id, kind: 'tile', type: 'link', name, url: `https://${name.toLowerCase()}.example.lan/`, icon: 'mdi:lan',
  openMode: 'newtab', size: 'medium', order: 0, ...extra
});
const folder = (id: string, name: string, box: { x: number; y: number; w: number; h: number } | null, children: Child[], extra: Child = {}): Child => ({
  id, kind: 'folder', name, display: 'expanded', shape: 'rounded', size: 'medium', contentSize: 'medium',
  ...(box ? { placement: box } : {}), content: { children }, ...extra
});
const tile = (id: string, name: string, x: number, y: number): Child => kid(id, name, { placement: { x, y, w: 4, h: 4 } });
const kids = (id: (s: string) => string, n: number, prefix: string) =>
  Array.from({ length: n }, (_, i) => kid(id(`${prefix.toLowerCase()}${i + 1}`), `${prefix}${i + 1}`));

/** Import one dashboard on the 3.2 grid (48 columns, layoutVersion 3), one Main tab. */
async function importDash(page: Page, context: BrowserContext, children: (id: (s: string) => string) => Child[]) {
  const p = `d3e${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const dash = {
    id: id('dash'), name: `edit ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: {
      statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null,
      editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null
    },
    tabs: [{ id: id('tab'), name: 'Main', order: 0, root: { columns: 48, children: children(id) } }]
  };
  const doc = {
    format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard',
    config: { layoutVersion: 3, dashboards: [dash] }
  };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'd3e.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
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
const inPlace = (scope: Page | Locator, id: string) => scope.locator(`[data-open-in-place="${id}"]`).first();
/** The inner folder's items shown on its page (its own, not deeper ones). */
const shownIn = (f: Locator) => f.locator(':scope > .inplace-body > .page [data-container-id] > [data-node-id]');
/** Every flourish and every finite animation (1.5–2 s with animations On) has ended: boxes at rest. */
async function settled(page: Page) {
  await flourishesDone(page);
  await page.evaluate(() =>
    Promise.all(document.getAnimations().filter((a) => a.effect?.getComputedTiming().iterations !== Infinity).map((a) => a.finished.catch(() => null)))
  );
}
const rect = async (l: Locator) => {
  const b = await l.boundingBox();
  if (!b) throw new Error('no box');
  return b;
};
/** Open the dashboard and enter edit mode; any page error fails the test. */
async function openEditing(page: Page, path: string, first: string): Promise<string[]> {
  const errors: string[] = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.goto(path);
  await expect(node(page, first)).toBeVisible();
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
  await settled(page);
  return errors;
}
/** Open a closed folder (inside a folder) in edit mode: a click opens it once the double-click window passes. */
async function openSub(page: Page, id: string) {
  await node(page, id).locator('.folder-collapsed-tile').click();
  await expect(inPlace(page, id)).toBeVisible();
  await settled(page);
}
/** Press at (x0, y0) and travel in small steps to (x1, y1), as a person does (no release). */
async function dragTo(page: Page, x0: number, y0: number, x1: number, y1: number, press = true) {
  if (press) {
    await page.mouse.move(x0, y0);
    await page.mouse.down();
  }
  const steps = 20;
  for (let i = 1; i <= steps; i++) {
    await page.mouse.move(x0 + ((x1 - x0) * i) / steps, y0 + ((y1 - y0) * i) / steps);
    await page.waitForTimeout(16);
  }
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
async function savedRoot(page: Page, dashId: string): Promise<AnyNode[]> {
  const r = await page.request.get('/api/config');
  expect(r.status()).toBe(200);
  const d = (await r.json()).dashboards.find((x: { id: string }) => x.id === dashId);
  expect(d, 'the dashboard is saved').toBeTruthy();
  return d.tabs[0].root.children;
}
function find(ns: AnyNode[], id: string): AnyNode | undefined {
  for (const n of ns) {
    if (n.id === id) return n;
    const r = n.content ? find(n.content.children, id) : undefined;
    if (r) return r;
  }
  return undefined;
}
const noMessage = async (page: Page) => {
  await expect(page.locator('body')).not.toContainText(/too small|not enough room|no room/i);
};

for (const W of [1280, 1024]) {
  test.describe(`at ${W}`, () => {
    test.beforeEach(async ({ page }) => {
      await page.setViewportSize({ width: W, height: 1100 });
    });

    // R3' (fix round 3): an inner folder is drawn in edit mode exactly as in view mode; its own edge is the
    // dashed edit edge with its handles on it (inside it), its maximum shown in its bar ("max C × R"); dragging
    // a handle changes the maximum by whole tiles from where the press started, previewed as a dashed outline
    // above everything only while dragged.
    test('an inner folder: dashed edit edge and handles on its own edge, "max 4 × 3" in its bar; its handles set 2 x 2 (previewed while dragged), stop at its parent; saved, view mode draws it', async ({ page, context }) => {
      const f = await importDash(page, context, (id) => [
        folder(id('svc'), 'Services', { x: 0, y: 0, w: 40, h: 30 }, [
          kid(id('plex'), 'Plex'),
          folder(id('twenty'), 'Twenty', null, kids(id, 20, 'N'), { display: 'collapsed' }),
          folder(id('two'), 'Two', null, kids(id, 2, 'T'), { display: 'collapsed' })
        ])
      ]);
      const errors = await openEditing(page, f.path, f.id('svc'));
      const svc = node(page, f.id('svc'));
      const cell = (await rect(node(page, f.id('plex')))).width / 4; // a Medium tile is 4 cells

      // Two tiles: drawn as view mode draws it (shrunk to them), its own edge dashed, its maximum in its bar.
      await openSub(page, f.id('two'));
      const two = inPlace(svc, f.id('two'));
      const outline = two.locator(':scope > [data-max-outline]');
      await expect(outline).toBeVisible();
      expect(await outline.evaluate((e) => getComputedStyle(e).borderTopStyle)).toBe('dashed');
      const tb = await rect(two);
      const ob = await rect(outline);
      expect(Math.abs(ob.width - tb.width) + Math.abs(ob.height - tb.height), 'the dashed edge is its own edge').toBeLessThanOrEqual(3);
      expect(tb.width, `Two drawn shrunk to its 2 tiles, not at its maximum (${tb.width} px, cell ${cell})`).toBeLessThan(17 * cell - 2);
      await expect(two.locator(':scope > .inplace-header [data-max-readout]')).toHaveText('max 4 × 3');
      await expect(shownIn(two)).toHaveCount(2);
      // Its handles: 24 px targets, wholly inside its own drawn rectangle.
      for (const edge of ['right', 'bottom', 'corner']) {
        const h = await rect(two.locator(`:scope > [data-resize="${edge}"]`));
        expect(Math.min(h.width, h.height), `${edge} handle target`).toBeGreaterThanOrEqual(24 - 0.5);
        expect(h.x >= tb.x - 0.5 && h.y >= tb.y - 0.5 && h.x + h.width <= tb.x + tb.width + 0.5 && h.y + h.height <= tb.y + tb.height + 0.5, `${edge} handle inside Two`).toBe(true);
      }
      await expect(page.locator('[data-max-preview]')).toHaveCount(0);

      // The corner, two tiles left and one up from where it is pressed: 2 x 2, previewed while held.
      const corner = await rect(two.locator(':scope > [data-resize="corner"]'));
      const c0 = { x: corner.x + corner.width / 2, y: corner.y + corner.height / 2 };
      const tile = 4 * cell;
      await page.mouse.move(c0.x, c0.y);
      await page.mouse.down();
      await page.mouse.move(c0.x + 6, c0.y + 1); // the first pixels never jump the value
      await expect(page.locator('[data-resize-readout]')).toHaveText('4 × 3');
      await dragTo(page, c0.x + 6, c0.y + 1, c0.x - 2 * tile, c0.y - tile, false);
      await expect(page.locator('[data-resize-readout]')).toHaveText('2 × 2');
      const preview = page.locator('[data-max-preview]');
      await expect(preview).toBeVisible();
      expect(await preview.evaluate((e) => getComputedStyle(e).borderTopStyle)).toBe('dashed');
      await page.mouse.up();
      await settled(page);
      await expect(preview).toHaveCount(0);
      await expect(two.locator(':scope > .inplace-header [data-max-readout]')).toHaveText('max 2 × 2');
      await expect(shownIn(two)).toHaveCount(2);

      // Twenty: drag the corner far past its parent — it stops at the parent's page; then 3 x 2.
      await openSub(page, f.id('twenty'));
      const twenty = inPlace(svc, f.id('twenty'));
      await expect(twenty.locator(':scope > [data-max-outline]')).toBeVisible();
      await expect(shownIn(twenty)).toHaveCount(12);
      const tc = await rect(twenty.locator(':scope > [data-resize="corner"]'));
      const t0 = { x: tc.x + tc.width / 2, y: tc.y + tc.height / 2 };
      await dragTo(page, t0.x, t0.y, t0.x + 2000, t0.y + 1500);
      await expect(page.locator('[data-resize-readout]')).toBeVisible();
      const far = await page.locator('[data-resize-readout]').textContent();
      await noMessage(page);
      await page.mouse.up();
      await settled(page);
      const s = await rect(svc.locator(':scope > .folder-body, :scope [data-drop-area]').first());
      const nb = await rect(twenty);
      expect(nb.x + nb.width, `at its parent's limit (${far}): inside Services`).toBeLessThanOrEqual(s.x + s.width + 0.5);
      expect(nb.y + nb.height, `at its parent's limit (${far}): inside Services`).toBeLessThanOrEqual(s.y + s.height + 0.5);
      expect(nb.width, `wider than 4 across (${far})`).toBeGreaterThan(17 * cell + 2);
      await noMessage(page);
      // Undo puts 4 x 3 back; it fits after Plex again, and its box follows it to page 1 (fix round 1, M2).
      await page.keyboard.press('Control+z');
      await settled(page);
      await expect(twenty).toBeVisible();
      expect(Math.abs((await rect(twenty)).width - 17 * cell)).toBeLessThanOrEqual(2);
      await page.keyboard.press('Control+Shift+z');
      await settled(page);
      await expect(twenty).toBeVisible();
      expect((await rect(twenty)).width).toBeGreaterThan(17 * cell + 2);
      // And 3 x 2 by the corner (from the parent's limit, back).
      const tc2 = await rect(twenty.locator(':scope > [data-resize="corner"]'));
      // The readout says why it stopped (review fix 1); its size is the first part.
      expect(far ?? '').toMatch(/^\d+ × \d+ \(as (wide|tall) /);
      const [, lc, lr] = ((far ?? '').match(/^(\d+) × (\d+)/) ?? []).map(Number);
      await dragTo(page, tc2.x + tc2.width / 2, tc2.y + tc2.height / 2, tc2.x + tc2.width / 2 - (lc - 3) * tile, tc2.y + tc2.height / 2 - (lr - 2) * tile);
      await expect(page.locator('[data-resize-readout]')).toHaveText('3 × 2');
      await page.mouse.up();
      await settled(page);
      await expect(shownIn(twenty)).toHaveCount(6);

      await saveDraft(page);
      const root = await savedRoot(page, f.id('dash'));
      expect(find(root, f.id('two'))?.maxTiles).toEqual({ cols: 2, rows: 2 });
      expect(find(root, f.id('twenty'))?.maxTiles).toEqual({ cols: 3, rows: 2 });

      // Reloaded, view mode: Twenty draws its stored maximum (3 x 2 Mediums: 6 a page); Two (2 tiles) shrinks to them.
      await page.locator('[aria-label="Exit edit mode"], [aria-label="Done editing"]').first().click().catch(() => undefined);
      await page.goto(f.path);
      await expect(svc).toBeVisible();
      await page.getByRole('button', { name: folderButtonName('Twenty', 20) }).click();
      await settled(page);
      const tv = inPlace(svc, f.id('twenty'));
      await expect(shownIn(tv)).toHaveCount(6);
      await expect(tv.locator(':scope > [data-max-outline]')).toHaveCount(0);
      const vb = await rect(tv);
      expect(Math.abs(vb.height - 9 * cell), `view: Twenty is 2 Mediums and its chrome down (${vb.height})`).toBeLessThanOrEqual(2);
      expect(vb.width, 'view: Twenty is 3 Mediums across (or its bar)').toBeLessThan(17 * cell - 2);
      await noMessage(page);
      expect(errors).toEqual([]);
    });

    test('pencils at every depth: a tile two levels deep opens its dialog; a folder there opens its own', async ({ page, context }) => {
      const f = await importDash(page, context, (id) => [
        folder(id('svc'), 'Services', { x: 0, y: 0, w: 40, h: 34 }, [
          kid(id('plex'), 'Plex'),
          folder(id('mid'), 'Mid', null, [folder(id('deep'), 'Deep', null, kids(id, 2, 'D'), { display: 'collapsed' }), kid(id('m1'), 'M1')], { display: 'collapsed' })
        ])
      ]);
      const errors = await openEditing(page, f.path, f.id('svc'));
      await openSub(page, f.id('mid'));
      await openSub(page, f.id('deep'));
      const d1 = node(page, f.id('d1'));
      await expect(d1).toBeVisible();
      await d1.hover();
      await d1.getByRole('button', { name: /^Edit D1/ }).click();
      const dlg = page.getByRole('dialog');
      await expect(dlg).toBeVisible();
      await expect(dlg.getByRole('textbox', { name: /^Name/ }).first()).toHaveValue('D1');
      await page.keyboard.press('Escape');
      await expect(dlg).toHaveCount(0);
      // The folder two levels down: its own pencil in its bar opens the folder dialog.
      const deep = inPlace(page, f.id('deep'));
      await deep.locator(':scope > .inplace-header').hover();
      await deep.locator(':scope > .inplace-header').getByRole('button', { name: /^Edit Deep/ }).click();
      await expect(page.getByRole('dialog')).toBeVisible();
      await expect(page.getByRole('dialog').getByRole('textbox', { name: /^Name/ }).first()).toHaveValue('Deep');
      await page.keyboard.press('Escape');
      expect(errors).toEqual([]);
    });

    test('a tile dragged from the tab drops into an open inner folder between its items, and onto its next page', async ({ page, context }) => {
      const f = await importDash(page, context, (id) => [
        kid(id('tee'), 'Tee', { placement: { x: 0, y: 0, w: 4, h: 4 } }),
        kid(id('two'), 'Too', { placement: { x: 4, y: 0, w: 4, h: 4 } }),
        folder(id('svc'), 'Services', { x: 0, y: 6, w: 40, h: 30 }, [
          kid(id('plex'), 'Plex'),
          folder(id('sub'), 'Sub', null, kids(id, 20, 'S'), { display: 'collapsed' })
        ])
      ]);
      const errors = await openEditing(page, f.path, f.id('tee'));
      await openSub(page, f.id('sub'));
      const sub = inPlace(page, f.id('sub'));
      const body = sub.locator(':scope > .inplace-body');
      // Between S2 and S3 (S3's left half).
      const s3 = await rect(node(page, f.id('s3')));
      const t = await rect(node(page, f.id('tee')));
      await dragTo(page, t.x + t.width / 2, t.y + t.height / 2, s3.x + 6, s3.y + s3.height / 2);
      await page.waitForTimeout(150);
      await expect(page.locator('.drag-layer .reason:not(.readout)')).toHaveCount(0);
      await page.mouse.up();
      await settled(page);
      // Onto its next page: hold over › in its bar, then drop on the page shown.
      const next = sub.locator(':scope > .inplace-header nav [data-page-bar="next"]');
      await expect(next).toBeVisible();
      const nx = await rect(next);
      const t2 = await rect(node(page, f.id('two')));
      await dragTo(page, t2.x + t2.width / 2, t2.y + t2.height / 2, nx.x + nx.width / 2, nx.y + nx.height / 2);
      await expect(body).toHaveAttribute('data-folder-page', '1', { timeout: 4000 });
      await settled(page);
      const first = shownIn(sub).first();
      const fb = await rect(first);
      for (let i = 1; i <= 10; i++) {
        await page.mouse.move(nx.x + nx.width / 2 + ((fb.x + 6 - nx.x - nx.width / 2) * i) / 10, nx.y + nx.height / 2 + ((fb.y + fb.height / 2 - nx.y - nx.height / 2) * i) / 10);
        await page.waitForTimeout(16);
      }
      await page.waitForTimeout(150);
      await expect(page.locator('.drag-layer .reason:not(.readout)')).toHaveCount(0);
      const firstId = await first.getAttribute('data-node-id');
      await page.mouse.up();
      await settled(page);
      await saveDraft(page);
      const order = (find(await savedRoot(page, f.id('dash')), f.id('sub'))?.content?.children ?? []).map((n) => n.id);
      expect(order.slice(0, 4)).toEqual([f.id('s1'), f.id('s2'), f.id('tee'), f.id('s3')]);
      const at = order.indexOf(firstId!);
      expect(order[at - 1], 'Too went in before the first item of page 2').toBe(f.id('two'));
      expect(at - 1, 'Too is on page 2 (after the 12 of page 1)').toBeGreaterThanOrEqual(12);
      expect(errors).toEqual([]);
    });
  });
}

// The D2 parked case: a Small-contents box stored exactly at its minimum (4 x 6) on a 16 px cell (an 847 px
// window: less the 15 px the page keeps for its scrollbar, a 768 px canvas). It is drawn at its SAVED size in view and edit mode alike (Task 38: no render
// growth), and its page bar leaves no row there: it must never be silent — on every page the item(s) of that
// page are named in its title bar's note (visible icon, its text on hover and for screen readers), and the
// page bar reaches every page.
for (const mode of ['view', 'edit'] as const) {
  test(`${mode} mode: a Small box at its minimum on a 16 px cell names the items of every page`, async ({ page, context }) => {
    // Each page now draws its first item (fix round 2), so the box pages one item at a time: 30 pages, each
    // page change a slide with animations On.
    test.setTimeout(180_000);
    await page.setViewportSize({ width: 847, height: 900 });
    const f = await importDash(page, context, (id) => [
      folder(id('box'), 'Box', { x: 0, y: 0, w: 4, h: 6 }, Array.from({ length: 30 }, (_, i) => kid(id(`s${i}`), `S${i}`, { size: 'small' })), { contentSize: 'small' }),
      kid(id('below'), 'Below', { placement: { x: 0, y: 8, w: 4, h: 4 } })
    ]);
    await page.goto(f.path);
    await settled(page);
    const box = node(page, f.id('box'));
    if (mode === 'edit') {
      await page.locator('[aria-label="Enter edit mode"]').click();
      await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
      await settled(page);
    }
    const body = box.locator(':scope > .folder-body');
    const note = box.locator(`[data-folder-notes-in-bar="${f.id('box')}"]`);
    const next = box.locator(':scope > .folder-body [data-page-bar="next"]');
    const seen = new Set<number>();
    for (let guard = 0; guard < 40; guard++) {
      const start = Number(await body.getAttribute('data-folder-page-start'));
      const per = Number(await body.getAttribute('data-folder-per-page'));
      // Every item of this page is either drawn or named by the visible note.
      await expect(note, `page from S${start}: the note shows`).toBeVisible();
      const said = `${await note.getAttribute('title')} ${await note.locator('.sr-only').textContent()}`;
      for (let k = start; k < start + Math.max(1, per) && k < 30; k++) {
        seen.add(k);
        const drawn = await box.locator(`[data-node-id="${f.id(`s${k}`)}"]`).isVisible();
        if (!drawn) expect(said, `S${k} is named on its page`).toMatch(new RegExp(`S${k}\\b`));
      }
      if ((await next.count()) === 0 || !(await next.isVisible())) break;
      await next.click();
      await settled(page);
    }
    expect(seen.size, 'every item is on a page the bar reaches').toBe(30);
    await expect(page.locator('body')).not.toContainText(/too small|not enough room/i);
  });
}

// Task 38 fix round 2 (the owner's ruling): a folder never draws no item. A Small-contents box at its exact
// minimum (4 x 6) at a 1024 px window (about 19.7 px cells, less the page's scrollbar room) has no whole cell
// for a tile beside its page bar: each page draws its first tile scaled down to fit the box (never bigger than
// its room), and the note names the rest. In view and edit mode alike, Rounded and Simple tab.
for (const mode of ['view', 'edit'] as const) for (const shape of ['rounded', 'simple-tab']) {
  test(`${mode} mode, ${shape}: a Small box at its minimum at 1024 px shows a tile on every page`, async ({ page, context }) => {
    await page.setViewportSize({ width: 1024, height: 900 });
    const f = await importDash(page, context, (id) => [
      folder(id('box'), 'Box', { x: 0, y: 0, w: 4, h: 6 }, Array.from({ length: 6 }, (_, i) => kid(id(`s${i}`), `S${i}`, { size: 'small' })), { contentSize: 'small', shape })
    ]);
    await page.goto(f.path);
    await settled(page);
    if (mode === 'edit') {
      await page.locator('[aria-label="Enter edit mode"]').click();
      await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
      await settled(page);
    }
    const box = node(page, f.id('box'));
    const next = box.locator(':scope > .folder-body [data-page-bar="next"]');
    for (let guard = 0; guard < 10; guard++) {
      const tiles = box.locator(':scope > .folder-body [data-folder-page-content] [data-node-id]');
      await expect(tiles.first(), `page ${guard + 1}: a tile is drawn`).toBeVisible();
      const b = (await tiles.first().boundingBox())!;
      const fb = (await box.boundingBox())!;
      expect(b.width, `page ${guard + 1}: the tile has a size`).toBeGreaterThan(0);
      // Inside the box, every edge.
      expect(b.x).toBeGreaterThanOrEqual(fb.x - 0.5);
      expect(b.x + b.width).toBeLessThanOrEqual(fb.x + fb.width + 0.5);
      expect(b.y).toBeGreaterThanOrEqual(fb.y - 0.5);
      expect(b.y + b.height).toBeLessThanOrEqual(fb.y + fb.height + 0.5);
      if ((await next.count()) === 0 || !(await next.isVisible())) break;
      await next.click();
      await settled(page);
    }
  });
}

/** What a press at the centre of `l` (or at `at`) reaches: the element under it, described. */
async function hitAt(page: Page, x: number, y: number) {
  return page.evaluate(([px, py]) => {
    const e = document.elementFromPoint(px, py);
    if (!e) return 'nothing';
    const h = e.closest('[data-resize]');
    if (h) return `handle:${h.getAttribute('data-resize')}:${h.getAttribute('data-resize-inner') ?? h.closest('[data-node-id]')?.getAttribute('data-node-id')}`;
    const p = e.closest('[data-edit-handle]');
    if (p) return `pencil:${p.closest('[data-node-id]')?.getAttribute('data-node-id')}`;
    return `${e.tagName}:${e.closest('[data-node-id]')?.getAttribute('data-node-id') ?? ''}`;
  }, [x, y]);
}
const centre = (b: { x: number; y: number; width: number; height: number }) => ({ x: b.x + b.width / 2, y: b.y + b.height / 2 });
/** Some point of `b` (every 4 px) where a press reaches `want` (hitAt's description). */
async function reachable(page: Page, b: { x: number; y: number; width: number; height: number }, want: string) {
  for (let y = b.y + 2; y < b.y + b.height - 1; y += 4)
    for (let x = b.x + 2; x < b.x + b.width - 1; x += 4) if ((await hitAt(page, x, y)) === want) return true;
  return false;
}
const overlap = (a: { x: number; y: number; width: number; height: number }, b: { x: number; y: number; width: number; height: number }) =>
  a.x < b.x + b.width && b.x < a.x + a.width && a.y < b.y + b.height && b.y < a.y + a.height;

for (const W of [1280, 1024]) {
  // R3' (fix round 3, C1): Deep is open inside Mid, which is drawn shrunk to its contents; Deep's edit edge and
  // handles are its own, inside what Mid draws — visible and pressable — and set its maximum.
  test(`at ${W}: a folder two levels deep — its handles take their own presses (not its parent's, not a neighbour's pencil) and set its maximum`, async ({ page, context }) => {
    await page.setViewportSize({ width: W, height: 1100 });
    const f = await importDash(page, context, (id) => [
      folder(id('svc'), 'Services', { x: 0, y: 0, w: 44, h: 32 }, [
        kid(id('plex'), 'Plex'),
        folder(id('mid'), 'Mid', null, [folder(id('deep'), 'Deep', null, kids(id, 2, 'D'), { display: 'collapsed' }), kid(id('m1'), 'M1')], {
          display: 'collapsed', maxTiles: { cols: 6, rows: 4 }
        })
      ])
    ]);
    const errors = await openEditing(page, f.path, f.id('svc'));
    await openSub(page, f.id('mid'));
    await openSub(page, f.id('deep'));
    const mid = inPlace(page, f.id('mid'));
    const deep = inPlace(page, f.id('deep'));
    await expect(deep.locator(':scope > [data-max-outline]')).toBeVisible();
    const m1 = node(page, f.id('m1'));
    await expect(m1).toBeVisible();
    const edges = ['right', 'bottom', 'corner'];
    const deepH = await Promise.all(edges.map((e) => rect(deep.locator(`:scope > [data-resize="${e}"]`))));
    const midH = await Promise.all(edges.map((e) => rect(mid.locator(`:scope > [data-resize="${e}"]`))));
    const within = (a: { x: number; y: number; width: number; height: number }, b: { x: number; y: number; width: number; height: number }) =>
      a.x >= b.x - 0.5 && a.y >= b.y - 0.5 && a.x + a.width <= b.x + b.width + 0.5 && a.y + a.height <= b.y + b.height + 0.5;
    const db = await rect(deep), mb = await rect(mid);
    // Each handle's press reaches it, a 24 px target, inside its own folder; Deep's inside what Mid draws.
    for (const [i, e] of edges.entries()) {
      expect(within(deepH[i], db), `Deep ${e} inside Deep`).toBe(true);
      expect(within(deepH[i], mb), `Deep ${e} inside Mid as drawn`).toBe(true);
      expect(within(midH[i], mb), `Mid ${e} inside Mid`).toBe(true);
      expect(Math.min(deepH[i].width, deepH[i].height), `Deep ${e} target`).toBeGreaterThanOrEqual(23.5);
      const c = centre(deepH[i]);
      expect(await hitAt(page, c.x, c.y), `Deep ${e}`).toBe(`handle:${e}:${f.id('deep')}`);
      // Where Deep's edge lies along Mid's, their 24 px targets meet: Deep is drawn above Mid's handles, so Deep's
      // wins there, and Mid's still takes its press along the rest of its edge.
      expect(await reachable(page, midH[i], `handle:${e}:${f.id('mid')}`), `Mid ${e} reachable`).toBe(true);
    }
    // The neighbour's pencil (shown on hover) is its own, never under Deep's handles.
    await m1.hover();
    const pencil = m1.locator('[data-edit-handle]');
    await expect(pencil).toBeVisible();
    const pb = await rect(pencil);
    for (const [i, e] of edges.entries()) expect(overlap(deepH[i], pb), `Deep ${e} vs M1's pencil`).toBe(false);
    // M1 is in Mid's last column: Mid's own right handle (inside Mid's edge, R3') may cover the right part of
    // M1's pencil; the pencil stays reachable on the rest of it.
    await m1.hover();
    expect(await reachable(page, pb, `pencil:${f.id('m1')}`), "M1's pencil reachable").toBe(true);
    await page.mouse.move(0, 0);

    // Deep's corner, two tiles left and one up from where it is pressed (its 4 x 3): 2 x 2, saved.
    const cell = (await rect(node(page, f.id('plex')))).width / 4;
    const c0 = centre(deepH[2]);
    await dragTo(page, c0.x, c0.y, c0.x - 8 * cell, c0.y - 4 * cell);
    await expect(page.locator('[data-resize-readout]')).toHaveText('2 × 2');
    await page.mouse.up();
    await settled(page);
    // Pushed far past Mid: it stops at Mid's limit (the readout says so, nothing else); Deep, two tiles, is still
    // drawn as view mode draws it, its handles inside it and inside Mid, each still taking its own press.
    const d2 = centre(await rect(deep.locator(':scope > [data-resize="corner"]')));
    await dragTo(page, d2.x, d2.y, d2.x + 1500, d2.y + 1500);
    await expect(page.locator('[data-max-preview]')).toBeVisible();
    await noMessage(page);
    await page.mouse.up();
    await settled(page);
    await expect(page.locator('[data-max-preview]')).toHaveCount(0);
    await expect(deep).toBeVisible();
    const db2 = await rect(deep), mb2 = await rect(mid);
    for (const e of edges) {
      const h = await rect(deep.locator(`:scope > [data-resize="${e}"]`));
      expect(within(h, db2) && within(h, mb2), `Deep ${e} inside Deep and Mid at Mid's limit`).toBe(true);
      expect(await hitAt(page, centre(h).x, centre(h).y), `Deep ${e} at Mid's limit`).toBe(`handle:${e}:${f.id('deep')}`);
      const m = await rect(mid.locator(`:scope > [data-resize="${e}"]`));
      expect(await reachable(page, m, `handle:${e}:${f.id('mid')}`), `Mid ${e} reachable`).toBe(true);
    }
    await page.keyboard.press('Control+z');
    await settled(page);
    await saveDraft(page);
    expect(find(await savedRoot(page, f.id('dash')), f.id('deep'))?.maxTiles).toEqual({ cols: 2, rows: 2 });
    expect(errors).toEqual([]);
  });
}

// R3' (fix round 3): nothing of an open inner folder's edit edge or handles lies outside its own drawn
// rectangle, so the item right after it is its own: a click selects it, a press-drag moves it, and a drag of
// another item over its edge targets it — at 1280 and 1024. And a plain click on a handle where it covers one
// of the folder's own tiles passes through to that tile.
for (const W of [1280, 1024]) {
  test(`at ${W}: the item right after an open inner folder takes its own click, drag and drop target`, async ({ page, context }) => {
    await page.setViewportSize({ width: W, height: 1100 });
    const f = await importDash(page, context, (id) => [
      tile(id('tee'), 'Tee', 0, 34),
      folder(id('svc'), 'Services', { x: 0, y: 0, w: 44, h: 32 }, [
        kid(id('plex'), 'Plex'),
        folder(id('mid'), 'Mid', null, kids(id, 2, 'D'), { display: 'collapsed' }),
        kid(id('next'), 'Next')
      ])
    ]);
    const errors = await openEditing(page, f.path, f.id('svc'));
    await openSub(page, f.id('mid'));
    const mid = inPlace(page, f.id('mid'));
    const mb = await rect(mid);
    const next = node(page, f.id('next'));
    const nb = await rect(next);
    // Nothing of Mid's edit edge or handles outside Mid.
    for (const sel of [':scope > [data-max-outline]', ':scope > [data-resize="right"]', ':scope > [data-resize="bottom"]', ':scope > [data-resize="corner"]']) {
      const r = await rect(mid.locator(sel));
      expect(r.x >= mb.x - 1.5 && r.y >= mb.y - 1.5 && r.x + r.width <= mb.x + mb.width + 1.5 && r.y + r.height <= mb.y + mb.height + 1.5, `${sel} inside Mid`).toBe(true);
    }
    // Next's edge nearest Mid is Next's.
    const near = nb.x > mb.x + mb.width - 1 ? { x: nb.x + 3, y: nb.y + nb.height / 2 } : { x: nb.x + nb.width / 2, y: nb.y + 3 };
    expect(await hitAt(page, near.x, near.y), "Next's edge beside Mid").not.toMatch(/^handle:/);
    await page.mouse.click(near.x, near.y);
    await expect(next).toHaveClass(/selected/);
    await page.keyboard.press('Escape');
    // Another item dragged over that edge targets Next's place (before it), never Mid's handles.
    const tb = await rect(node(page, f.id('tee')));
    await dragTo(page, tb.x + tb.width / 2, tb.y + tb.height / 2, near.x + 2, near.y);
    await page.waitForTimeout(250);
    await expect(page.locator('.drag-layer .marker')).toBeVisible();
    await expect(page.locator('.drag-layer .reason:not(.readout)')).toHaveCount(0);
    await expect(page.locator('[data-resize-readout]')).toHaveCount(0);
    await page.mouse.up();
    await settled(page);
    // A press-drag starting on Next's edge moves Next (not a resize of Mid): before Plex.
    const pb = await rect(node(page, f.id('plex')));
    const nb2 = await rect(next);
    const near2 = nb2.x > mb.x + mb.width - 1 ? { x: nb2.x + 3, y: nb2.y + nb2.height / 2 } : { x: nb2.x + nb2.width / 2, y: nb2.y + 3 };
    await dragTo(page, near2.x, near2.y, pb.x + 6, pb.y + pb.height / 2);
    await page.waitForTimeout(250);
    await expect(page.locator('[data-resize-readout]')).toHaveCount(0);
    await page.mouse.up();
    await settled(page);
    await saveDraft(page);
    const root = await savedRoot(page, f.id('dash'));
    const svc = find(root, f.id('svc')) as AnyNode & { content: { children: AnyNode[] } };
    expect(svc.content.children.map((n) => n.id)).toEqual(['next', 'plex', 'mid', 'tee'].map(f.id));
    expect(find(root, f.id('mid'))?.maxTiles, "Mid's maximum untouched").toBeUndefined();
    expect(errors).toEqual([]);
  });

  test(`at ${W}: a plain click on an inner folder's handle where it covers one of its own tiles selects that tile`, async ({ page, context }) => {
    await page.setViewportSize({ width: W, height: 1100 });
    const f = await importDash(page, context, (id) => [
      folder(id('svc'), 'Services', { x: 0, y: 0, w: 44, h: 32 }, [
        folder(id('mid'), 'Mid', null, kids(id, 12, 'D'), { display: 'collapsed' })
      ])
    ]);
    const errors = await openEditing(page, f.path, f.id('svc'));
    await openSub(page, f.id('mid'));
    const mid = inPlace(page, f.id('mid'));
    // A point of a handle with one of Mid's own tiles under it.
    const spot = await page.evaluate((id) => {
      const d = document.querySelector(`[data-open-in-place="${id}"]`)!;
      for (const h of Array.from(d.querySelectorAll(':scope > [data-resize]'))) {
        const r = h.getBoundingClientRect();
        for (let y = Math.ceil(r.top) + 1; y < r.bottom - 1; y++) {
          for (let x = Math.ceil(r.left) + 1; x < r.right - 1; x++) {
            if (document.elementFromPoint(x, y)?.closest('[data-resize]') !== h) continue;
            const under = document.elementsFromPoint(x, y).find((e) => !h.contains(e));
            const n = under?.closest('[data-node-id]');
            if (n && n !== d && !under!.closest('button, [data-edit-handle]')) return { x, y, id: n.getAttribute('data-node-id')! };
          }
        }
      }
      return null;
    }, f.id('mid'));
    expect(spot, "Mid's handles cover the edge of one of its tiles").not.toBeNull();
    await page.mouse.click(spot!.x, spot!.y);
    await expect(node(page, spot!.id), 'that tile is selected').toHaveClass(/selected/);
    await expect(page.getByRole('dialog')).toHaveCount(0);
    expect(await mid.locator(':scope > .inplace-header [data-max-readout]').textContent()).toMatch(/^max \d+ × \d+$/);
    expect(errors).toEqual([]);
  });

  // Round 4, m1: "max C × R" in the bar gives way first and is never cut mid-number.
  test(`at ${W}: the maximum readout in a narrow bar is whole or hidden, never a cut number`, async ({ page, context }) => {
    await page.setViewportSize({ width: W, height: 1100 });
    const f = await importDash(page, context, (id) => [
      folder(id('svc'), 'Services', { x: 0, y: 0, w: 44, h: 32 }, [
        folder(id('narrow'), 'A rather long folder title that is far too long for a bar two tiles wide and fills it', null, kids(id, 12, 'N'), { display: 'collapsed', maxTiles: { cols: 2, rows: 2 } })
      ])
    ]);
    const errors = await openEditing(page, f.path, f.id('svc'));
    await openSub(page, f.id('narrow'));
    const header = inPlace(page, f.id('narrow')).locator(':scope > .inplace-header');
    const readout = header.locator('[data-max-readout]');
    await expect(readout).toHaveCount(1);
    const read = () =>
      readout.evaluate((el) => ({
        hidden: getComputedStyle(el).visibility === 'hidden',
        whole: el.scrollWidth <= el.clientWidth + 0.5,
        text: el.textContent ?? ''
      }));
    // A bar too narrow for it (squeezed to 110 px, whatever the viewport's cell size): the readout is hidden, not cut.
    await header.evaluate((el) => { (el as HTMLElement).style.maxWidth = '110px'; });
    await expect.poll(async () => (await read()).hidden, 'the fixture bar is too narrow for it: hidden').toBe(true);
    expect((await read()).whole, 'hidden because it does not fit in full').toBe(false);
    // Make room (the title out of the way): it comes back whole; give the room back: hidden again.
    const others = (on: boolean) =>
      header.evaluate((el, hide) => {
        for (const c of Array.from(el.children)) if (!c.hasAttribute('data-max-readout')) (c as HTMLElement).style.display = hide ? 'none' : '';
      }, on);
    await others(true);
    await expect.poll(async () => (await read()).hidden, 'with room it shows').toBe(false);
    const roomy = await read();
    expect(roomy.whole, 'shown in full').toBe(true);
    expect(roomy.text).toMatch(/^max \d+ × \d+$/);
    await others(false);
    await expect.poll(async () => (await read()).hidden, 'no room again: hidden again').toBe(true);
    await header.evaluate((el) => { (el as HTMLElement).style.maxWidth = ''; });
    // And at every width in between it is whole or hidden, never cut.
    for (const w of [200, 160, 120, 90]) {
      await header.evaluate((el, px) => { (el as HTMLElement).style.maxWidth = `${px}px`; }, w);
      await page.waitForTimeout(150);
      const st = await read();
      expect(st.hidden || st.whole, `${w}px: whole or hidden (${st.text})`).toBe(true);
    }
    expect(errors).toEqual([]);
  });

  // Round 4, m3: the pass-through of a handle's click to a pencil beneath it (the old test of it was removed
  // with the strip; this is the current behaviour, in a real browser).
  test.describe(`touch at ${W}`, () => {
    // The real condition: a touch device (hover: none) always shows the pencils, so a click on a handle over one is
    // a click the handle passes on to the pencil. (With a mouse the pencil is hidden while the pointer is on the handle.)
    test.use({ hasTouch: true, isMobile: true });
    test(`at ${W}: a click on an inner folder's handle where it covers one of its own tile's pencils opens that tile's editor, on a device whose pencils are always shown`, async ({ page, context }) => {
    await page.setViewportSize({ width: W, height: 1100 });
    const f = await importDash(page, context, (id) => [
      folder(id('svc'), 'Services', { x: 0, y: 0, w: 44, h: 32 }, [
        folder(id('mid'), 'Mid', null, kids(id, 12, 'D'), { display: 'collapsed' })
      ])
    ]);
    const errors = await openEditing(page, f.path, f.id('svc'));
    await openSub(page, f.id('mid'));
    // The scenario is the one it claims: a touch device, where the pencils are always shown.
    expect(await page.evaluate(() => matchMedia('(hover: none)').matches), 'a hover: none device').toBe(true);
    await expect(node(page, f.id('d4')).locator('[data-edit-handle]'), 'its pencils are shown').toHaveCSS('opacity', '1');
    // A point of one of Mid's handles that has a tile's pencil (the Edit button) right under it.
    const spot = await page.evaluate((id) => {
      const d = document.querySelector(`[data-open-in-place="${id}"]`)!;
      for (const h of Array.from(d.querySelectorAll(':scope > [data-resize]'))) {
        const r = h.getBoundingClientRect();
        for (let y = Math.ceil(r.top) + 1; y < r.bottom - 1; y += 1) {
          for (let x = Math.ceil(r.left) + 1; x < r.right - 1; x += 1) {
            if (document.elementFromPoint(x, y)?.closest('[data-resize]') !== h) continue;
            // What the handle passes a click to: the first thing under it that is not its own; it must be a pencil.
            const pencil = document.elementsFromPoint(x, y).find((e) => !h.contains(e))?.closest('[data-edit-handle]');
            const own = pencil?.closest('[data-node-id]');
            if (pencil && own && own !== d) return { x, y, name: (own.querySelector('.name, .tile-name') as HTMLElement | null)?.textContent?.trim() ?? '' };
          }
        }
      }
      return null;
    }, f.id('mid'));
    expect(spot, "one of Mid's handles covers part of a tile's pencil").not.toBeNull();
    await settled(page);
    await page.mouse.click(spot!.x, spot!.y); // (a touch device has no hover: the pencils stay shown, which is the condition)
    const dlg = page.getByRole('dialog');
    await expect(dlg, "the covered pencil's click reaches the pencil: that tile's editor opens").toBeVisible();
    await expect(dlg.getByRole('textbox', { name: /^Name/ }).first()).toHaveValue(/^D\d+$/);
    await page.keyboard.press('Escape');
    await expect(dlg).toHaveCount(0);
    expect(errors).toEqual([]);
    });
  });
}

test('entering edit mode keeps a page turned to by hand; it follows the open folder only when it was shown (M1)', async ({ page, context }) => {
  await page.setViewportSize({ width: 1280, height: 1100 });
  const f = await importDash(page, context, (id) => [
    folder(id('svc'), 'Services', { x: 0, y: 0, w: 20, h: 14 }, [
      folder(id('new'), 'New folder', null, kids(id, 3, 'N'), { display: 'collapsed' }),
      ...kids(id, 5, 'G'),
      ...kids(id, 20, 'H')
    ])
  ]);
  await page.goto(f.path);
  const svc = node(page, f.id('svc'));
  await expect(svc).toBeVisible();
  await page.getByRole('button', { name: folderButtonName('New folder', 3) }).click();
  await settled(page);
  await expect(inPlace(svc, f.id('new'))).toBeVisible();
  const body = svc.locator(':scope > .folder-body');
  // Turned to the last page by hand, away from the open folder.
  const nav = svc.getByRole('navigation', { name: 'Services pages', exact: true });
  await nav.getByRole('button', { name: /Last page|Next page/ }).last().click();
  await settled(page);
  const handPage = await body.getAttribute('data-folder-page');
  await expect(inPlace(svc, f.id('new'))).toHaveCount(0);
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
  await settled(page);
  await expect(body, 'the page turned to by hand stays').toHaveAttribute('data-folder-page', handPage!);
  await page.locator('[aria-label="Exit edit mode"]').click();
  await settled(page);
  await expect(body).toHaveAttribute('data-folder-page', handPage!);
});

// Task 6 bug (Jonathan, dev): an inner folder showed 2 pages in view mode but 3 in edit mode. R3: edit mode
// draws the contents EXACTLY as view mode (only the dashed outline of the maximum is added), so the page count
// and the items on every page must be the same in both modes. The shape of his "Services" › "New folder".
for (const W of [1280, 1920]) {
  for (const [label, mt, before, after] of [['6 × 3 (his)', { cols: 6, rows: 3 }, 9, 6], ['3 × 2', { cols: 3, rows: 2 }, 5, 6]] as const) {
    test(`at ${W}, maximum ${label}: the same pages and the same items a page in view and edit mode`, async ({ page, context }) => {
      await page.setViewportSize({ width: W, height: 1100 });
      const f = await importDash(page, context, (id) => [
        folder(id('svc'), 'Services', { x: 0, y: 0, w: 25, h: 12 }, [
          folder(id('nf'), 'New folder', null, [
            ...kids(id, before, 'G'),
            folder(id('nf2'), 'Inside', null, [kid(id('h1'), 'H1')], { display: 'collapsed' }),
            ...kids(id, after, 'J')
          ], { display: 'collapsed', maxTiles: mt })
        ])
      ]);
      const errors: string[] = [];
      page.on('pageerror', (e) => errors.push(e.message));
      await page.goto(f.path);
      await expect(node(page, f.id('svc'))).toBeVisible();
      const nf = inPlace(page, f.id('nf'));
      const body = nf.locator(':scope > .inplace-body');
      const next = nf.locator(':scope > .inplace-header [data-page-bar="next"]');
      const prev = nf.locator(':scope > .inplace-header [data-page-bar="prev"]');
      /** Open New folder, then the folder inside it, wherever it is (turning the pages). */
      const openBoth = async () => {
        await node(page, f.id('nf')).locator('.folder-collapsed-tile').click();
        await expect(nf).toBeVisible();
        await settled(page);
        for (let i = 0; i < 5 && (await node(page, f.id('nf2')).locator('.folder-collapsed-tile').count()) === 0; i++) {
          await next.click();
          await settled(page);
        }
        await node(page, f.id('nf2')).locator('.folder-collapsed-tile').click();
        await expect(inPlace(page, f.id('nf2'))).toBeVisible();
        await settled(page);
      };
      await openBoth();
      /** Every page of New folder: the items it shows (its own, not deeper), from its first page on. */
      const pagesOf = async () => {
        while ((await body.getAttribute('data-folder-page')) !== '0') {
          await prev.click();
          await settled(page);
        }
        const out: string[][] = [];
        const n = Number((await body.getAttribute('data-folder-pages')) ?? '1');
        for (let p = 0; p < n; p++) {
          out.push(await shownIn(nf).evaluateAll((els) => els.map((e) => e.getAttribute('data-node-id') ?? '')));
          if ((await inPlace(page, f.id('nf2')).locator('[data-max-outline]').count()) > 0) outlined = true;
          if (p + 1 < n) {
            await next.click();
            await settled(page);
          }
        }
        return out;
      };
      let outlined = false;
      const view = await pagesOf();
      expect(outlined, 'view mode draws no outline').toBe(false);
      expect(view.length, 'it pages').toBeGreaterThan(1);
      await page.locator('[aria-label="Enter edit mode"]').click();
      await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
      await settled(page);
      // Entering edit mode closes folders opened inside folders (round 4d, one state): open them again.
      await expect(nf).toHaveCount(0);
      await openBoth();
      const edit = await pagesOf();
      expect(outlined, "edit mode outlines the open folder's maximum").toBe(true);
      expect(edit, 'edit mode pages exactly as view mode').toEqual(view);
      expect(errors).toEqual([]);
    });
  }
}
