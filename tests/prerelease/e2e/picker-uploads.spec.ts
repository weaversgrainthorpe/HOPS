import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken } from '../helpers';

// Task 90 (owner ruling AS7, 2026-11-19) and Task 95 (2026-11-20): every upload goes into Uploads.
// The icon picker and the background picker have no category choice for an upload and no Add a
// category: an upload there always goes into Uploads, and one line under Upload says so and that a
// background's Edit… moves it (the same line as on the Settings pages, whose Manage categories dialog has
// Add a category: category-add-form, icons and background-categories specs). The pickers' manage link
// opens that dialog (Task 96). Real browser and server, synthetic
// backgrounds only.

// A 1×1 PNG.
const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64');
const tag = () => Date.now().toString(36) + Math.random().toString(36).slice(2, 5);

const made: { icons: string[]; backgrounds: string[]; dashes: string[] } = { icons: [], backgrounds: [], dashes: [] };

test.afterEach(async ({ page, context }) => {
  const headers = { 'X-CSRF-Token': await getCsrfToken(context) };
  for (const id of made.dashes.splice(0)) {
    const cfg = await (await page.request.get('/api/config')).json();
    const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
    if (typeof rev === 'number') {
      const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, { headers });
      expect(r.ok(), `cleanup: delete dashboard ${id}: ${r.status()}`).toBeTruthy();
    }
  }
  for (const id of made.icons.splice(0)) {
    const r = await page.request.delete(`/api/icons/${id}?force=1`, { headers });
    expect([200, 404], `cleanup icon ${id}`).toContain(r.status());
  }
  for (const id of made.backgrounds.splice(0)) {
    const r = await page.request.delete(`/api/backgrounds/${id}`, { headers });
    expect([200, 404], `cleanup background ${id}`).toContain(r.status());
  }
});

async function importDash(page: Page, context: BrowserContext, p: string) {
  const dashId = `${p}-dash`;
  const dash = {
    id: dashId, name: `picker uploads ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
    tabs: [{ id: `${p}-tab`, name: 'Main', order: 0, root: { columns: 24, children: [] } }]
  };
  const doc = {
    format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard',
    config: { layoutVersion: 2, dashboards: [dash] }
  };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'picker-uploads.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  made.dashes.push(dashId);
}

test.use({ viewport: { width: 1280, height: 900 } });

test('the icon picker: no category choice or Add a category; an upload goes into Uploads and is chosen', async ({ page }) => {
  const stem = `pick${tag()}`;
  await page.goto('/settings/discovery/detectors');
  await page.getByRole('button', { name: 'Add detector' }).click();
  const add = page.getByRole('dialog', { name: 'New detector' });
  await add.getByRole('button', { name: /Choose an icon/ }).click();
  const editor = page.getByRole('dialog', { name: 'Edit icon' });
  await editor.getByRole('button', { name: /Browse/ }).click();
  const dlg = page.getByRole('dialog', { name: 'Choose an icon' });
  await expect(dlg.getByRole('list', { name: 'Your icons' }).or(dlg.getByText('No icons of your own yet.', { exact: false })).first()).toBeVisible();

  await expect(dlg.getByRole('group', { name: 'Icon actions' }).getByRole('combobox')).toHaveCount(0);
  await expect(dlg.locator('[data-category-add-form]')).toHaveCount(0);
  await expect(dlg.getByRole('button', { name: 'Add category' })).toHaveCount(0);
  await expect(dlg.getByTestId('upload-hint')).toHaveText('Uploads go into Your icons › Uploads. To move one to another category, use its Edit…');
  // Where categories are managed is said, as plain text (Task 123: no link to leave the edit by), and the
  // picker has no Manage categories button of its own.
  const manage = dlg.locator('[data-manage-link="icons"]');
  await expect(manage).toBeVisible();
  await expect(manage).toHaveText('Categories are managed in Settings › Icons › Manage categories.');
  await expect(manage.locator('a')).toHaveCount(0);
  await expect(dlg.getByTestId('upload-limit').locator('a')).toHaveCount(0);
  await expect(dlg.getByRole('button', { name: 'Manage categories' })).toHaveCount(0);

  // The Category filter on another category doesn't change where the upload goes.
  const filter = dlg.getByLabel('Category', { exact: true });
  const other = await filter.locator('option').evaluateAll((os) => (os as HTMLOptionElement[]).map((o) => o.value).find((v) => v && v !== 'uploads') ?? '');
  if (other) await filter.selectOption(other);
  await dlg.getByLabel('Choose icon images to upload').setInputFiles({ name: `${stem}.png`, mimeType: 'image/png', buffer: PNG });
  // Uploaded in the picker: it is chosen, and the picker closes.
  await expect(dlg).toHaveCount(0);
  const icons: { id: string; name: string; categoryId: string }[] = await (await page.request.get('/api/icons')).json();
  const mine = icons.find((i) => i.name === stem);
  expect(mine, 'the uploaded icon is in the library').toBeTruthy();
  made.icons.push(mine!.id);
  expect(mine!.categoryId).toBe('uploads');
  await editor.locator('.modal-header .close-btn').click();
  await add.getByRole('button', { name: 'Cancel' }).click();
});

test('the background picker: no category choice or Add a category; an upload goes into Uploads', async ({ page, context }) => {
  const p = `pu${tag()}`;
  const stem = `sky${tag()}`;
  await importDash(page, context, p);
  await page.goto(`/${p}`);
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
  await page.getByRole('button', { name: 'Edit dashboard' }).click();
  const dlg = page.getByRole('dialog', { name: 'Edit dashboard' });
  await dlg.getByRole('tab', { name: 'Background' }).click();
  await dlg.getByRole('button', { name: /^Image$/ }).click();
  const list = dlg.locator('[data-picture-list]');
  await expect(list.getByRole('heading', { name: /^Your backgrounds/ })).toBeVisible();

  await expect(list.getByRole('group', { name: 'Background actions' }).getByRole('combobox')).toHaveCount(0);
  await expect(list.locator('[data-category-add-form]')).toHaveCount(0);
  await expect(list.getByRole('button', { name: 'Add category' })).toHaveCount(0);
  await expect(list.getByTestId('upload-hint')).toHaveText('Uploads go into Backgrounds › Uploads. To move one to another category, use its Edit…');

  const filter = list.getByLabel('Category', { exact: true });
  await filter.selectOption('servers');
  await list.getByLabel('Choose backgrounds to upload').setInputFiles({ name: `${stem}.png`, mimeType: 'image/png', buffer: PNG });
  await expect(list.getByText('Uploaded 1 background.')).toBeVisible();
  const all: { images: { id: string; name: string; category: string }[] } = await (await page.request.get('/api/backgrounds')).json();
  const pic = all.images.find((i) => i.name === stem);
  expect(pic, 'the uploaded background is listed').toBeTruthy();
  made.backgrounds.push(pic!.id);
  expect(pic!.category).toBe('uploaded');
  await dlg.getByRole('button', { name: 'Cancel' }).click();
});
