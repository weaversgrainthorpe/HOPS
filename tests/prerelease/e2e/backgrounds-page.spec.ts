import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, choosePicture, readDashboard, seedDashboard, uniquePng } from '../helpers';
import type { Background, Tab as WireTab } from '../../../frontend/src/lib/generated/wire';

// Settings › Backgrounds (Tasks 45, 46, 48), in a real browser: upload a background, see it listed, put it on a
// folder, see it listed under the background, its Locate goes there, Delete asks first and names the folder, and afterwards the
// folder shows what is behind it (a delete anyway clears each place: rework 3.4). Task 48: one toolbar (as Settings ›
// Icons), the list paged, the bigger background, and Edit… on a folder place saving straight to its dashboard. Since
// rework 3.4 built-ins and yours are one list ("Your backgrounds" is its Source Yours), and built-ins have Edit….

let made: { dashId?: string; pictureRef?: string } = {};

/** The one list of backgrounds; a row by its pointer. */
const list = (page: Page) => page.getByRole('list', { name: 'Backgrounds', exact: true });
const rowOf = (page: Page, ref: string) => list(page).locator(`:scope > li[data-picture-ref="${ref}"]`);
const rowNamed = (page: Page, name: string) => list(page).locator(':scope > li').filter({ has: page.getByRole('button', { name, exact: true }) });

/** Waits for the list's read that `change` starts (reads wait a moment after each change) and for it to be shown. */
async function listRead(page: Page, change: () => Promise<unknown>, want: (u: URL) => boolean) {
  const read = page.waitForResponse((r) => {
    const u = new URL(r.url());
    return u.pathname === '/api/backgrounds' && r.request().method() === 'GET' && want(u);
  });
  await change();
  await read;
  await expect(page.locator('ul.picture-rows.stale-data')).toHaveCount(0);
}
/** Your backgrounds, as the page's own section showed them: the one list's Source Yours. */
const showYours = (page: Page) =>
  listRead(page, () => page.getByLabel('Source', { exact: true }).selectOption('yours'), (u) => u.searchParams.get('source') === 'yours');
const searchFor = (page: Page, q: string) =>
  listRead(page, () => page.getByRole('searchbox', { name: 'Search', exact: true }).fill(q), (u) => u.searchParams.get('q') === q);

/** Seed a dashboard (the wire form, through seedDashboard) whose folder's background is `picture` (a pointer:
 *  a built-in's "preset:<file>" or one of yours, "yours:<id>"); `everywhere`: the dashboard and the tab use it too. */
async function importWithFolder(page: Page, context: BrowserContext, p: string, picture: string, everywhere = false) {
  const id = (s: string) => `${p}-${s}`;
  const name = `Home ${p}`;
  const tabs: WireTab[] = [{ stopsStatusChecks: false,
    id: id('tab'), name: 'Media',
    ...(everywhere ? { background: { kind: 'slideshow', images: [picture, 'preset:data-center.jpg'] } as Background } : {}),
    items: [{
      id: id('folder'), kind: 'folder', name: 'Services', size: 'medium', placement: { x: 0, y: 0, w: 16, h: 12 },
      folder: { stopsStatusChecks: false, open: true, shape: 'rounded', showTitle: true, contentSize: 'medium', background: { kind: 'picture', picture },
        items: [{ id: id('tile'), kind: 'link', name: 'Inside', icon: 'mdi:lan', size: 'medium', link: { statusCheck: false, url: 'https://inside.example.lan/', openMode: 'newtab' } }] }
    }]
  }];
  const d = await seedDashboard(page, context, name, `/${p}`, tabs, everywhere ? { background: { kind: 'picture', picture } } : {});
  made.dashId = d.id;
  return { path: d.path, name, folderId: id('folder'), dash: d.id };
}

