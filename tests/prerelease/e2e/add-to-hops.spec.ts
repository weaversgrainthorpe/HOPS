import { test, expect, type Page, type BrowserContext } from './fixtures';
import type { Locator } from '@playwright/test';
import { getCsrfToken, signInDialog, openSettings, setSetting, putSettingBack, closeContext, readDashboard, seedDashboard } from '../helpers';
import type { Tab as WireTab } from '../../../frontend/src/lib/generated/wire';

// "Add to HOPS": the bookmarklet on Settings › Dashboards, and the /add page it opens. The query
// parameters only prefill; nothing is created until a signed-in user clicks Add.

const madeIds: string[] = [];

test.afterEach(async ({ page, context }) => {
  for (const id of madeIds.splice(0)) {
    const cfg = await (await page.request.get('/api/config')).json();
    const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
    if (rev === undefined) continue;
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
      headers: { 'X-CSRF-Token': await getCsrfToken(context) }
    });
    expect(r.ok(), `cleanup ${id}: ${r.status()}`).toBeTruthy();
  }
});

/** A dashboard with two tabs; the second holds a folder (the wire form, through seedDashboard). */
async function importDash(page: Page, context: BrowserContext) {
  const p = `addh${Date.now().toString(36)}`;
  const name = `AddTo ${p}`;
  const tabs: WireTab[] = [
    { stopsStatusChecks: false, id: `${p}-t1`, name: 'Main', items: [{
      id: `${p}-x`, kind: 'link', name: 'Existing', icon: 'mdi:server', size: 'medium', placement: { x: 0, y: 0 },
      link: { statusCheck: false, url: 'http://x.addh.test/' }
    }] },
    { stopsStatusChecks: false, id: `${p}-t2`, name: 'Second', items: [{
      id: `${p}-f`, kind: 'folder', name: 'Media', size: 'medium', placement: { x: 0, y: 0, w: 12, h: 12 },
      folder: { stopsStatusChecks: false, open: true, showTitle: true, contentSize: 'medium', items: [] }
    }] }
  ];
  const d = await seedDashboard(page, context, name, `/${p}`, tabs);
  madeIds.push(d.id);
  return { id: d.id, name, path: d.path, t1: `${p}-t1`, t2: `${p}-t2`, folder: `${p}-f` };
}

/** The dashboard as stored (the wire form). */
async function storedDash(page: Page, id: string) {
  return readDashboard(page, id);
}

const addForm = (page: Page) => page.getByRole('form', { name: 'Add to HOPS' });

// Task 74: where the tile goes is the shared destination tree (dashboards › tabs › folders).
const treeRow = (f: Locator, label: string) =>
  f.getByRole('tree').locator('li[role=treeitem]').filter({ has: f.page().locator('span.name', { hasText: new RegExp(`^\\s*${label.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}(\\s*\\(this dashboard\\))?\\s*$`) }) });
async function expand(row: Locator) {
  // A dashboard row can't be chosen (aria-disabled), so Playwright won't click inside it: the arrow key opens it.
  if ((await row.getAttribute('aria-expanded')) !== 'true') {
    await row.focus();
    await row.press('ArrowRight');
    await expect(row).toHaveAttribute('aria-expanded', 'true');
  }
}
/** Chooses a tab (and a folder in it) on a dashboard. */
async function choose(f: Locator, dash: string, tab: string, folder?: string) {
  await expand(treeRow(f, dash));
  if (!folder) return treeRow(f, tab).locator('span.name').click();
  await expand(treeRow(f, tab));
  await treeRow(f, folder).locator('span.name').click();
}
/** The chosen place's row. */
const chosenRow = (f: Locator) => f.getByRole('tree').locator('li[role=treeitem][aria-selected=true]');
const addUrl = (o: Record<string, string>) => `/add?${new URLSearchParams(o).toString()}`;

