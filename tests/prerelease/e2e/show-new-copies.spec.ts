import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, flourishesDone, seedDashboard } from '../helpers';
import type { Item as WireItem } from '../../../frontend/src/lib/generated/wire';

// Task 31: after Duplicate or Paste, HOPS takes you to the new copy: scrolled into view when it
// wasn't, focused and marked briefly; a copy in a minimised folder marks that folder; a copy on
// another tab gets a message with Show. Copies are named "(Copy)" by the one naming rule.

let seq = 0;
const made: string[] = [];

// The wire form (data rework §4.1), seeded through seedDashboard. A tile's place is given in 3.1's 24-column
// cells and doubled onto the 48-column grid; a tile is placed by its corner (its size sets its span).
const tile = (id: string, name: string, x: number, y: number, size: WireItem['size'] = 'medium'): WireItem => ({
  id, kind: 'link', name, icon: 'mdi:lan', size, placement: { x: 2 * x, y: 2 * y },
  link: { url: `https://${name.toLowerCase().replace(/\W/g, '')}.example.lan/`, openMode: 'newtab', statusCheck: false }
});
const kid = (id: string, name: string): WireItem => ({
  id, kind: 'link', name, icon: 'mdi:lan', size: 'medium',
  link: { url: `https://${name.toLowerCase()}.example.lan/`, openMode: 'newtab', statusCheck: false }
});

