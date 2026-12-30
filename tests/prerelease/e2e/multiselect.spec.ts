import { test, expect, type Page, type BrowserContext, type Locator } from './fixtures';
import { getCsrfToken, flourishesDone, readDashboard, releaseEditLeases, seedDashboard } from '../helpers';
import { READ_FORMAT, WIRE_DASHBOARD_ANSWER_ONLY, type Dashboard as WireDashboard, type Item as WireItem } from '../../../frontend/src/lib/generated/wire';
import { SIZE_SPANS } from '../../../frontend/src/lib/generated/layout';
import { tickSpotPx, tickTextPx } from '../tickInset';

// Multi-select in edit mode (3.2), end to end in Chromium: tick boxes, the editing bar's ticked row (Delete,
// Move or copy to… another dashboard with its Undo), dragging a ticked group, Select all on a folder that
// pages, and the bar at phone width. Every result that is saved is checked in the SAVED document.

let seq = 0;
const made: string[] = [];
type AnyNode = { id: string; kind: string; name?: string; size?: string; placement?: { x: number; y: number; w?: number; h?: number }; folder?: { open?: boolean; items?: AnyNode[] } };

// The wire form (data rework §4.1), seeded through seedDashboard: a tab's 48-column grid, a tile placed by its corner.
const tile = (id: string, name: string, x: number, y: number): WireItem => ({
  id, kind: 'link', name, icon: 'mdi:lan', size: 'medium', placement: { x, y }, link: { statusCheck: false, url: `https://${name.toLowerCase()}.example.lan/`, openMode: 'newtab' }
});
const kid = (id: string, name: string): WireItem => ({
  id, kind: 'link', name, icon: 'mdi:lan', size: 'medium', link: { statusCheck: false, url: `https://${name.toLowerCase()}.example.lan/`, openMode: 'newtab' }
});

