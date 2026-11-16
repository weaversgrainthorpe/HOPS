import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken } from '../helpers';

// Settings › Backgrounds (Task 45), in a real browser: upload a picture, see it listed, put it on a
// folder, see it listed under the picture, its Locate goes there, Delete asks first and names the folder, and afterwards edit
// mode marks the folder's missing picture (never quietly blank).

// A 1×1 PNG.
const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64');

let made: { dashId?: string; pictureId?: string } = {};

async function importWithFolder(page: Page, context: BrowserContext, p: string, pictureUrl: string, everywhere = false) {
  const id = (s: string) => `${p}-${s}`;
  const dash = {
    id: id('dash'), name: `Home ${p}`, order: 0, path: `/${p}`, revision: 1,
    // everywhere: the dashboard and the tab use the picture too (three places).
    ...(everywhere ? { background: { type: 'image', value: pictureUrl } } : {}),
    settings: {
      statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null,
      editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null
    },
    tabs: [{
      id: id('tab'), name: 'Media', order: 0,
      ...(everywhere ? { background: { type: 'slideshow', images: [pictureUrl, '/presets/data-center.jpg'] } } : {}),
      root: {
        columns: 24, children: [{
          id: id('folder'), kind: 'folder', name: 'Services', display: 'expanded', shape: 'rounded', showTitle: true,
          size: 'medium', contentSize: 'medium', placement: { x: 0, y: 0, w: 8, h: 6 },
          background: { type: 'image', value: pictureUrl },
          content: { children: [{
            id: id('tile'), kind: 'tile', type: 'link', name: 'Inside', url: 'https://inside.example.lan/', icon: 'mdi:lan',
            openMode: 'newtab', size: 'medium', order: 0
          }] }
        }]
      }
    }]
  };
  const doc = {
    format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard',
    config: { layoutVersion: 2, dashboards: [dash] }
  };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'bg-page.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  made.dashId = id('dash');
  return { path: `/${p}`, name: dash.name, folderId: id('folder') };
}

test.afterEach(async ({ page, context }) => {
  const { dashId, pictureId } = made;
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
  if (pictureId) await page.request.delete(`/api/backgrounds/${pictureId}`, { headers: csrf });
});

test('Settings › Backgrounds: upload, where used, Locate, Delete names the folder, then edit mode marks the missing picture', async ({ page, context }) => {
  const p = `bgp${Date.now().toString(36)}`;
  const pictureName = `Picture ${p}`;

  // Upload from the page (the same upload as the picker).
  await page.goto('/settings/backgrounds');
  await expect(page.getByRole('heading', { name: 'Backgrounds', level: 2, exact: true })).toBeVisible();
  await page.getByLabel('Choose background pictures to upload').setInputFiles({ name: `${pictureName}.png`, mimeType: 'image/png', buffer: PNG });
  await expect(page.getByText('Added 1 background.')).toBeVisible();

  // Listed, not used yet.
  const mine = page.getByRole('list', { name: 'Your backgrounds' });
  const row = mine.locator(':scope > li').filter({ has: page.getByRole('button', { name: pictureName, exact: true }) });
  await expect(row).toHaveCount(1);
  await expect(row.locator('[data-used]')).toHaveText('not used');
  await expect(row).toContainText('1×1');
  const url = await row.getAttribute('data-bg-url');
  made.pictureId = (await row.getAttribute('data-bg-id')) ?? undefined;
  expect(url).toMatch(/^\/backgrounds\/[0-9a-f]+\.png$/);

  // Used on a folder: the place is listed under the picture, by name, with Locate (Task 46).
  const f = await importWithFolder(page, context, p, url!);
  await page.reload();
  await expect(row.locator('[data-used]')).toHaveText('used by 1 folder');
  const place = row.getByRole('list', { name: `Where ${pictureName} is used` }).getByRole('listitem');
  await expect(place).toHaveCount(1);
  await expect(place.locator('.place-name')).toHaveText(`${f.name} › Media › Services`);

  // Locate opens the dashboard and marks the folder.
  await place.getByRole('button', { name: 'Locate' }).click();
  await expect(page).toHaveURL(new RegExp(`${f.path}$`));
  await expect(page.locator(`[data-node-id="${f.folderId}"]`)).toHaveAttribute('data-search-hit', /pulse|still/);

  // Delete asks first and names the folder.
  await page.goto('/settings/backgrounds');
  await row.getByRole('button', { name: `Delete ${pictureName}` }).click();
  const dlg = page.getByRole('dialog', { name: 'Delete background' });
  await expect(dlg).toBeVisible();
  await expect(dlg.getByRole('list', { name: 'Where it is used' })).toContainText(`${f.name} › Media › Services`);
  await expect(dlg).toContainText('A folder shows what is behind it.');
  await dlg.getByRole('button', { name: 'Delete anyway' }).click();
  await expect(dlg).toBeHidden();
  await expect(row).toHaveCount(0);
  made.pictureId = undefined;

  // Afterwards, edit mode marks the folder's missing picture.
  await page.goto(f.path);
  const folder = page.locator(`[data-node-id="${f.folderId}"]`);
  await expect(folder).toBeVisible();
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
  await expect(folder.locator('[data-bg-failed="folder"]').first()).toContainText("Background image couldn't be loaded");
});

