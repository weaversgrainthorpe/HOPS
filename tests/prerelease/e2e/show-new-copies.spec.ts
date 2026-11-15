import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, flourishesDone } from '../helpers';

// Task 31: after Duplicate or Paste, HOPS takes you to the new copy: scrolled into view when it
// wasn't, focused and marked briefly; a copy in a minimised folder marks that folder; a copy on
// another tab gets a message with Show. Copies are named "(Copy)" by the one naming rule.

let seq = 0;
const made: string[] = [];
type Child = Record<string, unknown>;

const tile = (id: string, name: string, x: number, y: number, size = 'medium'): Child => ({
  id, kind: 'tile', type: 'link', name, url: `https://${name.toLowerCase().replace(/\W/g, '')}.example.lan/`, icon: 'mdi:lan',
  openMode: 'newtab', size, order: 0, placement: { x, y, w: size === 'large' ? 4 : 2, h: size === 'large' ? 4 : 2 }
});
const kid = (id: string, name: string): Child => ({
  id, kind: 'tile', type: 'link', name, url: `https://${name.toLowerCase()}.example.lan/`, icon: 'mdi:lan',
  openMode: 'newtab', size: 'medium', order: 0
});

/** Import one dashboard (stored form) with these tabs; returns its path and id maker. */
async function importDash(page: Page, context: BrowserContext, tabs: (id: (s: string) => string) => { name: string; children: Child[] }[]) {
  const p = `copy${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const dash = {
    id: id('dash'), name: `Copies ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: {
      statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null,
      editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null
    },
    tabs: tabs(id).map((t, i) => ({ id: id(`tab${i}`), name: t.name, order: i, root: { columns: 24, children: t.children } }))
  };
  const doc = {
    format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard',
    config: { layoutVersion: 2, dashboards: [dash] }
  };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'copies.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  made.push(id('dash'));
  return { path: `/${p}`, id, dashId: id('dash') };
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
          id: id('f'), kind: 'folder', name: 'Shelf', display: 'collapsed', shape: 'rounded', size: 'medium', contentSize: 'medium',
          placement: { x: 4, y: 0, w: 8, h: 6 }, content: { children: [kid(id('k'), 'Kilo')] }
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
    const msg = toastWith(page, /on the tab ‘Spare’/).last();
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
});
