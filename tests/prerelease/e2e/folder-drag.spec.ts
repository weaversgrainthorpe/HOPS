import { test, expect, type Page, type BrowserContext, type Locator } from './fixtures';
import { getCsrfToken, flourishesDone } from '../helpers';
// THE page model (the app's own pure geometry): a page's rows are asserted, not guessed.
import { folderPaging, openFolderContentBox } from '../../../frontend/src/lib/layout/geometry';

// Drag, drop and resize in the ordered, paged folder model. Every test is a REAL mouse drag in
// Chromium, and every result is checked in the SAVED document (not only on screen).

let seq = 0;
const made: string[] = [];
type Child = Record<string, unknown>;
type AnyNode = { id: string; kind: string; display?: string; placement?: { x: number; y: number; w: number; h: number }; content?: { children: AnyNode[] } };

const kid = (id: string, name: string, extra: Child = {}): Child => ({
  id, kind: 'tile', type: 'link', name, url: `https://${name.toLowerCase()}.example.lan/`, icon: 'mdi:lan',
  openMode: 'newtab', size: 'medium', order: 0, ...extra
});
const tile = (id: string, name: string, x: number, y: number): Child => kid(id, name, { placement: { x, y, w: 2, h: 2 } });
const folder = (id: string, name: string, box: { x: number; y: number; w: number; h: number } | null, children: Child[], extra: Child = {}): Child => ({
  id, kind: 'folder', name, display: 'expanded', shape: 'rounded', size: 'medium', contentSize: 'medium',
  ...(box ? { placement: box } : {}), content: { children }, ...extra
});
const kids = (id: (s: string) => string, n: number, prefix = 'K') =>
  Array.from({ length: n }, (_, i) => kid(id(`${prefix.toLowerCase()}${i + 1}`), `${prefix}${i + 1}`));

