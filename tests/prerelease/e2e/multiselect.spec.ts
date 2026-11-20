import { test, expect, type Page, type BrowserContext, type Locator } from './fixtures';
import { getCsrfToken, flourishesDone, releaseEditLeases } from '../helpers';

// Multi-select in edit mode (3.2), end to end in Chromium: tick boxes, the selection bar (Delete,
// Move or copy to… another dashboard with its Undo), dragging a ticked group, Select all on a folder that
// pages, and the bar at phone width. Every result that is saved is checked in the SAVED document.

let seq = 0;
const made: string[] = [];
type Child = Record<string, unknown>;
type AnyNode = { id: string; kind: string; name?: string; placement?: { x: number; y: number; w: number; h: number }; content?: { children: AnyNode[] } };

const tile = (id: string, name: string, x: number, y: number): Child => ({
  id, kind: 'tile', type: 'link', name, url: `https://${name.toLowerCase()}.example.lan/`, icon: 'mdi:lan',
  openMode: 'newtab', size: 'medium', order: 0, placement: { x, y, w: 2, h: 2 }
});
const kid = (id: string, name: string): Child => ({
  id, kind: 'tile', type: 'link', name, url: `https://${name.toLowerCase()}.example.lan/`, icon: 'mdi:lan',
  openMode: 'newtab', size: 'medium', order: 0
});

