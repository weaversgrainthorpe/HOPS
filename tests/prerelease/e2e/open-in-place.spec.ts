import { test, expect, type Page, type BrowserContext, type Locator } from '@playwright/test';
import { getCsrfToken, flourishesDone } from '../helpers';

// 3.2: a folder inside a folder opens IN PLACE (view mode): its block is drawn where its tile was,
// items before it stay, items after it flow around it (option B), the box draws taller for it on the
// page showing (never saved) and what is below the box in its columns moves down. Inner open folders
// are a viewing state only: a reload closes them. Needs real layout, at 1920 and 1280.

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
  const p = `oip${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const dash = {
    id: id('dash'), name: `in place ${p}`, order: 0, path: `/${p}`, revision: 1,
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
    multipart: { file: { name: 'oip.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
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
const inPlace = (page: Page, id: string) => page.locator(`.tab-canvas [data-open-in-place="${id}"]`).first();
const openSub = (page: Page, id: string) => node(page, id).locator('.folder-collapsed-tile').click();
async function rect(l: Locator) {
  await flourishesDone(l.page());
  const b = await l.boundingBox();
  if (!b) throw new Error('no box');
  return b;
}
async function stored(page: Page, dashId: string) {
  const cfg = await (await page.request.get('/api/config')).json();
  return JSON.stringify(cfg.dashboards.find((d: { id: string }) => d.id === dashId).tabs);
}
type Box = { x: number; y: number; width: number; height: number };
const inside = (a: Box, b: Box) =>
  a.x >= b.x - 1 && a.y >= b.y - 1 && a.x + a.width <= b.x + b.width + 1 && a.y + a.height <= b.y + b.height + 1;
const overlap = (a: Box, b: Box) =>
  a.x < b.x + b.width - 1 && b.x < a.x + a.width - 1 && a.y < b.y + b.height - 1 && b.y < a.y + a.height - 1;

for (const width of [1920, 1280]) {
  test.describe(`folders open in place at ${width}`, () => {
    test.beforeEach(async ({ page }) => {
      await page.setViewportSize({ width, height: 1000 });
    });

    test('open New folder in a box, then a folder inside it: option B, boxes below move down, reload closes the inner ones', async ({ page, context }) => {
      const d = await importDash(page, context, (id) => [
        folder(id('home'), 'Home', { x: 0, y: 0, w: 12, h: 6 }, [
          kid(id('a'), 'Alpha'),
          kid(id('b'), 'Bravo'),
          folder(id('new'), 'New folder', null, [
            kid(id('n1'), 'Nova'), folder(id('deep'), 'Deep', null, kids(id, 3, 'D')), kid(id('n2'), 'Nile'), kid(id('n3'), 'Nord')
          ]),
          kid(id('c'), 'Charlie'),
          kid(id('e'), 'Echo')
        ]),
        folder(id('below'), 'Below', { x: 0, y: 6, w: 12, h: 4 }, [kid(id('z'), 'Zulu')]),
        tile(id('beside'), 'Beside', 14, 0)
      ]);
      const before = await stored(page, d.id('dash'));
      await page.goto(d.path);
      const home = node(page, d.id('home'));
      await expect(home).toBeVisible();
      const shut = {
        home: await rect(home), a: await rect(node(page, d.id('a'))), b: await rect(node(page, d.id('b'))),
        tile: await rect(node(page, d.id('new'))), c: await rect(node(page, d.id('c'))),
        below: await rect(node(page, d.id('below'))), beside: await rect(node(page, d.id('beside')))
      };

      // Open New folder in the box: it is drawn where its tile was; before stays, after flows around.
      await openSub(page, d.id('new'));
      const block = inPlace(page, d.id('new'));
      await expect(block).toBeVisible();
      const open = await rect(block);
      expect(open.x).toBeCloseTo(shut.tile.x, 0);
      expect(open.y).toBeCloseTo(shut.tile.y, 0);
      expect(open.width).toBeGreaterThan(shut.tile.width);
      const a = await rect(node(page, d.id('a')));
      const b = await rect(node(page, d.id('b')));
      expect(a.x).toBeCloseTo(shut.a.x, 0);
      expect(a.y).toBeCloseTo(shut.a.y, 0);
      expect(b.x).toBeCloseTo(shut.b.x, 0);
      expect(b.y).toBeCloseTo(shut.b.y, 0);
      for (const t of ['c', 'e']) expect(overlap(await rect(node(page, d.id(t))), open), `${t} flows around the block`).toBe(false);
      for (const t of ['n1', 'deep', 'n2', 'n3']) expect(inside(await rect(node(page, d.id(t))), open), `${t} inside its block`).toBe(true);
      await expect(page.locator('.tab-canvas [data-page-bar]')).toHaveCount(0);

      // Then a folder inside it: three levels open, each inside the last.
      await openSub(page, d.id('deep'));
      const deep = inPlace(page, d.id('deep'));
      await expect(deep).toBeVisible();
      const outer = await rect(block);
      const inner = await rect(deep);
      expect(inside(inner, outer), 'Deep inside New folder').toBe(true);
      for (const t of ['d1', 'd2', 'd3']) {
        await expect(node(page, d.id(t))).toBeVisible();
        expect(inside(await rect(node(page, d.id(t))), inner), `${t} inside Deep`).toBe(true);
      }
      for (const t of ['n1', 'n2', 'n3']) expect(overlap(await rect(node(page, d.id(t))), inner), `${t} not under Deep`).toBe(false);

      // The box drew taller (nothing clipped: everything is inside it), and the box below moved down; beside stays.
      const homeOpen = await rect(home);
      expect(homeOpen.height).toBeGreaterThan(shut.home.height);
      expect(inside(outer, homeOpen), 'New folder inside Home').toBe(true);
      const belowOpen = await rect(node(page, d.id('below')));
      expect(belowOpen.y).toBeGreaterThan(shut.below.y);
      expect(belowOpen.y).toBeGreaterThanOrEqual(homeOpen.y + homeOpen.height - 1);
      const beside = await rect(node(page, d.id('beside')));
      expect(beside.y).toBeCloseTo(shut.beside.y, 0);
      await expect(page.locator('[data-folder-open-no-room]')).toHaveCount(0);
      expect(await stored(page, d.id('dash'))).toBe(before); // never saved

      // A reload closes the inner ones: the box is as stored again.
      await page.reload();
      await expect(home).toBeVisible();
      await expect(page.locator('.tab-canvas [data-open-in-place]')).toHaveCount(0);
      await expect(node(page, d.id('new')).locator('.folder-collapsed-tile')).toBeVisible();
      expect((await rect(home)).height).toBeCloseTo(shut.home.height, 0);
      expect((await rect(node(page, d.id('below')))).y).toBeCloseTo(shut.below.y, 0);
      expect(await stored(page, d.id('dash'))).toBe(before);
    });

    test('minimise on the block closes it: every item back in its place, the box back to its size', async ({ page, context }) => {
      const d = await importDash(page, context, (id) => [
        folder(id('home'), 'Home', { x: 0, y: 0, w: 12, h: 6 }, [
          kid(id('a'), 'Alpha'), folder(id('sub'), 'Sub', null, kids(id, 7)), kid(id('c'), 'Charlie'), kid(id('e'), 'Echo')
        ]),
        tile(id('below'), 'Below', 0, 6)
      ]);
      await page.goto(d.path);
      const home = node(page, d.id('home'));
      await expect(home).toBeVisible();
      const ids = ['a', 'sub', 'c', 'e', 'below'];
      const shut = await Promise.all(ids.map((t) => rect(node(page, d.id(t)))));
      await openSub(page, d.id('sub'));
      await expect(inPlace(page, d.id('sub'))).toBeVisible();
      await inPlace(page, d.id('sub')).getByRole('button', { name: 'Minimise Sub' }).click();
      await expect(inPlace(page, d.id('sub'))).toHaveCount(0);
      for (const [i, t] of ids.entries()) {
        const r = await rect(node(page, d.id(t)));
        expect(r.x, `${t} x`).toBeCloseTo(shut[i].x, 0);
        expect(r.y, `${t} y`).toBeCloseTo(shut[i].y, 0);
      }
    });

    test('notes never cover an item or each other: a full box, a sub-folder that can\'t open, an item drawn smaller', async ({ page, context }) => {
      const d = await importDash(page, context, (id) => [
        folder(id('home'), 'Home', { x: 0, y: 0, w: 6, h: 10 }, [
          kid(id('big'), 'Plex', { size: 'large' }),
          folder(id('sub'), 'Sub', null, [kid(id('in'), 'Inner', { size: 'large' })], { itemSizing: 'own' }),
          kid(id('m1'), 'Mona'), kid(id('m2'), 'Mars')
        ], { itemSizing: 'own' }),
        tile(id('below'), 'Below', 0, 11)
      ]);
      // A box stored narrower than its Large items (an old save: the server refuses one now), 6 x 21
      // cells: full to its bottom row at 1280, too narrow for Plex at its size and for Sub to open.
      await page.route(/\/api\/config/, async (route) => {
        if (route.request().method() !== 'GET') return route.continue();
        const res = await route.fetch();
        const json = await res.json();
        for (const db of json.dashboards ?? []) for (const t of db.tabs ?? []) for (const n of t.root?.children ?? []) {
          if (n.id === d.id('home')) n.placement = { x: 0, y: 0, w: 6, h: 21 };
          if (n.id === d.id('below')) n.placement = { ...n.placement, y: 22 };
        }
        await route.fulfill({ response: res, json });
      });
      await page.goto(d.path);
      const home = node(page, d.id('home'));
      await expect(home).toBeVisible();
      await openSub(page, d.id('sub'));
      const notes = home.locator('.box-notes [role="status"]');
      await expect(notes).toHaveCount(2);
      await expect(notes.nth(0)).toBeVisible();
      await expect(notes.nth(1)).toBeVisible();
      await expect(notes.nth(0)).toContainText('Plex');
      await expect(notes.nth(1)).toContainText('Not enough room to open this folder here.');
      const noteRects = [await rect(notes.nth(0)), await rect(notes.nth(1))];
      expect(overlap(noteRects[0], noteRects[1]), 'the two notes').toBe(false);
      const boxRect = await rect(home);
      for (const n of noteRects) expect(inside(n, boxRect), 'note inside the box').toBe(true);
      const ids = await home.locator('.folder-body .page [data-container-id] > [data-node-id]').evaluateAll((els) => els.map((e) => e.getAttribute('data-node-id')!));
      expect(ids.length).toBeGreaterThan(0);
      for (const id of ids) {
        const r = await rect(home.locator(`[data-node-id="${id}"]`).first());
        for (const n of noteRects) expect(overlap(r, n), `${id} clear of the notes`).toBe(false);
        expect(inside(r, boxRect), `${id} inside the box`).toBe(true);
      }
      expect(overlap(await rect(node(page, d.id('below'))), boxRect), 'the tile below moved down').toBe(false);
      // The strip is whole: nothing of it is cut off by the box (its body hides overflow).
      const body = home.locator(':scope > .folder-body');
      const cut = await body.evaluate((b) => b.scrollHeight - b.clientHeight);
      expect(cut, 'nothing in the body cut off').toBeLessThanOrEqual(1);
    });

    test('in a box at its narrowest, the notes strip is never cut off', async ({ page, context }) => {
      const d = await importDash(page, context, (id) => [
        folder(id('home'), 'Home', { x: 0, y: 0, w: 6, h: 10 }, [
          folder(id('sub'), 'Sub', null, [kid(id('in'), 'Inner', { size: 'large' })], { itemSizing: 'own' }),
          kid(id('big'), 'Plex', { size: 'large' })
        ], { itemSizing: 'own' })
      ]);
      // Served 4 cells wide (an old save): a body of about 80 px at 1280.
      await page.route(/\/api\/config/, async (route) => {
        if (route.request().method() !== 'GET') return route.continue();
        const res = await route.fetch();
        const json = await res.json();
        for (const db of json.dashboards ?? []) for (const t of db.tabs ?? []) for (const n of t.root?.children ?? []) {
          if (n.id === d.id('home')) n.placement = { x: 0, y: 0, w: 4, h: 21 };
        }
        await route.fulfill({ response: res, json });
      });
      await page.goto(d.path);
      const home = node(page, d.id('home'));
      await expect(home).toBeVisible();
      await openSub(page, d.id('sub'));
      const notes = home.locator('.box-notes [role="status"]');
      await expect(notes).toHaveCount(2);
      // The measured strip settles the box's height; then nothing in the body is cut off.
      await expect.poll(async () => home.locator(':scope > .folder-body').evaluate((b) => b.scrollHeight - b.clientHeight)).toBeLessThanOrEqual(1);
      const boxRect = await rect(home);
      for (let i = 0; i < 2; i++) expect(inside(await rect(notes.nth(i)), boxRect), `note ${i} inside the box`).toBe(true);
    });

    test('a box that pages keeps its page bar; a folder opened on page 2 grows the box on page 2', async ({ page, context }) => {
      const d = await importDash(page, context, (id) => [
        folder(id('home'), 'Home', { x: 0, y: 0, w: 12, h: 4 }, [
          ...kids(id, 12, 'P'), folder(id('sub'), 'Sub', null, kids(id, 6, 'S')), ...kids(id, 4, 'Q')
        ]),
        tile(id('below'), 'Below', 0, 4)
      ]);
      await page.goto(d.path);
      const home = node(page, d.id('home'));
      await expect(home.locator('[data-page-bar="next"]')).toBeVisible();
      const shut = await rect(home);
      const belowAt = await rect(node(page, d.id('below')));
      for (let i = 0; i < 6 && !(await node(page, d.id('sub')).isVisible()); i++) await home.locator('[data-page-bar="next"]').click();
      await expect(node(page, d.id('sub'))).toBeVisible();
      const pageShown = await home.locator('.page-num[aria-current="page"]').textContent();
      expect(Number(pageShown)).toBeGreaterThan(1);
      await openSub(page, d.id('sub'));
      await expect(inPlace(page, d.id('sub'))).toBeVisible();
      await expect(home.locator('.page-bar')).toBeVisible(); // still pages
      await expect(home.locator('.page-num[aria-current="page"]')).toHaveText(pageShown!);
      const grown = await rect(home);
      expect(grown.height).toBeGreaterThan(shut.height);
      expect((await rect(node(page, d.id('below')))).y).toBeGreaterThanOrEqual(grown.y + grown.height - 1);
      for (let i = 1; i <= 6; i++) expect(inside(await rect(node(page, d.id(`s${i}`))), grown)).toBe(true);
      // Page 1 does not hold it: drawn at its stored size.
      await home.getByRole('button', { name: 'Page 1' }).click();
      await expect.poll(async () => (await rect(home)).height).toBeCloseTo(shut.height, 0);
      expect((await rect(node(page, d.id('below')))).y).toBeCloseTo(belowAt.y, 0);
    });
  });
}