/** Import one dashboard (stored form, layoutVersion 2, one Main tab). */
async function importDash(page: Page, context: BrowserContext, children: (id: (s: string) => string) => Child[]) {
  const p = `m5d${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const dash = {
    id: id('dash'), name: `drag ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: {
      statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null,
      editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null
    },
    tabs: [{ id: id('tab'), name: 'Main', order: 0, root: { columns: 24, children: children(id) } }]
  };
  const doc = {
    format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard',
    config: { layoutVersion: 2, dashboards: [dash] }
  };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'm5d.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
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
const box = async (l: Locator) => {
  await flourishesDone(l.page()); // boxes at rest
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
  return errors;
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

/** Move (still pressed) in small steps to (x, y). */
async function glide(page: Page, from: { x: number; y: number }, x: number, y: number) {
  for (let i = 1; i <= 10; i++) {
    await page.mouse.move(from.x + ((x - from.x) * i) / 10, from.y + ((y - from.y) * i) / 10);
    await page.waitForTimeout(16);
  }
}

/** Grab `l` at its centre and drag to (x, y); the highlight must be an allowed target. */
async function dragCentre(page: Page, l: Locator, x: number, y: number) {
  const s = await box(l);
  await dragTo(page, s.x + s.width / 2, s.y + s.height / 2, x, y);
  await page.waitForTimeout(120);
}

async function allowedThenDrop(page: Page) {
  await expect(page.locator('.drag-layer .reason')).toHaveCount(0);
  await page.mouse.up();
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

/** The saved tab root (GET /api/config). */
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
const orderOf = (ns: AnyNode[], folderId: string) => (find(ns, folderId)?.content?.children ?? []).map((n) => n.id);

/** A point just inside an item's left edge, half way down: "before it", outside its centre (merge) zone. */
const leftEdge = (b: { x: number; y: number; width: number; height: number }) => ({ x: b.x + 8, y: b.y + b.height / 2 });

test.describe('drag and drop in ordered, paged folders', () => {
  test.use({ viewport: { width: 1280, height: 1000 } });

  test('a tile from the tab goes into an open folder at the pointer (before the item under it)', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      tile(id('t'), 'Tee', 0, 0),
      folder(id('f'), 'Box', { x: 0, y: 3, w: 14, h: 6 }, kids(id, 4))
    ]);
    const errors = await openEditing(page, f.path, f.id('t'));
    const to = leftEdge(await box(node(page, f.id('k3'))));
    await dragCentre(page, node(page, f.id('t')), to.x, to.y);
    await expect(page.locator('.drag-layer .marker')).toBeVisible(); // where it will go
    await allowedThenDrop(page);
    await expect(node(page, f.id('f')).locator('[data-container-id] > [data-node-id]')).toHaveCount(5);
    await saveDraft(page);
    const root = await savedRoot(page, f.id('dash'));
    expect(orderOf(root, f.id('f'))).toEqual(['k1', 'k2', 't', 'k3', 'k4'].map(f.id));
    expect(find(root, f.id('t'))?.placement, 'no placement inside a folder').toBeUndefined();
    expect(errors).toEqual([]);
  });

  test('reordering within a folder: an item dragged before another takes its place in the order', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [folder(id('f'), 'Box', { x: 0, y: 0, w: 14, h: 6 }, kids(id, 4))]);
    const errors = await openEditing(page, f.path, f.id('f'));
    const to = leftEdge(await box(node(page, f.id('k4'))));
    await dragCentre(page, node(page, f.id('k1')), to.x, to.y);
    await allowedThenDrop(page);
    await saveDraft(page);
    expect(orderOf(await savedRoot(page, f.id('dash')), f.id('f'))).toEqual(['k2', 'k3', 'k1', 'k4'].map(f.id));
    expect(errors).toEqual([]);
  });

  // (A view-mode open no longer reaches edit mode, so an older build's stored open state stands in here; that it
  // is ignored, and that forgetFolderMemory clears a moved-out folder's view and page, is folderView.test's.)
  test('out to the tab: a tile lands at the pointer; a sub-folder lands MINIMISED (an older build\'s stored open state ignored)', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      folder(id('f'), 'Box', { x: 0, y: 0, w: 14, h: 6 }, [...kids(id, 2), folder(id('s'), 'Sub', null, kids(id, 2, 'Z'))])
    ]);
    // An older build stored the sub-folder as open, on its page 2 and drilled (ignored now: views are never stored).
    await page.goto(f.path);
    await page.evaluate((d) => {
      localStorage.setItem(`hops.folderView.${d.dash}`, JSON.stringify({ [d.s]: 'expanded' }));
      localStorage.setItem(`hops.folderNav.${d.dash}`, JSON.stringify({ page: { [d.s]: 1 }, drill: {} }));
    }, { dash: f.id('dash'), s: f.id('s') });
    const errors = await openEditing(page, f.path, f.id('f'));
    const fb = await box(node(page, f.id('f')));
    await dragCentre(page, node(page, f.id('k2')), fb.x + 60, fb.y + fb.height + 80);
    await allowedThenDrop(page);
    await dragCentre(page, node(page, f.id('s')), fb.x + fb.width + 250, fb.y + 60);
    await allowedThenDrop(page);
    await saveDraft(page);
    const root = await savedRoot(page, f.id('dash'));
    expect(root.map((n) => n.id).sort()).toEqual([f.id('f'), f.id('k2'), f.id('s')].sort());
    expect(find(root, f.id('k2'))?.placement).toMatchObject({ w: 4, h: 4 });
    // Its default open box: Medium x 3 by x 2 (6 x 4), already the Medium minimum (4 high at the reference cell).
    expect(find(root, f.id('s'))).toMatchObject({ display: 'collapsed', placement: { w: 12, h: 8 } });
    expect(orderOf(root, f.id('f'))).toEqual([f.id('k1')]);
    // View mode: the moved-out sub-folder is minimised, as it starts (nothing stored overrides it).
    await page.locator('[aria-label="Exit edit mode"]').click();
    await expect(node(page, f.id('s'))).toHaveClass(/collapsed/);
    await page.reload();
    await expect(node(page, f.id('s'))).toHaveClass(/collapsed/);
    expect(errors).toEqual([]);
  });

  test('folder to folder: an open folder dropped on another folder\'s title bar goes in at its end', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      folder(id('one'), 'One', { x: 0, y: 0, w: 8, h: 6 }, kids(id, 1, 'A')),
      folder(id('two'), 'Two', { x: 12, y: 0, w: 12, h: 6 }, kids(id, 2, 'B'))
    ]);
    const errors = await openEditing(page, f.path, f.id('one'));
    const onebar = await box(node(page, f.id('one')).locator('.folder-header'));
    const twobar = await box(node(page, f.id('two')).locator('.folder-header'));
    await dragTo(page, onebar.x + 60, onebar.y + onebar.height / 2, twobar.x + 80, twobar.y + twobar.height / 2);
    await page.waitForTimeout(120);
    await expect(page.locator('.drag-layer .cue')).toContainText('Into "Two"');
    await allowedThenDrop(page);
    await saveDraft(page);
    const root = await savedRoot(page, f.id('dash'));
    expect(orderOf(root, f.id('two'))).toEqual(['b1', 'b2', 'one'].map(f.id));
    expect(find(root, f.id('one'))?.placement).toBeUndefined();
    expect(orderOf(root, f.id('one'))).toEqual([f.id('a1')]);
    expect(errors).toEqual([]);
  });

  test('onto a sub-folder tile: its centre puts the item inside (at its end); its edge puts it before the sub-folder', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      tile(id('t'), 'Tee', 0, 0),
      tile(id('u'), 'You', 2, 0),
      folder(id('f'), 'Box', { x: 0, y: 3, w: 14, h: 6 }, [kid(id('k1'), 'K1'), folder(id('s'), 'Sub', null, [kid(id('z'), 'Z')])])
    ]);
    const errors = await openEditing(page, f.path, f.id('t'));
    const sb = await box(node(page, f.id('s')));
    await dragCentre(page, node(page, f.id('t')), sb.x + sb.width / 2, sb.y + sb.height / 2);
    await expect(page.locator('.drag-layer .cue')).toContainText('Into "Sub"');
    await allowedThenDrop(page);
    const to = leftEdge(await box(node(page, f.id('s'))));
    await dragCentre(page, node(page, f.id('u')), to.x, to.y);
    await allowedThenDrop(page);
    await saveDraft(page);
    const root = await savedRoot(page, f.id('dash'));
    expect(orderOf(root, f.id('s'))).toEqual(['z', 't'].map(f.id));
    expect(orderOf(root, f.id('f'))).toEqual(['k1', 'u', 's'].map(f.id));
    expect(errors).toEqual([]);
  });

  // Review fix round 1 (batch E): « ‹ appear on page 2, but their slots are kept on page 1 (hidden spacers),
  // so › never moves from under a still pointer and holding on goes page after page.
  test('holding still over › of a tab folder with 5 pages turns page after page (› never moves)', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      tile(id('t'), 'Tee', 0, 0),
      folder(id('f'), 'Box', { x: 0, y: 3, w: 8, h: 6 }, kids(id, 40))
    ]);
    await openEditing(page, f.path, f.id('t'));
    const body = node(page, f.id('f')).locator(':scope > [data-folder-page]');
    const next = node(page, f.id('f')).locator(':scope > .folder-body > nav [data-page-bar="next"]');
    const nb = await box(next);
    await dragCentre(page, node(page, f.id('t')), nb.x + nb.width / 2, nb.y + nb.height / 2);
    for (const p of ['1', '2', '3']) {
      await expect(body, `holding: page ${Number(p) + 1}`).toHaveAttribute('data-folder-page', p, { timeout: 3000 });
      const now = await box(next);
      expect(Math.abs(now.x - nb.x) + Math.abs(now.y - nb.y), `› stays under the pointer on page ${Number(p) + 1}`).toBeLessThan(0.5);
    }
    await page.keyboard.press('Escape');
    await page.mouse.up();
  });

  test('holding still over › in an inner folder\'s title bar turns page after page (› never moves)', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      tile(id('t'), 'Tee', 0, 0),
      folder(id('f'), 'Box', { x: 0, y: 3, w: 14, h: 6 }, [folder(id('s'), 'Sub', null, kids(id, 60, 'S'), { display: 'collapsed' })])
    ]);
    await openEditing(page, f.path, f.id('t'));
    await node(page, f.id('s')).locator('.folder-collapsed-tile').click();
    const inner = page.locator(`.tab-canvas [data-open-in-place="${f.id('s')}"]`);
    await expect(inner).toBeVisible();
    const body = inner.locator(':scope > .inplace-body');
    const next = inner.locator(':scope > .inplace-header nav [data-page-bar="next"]');
    await expect(next).toBeVisible();
    await page.waitForTimeout(400);
    const nb = await box(next);
    await dragCentre(page, node(page, f.id('t')), nb.x + nb.width / 2, nb.y + nb.height / 2);
    for (const p of ['1', '2']) {
      await expect(body, `holding: page ${Number(p) + 1}`).toHaveAttribute('data-folder-page', p, { timeout: 3000 });
      const now = await box(next);
      expect(Math.abs(now.x - nb.x) + Math.abs(now.y - nb.y), `› stays under the pointer on page ${Number(p) + 1}`).toBeLessThan(0.5);
    }
    await page.keyboard.press('Escape');
    await page.mouse.up();
  });

  test('holding over the page bar\'s › turns to page 2; the drop lands there, in place', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      tile(id('t'), 'Tee', 0, 0),
      folder(id('f'), 'Box', { x: 0, y: 3, w: 8, h: 6 }, kids(id, 9))
    ]);
    const errors = await openEditing(page, f.path, f.id('t'));
    const body = node(page, f.id('f')).locator('[data-folder-page]');
    const per = Number(await body.getAttribute('data-folder-per-page'));
    expect(per, 'the box is overfull: two pages').toBeLessThan(9);
    expect(Math.ceil(9 / per)).toBe(2);
    const next = node(page, f.id('f')).locator('[data-page-bar="next"]');
    const nb = await box(next);
    await dragCentre(page, node(page, f.id('t')), nb.x + nb.width / 2, nb.y + nb.height / 2);
    await expect(next).toHaveClass(/holding/); // the hold shows
    await expect(body).toHaveAttribute('data-folder-page', '1', { timeout: 2000 });
    const first = node(page, f.id(`k${per + 1}`));
    await expect(first).toBeVisible();
    const to = leftEdge(await box(first));
    await glide(page, { x: nb.x + nb.width / 2, y: nb.y + nb.height / 2 }, to.x, to.y);
    await page.waitForTimeout(120);
    await allowedThenDrop(page);
    await saveDraft(page);
    const want = kids(f.id, 9).map((k) => k.id as string);
    want.splice(per, 0, f.id('t'));
    expect(orderOf(await savedRoot(page, f.id('dash')), f.id('f'))).toEqual(want);
    expect(errors).toEqual([]);
  });

  // Task 6 rewrite of the drill-era "go back up" test: folders open in place now, so the outer folder's own
  // level never has to be returned to. With a folder open in place inside it, the outer folder's title bar (a
  // tab shape: its tab) still takes a drop (its end), and its own items beside the open folder take a drop
  // between them — the drop lands on that level, never inside the open folder.
  for (const shape of ['rounded', 'folder-flat'] as const) {
    test(`${shape}: with a folder open in place inside, the outer folder's ${shape === 'rounded' ? 'title bar' : 'tab'} and its own items take the drop on that level`, async ({ page, context }) => {
      const f = await importDash(page, context, (id) => [
        tile(id('t'), 'Tee', 0, 0),
        tile(id('u'), 'You', 2, 0),
        folder(id('f'), 'Box', { x: 0, y: 3, w: 14, h: 8 }, [kid(id('k1'), 'K1'), folder(id('s'), 'Sub', null, kids(id, 2, 'Z'), { shape, display: 'collapsed' })], { shape })
      ]);
      const errors = await openEditing(page, f.path, f.id('t'));
      await node(page, f.id('s')).locator('.folder-collapsed-tile').click();
      const open = page.locator(`.tab-canvas [data-open-in-place="${f.id('s')}"]`);
      await expect(open).toBeVisible();
      await flourishesDone(page);
      const head = node(page, f.id('f')).locator(':scope > .folder-header');
      const bar = shape === 'rounded' ? head : head.locator(':scope > [data-folder-tab]');
      await expect(bar).toContainText('Box');
      const cb = await box(bar);
      await dragCentre(page, node(page, f.id('t')), cb.x + cb.width / 2, cb.y + cb.height / 2);
      await expect(page.locator('.drag-layer .cue')).toContainText('Into "Box"');
      await allowedThenDrop(page);
      await expect(open, 'the folder open inside stays open').toBeVisible();
      const to = leftEdge(await box(node(page, f.id('k1'))));
      await dragCentre(page, node(page, f.id('u')), to.x, to.y);
      await page.waitForTimeout(200); // the place shows once the pointer rests on it
      await expect(page.locator('.drag-layer .marker')).toBeVisible();
      await allowedThenDrop(page);
      await saveDraft(page);
      const root = await savedRoot(page, f.id('dash'));
      expect(orderOf(root, f.id('f'))).toEqual(['u', 'k1', 's', 't'].map(f.id));
      expect(orderOf(root, f.id('s'))).toEqual(['z1', 'z2'].map(f.id));
      expect(errors).toEqual([]);
    });
  }

  test('merge is unchanged inside a folder: first a "before" marker, then held on the centre a new folder in its place', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [folder(id('f'), 'Box', { x: 0, y: 0, w: 14, h: 6 }, kids(id, 3))]);
    const errors = await openEditing(page, f.path, f.id('f'));
    const k3 = await box(node(page, f.id('k3')));
    await dragCentre(page, node(page, f.id('k1')), k3.x + k3.width / 2, k3.y + k3.height / 2);
    await expect(page.locator('.drag-layer .marker')).toBeVisible(); // before the hold ripens: a place in the order
    await expect(page.locator('.drag-layer .cue')).toContainText(/hold to make a folder/i);
    await page.waitForTimeout(700);
    await expect(page.locator('.drag-layer .cue')).toHaveText(/^\s*Make a folder\s*$/i);
    await page.mouse.up();
    const dlg = page.getByRole('dialog', { name: 'Edit folder' });
    await expect(dlg).toBeVisible();
    await dlg.getByRole('button', { name: /^Save/ }).click();
    await expect(dlg).toBeHidden();
    await saveDraft(page);
    const root = await savedRoot(page, f.id('dash'));
    const order = orderOf(root, f.id('f'));
    expect(order).toHaveLength(2);
    expect(order[0]).toBe(f.id('k2'));
    const made = find(root, order[1])!;
    expect(made.kind).toBe('folder');
    expect(made.content!.children.map((n) => n.id)).toEqual(['k3', 'k1'].map(f.id));
    expect(errors).toEqual([]);
  });

  for (const shape of ['rounded', 'folder-flat'] as const) {
    test(`${shape}: resize — a corner drag snaps to cells and stops at the one minimum; its page is folderPaging's rows`, async ({ page, context }) => {
      // At the reference width (1920) the minimum box draws its page as saved; narrower grids
      // draw it taller in view mode and say so in edit mode (reference-cell.spec.ts).
      await page.setViewportSize({ width: 1920, height: 1100 });
      const f = await importDash(page, context, (id) => [folder(id('f'), 'Box', { x: 0, y: 0, w: 12, h: 8 }, kids(id, 3), { shape })]);
      const errors = await openEditing(page, f.path, f.id('f'));
      const fbox = node(page, f.id('f'));
      const corner = fbox.locator(':scope > [data-resize="corner"]');
      await fbox.hover();
      const cb = await box(corner);
      const start = await box(fbox);
      await dragTo(page, cb.x + cb.width / 2, cb.y + cb.height / 2, start.x + 20, start.y + 20); // far below the minimum
      await page.waitForTimeout(120);
      await expect(page.locator('.drag-layer .target')).toBeVisible();
      await page.mouse.up();
      await saveDraft(page);
      const saved = find(await savedRoot(page, f.id('dash')), f.id('f'))!;
      // geometry.minOpenFolderCells('medium'): one minimum for every shape.
      expect(saved.placement).toMatchObject({ x: 0, y: 0, w: 6, h: 8 });
      const fb = await box(fbox);
      const cell = fb.width / 3;
      expect(Math.abs(fb.height - 4 * cell), 'the box is 3 x 4 cells').toBeLessThanOrEqual(1);
      // The page at the minimum, from THE page model, at the reference cell: one row (one item) for
      // every shape, Rounded too (the reference cell leaves no spare row). Both page: 3 items.
      const want = folderPaging(openFolderContentBox({ widthPx: fb.width, heightPx: fb.height }, shape), 'medium', cell, 3, 0);
      expect(want.pageBar, 'still paged: the 3 items need a second page').toBe(true);
      expect(want.perRow).toBe(1);
      expect(want.rowsPerPage, 'rows at the minimum (1920 px, the reference)').toBe(1);
      // Drawn: exactly that page — whole items above the page bar, the bar inside the box (nothing clipped).
      const items = fbox.locator('[data-container-id] > [data-node-id]');
      await expect(items).toHaveCount(want.perPage);
      const bar = await box(fbox.locator('nav.page-bar'));
      const rows = new Set<number>();
      for (let i = 0; i < want.perPage; i++) {
        const item = await box(items.nth(i));
        rows.add(Math.round(item.y));
        expect(item.x + item.width).toBeLessThanOrEqual(fb.x + fb.width);
        expect(item.y + item.height).toBeLessThanOrEqual(bar.y + 1);
      }
      expect(rows.size, 'drawn rows').toBe(want.rowsPerPage);
      expect(bar.y + bar.height).toBeLessThanOrEqual(fb.y + fb.height);
      expect(errors).toEqual([]);
    });
  }

  // ---- Fix round 1

  test('an empty open folder shows the "Into" cue while dragged over, and the drop lands inside', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      tile(id('t'), 'Tee', 0, 0),
      folder(id('e'), 'Empty', { x: 0, y: 3, w: 10, h: 6 }, [])
    ]);
    const errors = await openEditing(page, f.path, f.id('t'));
    const body = await box(node(page, f.id('e')).locator('.folder-body'));
    await dragCentre(page, node(page, f.id('t')), body.x + body.width / 2, body.y + body.height / 2);
    const cue = page.locator('.drag-layer .cue');
    await expect(cue).toContainText('Into "Empty"');
    const cb = await box(cue); // drawn on the folder's body
    expect(Math.abs(cb.x - body.x)).toBeLessThanOrEqual(1);
    expect(Math.abs(cb.width - body.width)).toBeLessThanOrEqual(1);
    await allowedThenDrop(page);
    await saveDraft(page);
    expect(orderOf(await savedRoot(page, f.id('dash')), f.id('e'))).toEqual([f.id('t')]);
    expect(errors).toEqual([]);
  });

  test('the right half of the last item on a full page puts the drop after it', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      tile(id('t'), 'Tee', 0, 0),
      folder(id('f'), 'Box', { x: 0, y: 3, w: 8, h: 6 }, kids(id, 9))
    ]);
    const errors = await openEditing(page, f.path, f.id('t'));
    const per = Number(await node(page, f.id('f')).locator('[data-folder-page]').getAttribute('data-folder-per-page'));
    expect(per).toBeLessThan(9); // page 1 is full
    const last = await box(node(page, f.id(`k${per}`)));
    // Right half, outside the centre zone (no merge hold).
    await dragCentre(page, node(page, f.id('t')), last.x + last.width - 8, last.y + last.height / 2);
    await expect(page.locator('.drag-layer .marker')).toBeVisible();
    await allowedThenDrop(page);
    await saveDraft(page);
    const want = kids(f.id, 9).map((k) => k.id as string);
    want.splice(per, 0, f.id('t'));
    expect(orderOf(await savedRoot(page, f.id('dash')), f.id('f'))).toEqual(want);
    expect(errors).toEqual([]);
  });

  for (const W of [1920, 1280]) test(`resize stops at the room a Large-contents sub-folder needs open (ruling E and its bar: 13 x 13); opened there at ${W}, its tiles are whole at their size, or said smaller (never a silent clip)`, async ({ page, context }) => {
    await page.setViewportSize({ width: W, height: 1100 }); // the reference width, and a narrower one
    const f = await importDash(page, context, (id) => [
      folder(id('f'), 'Box', { x: 0, y: 0, w: 12, h: 9 }, [kid(id('k1'), 'K1'), folder(id('s'), 'Sub', null, kids(id, 2, 'Z'), { contentSize: 'large' })], { contentSize: 'small' })
    ]);
    const errors = await openEditing(page, f.path, f.id('f'));
    const fbox = node(page, f.id('f'));
    await fbox.hover();
    const cb = await box(fbox.locator(':scope > [data-resize="corner"]'));
    const start = await box(fbox);
    await dragTo(page, cb.x + cb.width / 2, cb.y + cb.height / 2, start.x + 20, start.y + 20);
    await page.waitForTimeout(120);
    await page.mouse.up();
    await saveDraft(page);
    // Large contents (10 x 12) plus one cell each way for Sub's own bar and padding, open — and across, Sub's
    // title bar (11 cells, batch D2) and the padding: 13.
    expect(find(await savedRoot(page, f.id('dash')), f.id('f'))!.placement).toMatchObject({ x: 0, y: 0, w: 13, h: 13 });
    // Opened at that minimum: never a note, never clipped, its tiles at a Large tile's size.
    await node(page, f.id('s')).locator('.folder-collapsed-tile').focus();
    await page.keyboard.press('Enter');
    const sub = page.locator(`.tab-canvas [data-open-in-place="${f.id('s')}"]`);
    await expect(sub).toBeVisible();
    await expect(page.locator('[data-folder-open-no-room]')).toHaveCount(0);
    await expect(fbox.locator('[data-folder-too-small]')).toHaveCount(0);
    const fb = await box(fbox);
    const items = sub.locator('.inplace-body [data-container-id] > [data-node-id]');
    expect(await items.count()).toBeGreaterThan(0);
    const cell = (await page.locator('.tab-canvas').boundingBox())!.width / 48;
    for (let i = 0; i < (await items.count()); i++) {
      const item = await box(items.nth(i));
      expect(item.x + item.width).toBeLessThanOrEqual(fb.x + fb.width + 1);
      expect(item.y + item.height).toBeLessThanOrEqual(fb.y + fb.height + 1);
      if (W === 1920) expect(Math.abs(item.width - 8 * cell), 'a Large tile at its size').toBeLessThanOrEqual(2);
      else if (item.width < 8 * cell - 2) {
        // Edit mode draws the SAVED box: narrower than the reference, its px chrome leaves less room, so a
        // tile drawn smaller is named in the box's note (strip or bar), never clipped silently.
        const said = fbox.locator('[data-folder-item-too-big], [data-folder-notes-in-bar]');
        await expect(said.first()).toBeVisible();
      }
    }
    expect(errors).toEqual([]);
  });

  // The multi-select guard: an open folder's bar at the Medium minimum (3 cells) — its tick box, Edit handle,
  // minimise, icon and any warning — stays inside the folder and off the name's close target, at 1280 and on the
  // narrowest grid: a viewport whose canvas is just over the grid's 768 px start, worked out from the real page (the
  // canvas is the viewport less 32 px a side and the page scrollbar's kept gutter, app.css scrollbar-gutter: stable),
  // so a change to the gutter or the padding can never quietly turn this into a stacked tab. Warnings never give way
  // (compact on a narrow bar); the icon and minimise do (minimise is also in the folder's menu).
  for (const which of ['1280', 'narrowest grid'] as const) {
    test(`at the Medium minimum (3 cells), viewport ${which}: the bar's tick box, Edit handle, minimise and warnings stay off the name's close target and inside the folder (multi-select guard)`, async ({ page, context }) => {
      let vw = which === '1280' ? 1280 : 900;
      await page.setViewportSize({ width: vw, height: 1200 });
      const f = await importDash(page, context, (id) => [
        folder(id('f'), 'Box', { x: 0, y: 0, w: 3, h: 4 }, kids(id, 2), { icon: 'mdi:home' }),
        tile(id('n'), 'Next', 3, 0), // the right-hand neighbour: nothing of a bar may be drawn over it
        // A box with a note in its bar: Large contents, stored (below) at the Medium minimum.
        folder(id('g'), 'Noted', { x: 0, y: 5, w: 6, h: 8 }, kids(id, 6, 'L').map((k) => ({ ...k, size: 'large' })), { contentSize: 'large', icon: 'mdi:home' }),
        tile(id('n2'), 'Next2', 6, 5),
        // A box whose background image fails: the failed-background warning in its bar.
        folder(id('b'), 'Broken', { x: 0, y: 14, w: 3, h: 4 }, kids(id, 2, 'B'), { icon: 'mdi:home', background: { type: 'image', value: `/backgrounds/m6guard${Date.now().toString(36)}-missing.jpg` } }),
        tile(id('n3'), 'Next3', 3, 14),
        // A wider folder (6 cells), well clear of the icon's give-way width.
        folder(id('w'), 'Wide', { x: 0, y: 19, w: 6, h: 4 }, kids(id, 2, 'W'), { icon: 'mdi:home' }),
        // A wide folder (16 cells) whose background image fails: room enough to say its warning in words.
        folder(id('wb'), 'Broad', { x: 0, y: 24, w: 8, h: 4 }, kids(id, 2, 'V'), { icon: 'mdi:home', background: { type: 'image', value: `/backgrounds/m6guardwide${Date.now().toString(36)}-missing.jpg` } }),
        // Both warnings at once, as a minimum-size box with a broken image gets them: the box's notes (with their
        // fix) and the failed background — at 840 they end right at the folder's edge, so this pins it.
        folder(id('g2'), 'Both', { x: 0, y: 29, w: 6, h: 8 }, kids(id, 6, 'M').map((k) => ({ ...k, size: 'large' })), { contentSize: 'large', icon: 'mdi:home', background: { type: 'image', value: `/backgrounds/m6guardboth${Date.now().toString(36)}-missing.jpg` } }),
        tile(id('n4'), 'Next4', 6, 29)
      ]);
      // The Noted box as stored below its minimum (an older document, or a smaller screen's save).
      await page.route('**/api/config', async (route) => {
        if (route.request().method() !== 'GET') return route.continue();
        const resp = await route.fetch();
        const cfg = await resp.json();
        for (const d of cfg.dashboards ?? []) for (const t of d.tabs ?? []) for (const n of t.root?.children ?? []) {
          if (n.id === f.id('g') || n.id === f.id('g2')) n.placement = { ...n.placement, w: 6, h: 8 }; // stored cells: the 3 x 4 Medium minimum
        }
        await route.fulfill({ response: resp, json: cfg });
      });
      const errors = await openEditing(page, f.path, f.id('f'));
      if (vw < 1000) {
        // From the real canvas: shrink the viewport by what the canvas has over 769 px.
        const at900 = (await page.locator('.tab-canvas').first().boundingBox())!.width;
        vw = Math.round(900 - (at900 - 769));
        await page.setViewportSize({ width: vw, height: 1200 });
        await expect.poll(async () => (await page.locator('.tab-canvas').first().boundingBox())!.width).toBeLessThan(800);
        const canvas = (await page.locator('.tab-canvas').first().boundingBox())!;
        expect(canvas.width, `the canvas at ${vw} px is a grid (at least 768 px), not stacked`).toBeGreaterThanOrEqual(768);
        expect(canvas.width, `the canvas at ${vw} px is just over the grid's start`).toBeLessThan(800);
      }
      type R = { x: number; y: number; width: number; height: number };
      const meets = (a: R, b: R) => a.x < b.x + b.width - 0.5 && b.x < a.x + a.width - 0.5 && a.y < b.y + b.height - 0.5 && b.y < a.y + a.height - 0.5;
      const inside = (a: R, o: R) => a.x >= o.x - 0.5 && a.y >= o.y - 0.5 && a.x + a.width <= o.x + o.width + 0.5 && a.y + a.height <= o.y + o.height + 0.5;

      async function check(key: string, name: string, warning?: string) {
        const fold = node(page, f.id(key));
        const bar = fold.locator(':scope > .folder-header');
        await fold.scrollIntoViewIfNeeded();
        // Hover the bar at its left edge (not the name), so its tick box and handle show.
        const bb = await box(bar);
        await page.mouse.move(bb.x + 3, bb.y + bb.height / 2);
        // Edit mode: the tick box is the badge inside the folder's top-left corner (Task 120, Task 134), not in the bar.
        const tick = fold.locator(':scope > [data-tick-box]');
        await expect(bar.locator('[data-tick-box]')).toHaveCount(0);
        const handle = page.getByRole('button', { name: `Edit ${name}`, exact: true });
        const minimise = bar.locator(`[data-folder-minimise="${f.id(key)}"]`);
        await expect(tick).toHaveCSS('opacity', '1');
        await expect(handle).toBeVisible();
        const fb = await box(fold);
        if (vw < 1000) expect(fb.width, `${name}: the tab is a grid here (not stacked), at its narrowest cells`).toBeLessThan(120);
        const hb = await box(bar.locator('h3'));
        const cb = await box(bar.locator('h3 .title-close'));
        const tb = await box(tick);
        const eb = await box(handle);
        // The badge may cover the name's first letter or two (owner, 2026-11-22): at 1280 the name's target keeps part
        // of its own beside it. On the narrowest grid a 3-cell bar's name (its icon given way, about 17 px) can lie
        // wholly under the badge in edit mode; the folder's menu has Minimise there (Task 117).
        if (meets(tb, cb) && vw >= 1000) expect(cb.x + cb.width - Math.max(cb.x, tb.x + tb.width), `${name}: the name's target beside the tick box`).toBeGreaterThanOrEqual(8);
        expect(meets(eb, cb), `${name}: the Edit handle never covers the name's close target`).toBe(false);
        expect(inside(eb, fb), `${name}: the Edit handle is inside the folder`).toBe(true);
        // Inside the folder's corner (Task 134): the edit handle's inset mirrored (handleFit tickInset), from its outer edge.
        const ti = Math.min(4, Math.max(1, Math.min(Math.min(4, Math.max(2, Math.round(Math.min(fb.width, fb.height) * 0.04))), Math.floor(fb.width) - 49)));
        expect(Math.abs(tb.x - fb.x - ti), `${name}: the tick box is ${ti} px in from the folder's left`).toBeLessThanOrEqual(0.6);
        expect(Math.abs(tb.y - fb.y - ti), `${name}: the tick box is ${ti} px in from the folder's top`).toBeLessThanOrEqual(0.6);
        expect([tb.width, tb.height], `${name}: the tick box is 24 x 24`).toEqual([24, 24]);
        // Task 120 (known, reported), Task 134: on the narrowest grid a 3-cell bar with a warning hangs its Edit handle's
        // 28 px target under the tick box, now up to 11 px since the box sits inside the corner (the badge on top; the
        // handle keeps the rest; its pencil is drawn clear of it; the folder's menu has Edit…). Everywhere else: apart.
        const overlapX = Math.min(tb.x + tb.width, eb.x + eb.width) - Math.max(tb.x, eb.x);
        if (vw >= 1000 || !warning) expect(meets(tb, eb), `${name}: the tick box ${JSON.stringify(tb)} and the Edit handle ${JSON.stringify(eb)} do not overlap`).toBe(false);
        else expect(overlapX, `${name}: the tick box over the Edit handle by at most 11 px`).toBeLessThanOrEqual(11);
        // Nothing of the bar is drawn outside the folder.
        const drawn = await bar.evaluate((el) => Array.from(el.querySelectorAll('*'))
          .map((c) => c.getBoundingClientRect())
          .filter((r) => r.width > 0 && r.height > 0)
          .map((r) => ({ x: r.x, y: r.y, width: r.width, height: r.height })));
        for (const r of drawn) expect(inside(r, fb), `${name}: bar content ${JSON.stringify(r)} inside the folder ${JSON.stringify(fb)}`).toBe(true);
        if (warning) {
          // The warning never gives way: visible, saying what is wrong (title), clear of the handle.
          const w = bar.locator(warning);
          await expect(w).toBeVisible();
          const wb = await box(w);
          expect(inside(wb, fb), `${name}: the warning is inside the folder`).toBe(true);
          expect(meets(eb, wb), `${name}: the Edit handle never covers the warning`).toBe(false);
          expect(meets(tb, wb), `${name}: the tick box never covers the warning`).toBe(false);
          // Its words are in the page (no native title where revealNote shows them: batch J M2).
          expect(((await w.textContent()) ?? '').trim(), `${name}: the warning says what is wrong`).not.toBe('');
        }
        if (vw >= 1000 && !warning) {
          expect(inside(await box(minimise), fb), `${name}: the minimise control is shown, inside the folder`).toBe(true);
          // And the user's way in still works: hovering the name (its close target) reveals the handle.
          await bar.locator('h3 .title-close').hover();
          await expect(handle).toBeVisible();
        }
        if (vw < 1000) {
          await expect(minimise).toBeHidden();
          await expect(bar.locator('.folder-icon-backing')).toBeHidden();
        }
        return bar;
      }

      await check('f', 'Box');
      const noted = await check('g', 'Noted', `[data-folder-notes-in-bar="${f.id('g')}"]`);
      // Owner K2: the red mark is the one warning and always shows. Its one-click fix stays reachable: inline (a
      // normal control, not red, its tip only what a click does) where the bar has room; in the tightest bar the fix
      // gives way to the name and a press on the mark shows the notes with the fix (Task 56 fix round 1, M2).
      const notedBox = await box(node(page, f.id('g')));
      const mark = noted.locator(`[data-folder-notes-mark="${f.id('g')}"]`);
      await expect(mark).toBeVisible();
      expect(inside(await box(mark), notedBox), 'Noted: the red mark is inside the folder').toBe(true);
      const fix = noted.locator('button.bar-fix');
      const notCovered = (l: typeof fix) => l.evaluate((el) => {
        const r = el.getBoundingClientRect();
        const hit = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
        return !!hit && el.contains(hit);
      });
      if (await fix.isVisible()) {
        await expect(fix).toHaveAttribute('title', 'Make this folder big enough');
        await expect(fix).toHaveAccessibleName('Make this folder big enough');
        expect(await fix.evaluate((el) => getComputedStyle(el).color), 'Noted: the fix is not drawn in the warning colour')
          .not.toBe(await mark.evaluate((el) => getComputedStyle(el).color));
        expect(await notCovered(fix), 'Noted: the fix button is not covered').toBe(true);
      } else {
        expect(vw, 'only the tightest bar drops the inline fix').toBeLessThan(1000);
        // The name keeps some text (its ellipsis at least).
        const name = noted.locator('h3 .title-text');
        expect((await box(name)).width, 'Noted: the name keeps some text').toBeGreaterThanOrEqual(5);
        // Cut to about its ellipsis here, the whole name is a hover away (the hover card: rulebook, never lost). Since
        // Task 134 the tick box sits inside the folder's corner and, in this tightest bar, can lie over the whole short
        // name in edit mode (the owner's accepted cover, Task 120 concern 1): then the press below is the way to the
        // full name, as on touch.
        const nb = await box(name);
        const tk = await box(node(page, f.id('g')).locator(':scope > [data-tick-box]'));
        // The part of the name right of the tick box (its centre may lie under it).
        const free = nb.x + nb.width - Math.max(nb.x, tk.x + tk.width);
        if (free >= 2) {
          await name.hover({ position: { x: nb.x + nb.width - free / 2 - nb.x, y: nb.height / 2 } });
          await expect(page.getByTestId('hover-card')).toContainText('Noted');
        }
        await page.mouse.move(0, 0);
        expect(await notCovered(mark), 'Noted: the red mark is not covered').toBe(true);
      }
      // By keyboard: Enter on the mark shows the notes with the fix, focus on it; the popup is on screen; Escape
      // closes it and focus goes back to the mark.
      await mark.focus();
      await page.keyboard.press('Enter');
      const notePop = page.locator('[data-reveal-note]');
      await expect(notePop).toBeVisible();
      const popFix = notePop.getByRole('button', { name: 'Make this folder big enough' });
      await expect(popFix).toBeFocused();
      const pb = await box(notePop);
      const vp = page.viewportSize()!;
      expect(pb.x >= 0 && pb.y >= 0 && pb.x + pb.width <= vp.width && pb.y + pb.height <= vp.height, 'Noted: the popup is on screen').toBe(true);
      await page.keyboard.press('Escape');
      await expect(notePop).toHaveCount(0);
      await expect(mark).toBeFocused();
      const broken = await check('b', 'Broken', '[data-bg-failed="folder"]');
      // Its full text is reachable without hover (touch): a press shows it in a popup; Escape closes it.
      const bw = broken.locator('[data-bg-failed="folder"]');
      await bw.click();
      const pop = page.locator('[data-reveal-note]');
      await expect(pop).toBeVisible();
      await expect(pop).toHaveText("Background image couldn't be loaded");
      await expect(bw).toHaveAttribute('aria-expanded', 'true');
      await expect(bw).toHaveAttribute('aria-describedby', (await pop.getAttribute('id'))!);
      await page.keyboard.press('Escape');
      await expect(pop).toHaveCount(0);
      await expect(bw).toHaveAttribute('aria-expanded', 'false');
      // Both warnings in one bar: each visible, inside the folder, clear of the handle; the fix not covered.
      const both = await check('g2', 'Both', `[data-folder-notes-in-bar="${f.id('g2')}"]`);
      const bothBadge = both.locator('[data-bg-failed="folder"]');
      await expect(bothBadge).toBeVisible();
      const bothBox = await box(node(page, f.id('g2')));
      expect(inside(await box(bothBadge), bothBox), 'Both: the failed-background warning is inside the folder').toBe(true);
      const bothMark = both.locator(`[data-folder-notes-mark="${f.id('g2')}"]`);
      await expect(bothMark).toBeVisible();
      expect(inside(await box(bothMark), bothBox), 'Both: the red mark is inside the folder').toBe(true);
      expect(await notCovered(bothMark), 'Both: the red mark is not covered').toBe(true);
      const bothFix = both.locator('button.bar-fix');
      if (await bothFix.isVisible()) expect(await notCovered(bothFix), 'Both: the fix button is not covered').toBe(true);
      else expect(vw, 'only the tightest bar drops the inline fix').toBeLessThan(1000);
      if (vw >= 1000) {
        // A wide folder says its warning in words (never only the bare "!" mark), with its icon and minimise.
        const broad = await check('wb', 'Broad', '[data-bg-failed="folder"]');
        const said = broad.locator('[data-bg-failed="folder"]');
        expect((await said.innerText()).trim(), 'Broad: the warning has its text').not.toBe('');
        expect((await box(said)).width, 'Broad: the warning shows its text, not only the mark').toBeGreaterThan(120);
        await expect(broad.locator(':scope > .icon-slot > .folder-icon-backing')).not.toHaveCSS('display', 'none');
        await expect(broad.locator(':scope > .icon-slot > .tick-box')).toHaveCount(0);
        await expect(broad.locator(`[data-folder-minimise="${f.id('wb')}"]`)).toBeVisible();
        // Where there is room, the icon and minimise are drawn as ever (the give-way is only for narrow bars).
        const wide = await check('w', 'Wide');
        await expect(wide.locator(':scope > .icon-slot > .folder-icon-backing')).not.toHaveCSS('display', 'none');
      }
      expect(errors).toEqual([]);
    });
  }

  test('raising Contents size in the dialog grows a box too small for one item, pushing neighbours; one Undo restores both', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      folder(id('f'), 'Box', { x: 0, y: 0, w: 3, h: 4 }, kids(id, 2)), // the Medium minimum
      tile(id('n'), 'Next', 0, 4)
    ]);
    const errors = await openEditing(page, f.path, f.id('f'));
    const f0 = await box(node(page, f.id('f')));
    const n0 = await box(node(page, f.id('n')));
    await node(page, f.id('f')).locator('.folder-header h3 .title-text').hover();
    await page.getByRole('button', { name: 'Edit Box', exact: true }).click();
    const dlg = page.getByRole('dialog', { name: 'Edit folder' });
    await expect(dlg).toBeVisible();
    await dlg.getByRole('slider', { name: 'Contents size' }).fill('4');
    await expect(dlg.getByRole('alert')).toHaveCount(0);
    await dlg.getByRole('button', { name: /^Save/ }).click();
    await expect(dlg).toBeHidden();
    // Drawn grown; the neighbour moved clear of it.
    const fb = await box(node(page, f.id('f')));
    const nb = await box(node(page, f.id('n')));
    const clear = nb.x >= fb.x + fb.width - 1 || nb.y >= fb.y + fb.height - 1;
    expect(clear, 'the neighbour is clear of the grown folder').toBe(true);
    // One undo step: Undo once restores both.
    const toolbar = page.getByRole('toolbar', { name: 'Editing' });
    await toolbar.getByRole('button', { name: /Undo/ }).click();
    await expect(toolbar.getByRole('button', { name: /Undo/ })).toBeDisabled();
    const f1 = await box(node(page, f.id('f')));
    const n1 = await box(node(page, f.id('n')));
    for (const [a, b] of [[f1, f0], [n1, n0]] as const) {
      for (const k of ['x', 'y', 'width', 'height'] as const) expect(Math.abs(a[k] - b[k])).toBeLessThanOrEqual(1);
    }
    // Again, then save: the saved document has the grown box and the pushed neighbour.
    await node(page, f.id('f')).locator('.folder-header h3 .title-text').hover();
    await page.getByRole('button', { name: 'Edit Box', exact: true }).click();
    await dlg.getByRole('slider', { name: 'Contents size' }).fill('4');
    await dlg.getByRole('button', { name: /^Save/ }).click();
    await expect(dlg).toBeHidden();
    await saveDraft(page);
    const root = await savedRoot(page, f.id('dash'));
    const saved = find(root, f.id('f'))!;
    expect(saved).toMatchObject({ placement: { x: 0, y: 0, w: 10, h: 12 } }); // the Large minimum
    const n = find(root, f.id('n'))!.placement!;
    expect(n.x >= 10 || n.y >= 12).toBe(true);
    expect(errors).toEqual([]);
  });
});