/** Import one dashboard (stored form, one Main tab) and return its path, id maker and name. */
async function importDash(page: Page, context: BrowserContext, label: string, children: (id: (s: string) => string) => Child[]) {
  const p = `msel${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const name = `${label} ${p}`;
  const dash = {
    id: id('dash'), name, order: 0, path: `/${p}`, revision: 1,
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
    multipart: { file: { name: 'msel.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  made.push(id('dash'));
  return { path: `/${p}`, id, name, dashId: id('dash') };
}

// Cleanup is checked, never silent: a leftover dashboard changes later specs' navbar.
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
/** An item's own tick box (not one of its contents'). */
const tickBox = (page: Page, id: string) =>
  node(page, id).locator(':scope > [data-tick-box]');
const selectionBar = (page: Page) => page.getByRole('toolbar', { name: 'Selection' });
const editBar = (page: Page) => page.getByRole('toolbar', { name: 'Editing' });
const box = async (l: Locator) => {
  await flourishesDone(l.page());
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
  await expect(editBar(page)).toBeVisible();
  return errors;
}

/** Tick an item with the mouse: its tick box shows on hover (or always, once ticking is on). */
async function tick(page: Page, id: string) {
  await node(page, id).hover();
  const t = tickBox(page, id);
  await t.click();
  await expect(t).toHaveAttribute('aria-checked', 'true');
}

/** The saved dashboard (GET /api/config). */
async function saved(page: Page, dashId: string) {
  const r = await page.request.get('/api/config');
  expect(r.status()).toBe(200);
  const d = (await r.json()).dashboards.find((x: { id: string }) => x.id === dashId);
  expect(d, 'the dashboard is saved').toBeTruthy();
  return d as { revision: number; tabs: { root: { children: AnyNode[] } }[] } & Record<string, unknown>;
}
const savedIds = async (page: Page, dashId: string) => (await saved(page, dashId)).tabs[0].root.children.map((n) => n.id);

async function saveDraft(page: Page) {
  const save = editBar(page).getByRole('button', { name: /Save/ });
  await expect(save).toBeEnabled();
  const done = page.waitForResponse((r) => r.request().method() === 'PUT' && /\/api\/dashboards\//.test(r.url()));
  await save.click();
  const r = await done;
  expect(r.status(), await r.text()).toBe(200);
  await expect(page.getByRole('status').filter({ hasText: 'Unsaved changes' })).toHaveCount(0);
}

const toastWith = (page: Page, text: string | RegExp) => page.locator('.toast').filter({ hasText: text });

test.describe('multi-select on a computer', () => {
  test.use({ viewport: { width: 1280, height: 1000 } });

  test('tick four tiles, bar shows 4 selected, Delete names them, one Undo restores all', async ({ page, context }) => {
    const f = await importDash(page, context, 'Delete', (id) => [
      tile(id('a'), 'Alpha', 0, 0), tile(id('b'), 'Bravo', 2, 0), tile(id('c'), 'Charlie', 4, 0),
      tile(id('d'), 'Delta', 6, 0), tile(id('e'), 'Echo', 8, 0)
    ]);
    const errors = await openEditing(page, f.path, f.id('a'));
    const four = ['a', 'b', 'c', 'd'].map(f.id);

    // A plain click selects just one item, and the selection bar does not appear.
    await node(page, f.id('e')).click();
    await expect(node(page, f.id('e'))).toHaveClass(/selected/);
    await expect(selectionBar(page)).toHaveCount(0);
    await page.keyboard.press('Escape'); // clears it, so the ticks below start a fresh selection
    await expect(node(page, f.id('e'))).not.toHaveClass(/selected/);

    for (const id of four) await tick(page, id);
    await expect(selectionBar(page)).toBeVisible();
    await expect(selectionBar(page)).toContainText('4 selected');
    // Once ticking, every item's tick box shows: Echo's too, without hovering it.
    await page.mouse.move(5, 5);
    await expect(tickBox(page, f.id('e'))).toHaveCSS('opacity', '1');
    await expect(tickBox(page, f.id('e'))).toHaveAttribute('aria-checked', 'false');

    await selectionBar(page).getByRole('button', { name: 'Delete 4 tiles', exact: true }).click();
    const ask = page.getByRole('alertdialog').or(page.getByRole('dialog', { name: /^Delete / }));
    await expect(ask).toHaveCount(1);
    await expect(ask).toContainText('Delete these 4 tiles?');
    for (const n of ['Alpha', 'Bravo', 'Charlie', 'Delta']) await expect(ask).toContainText(n);
    await expect(ask).not.toContainText('Echo');
    await expect(ask).toContainText('You can undo this (Ctrl+Z) until you save.');
    await ask.getByRole('button', { name: 'Delete 4 tiles', exact: true }).click();
    await expect(ask).toHaveCount(0);
    for (const id of four) await expect(node(page, id)).toHaveCount(0);
    await expect(node(page, f.id('e'))).toBeVisible();
    await expect(selectionBar(page)).toHaveCount(0);

    // ONE Undo brings all four back, ticked again (as a move's Undo does); there was only one step.
    const undo = editBar(page).getByRole('button', { name: 'Undo', exact: true });
    await undo.click();
    for (const id of four) {
      await expect(node(page, id)).toBeVisible();
      await expect(tickBox(page, id)).toHaveAttribute('aria-checked', 'true');
    }
    await expect(selectionBar(page)).toContainText('4 selected');
    await expect(undo).toBeDisabled();
    expect(errors).toEqual([]);
  });

  test('drag the group onto a tile makes a folder with that tile first then the group', async ({ page, context }) => {
    // Alpha and Bravo are ticked; Bravo is the one grabbed. The new folder holds Target first, then
    // the group in READING order (Alpha, Bravo), not in the order grabbed.
    const f = await importDash(page, context, 'Group drag', (id) => [
      tile(id('a'), 'Alpha', 0, 0), tile(id('b'), 'Bravo', 2, 0), tile(id('x'), 'Xray', 4, 0),
      tile(id('t'), 'Target', 10, 0)
    ]);
    const errors = await openEditing(page, f.path, f.id('a'));
    await tick(page, f.id('a'));
    await tick(page, f.id('b'));
    await expect(selectionBar(page)).toContainText('2 selected');

    const from = await box(node(page, f.id('b')));
    const to = await box(node(page, f.id('t')));
    const x0 = from.x + from.width / 2, y0 = from.y + from.height / 2;
    const x1 = to.x + to.width / 2, y1 = to.y + to.height / 2;
    await page.mouse.move(x0, y0);
    await page.mouse.down();
    // Travel in small steps, one frame apart, as a hand does (the drag reads pointer movement).
    for (let i = 1; i <= 20; i++) {
      await page.mouse.move(x0 + ((x1 - x0) * i) / 20, y0 + ((y1 - y0) * i) / 20);
      await page.waitForTimeout(16);
    }
    // A stacked ghost with the count.
    await expect(page.locator('.drag-layer [data-ghost-count]')).toHaveText('2');
    await expect(page.locator('.drag-layer .cue')).toContainText(/hold to make a folder/i);
    // Keep holding still: after the merge hold (MERGE_DWELL_MS, 500 ms in dragController.ts) the cue
    // turns into "Make a folder". Wait for that, not for a fixed time.
    await expect(page.locator('.drag-layer .cue')).toHaveText(/^\s*Make a folder\s*$/i, { timeout: 5_000 });
    await expect(page.locator('.drag-layer .reason')).toHaveCount(0);
    await page.mouse.up();

    // Making a folder by dragging opens the new folder's dialog, as it does for one tile.
    const dlg = page.getByRole('dialog', { name: 'Edit folder' });
    await expect(dlg).toBeVisible();
    await dlg.getByRole('button', { name: /^Save/ }).click();
    await expect(dlg).toHaveCount(0);
    await saveDraft(page);

    const root = (await saved(page, f.dashId)).tabs[0].root.children;
    const folder = root.find((n) => n.kind === 'folder');
    expect(folder, 'a new folder on the tab').toBeTruthy();
    expect(folder!.content!.children.map((n) => n.id)).toEqual([f.id('t'), f.id('a'), f.id('b')]);
    expect(root.map((n) => n.id)).not.toContain(f.id('a'));
    expect(root.map((n) => n.id)).not.toContain(f.id('b'));
    expect(root.map((n) => n.id)).toContain(f.id('x'));
    expect(errors).toEqual([]);
  });

  test('Move or copy to… from the bar, to another dashboard, lands at the end of that tab; Undo brings them back; Undo after the other dashboard changed is refused with its name', async ({ page, context }) => {
    const lab = await importDash(page, context, 'Lab', (id) => [tile(id('l1'), 'Lima', 0, 0), tile(id('l2'), 'Lynx', 0, 4)]);
    const home = await importDash(page, context, 'Home', (id) => [
      tile(id('a'), 'Alpha', 0, 0), tile(id('b'), 'Bravo', 2, 0), tile(id('c'), 'Charlie', 4, 0)
    ]);
    const errors = await openEditing(page, home.path, home.id('a'));
    const pair = [home.id('a'), home.id('b')];
    const where = `${lab.name} › Main`;

    const moveTo = async () => {
      // The one Move or copy dialog, from the bar: Lab's Main tab, Move.
      await selectionBar(page).getByRole('button', { name: 'Move or copy to…' }).click();
      const dlg = page.getByRole('dialog', { name: 'Move or copy' });
      await expect(dlg).toBeVisible();
      // A dashboard row is never a destination itself (aria-disabled): expand it from the keyboard.
      const labRow = dlg.getByRole('treeitem', { name: new RegExp(lab.name) });
      await labRow.focus();
      await labRow.press('ArrowRight');
      const moved = page.waitForResponse((r) => r.request().method() === 'POST' && /\/api\/dashboards\/transfer$/.test(r.url()));
      await dlg.locator(`[role="treeitem"][id^="mc-t:${lab.dashId}:"]`).first().click();
      await dlg.getByRole('button', { name: 'Move', exact: true }).click();
      expect((await moved).status()).toBe(200);
      await expect(dlg).toBeHidden();
      await expect(toastWith(page, `Moved the 2 tiles to ${where} and saved both dashboards.`).last()).toBeVisible();
      for (const id of pair) await expect(node(page, id)).toHaveCount(0);
      // Keyboard focus goes to the nearest item that stayed, never the page body.
      await expect(node(page, home.id('c')).locator('[data-tick-box]').first()).toBeFocused();
    };

    // 1. The move: saved on both at once, the pair at the END of Lab's tab (below everything there).
    for (const id of pair) await tick(page, id);
    await moveTo();
    const labRoot = (await saved(page, lab.dashId)).tabs[0].root.children;
    expect(labRoot.slice(-2).map((n) => n.id)).toEqual(pair);
    const bottom = Math.max(...labRoot.filter((n) => !pair.includes(n.id)).map((n) => n.placement!.y + n.placement!.h));
    for (const n of labRoot.slice(-2)) expect(n.placement!.y, `${n.id} below everything on Lab`).toBeGreaterThanOrEqual(bottom);
    expect(await savedIds(page, home.dashId)).toEqual([home.id('c')]);

    // 2. Undo (the toolbar's, offered while it is safe): both dashboards go back, the pair ticked here.
    const undo = editBar(page).getByRole('button', { name: 'Undo', exact: true });
    await expect(undo).toBeEnabled();
    const undone = page.waitForResponse((r) => /\/api\/dashboards\/transfer\/undo$/.test(r.url()));
    await undo.click();
    expect((await undone).status()).toBe(200);
    await expect(toastWith(page, `Moved the 2 tiles back from ${where}`)).toBeVisible();
    for (const id of pair) await expect(node(page, id)).toBeVisible();
    expect((await savedIds(page, home.dashId)).sort()).toEqual([...pair, home.id('c')].sort());
    expect(await savedIds(page, lab.dashId)).toEqual([lab.id('l1'), lab.id('l2')]);
    // A move to another dashboard has no Redo.
    await expect(editBar(page).getByRole('button', { name: 'Redo', exact: true })).toBeDisabled();
    await expect(selectionBar(page)).toContainText('2 selected');

    // 3. Move again, then Lab changes somewhere else: its Undo is refused, naming Lab, and nothing changes.
    await moveTo();
    const stored = await (await page.request.get(`/api/config/dashboard/${lab.dashId}`)).json();
    const changed = structuredClone(stored.dashboard);
    changed.tabs[0].root.children[0].name = 'Lima changed';
    const put = await page.request.put(`/api/dashboards/${encodeURIComponent(lab.dashId)}`, {
      headers: { 'X-CSRF-Token': await getCsrfToken(context), 'Content-Type': 'application/json' },
      data: JSON.stringify({ schema: 3, dashboard: changed, revision: stored.revision, layoutVersion: (await (await page.request.get('/api/config')).json()).layoutVersion })
    });
    expect(put.status(), await put.text()).toBe(200);
    await toastWith(page, `Moved the 2 tiles to ${where} and saved both dashboards.`).last().getByRole('button', { name: 'Undo' }).click();
    const refused = toastWith(page, `Can't undo the move: ‘${lab.name}’ was changed after it.`);
    await expect(refused).toBeVisible();
    await expect(refused).toContainText(`The 2 tiles are still on ${where}.`);
    const labAfter = await savedIds(page, lab.dashId);
    expect(labAfter.slice(-2)).toEqual(pair);
    expect(await savedIds(page, home.dashId)).toEqual([home.id('c')]);
    expect((await saved(page, lab.dashId)).tabs[0].root.children[0].name).toBe('Lima changed');
    expect(errors).toEqual([]);
  });

  test('Size, Make a folder and Delete from the bar: each one step with Undo in its message, saved as shown', async ({ page, context }) => {
    const f = await importDash(page, context, 'Bar', (id) => [
      tile(id('a'), 'Alpha', 0, 0), tile(id('b'), 'Bravo', 2, 0), tile(id('c'), 'Charlie', 4, 0)
    ]);
    const errors = await openEditing(page, f.path, f.id('a'));
    const pair = [f.id('a'), f.id('b')];

    // Size ▾ › Large: both ticked tiles, one step, said with Undo; the selection stays for the next action.
    for (const id of pair) await tick(page, id);
    await selectionBar(page).getByRole('button', { name: /^Size/ }).click();
    await page.getByRole('menu', { name: 'Size' }).getByRole('menuitem', { name: 'Large', exact: true }).click();
    await expect(toastWith(page, 'Size set for 2 tiles.').getByRole('button', { name: 'Undo' })).toBeVisible();
    await expect(selectionBar(page)).toContainText('2 selected');

    // Make a folder: the pair goes into one new folder where the first was; the bar closes.
    await selectionBar(page).getByRole('button', { name: /Make a folder/ }).click();
    await expect(toastWith(page, 'Made a folder with 2 tiles.').getByRole('button', { name: 'Undo' })).toBeVisible();
    await expect(selectionBar(page)).toHaveCount(0);
    await saveDraft(page);
    const root = (await saved(page, f.dashId)).tabs[0].root.children;
    const newFolder = root.find((n) => n.kind === 'folder')!;
    expect(newFolder, 'the new folder is saved').toBeTruthy();
    expect(newFolder.content!.children.map((n) => n.id)).toEqual(pair);
    for (const n of newFolder.content!.children) expect((n as unknown as { size: string }).size).toBe('large');

    // Delete from the bar: one confirm, then a message whose Undo brings it back.
    await tick(page, f.id('c'));
    await tick(page, newFolder.id);
    await selectionBar(page).getByRole('button', { name: 'Delete 1 tile and 1 folder', exact: true }).click();
    const ask = page.getByRole('alertdialog').or(page.getByRole('dialog', { name: /^Delete / }));
    await ask.getByRole('button', { name: 'Delete 1 tile and 1 folder', exact: true }).click();
    await expect(node(page, f.id('c'))).toHaveCount(0);
    await toastWith(page, 'Deleted 1 tile and 1 folder.').getByRole('button', { name: 'Undo' }).click();
    await expect(node(page, f.id('c'))).toBeVisible();
    await expect(node(page, newFolder.id)).toBeVisible();
    expect(errors).toEqual([]);
  });

  test('T2: Cut dims its items with a dashed edge and the bar says where to paste; Escape cancels; Paste from the menu and Ctrl+V move them and say so with Undo', async ({ page, context }) => {
    const f = await importDash(page, context, 'Cut', (id) => [
      tile(id('a'), 'Alpha', 0, 0), tile(id('b'), 'Bravo', 2, 0), tile(id('c'), 'Charlie', 6, 0)
    ]);
    const errors = await openEditing(page, f.path, f.id('a'));
    const pair = [f.id('a'), f.id('b')];
    const cutLook = async (id: string) =>
      node(page, id).evaluate((e) => {
        const cs = getComputedStyle(e);
        const kid = e.firstElementChild ? getComputedStyle(e.firstElementChild).opacity : '';
        const badge = getComputedStyle(e, '::before').content;
        return { cut: e.hasAttribute('data-cut'), outline: cs.outlineStyle, kid, badge: badge === '"Cut"' };
      });
    const cutPair = async () => {
      for (const id of pair) await tick(page, id);
      await selectionBar(page).getByRole('button', { name: 'Cut', exact: true }).click();
      // The ticks clear; the bar says where they go, with Cancel.
      await expect(selectionBar(page)).toContainText('Cut 2 tiles — right-click (or press and hold) where they should go and choose Paste, or press Ctrl+V on the tab');
      await expect(selectionBar(page).getByRole('button', { name: /^Cancel/ })).toBeVisible();
      for (const id of pair) {
        await expect(tickBox(page, id)).toHaveAttribute('aria-checked', 'false');
        expect(await cutLook(id)).toEqual({ cut: true, outline: 'dashed', kid: '0.5', badge: true });
      }
      expect((await cutLook(f.id('c'))).cut).toBe(false);
    };
    // A cut item ticked again keeps its cut look under the selection ring (review fix 9).
    await cutPair();
    await tick(page, pair[0]);
    expect(await cutLook(pair[0])).toEqual({ cut: true, outline: 'dashed', kid: '0.5', badge: true });
    await page.keyboard.press('Escape'); // the tick
    await page.keyboard.press('Escape'); // the cut
    await expect(selectionBar(page)).toHaveCount(0);

    // Cut, then Escape: the items return to normal and it is said.
    await cutPair();
    await page.keyboard.press('Escape');
    await expect(toastWith(page, 'Cut cancelled: the 2 tiles stay where they were').last()).toBeVisible();
    await expect(selectionBar(page)).toHaveCount(0);
    for (const id of pair) expect(await cutLook(id)).toEqual({ cut: false, outline: 'none', kid: '1', badge: false });

    // Cut, then right-click Charlie › Paste: they move beside it, said with Undo; the cut look goes.
    await cutPair();
    await node(page, f.id('c')).click({ button: 'right' });
    await page.getByRole('menu').getByRole('menuitem', { name: 'Paste', exact: true }).click();
    await expect(toastWith(page, 'Moved 2 tiles here.').getByRole('button', { name: 'Undo' })).toBeVisible();
    // The moved items are selected (the bar shows their actions); the cut guidance has gone.
    await expect(selectionBar(page)).toContainText('2 selected');
    for (const id of pair) expect((await cutLook(id)).cut).toBe(false);
    const cb = await box(node(page, f.id('c')));
    const ab = await box(node(page, f.id('a')));
    expect(Math.abs(ab.y - cb.y) < 2 || ab.x > cb.x, 'Alpha moved beside Charlie').toBe(true);
    // Undo in the message puts them back.
    await toastWith(page, 'Moved 2 tiles here.').getByRole('button', { name: 'Undo' }).click();
    await expect.poll(async () => (await box(node(page, f.id('a')))).x).toBeLessThan(cb.x);

    // Cut, then Ctrl+V on the tab: they move too, said the same way.
    await page.keyboard.press('Escape'); // the pasted items' selection
    await expect(selectionBar(page)).toHaveCount(0);
    await cutPair();
    await page.keyboard.press('Control+v');
    await expect(toastWith(page, 'Moved 2 tiles here.')).toHaveCount(1);
    await expect(selectionBar(page)).not.toContainText('right-click where');
    for (const id of pair) expect((await cutLook(id)).cut).toBe(false);
    expect(errors).toEqual([]);
    await releaseEditLeases(page);
  });

  test('Task 21: a pending cut ends when edit mode ends: back in, nothing is cut and Paste says there is nothing to paste', async ({ page, context }) => {
    const f = await importDash(page, context, 'CutEnds', (id) => [tile(id('a'), 'Alpha', 0, 0), tile(id('b'), 'Bravo', 2, 0)]);
    const errors = await openEditing(page, f.path, f.id('a'));
    await tick(page, f.id('a'));
    await selectionBar(page).getByRole('button', { name: 'Cut', exact: true }).click();
    await expect(node(page, f.id('a'))).toHaveAttribute('data-cut', '');
    await page.locator('[aria-label="Exit edit mode"]').click();
    await expect(page.locator('[aria-label="Enter edit mode"]')).toBeVisible();
    await page.locator('[aria-label="Enter edit mode"]').click();
    await expect(page.locator('[aria-label="Exit edit mode"]')).toBeVisible();
    await expect(node(page, f.id('a'))).not.toHaveAttribute('data-cut', /.*/);
    await expect(selectionBar(page)).toHaveCount(0);
    await tick(page, f.id('b'));
    const paste = selectionBar(page).getByRole('button', { name: 'Paste', exact: true });
    await expect(paste).toHaveAttribute('aria-disabled', 'true');
    await expect(paste).toHaveAttribute('title', /Nothing to paste/);
    expect(errors).toEqual([]);
    await releaseEditLeases(page);
  });

  test('Select all on a folder that pages counts its tiles and folders and says how many aren\'t shown', async ({ page, context }) => {
    const n = 24;
    const f = await importDash(page, context, 'Paged', (id) => [{
      id: id('f'), kind: 'folder', name: 'Pages', display: 'expanded', shape: 'rounded', size: 'medium', contentSize: 'medium',
      placement: { x: 0, y: 0, w: 8, h: 6 },
      // A mix: K3 and K4 are (empty, minimised) folders, the rest tiles, so the toast counts both kinds.
      content: { children: Array.from({ length: n }, (_, i) => i === 2 || i === 3
        ? { id: id(`k${i + 1}`), kind: 'folder', name: `K${i + 1}`, display: 'collapsed', shape: 'rounded', size: 'medium', contentSize: 'medium', order: 0, content: { children: [] } }
        : kid(id(`k${i + 1}`), `K${i + 1}`)) }
    }]);
    const errors = await openEditing(page, f.path, f.id('f'));
    const ids = Array.from({ length: n }, (_, i) => f.id(`k${i + 1}`));
    await node(page, f.id('f')).locator(':scope > .folder-header h3').click({ button: 'right' });
    await page.getByRole('menuitem', { name: 'Select everything in Pages' }).click();
    await expect(selectionBar(page)).toContainText(`${n} selected`);

    // Only the folder's current page is drawn: the toast says how many of the ticked items are elsewhere.
    // Counted the way a person sees it, not the way the code counts: an item is shown when the point
    // at its centre, inside the folder's box, belongs to it.
    const folderBox = await box(node(page, f.id('f')));
    const drawn = await page.evaluate(({ all, fb }) => all.filter((id) =>
      [...document.querySelectorAll<HTMLElement>(`.tab-canvas [data-node-id="${CSS.escape(id)}"]`)].some((el) => {
        const r = el.getBoundingClientRect();
        if (r.width === 0 || r.height === 0) return false;
        const x = r.x + r.width / 2, y = r.y + r.height / 2;
        if (x < fb.x || x > fb.x + fb.width || y < fb.y || y > fb.y + fb.height) return false;
        const hit = document.elementFromPoint(x, y);
        return !!hit && el.contains(hit);
      })
    ).length, { all: ids, fb: folderBox });
    // The fixture's 24 Medium tiles can't fit its box: the first is shown, the last is on a later page.
    expect(drawn, 'the folder pages (some items are not drawn)').toBeGreaterThan(0);
    expect(drawn).toBeLessThan(n);
    await expect(node(page, ids[0])).toBeVisible();
    expect(await page.evaluate((id) => {
      const el = document.querySelector<HTMLElement>(`.tab-canvas [data-node-id="${CSS.escape(id)}"]`);
      if (!el) return false;
      const r = el.getBoundingClientRect();
      const hit = document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2);
      return r.width > 0 && !!hit && el.contains(hit);
    }, ids[n - 1]), 'K24 is not shown').toBe(false);
    const hidden = n - drawn;
    await expect(toastWith(page, `Selected ${n - 2} tiles and 2 folders in "Pages"; ${hidden} of them ${hidden === 1 ? "isn't" : "aren't"} shown (${hidden === 1 ? 'on another page' : 'on other pages'}).`)).toBeVisible();
    expect(errors).toEqual([]);
  });
});