/** Seed one dashboard with one Main tab and return its path, id maker and name. */
async function importDash(page: Page, context: BrowserContext, label: string, children: (id: (s: string) => string) => WireItem[],
  extra: Partial<WireDashboard> = {}) {
  const p = `msel${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const name = `${label} ${p}`;
  const d = await seedDashboard(page, context, name, `/${p}`, [{ stopsStatusChecks: false, id: id('tab'), name: 'Main', items: children(id) }], extra);
  made.push(d.id);
  return { path: d.path, id, name, dashId: d.id };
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
const selectionBar = (page: Page) => page.getByRole('toolbar', { name: 'Ticked items' });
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

/** The saved dashboard (the wire form). */
async function saved(page: Page, dashId: string) {
  return (await readDashboard(page, dashId)) as unknown as { revision: number; tabs: { items: AnyNode[] }[] } & Record<string, unknown>;
}
const savedIds = async (page: Page, dashId: string) => (await saved(page, dashId)).tabs[0].items.map((n) => n.id);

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

  test('tick four tiles, the bar shows 4 ticked, Delete names them, one Undo restores all', async ({ page, context }) => {
    const f = await importDash(page, context, 'Delete', (id) => [
      tile(id('a'), 'Alpha', 0, 0), tile(id('b'), 'Bravo', 4, 0), tile(id('c'), 'Charlie', 8, 0),
      tile(id('d'), 'Delta', 12, 0), tile(id('e'), 'Echo', 16, 0)
    ]);
    const errors = await openEditing(page, f.path, f.id('a'));
    const four = ['a', 'b', 'c', 'd'].map(f.id);

    // A plain click selects just one item, and the ticked row does not appear.
    await node(page, f.id('e')).click();
    await expect(node(page, f.id('e'))).toHaveClass(/selected/);
    await expect(selectionBar(page)).toHaveCount(0);
    await page.keyboard.press('Escape'); // clears it, so the ticks below start a fresh selection
    await expect(node(page, f.id('e'))).not.toHaveClass(/selected/);

    for (const id of four) await tick(page, id);
    await expect(selectionBar(page)).toBeVisible();
    await expect(selectionBar(page)).toContainText('4 ticked: 4 tiles');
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
    await expect(ask).toContainText('You can undo this (Ctrl+Z) until you leave edit mode.');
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
    await expect(selectionBar(page)).toContainText('4 ticked: 4 tiles');
    await expect(undo).toBeDisabled();
    expect(errors).toEqual([]);
  });

  test('drag the group onto a tile makes a folder with that tile first then the group', async ({ page, context }) => {
    // Alpha and Bravo are ticked; Bravo is the one grabbed. The new folder holds Target first, then
    // the group in READING order (Alpha, Bravo), not in the order grabbed.
    const f = await importDash(page, context, 'Group drag', (id) => [
      tile(id('a'), 'Alpha', 0, 0), tile(id('b'), 'Bravo', 4, 0), tile(id('x'), 'Xray', 8, 0),
      tile(id('t'), 'Target', 20, 0)
    ]);
    const errors = await openEditing(page, f.path, f.id('a'));
    await tick(page, f.id('a'));
    await tick(page, f.id('b'));
    await expect(selectionBar(page)).toContainText('2 ticked: 2 tiles');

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

    const root = (await saved(page, f.dashId)).tabs[0].items;
    const folder = root.find((n) => n.kind === 'folder');
    expect(folder, 'a new folder on the tab').toBeTruthy();
    expect(folder!.folder!.items!.map((n) => n.id)).toEqual([f.id('t'), f.id('a'), f.id('b')]);
    expect(root.map((n) => n.id)).not.toContain(f.id('a'));
    expect(root.map((n) => n.id)).not.toContain(f.id('b'));
    expect(root.map((n) => n.id)).toContain(f.id('x'));
    expect(errors).toEqual([]);
  });

  test('Move or copy to… from the bar, to another dashboard, lands at the end of that tab; Undo brings them back; Undo after the other dashboard changed is refused with its name', async ({ page, context }) => {
    // Both dashboards have their own settings, which a move and its Undo never change.
    const labSettings = { statusCheckIntervalMinutes: 5, animatedFolderBackgrounds: true };
    const homeSettings = { statusChecksEnabled: false, editIdleTimeoutMinutes: 30 };
    const lab = await importDash(page, context, 'Lab', (id) => [tile(id('l1'), 'Lima', 0, 0), tile(id('l2'), 'Lynx', 0, 8)],
      { settings: labSettings });
    const home = await importDash(page, context, 'Home', (id) => [
      tile(id('a'), 'Alpha', 0, 0), tile(id('b'), 'Bravo', 4, 0), tile(id('c'), 'Charlie', 8, 0)
    ], { settings: homeSettings });
    const errors = await openEditing(page, home.path, home.id('a'));
    const pair = [home.id('a'), home.id('b')];
    const where = `"${lab.name} › Main"`;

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
    const labRoot = (await saved(page, lab.dashId)).tabs[0].items;
    expect(labRoot.slice(-2).map((n) => n.id)).toEqual(pair);
    // The wire form stores a tile's corner only: its box is its size's square (a folder's and a wide note's h is stored).
    const rows = (n: AnyNode) => n.placement!.h ?? SIZE_SPANS[(n.size ?? 'medium') as keyof typeof SIZE_SPANS];
    const bottom = Math.max(...labRoot.filter((n) => !pair.includes(n.id)).map((n) => n.placement!.y + rows(n)));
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
    expect((await saved(page, home.dashId)).settings, 'Home keeps its own settings').toEqual(homeSettings);
    expect((await saved(page, lab.dashId)).settings, 'Lab keeps its own settings').toEqual(labSettings);
    // A move to another dashboard has no Redo.
    await expect(editBar(page).getByRole('button', { name: 'Redo', exact: true })).toBeDisabled();
    await expect(selectionBar(page)).toContainText('2 ticked: 2 tiles');

    // 3. Move again, then Lab changes somewhere else: its Undo is refused, naming Lab, and nothing changes.
    await moveTo();
    const stored = await (await page.request.get(`/api/config/dashboard/${lab.dashId}`)).json();
    const changed = structuredClone(stored.dashboard);
    for (const k of WIRE_DASHBOARD_ANSWER_ONLY) delete changed[k];
    changed.tabs[0].items[0].name = 'Lima changed';
    const put = await page.request.put(`/api/dashboards/${encodeURIComponent(lab.dashId)}`, {
      headers: { 'X-CSRF-Token': await getCsrfToken(context), 'Content-Type': 'application/json' },
      data: JSON.stringify({ format: READ_FORMAT, dashboard: changed, revision: stored.revision })
    });
    expect(put.status(), await put.text()).toBe(200);
    await toastWith(page, `Moved the 2 tiles to ${where} and saved both dashboards.`).last().getByRole('button', { name: 'Undo' }).click();
    const refused = toastWith(page, `Can't undo the move: "${lab.name}" was changed after it.`);
    await expect(refused).toBeVisible();
    await expect(refused).toContainText(`The 2 tiles are still on ${where}.`);
    const labAfter = await savedIds(page, lab.dashId);
    expect(labAfter.slice(-2)).toEqual(pair);
    expect(await savedIds(page, home.dashId)).toEqual([home.id('c')]);
    expect((await saved(page, lab.dashId)).tabs[0].items[0].name).toBe('Lima changed');
    expect(errors).toEqual([]);
  });

  test('Size, Make a folder and Delete from the bar: each one step with Undo in its message, saved as shown', async ({ page, context }) => {
    const f = await importDash(page, context, 'Bar', (id) => [
      tile(id('a'), 'Alpha', 0, 0), tile(id('b'), 'Bravo', 4, 0), tile(id('c'), 'Charlie', 8, 0)
    ]);
    const errors = await openEditing(page, f.path, f.id('a'));
    const pair = [f.id('a'), f.id('b')];

    // Size ▾ › Large: both ticked tiles, one step, said with Undo; the selection stays for the next action.
    for (const id of pair) await tick(page, id);
    await selectionBar(page).getByRole('button', { name: /^Size/ }).click();
    await page.getByRole('menu', { name: 'Size' }).getByRole('menuitem', { name: 'Large', exact: true }).click();
    await expect(toastWith(page, 'Size set for 2 tiles.').getByRole('button', { name: 'Undo' })).toBeVisible();
    await expect(selectionBar(page)).toContainText('2 ticked: 2 tiles');

    // Make a folder: the pair goes into one new folder where the first was; the bar closes.
    await selectionBar(page).getByRole('button', { name: /Make a folder/ }).click();
    await expect(toastWith(page, 'Made a folder with 2 tiles.').getByRole('button', { name: 'Undo' })).toBeVisible();
    await expect(selectionBar(page)).toHaveCount(0);
    await saveDraft(page);
    const root = (await saved(page, f.dashId)).tabs[0].items;
    const newFolder = root.find((n) => n.kind === 'folder')!;
    expect(newFolder, 'the new folder is saved').toBeTruthy();
    expect(newFolder.folder!.items!.map((n) => n.id)).toEqual(pair);
    for (const n of newFolder.folder!.items!) expect((n as unknown as { size: string }).size).toBe('large');

    // Delete from the bar: one confirm, then a message whose Undo brings it back.
    await tick(page, f.id('c'));
    await tick(page, newFolder.id);
    await selectionBar(page).getByRole('button', { name: 'Delete 1 tile and 1 folder', exact: true }).click();
    const ask = page.getByRole('alertdialog').or(page.getByRole('dialog', { name: /^Delete / }));
    await ask.getByRole('button', { name: 'Delete 1 tile and 1 folder', exact: true }).click();
    await expect(node(page, f.id('c'))).toHaveCount(0);
    await toastWith(page, 'Deleted 1 tile and 1 folder: ').getByRole('button', { name: 'Undo' }).click();
    await expect(node(page, f.id('c'))).toBeVisible();
    await expect(node(page, newFolder.id)).toBeVisible();
    expect(errors).toEqual([]);
  });

  test('T2: Cut dims its items with a dashed edge and the bar says where to paste; Escape cancels; Paste from the menu and Ctrl+V move them and say so with Undo', async ({ page, context }) => {
    const f = await importDash(page, context, 'Cut', (id) => [
      tile(id('a'), 'Alpha', 0, 0), tile(id('b'), 'Bravo', 4, 0), tile(id('c'), 'Charlie', 12, 0)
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
    await expect(selectionBar(page)).toContainText('2 ticked: 2 tiles');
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
    const f = await importDash(page, context, 'CutEnds', (id) => [tile(id('a'), 'Alpha', 0, 0), tile(id('b'), 'Bravo', 4, 0)]);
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
      id: id('f'), kind: 'folder', name: 'Pages', size: 'medium', placement: { x: 0, y: 0, w: 16, h: 12 },
      // A mix: K3 and K4 are (empty, minimised) folders, the rest tiles, so the toast counts both kinds.
      folder: { stopsStatusChecks: false, open: true, shape: 'rounded', showTitle: true, contentSize: 'medium', items: Array.from({ length: n }, (_, i): WireItem => i === 2 || i === 3
        ? { id: id(`k${i + 1}`), kind: 'folder', name: `K${i + 1}`, size: 'medium', folder: { stopsStatusChecks: false, open: false, shape: 'rounded', showTitle: true, contentSize: 'medium', items: [] } }
        : kid(id(`k${i + 1}`), `K${i + 1}`)) }
    }]);
    const errors = await openEditing(page, f.path, f.id('f'));
    const ids = Array.from({ length: n }, (_, i) => f.id(`k${i + 1}`));
    await node(page, f.id('f')).locator(':scope > .folder-header h3').click({ button: 'right' });
    await page.getByRole('menuitem', { name: 'Select everything in Pages' }).click();
    await expect(selectionBar(page)).toContainText(`${n} ticked: ${n - 2} tiles and 2 folders`);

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
    await expect(toastWith(page, `Ticked ${n - 2} tiles and 2 folders in "Pages"; ${hidden} of them ${hidden === 1 ? "isn't" : "aren't"} shown (${hidden === 1 ? 'on another page' : 'on other pages'}).`)).toBeVisible();
    expect(errors).toEqual([]);
  });

  // Task 130 part B (owner 2026-11-22, option (a)): only what you ticked shows a tick; the count names it by kind.
  test('a ticked folder: its tiles show no tick of their own, the count says what it holds, and the ticks you see equal the count', async ({ page, context }) => {
    const f = await importDash(page, context, 'Folder ticks', (id) => [
      tile(id('a'), 'Alpha', 0, 0), tile(id('b'), 'Bravo', 4, 0),
      { id: id('svc'), kind: 'folder', name: 'Services', size: 'medium', placement: { x: 0, y: 4, w: 16, h: 8 },
        folder: { stopsStatusChecks: false, open: true, showTitle: true, contentSize: 'medium', items: [kid(id('k1'), 'Kilo'), kid(id('k2'), 'Lima')] } }
    ]);
    const errors = await openEditing(page, f.path, f.id('a'));
    const shownTicks = () => page.locator('.tab-canvas [data-tick-box][aria-checked="true"], .tab-container [data-tick-box][aria-checked="true"]').count();
    const countNumber = async () => {
      const t = (await selectionBar(page).locator('[data-ticked-count]').textContent()) ?? '';
      return Number(t.match(/^(\d+) ticked/)?.[1] ?? NaN); // the total it starts with
    };
    const live = page.getByRole('toolbar', { name: 'Editing' }).locator('.sr-only[role="status"]');

    // Two tiles inside Services ticked, then Services itself: their own ticks go (now included with it), said.
    await tick(page, f.id('k1'));
    await tick(page, f.id('k2'));
    await expect(selectionBar(page).locator('[data-ticked-count]')).toHaveText('2 ticked: 2 tiles');
    await tick(page, f.id('svc'));
    await expect(selectionBar(page).locator('[data-ticked-count]')).toHaveText('1 ticked: Services (and the 2 tiles in it)');
    await expect(live).toHaveText('1 ticked: Services (and the 2 tiles in it). 2 tiles are now included with "Services".');
    await expect(tickBox(page, f.id('k1'))).toHaveCount(0);
    await expect(tickBox(page, f.id('k2'))).toHaveCount(0);
    expect(await shownTicks()).toBe(1);
    expect(await countNumber()).toBe(1);

    // A tile beside it: "1 tile and 1 folder"; the ticks you see are the count.
    await tick(page, f.id('a'));
    await expect(selectionBar(page).locator('[data-ticked-count]')).toHaveText('2 ticked: 1 tile and Services (and the 2 tiles in it)');
    expect(await shownTicks()).toBe(2);
    expect(await countNumber()).toBe(2);
    await expect(selectionBar(page).getByRole('button', { name: 'Delete 1 tile and 1 folder', exact: true })).toBeVisible();

    // Ctrl-click on a tile inside the ticked folder: refused, said, nothing changes.
    await node(page, f.id('k1')).click({ modifiers: ['ControlOrMeta'] });
    await expect(toastWith(page, '"Kilo" is already included with "Services": untick "Services" to tick it on its own.')).toBeVisible();
    expect(await shownTicks()).toBe(2);

    // Right-click a tile inside the ticked folder: every tick stays. The menu has a section for it and one for the
    // ticked items, each naming its target (Task 130, controller ruling).
    await node(page, f.id('k1')).click({ button: 'right' });
    const menu = page.getByRole('menu');
    const own = menu.getByRole('group', { name: '"Kilo"' });
    const group = menu.getByRole('group', { name: '2 ticked: 1 tile and Services (and the 2 tiles in it)', exact: false });
    await expect(own.getByRole('menuitem', { name: 'Edit Kilo…' })).toBeVisible();
    await expect(own.getByRole('menuitem', { name: 'Delete Kilo' })).toBeVisible();
    await expect(own.getByRole('menuitem', { name: 'Size of Kilo' })).toBeVisible();
    await expect(group.getByRole('menuitem', { name: 'Size of the 2 ticked' })).toBeVisible();
    await expect(menu.getByRole('menuitem', { name: /^Tick/ })).toHaveCount(0);
    await expect(group.getByRole('menuitem', { name: 'Delete the 2 ticked' })).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(menu).toHaveCount(0);
    expect(await shownTicks()).toBe(2);

    // Right-click Bravo (not ticked) and delete it from its own section: only Bravo goes, the ticks stay.
    await node(page, f.id('b')).click({ button: 'right' });
    await menu.getByRole('group', { name: '"Bravo"' }).getByRole('menuitem', { name: 'Delete Bravo' }).click();
    const ask = page.getByRole('alertdialog').or(page.getByRole('dialog', { name: /^Delete / }));
    await expect(ask).toContainText('Delete "Bravo"?');
    await ask.getByRole('button', { name: 'Delete', exact: true }).click();
    await expect(node(page, f.id('b'))).toHaveCount(0);
    await expect(node(page, f.id('a'))).toBeVisible();
    await expect(tickBox(page, f.id('a'))).toHaveAttribute('aria-checked', 'true');
    await expect(tickBox(page, f.id('svc'))).toHaveAttribute('aria-checked', 'true');
    await expect(selectionBar(page).locator('[data-ticked-count]')).toHaveText('2 ticked: 1 tile and Services (and the 2 tiles in it)');

    // Untick Services: its tiles' tick boxes come back, unticked.
    await tickBox(page, f.id('svc')).click();
    await expect(tickBox(page, f.id('svc'))).toHaveAttribute('aria-checked', 'false');
    await expect(tickBox(page, f.id('k1'))).toHaveAttribute('aria-checked', 'false');
    await expect(tickBox(page, f.id('k2'))).toHaveAttribute('aria-checked', 'false');
    await expect(selectionBar(page).locator('[data-ticked-count]')).toHaveText('1 ticked: 1 tile');
    expect(await shownTicks()).toBe(1);

    // Tabs are their own level: ticking the tab unticks the tile, and it is said.
    await page.getByRole('tab', { name: 'Switch to Main tab' }).click({ modifiers: ['ControlOrMeta'] });
    await expect(selectionBar(page).locator('[data-ticked-count]')).toHaveText('1 ticked: 1 tab');
    await expect(live).toHaveText('1 ticked: 1 tab. Tiles and folders unticked.');
    expect(await shownTicks()).toBe(1);
    expect(errors).toEqual([]);
  });
});

