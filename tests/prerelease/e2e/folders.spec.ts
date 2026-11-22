import { test, expect, type Page, type BrowserContext, type Locator } from './fixtures';
import { getCsrfToken, flourishesDone, folderButtonName } from '../helpers';

// ONE Folder component
// draws every folder — minimised (a tile with its name and up to four icons), open in place (one page
// of items at its contents size, a page bar only when there is more than one page) and a sub-folder
// opened in place inside it (nested-folders.spec.ts, open-in-place.spec.ts). No pop-over, no maximise. In a REAL
// browser: layout, paging and focus need Chromium.

let seq = 0;
const made: string[] = [];
type Child = Record<string, unknown>;

const kid = (id: string, name: string, extra: Child = {}): Child => ({
  id, kind: 'tile', type: 'link', name, url: `https://${name.toLowerCase()}.example.lan/`, icon: 'mdi:lan',
  openMode: 'newtab', size: 'medium', order: 0, ...extra
});
const tile = (id: string, name: string, x: number, y: number, extra: Child = {}): Child =>
  kid(id, name, { placement: { x, y, w: 2, h: 2 }, ...extra });
const folder = (id: string, name: string, box: { x: number; y: number; w: number; h: number } | null, children: Child[], extra: Child = {}): Child => ({
  id, kind: 'folder', name, display: 'expanded', shape: 'rounded', size: 'medium', contentSize: 'medium',
  ...(box ? { placement: box } : {}), content: { children }, ...extra
});
const kids = (id: (s: string) => string, n: number, prefix = 'K') =>
  Array.from({ length: n }, (_, i) => kid(id(`${prefix.toLowerCase()}${i + 1}`), `${prefix}${i + 1}`));

