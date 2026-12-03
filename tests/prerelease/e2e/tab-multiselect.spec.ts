import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, readDashboard, releaseEditLeases, seedDashboard } from '../helpers';
import type { Dashboard as WireDashboard, Item as WireItem } from '../../../frontend/src/lib/generated/wire';

// Ticking several TABS (Task 18), end to end in Chromium: tick two tabs (tick box and Ctrl-click),
// the bar says "2 ticked: 2 tabs" with only the tabs' actions, Move or copy to… another dashboard
// moves them to the end of its tab row (saved on both), the source loses them, and Undo puts both
// back with the tabs ticked again. Every result is checked in the SAVED document.

let seq = 0;
const made: string[] = [];

// The wire form (data rework §4.1), seeded through seedDashboard: a tile placed by its corner on the 48-column
// grid, given in 3.1's 24-column cells (doubled).
const tile = (id: string, name: string, x: number, y: number): WireItem => ({
  id, kind: 'link', name, icon: 'mdi:lan', size: 'medium', placement: { x: 2 * x, y: 2 * y },
  link: { url: `https://${name.toLowerCase()}.example.lan/`, openMode: 'newtab', statusCheck: false }
});

/** Seed one dashboard with these tabs (the wire form) and return its path, id maker, name and id. */
async function importDash(page: Page, context: BrowserContext, label: string, tabs: (id: (s: string) => string) => { key: string; name: string; children: WireItem[] }[],
  extra: Partial<WireDashboard> = {}) {
  const p = `tsel${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const name = `${label} ${p}`;
  const d = await seedDashboard(page, context, name, `/${p}`,
    tabs(id).map((t) => ({ id: id(t.key), name: t.name, stopsStatusChecks: false, items: t.children })), extra);
  made.push(d.id);
  return { path: d.path, id, name, dashId: d.id };
}

// Cleanup is checked, never silent: a leftover dashboard changes later specs' navbar.
test.afterEach(async ({ page, context }) => {
  await releaseEditLeases(page);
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

const tabEl = (page: Page, id: string) => page.locator(`[data-tab-button="${id}"]`);
const tabTick = (page: Page, id: string) => tabEl(page, id).locator('xpath=..').locator(':scope > [data-tick-box]');
const selectionBar = (page: Page) => page.getByRole('toolbar', { name: 'Ticked items' });
const editBar = (page: Page) => page.getByRole('toolbar', { name: 'Editing' });
const toastWith = (page: Page, text: string | RegExp) => page.locator('.toast').filter({ hasText: text });

async function savedTabIds(page: Page, dashId: string): Promise<string[]> {
  const r = await page.request.get('/api/config');
  expect(r.status()).toBe(200);
  const d = (await r.json()).dashboards.find((x: { id: string }) => x.id === dashId);
  expect(d, 'the dashboard is saved').toBeTruthy();
  return (d.tabs as { id: string }[]).map((t) => t.id);
}

test('tick two tabs, Move or copy to… another dashboard: they go to the end of its tabs, the source loses them; Undo brings them back ticked', async ({ page, context }) => {
  // Both dashboards have their own settings, which a move of tabs and its Undo never change.
  const labSettings = { statusCheckIntervalMinutes: 5, animatedFolderBackgrounds: true };
  const homeSettings = { statusChecksEnabled: false, editIdleTimeoutMinutes: 30 };
  const lab = await importDash(page, context, 'Lab', (id) => [{ key: 'lm', name: 'LabMain', children: [tile(id('l1'), 'Lima', 0, 0)] }],
    { settings: labSettings });
  const home = await importDash(page, context, 'Home', (id) => [
    { key: 'ta', name: 'Apples', children: [tile(id('a'), 'Alpha', 0, 0)] },
    { key: 'tb', name: 'Berries', children: [tile(id('b'), 'Bravo', 0, 0)] },
    { key: 'tc', name: 'Cherries', children: [tile(id('c'), 'Charlie', 0, 0), tile(id('d'), 'Delta', 2, 0)] }
  ], { settings: homeSettings });
  const errors: string[] = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.goto(home.path);
  await expect(tabEl(page, home.id('ta'))).toBeVisible();
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(editBar(page)).toBeVisible();

  // 1. Tick Berries with its tick box (shown on hover), then Ctrl-click Cherries: it ticks without switching.
  await tabEl(page, home.id('tb')).hover();
  // The same 24 px tick box as tiles and folders, inside the tab and clear of its name (3.2 polish, I2).
  const tbx = (await tabTick(page, home.id('tb')).boundingBox())!;
  const tabBox = (await tabEl(page, home.id('tb')).boundingBox())!;
  const nameBox = (await tabEl(page, home.id('tb')).locator('.tab-name').boundingBox())!;
  expect([tbx.width, tbx.height], 'the tab\'s tick box is 24 x 24').toEqual([24, 24]);
  expect(tbx.x >= tabBox.x - 0.5 && tbx.x + tbx.width <= tabBox.x + tabBox.width + 0.5, 'the tab\'s tick box is inside the tab').toBe(true);
  expect(tbx.x + tbx.width, 'the tab\'s tick box ends before the name').toBeLessThanOrEqual(nameBox.x + 0.5);
  await tabTick(page, home.id('tb')).click();
  await expect(tabTick(page, home.id('tb'))).toHaveAttribute('aria-checked', 'true');
  await tabEl(page, home.id('tc')).click({ modifiers: ['ControlOrMeta'] });
  await expect(tabTick(page, home.id('tc'))).toHaveAttribute('aria-checked', 'true');
  await expect(tabEl(page, home.id('ta'))).toHaveAttribute('aria-selected', 'true');
  const bar = selectionBar(page);
  await expect(bar).toContainText('2 ticked: 2 tabs');
  // Only the tabs' actions: no Cut, Copy, Paste, Make a folder, Size or Status checks.
  await expect(bar.locator('[data-action]')).toHaveText([/Select all tabs/, /Move or copy to…/, /Duplicate/, /Delete 2 tabs/]);

  // 2. Move or copy to… → Lab (a dashboard row) → Move.
  await bar.getByRole('button', { name: 'Move or copy to…' }).click();
  const dlg = page.getByRole('dialog', { name: 'Move or copy' });
  await expect(dlg).toBeVisible();
  await expect(dlg.locator('[role="treeitem"][id^="mc-t:"]')).toHaveCount(0); // dashboards only
  const moved = page.waitForResponse((r) => r.request().method() === 'POST' && /\/api\/dashboards\/transfer$/.test(r.url()));
  await dlg.getByRole('treeitem', { name: new RegExp(lab.name) }).click();
  await dlg.getByRole('button', { name: 'Move', exact: true }).click();
  const resp = await moved;
  expect(resp.status(), await resp.text()).toBe(200);
  expect(resp.request().postDataJSON()).toMatchObject({ mode: 'move', tabIds: [home.id('tb'), home.id('tc')] });
  await expect(dlg).toBeHidden();
  const ok = toastWith(page, `Moved the 2 tabs to "${lab.name}" (at the end of its tabs) and saved both dashboards.`).last();
  await expect(ok).toBeVisible();
  await expect(tabEl(page, home.id('tb'))).toHaveCount(0);
  await expect(tabEl(page, home.id('tc'))).toHaveCount(0);
  expect(await savedTabIds(page, home.dashId)).toEqual([home.id('ta')]);
  expect(await savedTabIds(page, lab.dashId)).toEqual([lab.id('lm'), home.id('tb'), home.id('tc')]);

  // 3. Undo (the message's): both dashboards go back, the two tabs ticked again here.
  const undone = page.waitForResponse((r) => /\/api\/dashboards\/transfer\/undo$/.test(r.url()));
  await ok.getByRole('button', { name: 'Undo' }).click();
  expect((await undone).status()).toBe(200);
  await expect(toastWith(page, `Moved the 2 tabs back from "${lab.name}"`)).toBeVisible();
  await expect(tabEl(page, home.id('tb'))).toBeVisible();
  await expect(tabTick(page, home.id('tc'))).toHaveAttribute('aria-checked', 'true');
  await expect(selectionBar(page)).toContainText('2 ticked: 2 tabs');
  expect(await savedTabIds(page, home.dashId)).toEqual([home.id('ta'), home.id('tb'), home.id('tc')]);
  expect(await savedTabIds(page, lab.dashId)).toEqual([lab.id('lm')]);
  expect((await readDashboard(page, home.dashId)).settings, 'Home keeps its own settings').toEqual(homeSettings);
  expect((await readDashboard(page, lab.dashId)).settings, 'Lab keeps its own settings').toEqual(labSettings);

  // 4. Delete 2 tabs: the confirm names them and counts what is on them; Escape there changes nothing.
  await selectionBar(page).getByRole('button', { name: 'Delete 2 tabs' }).click();
  const ask = page.getByRole('alertdialog').or(page.getByRole('dialog', { name: /^Delete / }));
  await expect(ask).toContainText('"Berries", "Cherries": 2 tabs, with 3 tiles.');
  await ask.getByRole('button', { name: 'Cancel' }).click();
  await expect(tabEl(page, home.id('tb'))).toBeVisible();
  expect(errors).toEqual([]);
  await releaseEditLeases(page);
});

test('Task 21: every tab ticked, Delete is dimmed (the one disabled look) and does nothing; one ticked tab\'s bar leads with Edit and Select all', async ({ page, context }) => {
  const home = await importDash(page, context, 'Dim', (id) => [
    { key: 'ta', name: 'Apples', children: [tile(id('a'), 'Alpha', 0, 0)] },
    { key: 'tb', name: 'Berries', children: [tile(id('b'), 'Bravo', 0, 0)] }
  ]);
  await page.goto(home.path);
  await expect(tabEl(page, home.id('ta'))).toBeVisible();
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(editBar(page)).toBeVisible();

  // One tab ticked: Edit, Select everything on <tab>, then the tabs' actions (no Select: it is ticked).
  await tabEl(page, home.id('tb')).click({ modifiers: ['ControlOrMeta'] });
  const bar = selectionBar(page);
  await expect(bar.locator('[data-action]')).toHaveText([/Edit/, /Select everything on Berries/, /Select all tabs/, /Move or copy to…/, /Duplicate/, /Delete/]);

  // Select all tabs ticks every tab, and then isn't offered.
  await bar.getByRole('button', { name: 'Select all tabs' }).click();
  await expect(tabTick(page, home.id('ta'))).toHaveAttribute('aria-checked', 'true');
  await expect(bar.getByRole('button', { name: 'Select all tabs' })).toHaveCount(0);

  // Every tab ticked: Delete can't be used and looks it.
  await expect(bar).toContainText('2 ticked: 2 tabs');
  const del = bar.getByRole('button', { name: 'Delete 2 tabs' });
  await expect(del).toHaveAttribute('aria-disabled', 'true');
  const look = (b: typeof del) => b.evaluate((el) => {
    const cs = getComputedStyle(el as HTMLElement);
    return { bg: cs.backgroundColor, cursor: cs.cursor, opacity: cs.opacity };
  });
  // Read the drawn colours, not a colour on its way: no transitions.
  await page.addStyleTag({ content: '*, *::before, *::after { transition: none !important; }' });
  const off = await look(del);
  expect(off.cursor).toBe('not-allowed');
  const root = await page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue('--bg-primary').trim());
  const other = await look(bar.getByRole('button', { name: 'Duplicate' }));
  // Not the solid danger fill: dimmed like the bar's other off buttons would be (never the red).
  const danger = await page.evaluate(() => {
    const t = document.createElement('i');
    t.style.background = 'var(--danger-solid)';
    document.body.appendChild(t);
    const c = getComputedStyle(t).backgroundColor;
    t.remove();
    return c;
  });
  expect(off.bg, 'a disabled Delete is not the live red fill').not.toBe(danger);
  expect(other.bg, 'an enabled button keeps its page-coloured fill').not.toBe(off.bg);
  void root;
  await del.hover();
  expect(await look(del)).toEqual(off);
  await del.click({ force: true }); // an off button does nothing when clicked
  await expect(tabEl(page, home.id('tb'))).toBeVisible();
  await releaseEditLeases(page);
});

// Task 130 (N5 ruling): opening a menu never unticks anything. A menu on an unticked tab while other tabs are ticked
// has a section for that tab and one for the ticked tabs, each naming its target.
test('a menu on an unticked tab keeps the ticked tabs; its own Delete deletes just it, the ticked section acts only on them', async ({ page, context }) => {
  const home = await importDash(page, context, 'Home', (id) => [
    { key: 'ta', name: 'Apples', children: [tile(id('a'), 'Alpha', 0, 0)] },
    { key: 'tb', name: 'Berries', children: [tile(id('b'), 'Bravo', 0, 0)] },
    { key: 'tc', name: 'Cherries', children: [tile(id('c'), 'Charlie', 0, 0)] }
  ]);
  const errors: string[] = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.goto(home.path);
  await expect(tabEl(page, home.id('ta'))).toBeVisible();
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(editBar(page)).toBeVisible();
  await tabEl(page, home.id('tb')).click({ modifiers: ['ControlOrMeta'] });
  await expect(tabTick(page, home.id('tb'))).toHaveAttribute('aria-checked', 'true');

  await tabEl(page, home.id('tc')).click({ button: 'right' });
  const menu = page.getByRole('menu');
  await expect(tabTick(page, home.id('tb'))).toHaveAttribute('aria-checked', 'true');
  const own = menu.getByRole('group', { name: '"Cherries"' });
  const group = menu.getByRole('group', { name: 'The 1 ticked: 1 tab' });
  await expect(own.getByRole('menuitem')).toHaveText(['Edit Cherries…', 'Tick Cherries', 'Delete Cherries']);
  await expect(group.getByRole('menuitem', { name: 'Delete the 1 ticked tab' })).toBeVisible();

  // Delete Cherries from its own section: only Cherries goes; Berries stays ticked.
  await own.getByRole('menuitem', { name: 'Delete Cherries' }).click();
  const ask = page.getByRole('alertdialog').or(page.getByRole('dialog', { name: /^Delete / }));
  await ask.getByRole('button', { name: /^Delete/ }).click();
  await expect(tabEl(page, home.id('tc'))).toHaveCount(0);
  await expect(tabEl(page, home.id('ta'))).toBeVisible();
  await expect(tabTick(page, home.id('tb'))).toHaveAttribute('aria-checked', 'true');
  await expect(selectionBar(page).locator('[data-ticked-count]')).toHaveText('1 ticked: 1 tab');

  // The ticked section's Delete: only Berries goes, never Apples (the tab clicked).
  await tabEl(page, home.id('ta')).click({ button: 'right' });
  await menu.getByRole('group', { name: 'The 1 ticked: 1 tab' }).getByRole('menuitem', { name: 'Delete the 1 ticked tab' }).click();
  await ask.getByRole('button', { name: /^Delete/ }).click();
  await expect(tabEl(page, home.id('tb'))).toHaveCount(0);
  await expect(tabEl(page, home.id('ta'))).toBeVisible();
  expect(errors).toEqual([]);
  await releaseEditLeases(page);
});