test('signed out: /add asks to sign in first, then shows the prefilled form', async ({ browser, page: admin }) => {
  // api/boundaries.spec exhausts the per-IP sign-in limit on purpose; raise it for this test only.
  const before = await setSetting(admin, 'auth.login_rate_limit_per_min', '1000');
  const ctx = await browser.newContext({
    baseURL: test.info().project.use.baseURL, serviceWorkers: 'block', storageState: { cookies: [], origins: [] }
  });
  const page = await ctx.newPage();
  try {
    await page.goto(addUrl({ url: 'https://grafana.addh.test/d/abc', name: 'Grafana <b>Boards</b>', icon: 'https://grafana.addh.test/fav.png' }));
    await signInDialog(page);
    const f = addForm(page);
    await expect(f).toBeVisible();
    await expect(f.getByLabel('Name', { exact: true })).toHaveValue('Grafana <b>Boards</b>'); // text, never HTML
    await expect(f.getByLabel('Address', { exact: true })).toHaveValue('https://grafana.addh.test/d/abc');
    // The tile dialog's icon field. A .test name can't be looked up: said, and the bookmark's page icon is
    // never linked to (only the lookup fetches it), so the icon is the default one.
    await expect(f.getByTestId('add-lookup')).toHaveText(/^Couldn't look up this address: .+\. Choose a name and icon yourself\.$/);
    await expect(f.getByTestId('icon-summary-text')).toHaveText('Default icon');
  } finally {
    await closeContext(ctx);
    await putSettingBack(admin, before);
  }
});

test('Add puts the tile on the chosen dashboard, tab and folder; then Open the dashboard', async ({ page, context }) => {
  const d = await importDash(page, context);
  await page.goto(addUrl({ url: 'https://tool.addh.test/', name: 'My Tool' }));
  const f = addForm(page);
  await choose(f, d.name, 'Second');
  await expect(chosenRow(f)).toContainText('Second');
  await f.getByRole('button', { name: 'Add' }).click();
  await expect(page.getByText(`Added "My Tool" to "${d.name}".`)).toBeVisible();
  let stored = await storedDash(page, d.id);
  const t2 = stored.tabs.find((t) => t.id === d.t2)!;
  const tile = t2.items.find((n) => n.name === 'My Tool')!;
  expect(tile).toMatchObject({ kind: 'link', link: { url: 'https://tool.addh.test/' } });
  expect(tile.placement).toBeTruthy();
  // First free spot: not on top of the folder at 0,0 (12 x 12).
  expect(tile.placement!.x >= 12 || tile.placement!.y >= 12).toBe(true);

  // The browser remembers where it last added; into the folder this time.
  await page.goto(addUrl({ url: 'https://tool2.addh.test/', name: 'In Folder' }));
  await expect(chosenRow(f)).toContainText('Second');
  await choose(f, d.name, 'Second', 'Media');
  await f.getByRole('button', { name: 'Add' }).click();
  await expect(page.getByText(/Added "In Folder"/)).toBeVisible();
  stored = await storedDash(page, d.id);
  const folder = stored.tabs.find((t) => t.id === d.t2)!.items.find((n) => n.id === d.folder)!;
  expect(folder.folder!.items!.map((n) => n.name)).toEqual(['In Folder']);

  await page.getByRole('link', { name: 'Open the dashboard' }).click();
  await expect(page).toHaveURL(new RegExp(`${d.path}$`));
});

test('a javascript: or data: address is refused, visibly, and Add creates nothing', async ({ page, context }) => {
  const d = await importDash(page, context);
  for (const bad of ['javascript:alert(document.cookie)', 'data:text/html,<script>alert(1)</script>']) {
    const before = await storedDash(page, d.id);
    await page.goto(addUrl({ url: bad, name: 'Evil' }));
    const f = addForm(page);
    await expect(page.getByRole('alert', { name: 'Problems with the page details' })).toContainText("The page address can't be used");
    await expect(f.getByLabel('Address', { exact: true })).toHaveValue('');
    await choose(f, d.name, 'Main');
    await f.getByRole('button', { name: 'Add' }).click();
    // Task 74: the tile dialog's check and words, at the Address field.
    await expect(f.locator('#add-url-error')).toContainText('Enter an address');
    expect((await storedDash(page, d.id)).revision).toBe(before.revision);
    // Typed into the Address by hand: refused at the field with the tile dialog's words, nothing stored.
    await f.getByLabel('Address', { exact: true }).fill(bad);
    await f.getByRole('button', { name: 'Add' }).click();
    await expect(f.locator('#add-url-error')).toContainText('Enter a valid address');
    expect((await storedDash(page, d.id)).revision).toBe(before.revision);
  }
});

test('opening /add creates nothing until Add is clicked', async ({ page, context }) => {
  const d = await importDash(page, context);
  const before = JSON.stringify(await (await page.request.get('/api/config')).json());
  const writes: string[] = [];
  const lookups: string[] = [];
  page.on('request', (r) => {
    if (r.method() === 'GET') return;
    // The address lookup (the tile dialog's: a read of the page, nothing stored) is not a write.
    if (new URL(r.url()).pathname === '/api/lookup') lookups.push(r.url());
    else writes.push(`${r.method()} ${r.url()}`);
  });
  await page.goto(addUrl({ url: 'https://idle.addh.test/', name: 'Zqx Unclicked' }));
  await expect(addForm(page)).toBeVisible();
  await choose(addForm(page), d.name, 'Main');
  await expect(addForm(page).getByTestId('add-lookup')).toHaveText(/^Couldn't look up this address: /);
  await page.waitForTimeout(500);
  expect(writes).toEqual([]);
  expect(lookups.length).toBe(1);
  expect(JSON.stringify(await (await page.request.get('/api/config')).json())).toBe(before);
  await page.getByRole('button', { name: 'Cancel' }).click();
  expect(JSON.stringify(await (await page.request.get('/api/config')).json())).not.toContain('Zqx Unclicked');
});

test('Settings › Dashboards › Add to HOPS bookmark shows the draggable bookmark', async ({ page, baseURL }) => {
  await openSettings(page);
  await page.getByRole('link', { name: 'Add to HOPS bookmark' }).first().click();
  await expect(page).toHaveURL(/\/settings\/dashboards\/add-to-hops$/);
  const link = page.getByRole('link', { name: 'Add to HOPS', exact: true });
  await expect(link).toBeVisible();
  await expect(link).toHaveAttribute('draggable', 'true');
  const href = (await link.getAttribute('href')) ?? '';
  expect(href.startsWith('javascript:')).toBe(true);
  expect(href).toContain(`${new URL(baseURL!).origin}/add?url=`);
  // The code is in a fold, closed at first; Copy works without opening it; open, it is shown in full.
  await expect(page.locator('[data-bookmark-code]')).toBeHidden();
  await expect(page.getByRole('button', { name: /^Copy/ }).first()).toBeVisible();
  await page.getByText('Show the code', { exact: true }).click();
  await expect(page.locator('[data-bookmark-code]')).toBeVisible();
  await expect(page.locator('[data-bookmark-code]')).toHaveText(href);
  await expect(page.getByText(/Some sites block bookmarks like this one/)).toBeVisible();
  await expect(page.getByText(/For desktop browsers/)).toBeVisible();
});

// ---------------------------------------------------------------- the dashboard you came from

/** The bookmark clicked on a HOPS page: HOPS opens /add in place (in-app, keeping an edit). */
async function bookmarkOnHops(page: Page, o: Record<string, string>) {
  await page.evaluate((u) => (window as unknown as { hopsAdd: (u: string) => void }).hopsAdd(u), new URL(addUrl(o), page.url()).href);
  await expect(page).toHaveURL(/\/add\?/);
  await expect(addForm(page)).toBeVisible();
}

// Task 123: a bookmark made for ANOTHER HOPS install (dev and prod) always goes to that HOPS, in a new tab,
// never redirected into the HOPS whose page it is clicked on. The other HOPS is a local stub: no network.
test('the bookmark made for another HOPS, clicked on this HOPS: opens that HOPS in a new tab; this page stays', async ({ page, context }) => {
  const other = 'http://other-hops.invalid:8080';
  await context.route(`${other}/**`, (route) => route.fulfill({ status: 200, contentType: 'text/html', body: '<title>Other HOPS</title>' }));
  await page.goto('/settings/dashboards');
  // HOPS hands itself the bookmark once the page has started (window.hopsAdd).
  await page.waitForFunction(() => typeof (window as unknown as { hopsAdd?: unknown }).hopsAdd === 'function');
  const before = page.url();
  const opened = context.waitForEvent('page');
  await page.evaluate((u) => (window as unknown as { hopsAdd: (u: string) => void }).hopsAdd(u), `${other}/add?url=${encodeURIComponent('http://svc.lan/')}&name=svc`);
  const tab = await opened;
  await tab.waitForLoadState();
  expect(new URL(tab.url()).origin).toBe(other);
  expect(new URL(tab.url()).pathname).toBe('/add');
  expect(page.url()).toBe(before);
  await tab.close();
});

async function openEditing(page: Page, path: string, tab: string) {
  await page.goto(path);
  await page.getByRole('tab', { name: tab }).click();
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
}

test('while editing: /add proposes that dashboard and tab, adds INTO the draft (undoable, nothing PUT), and Cancel returns to the editor', async ({ page, context }) => {
  const d = await importDash(page, context);
  await openEditing(page, d.path, 'Second');
  const rev = (await storedDash(page, d.id)).revision;
  const puts: string[] = [];
  page.on('request', (r) => { if (r.method() === 'PUT') puts.push(r.url()); });

  // Cancel goes back to the dashboard, still editing — never "/".
  await bookmarkOnHops(page, { url: 'https://cancel.addh.test/', name: 'Zqx Cancelled' });
  await page.getByRole('button', { name: 'Cancel' }).click();
  await expect(page).toHaveURL(new RegExp(`${d.path}$`));
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();

  await bookmarkOnHops(page, { url: 'https://showcase.addh.test/', name: 'Showcase Tool' });
  const f = addForm(page);
  await expect(chosenRow(f)).toContainText('Second');
  await expect(f.locator('#add-where-hint')).toContainText(d.name);
  await expect(page.getByTestId('add-target')).toHaveText(`Adding to ${d.name}`);
  await expect(page.getByText(`Adds to "${d.name}", which you are editing. Click Save there to keep it.`)).toBeVisible();
  await f.getByRole('button', { name: 'Add' }).click();

  // Back in the editor on that dashboard and tab, the tile part of the unsaved changes.
  await expect(page).toHaveURL(new RegExp(`${d.path}$`));
  const bar = page.getByRole('toolbar', { name: 'Editing' });
  await expect(bar).toBeVisible();
  // The bar's selection announcer (Task 130) is a status too, so the one that says Unsaved changes.
  await expect(bar.getByRole('status').filter({ hasText: 'Unsaved changes' })).toBeVisible();
  await expect(page.getByText('Showcase Tool', { exact: true })).toBeVisible();
  // Shown where it landed, as a tile added in the editor is (tenet 12): in view, its tick box focused, marked briefly.
  const added = page.locator('.tab-canvas [data-node-id]', { hasText: 'Showcase Tool' }).first();
  await expect(added).toHaveAttribute('data-copy-hit', /pulse|still/);
  await expect(added).toBeInViewport({ ratio: 1 });
  await expect(added.locator(':scope > [data-tick-box]')).toBeFocused();
  expect(puts).toEqual([]);
  expect((await storedDash(page, d.id)).revision).toBe(rev);

  // Undo removes it, like any edit.
  await bar.getByRole('button', { name: /Undo/ }).click();
  await expect(page.getByText('Showcase Tool', { exact: true })).toHaveCount(0);
  // No status in the bar says anything (no Unsaved changes, nothing busy); the selection announcer is silent.
  await expect(bar.getByRole('status').filter({ hasText: /\S/ })).toHaveCount(0);
  expect(puts).toEqual([]);
  expect(JSON.stringify(await storedDash(page, d.id))).not.toContain('Showcase Tool');
});

test('not editing: /add proposes the dashboard last viewed in this browser', async ({ page, context }) => {
  const d = await importDash(page, context);
  // Another dashboard was the last add target (any id; a missing one is skipped); the viewed one wins.
  await page.goto(d.path);
  await page.evaluate(() => localStorage.setItem('hops.addToHops.last', JSON.stringify({ dashboardId: 'sample-3-2' })));
  await page.getByRole('tab', { name: 'Second' }).click();
  await page.goto(addUrl({ url: 'https://viewed.addh.test/', name: 'Viewed' }));
  const f = addForm(page);
  await expect(chosenRow(f)).toContainText('Second');
  await expect(f.locator('#add-where-hint')).toContainText(d.name);
  await expect(page.getByTestId('add-target')).toHaveText(`Adding to ${d.name}`);
  await expect(page.getByText(/which you are editing/)).toHaveCount(0);
});

test('opened by the bookmark in a new tab (no history): Cancel closes it or says you can', async ({ context }) => {
  const p = await context.newPage();
  await p.goto(addUrl({ url: 'https://newtab.addh.test/', name: 'New Tab' }));
  await expect(addForm(p)).toBeVisible();
  await p.getByRole('button', { name: 'Cancel' }).click();
  // Either the browser let the page close itself, or it says so — never off to another dashboard.
  await expect.poll(async () => p.isClosed() || (await p.getByText('You can close this tab.').isVisible())).toBe(true);
  if (!p.isClosed()) {
    await expect(p).toHaveURL(/\/add\?/);
    await p.close();
  }
});

// ---------------------------------------------------------------- an edit open in ANOTHER tab
// Two pages in one context share BroadcastChannel, like two tabs of one browser.

const bar = (p: Page) => p.getByRole('toolbar', { name: 'Editing' });

/** A change in the editor: a tile added through the toolbar's Add tile (an undoable draft edit). */
async function addTileInEditor(p: Page, name: string) {
  await bar(p).getByRole('button', { name: 'Add tile' }).click();
  const dlg = p.getByRole('dialog', { name: 'New tile' });
  await dlg.locator('input#name').fill(name);
  await dlg.locator('input#url').fill(`https://${name.toLowerCase().replace(/\W+/g, '')}.addh.invalid/`);
  await dlg.getByRole('button', { name: 'Create' }).click();
  await expect(p.getByText(name, { exact: true })).toBeVisible();
}

const tilesNamed = (dash: { tabs: unknown[] }, name: string) => JSON.stringify(dash.tabs).split(`"name":"${name}"`).length - 1;

test('an edit with unsaved changes in another tab: told up front; Add hands the tile to that draft (undoable, nothing saved)', async ({ page, context }) => {
  const d = await importDash(page, context);
  await openEditing(page, d.path, 'Main');
  await addTileInEditor(page, 'Mine First');
  const rev = (await storedDash(page, d.id)).revision;
  const puts: string[] = [];
  page.on('request', (r) => { if (r.method() === 'PUT') puts.push(r.url()); });
  const b = await context.newPage();
  b.on('request', (r) => { if (r.method() === 'PUT') puts.push(r.url()); });
  try {
    await b.goto(addUrl({ url: 'https://grafana.addh.test/', name: 'Grafana' }));
    const f = addForm(b);
    await choose(f, d.name, 'Main');
    // Before any input: the note says where the tile will go.
    await expect(b.getByTestId('presence-note')).toHaveText(`"${d.name}" is open for editing in another tab — the tile will be added to that edit.`);
    await expect(b.getByTestId('add-lookup')).toHaveText(/^Couldn't look up this address: .+\. Choose a name and icon yourself\.$/); // never silent
    await f.getByRole('button', { name: 'Add' }).click();
    await expect(b.getByText(`Added to your edit of "${d.name}" in your other tab. You can close this tab.`)).toBeVisible();

    // In A: part of the draft, toasted, unsaved; Undo removes it (and only it); nothing was saved.
    await expect(page.getByText('Added "Grafana" from Add to HOPS — save to keep it.')).toBeVisible();
    await expect(page.getByText('Grafana', { exact: true })).toBeVisible();
    // Shown where it landed, as a tile added in this tab is (tenet 12): in view, its tick box focused, marked briefly.
    const handed = page.locator('.tab-canvas [data-node-id]', { hasText: 'Grafana' }).first();
    await expect(handed).toHaveAttribute('data-copy-hit', /pulse|still/);
    await expect(handed).toBeInViewport({ ratio: 1 });
    await expect(handed.locator(':scope > [data-tick-box]')).toBeFocused();
    await expect(bar(page).getByRole('status').filter({ hasText: 'Unsaved changes' })).toBeVisible();
    await bar(page).getByRole('button', { name: /Undo/ }).click();
    await expect(page.getByText('Grafana', { exact: true })).toHaveCount(0);
    await expect(page.getByText('Mine First', { exact: true })).toBeVisible();
    await expect(bar(page).getByRole('status').filter({ hasText: 'Unsaved changes' })).toBeVisible();
    expect(puts).toEqual([]);
    expect((await storedDash(page, d.id)).revision).toBe(rev);
  } finally {
    await b.close();
  }
});

test('a clean edit in another tab: Add saves directly; that tab follows the new revision and its next Save does not conflict', async ({ page, context }) => {
  const d = await importDash(page, context);
  await openEditing(page, d.path, 'Main');
  const rev = (await storedDash(page, d.id)).revision;
  const b = await context.newPage();
  try {
    await b.goto(addUrl({ url: 'https://direct.addh.test/', name: 'Direct One' }));
    const f = addForm(b);
    await choose(f, d.name, 'Main');
    await expect(b.getByTestId('presence-note')).toHaveText(`"${d.name}" is open for editing in another tab with no unsaved changes — the tile will be saved and that tab updated.`);
    await f.getByRole('button', { name: 'Add' }).click();
    await expect(b.getByText(`Added "Direct One" to "${d.name}". The tab editing it was updated.`)).toBeVisible();
    expect((await storedDash(page, d.id)).revision).toBeGreaterThan(rev);

    // A follows (still editing, still clean), then a change of its own saves without a conflict.
    await expect(page.getByText('A tile was added from Add to HOPS', { exact: false })).toBeVisible();
    await expect(page.getByText('Direct One', { exact: true })).toBeVisible();
    await expect(bar(page)).toBeVisible();
    await addTileInEditor(page, 'After Follow');
    const saved = page.waitForResponse((r) => r.request().method() === 'PUT' && /\/api\/dashboards\//.test(r.url()));
    await bar(page).getByRole('button', { name: /Save/ }).click();
    expect((await saved).status()).toBe(200);
    const stored = await storedDash(page, d.id);
    expect(tilesNamed(stored, 'Direct One')).toBe(1);
    expect(tilesNamed(stored, 'After Follow')).toBe(1);
  } finally {
    await b.close();
  }
});

test('the hand-off is not acknowledged: a visible failure with Copy / Retry; the retry adds nothing twice', async ({ page, context }) => {
  const d = await importDash(page, context);
  const a = await context.newPage();
  await openEditing(a, d.path, 'Main');
  await addTileInEditor(a, 'Mine First');
  // A takes the tile but its ACK is lost (the tab died or hung mid-flight, as far as /add can tell).
  await a.evaluate(() => {
    const w = window as unknown as { __post: typeof BroadcastChannel.prototype.postMessage };
    w.__post = BroadcastChannel.prototype.postMessage;
    BroadcastChannel.prototype.postMessage = function (m: { type?: string }) {
      if (m?.type !== 'added') w.__post.call(this, m);
    };
  });
  const b = await context.newPage();
  try {
    await b.goto(addUrl({ url: 'https://handoff.addh.test/', name: 'Zqx Handoff' }));
    const f = addForm(b);
    await choose(f, d.name, 'Main');
    await expect(b.getByTestId('presence-note')).toContainText('the tile will be added to that edit');
    await f.getByRole('button', { name: 'Add' }).click();
    await expect(f.locator('#add-error')).toContainText("didn't confirm it took the tile", { timeout: 6000 });
    await expect(f.getByRole('button', { name: 'Copy the details' })).toBeVisible();
    expect(JSON.stringify(await storedDash(page, d.id))).not.toContain('Zqx Handoff');

    // The ACKs work again; Retry re-sends the same idempotency id: ACKed, not added a second time.
    await a.evaluate(() => {
      BroadcastChannel.prototype.postMessage = (window as unknown as { __post: typeof BroadcastChannel.prototype.postMessage }).__post;
    });
    await f.getByRole('button', { name: 'Retry', exact: true }).click();
    await expect(b.getByText(`Added to your edit of "${d.name}" in your other tab. You can close this tab.`)).toBeVisible();
    await expect(a.getByText('Zqx Handoff', { exact: true })).toHaveCount(1);
    expect(JSON.stringify(await storedDash(page, d.id))).not.toContain('Zqx Handoff');

    // Saved from A: exactly one.
    const saved = a.waitForResponse((r) => r.request().method() === 'PUT' && /\/api\/dashboards\//.test(r.url()));
    await bar(a).getByRole('button', { name: /Save/ }).click();
    expect((await saved).status()).toBe(200);
    expect(tilesNamed(await storedDash(page, d.id), 'Zqx Handoff')).toBe(1);
  } finally {
    await b.close();
    await a.close();
  }
});

// Task 117: what was typed is kept, for this page, when the window narrows below 720 px (the "make this window
// wider" panel takes the form's place) and comes back when it widens.
test('narrowing the window below 720 px and widening it again keeps what was typed and where it goes', async ({ page, context }) => {
  const d = await importDash(page, context);
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto(addUrl({ url: 'https://first.example.lan/', name: 'First' }));
  const f = addForm(page);
  await choose(f, d.name, 'Second');
  await f.getByLabel('Name', { exact: true }).fill('Typed name');
  await f.getByLabel('Address', { exact: true }).fill('https://typed.invalid/');
  await f.getByLabel('Name', { exact: true }).focus();

  await page.setViewportSize({ width: 600, height: 800 });
  await expect(page.getByText('To add a page to HOPS, make this window at least 720 px wide.')).toBeVisible();
  await expect(f).toHaveCount(0);

  await page.setViewportSize({ width: 1280, height: 800 });
  await expect(f).toBeVisible();
  await expect(f.getByLabel('Name', { exact: true })).toHaveValue('Typed name');
  await expect(f.getByLabel('Address', { exact: true })).toHaveValue('https://typed.invalid/');
  await expect(chosenRow(f)).toContainText('Second');
});