/** Seed one dashboard (the wire form) with these tabs; returns its path, id maker and id. */
async function importDash(page: Page, context: BrowserContext, tabs: (id: (s: string) => string) => { name: string; children: WireItem[] }[]) {
  const p = `copy${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const d = await seedDashboard(page, context, `Copies ${p}`, `/${p}`,
    tabs(id).map((t, i) => ({ id: id(`tab${i}`), name: t.name, stopsStatusChecks: false, items: t.children })));
  made.push(d.id);
  return { path: d.path, id, dashId: d.id };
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
const editBar = (page: Page) => page.getByRole('toolbar', { name: 'Editing' });
const toastWith = (page: Page, text: string | RegExp) => page.locator('.toast').filter({ hasText: text });

async function openEditing(page: Page, path: string, first: string): Promise<string[]> {
  const errors: string[] = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.goto(path);
  await expect(node(page, first)).toBeVisible();
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(editBar(page)).toBeVisible();
  return errors;
}

/** The ids drawn on the canvas now. */
const drawnIds = (page: Page) =>
  page.locator('.tab-canvas [data-node-id]').evaluateAll((els) => els.map((e) => e.getAttribute('data-node-id')!));

test.describe('the new copy is shown', () => {
  test.use({ viewport: { width: 1280, height: 800 } });

  test('Duplicate a tile whose copy lands far down the page: it is scrolled into view, focused and marked, named "(Copy)"', async ({ page, context }) => {
    // Six Large tiles a row, eight rows: the first free cell is far below the first screen.
    const f = await importDash(page, context, (id) => [{
      name: 'Main',
      children: Array.from({ length: 48 }, (_, i) => tile(id(`t${i}`), `Tile ${i}`, (i % 6) * 4, Math.floor(i / 6) * 4, 'large'))
    }]);
    const errors = await openEditing(page, f.path, f.id('t0'));
    expect(await page.evaluate(() => window.scrollY)).toBe(0);
    const had = new Set(await drawnIds(page));
    await node(page, f.id('t0')).click({ button: 'right' });
    await page.getByRole('menuitem', { name: 'Duplicate' }).click();
    await expect.poll(async () => (await drawnIds(page)).filter((x) => !had.has(x)).length).toBe(1);
    const copyId = (await drawnIds(page)).find((x) => !had.has(x))!;
    const copy = node(page, copyId);
    await expect(copy).toHaveAttribute('data-copy-hit', /pulse|still/);
    await expect(copy).toBeInViewport({ ratio: 1 });
    expect(await page.evaluate(() => window.scrollY), 'the page scrolled down to it').toBeGreaterThan(0);
    await expect(copy.locator(':scope > [data-tick-box]')).toBeFocused();
    await expect(copy).toContainText('Tile 0 (Copy)');
    // The mark is brief.
    await expect(copy).not.toHaveAttribute('data-copy-hit', /.+/, { timeout: 4000 });
    expect(errors).toEqual([]);
  });

  test('Paste into a minimised folder marks the folder and opens nothing; the name is kept (no clash there)', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [{
      name: 'Main',
      children: [
        tile(id('a'), 'Alpha', 0, 0),
        {
          id: id('f'), kind: 'folder', name: 'Shelf', size: 'medium', placement: { x: 8, y: 0, w: 16, h: 12 },
          folder: { open: false, shape: 'rounded', showTitle: true, stopsStatusChecks: false, contentSize: 'medium', items: [kid(id('k'), 'Kilo')] }
        }
      ]
    }]);
    const errors = await openEditing(page, f.path, f.id('a'));
    await node(page, f.id('a')).click({ button: 'right' });
    await page.getByRole('menuitem', { name: /^Copy/ }).click();
    await node(page, f.id('f')).click({ button: 'right' });
    await page.getByRole('menuitem', { name: /^Paste/ }).first().click();
    await expect(toastWith(page, 'Pasted').last()).toBeVisible();
    await expect(node(page, f.id('f'))).toHaveAttribute('data-copy-hit', /pulse|still/);
    // Still minimised: its contents are not drawn.
    await expect(page.locator(`.tab-canvas [data-node-id="${f.id('k')}"]`)).toHaveCount(0);
    expect(errors).toEqual([]);
  });

  test('Copy to another tab: the tab stays, a message offers Show, and Show goes there and marks the copy', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      { name: 'Main', children: [tile(id('a'), 'Alpha', 0, 0)] },
      { name: 'Spare', children: [tile(id('s'), 'Sierra', 0, 0)] }
    ]);
    const errors = await openEditing(page, f.path, f.id('a'));
    await node(page, f.id('a')).click({ button: 'right' });
    await page.getByRole('menuitem', { name: /^Move or copy to/ }).click();
    const dlg = page.getByRole('dialog', { name: 'Move or copy' });
    await expect(dlg).toBeVisible();
    const tabRow = dlg.locator(`[id="mc-t:${f.dashId}:${f.id('tab1')}"]`);
    if ((await tabRow.count()) === 0) {
      const dashRow = dlg.locator(`[id="mc-d:${f.dashId}"]`);
      await dashRow.focus();
      await dashRow.press('ArrowRight');
    }
    await tabRow.click();
    await dlg.getByRole('button', { name: 'Copy', exact: true }).click();
    await expect(dlg).toBeHidden();
    const msg = toastWith(page, /on the tab "Spare"/).last();
    await expect(msg).toBeVisible();
    await expect(page.locator(`[data-tab-button="${f.id('tab0')}"]`)).toHaveAttribute('aria-selected', 'true');
    await msg.getByRole('button', { name: 'Show' }).click();
    await expect(page.locator(`[data-tab-button="${f.id('tab1')}"]`)).toHaveAttribute('aria-selected', 'true');
    await flourishesDone(page);
    const copy = page.locator('.tab-canvas [data-copy-hit]').first();
    await expect(copy).toBeVisible();
    // No clash on Spare: the name is kept.
    await expect(copy).toContainText('Alpha');
    await expect(copy).not.toContainText('(Copy)');
    expect(errors).toEqual([]);
  });
  test('a copy landing in a top-row gap hidden under the navbar is scrolled clear of it and of the editing bar, its mark seen', async ({ page, context }) => {
    // Row 0 has a gap at its end; rows below are full, so a Duplicate's first free cell is that gap.
    const f = await importDash(page, context, (id) => [{
      name: 'Main',
      children: Array.from({ length: 48 }, (_, i) => i).filter((i) => i !== 5)
        .map((i) => tile(id(`t${i}`), `Tile ${i}`, (i % 6) * 4, Math.floor(i / 6) * 4, 'large'))
    }]);
    const errors = await openEditing(page, f.path, f.id('t0'));
    // Scroll so row 0's top sits 40 px under the navbar: still inside the window (its top > 0), so only a
    // check that counts the navbar as covering the page sees it is hidden.
    const navBottom = await page.locator('nav.navbar').evaluate((n) => n.getBoundingClientRect().bottom);
    const t0 = await node(page, f.id('t0')).boundingBox();
    expect(navBottom).toBeGreaterThan(40);
    await page.evaluate((y) => window.scrollTo(0, y), Math.round(t0!.y - navBottom + 40));
    await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(0);
    const had = new Set(await drawnIds(page));
    await node(page, f.id('t13')).click({ button: 'right' });
    await page.getByRole('menuitem', { name: 'Duplicate' }).click();
    await expect.poll(async () => (await drawnIds(page)).filter((x) => !had.has(x)).length).toBe(1);
    const copy = node(page, (await drawnIds(page)).find((x) => !had.has(x))!);
    await expect(copy).toHaveAttribute('data-copy-hit', /pulse|still/);
    await expect(copy).toBeInViewport({ ratio: 1 });
    // Clear of the navbar above and of the editing bar below (its ticked row included whenever it shows: Task 130).
    await expect.poll(async () => {
      const cover = await page.evaluate(() => document.querySelector('nav.navbar')?.getBoundingClientRect().bottom ?? 0);
      return (await copy.boundingBox())!.y - cover;
    }).toBeGreaterThanOrEqual(0);
    await expect.poll(async () => {
      const barTop = await page.evaluate(() => document.querySelector('[role="toolbar"][aria-label="Editing"]')!.getBoundingClientRect().top);
      const b = (await copy.boundingBox())!;
      return barTop - (b.y + b.height);
    }).toBeGreaterThanOrEqual(0);
    expect(errors).toEqual([]);
  });

  test('a copy already fully in view is not scrolled to; with reduced motion its mark is a still outline', async ({ page, context }) => {
    await page.emulateMedia({ reducedMotion: 'reduce' });
    const f = await importDash(page, context, (id) => [{
      name: 'Main',
      children: Array.from({ length: 48 }, (_, i) => i).filter((i) => i !== 2)
        .map((i) => tile(id(`t${i}`), `Tile ${i}`, (i % 6) * 4, Math.floor(i / 6) * 4, 'large'))
    }]);
    const errors = await openEditing(page, f.path, f.id('t0'));
    expect(await page.evaluate(() => window.scrollY)).toBe(0);
    const had = new Set(await drawnIds(page));
    await node(page, f.id('t0')).click({ button: 'right' });
    await page.getByRole('menuitem', { name: 'Duplicate' }).click();
    await expect.poll(async () => (await drawnIds(page)).filter((x) => !had.has(x)).length).toBe(1);
    const copy = node(page, (await drawnIds(page)).find((x) => !had.has(x))!);
    await expect(copy).toHaveAttribute('data-copy-hit', 'still');
    await expect(copy.locator(':scope > [data-tick-box]')).toBeFocused();
    expect(await page.evaluate(() => window.scrollY), 'no scroll: the copy was already in view').toBe(0);
    expect(errors).toEqual([]);
  });
});

// Owner, 2026-12-03: "when i created a new note the screen stayed where it was rather than re-focus to where
// new note tile was placed". A new tile or folder is shown where it lands, the way a new copy is.
test.describe('a new tile is shown where it lands', () => {
  test.use({ viewport: { width: 1280, height: 800 } });

  test('Add tile › a note, landing far down the page: it is scrolled into view, its tick box focused, and marked briefly', async ({ page, context }) => {
    // Six Large tiles a row, eight rows: the first free cell is far below the first screen.
    const f = await importDash(page, context, (id) => [{
      name: 'Main',
      children: Array.from({ length: 48 }, (_, i) => tile(id(`t${i}`), `Tile ${i}`, (i % 6) * 4, Math.floor(i / 6) * 4, 'large'))
    }]);
    const errors = await openEditing(page, f.path, f.id('t0'));
    expect(await page.evaluate(() => window.scrollY)).toBe(0);
    const had = new Set(await drawnIds(page));
    await editBar(page).getByRole('button', { name: 'Add tile' }).click();
    const dlg = page.getByRole('dialog', { name: 'New tile' });
    await dlg.getByLabel('Tile type').selectOption('note');
    await dlg.locator('input#name').fill('Fresh note');
    await dlg.getByRole('button', { name: 'Create' }).click();
    await expect(dlg).toHaveCount(0);
    await expect.poll(async () => (await drawnIds(page)).filter((x) => !had.has(x)).length).toBe(1);
    const added = node(page, (await drawnIds(page)).find((x) => !had.has(x))!);
    await expect(added).toContainText('Fresh note');
    await expect(added).toHaveAttribute('data-copy-hit', /pulse|still/);
    await expect(added).toBeInViewport({ ratio: 1 });
    expect(await page.evaluate(() => window.scrollY), 'the page scrolled down to it').toBeGreaterThan(0);
    // Its tick box has focus, not the Add tile button the closed dialog would give it back to.
    await expect(added.locator(':scope > [data-tick-box]')).toBeFocused();
    // The mark is brief.
    await expect(added).not.toHaveAttribute('data-copy-hit', /.+/, { timeout: 4000 });
    await expect(added.locator(':scope > [data-tick-box]')).toBeFocused();
    expect(errors).toEqual([]);
  });
});