// An open folder box is never below its minimum. (a) A folder that comes out of a folder
// gets its default box raised to its minimum (at its largest contents size). (b) Moving a folder whose
// subtree has a larger contents size into a folder grows the receiving open box to the new minimum,
// pushing neighbours by the editor's rules, in the same undo step. (No room on a 24-column tab cannot happen
// at a 5-column minimum; the refusal is covered by the treeOps unit tests.)
// Task 6: hold over a closed folder to open it while dragging (650 ms), at any depth, for the drag only.
test.describe('hold over a closed folder to open it', () => {
  test.use({ viewport: { width: 1280, height: 1000 } });
  const memory = (page: Page) =>
    page.evaluate(() => JSON.stringify(Object.entries(localStorage).filter(([k]) => k.startsWith('hops.folder')).sort()));
  const opened = (page: Page, id: string) => page.locator(`.tab-canvas [data-open-in-place="${id}"]`);
  const mid = (b: { x: number; y: number; width: number; height: number }) => ({ x: b.x + b.width / 2, y: b.y + b.height / 2 });

  test('a closed folder inside a folder opens in place; the drop lands between its items, and it stays open', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      tile(id('t'), 'Tee', 0, 0),
      folder(id('f'), 'Box', { x: 0, y: 3, w: 16, h: 8 }, [kid(id('k1'), 'K1'), folder(id('s'), 'Sub', null, kids(id, 3, 'Z'), { display: 'collapsed' }), kid(id('k2'), 'K2')])
    ]);
    const errors = await openEditing(page, f.path, f.id('t'));
    await flourishesDone(page);
    const before = await memory(page);
    const tileBox = await box(node(page, f.id('s')));
    const at = mid(tileBox);
    await dragCentre(page, node(page, f.id('t')), at.x, at.y);
    const cue = page.locator('.drag-layer .cue');
    await expect(cue).toContainText('Into "Sub"');
    await expect(cue).toContainText('Hold to open');
    await expect(opened(page, f.id('s'))).toBeVisible({ timeout: 2000 });
    const ob = await box(opened(page, f.id('s'))); // waits for its fade-in to end
    expect(Math.abs(ob.x - tileBox.x) + Math.abs(ob.y - tileBox.y), 'it opens where it sits').toBeLessThan(2);
    const to = leftEdge(await box(node(page, f.id('z2'))));
    await glide(page, at, to.x, to.y);
    await page.waitForTimeout(250);
    await expect(page.locator('.drag-layer .marker')).toBeVisible();
    await allowedThenDrop(page);
    await expect(opened(page, f.id('s')), 'a drop inside keeps it open').toBeVisible();
    await expect(page.locator('body')).not.toContainText(/no room|not enough room|too small/i);
    await saveDraft(page);
    const root = await savedRoot(page, f.id('dash'));
    expect(orderOf(root, f.id('s'))).toEqual(['z1', 't', 'z2', 'z3'].map(f.id));
    expect(find(root, f.id('s'))?.display, 'its saved state is untouched').toBe('collapsed');
    expect(await memory(page), "nothing in this browser's memory").toBe(before);
    expect(errors).toEqual([]);
  });

  test('dragging away closes it again; Escape leaves nothing changed or stored', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      tile(id('t'), 'Tee', 0, 0),
      folder(id('f'), 'Box', { x: 0, y: 3, w: 16, h: 8 }, [kid(id('k1'), 'K1'), folder(id('s'), 'Sub', null, kids(id, 3, 'Z'), { display: 'collapsed' })])
    ]);
    const errors = await openEditing(page, f.path, f.id('t'));
    await flourishesDone(page);
    const before = await memory(page);
    const at = mid(await box(node(page, f.id('s'))));
    await dragCentre(page, node(page, f.id('t')), at.x, at.y);
    await expect(opened(page, f.id('s'))).toBeVisible({ timeout: 2000 });
    await glide(page, at, 1150, 120); // out of Sub and Box, onto the tab
    await expect(opened(page, f.id('s'))).toHaveCount(0);
    await page.keyboard.press('Escape');
    await page.mouse.up();
    await expect(page.getByRole('status').filter({ hasText: 'Unsaved changes' })).toHaveCount(0);
    await expect(opened(page, f.id('s'))).toHaveCount(0);
    expect(await memory(page)).toBe(before);
    expect(errors).toEqual([]);
  });

  test('a drop before the hold ripens goes in at the end, and nothing opens', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      tile(id('t'), 'Tee', 0, 0),
      folder(id('f'), 'Box', { x: 0, y: 3, w: 16, h: 8 }, [kid(id('k1'), 'K1'), folder(id('s'), 'Sub', null, kids(id, 2, 'Z'), { display: 'collapsed' })])
    ]);
    const errors = await openEditing(page, f.path, f.id('t'));
    const at = mid(await box(node(page, f.id('s'))));
    await dragCentre(page, node(page, f.id('t')), at.x, at.y); // 120 ms there: well before 650
    await expect(page.locator('.drag-layer .cue')).toContainText('Into "Sub"');
    await allowedThenDrop(page);
    await expect(opened(page, f.id('s'))).toHaveCount(0);
    await saveDraft(page);
    expect(orderOf(await savedRoot(page, f.id('dash')), f.id('s'))).toEqual(['z1', 'z2', 't'].map(f.id));
    expect(errors).toEqual([]);
  });

  test('at every depth: a folder inside a folder the drag opened opens too, and takes the drop', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      tile(id('t'), 'Tee', 0, 0),
      folder(id('f'), 'Box', { x: 0, y: 3, w: 20, h: 12 }, [
        kid(id('k1'), 'K1'),
        folder(id('m'), 'Mid', null, [folder(id('d'), 'Deep', null, kids(id, 2, 'D'), { display: 'collapsed' }), kid(id('m1'), 'M1')], { display: 'collapsed' })
      ])
    ]);
    const errors = await openEditing(page, f.path, f.id('t'));
    const at = mid(await box(node(page, f.id('m'))));
    await dragCentre(page, node(page, f.id('t')), at.x, at.y);
    await expect(opened(page, f.id('m'))).toBeVisible({ timeout: 2000 });
    // Onto Mid's own bar at once (its fade-in is opacity only: its box is already where it is drawn), so
    // nothing inside it is held while it settles.
    const mb = (await opened(page, f.id('m')).locator(':scope > .inplace-header').boundingBox())!;
    const onBar = { x: mb.x + 12, y: mb.y + mb.height / 2 };
    await glide(page, at, onBar.x, onBar.y);
    await expect(page.locator('.drag-layer .cue')).toContainText('Into "Mid"');
    const deep = mid(await box(node(page, f.id('d'))));
    await glide(page, onBar, deep.x, deep.y);
    await expect(page.locator('.drag-layer .cue')).toContainText('Into "Deep"');
    await expect(opened(page, f.id('d'))).toBeVisible({ timeout: 2000 });
    const to = leftEdge(await box(node(page, f.id('d2'))));
    await glide(page, deep, to.x, to.y);
    await page.waitForTimeout(250);
    await allowedThenDrop(page);
    await expect(opened(page, f.id('d'))).toBeVisible();
    await expect(opened(page, f.id('m'))).toBeVisible();
    await saveDraft(page);
    expect(orderOf(await savedRoot(page, f.id('dash')), f.id('d'))).toEqual(['d1', 't', 'd2'].map(f.id));
    expect(errors).toEqual([]);
  });

  // Change round 2 (Jonathan, CHECKPOINT D): a closed folder on the tab that the hold opened STAYS OPEN when the
  // drop lands inside it — stored open in the drop's own undo step (one undo: the item back and the folder closed).
  test('a closed folder on the tab opens for the drag; the drop inside stores it open, one undo for both; saved and reloaded it is open', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      tile(id('t'), 'Tee', 0, 0),
      folder(id('c'), 'Shelf', { x: 12, y: 0, w: 10, h: 6 }, kids(id, 3, 'C'), { display: 'collapsed' })
    ]);
    const errors = await openEditing(page, f.path, f.id('t'));
    const shelf = node(page, f.id('c'));
    const closed = shelf.locator('.folder-collapsed-tile');
    const body = shelf.locator(':scope > .folder-body');
    await expect(closed).toBeVisible();
    const at = mid(await box(shelf));
    await dragCentre(page, node(page, f.id('t')), at.x, at.y);
    await expect(page.locator('.drag-layer .cue')).toContainText('Hold to open');
    await expect(body).toBeVisible({ timeout: 2000 });
    const to = leftEdge(await box(node(page, f.id('c2'))));
    await glide(page, at, to.x, to.y);
    await page.waitForTimeout(250);
    await allowedThenDrop(page);
    await flourishesDone(page); // after the drop's animation
    await expect(body, 'it stays open after the drop').toBeVisible();
    await expect(closed).toHaveCount(0);
    // One undo: the item goes back to the tab AND the folder closes; redo does both.
    await page.keyboard.press('Control+z');
    await flourishesDone(page);
    await expect(closed).toBeVisible();
    await expect(node(page, f.id('t'))).toBeVisible();
    await expect(shelf.locator(`[data-node-id="${f.id('t')}"]`)).toHaveCount(0);
    await page.keyboard.press('Control+Shift+z');
    await flourishesDone(page);
    await expect(body).toBeVisible();
    await expect(shelf.locator(`[data-node-id="${f.id('t')}"]`)).toBeVisible();
    await saveDraft(page);
    const root = await savedRoot(page, f.id('dash'));
    expect(orderOf(root, f.id('c'))).toEqual(['c1', 't', 'c2', 'c3'].map(f.id));
    expect(find(root, f.id('c'))?.display, 'saved open').toBe('expanded');
    await page.reload();
    await expect(node(page, f.id('c')).locator(':scope > .folder-body'), 'still open after a reload').toBeVisible();
    await expect(node(page, f.id('c')).locator(`[data-node-id="${f.id('t')}"]`)).toBeVisible();
    expect(errors).toEqual([]);
  });

  test('a closed folder on the tab the hold opened closes again when the drop lands elsewhere; nothing stored about it', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      tile(id('t'), 'Tee', 0, 0),
      folder(id('c'), 'Shelf', { x: 12, y: 0, w: 10, h: 6 }, kids(id, 3, 'C'), { display: 'collapsed' })
    ]);
    const errors = await openEditing(page, f.path, f.id('t'));
    const shelf = node(page, f.id('c'));
    const at = mid(await box(shelf));
    await dragCentre(page, node(page, f.id('t')), at.x, at.y);
    await expect(shelf.locator(':scope > .folder-body')).toBeVisible({ timeout: 2000 });
    await glide(page, at, 120, 600); // out of it, onto the tab below
    await expect(shelf.locator('.folder-collapsed-tile')).toBeVisible();
    await page.waitForTimeout(250);
    await allowedThenDrop(page);
    await flourishesDone(page);
    await expect(shelf.locator('.folder-collapsed-tile')).toBeVisible();
    await saveDraft(page);
    const root = await savedRoot(page, f.id('dash'));
    expect(find(root, f.id('c'))?.display).toBe('collapsed');
    expect(orderOf(root, f.id('c'))).toEqual(['c1', 'c2', 'c3'].map(f.id));
    expect(errors).toEqual([]);
  });

  // Fix round 1 (I2): the hold opens a folder under R1 paging. One that no longer fits after the items before it
  // opens on its parent's next page, and the box follows it there during the drag; the drop inside keeps that
  // page (the box stays open), so the item is in view.
  test('a folder that opens on its parent\'s next page: the box follows it during the drag, and the drop lands inside', async ({ page, context }) => {
    // How many a page Box holds (the same box, measured on a probe).
    const probe = await importDash(page, context, (id) => [tile(id('t'), 'Tee', 0, 0), folder(id('f'), 'Box', { x: 0, y: 3, w: 10, h: 6 }, kids(id, 30))]);
    await page.goto(probe.path);
    const per = Number(await node(page, probe.id('f')).locator(':scope > .folder-body').getAttribute('data-folder-per-page'));
    expect(per).toBeGreaterThan(2);
    const f = await importDash(page, context, (id) => [
      tile(id('t'), 'Tee', 0, 0),
      // Sub is the last item of page 1: drawn open it no longer fits after the ones before it (R1).
      folder(id('f'), 'Box', { x: 0, y: 3, w: 10, h: 6 }, [...kids(id, per - 1), folder(id('s'), 'Sub', null, kids(id, 3, 'Z'), { display: 'collapsed' }), kid(id('w'), 'W')])
    ]);
    const errors = await openEditing(page, f.path, f.id('t'));
    const body = node(page, f.id('f')).locator(':scope > .folder-body');
    await expect(body).toHaveAttribute('data-folder-page', '0');
    const at = mid(await box(node(page, f.id('s'))));
    await dragCentre(page, node(page, f.id('t')), at.x, at.y);
    await expect(opened(page, f.id('s'))).toBeVisible({ timeout: 2000 });
    await expect(body, 'the box follows it to its next page').toHaveAttribute('data-folder-page', '1');
    const to = leftEdge(await box(node(page, f.id('z1'))));
    await glide(page, at, to.x, to.y);
    await page.waitForTimeout(250);
    await expect(opened(page, f.id('s')), 'still open: the drag went into it').toBeVisible();
    await allowedThenDrop(page);
    await expect(opened(page, f.id('s'))).toBeVisible();
    await expect(body, 'the page holding the drop stays shown').toHaveAttribute('data-folder-page', '1');
    await expect(page.locator('body')).not.toContainText(/no room|not enough room|too small/i);
    await saveDraft(page);
    expect(orderOf(await savedRoot(page, f.id('dash')), f.id('s'))).toEqual(['t', 'z1', 'z2', 'z3'].map(f.id));
    expect(errors).toEqual([]);
  });

  test('an inner folder paged by its maximum: hold over › in its bar, and the drop lands on its second page', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      tile(id('t'), 'Tee', 0, 0),
      folder(id('f'), 'Box', { x: 0, y: 3, w: 16, h: 8 }, [
        kid(id('k1'), 'K1'),
        folder(id('s'), 'Sub', null, kids(id, 6, 'Z'), { display: 'collapsed', maxTiles: { cols: 2, rows: 1 } })
      ])
    ]);
    const errors = await openEditing(page, f.path, f.id('t'));
    const at = mid(await box(node(page, f.id('s'))));
    await dragCentre(page, node(page, f.id('t')), at.x, at.y);
    const sub = opened(page, f.id('s'));
    await expect(sub).toBeVisible({ timeout: 2000 });
    const sbody = sub.locator(':scope > .inplace-body');
    await expect(sbody).toHaveAttribute('data-folder-pages', '3');
    await expect(sbody).toHaveAttribute('data-folder-page', '0');
    const next = sub.locator(':scope > .inplace-header [data-page-bar="next"]');
    const nb = await box(next);
    await glide(page, at, nb.x + nb.width / 2, nb.y + nb.height / 2);
    await expect(sbody, 'holding over › turns its page').toHaveAttribute('data-folder-page', '1', { timeout: 3000 });
    const to = leftEdge(await box(node(page, f.id('z3'))));
    await glide(page, { x: nb.x + nb.width / 2, y: nb.y + nb.height / 2 }, to.x, to.y);
    await page.waitForTimeout(250);
    await allowedThenDrop(page);
    await expect(sub).toBeVisible();
    await saveDraft(page);
    expect(orderOf(await savedRoot(page, f.id('dash')), f.id('s'))).toEqual(['z1', 'z2', 't', 'z3', 'z4', 'z5', 'z6'].map(f.id));
    expect(errors).toEqual([]);
  });

  test('the dragged item leaves the flow while a folder before it is held open, so the opening never displaces it', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      folder(id('f'), 'Box', { x: 0, y: 0, w: 16, h: 8 }, [
        kid(id('k1'), 'K1'), folder(id('s'), 'Sub', null, kids(id, 3, 'Z'), { display: 'collapsed' }), kid(id('k2'), 'K2'), kid(id('k3'), 'K3')
      ])
    ]);
    const errors = await openEditing(page, f.path, f.id('f'));
    const at = mid(await box(node(page, f.id('s'))));
    await dragCentre(page, node(page, f.id('k3')), at.x, at.y);
    await expect(opened(page, f.id('s'))).toBeVisible({ timeout: 2000 });
    await expect(page.locator(`.tab-canvas [data-node-id="${f.id('k3')}"]`), 'out of the flow while it is open').toHaveCount(0);
    await expect(node(page, f.id('k2'))).toBeVisible();
    await page.keyboard.press('Escape');
    await page.mouse.up();
    await expect(node(page, f.id('k3')), 'back in its place after the drag').toBeVisible();
    await expect(opened(page, f.id('s'))).toHaveCount(0);
    expect(errors).toEqual([]);
  });
});

