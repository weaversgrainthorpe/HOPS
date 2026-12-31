import { test, expect, type Page, type BrowserContext, type Locator } from './fixtures';
import { getCsrfToken, flourishesDone, readDashboard, seedDashboard, storeFolderBox } from '../helpers';
import type { Folder, Item as WireItem, Placement } from '../../../frontend/src/lib/generated/wire';

// 3.2: a folder inside a folder opens IN PLACE (view mode): its block is drawn where its tile was,
// items before it stay, items after it flow around it (option B). The box is always drawn at its saved
// size (batch D, Ruling D): what no longer fits goes to its next page, and nothing below it moves. Inner
// open folders are a viewing state only: a reload closes them. Needs real layout, at 1920 and 1280.

let seq = 0;
const made: string[] = [];
type AnyNode = { id: string; kind: string; size?: string; placement?: { x: number; y: number; w?: number; h?: number }; folder?: { open?: boolean; items?: AnyNode[] } & Record<string, unknown> } & Record<string, unknown>;

// The wire form (data rework §4.1), seeded through seedDashboard: a tab's 48-column grid, a tile placed by its
// corner (its size sets its span); a folder's items are an ordered list with no placements.
const kid = (id: string, name: string, extra: Partial<WireItem> = {}): WireItem => ({
  id, kind: 'link', name, icon: 'mdi:lan', size: 'medium', link: { statusCheck: false, url: `https://${name.toLowerCase()}.example.lan/`, openMode: 'newtab' }, ...extra
});
const tile = (id: string, name: string, x: number, y: number): WireItem => kid(id, name, { placement: { x, y } });
/** A folder: `item` its own look (colour, size...), `part` its folder settings (open, shape...). */
const folder = (id: string, name: string, box: Required<Placement> | null, items: WireItem[], part: Partial<Folder> = {}, item: Partial<WireItem> = {}): WireItem => ({
  id, kind: 'folder', name, size: 'medium', ...(box ? { placement: box } : {}),
  folder: { open: true, shape: 'rounded', showTitle: true, stopsStatusChecks: false, contentSize: 'medium', items, ...part }, ...item
});
const kids = (id: (s: string) => string, n: number, prefix = 'K') =>
  Array.from({ length: n }, (_, i) => kid(id(`${prefix.toLowerCase()}${i + 1}`), `${prefix}${i + 1}`));