test.describe('multi-select on a 390 x 844 phone', () => {
  // Editing starts on a wider touch screen and the window is then narrowed to 390 x 844, still editing
  // (on a phone, Edit is also in the bar's ☰ menu: phone-text-size.spec.ts).
  test.use({ hasTouch: true, isMobile: true, viewport: { width: 820, height: 1180 } });

  test('phone width 390x844: ⋯ › Tick starts ticking and the tick boxes show, the bar scrolls sideways without moving tiles or covering row 1, tap tick toggles', async ({ page, context }) => {
    // The bar is one row, at most 28px tall, that scrolls sideways; it covers nothing of the first
    // row and takes no layout room, so nothing moves under the finger.
    const f = await importDash(page, context, 'Phone', (id) => [
      tile(id('a'), 'Alpha', 0, 0), tile(id('b'), 'Bravo', 2, 0), tile(id('c'), 'Charlie', 4, 0), tile(id('d'), 'Delta', 6, 0)
    ]);
    const errors: string[] = [];
    page.on('pageerror', (e) => errors.push(e.message));
    await page.goto(f.path);
    await expect(node(page, f.id('a'))).toBeVisible();
    expect(await page.evaluate(() => matchMedia('(pointer: coarse)').matches)).toBe(true);
    await page.getByRole('button', { name: 'Enter edit mode' }).tap();
    await expect(editBar(page)).toBeVisible();
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(editBar(page)).toBeVisible();
    await expect(node(page, f.id('a'))).toBeVisible();

    const all = ['a', 'b', 'c', 'd'].map(f.id);
    // Let the layout settle after the resize: the items' boxes read the same on two frames in a row.
    const boxesNow = async () => JSON.stringify(await Promise.all(all.map((id) => box(node(page, id)))));
    let prev = '';
    await expect.poll(async () => {
      const cur = await boxesNow();
      const same = cur === prev;
      prev = cur;
      return same;
    }, { message: 'the layout settles after the resize' }).toBe(true);
    // A phone (Task 91): one ⋯ per tile and no tick box while nothing is ticked.
    await expect(page.locator('.tab-canvas [data-tick-box]')).toHaveCount(0);
    for (const name of ['Alpha', 'Bravo', 'Charlie', 'Delta']) await expect(page.getByRole('button', { name: `Options for ${name}`, exact: true })).toBeVisible();
    const before = await Promise.all(all.map((id) => box(node(page, id))));

    // ⋯ › Tick ticks it; then every tile's tick box shows (always, on touch, without any hover).
    await page.getByRole('button', { name: 'Options for Alpha', exact: true }).tap();
    await page.getByRole('menu', { name: 'Tile actions: Alpha' }).getByRole('menuitem', { name: 'Tick' }).tap();
    await expect(tickBox(page, f.id('a'))).toHaveAttribute('aria-checked', 'true');
    for (const id of all) await expect(tickBox(page, id)).toHaveCSS('opacity', '1');
    await expect(selectionBar(page)).toContainText('1 selected');
    await tickBox(page, f.id('b')).tap();
    await expect(tickBox(page, f.id('b'))).toHaveAttribute('aria-checked', 'true');
    await expect(selectionBar(page)).toContainText('2 selected');

    // Nothing moved when the bar appeared.
    const after = await Promise.all(all.map((id) => box(node(page, id))));
    for (let i = 0; i < all.length; i++) {
      expect(Math.abs(after[i].x - before[i].x), `${all[i]} x`).toBeLessThan(1);
      expect(Math.abs(after[i].y - before[i].y), `${all[i]} y`).toBeLessThan(1);
    }

    // The bar is one row of at most 28px, and covers nothing of the first row: no item, tick box or pencil.
    const bar = await box(selectionBar(page));
    expect(bar.height).toBeLessThanOrEqual(28.5);
    const rowTop = Math.min(...after.map((b) => b.y));
    expect(bar.y + bar.height, 'the bar ends above row 1').toBeLessThanOrEqual(rowTop + 0.5);
    for (const id of all) {
      const t = await box(tickBox(page, id));
      expect(t.y >= bar.y + bar.height - 0.5 || t.y + t.height <= bar.y + 0.5, `${id}'s tick box clear of the bar`).toBe(true);
    }
    const pencils = page.locator('.tab-canvas [data-edit-handle]');
    for (let i = 0; i < (await pencils.count()); i++) {
      const h = pencils.nth(i);
      if (!(await h.isVisible())) continue;
      const hb = await h.boundingBox();
      if (!hb) continue;
      expect(hb.y >= bar.y + bar.height - 0.5 || hb.y + hb.height <= bar.y + 0.5, 'a pencil clear of the bar').toBe(true);
    }

    // At this width the bar's buttons don't all fit: it scrolls sideways (never wraps), and Clear is reachable.
    const fit = await selectionBar(page).evaluate((el) => ({ sw: el.scrollWidth, cw: el.clientWidth, wrap: getComputedStyle(el).flexWrap }));
    expect(fit.wrap).toBe('nowrap');
    expect(fit.sw, 'the row scrolls sideways').toBeGreaterThan(fit.cw);
    await selectionBar(page).evaluate((el) => { el.scrollLeft = el.scrollWidth; });
    const clear = selectionBar(page).getByRole('button', { name: 'Clear (Esc)' });
    const cb = await box(clear);
    expect(cb.x + cb.width).toBeLessThanOrEqual(390 + 0.5);
    expect(cb.x).toBeGreaterThanOrEqual(-0.5);

    // A second tap on a tick box unticks it; the last one off hides the bar.
    await tickBox(page, f.id('a')).tap();
    await expect(tickBox(page, f.id('a'))).toHaveAttribute('aria-checked', 'false');
    await expect(selectionBar(page)).toContainText('1 selected');
    await tickBox(page, f.id('b')).tap();
    await expect(selectionBar(page)).toHaveCount(0);
    // Nothing ticked: only the ⋯ buttons again.
    await expect(page.locator('.tab-canvas [data-tick-box]')).toHaveCount(0);
    expect(errors).toEqual([]);
  });
});

