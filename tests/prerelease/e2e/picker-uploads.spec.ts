import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, seedDashboard } from '../helpers';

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
  // By pointer (yours:<id>); ?clear=1 deletes one still used (the one list's Delete anyway).
  for (const ref of made.icons.splice(0)) {
    const r = await page.request.delete(`/api/icons/${encodeURIComponent(ref)}?clear=1`, { headers });
    expect([200, 404], `cleanup icon ${ref}`).toContain(r.status());
  }
  for (const ref of made.backgrounds.splice(0)) {
    const r = await page.request.delete(`/api/backgrounds/${encodeURIComponent(ref)}?clear=1`, { headers });
    expect([200, 404], `cleanup background ${ref}`).toContain(r.status());
  }
});

/** One of yours by name, from the one list (GET /api/icons|/api/backgrounds, Source Yours, searched by name). */
async function yoursNamed(page: Page, kind: 'icons' | 'backgrounds', name: string) {
  const r = await page.request.get(`/api/${kind}?source=yours&q=${encodeURIComponent(name)}&size=100`);
  expect(r.ok(), `GET /api/${kind}: ${r.status()}`).toBeTruthy();
  const list: { rows: { name: string; category: string; categoryName: string; entry: { ref: string } }[] } = await r.json();
  return list.rows.find((x) => x.name === name);
}

/** Seed one empty dashboard at /<p> through seedDashboard (the wire form). */
async function importDash(page: Page, context: BrowserContext, p: string) {
  const d = await seedDashboard(page, context, `picker uploads ${p}`, `/${p}`, [{ id: `${p}-tab`, name: 'Main', stopsStatusChecks: false, items: [] }]);
  made.dashes.push(d.id);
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
  // The one list (owner 2026-11-29: no Yours/Built-in sections).
  await expect(dlg.getByRole('list', { name: 'Icons' })).toBeVisible();

  await expect(dlg.getByRole('group', { name: 'Icon actions' }).getByRole('combobox')).toHaveCount(0);
  await expect(dlg.locator('[data-category-add-form]')).toHaveCount(0);
  await expect(dlg.getByRole('button', { name: 'Add category' })).toHaveCount(0);
  await expect(dlg.getByTestId('upload-hint')).toHaveText('Uploads go into Uploads in Settings › Icons. To move one, open Settings › Icons and use its Edit…');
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
  const mine = await yoursNamed(page, 'icons', stem);
  expect(mine, 'the uploaded icon is in the library').toBeTruthy();
  made.icons.push(mine!.entry.ref);
  expect(mine!.categoryName).toBe('Uploads');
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
  // A dashboard starts with no background: switch it on, then choose Image.
  await dlg.getByRole('checkbox', { name: 'Show background' }).check();
  await dlg.getByRole('button', { name: /^Image$/ }).click();
  const list = dlg.locator('[data-picture-list]');
  await expect(list.getByRole('list', { name: 'Backgrounds' })).toBeVisible();

  await expect(list.getByRole('group', { name: 'Background actions' }).getByRole('combobox')).toHaveCount(0);
  await expect(list.locator('[data-category-add-form]')).toHaveCount(0);
  await expect(list.getByRole('button', { name: 'Add category' })).toHaveCount(0);
  await expect(list.getByTestId('upload-hint')).toHaveText('Uploads go into Uploads in Settings › Backgrounds. To move one, open Settings › Backgrounds and use its Edit…');

  const filter = list.getByLabel('Category', { exact: true });
  await filter.selectOption('servers');
  // The backups there are just before the upload (the dashboard set-up above makes some of its own): the upload
  // must add one of its own, so a backup made earlier can't stand in for it.
  type Listed = { backups: { name: string; reason: string }[] };
  const before = new Set(((await (await page.request.get('/api/backups')).json()) as Listed).backups.map((b) => b.name));
  await list.getByLabel('Choose backgrounds to upload').setInputFiles({ name: `${stem}.png`, mimeType: 'image/png', buffer: PNG });
  await expect(list.getByText('Uploaded 1 background.')).toBeVisible();
  const pic = await yoursNamed(page, 'backgrounds', stem);
  expect(pic, 'the uploaded background is listed').toBeTruthy();
  made.backgrounds.push(pic!.entry.ref);
  expect(pic!.categoryName).toBe('Uploads');
  // HOPS backs up before the upload (phase 3.6a), so no toast warns that it couldn't; the toasts are read, then
  // dismissed, as a person would: they sit over the dialog's buttons (as backgrounds-page.spec does).
  const toasts = page.locator('.toast-container').getByRole('button', { name: 'Dismiss' });
  await expect(page.locator('.toast', { hasText: 'backup' })).toHaveCount(0);
  const taken = (await (await page.request.get('/api/backups')).json()) as Listed;
  expect(taken.backups.some((b) => b.reason === 'before-save' && !before.has(b.name)), 'a backup was made before the upload').toBe(true);
  while ((await toasts.count()) > 0) await toasts.first().click();
  await dlg.getByRole('button', { name: 'Cancel' }).click();
});