test.describe('multi-select on a 720 x 844 touch screen (the narrowest that edits)', () => {
  // A window narrower than 720 px can't edit (Task 109), so this is the narrowest touch screen that
  // edits: editing starts on a wider touch screen and the window is then narrowed to 720 x 844, still editing.
  test.use({ hasTouch: true, isMobile: true, viewport: { width: 820, height: 1180 } });

  test('720x844 touch: tick boxes visible, the bar scrolls sideways without moving tiles or covering row 1, tap tick toggles', async ({ page, context }) => {
    // The bar is one row, at most 28px tall, that scrolls sideways; it covers nothing of the first
    // row and takes no layout room, so nothing moves under the finger.
    const f = await importDash(page, context, 'Phone', (id) => [
      tile(id('a'), 'Alpha', 0, 0), tile(id('b'), 'Bravo', 4, 0), tile(id('c'), 'Charlie', 8, 0), tile(id('d'), 'Delta', 12, 0)
    ]);
    const errors: string[] = [];
    page.on('pageerror', (e) => errors.push(e.message));
    await page.goto(f.path);
    await expect(node(page, f.id('a'))).toBeVisible();
    expect(await page.evaluate(() => matchMedia('(pointer: coarse)').matches)).toBe(true);
    await page.getByRole('button', { name: 'Enter edit mode' }).tap();
    await expect(editBar(page)).toBeVisible();
    await page.setViewportSize({ width: 720, height: 844 });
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
    // Tick boxes are always shown on touch, without any hover.
    for (const id of all) await expect(tickBox(page, id)).toHaveCSS('opacity', '1');
    const before = await Promise.all(all.map((id) => box(node(page, id))));

    await tickBox(page, f.id('a')).tap();
    await expect(tickBox(page, f.id('a'))).toHaveAttribute('aria-checked', 'true');
    await expect(selectionBar(page)).toContainText('1 ticked: 1 tile');
    await tickBox(page, f.id('b')).tap();
    await expect(tickBox(page, f.id('b'))).toHaveAttribute('aria-checked', 'true');
    await expect(selectionBar(page)).toContainText('2 ticked: 2 tiles');

    // Nothing moved when the bar appeared.
    const after = await Promise.all(all.map((id) => box(node(page, id))));
    for (let i = 0; i < all.length; i++) {
      expect(Math.abs(after[i].x - before[i].x), `${all[i]} x`).toBeLessThan(1);
      expect(Math.abs(after[i].y - before[i].y), `${all[i]} y`).toBeLessThan(1);
    }

    // The ticked row is one row of at most 28px, inside the one editing bar at the bottom, above its usual row
    // (Task 130): nothing of it is over the top of the dashboard, and both rows are inside the window.
    const bar = await box(selectionBar(page));
    expect(bar.height).toBeLessThanOrEqual(28.5);
    expect(await selectionBar(page).evaluate((el) => !!el.closest('[role="toolbar"][aria-label="Editing"]'))).toBe(true);
    const whole = await box(editBar(page));
    const addTile = await box(editBar(page).getByRole('button', { name: 'Add tile' }));
    expect(bar.y + bar.height, 'the ticked row is above the usual row').toBeLessThanOrEqual(addTile.y + 0.5);
    expect(bar.y, 'the ticked row is inside the bar').toBeGreaterThanOrEqual(whole.y - 0.5);
    expect(whole.x).toBeGreaterThanOrEqual(-0.5);
    expect(whole.x + whole.width).toBeLessThanOrEqual(720 + 0.5);
    const rowTop = Math.min(...after.map((b) => b.y));
    expect(bar.y, 'the ticked row is below the first row of the dashboard').toBeGreaterThan(rowTop);
    // The count at its start is whole.
    const count = await box(selectionBar(page).locator('[data-ticked-count]'));
    expect(count.x).toBeGreaterThanOrEqual(bar.x - 0.5);
    expect(count.x + count.width).toBeLessThanOrEqual(bar.x + bar.width + 0.5);

    // At this width the row's buttons don't all fit: the part after the count scrolls sideways (never wraps),
    // and Untick all is reachable.
    const scroller = selectionBar(page).locator('.row');
    const fit = await scroller.evaluate((el) => ({ sw: el.scrollWidth, cw: el.clientWidth, wrap: getComputedStyle(el).flexWrap }));
    expect(fit.wrap).toBe('nowrap');
    expect(fit.sw, 'the row scrolls sideways').toBeGreaterThan(fit.cw);
    await scroller.evaluate((el) => { el.scrollLeft = el.scrollWidth; });
    const clear = selectionBar(page).getByRole('button', { name: 'Untick all (Esc)' });
    const cb = await box(clear);
    expect(cb.x + cb.width).toBeLessThanOrEqual(720 + 0.5);
    expect(cb.x).toBeGreaterThanOrEqual(-0.5);
    // Scrolled to its end, the count still shows in full.
    const count2 = await box(selectionBar(page).locator('[data-ticked-count]'));
    expect(count2.x).toBeCloseTo(count.x, 0);

    // A second tap on a tick box unticks it; the last one off hides the bar.
    await tickBox(page, f.id('a')).tap();
    await expect(tickBox(page, f.id('a'))).toHaveAttribute('aria-checked', 'false');
    await expect(selectionBar(page)).toContainText('1 ticked: 1 tile');
    await tickBox(page, f.id('b')).tap();
    await expect(selectionBar(page)).toHaveCount(0);
    expect(errors).toEqual([]);
  });
});