// A tile's tick box never covers its name, at any tile size (3.2 polish: it covered the first letter of a
// Small tile's name). The tick box takes the tile's bottom-left; the name runs along the top.
test.describe('a tile\'s tick box stays clear of its name', () => {
  test('Small, Medium and Large tiles: the tick box and the name do not overlap', async ({ page, context }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    const sized = (id: string, name: string, size: string, x: number, w: number, h: number): Child => ({
      ...tile(id, name.replace(/ /g, ''), x, 0), name, description: 'Containers and snapshots', size, placement: { x, y: 0, w, h }
    });
    const f = await importDash(page, context, 'Tick clear', (id) => [
      sized(id('s'), 'Home automation', 'small', 0, 1, 1),
      sized(id('m'), 'Home automation', 'medium', 2, 2, 2),
      sized(id('l'), 'Home automation and more', 'large', 4, 4, 4),
      {
        id: id('f'), kind: 'folder', name: 'Infrastructure', display: 'expanded', shape: 'rounded', size: 'medium', contentSize: 'medium',
        placement: { x: 8, y: 0, w: 4, h: 3 }, order: 0,
        content: { children: [kid(id('fk'), 'Inner')] }
      },
      // A minimised folder is drawn as a tile: its tick box goes where a tile's does (I1), never over its name.
      {
        id: id('mf'), kind: 'folder', name: 'Home automation', display: 'collapsed', shape: 'rounded', size: 'medium', contentSize: 'medium',
        placement: { x: 0, y: 4, w: 2, h: 2 }, order: 0,
        content: { children: [kid(id('mk'), 'InnerTwo')] }
      },
      {
        id: id('ms'), kind: 'folder', name: 'Home automation', display: 'collapsed', shape: 'rounded', size: 'small', contentSize: 'medium',
        placement: { x: 3, y: 4, w: 1, h: 1 }, order: 0,
        content: { children: [kid(id('mk2'), 'InnerThree')] }
      }
    ]);
    const errors = await openEditing(page, f.path, f.id('s'));
    for (const k of ['s', 'm', 'l', 'mf', 'ms']) {
      await node(page, f.id(k)).hover();
      const t = tickBox(page, f.id(k));
      await expect(t).toBeVisible();
      const tb = await box(t);
      // Its name and its description (a Small tile shows none) are text: the tick box covers neither.
      for (const part of ['.tc-name', '.tc-desc', '.collapsed-name']) {
        const l = node(page, f.id(k)).locator(part);
        if (!(await l.count())) continue;
        const nb = await l.first().boundingBox();
        if (!nb || !nb.width) continue; // not drawn at this size
        const e = 1; // a line box's rounding: under 1 px, never over the letters
        const apart = tb.x + tb.width <= nb.x + e || nb.x + nb.width <= tb.x + e || tb.y + tb.height <= nb.y + e || nb.y + nb.height <= tb.y + e;
        expect(apart, `${k}: tick box ${JSON.stringify(tb)} overlaps ${part} ${JSON.stringify(nb)}`).toBe(true);
      }
    }
    // A folder's tick box is the same size as a tile's, and sits in its icon's slot at the start of its bar
    // (this folder has no icon: the slot is there in edit mode only), fully inside it.
    const folderEl = node(page, f.id('f'));
    await folderEl.locator(':scope > .folder-header h3').hover();
    // In its icon's slot at the bar's left (owner ruling 2026-11-19); its − stays at the right in edit mode.
    const ft = folderEl.locator(':scope > .folder-header > .icon-slot > .tick-box');
    await expect(folderEl.locator(':scope > .folder-header [data-folder-minimise]')).toBeVisible();
    await expect(ft).toBeVisible();
    const fb = await box(ft);
    const sizes = await Promise.all(['s', 'm', 'l', 'mf', 'ms'].map((k) => box(tickBox(page, f.id(k)))));
    for (const sz of sizes) {
      expect([sz.width, sz.height], 'a tile\'s tick box is 24 x 24').toEqual([24, 24]);
    }
    expect([fb.width, fb.height], 'a folder\'s tick box is the same size as a tile\'s').toEqual([24, 24]);
    // Every tick box lies fully inside its tile or folder, and clear of the name or title.
    const inside = async (k: string, hostSel: string) => {
      const h = await box(hostSel === ':scope' ? node(page, f.id(k)) : node(page, f.id(k)).locator(hostSel).first());
      const t = await box(k === 'f' ? ft : tickBox(page, f.id(k)));
      expect(t.x, `${k}: tick box left edge inside`).toBeGreaterThanOrEqual(h.x - 0.5);
      expect(t.y, `${k}: tick box top edge inside`).toBeGreaterThanOrEqual(h.y - 0.5);
      expect(t.x + t.width, `${k}: tick box right edge inside`).toBeLessThanOrEqual(h.x + h.width + 0.5);
      expect(t.y + t.height, `${k}: tick box bottom edge inside`).toBeLessThanOrEqual(h.y + h.height + 0.5);
    };
    for (const k of ['s', 'm', 'l']) {
      // The visible tile (its Entry), not just its cell.
      await inside(k, '.entry');
      await inside(k, ':scope');
    }
    for (const k of ['mf', 'ms']) await inside(k, '.folder-collapsed-tile');
    await inside('f', ':scope');
    const title = await box(folderEl.locator(':scope > .folder-header h3 .title-text').first());
    const apart = fb.x + fb.width <= title.x + 1 || title.x + title.width <= fb.x + 1;
    // This folder has no icon: in edit mode its tick box takes the icon's place and the name starts after it.
    expect(apart, `the folder's tick box ${JSON.stringify(fb)} overlaps its title ${JSON.stringify(title)}`).toBe(true);
    expect(errors).toEqual([]);
  });
});