test('Settings › Backgrounds: built-in pictures are listed with ?v= and no Edit or Delete', async ({ page }) => {
  await page.goto('/settings/backgrounds');
  const builtIn = page.getByRole('list', { name: 'Built-in backgrounds' });
  const grid = builtIn.locator(':scope > li[data-bg-url="/presets/network-grid.jpg"]');
  await expect(grid).toHaveCount(1);
  await expect(grid.locator('img')).toHaveAttribute('src', /^\/presets\/network-grid\.jpg\?v=/);
  await expect(grid.getByRole('button', { name: /^Edit/ })).toHaveCount(0);
  await expect(grid.getByRole('button', { name: /^Delete/ })).toHaveCount(0);
  // No sideways scroll at a laptop width.
  await page.setViewportSize({ width: 1024, height: 800 });
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  expect(overflow).toBeLessThanOrEqual(0);
});

test('Settings › Backgrounds: a picture used in three places at 1024 px and Extra large text, every place listed; at 375 px the buttons wrap under the name', async ({ page, context }) => {
  const p = `bgq${Date.now().toString(36)}`;
  const preset = '/presets/network-grid.jpg';
  const f = await importWithFolder(page, context, p, preset, true);
  await page.setViewportSize({ width: 1024, height: 800 });
  await page.goto('/settings/backgrounds');
  const up = page.locator('.navbar').getByRole('button', { name: 'Increase text size' });
  for (let i = 0; i < 4 && (await up.isEnabled()); i++) await up.click();
  await expect(up).toBeDisabled();
  const row = page.getByRole('list', { name: 'Built-in backgrounds' }).locator(`:scope > li[data-bg-url="${preset}"]`);
  await expect(row.locator('[data-used]')).toHaveText('used by 1 dashboard, 1 tab and 1 folder');
  // Always listed (no disclosure to open): every place, each with Locate; the dashboard also Edit….
  const places = row.locator('.places');
  await expect(places).toBeVisible();
  await expect(places.locator(':scope > li')).toHaveCount(3);
  await expect(places).toContainText(`${f.name} › Media › Services`);
  await expect(places.locator(':scope > li').first().getByRole('button')).toHaveText(['Locate', 'Edit…']);
  // A long name or path wraps inside the group; it never widens it.
  const box = (await row.boundingBox())!;
  for (const li of await places.locator(':scope > li').all()) {
    const b = (await li.boundingBox())!;
    expect(b.x + b.width).toBeLessThanOrEqual(box.x + box.width + 1);
  }
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
  await page.evaluate(() => localStorage.setItem('hops_text_size', 'medium'));

  // At 375 px (normal text), a place's Locate drops below its name, as Duplicates' buttons do.
  await page.setViewportSize({ width: 375, height: 800 });
  await page.reload();
  const folderRow = row.locator('.places > li[data-place-kind="folder"]');
  const nameBox = (await folderRow.locator('.place-name').boundingBox())!;
  const btnBox = (await folderRow.getByRole('button', { name: 'Locate' }).boundingBox())!;
  expect(btnBox.y).toBeGreaterThanOrEqual(nameBox.y + nameBox.height - 1);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
});