test.afterEach(async ({ page, context }) => {
  const { dashId, pictureRef } = made;
  made = {};
  const csrf = { 'X-CSRF-Token': await getCsrfToken(context) };
  if (dashId) {
    const cfg = await (await page.request.get('/api/config')).json();
    const rev = cfg.dashboards.find((d: { id: string }) => d.id === dashId)?.revision;
    if (typeof rev === 'number') {
      const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(dashId)}?revision=${rev}`, { headers: csrf });
      expect(r.ok(), `cleanup: delete dashboard ${dashId}: ${r.status()}`).toBeTruthy();
    }
  }
  if (pictureRef) {
    const r = await page.request.delete(`/api/backgrounds/${encodeURIComponent(pictureRef)}?clear=1`, { headers: csrf });
    expect(r.ok(), `cleanup: delete background ${pictureRef}: ${r.status()} ${await r.text()}`).toBeTruthy();
  }
});

test('Settings › Backgrounds: upload, where used, Locate, Delete names the folder, then the folder shows what is behind it', async ({ page, context }) => {
  const p = `bgp${Date.now().toString(36)}`;
  const pictureName = `Background ${p}`;

  // Upload from the page (the same upload as the picker).
  await page.goto('/settings/backgrounds');
  await expect(page.getByRole('heading', { name: 'Backgrounds', level: 2, exact: true })).toBeVisible();
  await page.getByLabel('Choose backgrounds to upload').setInputFiles({ name: `${pictureName}.png`, mimeType: 'image/png', buffer: uniquePng() });
  await expect(page.getByText('Uploaded 1 background.')).toBeVisible();

  // Listed, not used yet (in Your backgrounds: Source Yours).
  await showYours(page);
  const row = rowNamed(page, pictureName);
  await expect(row).toHaveCount(1);
  await expect(row.locator('[data-used]')).toHaveText('not used');
  await expect(row).toContainText('1×1');
  made.pictureRef = (await row.getAttribute('data-picture-ref')) ?? undefined;
  expect(made.pictureRef).toMatch(/^yours:\d+$/);
  // Drawn from HOPS's own copy (the picture store's address).
  await expect(row.locator('.head img').first()).toHaveAttribute('src', /^\/pictures\/[0-9a-f]+\.png$/);

  // Used on a folder: the place is listed under the background, by name, with Locate (Task 46).
  const f = await importWithFolder(page, context, p, made.pictureRef!);
  await page.reload();
  await showYours(page);
  await expect(row.locator('[data-used]')).toHaveText('used by 1 folder');
  const place = row.getByRole('list', { name: `Where ${pictureName} is used` }).getByRole('listitem');
  await expect(place).toHaveCount(1);
  await expect(place.locator('.row-name')).toHaveText(`${f.name} › Media › Services`);

  // Locate opens the dashboard and marks the folder.
  await place.getByRole('button', { name: 'Locate' }).click();
  await expect(page).toHaveURL(new RegExp(`${f.path}$`));
  await expect(page.locator(`[data-node-id="${f.folderId}"]`)).toHaveAttribute('data-search-hit', /pulse|still/);

  // Delete asks first and names the folder.
  await page.goto('/settings/backgrounds');
  await showYours(page);
  await row.getByRole('button', { name: `Delete ${pictureName}` }).click();
  const dlg = page.getByRole('dialog', { name: `Delete "${pictureName}"?` });
  await expect(dlg).toBeVisible();
  await expect(dlg.getByRole('list', { name: 'Where it is used' })).toContainText(`${f.name} › Media › Services`);
  await expect(dlg).toContainText('A folder shows what is behind it.');
  await dlg.getByRole('button', { name: 'Delete anyway' }).click();
  await expect(dlg).toBeHidden();
  await expect(row).toHaveCount(0);
  made.pictureRef = undefined;

  // Afterwards (never quietly blank, never pointing at a picture that's gone): the delete cleared the folder's
  // background on the server, as the question said, and edit mode has no failed background to mark.
  expect((await readDashboard(page, f.dash)).tabs[0].items[0].folder?.background).toBeUndefined();
  await page.goto(f.path);
  const folder = page.locator(`[data-node-id="${f.folderId}"]`);
  await expect(folder).toBeVisible();
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
  await expect(folder.locator('[data-bg-failed]')).toHaveCount(0);
});

test('Settings › Backgrounds: one toolbar, the one list paged, a built-in listed with ?v=, Edit… but no Delete (ruling 3)', async ({ page }) => {
  await page.goto('/settings/backgrounds');
  // No chips: one Search, Source, Category and Sort by, as on Settings › Icons.
  await expect(page.getByRole('group', { name: 'Show backgrounds by category' })).toHaveCount(0);
  const bar = page.getByRole('group', { name: 'Find backgrounds' });
  await expect(bar.getByRole('combobox', { name: 'Category' })).toBeVisible();
  await expect(bar.getByRole('combobox', { name: 'Category' }).locator('optgroup[label="Categories"]')).toHaveCount(1);
  // Paged at 50 by the shared pager.
  await expect(list(page).locator(':scope > li')).toHaveCount(50);
  await expect(page.getByRole('navigation', { name: 'Backgrounds pages' })).toBeVisible();
  // One count (rulebook 47 as amended): "Found n of m" beside the search counts the one list; a short list has no
  // count line under it, and no pager.
  await searchFor(page, 'Dark server racks');
  await expect(bar.locator('[data-found]')).toHaveText(/^Found \d+ of [\d,]+$/);
  await expect(page.locator('[data-showing]')).toHaveCount(0);
  await expect(page.getByRole('navigation', { name: 'Backgrounds pages' })).toHaveCount(0);
  const grid = rowOf(page, 'preset:network-grid.jpg');
  await expect(grid).toHaveCount(1);
  await expect(grid.locator('.thumb img')).toHaveAttribute('src', /^\/presets\/network-grid\.jpg\?v=/);
  // A built-in has Edit… (rename, move: owner 2026-11-29, controller ruling 3), never Delete.
  await expect(grid.locator('.head').getByRole('button', { name: /^Edit/ })).toHaveCount(1);
  await expect(grid.locator('.head').getByRole('button', { name: /^Delete/ })).toHaveCount(0);
  // The bigger background: about 320 px wide, with its pixel and file size; Escape closes it. (Focus
  // leaves the search box first: Escape there would clear the search, and the list under the pointer.)
  await page.evaluate(() => (document.activeElement as HTMLElement | null)?.blur());
  await grid.getByRole('button', { name: 'Preview Dark server racks' }).hover();
  const pop = page.locator('[data-preview-pop]');
  await expect(pop).toBeVisible();
  await expect(pop).toContainText(/\d+×\d+ · [\d.]+ (KB|MB)/);
  const pb = (await pop.locator('.large').boundingBox())!;
  expect(Math.round(pb.width)).toBe(320);
  await page.keyboard.press('Escape');
  await expect(pop).toHaveCount(0);
  // No sideways scroll at a laptop width.
  await page.setViewportSize({ width: 1024, height: 800 });
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  expect(overflow).toBeLessThanOrEqual(0);
});

test('Settings › Backgrounds: a background used in three places at 1024 px and Extra large text, every place listed; at 720 px (the narrowest Settings) the buttons wrap under the name', async ({ page, context }) => {
  const p = `bgq${Date.now().toString(36)}`;
  const preset = 'preset:network-grid.jpg';
  const f = await importWithFolder(page, context, p, preset, true);
  await page.setViewportSize({ width: 1024, height: 800 });
  await page.goto('/settings/backgrounds');
  await searchFor(page, 'Dark server racks');
  const up = page.locator('.navbar').getByRole('button', { name: 'Increase text size' });
  for (let i = 0; i < 4 && (await up.isEnabled()); i++) await up.click();
  await expect(up).toBeDisabled();
  const row = rowOf(page, preset);
  await expect(row.locator('[data-used]')).toHaveText('used by 1 dashboard, 1 tab and 1 folder');
  // Always listed (no disclosure to open): every place, each with Locate and Edit… (Task 48).
  const places = row.locator('.places');
  await expect(places).toBeVisible();
  await expect(places.locator(':scope > li')).toHaveCount(3);
  await expect(places).toContainText(`${f.name} › Media › Services`);
  for (const li of await places.locator(':scope > li').all()) await expect(li.getByRole('button')).toHaveText(['Locate', 'Edit…']);
  // A long name or path wraps inside the group; it never widens it.
  const box = (await row.boundingBox())!;
  for (const li of await places.locator(':scope > li').all()) {
    const b = (await li.boundingBox())!;
    expect(b.x + b.width).toBeLessThanOrEqual(box.x + box.width + 1);
  }
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
  await page.evaluate(() => localStorage.setItem('hops_text_size', 'medium'));

  // At 720 px (normal text, the narrowest Settings, Task 109), a place's Locate drops below its name, as Duplicates' buttons do.
  await page.setViewportSize({ width: 720, height: 800 });
  await page.reload();
  await searchFor(page, 'Dark server racks');
  const folderRow = row.locator('.places > li[data-place-kind="folder"]');
  const nameBox = (await folderRow.locator('.row-name').boundingBox())!;
  const btnBox = (await folderRow.getByRole('button', { name: 'Locate' }).boundingBox())!;
  expect(btnBox.y).toBeGreaterThanOrEqual(nameBox.y + nameBox.height - 1);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
  // The bigger background stays on screen at 720 px (an overlay: nothing scrolls sideways); a tap opens it.
  await page.evaluate(() => (document.activeElement as HTMLElement | null)?.blur());
  await row.getByRole('button', { name: 'Preview Dark server racks' }).click();
  const pop = page.locator('[data-preview-pop]');
  await expect(pop).toBeVisible();
  const pb = (await pop.boundingBox())!;
  expect(pb.x).toBeGreaterThanOrEqual(0);
  expect(pb.x + pb.width).toBeLessThanOrEqual(720);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
  await page.keyboard.press('Escape');
  await expect(pop).toHaveCount(0);
});

test("Settings › Backgrounds: Edit… on a folder place saves its new background straight to the dashboard; Locate shows it", async ({ page, context }) => {
  const p = `bge${Date.now().toString(36)}`;
  const from = 'preset:network-grid.jpg';
  const to = 'preset:data-center.jpg';
  const f = await importWithFolder(page, context, p, from);
  await page.goto('/settings/backgrounds');
  await searchFor(page, 'Dark server racks');
  const grid = rowOf(page, from);
  const place = grid.locator('.places > li[data-place-kind="folder"]').filter({ hasText: `${f.name} › Media › Services` });
  await expect(place).toHaveCount(1);
  await place.getByRole('button', { name: `Edit ${f.name} › Media › Services` }).click();
  const picker = page.getByRole('dialog', { name: 'Folder background' });
  await expect(picker).toBeVisible();
  await expect(picker).toContainText(`${f.name} › Media › Services`);
  await choosePicture(picker, 'Patch panel cables');
  await picker.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(picker).toBeHidden();
  // Saved on the server (no edit mode), and the place moved to its new background.
  expect((await readDashboard(page, f.dash)).tabs[0].items[0].folder?.background).toMatchObject({ kind: 'picture', picture: 'preset:data-center.jpg' });
  await expect(place).toHaveCount(0);
  // The save's toasts are read, then dismissed, as a person would: they sit over the list's right-hand side (in a
  // dev build each table change also says no backup was made, until phase 3.12), where Locate is.
  const toasts = page.locator('.toast-container').getByRole('button', { name: 'Dismiss' });
  await expect(toasts.first()).toBeVisible();
  while ((await toasts.count()) > 0) await toasts.first().click();
  await searchFor(page, 'Patch panel cables');
  const dc = rowOf(page, to);
  const moved = dc.locator('.places > li[data-place-kind="folder"]').filter({ hasText: `${f.name} › Media › Services` });
  await expect(moved).toHaveCount(1);
  // Locate: the folder, drawn with its new background.
  await moved.getByRole('button', { name: `Locate ${f.name} › Media › Services` }).click();
  await expect(page).toHaveURL(new RegExp(`${f.path}$`));
  const sel = `[data-node-id="${f.folderId}"]`;
  await expect(page.locator(sel)).toHaveAttribute('data-search-hit', /pulse|still/);
  await expect
    .poll(() => page.locator(`${sel} .folder-surface .background-root`).evaluate((el) => [...el.querySelectorAll('.background-layer')].map((l) => getComputedStyle(l).backgroundImage).join(' ')))
    .toContain('data-center.jpg');
});

// Task 68 (C1): when HOPS couldn't check where a background is used, Delete says so, and the server still
// refuses a background in use: the in-use question then opens with its places (each with Locate), as an
// icon's does. Nothing is deleted until "Delete anyway".
test("a background whose use couldn't be checked is refused by the server when in use, and its places are shown", async ({ page, context }) => {
  const p = `bgc${Date.now().toString(36)}`;
  const pictureName = `Background ${p}`;
  await page.goto('/settings/backgrounds');
  await page.getByLabel('Choose backgrounds to upload').setInputFiles({ name: `${pictureName}.png`, mimeType: 'image/png', buffer: uniquePng() });
  await expect(page.getByText('Uploaded 1 background.')).toBeVisible();
  await showYours(page);
  const row = rowNamed(page, pictureName);
  made.pictureRef = (await row.getAttribute('data-picture-ref')) ?? undefined;
  expect(made.pictureRef).toMatch(/^yours:\d+$/);
  const f = await importWithFolder(page, context, p, made.pictureRef!);

  // Where backgrounds are used can't be read now (the delete's own server check still can).
  await page.route('**/api/backgrounds/usage', (r) => r.fulfill({ status: 500, contentType: 'application/json', body: JSON.stringify({ error: 'Test: usage unreadable' }) }));
  await page.reload();
  await showYours(page);
  await row.getByRole('button', { name: `Delete ${pictureName}` }).click();
  const ask = page.getByRole('dialog', { name: `Delete "${pictureName}"?` });
  await expect(ask).toContainText("Where it is used couldn't be checked");
  await expect(ask).toContainText('so HOPS checks before deleting and stops if it is in use');
  await ask.getByRole('button', { name: 'Delete' }).click();

  // The server refused: the places, with Locate, and the same buttons as an icon's question.
  const inUse = page.getByRole('dialog', { name: `Delete "${pictureName}"?` });
  await expect(inUse.getByRole('list', { name: 'Where it is used' })).toContainText(`${f.name} › Media › Services`);
  await expect(inUse.getByRole('list', { name: 'Where it is used' }).getByRole('button', { name: 'Locate' })).toHaveCount(1);
  await expect(inUse).toContainText('If you delete it:');
  await expect(inUse.locator('.modal-footer').getByRole('button')).toHaveText(['Cancel', 'Delete anyway']);
  await inUse.getByRole('button', { name: 'Cancel' }).click();
  await expect(inUse).toHaveCount(0);
  // Not deleted.
  await page.unroute('**/api/backgrounds/usage');
  await page.reload();
  await showYours(page);
  await expect(row).toHaveCount(1);
});