// Task 120, revised by Task 134: every tick box (tiles of every size, minimised folders, an open folder) is the same
// 24 px badge INSIDE its item, never in a folder's bar; it never meets its item's edit handle. An open folder's is in
// its top-left corner, the edit handle's inset mirrored (handleFit tickInset); a tile's and a minimised folder's lies
// over its icon's top-left corner, so it covers no text (Task 5.A8c, W7, owner 2026-12-22: "a"; tickSpotPx), and
// where that would still cover text, where it covers none, smaller on a Small or Medium item with no room (Task 5.B1b).
test.describe('every tick box: the same badge inside its item\'s corner', () => {
  test('Small, Medium and Large tiles, minimised folders and an open folder: the same spot and size', async ({ page, context }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    // A tile is placed by its corner, its Size its span; a folder's placement is its open box (at least its
    // minimum: a save refuses less), closed or not.
    const sized = (id: string, name: string, size: 'small' | 'medium' | 'large', x: number): WireItem => ({
      ...tile(id, name.replace(/ /g, ''), x, 2), name, description: 'Containers and snapshots', size
    });
    const f = await importDash(page, context, 'Tick spot', (id) => [
      sized(id('s'), 'Home automation', 'small', 0),
      sized(id('m'), 'Home automation', 'medium', 4),
      sized(id('l'), 'Home automation and more', 'large', 8),
      { id: id('f'), kind: 'folder', name: 'Infrastructure', size: 'medium', placement: { x: 16, y: 2, w: 8, h: 8 },
        folder: { stopsStatusChecks: false, open: true, shape: 'rounded', showTitle: true, contentSize: 'medium', items: [kid(id('fk'), 'Inner')] } },
      { id: id('mf'), kind: 'folder', name: 'Home automation', size: 'medium', placement: { x: 0, y: 12, w: 8, h: 8 },
        folder: { stopsStatusChecks: false, open: false, shape: 'rounded', showTitle: true, contentSize: 'medium', items: [kid(id('mk'), 'InnerTwo')] } },
      { id: id('ms'), kind: 'folder', name: 'Home automation', size: 'small', placement: { x: 8, y: 12, w: 8, h: 8 },
        folder: { stopsStatusChecks: false, open: false, shape: 'rounded', showTitle: true, contentSize: 'medium', items: [kid(id('mk2'), 'InnerThree')] } }
    ]);
    const errors = await openEditing(page, f.path, f.id('s'));
    for (const k of ['s', 'm', 'l', 'f', 'mf', 'ms']) {
      await node(page, f.id(k)).hover({ position: { x: 30, y: 30 } });
      const t = tickBox(page, f.id(k));
      await expect(t).toBeVisible();
      const tb = await box(t);
      const hb = await box(node(page, f.id(k)));
      const handle = node(page, f.id(k)).locator(':scope > [data-edit-handle], :scope > .folder-header [data-edit-handle]').first();
      const eb = await box(handle);
      // Its icon's box (a tile's, a minimised folder's preview), by layout (the hovered face lifts 2 px, the badge doesn't).
      const icon = await node(page, f.id(k)).evaluate((h) => {
        const ic = h.querySelector(':scope > [data-item-face] .tc-icon, :scope > * > [data-item-face] .tc-icon') as HTMLElement | null;
        if (!ic || ic.closest('[data-node-id]') !== h) return null;
        let x = (h as HTMLElement).clientLeft, y = (h as HTMLElement).clientTop;
        for (let e: HTMLElement | null = ic; e && e !== h; e = e.offsetParent as HTMLElement | null) {
          x += e.offsetLeft; y += e.offsetTop;
          const p = e.offsetParent as HTMLElement | null;
          if (p && p !== h) { x += p.clientLeft; y += p.clientTop; }
        }
        return { left: x, top: y };
      });
      if (k === 'f') expect(icon, 'an open folder has no icon box of its own').toBeNull();
      else expect(icon, `${k}: an icon box`).not.toBeNull();
      // Its text lines and size class (TickBox's measure).
      const { text, mayShrink } = await node(page, f.id(k)).evaluate((h, src) => {
        const tc = h.querySelector(':scope > [data-item-face] .tc, :scope > * > [data-item-face] .tc');
        const mayShrink = !!tc && tc.closest('[data-node-id]') === h && (tc.classList.contains('small') || tc.classList.contains('smallplus') || tc.classList.contains('medium'));
        return { text: (new Function(`return ${src}`)() as typeof tickTextPx)(h as HTMLElement), mayShrink };
      }, tickTextPx.toString());
      const want = tickSpotPx(hb.width, hb.height, icon, { left: eb.x - hb.x, bottom: eb.y + eb.height - hb.y }, text, mayShrink);
      expect([tb.width, tb.height], `${k}: ${want.size} x ${want.size}`).toEqual([want.size, want.size]);
      if (k !== 's' && k !== 'ms') expect(want.size, `${k}: with room for 24 px, it isn't drawn smaller`).toBe(24);
      expect(Math.abs(tb.x - hb.x - want.left), `${k}: ${want.left} px in from its item's left (${tb.x - hb.x})`).toBeLessThanOrEqual(0.6);
      expect(Math.abs(tb.y - hb.y - want.top), `${k}: ${want.top} px in from its item's top (${tb.y - hb.y})`).toBeLessThanOrEqual(0.6);
      const apart = tb.x + tb.width <= eb.x + 0.5 || eb.x + eb.width <= tb.x + 0.5 || tb.y + tb.height <= eb.y + 0.5 || eb.y + eb.height <= tb.y + 0.5;
      expect(apart, `${k}: its tick box and its edit handle never meet`).toBe(true);
    }
    // An open folder's bar holds no tick box (its icon slot is the same as in view mode).
    await expect(node(page, f.id('f')).locator(':scope > .folder-header [data-tick-box]')).toHaveCount(0);
    expect(errors).toEqual([]);
  });
});