/** Seed one dashboard with one Main tab. */
async function importDash(page: Page, context: BrowserContext, children: (id: (s: string) => string) => WireItem[]) {
  const p = `oip${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const d = await seedDashboard(page, context, `in place ${p}`, `/${p}`, [{ stopsStatusChecks: false, id: id('tab'), name: 'Main', items: children(id) }]);
  made.push(d.id);
  return { path: d.path, id, dash: d.id };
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
  return JSON.stringify((await readDashboard(page, dashId)).tabs);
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

    test('open New folder in a box, then a folder inside it: option B, the box keeps its size, nothing below moves, reload closes the inner ones', async ({ page, context }) => {
      const d = await importDash(page, context, (id) => [
        folder(id('home'), 'Home', { x: 0, y: 0, w: 24, h: 12 }, [
          kid(id('a'), 'Alpha'),
          kid(id('b'), 'Bravo'),
          folder(id('new'), 'New folder', null, [
            kid(id('n1'), 'Nova'), folder(id('deep'), 'Deep', null, kids(id, 3, 'D')), kid(id('n2'), 'Nile'), kid(id('n3'), 'Nord')
          ]),
          kid(id('c'), 'Charlie'),
          kid(id('e'), 'Echo')
        ]),
        folder(id('below'), 'Below', { x: 0, y: 12, w: 24, h: 8 }, [kid(id('z'), 'Zulu')]),
        tile(id('beside'), 'Beside', 28, 0)
      ]);
      const before = await stored(page, d.dash);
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
      expect(open.width).toBeGreaterThan(shut.tile.width);
      if (await node(page, d.id('a')).isVisible()) {
        // It fits after a and b: where its tile was, or (it is drawn 4 Mediums across, its default
        // maximum) the first place after it where it fits — and they stay.
        expect(open.y > shut.tile.y + 0.5 || (Math.abs(open.y - shut.tile.y) < 0.5 && open.x > shut.tile.x - 0.5)).toBe(true);
        const a = await rect(node(page, d.id('a')));
        const b = await rect(node(page, d.id('b')));
        expect(a.x).toBeCloseTo(shut.a.x, 0);
        expect(a.y).toBeCloseTo(shut.a.y, 0);
        expect(b.x).toBeCloseTo(shut.b.x, 0);
        expect(b.y).toBeCloseTo(shut.b.y, 0);
      } else {
        // Its tiles at their size don't fit after a and b (R6): it is first on the next page, shown.
        expect(open.x).toBeCloseTo(shut.a.x, 0);
        expect(open.y).toBeCloseTo(shut.a.y, 0);
        await expect(home.locator(':scope > .folder-body > .page-bar')).toBeVisible();
      }
      for (const t of ['c', 'e']) {
        // After it: around its block on this page, or on the next page (it never grows the box).
        if (await node(page, d.id(t)).isVisible()) expect(overlap(await rect(node(page, d.id(t))), open), `${t} flows around the block`).toBe(false);
      }
      for (const t of ['n1', 'deep', 'n2', 'n3']) expect(inside(await rect(node(page, d.id(t))), open), `${t} inside its block`).toBe(true);
      expect((await rect(home)).height).toBeCloseTo(shut.home.height, 0);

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
      for (const t of ['n1', 'n2', 'n3']) {
        if (await node(page, d.id(t)).isVisible()) expect(overlap(await rect(node(page, d.id(t))), inner), `${t} not under Deep`).toBe(false);
      }

      // The box keeps its saved size (everything is inside it), and nothing below or beside it moves.
      const homeOpen = await rect(home);
      expect(homeOpen.height).toBeCloseTo(shut.home.height, 0);
      expect(homeOpen.width).toBeCloseTo(shut.home.width, 0);
      expect(inside(outer, homeOpen), 'New folder inside Home').toBe(true);
      const belowOpen = await rect(node(page, d.id('below')));
      expect(belowOpen.y).toBeCloseTo(shut.below.y, 0);
      const beside = await rect(node(page, d.id('beside')));
      expect(beside.y).toBeCloseTo(shut.beside.y, 0);
      await expect(page.locator('[data-folder-open-no-room]')).toHaveCount(0);
      expect(await stored(page, d.dash)).toBe(before); // never saved

      // A reload closes the inner ones: the box is as stored again.
      await page.reload();
      await expect(home).toBeVisible();
      await expect(page.locator('.tab-canvas [data-open-in-place]')).toHaveCount(0);
      await expect(node(page, d.id('new')).locator('.folder-collapsed-tile')).toBeVisible();
      expect((await rect(home)).height).toBeCloseTo(shut.home.height, 0);
      expect((await rect(node(page, d.id('below')))).y).toBeCloseTo(shut.below.y, 0);
      expect(await stored(page, d.dash)).toBe(before);
    });

    test('minimise on the block closes it: every item back in its place, the box back to its size', async ({ page, context }) => {
      const d = await importDash(page, context, (id) => [
        folder(id('home'), 'Home', { x: 0, y: 0, w: 24, h: 12 }, [
          kid(id('a'), 'Alpha'), folder(id('sub'), 'Sub', null, kids(id, 7)), kid(id('c'), 'Charlie'), kid(id('e'), 'Echo')
        ]),
        tile(id('below'), 'Below', 0, 12)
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

    test('clicking an open folder\'s title closes it: a folder open in place (Enter on its title too), then the box', async ({ page, context }) => {
      const d = await importDash(page, context, (id) => [
        folder(id('home'), 'Home', { x: 0, y: 0, w: 24, h: 12 }, [
          kid(id('a'), 'Alpha'), folder(id('sub'), 'Sub', null, [folder(id('deep'), 'Deep', null, kids(id, 2, 'D')), ...kids(id, 3)])
        ])
      ]);
      await page.goto(d.path);
      await expect(node(page, d.id('home'))).toBeVisible();
      await openSub(page, d.id('sub'));
      await openSub(page, d.id('deep'));
      await expect(inPlace(page, d.id('deep'))).toBeVisible();
      // Its title closes it and the folder open inside it.
      const subTitle = inPlace(page, d.id('sub')).locator(':scope > .inplace-header').getByRole('button', { name: 'Sub: minimise' });
      await expect(subTitle).toHaveAttribute('aria-expanded', 'true');
      await subTitle.click();
      await expect(page.locator('.tab-canvas [data-open-in-place]')).toHaveCount(0);
      await expect(node(page, d.id('sub')).locator('.folder-collapsed-tile')).toBeFocused();
      // Keyboard: Enter on the title closes it too.
      await openSub(page, d.id('sub'));
      await expect(inPlace(page, d.id('sub'))).toBeVisible();
      await inPlace(page, d.id('sub')).getByRole('button', { name: 'Sub: minimise' }).focus();
      await page.keyboard.press('Enter');
      await expect(inPlace(page, d.id('sub'))).toHaveCount(0);
      // The box: its title closes it (this browser's view), as its minimise control does.
      await page.getByRole('button', { name: 'Home: minimise' }).click();
      await expect(node(page, d.id('home'))).toHaveClass(/collapsed/);
      await expect(page.getByRole('button', { name: /^Home, (?:empty )?folder/ })).toHaveAttribute('aria-expanded', 'false');
    });

    test('notes never cover an item or each other: a full box, a sub-folder of Large items open, an item drawn smaller; never "no room"', async ({ page, context }) => {
      const d = await importDash(page, context, (id) => [
        folder(id('home'), 'Home', { x: 0, y: 0, w: 13, h: 20 }, [ // as wide as the old import grew it: its minimum (a save refuses less)
          kid(id('big'), 'Plex', { size: 'large' }),
          folder(id('sub'), 'Sub', null, [kid(id('in'), 'Inner', { size: 'large' })], { itemSizing: 'own', contentSize: undefined }),
          kid(id('m1'), 'Mona'), kid(id('m2'), 'Mars')
        ], { itemSizing: 'own', contentSize: undefined }),
        tile(id('below'), 'Below', 0, 30)
      ]);
      // A box stored narrower than its Large items (an old save: the server refuses one now), 6 x 28
      // cells: too narrow for Plex at its size and for Sub to open, and high enough at 1280 for its notes'
      // strip below every item (with less room the notes are in its title bar, never at a tile's cost).
      storeFolderBox(d.dash, d.id('home'), 6, 28); // stored straight in the tables (an old save)
      await page.goto(d.path);
      const home = node(page, d.id('home'));
      await expect(home).toBeVisible();
      const shutBox = await rect(home);
      await openSub(page, d.id('sub'));
      await expect(inPlace(page, d.id('sub'))).toBeVisible();
      await expect(page.locator('[data-folder-open-no-room]')).toHaveCount(0);
      await expect(page.locator('.tab-canvas')).not.toContainText(/Not enough room/);
      const notes = home.locator('.box-notes [role="status"]');
      // What is drawn smaller on the page shown is named (Plex, and Sub's Large tile, too wide for the box).
      await expect(notes).toHaveCount(1);
      await expect(notes.nth(0)).toBeVisible();
      await expect(notes.nth(0)).toContainText(/can't be shown at (?:its|their) full size/);
      await expect(notes.nth(0)).not.toContainText(/too small/i);
      const noteRects = [await rect(notes.nth(0))];
      const boxRect = await rect(home);
      expect(boxRect.height, 'the box keeps its size').toBeCloseTo(shutBox.height, 0);
      for (const n of noteRects) expect(inside(n, boxRect), 'note inside the box').toBe(true);
      const ids = await home.locator('.folder-body .page [data-container-id] > [data-node-id]').evaluateAll((els) => els.map((e) => e.getAttribute('data-node-id')!));
      expect(ids.length).toBeGreaterThan(0);
      for (const id of ids) {
        const r = await rect(home.locator(`[data-node-id="${id}"]`).first());
        for (const n of noteRects) expect(overlap(r, n), `${id} clear of the notes`).toBe(false);
        expect(inside(r, boxRect), `${id} inside the box`).toBe(true);
      }
      expect(overlap(await rect(node(page, d.id('below'))), boxRect), 'the tile below is clear of the box').toBe(false);
      // The strip is whole: nothing of it is cut off by the box (its body hides overflow).
      const body = home.locator(':scope > .folder-body');
      const cut = await body.evaluate((b) => b.scrollHeight - b.clientHeight);
      expect(cut, 'nothing in the body cut off').toBeLessThanOrEqual(1);
      // Its words fit its room: the strip is a named group, no tab stop and no fade.
      const strip = home.locator('.folder-body > .box-notes');
      await expect(strip).toHaveAttribute('aria-label', 'Notes for Home');
      await expect(strip).not.toHaveAttribute('tabindex');
      expect(await strip.evaluate((s) => getComputedStyle(s).maskImage)).toBe('none');
      // Its words wrap past its room (its room made 12 px here; on a real screen, a longer text than the
      // page counted): it scrolls there, and shows it (Task 38 review 3, N4) — a tab stop named for its
      // folder, its bottom edge fading out until it is scrolled to its end.
      await strip.evaluate((s) => { (s as HTMLElement).style.maxHeight = '12px'; });
      await expect(strip).toHaveAttribute('data-notes-overflow', 'more');
      await expect(strip).toHaveAttribute('tabindex', '0');
      await expect(strip).toHaveAttribute('aria-label', 'Notes for Home (scroll to read them all)');
      expect(await strip.evaluate((s) => getComputedStyle(s).maskImage)).toContain('linear-gradient');
      await strip.focus();
      await expect(strip).toBeFocused();
      await page.keyboard.press('End');
      await expect(strip).toHaveAttribute('data-notes-overflow', 'end');
      expect(await strip.evaluate((s) => s.scrollTop), 'the keyboard scrolled it').toBeGreaterThan(0);
      expect(await strip.evaluate((s) => getComputedStyle(s).maskImage)).toBe('none');
    });

    test('in a box at its narrowest, the notes strip is never cut off', async ({ page, context }) => {
      const d = await importDash(page, context, (id) => [
        folder(id('home'), 'Home', { x: 0, y: 0, w: 13, h: 20 }, [ // as wide as the old import grew it: its minimum (a save refuses less)
          folder(id('sub'), 'Sub', null, [kid(id('in'), 'Inner', { size: 'large' })], { itemSizing: 'own', contentSize: undefined }),
          kid(id('big'), 'Plex', { size: 'large' })
        ], { itemSizing: 'own', contentSize: undefined })
      ]);
      // Served 4 cells wide (an old save): a body of about 80 px at 1280.
      storeFolderBox(d.dash, d.id('home'), 4, 21); // stored straight in the tables (an old save)
      await page.goto(d.path);
      const home = node(page, d.id('home'));
      await expect(home).toBeVisible();
      await openSub(page, d.id('sub'));
      const notes = home.locator('.box-notes [role="status"]');
      await expect(notes).toHaveCount(1);
      await expect(page.locator('[data-folder-open-no-room]')).toHaveCount(0);
      // The measured strip settles the page; then nothing in the body is cut off.
      await expect.poll(async () => home.locator(':scope > .folder-body').evaluate((b) => b.scrollHeight - b.clientHeight)).toBeLessThanOrEqual(1);
      const boxRect = await rect(home);
      expect(inside(await rect(notes.nth(0)), boxRect), 'the note inside the box').toBe(true);
    });

    test('a box that pages keeps its page bar and its size; a folder opened on a later page is drawn there, inside it; nothing below moves', async ({ page, context }) => {
      const d = await importDash(page, context, (id) => [
        folder(id('home'), 'Home', { x: 0, y: 0, w: 24, h: 9 }, [ // as tall as the old import grew it: its minimum
          ...kids(id, 12, 'P'), folder(id('sub'), 'Sub', null, kids(id, 6, 'S')), ...kids(id, 4, 'Q')
        ]),
        tile(id('below'), 'Below', 0, 9)
      ]);
      await page.goto(d.path);
      const home = node(page, d.id('home'));
      await expect(home.locator('[data-page-bar="next"]')).toBeVisible();
      const shut = await rect(home);
      const belowAt = await rect(node(page, d.id('below')));
      for (let i = 0; i < 6 && !(await node(page, d.id('sub')).isVisible()); i++) await home.locator('[data-page-bar="next"]').click();
      await expect(node(page, d.id('sub'))).toBeVisible();
      const pageShown = Number(await home.locator(':scope > .folder-body > .page-bar .page-num[aria-current="page"]').textContent());
      expect(pageShown).toBeGreaterThan(1);
      await openSub(page, d.id('sub'));
      const block = inPlace(page, d.id('sub'));
      await expect(block).toBeVisible();
      await expect(home.locator(':scope > .folder-body > .page-bar')).toBeVisible(); // still pages
      // On the page it is on (the same, or the next when it no longer fits after the items before it).
      expect(Number(await home.locator(':scope > .folder-body > .page-bar .page-num[aria-current="page"]').textContent())).toBeGreaterThanOrEqual(pageShown);
      const open = await rect(home);
      expect(open.height).toBeCloseTo(shut.height, 0);
      expect((await rect(node(page, d.id('below')))).y).toBeCloseTo(belowAt.y, 0);
      expect(inside(await rect(block), open), 'Sub inside Home').toBe(true);
      await expect(page.locator('[data-folder-open-no-room]')).toHaveCount(0);
      // Page 1: as stored.
      const nav = home.locator(':scope > .folder-body > .page-bar');
      const one = nav.getByRole('button', { name: 'Page 1', exact: true });
      await ((await one.count()) ? one : nav.getByRole('button', { name: 'First page' })).click();
      await expect(nav.locator('[aria-current="page"]')).toHaveText('1');
      expect((await rect(home)).height).toBeCloseTo(shut.height, 0);
    });

    // Batch C (Jonathan, checkpoint B): Google duplicated in Services until only four columns were left
    // beside New folder; the folder was then refused ("Not enough room") in a box with rows to spare.
    const crowded = (id: (s: string) => string) => [
      folder(id('svc'), 'Services', { x: 0, y: 0, w: 28, h: 12 }, [
        ...kids(id, 5, 'G'),
        folder(id('new'), 'New folder', null, [kid(id('n1'), 'YouTube'), kid(id('n2'), 'GitHub'), kid(id('n3'), 'Search')])
      ]),
      tile(id('below'), 'Below', 0, 12)
    ];
    test('a folder with no room beside the items before it opens on the next row, inside the box, in view and edit mode', async ({ page, context }) => {
      const d = await importDash(page, context, crowded);
      const before = await stored(page, d.dash);
      await page.goto(d.path);
      const svc = node(page, d.id('svc'));
      await expect(svc).toBeVisible();
      const shut = await rect(svc);
      const g1 = await rect(node(page, d.id('g1')));
      await openSub(page, d.id('new'));
      const block = inPlace(page, d.id('new'));
      await expect(block).toBeVisible();
      await expect(page.locator('[data-folder-open-no-room]')).toHaveCount(0);
      const open = await rect(block);
      expect(open.x).toBeCloseTo(g1.x, 0); // from the left: the next row, or the top of the next page
      if (await node(page, d.id('g1')).isVisible()) expect(open.y).toBeGreaterThanOrEqual(g1.y + g1.height - 1);
      else expect(open.y).toBeCloseTo(g1.y, 0);
      expect(inside(open, await rect(svc)), 'block inside Services').toBe(true);
      expect((await rect(svc)).height, 'no growth: it fits the box').toBeCloseTo(shut.height, 0);
      for (const t of ['n1', 'n2', 'n3']) expect(inside(await rect(node(page, d.id(t))), open), `${t} inside its block`).toBe(true);

      // Edit mode draws the saved box, as view mode does: the folder still opens in place in it, with no note.
      // (Entering edit mode closes folders opened inside folders, as a reload: it is opened again there.)
      await page.locator('[aria-label="Enter edit mode"]').click();
      await expect(page.locator('[aria-label="Exit edit mode"]')).toBeVisible();
      await expect(block).toHaveCount(0);
      await openSub(page, d.id('new'));
      await expect(block).toBeVisible();
      await expect(page.locator('[data-folder-open-no-room]')).toHaveCount(0);
      expect(inside(await rect(block), await rect(svc)), 'block inside Services in edit mode').toBe(true);
      expect(await stored(page, d.dash)).toBe(before);
    });

    test('edit mode: duplicates in a box and in an open folder are each drawn; past a page the bar shows and pages to them; Save keeps them', async ({ page, context }) => {
      const d = await importDash(page, context, crowded);
      await page.goto(d.path);
      const svc = node(page, d.id('svc'));
      await expect(svc).toBeVisible();
      await page.locator('[aria-label="Enter edit mode"]').click();
      await expect(page.locator('[aria-label="Exit edit mode"]')).toBeVisible();
      await openSub(page, d.id('new'));
      const block = inPlace(page, d.id('new'));
      await expect(block).toBeVisible();
      const dup = async (id: string) => {
        const ids = () => page.locator('.tab-canvas [data-node-id]').evaluateAll((els) => els.map((e) => e.getAttribute('data-node-id')));
        const had = new Set(await ids());
        await node(page, id).click({ button: 'right' });
        await page.getByRole('menuitem', { name: 'Duplicate' }).click();
        await expect.poll(async () => (await ids()).filter((x) => x && !had.has(x)).length, `a copy of ${id} is drawn`).toBe(1);
        return (await ids()).find((x) => x && !had.has(x))!;
      };
      // Inside the open folder: each copy lands right after its source, in the block.
      for (let i = 0; i < 2; i++) {
        const c = await dup(d.id('n3'));
        expect(inside(await rect(page.locator(`.tab-canvas [data-node-id="${c}"]`).first()), await rect(block)), 'copy inside the block').toBe(true);
      }
      // In the box: copies until its own items exceed its page; then the bar shows. (Its own page bar: the
      // open folder's arrows are in its title bar.) New folder, grown, may be on the box's next page by now:
      // back to the first page, where g1 is.
      const bar = svc.locator(':scope > .folder-body > .page-bar [data-page-bar="next"]');
      const prev = svc.locator(':scope > .folder-body > .page-bar [data-page-bar="prev"]');
      while (!(await node(page, d.id('g1')).isVisible()) && (await prev.count()) > 0) {
        await prev.click();
        await flourishesDone(page);
      }
      let copies = 0;
      while ((await bar.count()) === 0) {
        expect(copies, 'the page bar shows once the box holds more than a page').toBeLessThan(12);
        const c = await dup(d.id('g1'));
        await expect(page.locator(`.tab-canvas [data-node-id="${c}"]`).first()).toBeVisible();
        copies++;
      }
      await expect(page.locator('[data-folder-open-no-room]')).toHaveCount(0);
      // The last page holds New folder, still open in place, drawn there.
      // › shows while there is a page after this one.
      while ((await bar.count()) > 0) {
        const p = Number(await svc.locator(':scope > .folder-body').getAttribute('data-folder-page'));
        await bar.click();
        await expect(svc.locator(':scope > .folder-body')).toHaveAttribute('data-folder-page', String(p + 1));
      }
      await expect(block).toBeVisible();
      await expect(page.locator('[data-folder-open-no-room]')).toHaveCount(0);
      for (const t of ['n1', 'n2', 'n3']) await expect(node(page, d.id(t))).toBeVisible();
      // Save keeps every copy.
      const save = page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: /Save/ });
      const saved = page.waitForResponse((r) => r.request().method() === 'PUT' && /\/api\/dashboards\//.test(r.url()));
      await save.click();
      expect((await saved).status()).toBe(200);
      const tab = (await readDashboard(page, d.dash)).tabs[0];
      const box = tab.items.find((c) => c.id === d.id('svc')) as AnyNode;
      expect(box.folder!.items!.length).toBe(6 + copies);
      expect((box.folder!.items!.find((c) => c.id === d.id('new')) as AnyNode).folder!.items!.length).toBe(5);
    });
  });
}

// Task 7 (CHECKPOINT E): phones keep sizes. A phone tab is 12 cells at 480 px and narrower, else about 32 px
// cells (ruling 7); every tile keeps its span (Medium a third of a 12-cell phone, Large two thirds), a closed
// folder is its square, an open folder (a box, or a folder open inside one, at every depth) takes the full
// width on its own row with its height capped by its maximum (a box: its stored height; inside: maxTiles
// rows), and what does not fit pages with the navigator. Phones are view only for sizes (no handles).
const phoneCols = (w: number) => (w <= 480 ? 12 : Math.max(12, Math.floor(w / 32)));
for (const vp of [{ width: 390, height: 844 }, { width: 700, height: 900 }]) {
  test.describe(`on a ${vp.width} x ${vp.height} phone: tiles and folders keep their sizes`, () => {
    test.use({ viewport: vp });

    test('Medium a third, Large two thirds of a 12-cell phone; a closed folder its square; an open box the full width at its stored height, paging', async ({ page, context }) => {
      const d = await importDash(page, context, (id) => [
        tile(id('m'), 'Medium', 0, 0),
        kid(id('l'), 'Large', { size: 'large', placement: { x: 4, y: 0 } }),
        folder(id('shut'), 'Shut', { x: 12, y: 0, w: 12, h: 8 }, kids(id, 2, 'S'), { open: false }),
        folder(id('box'), 'Box', { x: 0, y: 8, w: 24, h: 12 }, kids(id, 30)),
        tile(id('after'), 'After', 28, 8)
      ]);
      const before = await stored(page, d.dash);
      await page.goto(d.path);
      const box = node(page, d.id('box'));
      await expect(box).toBeVisible();
      const canvas = await rect(page.locator('.tab-canvas'));
      const cell = canvas.width / phoneCols(canvas.width);
      const m = await rect(node(page, d.id('m')));
      const l = await rect(node(page, d.id('l')));
      expect(m.width).toBeCloseTo(4 * cell, 0);
      expect(m.height).toBeCloseTo(4 * cell, 0);
      expect(l.width).toBeCloseTo(8 * cell, 0);
      if (phoneCols(canvas.width) === 12) {
        expect(m.width / canvas.width).toBeCloseTo(1 / 3, 1);
        expect(l.width / canvas.width).toBeCloseTo(2 / 3, 1);
      }
      expect(overlap(m, l)).toBe(false);
      const shut = await rect(node(page, d.id('shut')));
      expect(shut.width).toBeCloseTo(4 * cell, 0);
      // The open box: the full width on its own row, below everything before it, at its stored 12 cells.
      const b = await rect(box);
      expect(b.x).toBeCloseTo(canvas.x, 0);
      expect(b.width).toBeCloseTo(canvas.width, 0);
      expect(b.height).toBeCloseTo(12 * cell, 0);
      for (const r of [m, l, shut]) expect(b.y).toBeGreaterThanOrEqual(r.y + r.height - 1);
      const after = await rect(node(page, d.id('after')));
      expect(after.y).toBeGreaterThanOrEqual(b.y + b.height - 1);
      // Its 30 Mediums keep a Medium tab tile's size and page; every one shown is inside it.
      const first = await rect(node(page, d.id('k1')));
      expect(first.width).toBeCloseTo(m.width, 0);
      const next = box.locator(':scope > .folder-body > .page-bar [data-page-bar="next"]');
      await expect(next).toBeVisible();
      const shown = box.locator('[data-folder-page] [data-node-id]');
      const n = await shown.count();
      expect(n).toBeGreaterThan(0);
      expect(n).toBeLessThan(30);
      for (let i = 0; i < n; i++) expect(inside(await rect(shown.nth(i)), b), `item ${i} inside the box`).toBe(true);
      await next.click();
      await expect(box.locator(':scope > .folder-body')).toHaveAttribute('data-folder-page', '1');
      await expect(node(page, d.id(`k${n + 1}`))).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
      expect(await stored(page, d.dash)).toBe(before);
    });

    test('a folder open inside takes the full width on its own row, its maximum rows tall, paging in its bar — at every depth', async ({ page, context }) => {
      const d = await importDash(page, context, (id) => [
        folder(id('svc'), 'Services', { x: 0, y: 0, w: 24, h: 24 }, [
          kid(id('g1'), 'Grafana'),
          folder(id('new'), 'New folder', null, [folder(id('deep'), 'Deep', null, kids(id, 20, 'D')), ...kids(id, 14, 'N')]),
          kid(id('g2'), 'Gitea')
        ])
      ]);
      const before = await stored(page, d.dash);
      await page.goto(d.path);
      const svc = node(page, d.id('svc'));
      await expect(svc).toBeVisible();
      const canvas = await rect(page.locator('.tab-canvas'));
      const cell = canvas.width / phoneCols(canvas.width);
      const g1 = await rect(node(page, d.id('g1')));
      await openSub(page, d.id('new'));
      const nf = inPlace(page, d.id('new'));
      await expect(nf).toBeVisible();
      const body = await rect(svc.locator(':scope > .folder-body'));
      const o = await rect(nf);
      // The full width of the box's whole cells, on its own row (below Grafana, at the left).
      expect(o.x).toBeCloseTo(g1.x, 0);
      expect(o.y).toBeGreaterThanOrEqual(g1.y + g1.height - 1);
      expect(o.width).toBeGreaterThan(body.width - 2 * cell);
      expect(inside(o, body), 'New folder inside the box').toBe(true);
      // Its height: at most its maximum (3 Medium rows by default) and its chrome.
      expect(o.height).toBeLessThanOrEqual(13 * cell + 1);
      // 15 items do not fit: it pages, its navigator in its bar.
      const header = nf.locator(':scope > .inplace-header');
      await expect(header.getByRole('button', { name: /Next page/ })).toBeVisible();
      // A folder inside it, open: the full width of New folder, inside it, paging too.
      await openSub(page, d.id('deep'));
      const dp = inPlace(page, d.id('deep'));
      await expect(dp).toBeVisible();
      const inner = await rect(dp);
      const o2 = await rect(nf);
      expect(inside(inner, o2), 'Deep inside New folder').toBe(true);
      expect(inner.width).toBeGreaterThan(o2.width - 2 * cell);
      await expect(dp.locator(':scope > .inplace-header').getByRole('button', { name: /Next page/ })).toBeVisible();
      const items = dp.locator(':scope > .inplace-body [data-node-id]');
      const k = await items.count();
      expect(k).toBeGreaterThan(0);
      expect(k).toBeLessThan(20);
      for (let i = 0; i < k; i++) {
        const r = await rect(items.nth(i));
        expect(inside(r, inner), `Deep item ${i} inside Deep`).toBe(true);
        expect(r.width).toBeCloseTo(4 * cell, 0); // a Medium keeps its size at every depth
      }
      await dp.locator(':scope > .inplace-header').getByRole('button', { name: /Next page/ }).click();
      await expect(dp.locator(':scope > .inplace-body')).toHaveAttribute('data-folder-page', '1');
      expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
      expect(await stored(page, d.dash)).toBe(before);
      await page.reload();
      await expect(svc).toBeVisible();
      await expect(page.locator('.tab-canvas [data-open-in-place]')).toHaveCount(0);
    });

    test('no editing on a phone; narrow screens edit without resize handles or a folder\'s maximum', async ({ page, context }) => {
      const d = await importDash(page, context, (id) => [
        folder(id('svc'), 'Services', { x: 0, y: 0, w: 24, h: 24 }, [kid(id('g1'), 'Grafana'), folder(id('new'), 'New folder', null, kids(id, 4, 'N'))])
      ]);
      await page.goto(d.path);
      await expect(node(page, d.id('svc'))).toBeVisible();
      if (vp.width <= 480) {
        // A phone: view only — no edit control at all (unchanged).
        await expect(page.locator('[aria-label="Enter edit mode"]')).toBeHidden();
        return;
      }
      // 481-719 px: no editing either (Task 109: editing needs a window at least 720 px wide); the pencil's
      // place says so.
      await expect(page.locator('[aria-label="Enter edit mode"]')).toHaveCount(0);
      await expect(page.locator('.nav-right').getByTestId('edit-too-narrow')).toHaveAccessibleName('To edit or open Settings, make this window at least 720 px wide.');
      // A window wide enough to edit whose canvas is still stacked (under 768 px) edits in reading order,
      // but can't resize: the toolbar says how wide the window must be.
      await page.setViewportSize({ width: 760, height: vp.height });
      await page.locator('[aria-label="Enter edit mode"]').click();
      await expect(page.locator('[aria-label="Exit edit mode"]')).toBeVisible();
      await openSub(page, d.id('new'));
      await expect(inPlace(page, d.id('new'))).toBeVisible();
      await expect(page.locator('.tab-canvas [data-resize]')).toHaveCount(0);
      await expect(page.locator('.tab-canvas [data-max-readout]')).toHaveCount(0);
      await expect(page.getByText('To resize folders and notes, make this window at least 870 px wide')).toBeVisible();
    });
  });
}
