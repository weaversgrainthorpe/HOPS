import { test, expect, type Page, type BrowserContext, type Locator } from '@playwright/test';
import { getCsrfToken, flourishesDone } from '../helpers';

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
async function dragTo(page: Page, x0: number, y0: number, x1: number, y1: number) {
  await page.mouse.move(x0, y0);
  await page.mouse.down();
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

    test('an inner folder is drawn at its maximum in a dashed outline; its handles set 2 x 2, stop at its parent; saved, view mode draws it', async ({ page, context }) => {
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

      // Two tiles: view mode would shrink it; edit mode draws its 4 x 3 maximum, dashed, the tiles at the top left.
      await openSub(page, f.id('two'));
      const two = inPlace(svc, f.id('two'));
      const outline = two.locator(':scope > [data-max-outline]');
      await expect(outline).toBeVisible();
      expect(await outline.evaluate((e) => getComputedStyle(e).borderTopStyle)).toBe('dashed');
      const tb = await rect(two);
      expect(Math.abs(tb.width - 17 * cell), `Two at its maximum across (${tb.width} px, cell ${cell})`).toBeLessThanOrEqual(2);
      expect(Math.abs(tb.height - 13 * cell), `Two at its maximum down (${tb.height} px)`).toBeLessThanOrEqual(2);
      await expect(shownIn(two)).toHaveCount(2);
      // Its handles: 24 px targets.
      for (const edge of ['right', 'bottom', 'corner']) {
        const h = await rect(two.locator(`:scope > [data-resize="${edge}"]`));
        expect(Math.min(h.width, h.height), `${edge} handle target`).toBeGreaterThanOrEqual(24 - 0.5);
      }

      // The corner, two tiles left and one up: 2 x 2, the readout live while held.
      const corner = await rect(two.locator(':scope > [data-resize="corner"]'));
      const c0 = { x: corner.x + corner.width / 2, y: corner.y + corner.height / 2 };
      const tile = 4 * cell;
      await dragTo(page, c0.x, c0.y, c0.x - 2 * tile, c0.y - tile);
      await expect(page.locator('[data-resize-readout]')).toHaveText('2 × 2');
      await page.mouse.up();
      await settled(page);
      const t2 = await rect(two);
      // 2 Mediums across is 8 cells; its outline is never narrower than its own title bar.
      expect(t2.height, 'Two at 2 rows of Mediums and its chrome').toBeCloseTo(9 * cell, -0.5);
      expect(t2.width).toBeLessThan(tb.width - tile + 2);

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
      const [lc, lr] = (far ?? '').split('×').map((v) => Number(v.trim()));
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
      await page.getByRole('button', { name: /^Twenty, folder with 20 item/ }).click();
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

// The D2 parked case (ruled edit-only, accepted): a Small-contents box stored exactly at its minimum (4 x 6)
// on a 16 px cell (an 832 px window: a 768 px canvas). View mode grows it on this screen (3.1's render-only
// growth) and shows its first item. Edit mode draws the SAVED box, whose page bar leaves no row: it must never
// be silent — on every page the item(s) of that page are named in its title bar's note (visible icon, its text
// on hover and for screen readers), and the page bar reaches every page.
test('edit mode: a Small box at its minimum on a 16 px cell names the items of every page; view mode shows them', async ({ page, context }) => {
  await page.setViewportSize({ width: 832, height: 900 });
  const f = await importDash(page, context, (id) => [
    folder(id('box'), 'Box', { x: 0, y: 0, w: 4, h: 6 }, Array.from({ length: 30 }, (_, i) => kid(id(`s${i}`), `S${i}`, { size: 'small' })), { contentSize: 'small' }),
    kid(id('below'), 'Below', { placement: { x: 0, y: 8, w: 4, h: 4 } })
  ]);
  await page.goto(f.path);
  await settled(page);
  const box = node(page, f.id('box'));
  // View mode: its first item shows.
  await expect(box.locator(`[data-node-id="${f.id('s0')}"]`)).toBeVisible();
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
  await settled(page);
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
const overlap = (a: { x: number; y: number; width: number; height: number }, b: { x: number; y: number; width: number; height: number }) =>
  a.x < b.x + b.width && b.x < a.x + a.width && a.y < b.y + b.height && b.y < a.y + a.height;

for (const W of [1280, 1024]) {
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
    // Each handle's press reaches it, a 24 px target.
    for (const [i, e] of edges.entries()) {
      expect(Math.min(deepH[i].width, deepH[i].height), `Deep ${e} target`).toBeGreaterThanOrEqual(23.5);
      const c = centre(deepH[i]);
      expect(await hitAt(page, c.x, c.y), `Deep ${e}`).toBe(`handle:${e}:${f.id('deep')}`);
      const mc = centre(midH[i]);
      expect(await hitAt(page, mc.x, mc.y), `Mid ${e}`).toBe(`handle:${e}:${f.id('mid')}`);
      for (const [j, me] of edges.entries()) expect(overlap(deepH[i], midH[j]), `Deep ${e} vs Mid ${me}`).toBe(false);
    }
    // The neighbour's pencil (shown on hover) is its own, never under Deep's handles.
    await m1.hover();
    const pencil = m1.locator('[data-edit-handle]');
    await expect(pencil).toBeVisible();
    const pb = await rect(pencil);
    for (const [i, e] of edges.entries()) expect(overlap(deepH[i], pb), `Deep ${e} vs M1's pencil`).toBe(false);
    expect(await hitAt(page, centre(pb).x, centre(pb).y)).toBe(`pencil:${f.id('m1')}`);
    await page.mouse.move(0, 0);

    // Deep's corner, two tiles left and one up: 2 x 2, saved.
    const cell = (await rect(node(page, f.id('plex')))).width / 4;
    const c0 = centre(deepH[2]);
    await dragTo(page, c0.x, c0.y, c0.x - 8 * cell, c0.y - 4 * cell);
    await expect(page.locator('[data-resize-readout]')).toHaveText('2 × 2');
    await page.mouse.up();
    await settled(page);
    // Pushed to Mid's limit: where Deep's handles meet Mid's, Deep's take the press; Mid's corner is still
    // reachable outside its edge.
    const d2 = centre(await rect(deep.locator(':scope > [data-resize="corner"]')));
    await dragTo(page, d2.x, d2.y, d2.x + 1500, d2.y + 1500);
    await page.mouse.up();
    await settled(page);
    await expect(deep).toBeVisible();
    const dc = centre(await rect(deep.locator(':scope > [data-resize="corner"]')));
    expect(await hitAt(page, dc.x, dc.y), "Deep's corner at Mid's limit").toBe(`handle:corner:${f.id('deep')}`);
    const mc = await rect(mid.locator(':scope > [data-resize="corner"]'));
    expect(await hitAt(page, mc.x + mc.width - 3, mc.y + mc.height - 3), "Mid's corner, outside its edge").toBe(`handle:corner:${f.id('mid')}`);
    // And Mid's right and bottom handles (Task 6): each still takes its press outside Mid's edge.
    const mr = await rect(mid.locator(':scope > [data-resize="right"]'));
    expect(await hitAt(page, mr.x + mr.width - 3, mr.y + mr.height / 2), "Mid's right handle, outside its edge").toBe(`handle:right:${f.id('mid')}`);
    const mbt = await rect(mid.locator(':scope > [data-resize="bottom"]'));
    expect(await hitAt(page, mbt.x + mbt.width / 2, mbt.y + mbt.height - 3), "Mid's bottom handle, outside its edge").toBe(`handle:bottom:${f.id('mid')}`);
    await page.keyboard.press('Control+z');
    await settled(page);
    await saveDraft(page);
    expect(find(await savedRoot(page, f.id('dash')), f.id('deep'))?.maxTiles).toEqual({ cols: 2, rows: 2 });
    expect(errors).toEqual([]);
  });
}

// Task 6 (D3's parked polish): an inner folder's handle reaches 8 px outside its edge, where it can lie over
// a neighbour. A plain click there (no drag) is not the handle's: it passes through to what is drawn under it —
// a neighbour item is selected; a neighbour's pencil opens that neighbour's editor; a click inside the
// folder's edge stays the handle's and selects nothing else.

/** Deep's handle strip: a point outside Deep's edge where the handle is on top and `want` is what lies under it. */
async function stripSpot(page: Page, deepId: string, ids: string[], want: 'item' | 'pencil') {
  return page.evaluate(([deep, wanted, kind]) => {
    const d = document.querySelector(`[data-open-in-place="${deep}"]`)!;
    const dr = d.getBoundingClientRect();
    for (const h of Array.from(d.querySelectorAll(':scope > [data-resize]'))) {
      const r = h.getBoundingClientRect();
      for (let y = Math.ceil(r.top) + 1; y < r.bottom - 1; y += 1) {
        for (let x = Math.ceil(r.left) + 1; x < r.right - 1; x += 1) {
          if (x >= dr.left - 1 && x < dr.right + 1 && y >= dr.top - 1 && y < dr.bottom + 1) continue;
          if (document.elementFromPoint(x, y)?.closest('[data-resize]') !== h) continue;
          const under = document.elementsFromPoint(x, y).find((e) => !d.contains(e) && e.closest('[data-node-id]'));
          if (!under) continue;
          const n = under.closest('[data-node-id]')!.getAttribute('data-node-id')!;
          if (!(wanted as string[]).includes(n)) continue;
          const onPencil = !!under.closest('[data-edit-handle], button');
          if (kind === 'pencil' ? onPencil && !!under.closest('[data-edit-handle]') : !onPencil) return { x, y, id: n };
        }
      }
    }
    return null;
  }, [deepId, ids, want] as const);
}

for (const W of [1280, 1024]) {
  test(`at ${W}: a plain click on an inner folder handle's outer strip over a neighbour selects the neighbour`, async ({ page, context }) => {
    await page.setViewportSize({ width: W, height: 1100 });
    const f = await importDash(page, context, (id) => [
      folder(id('svc'), 'Services', { x: 0, y: 0, w: 44, h: 32 }, [
        folder(id('mid'), 'Mid', null, [folder(id('deep'), 'Deep', null, kids(id, 2, 'D'), { display: 'collapsed' }), kid(id('m1'), 'M1'), kid(id('m2'), 'M2')], {
          display: 'collapsed', maxTiles: { cols: 6, rows: 4 }
        })
      ])
    ]);
    const errors = await openEditing(page, f.path, f.id('svc'));
    await openSub(page, f.id('mid'));
    await openSub(page, f.id('deep'));
    const deep = inPlace(page, f.id('deep'));
    const db = await rect(deep);
    // A point of Deep's strip over a neighbour's own face — provably not over its pencil or any button.
    const spot = await stripSpot(page, f.id('deep'), [f.id('m1'), f.id('m2')], 'item');
    expect(spot, "some part of Deep's handle strip lies over a neighbour (not its pencil)").not.toBeNull();
    await page.mouse.click(spot!.x, spot!.y);
    await expect(node(page, spot!.id), 'the neighbour is selected').toHaveClass(/selected/);
    await expect(page.getByRole('dialog')).toHaveCount(0);
    // Inside Deep's edge, a click on its handle stays the handle's: the neighbour is not selected by it.
    await page.keyboard.press('Escape');
    await expect(node(page, spot!.id)).not.toHaveClass(/selected/);
    const corner = await rect(deep.locator(':scope > [data-resize="corner"]'));
    const inside = { x: Math.min(corner.x + corner.width / 2, db.x + db.width - 3), y: Math.min(corner.y + corner.height / 2, db.y + db.height - 3) };
    await page.mouse.click(inside.x, inside.y);
    await expect(node(page, spot!.id)).not.toHaveClass(/selected/);
    await expect(page.getByRole('dialog')).toHaveCount(0);
    expect(errors).toEqual([]);
  });

  test(`at ${W}: a plain click on the strip over a neighbour's pencil opens that neighbour's editor`, async ({ page, context }) => {
    await page.setViewportSize({ width: W, height: 1100 });
    const f = await importDash(page, context, (id) => [
      folder(id('svc'), 'Services', { x: 0, y: 0, w: 44, h: 32 }, [
        folder(id('mid'), 'Mid', null, [folder(id('deep'), 'Deep', null, kids(id, 2, 'D'), { display: 'collapsed' }), kid(id('m1'), 'M1'), kid(id('m2'), 'M2')], {
          display: 'collapsed', maxTiles: { cols: 6, rows: 4 }
        })
      ])
    ]);
    const errors = await openEditing(page, f.path, f.id('svc'));
    await openSub(page, f.id('mid'));
    await openSub(page, f.id('deep'));
    // The pencils show on hover: hover each neighbour so its pencil is drawn, then look for one under the strip.
    let spot: Awaited<ReturnType<typeof stripSpot>> = null;
    for (const m of ['m1', 'm2']) {
      await node(page, f.id(m)).hover();
      await expect(node(page, f.id(m)).locator('[data-edit-handle]')).toBeVisible();
      spot = await stripSpot(page, f.id('deep'), [f.id(m)], 'pencil');
      if (spot) break;
    }
    if (spot === null) {
      // Deep's strip never reaches a neighbour's pencil here (pencils sit 4 px in from a tile's corner): say so,
      // and prove it — no pass-through can reach a pencil at this width.
      for (const m of ['m1', 'm2']) {
        const pb = await rect(node(page, f.id(m)).locator('[data-edit-handle]'));
        for (const e of ['right', 'bottom', 'corner']) {
          const hb = await rect(inPlace(page, f.id('deep')).locator(`:scope > [data-resize="${e}"]`));
          const meet = hb.x < pb.x + pb.width && pb.x < hb.x + hb.width && hb.y < pb.y + pb.height && pb.y < hb.y + hb.height;
          expect(meet, `${W}: Deep's ${e} handle never covers ${m}'s pencil`).toBe(false);
        }
      }
      test.info().annotations.push({ type: 'note', description: `${W}: no strip point over a pencil; checked that none overlaps` });
    } else {
      await page.mouse.click(spot.x, spot.y);
      const dlg = page.getByRole('dialog', { name: 'Edit tile' });
      await expect(dlg).toBeVisible();
      await expect(dlg.locator('input#name')).toHaveValue(spot.id === f.id('m1') ? 'M1' : 'M2');
      await dlg.getByRole('button', { name: 'Cancel', exact: true }).click();
    }
    expect(errors).toEqual([]);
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
  await page.getByRole('button', { name: /^New folder, folder with 3 item/ }).click();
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
      await node(page, f.id('nf')).locator('.folder-collapsed-tile').click();
      await expect(inPlace(page, f.id('nf'))).toBeVisible();
      await settled(page);
      // Open the folder inside, wherever it is (turning the pages).
      const nf = inPlace(page, f.id('nf'));
      const body = nf.locator(':scope > .inplace-body');
      const next = nf.locator(':scope > .inplace-header [data-page-bar="next"]');
      const prev = nf.locator(':scope > .inplace-header [data-page-bar="prev"]');
      for (let i = 0; i < 5 && (await node(page, f.id('nf2')).locator('.folder-collapsed-tile').count()) === 0; i++) {
        await next.click();
        await settled(page);
      }
      await node(page, f.id('nf2')).locator('.folder-collapsed-tile').click();
      await expect(inPlace(page, f.id('nf2'))).toBeVisible();
      await settled(page);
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
      const edit = await pagesOf();
      expect(outlined, "edit mode outlines the open folder's maximum").toBe(true);
      expect(edit, 'edit mode pages exactly as view mode').toEqual(view);
      expect(errors).toEqual([]);
    });
  }
}
