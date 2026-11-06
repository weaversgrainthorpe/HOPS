import { test, expect, type Page, type BrowserContext, type Locator } from '@playwright/test';
import { getCsrfToken, flourishesDone } from '../helpers';

// 3.2: a sub-folder opens IN PLACE, a folder inside a folder: the box keeps its own title; each opened
// sub-folder is drawn in its block among its parent's items, with its own compact bar — its name on
// the left, the same minimise (–) on the right — and all its items (never a page). Minimise closes it
// back to its tile. Which folder is open inside which is never saved and a reload forgets it. In a
// REAL browser: layout and search need Chromium. (Dragging in and out of open folders: Task 6.)

let seq = 0;
const made: string[] = [];
type Child = Record<string, unknown>;
type AnyNode = { id: string; content?: { children: AnyNode[] } };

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
  const p = `m5n${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const dash = {
    id: id('dash'), name: `nested ${p}`, order: 0, path: `/${p}`, revision: 1,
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
    multipart: { file: { name: 'm5n.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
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
const header = (l: Locator) => l.locator(':scope > .inplace-header');
const box = async (l: Locator) => {
  await flourishesDone(l.page()); // boxes at rest
  const b = await l.boundingBox();
  if (!b) throw new Error('no box');
  return b;
};
type Box = { x: number; y: number; width: number; height: number };
const near = (a: number, b: number, what: string) => expect(Math.abs(a - b), `${what}: ${a} vs ${b}`).toBeLessThanOrEqual(1);
/** `inner` lies inside `outer`, inset by at least `by` px on every side. */
function inside(inner: Box, outer: Box, by: number, what: string) {
  expect(inner.x - outer.x, `${what}: left inset`).toBeGreaterThanOrEqual(by - 0.5);
  expect(inner.y - outer.y, `${what}: top inset`).toBeGreaterThanOrEqual(by - 0.5);
  expect(outer.x + outer.width - (inner.x + inner.width), `${what}: right inset`).toBeGreaterThanOrEqual(by - 0.5);
  expect(outer.y + outer.height - (inner.y + inner.height), `${what}: bottom inset`).toBeGreaterThanOrEqual(by - 0.5);
}
/** The ids drawn directly on a box's page (a folder open in place counts as one of them). */
async function shown(page: Page, folderId: string): Promise<string[]> {
  return node(page, folderId)
    .locator(':scope > .folder-body [data-container-id]').first()
    .evaluate((c) => Array.from(c.children).map((e) => e.getAttribute('data-node-id') ?? '').filter(Boolean));
}
const openSub = (page: Page, name: string, n: number) =>
  page.getByRole('button', { name: new RegExp(`^${name}, folder with ${n} item`) }).click();
async function enterEdit(page: Page) {
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
}

/** Services › New folder › Deeper, beside a Medium tab tile (one level more). */
const servicesIn = (shape: string) => (id: (s: string) => string) => [
  tile(id('tabmed'), 'TabMed', 20, 0),
  folder(id('svc'), 'Services', { x: 0, y: 0, w: 18, h: 9 }, [
    kid(id('plex'), 'Plex'),
    folder(id('nf'), 'New folder', null, [
      kid(id('yt'), 'YouTube'), kid(id('gh'), 'GitHub'),
      folder(id('deeper'), 'Deeper', null, [kid(id('wiki'), 'Wiki')], { shape })
    ], { shape })
  ], { color: '#7c3aed', shape })
];
const services = servicesIn('rounded');

test.describe('a sub-folder opens in place, a folder inside a folder', () => {
  test.use({ viewport: { width: 1280, height: 900 } });

  test("Services › New folder: Services' own title, plus New folder in place with its name and minimise holding its items", async ({ page, context }) => {
    const f = await importDash(page, context, services);
    await page.goto(f.path);
    const svc = node(page, f.id('svc'));
    await openSub(page, 'New folder', 3);
    // The box keeps its title; there is no breadcrumb.
    await expect(svc.locator('.folder-header h3')).toHaveText('Services');
    await expect(svc.getByRole('navigation', { name: 'Folder path' })).toHaveCount(0);
    // Open in place: inside Services' body, an item of its page, with its name and minimise in its own bar.
    const nf = inPlace(svc, f.id('nf'));
    await expect(nf).toBeVisible();
    expect(await shown(page, f.id('svc'))).toEqual(['plex', 'nf'].map(f.id));
    await expect(header(nf).getByRole('button', { name: 'Minimise New folder' })).toBeVisible();
    await expect(header(nf)).not.toContainText('‹');
    await expect(header(nf)).toContainText('New folder');
    const body = await box(svc.locator(':scope > .folder-body'));
    const nb = await box(nf);
    inside(nb, body, 8, 'New folder in Services\' body');
    const hb = await box(header(nf));
    near(hb.height, 28, 'compact bar (NESTED_CHROME)');
    near(hb.y, nb.y + 1, 'the bar at the top, inside the 1 px border (no tab)');
    // Its items sit inside it, under its bar, no larger than a Medium tab tile and never below 75 % of one.
    const med = await box(node(page, f.id('tabmed')));
    for (const k of ['yt', 'gh', 'deeper']) {
      const kb = await box(node(page, f.id(k)));
      inside(kb, nb, 8, `${k} inside New folder`);
      expect(kb.y).toBeGreaterThanOrEqual(hb.y + hb.height);
      expect(kb.width).toBeLessThanOrEqual(med.width + 1);
      expect(kb.width).toBeGreaterThanOrEqual(med.width * 0.75 - 1);
    }
    // The name sits above the icon, as everywhere.
    const yt = node(page, f.id('yt'));
    const nameB = await box(yt.locator('.title').first());
    const iconB = await box(yt.locator('svg, img').first());
    expect(nameB.y + nameB.height).toBeLessThanOrEqual(iconB.y + 1);
  });

  test('2 deep: each open folder inside the last, each with its own bar; nothing drawn over another', async ({ page, context }) => {
    const f = await importDash(page, context, services);
    await page.goto(f.path);
    await openSub(page, 'New folder', 3);
    await openSub(page, 'Deeper', 1);
    const svc = node(page, f.id('svc'));
    const nf = inPlace(svc, f.id('nf'));
    const dp = inPlace(nf, f.id('deeper'));
    await expect(svc.locator('.folder-header h3')).toHaveText('Services');
    await expect(header(nf)).toContainText('New folder');
    await expect(header(dp)).toContainText('Deeper');
    inside(await box(nf), await box(svc.locator(':scope > .folder-body')), 8, 'New folder in Services');
    inside(await box(dp), await box(nf.locator(':scope > .inplace-body')), 8, 'Deeper in New folder');
    inside(await box(node(page, f.id('wiki'))), await box(dp), 8, 'Wiki inside Deeper');
    // Each level at >= 75 % of its parent's cell (all Medium): New folder's items of a tab tile, Deeper's of New folder's.
    const med = (await box(node(page, f.id('tabmed')))).width;
    const yt = (await box(node(page, f.id('yt')))).width;
    const wiki = (await box(node(page, f.id('wiki')))).width;
    expect(yt / med, 'New folder items vs a tab tile').toBeGreaterThanOrEqual(0.75 - 0.01);
    expect(wiki / yt, 'Deeper items vs New folder items').toBeGreaterThanOrEqual(0.75 - 0.01);
    await expect(page.locator('[data-folder-open-no-room]')).toHaveCount(0);
    const d = await box(dp);
    for (const k of ['yt', 'gh']) {
      const kb = await box(node(page, f.id(k)));
      const meet = kb.x < d.x + d.width - 1 && d.x < kb.x + kb.width - 1 && kb.y < d.y + d.height - 1 && d.y < kb.y + kb.height - 1;
      expect(meet, `${k} not under Deeper`).toBe(false);
    }
    await expect(svc.locator('[data-page-bar]')).toHaveCount(0);
  });

  test('minimise closes one level; a reload forgets every folder open in place', async ({ page, context }) => {
    const f = await importDash(page, context, services);
    await page.goto(f.path);
    await openSub(page, 'New folder', 3);
    await openSub(page, 'Deeper', 1);
    const svc = node(page, f.id('svc'));
    await header(inPlace(svc, f.id('deeper'))).getByRole('button', { name: 'Minimise Deeper' }).click();
    await expect(inPlace(svc, f.id('deeper'))).toHaveCount(0);
    await expect(node(page, f.id('deeper')).locator('.folder-collapsed-tile')).toBeFocused();
    await expect(inPlace(svc, f.id('nf'))).toBeVisible();
    // By keyboard: a labelled button; Enter closes it and focus goes to its tile.
    await header(inPlace(svc, f.id('nf'))).getByRole('button', { name: 'Minimise New folder' }).focus();
    await page.keyboard.press('Enter');
    await expect(svc.locator('[data-open-in-place]')).toHaveCount(0);
    expect(await shown(page, f.id('svc'))).toEqual(['plex', 'nf'].map(f.id));
    await expect(node(page, f.id('nf')).locator('.folder-collapsed-tile')).toBeFocused();
    // Open again, reload: closed (never remembered, never saved).
    await openSub(page, 'New folder', 3);
    await expect(inPlace(svc, f.id('nf'))).toBeVisible();
    await page.reload();
    await expect(svc).toBeVisible();
    await expect(svc.locator('[data-open-in-place]')).toHaveCount(0);
    const nav = await page.evaluate((d) => localStorage.getItem(`hops.folderNav.${d}`), f.id('dash'));
    expect(nav ?? '').not.toContain(f.id('nf'));
    // The box's own minimise still minimises the whole box.
    await svc.locator(':scope > .folder-header').getByRole('button', { name: 'Minimise Services' }).click();
    await expect(node(page, f.id('svc'))).toHaveClass(/collapsed/);
  });

  test('every control on the page has its own name, with folders open in place (WCAG 2.4.6)', async ({ page, context }) => {
    const f = await importDash(page, context, services);
    await page.goto(f.path);
    await openSub(page, 'New folder', 3);
    await openSub(page, 'Deeper', 1);
    const dupes = await page.evaluate(() => {
      const seen = new Map<string, number>();
      for (const e of document.querySelectorAll<HTMLElement>('button, a[href], [role="button"], [role="tab"], [role="menuitem"]')) {
        const b = e.getBoundingClientRect();
        if (b.width === 0 || b.height === 0) continue;
        const name = (e.getAttribute('aria-label') ?? e.textContent ?? '').replace(/\s+/g, ' ').trim();
        seen.set(name, (seen.get(name) ?? 0) + 1);
      }
      return [...seen].filter(([, n]) => n > 1).map(([name, n]) => `${name} ×${n}`);
    });
    expect(dupes).toEqual([]);
  });

  test('a small folder with deep nesting draws taller when viewing; edit mode draws the saved box and says so, never clips', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      folder(id('f'), 'Tiny', { x: 0, y: 0, w: 6, h: 4 }, [
        folder(id('a'), 'A', null, [folder(id('b'), 'B', null, [folder(id('c'), 'C', null, [kid(id('z'), 'Zed')])])])
      ])
    ]);
    await page.goto(f.path);
    const tiny = node(page, f.id('f'));
    const stored = await box(tiny);
    await openSub(page, 'A', 1);
    await openSub(page, 'B', 1);
    await openSub(page, 'C', 1);
    const note = tiny.locator('[data-folder-open-no-room]');
    // Viewing: the box is drawn taller, so the item shows, inside it.
    await expect(page.locator(`[data-node-id="${f.id('z')}"]`)).toBeVisible();
    const grown = await box(tiny);
    expect(grown.height).toBeGreaterThan(stored.height);
    inside(await box(node(page, f.id('z'))), grown, 0, 'Zed inside Tiny');
    inside(await box(inPlace(tiny, f.id('c'))), grown, 0, 'C inside Tiny');
    await expect(note).toHaveCount(0); // every level opens, at its size
    // Editing: the saved box; what does not fit is its tile, and the note says so.
    await enterEdit(page);
    near((await box(tiny)).height, stored.height, 'edit mode draws the saved box');
    // Its one row and the note don't both fit the saved box: it says plainly that it is too small (no
    // note about anything not drawn), and nothing in it is cut off.
    const plain = tiny.locator('[data-folder-too-small]');
    const said = (await note.count()) > 0 ? note : plain;
    await expect(said).toBeVisible();
    await expect(said).toHaveText(/Not enough room to open this folder here — make the folder bigger\.|Too small to show its contents — resize it\./);
    inside(await box(said), await box(tiny), 0, 'the note is on the folder');
    if ((await plain.count()) > 0) await expect(tiny.locator('.folder-body .page [data-node-id]')).toHaveCount(0);
    // The saved box is never changed by opening a sub-folder.
    const cfg = await (await page.request.get('/api/config')).json();
    const saved = cfg.dashboards.find((d: { id: string }) => d.id === f.id('dash')).tabs[0].root.children[0];
    expect(saved.placement).toEqual({ x: 0, y: 0, w: 12, h: 8 });
  });

  test('a box too narrow for a folder deep inside it: that folder stays its tile, nothing is drawn smaller or clipped, and the box says so', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      folder(id('f'), 'Narrow', { x: 0, y: 0, w: 4, h: 4 }, [
        folder(id('a'), 'A', null, [folder(id('b'), 'B', null, [folder(id('c'), 'C', null, [kid(id('z'), 'Zed')])])])
      ])
    ]);
    await page.goto(f.path);
    const box_ = node(page, f.id('f'));
    await openSub(page, 'A', 1);
    await openSub(page, 'B', 1);
    await openSub(page, 'C', 1);
    await expect(inPlace(box_, f.id('c'))).toHaveCount(0);
    await expect(node(page, f.id('c')).locator('.folder-collapsed-tile')).toBeVisible();
    await expect(page.locator(`[data-node-id="${f.id('z')}"]`)).toHaveCount(0);
    await expect(box_.locator('[data-folder-open-no-room]')).toHaveText(/Not enough room to open this folder here\./);
    inside(await box(inPlace(box_, f.id('b'))), await box(box_), 0, 'B inside the box');
  });

  test('search reveal opens the chain in place and focuses the tile (all of the inner folder shows)', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      folder(id('f'), 'Outer', { x: 0, y: 0, w: 12, h: 9 }, [
        kid(id('a'), 'First'),
        folder(id('s'), 'Middle', null, [folder(id('s2'), 'Inner', null, [...kids(id, 30), kid(id('needle'), 'Needlefind')])])
      ], { display: 'collapsed' })
    ]);
    await page.goto(f.path);
    await expect(node(page, f.id('f'))).toHaveClass(/collapsed/);
    await page.keyboard.press('/');
    const input = page.getByRole('textbox', { name: /search tiles/i });
    await expect(input).toBeVisible();
    await input.fill('needlefind');
    await page.getByRole('button', { name: /Needlefind/ }).click({ modifiers: ['Shift'] }); // Shift: show it (a plain click opens the tile)
    const outer = node(page, f.id('f'));
    await expect(outer).toHaveAttribute('role', 'group');
    await expect(outer.locator('.folder-header h3')).toHaveText('Outer');
    const inner = inPlace(inPlace(outer, f.id('s')), f.id('s2'));
    await expect(inner).toBeVisible();
    await expect(header(inner)).toContainText('Inner');
    await expect(inner.locator('[data-page-bar]')).toHaveCount(0);
    await expect(inner.locator(`[data-node-id="${f.id('k1')}"]`)).toBeVisible();
    await expect(inner.locator(`[data-node-id="${f.id('needle')}"]`)).toBeVisible();
    await expect.poll(() => page.evaluate((id) => !!document.activeElement?.closest(`[data-node-id="${id}"]`), f.id('needle'))).toBe(true);
  });

  test('edit mode: right-click on a folder open in place\'s bar is its own menu (Close; Edit edits it); never the draft', async ({ page, context }) => {
    const f = await importDash(page, context, services);
    await page.goto(f.path);
    await openSub(page, 'New folder', 3);
    await enterEdit(page);
    const svc = node(page, f.id('svc'));
    const grip = async () => {
      const h = await box(header(inPlace(svc, f.id('nf'))));
      return { x: h.x + h.width * 0.4, y: h.y + h.height / 2 };
    };
    let g = await grip();
    await page.mouse.click(g.x, g.y, { button: 'right' });
    const menu = page.getByRole('menu');
    await expect(menu).toBeVisible();
    await expect(menu.getByRole('menuitem', { name: 'Open', exact: true })).toHaveCount(0);
    await menu.getByRole('menuitem', { name: 'Edit', exact: true }).click();
    const dlg = page.getByRole('dialog', { name: 'Edit folder' });
    await expect(dlg.getByRole('textbox', { name: /^Name/ })).toHaveValue('New folder');
    await dlg.getByRole('button', { name: 'Cancel', exact: true }).click();
    await expect(dlg).toHaveCount(0);
    g = await grip();
    await page.mouse.click(g.x, g.y, { button: 'right' });
    await page.getByRole('menu').getByRole('menuitem', { name: 'Close', exact: true }).click();
    await expect(svc.locator('[data-open-in-place]')).toHaveCount(0);
    expect(await shown(page, f.id('svc'))).toEqual(['plex', 'nf'].map(f.id));
    await expect(page.getByRole('status').filter({ hasText: 'Unsaved changes' })).toHaveCount(0);
  });
});

test.describe('on a 390 x 844 phone: the same, at full width', () => {
  test.use({ viewport: { width: 390, height: 844 } });
  test('a folder open in place takes a full row inside the box, no sideways scroll, all its items inside it', async ({ page, context }) => {
    const f = await importDash(page, context, services);
    await page.goto(f.path);
    await openSub(page, 'New folder', 3);
    await openSub(page, 'Deeper', 1);
    const svc = node(page, f.id('svc'));
    const nf = inPlace(svc, f.id('nf'));
    const dp = inPlace(nf, f.id('deeper'));
    await expect(svc.locator('.folder-header h3')).toHaveText('Services');
    await expect(header(nf)).toContainText('New folder');
    await expect(header(dp)).toContainText('Deeper');
    inside(await box(nf), await box(svc.locator(':scope > .folder-body')), 8, 'New folder in Services');
    inside(await box(dp), await box(nf.locator(':scope > .inplace-body')), 8, 'Deeper in New folder');
    inside(await box(node(page, f.id('wiki'))), await box(dp), 8, 'Wiki inside Deeper');
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
    await header(dp).getByRole('button', { name: 'Minimise Deeper' }).click();
    await expect(dp).toHaveCount(0);
  });
});