/** Import one dashboard (stored form, layoutVersion 2, one Main tab). */
async function importDash(page: Page, context: BrowserContext, children: (id: (s: string) => string) => Child[]) {
  const p = `m5f${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const dash = {
    id: id('dash'), name: `folders ${p}`, order: 0, path: `/${p}`, revision: 1,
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
    multipart: { file: { name: 'm5f.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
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

const node = (page: Page, id: string) => page.locator(`.tab-canvas [data-node-id="${id}"]`);
const box = async (l: Locator) => {
  await flourishesDone(l.page()); // boxes at rest
  return (await l.boundingBox())!;
};
const near = (a: number, b: number, what: string) => expect(Math.abs(a - b), `${what}: ${a} vs ${b}`).toBeLessThanOrEqual(1);
/** The ids drawn on the folder's current page (only that page is in the DOM). */
async function shown(page: Page, folderId: string): Promise<string[]> {
  return node(page, folderId)
    .locator('[data-folder-page] [data-container-id] > [data-node-id]')
    .evaluateAll((els) => els.map((e) => e.getAttribute('data-node-id') ?? ''));
}

test.describe('one Folder component', () => {
  test('a minimised folder is a tile with its name and four icons, the size of a Medium tile', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      tile(id('m'), 'Med', 0, 0),
      folder(id('f'), 'Media', { x: 4, y: 0, w: 12, h: 6 }, kids(id, 6), { display: 'collapsed' })
    ]);
    await page.goto(f.path);
    const tileFace = node(page, f.id('f')).locator('.folder-collapsed-tile');
    await expect(tileFace).toBeVisible();
    await expect(tileFace.locator('.collapsed-name')).toHaveText('Media');
    await expect(tileFace.locator('.preview-cell')).toHaveCount(4);
    for (const cell of await tileFace.locator('.preview-cell svg, .preview-cell img').all()) await expect(cell).toBeVisible();
    // Name above the icons, as on every tile.
    const nb = await box(tileFace.locator('.collapsed-name'));
    const gb = await box(tileFace.locator('.preview-grid'));
    expect(nb.y + nb.height).toBeLessThanOrEqual(gb.y + 1);
    // Its own size (Medium): the same box as a Medium tile on the tab.
    const mb = await box(node(page, f.id('m')));
    const fb = await box(node(page, f.id('f')));
    near(fb.width, mb.width, 'width');
    near(fb.height, mb.height, 'height');
  });

  test('a click opens it in place into the space it kept; the neighbours never move; no pop-over', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      folder(id('f'), 'Media', { x: 0, y: 0, w: 12, h: 6 }, kids(id, 3), { display: 'collapsed' }),
      tile(id('right'), 'Right', 14, 0),
      tile(id('below'), 'Below', 0, 6)
    ]);
    await page.goto(f.path);
    const before = { right: await box(node(page, f.id('right'))), below: await box(node(page, f.id('below'))), f: await box(node(page, f.id('f'))) };
    await page.getByRole('button', { name: folderButtonName('Media', 3) }).click();
    await expect(node(page, f.id('f'))).toHaveAttribute('role', 'group');
    const open = await box(node(page, f.id('f')));
    near(open.x, before.f.x, 'left');
    near(open.y, before.f.y, 'top');
    expect(open.width).toBeGreaterThan(before.f.width * 5);
    for (const k of ['right', 'below'] as const) {
      const now = await box(node(page, f.id(k)));
      near(now.x, before[k].x, `${k} x`);
      near(now.y, before[k].y, `${k} y`);
    }
    await expect(page.getByRole('dialog')).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Maximise folder' })).toHaveCount(0);
    expect(await shown(page, f.id('f'))).toEqual([f.id('k1'), f.id('k2'), f.id('k3')]);
    // For this visit only (owner ruling 2026-11-19: one state for everyone): a reload shows it as it starts.
    await page.reload();
    await expect(node(page, f.id('f'))).toHaveClass(/collapsed/);
  });

  // Owner ruling 2026-11-19: a folder's saved Starts is what everyone sees on load, in view and edit mode. Opening
  // or minimising it in view mode lasts this visit only; entering edit mode drops it first; minimising in edit
  // mode changes Starts, kept by Save, for every browser.
  test('one state for everyone: view-mode open is for this visit; edit mode shows Starts; Starts saved is what a fresh browser sees', async ({ page, context, browser }) => {
    const f = await importDash(page, context, (id) => [
      folder(id('m'), 'Minimised', { x: 0, y: 0, w: 12, h: 6 }, kids(id, 3), { display: 'collapsed' }),
      folder(id('o'), 'Open', { x: 0, y: 7, w: 12, h: 6 }, [...kids(id, 2, 'O'), folder(id('s'), 'Inner', null, kids(id, 2, 'I'))])
    ]);
    await page.goto(f.path);
    const m = node(page, f.id('m'));
    const o = node(page, f.id('o'));
    await expect(m).toHaveClass(/collapsed/);
    // Opened in view mode, then a reload: minimised again (nothing stored in this browser).
    await page.getByRole('button', { name: folderButtonName('Minimised', 3) }).click();
    await expect(m).toHaveAttribute('role', 'group');
    expect(await page.evaluate(() => Object.keys(localStorage).filter((k) => k.startsWith('hops.folderView.')))).toEqual([]);
    await page.reload();
    await expect(m).toHaveClass(/collapsed/);
    // Opened again, then the pencil: edit mode shows it minimised, as it starts (as a reload would).
    await page.getByRole('button', { name: folderButtonName('Minimised', 3) }).click();
    await expect(m).toHaveAttribute('role', 'group');
    await page.locator('[aria-label="Enter edit mode"]').click();
    await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
    await expect(m).toHaveClass(/collapsed/);
    // Leaving edit mode keeps it as it starts too: the visit's open was dropped.
    await page.locator('[aria-label="Exit edit mode"]').click();
    await expect(m).toHaveClass(/collapsed/);
    // A folder inside a folder too (R4): opened in place in view mode, it is closed in edit mode, as a reload shows.
    await o.getByRole('button', { name: folderButtonName('Inner', 2) }).click();
    await expect(o.locator(`[data-open-in-place="${f.id('s')}"]`)).toHaveCount(1);
    await page.locator('[aria-label="Enter edit mode"]').click();
    await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
    await expect(o.locator('[data-open-in-place]')).toHaveCount(0);
    await expect(o.locator(`[data-node-id="${f.id('s')}"] .folder-collapsed-tile`)).toBeVisible();
    await page.locator('[aria-label="Exit edit mode"]').click();
    await expect(o.locator('[data-open-in-place]')).toHaveCount(0);
    // In edit mode, minimising the open folder changes how it starts; Save keeps it.
    await page.locator('[aria-label="Enter edit mode"]').click();
    await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
    await o.getByRole('button', { name: 'Minimise Open' }).click();
    await expect(o).toHaveClass(/collapsed/);
    // The save has landed (its PUT answered) and edit mode has ended before the reload: a reload sooner
    // reads the dashboard as it was before the save (the full run caught that race).
    const saved = page.waitForResponse((r) => r.request().method() === 'PUT' && new URL(r.url()).pathname === `/api/dashboards/${f.id('dash')}`);
    await page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: /Save/ }).click();
    expect((await saved).status()).toBe(200);
    await page.locator('[aria-label="Exit edit mode"]').click();
    await expect(page.getByRole('toolbar', { name: 'Editing' })).toHaveCount(0);
    await page.reload();
    await expect(o).toHaveClass(/collapsed/);
    // A fresh browser (its own storage) sees the same.
    const fresh = await browser.newContext({ storageState: 'auth.json' });
    try {
      const p2 = await fresh.newPage();
      await p2.goto(f.path);
      await expect(node(p2, f.id('o'))).toHaveClass(/collapsed/);
      await expect(node(p2, f.id('m'))).toHaveClass(/collapsed/);
    } finally {
      await fresh.close();
    }
  });

  test('overfull: a page bar appears, only the current page is drawn, and page 2 shows the rest', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      folder(id('f'), 'Lots', { x: 0, y: 0, w: 8, h: 6 }, kids(id, 20)),
      folder(id('few'), 'Few', { x: 10, y: 0, w: 8, h: 6 }, kids(id, 2, 'F'))
    ]);
    await page.goto(f.path);
    const lots = node(page, f.id('f'));
    await expect(node(page, f.id('few')).locator('[data-page-bar]')).toHaveCount(0); // everything fits: no bar
    const next = lots.locator('[data-page-bar="next"]');
    await expect(next).toBeVisible();
    await expect(lots.locator('[data-page-bar="prev"]')).toHaveCount(0); // nothing before the first page: no ‹
    const per = Number(await lots.locator('[data-folder-page]').getAttribute('data-folder-per-page'));
    expect(per).toBeGreaterThan(1);
    expect(per).toBeLessThan(20);
    const page1 = await shown(page, f.id('f'));
    expect(page1).toEqual(Array.from({ length: per }, (_, i) => f.id(`k${i + 1}`)));
    await expect(lots.locator('[data-node-id]')).toHaveCount(per); // nothing past the page is in the DOM
    // Every item on the page is inside the folder's box (nothing drawn over the page bar or outside).
    const fb = await box(lots);
    const bar = await box(lots.locator('nav.page-bar'));
    for (const i of page1) {
      const b = await box(node(page, i));
      expect(b.y + b.height).toBeLessThanOrEqual(bar.y + 1);
      expect(b.x + b.width).toBeLessThanOrEqual(fb.x + fb.width + 1);
    }
    await next.click();
    await expect(lots.locator('[data-folder-page]')).toHaveAttribute('data-folder-page', '1');
    const page2 = await shown(page, f.id('f'));
    expect(page2[0]).toBe(f.id(`k${per + 1}`));
    // To the last page: together the pages hold all twenty, in order.
    const all = [...page1, ...page2];
    // › shows while there is a page after this one (« ‹ … x y z … › »).
    const at = async () => Number(await lots.locator('[data-folder-page]').getAttribute('data-folder-page'));
    while ((await next.count()) > 0) {
      const p = await at();
      await next.click();
      await expect.poll(at).toBe(p + 1);
      all.push(...(await shown(page, f.id('f'))));
    }
    expect(all).toEqual(Array.from({ length: 20 }, (_, i) => f.id(`k${i + 1}`)));
    // The page lasts this visit only (one state for everyone, 2026-11-19): a reload starts on the first page.
    await page.reload();
    await expect(lots.locator('[data-folder-page]')).toHaveAttribute('data-folder-page', '0');
    expect(await page.evaluate(() => Object.keys(localStorage).filter((k) => k.startsWith('hops.folderNav.')))).toEqual([]);
  });

  test('a sub-folder opens in place inside the parent; minimise closes it; the box keeps its title', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      folder(id('f'), 'Services', { x: 0, y: 0, w: 12, h: 6 }, [
        kid(id('a'), 'Alpha'),
        folder(id('s'), 'Storage', null, [kid(id('nas'), 'NAS'), folder(id('s2'), 'Backups', null, [kid(id('deep'), 'Deep')])])
      ]),
      tile(id('n'), 'Neighbour', 14, 0)
    ]);
    await page.goto(f.path);
    const svc = node(page, f.id('f'));
    const before = { n: await box(node(page, f.id('n'))), a: await box(node(page, f.id('a'))) };
    await page.getByRole('button', { name: folderButtonName('Storage', 2) }).click();
    const storage = svc.locator(`[data-open-in-place="${f.id('s')}"]`);
    await expect(storage.locator('.inplace-header')).toContainText('Storage');
    await expect(svc.locator('.folder-header h3')).toHaveText('Services');
    await expect(node(page, f.id('nas'))).toBeVisible();
    // Before it stays; the neighbour beside the box does not move.
    const a = await box(node(page, f.id('a')));
    near(a.x, before.a.x, 'Alpha x');
    near(a.y, before.a.y, 'Alpha y');
    const n = await box(node(page, f.id('n')));
    near(n.x, before.n.x, 'neighbour x');
    near(n.y, before.n.y, 'neighbour y');
    // Deeper, then back one level at a time.
    await page.getByRole('button', { name: folderButtonName('Backups', 1) }).click();
    await expect(node(page, f.id('deep'))).toBeVisible();
    await svc.getByRole('button', { name: 'Minimise Backups' }).click();
    await expect(node(page, f.id('deep'))).toHaveCount(0);
    await svc.getByRole('button', { name: 'Minimise Storage' }).click();
    await expect(svc.locator('[data-open-in-place]')).toHaveCount(0);
    await expect(svc.locator('.folder-header h3')).toHaveText('Services');
    expect(await shown(page, f.id('f'))).toEqual([f.id('a'), f.id('s')]);
    // Enter opens it too (keyboard).
    await page.getByRole('button', { name: /^Storage, (?:empty )?folder/ }).focus();
    await page.keyboard.press('Enter');
    await expect(storage).toBeVisible();
  });

  for (const width of [1280, 1920]) {
    test(`one size everywhere at ${width}px: a Medium box is identical on the tab and in a Medium folder, and a minimised folder too, in view and edit mode`, async ({ page, context }) => {
      await page.setViewportSize({ width, height: 900 });
      const f = await importDash(page, context, (id) => [
        tile(id('m'), 'TabMed', 0, 0),
        folder(id('f'), 'Box', { x: 4, y: 0, w: 12, h: 6 }, [kid(id('in'), 'InMed', { size: 'large' })]),
        folder(id('mf'), 'Mini', { x: 18, y: 0, w: 6, h: 6 }, kids(id, 3, 'M'), { display: 'collapsed' })
      ]);
      await page.goto(f.path);
      const measure = async () => ({
        tab: await box(node(page, f.id('m'))),
        inFolder: await box(node(page, f.id('in'))),
        minimised: await box(node(page, f.id('mf')))
      });
      const view = await measure();
      // The item's own size is Large; the folder's contents size (Medium) wins: the tab tile's box.
      near(view.inFolder.width, view.tab.width, 'view: in-folder width');
      near(view.inFolder.height, view.tab.height, 'view: in-folder height');
      near(view.minimised.width, view.tab.width, 'view: minimised width');
      near(view.minimised.height, view.tab.height, 'view: minimised height');
      await page.locator('[aria-label="Enter edit mode"]').click();
      await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
      const edit = await measure();
      for (const k of ['tab', 'inFolder', 'minimised'] as const) {
        near(edit[k].x, view[k].x, `edit vs view ${k} x`);
        near(edit[k].y, view[k].y, `edit vs view ${k} y`);
        near(edit[k].width, view[k].width, `edit vs view ${k} width`);
        near(edit[k].height, view[k].height, `edit vs view ${k} height`);
      }
    });
  }

  test('view mode: a bigger box shows more per page', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      folder(id('narrow'), 'Narrow', { x: 0, y: 0, w: 6, h: 6 }, kids(id, 12, 'N')),
      folder(id('wide'), 'Wide', { x: 8, y: 0, w: 14, h: 6 }, kids(id, 12, 'W'))
    ]);
    await page.goto(f.path);
    const per = async (k: string) => Number(await node(page, f.id(k)).locator('[data-folder-page]').getAttribute('data-folder-per-page'));
    expect(await per('wide')).toBeGreaterThan(await per('narrow'));
    await expect(node(page, f.id('narrow')).locator('[data-node-id]')).toHaveCount(Math.min(12, await per('narrow')));
    await expect(node(page, f.id('wide')).locator('[data-node-id]')).toHaveCount(Math.min(12, await per('wide')));
  });

  test('the page is clamped: deleting the last page\'s items, or growing the box, while on the last page shows a real page', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [folder(id('f'), 'Clamp', { x: 0, y: 0, w: 6, h: 6 }, kids(id, 20))]);
    await page.goto(f.path);
    const g = node(page, f.id('f'));
    const pageAttr = async () => Number(await g.locator('[data-folder-page]').getAttribute('data-folder-page'));
    const next = g.locator('[data-page-bar="next"]');
    // › shows while there is a page after this one.
    await expect(next).toBeVisible();
    while ((await next.count()) > 0) {
      const at = await pageAttr();
      await next.click();
      await expect.poll(pageAttr).toBe(at + 1);
    }
    const last = await pageAttr();
    expect(last).toBeGreaterThan(0);
    await page.locator('[aria-label="Enter edit mode"]').click();
    await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
    expect(await pageAttr()).toBe(last); // the page is remembered while editing too
    // Delete every item on the last page: the folder now shows the new last page, never an empty one.
    const onLast = await shown(page, f.id('f'));
    for (const [i, id] of onLast.entries()) {
      await node(page, id).click({ modifiers: i === 0 ? [] : ['Control'], position: { x: 10, y: 30 } });
    }
    await page.keyboard.press('Delete');
    const confirm = page.getByRole('dialog', { name: /Delete/ });
    await confirm.getByRole('button', { name: 'Delete' }).click();
    await expect.poll(pageAttr).toBe(last - 1);
    expect((await shown(page, f.id('f'))).length).toBeGreaterThan(0);
    // Growing the box (more per page) while on the last page clamps too.
    await g.locator('.folder-header').click({ position: { x: 5, y: 32 } }); // its left padding, below its tick box on the corner (Task 120)
    for (let i = 0; i < 12; i++) await page.keyboard.press('Shift+ArrowRight');
    for (let i = 0; i < 6; i++) await page.keyboard.press('Shift+ArrowDown');
    await expect.poll(async () => (await g.locator('[data-page-bar]').count()) === 0 || (await pageAttr()) < last - 1).toBe(true);
    const per = Number(await g.locator('[data-folder-page]').getAttribute('data-folder-per-page'));
    const pages = Math.ceil((20 - onLast.length) / per);
    expect(await pageAttr()).toBe(Math.min(last - 1, pages - 1));
    expect((await shown(page, f.id('f'))).length).toBeGreaterThan(0);
  });

  test('edit mode search reveal: a saved-minimised folder opens like its menu\'s Open — undoable, never an error', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      folder(id('f'), 'Shut', { x: 0, y: 0, w: 8, h: 6 }, [kid(id('a'), 'First'), kid(id('needle'), 'Editneedle')], { display: 'collapsed' })
    ]);
    await page.goto(f.path);
    await page.locator('[aria-label="Enter edit mode"]').click();
    const bar = page.getByRole('toolbar', { name: 'Editing' });
    await expect(bar).toBeVisible();
    await expect(node(page, f.id('f'))).toHaveClass(/collapsed/);
    await page.keyboard.press('/');
    await page.getByRole('textbox', { name: /search tiles/i }).fill('editneedle');
    await page.getByRole('button', { name: /Editneedle/ }).click({ modifiers: ['Shift'] });
    await expect(node(page, f.id('f'))).toHaveAttribute('role', 'group'); // opened in place
    await expect(node(page, f.id('needle'))).toBeVisible();
    await expect.poll(() => page.evaluate((id) => !!document.activeElement?.closest(`[data-node-id="${id}"]`), f.id('needle'))).toBe(true);
    await expect(page.getByText(/Couldn't show that tile/)).toHaveCount(0);
    await expect(page.getByRole('status').filter({ hasText: 'Unsaved changes' })).toBeVisible();
    await bar.getByRole('button', { name: 'Undo', exact: true }).click();
    await expect(node(page, f.id('f'))).toHaveClass(/collapsed/);
  });

  test('resizing the open folder shows more per page', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [folder(id('f'), 'Grow', { x: 0, y: 0, w: 6, h: 6 }, kids(id, 12))]);
    await page.goto(f.path);
    const g = node(page, f.id('f'));
    const perBefore = Number(await g.locator('[data-folder-page]').getAttribute('data-folder-per-page'));
    await page.locator('[aria-label="Enter edit mode"]').click();
    await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
    // Select it (its bar) and grow it with Shift+Arrow (the keyboard resize of the selection).
    await g.locator('.folder-header').click({ position: { x: 5, y: 32 } }); // its left padding, below its tick box on the corner (Task 120)
    for (let i = 0; i < 6; i++) await page.keyboard.press('Shift+ArrowRight');
    await expect.poll(async () => Number(await g.locator('[data-folder-page]').getAttribute('data-folder-per-page'))).toBeGreaterThan(perBefore);
    // The same paging in edit mode as in view mode (WYSIWYG): the page bar is still drawn while overfull.
    const per = Number(await g.locator('[data-folder-page]').getAttribute('data-folder-per-page'));
    await expect(g.locator('[data-node-id]')).toHaveCount(Math.min(12, per));
  });

  test('search reveals a tile deep in a sub-folder: the box and the sub-folder open in place, focused', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      folder(id('f'), 'Outer', { x: 0, y: 0, w: 8, h: 6 }, [
        kid(id('a'), 'First'),
        folder(id('s'), 'Inner', null, [...kids(id, 15), kid(id('needle'), 'Needlefind')])
      ], { display: 'collapsed' })
    ]);
    await page.goto(f.path);
    await expect(node(page, f.id('f'))).toHaveClass(/collapsed/);
    await page.keyboard.press('/');
    const input = page.getByRole('textbox', { name: /search tiles/i });
    await expect(input).toBeVisible();
    await input.fill('needlefind');
    await page.getByRole('button', { name: /Needlefind/ }).click({ modifiers: ['Shift'] });
    const outer = node(page, f.id('f'));
    await expect(outer).toHaveAttribute('role', 'group'); // opened in place
    await expect(outer.locator(`[data-open-in-place="${f.id('s')}"] .inplace-header`)).toContainText('Inner');
    await expect(node(page, f.id('needle'))).toBeVisible();
    await expect.poll(() => page.evaluate((id) => !!document.activeElement?.closest(`[data-node-id="${id}"]`), f.id('needle'))).toBe(true);
    await expect(page.locator('.overlay-panel, [role="dialog"][aria-modal="true"]')).toHaveCount(0);
  });

  test('untitled: the open folder still has its bar (controls only), with a sub-folder open in place or not', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      folder(id('f'), 'Hidden', { x: 0, y: 0, w: 12, h: 6 }, [folder(id('s'), 'Sub', null, [kid(id('z'), 'Zed')])], { showTitle: false })
    ]);
    await page.goto(f.path);
    const bar = node(page, f.id('f')).locator('.folder-header');
    await expect(bar).toBeVisible();
    await expect(bar).not.toContainText('Hidden');
    await expect(bar.getByRole('button', { name: 'Minimise Untitled folder' })).toBeVisible();
    await page.getByRole('button', { name: folderButtonName('Sub', 1) }).click();
    await expect(node(page, f.id('f')).locator('.inplace-header')).toContainText('Sub');
    await expect(bar).not.toContainText('Hidden'); // its title is never a breadcrumb
    await expect(node(page, f.id('f')).locator('.inplace-header').getByRole('button', { name: 'Minimise Sub' })).toBeVisible();
    await bar.getByRole('button', { name: 'Minimise Untitled folder' }).click();
    await expect(node(page, f.id('f'))).toHaveClass(/collapsed/);
  });
});

test.describe('folders on a 390 x 844 phone: items keep their sizes; a box is the full width at its stored height and pages (Task 7)', () => {
  test.use({ viewport: { width: 390, height: 844 } });
  test('a Medium item in a phone folder is the same box as a Medium phone tab tile: a third of the 12-cell phone', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      tile(id('t1'), 'One', 0, 0), tile(id('t2'), 'Two', 2, 0), tile(id('t3'), 'Three', 4, 0),
      folder(id('f'), 'Phone', { x: 0, y: 2, w: 8, h: 6 }, kids(id, 30))
    ]);
    await page.goto(f.path);
    const canvas = await box(page.locator('.tab-canvas'));
    const tb = await box(node(page, f.id('t1')).locator('button.entry'));
    const ib = await box(node(page, f.id('k1')).locator('button.entry'));
    near(ib.width, tb.width, 'width');
    near(ib.height, tb.height, 'height');
    near((await box(node(page, f.id('t1')))).width, canvas.width / 3, 'a Medium tab tile is a third of the phone');
    // Its stored height is its maximum: 30 items page (the one paging rule).
    await expect(node(page, f.id('f')).locator('[data-page-bar]').first()).toBeVisible();
    const n = await node(page, f.id('f')).locator('[data-folder-page] [data-node-id]').count();
    expect(n).toBeGreaterThan(0);
    expect(n).toBeLessThan(30);
  });
  for (const size of ['small', 'medium', 'large'] as const) {
    test(`${size} items: the box keeps its stored height, items at their size page, every page reachable`, async ({ page, context }) => {
      const f = await importDash(page, context, (id) => [
        folder(id('f'), 'Fit', { x: 0, y: 0, w: 8, h: 8 }, kids(id, 40), { contentSize: size })
      ]);
      await page.goto(f.path);
      const g = node(page, f.id('f'));
      const canvas = await box(page.locator('.tab-canvas'));
      const cell = canvas.width / 12;
      const gb = await box(g);
      near(gb.width, canvas.width, `${size}: full width`);
      near(gb.height, 16 * cell, `${size}: its stored 16 cells tall`);
      const span = size === 'small' ? 2 : size === 'medium' ? 4 : 8;
      near((await box(node(page, f.id('k1')))).width, span * cell, `${size}: an item keeps its size`);
      // Page through: every one of the 40 is shown on some page, inside the box.
      const next = g.locator(':scope > .folder-body > .page-bar [data-page-bar="next"]');
      const seen = new Set<string>();
      for (let p = 0; p < 40; p++) {
        for (const id of await shown(page, f.id('f'))) seen.add(id);
        if ((await next.count()) === 0 || !(await next.isEnabled())) break;
        const before = await g.locator(':scope > .folder-body').getAttribute('data-folder-page');
        await next.click();
        await expect(g.locator(':scope > .folder-body')).not.toHaveAttribute('data-folder-page', before ?? '');
      }
      expect(seen.size, `${size}: every item reachable`).toBe(40);
    });
  }
});

test.describe('folders on a phone (stacked)', () => {
  test.use({ viewport: { width: 420, height: 900 } });
  test('the same component at full width, at its stored height, paging; a minimised one is its square', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      folder(id('f'), 'Phone', { x: 0, y: 0, w: 8, h: 6 }, kids(id, 20)),
      folder(id('m'), 'Mini', { x: 10, y: 0, w: 6, h: 6 }, kids(id, 2, 'M'), { display: 'collapsed' })
    ]);
    await page.goto(f.path);
    const ph = node(page, f.id('f'));
    const canvas = await box(page.locator('.tab-canvas'));
    const pb = await box(ph);
    near(pb.width, canvas.width, 'full width');
    near(pb.height, 12 * (canvas.width / 12), 'its stored 12 cells tall');
    await expect(ph.locator('[data-page-bar]').first()).toBeVisible();
    const first = await shown(page, f.id('f'));
    expect(first[0]).toBe(f.id('k1'));
    expect(first.length).toBeLessThan(20);
    await expect(node(page, f.id('m'))).toHaveClass(/collapsed/);
    near((await box(node(page, f.id('m')))).width, 4 * (canvas.width / 12), 'the minimised folder is its Medium square');
  });
});