test.describe('an open folder box is never below its minimum', () => {
  test.use({ viewport: { width: 1280, height: 1000 } });

  test('a sub-folder with Large contents dragged out to the tab lands with its default box raised to 6 x 6', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      folder(id('f'), 'Box', { x: 0, y: 0, w: 14, h: 8 }, [kid(id('k1'), 'K1'), folder(id('s'), 'Sub', null, kids(id, 2, 'Z'), { contentSize: 'large' })])
    ]);
    const errors = await openEditing(page, f.path, f.id('f'));
    const fb = await box(node(page, f.id('f')));
    await dragCentre(page, node(page, f.id('s')), fb.x + fb.width + 200, fb.y + 60);
    await allowedThenDrop(page);
    await saveDraft(page);
    const root = await savedRoot(page, f.id('dash'));
    expect(find(root, f.id('s'))).toMatchObject({ display: 'collapsed', placement: { w: 12, h: 12 } }); // 12 x 8 raised to the Large minimum 10 x 12
    expect(errors).toEqual([]);
  });

  test('a Large-contents folder dropped into a Medium folder at its minimum grows it to 13 x 13 (room for it open: ruling E, and its bar: batch D2), pushing the neighbour; one Undo restores both', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      folder(id('f'), 'Box', { x: 0, y: 0, w: 3, h: 4 }, kids(id, 1)), // the Medium minimum
      tile(id('n'), 'Next', 0, 4),
      folder(id('g'), 'Large', { x: 12, y: 0, w: 8, h: 8 }, kids(id, 1, 'G'), { contentSize: 'large' })
    ]);
    const errors = await openEditing(page, f.path, f.id('f'));
    const f0 = await box(node(page, f.id('f')));
    const n0 = await box(node(page, f.id('n')));
    const gbar = await box(node(page, f.id('g')).locator('.folder-header'));
    const fbar = await box(node(page, f.id('f')).locator('.folder-header'));
    await dragTo(page, gbar.x + 40, gbar.y + gbar.height / 2, fbar.x + fbar.width / 2, fbar.y + fbar.height / 2);
    await page.waitForTimeout(120);
    await expect(page.locator('.drag-layer .cue')).toContainText('Into "Box"');
    await allowedThenDrop(page);
    // Drawn grown at once; the neighbour moved clear of it.
    const fb = await box(node(page, f.id('f')));
    expect(fb.width).toBeGreaterThan(f0.width + 1);
    expect(fb.height).toBeGreaterThan(f0.height + 1);
    const nb = await box(node(page, f.id('n')));
    expect(nb.x >= fb.x + fb.width - 1 || nb.y >= fb.y + fb.height - 1, 'the neighbour is clear of the grown folder').toBe(true);
    // One undo step: the move and the growth come back together.
    const toolbar = page.getByRole('toolbar', { name: 'Editing' });
    await toolbar.getByRole('button', { name: /Undo/ }).click();
    await expect(toolbar.getByRole('button', { name: /Undo/ })).toBeDisabled();
    await expect(node(page, f.id('g'))).toHaveAttribute('role', 'group'); // back on the tab
    for (const [a, b] of [[await box(node(page, f.id('f'))), f0], [await box(node(page, f.id('n'))), n0]] as const) {
      for (const k of ['x', 'y', 'width', 'height'] as const) expect(Math.abs(a[k] - b[k])).toBeLessThanOrEqual(1);
    }
    await toolbar.getByRole('button', { name: /Redo/ }).click();
    await saveDraft(page);
    const root = await savedRoot(page, f.id('dash'));
    expect(orderOf(root, f.id('f'))).toEqual([f.id('k1'), f.id('g')]);
    // Large contents (10 x 12) plus one cell each way for the Large folder's own bar and padding, open; across,
    // its title bar (11 cells, batch D2) and the padding: 13.
    expect(find(root, f.id('f'))).toMatchObject({ placement: { x: 0, y: 0, w: 13, h: 13 } });
    const n = find(root, f.id('n'))!.placement!;
    expect(n.x >= 13 || n.y >= 13).toBe(true);
    expect(errors).toEqual([]);
  });
});
