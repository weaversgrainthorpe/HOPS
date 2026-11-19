import { test, expect, type Page } from './fixtures';
import { getCsrfToken } from '../helpers';

// Your categories at the bottom of Settings › Discovery › Detectors (Task 63), in a real browser: add a
// category with an icon (owner ruling AI3), edit its name and icon in the one Edit category dialog, put
// an icon fingerprint in it, then delete the category, moving its uses to Other. No scan
// is started, so nothing touches the LAN. Everything made is cleaned up.
// Task 82: every category has an icon, of every kind: icon and background categories are added and
// edited with the same form and dialog, and an upload in a category's icon editor goes straight into
// Uploads with no question.

let made: { hash?: number; categoryName?: string } = {};

test.afterEach(async ({ page, context }) => {
  const { hash, categoryName } = made;
  made = {};
  const csrf = { 'X-CSRF-Token': await getCsrfToken(context) };
  if (hash !== undefined) await page.request.delete(`/api/discovery/fingerprints/${hash}`, { headers: csrf });
  if (categoryName) {
    const r: { categories: Array<{ slug: string; name: string }> } = await (await page.request.get('/api/discovery/categories')).json();
    const c = r.categories.find((x) => x.name === categoryName);
    if (c) await page.request.delete(`/api/discovery/categories/${encodeURIComponent(c.slug)}?moveTo=other`, { headers: csrf });
  }
});

const section = (page: Page) => page.locator('section', { has: page.getByRole('heading', { name: 'Your detector categories', level: 3 }) });

test('Discovery: add a category, set its icon in the Edit… that opens, edit it, use it on a fingerprint, delete it moving its uses to Other', async ({ page }) => {
  const p = `dc${Date.now().toString(36)}`;
  const firstName = `Bench ${p}`;
  const categoryName = `Lab ${p}`;
  const hash = 1_000_000 + Math.floor(Math.random() * 900_000_000);
  const printName = `E2E lab print ${p}`;

  // Add it, on the Detectors page.
  await page.goto('/settings/discovery/detectors');
  const s = section(page);
  await expect(s).toBeVisible();
  await expect(s.getByText("Built-in categories can't be changed or deleted, but you can use them.")).toBeVisible();
  // The add form (Task 85): one row, Name then Add category; no Icon field.
  const form = s.locator('[data-category-add-form]');
  await expect(form.getByTestId('icon-summary-text')).toHaveCount(0);
  await form.getByLabel('New category name').fill(firstName);
  made.categoryName = firstName;
  await form.getByRole('button', { name: 'Add category' }).click();
  // THE Edit category dialog opens straight away on the new one, with the folder; the icon is chosen there.
  let edit = page.getByRole('dialog', { name: 'Edit category' });
  await expect(edit.getByLabel('Name', { exact: true })).toHaveValue(firstName);
  await expect(edit.getByTestId('icon-summary-text')).toHaveText('mdi:folder');
  await edit.getByRole('button', { name: /Edit icon/ }).click();
  // The icon editor's title says what the icon is for (Task 82).
  let iconDlg = page.getByRole('dialog', { name: `Icon for detector category "${firstName}"` });
  await iconDlg.getByRole('combobox', { name: /Iconify icon name/ }).fill('mdi:flask');
  await iconDlg.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(iconDlg).toHaveCount(0);
  await expect(edit.getByTestId('icon-summary-text')).toHaveText('mdi:flask');
  await edit.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(edit).toHaveCount(0);
  const list = s.getByRole('list', { name: 'Your detector categories' });
  const firstRow = list.getByRole('listitem').filter({ hasText: firstName });
  await expect(firstRow).toContainText('0 detectors · 0 fingerprints · 0 scan results');
  await expect(firstRow.locator('[data-category-icon]')).toHaveAttribute('data-category-icon', 'mdi:flask');
  await expect(firstRow.getByRole('button')).toHaveText(['Edit…', 'Delete']);

  // Edit…: one dialog with Name and Icon, Cancel and Save.
  await s.getByRole('button', { name: `Edit category ${firstName}` }).click();
  edit = page.getByRole('dialog', { name: 'Edit category' });
  await expect(edit.getByRole('button', { name: 'Cancel' })).toBeVisible();
  await edit.getByLabel('Name', { exact: true }).fill(categoryName);
  await edit.getByRole('button', { name: /Edit icon/ }).click();
  iconDlg = page.getByRole('dialog', { name: `Icon for detector category "${categoryName}"` });
  await iconDlg.getByRole('combobox', { name: /Iconify icon name/ }).fill('mdi:test-tube');
  await iconDlg.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(iconDlg).toHaveCount(0);
  await expect(edit.getByTestId('icon-summary-text')).toHaveText('mdi:test-tube');
  await edit.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(edit).toHaveCount(0);
  made.categoryName = categoryName;
  const row = list.getByRole('listitem').filter({ hasText: categoryName });
  await expect(row.locator('[data-category-icon]')).toHaveAttribute('data-category-icon', 'mdi:test-tube');
  // The server keeps it: a reload shows the same.
  await page.reload();
  await expect(row.locator('[data-category-icon]')).toHaveAttribute('data-category-icon', 'mdi:test-tube');

  // A built-in's name is refused in plain words.
  await form.getByLabel('New category name').fill('media');
  await s.getByRole('button', { name: 'Add category' }).click();
  await expect(form.getByRole('alert')).toHaveText('There is already a category called "media".');

  // Use it on a new fingerprint.
  await page.goto('/settings/discovery/fingerprints');
  await page.getByRole('button', { name: 'Add fingerprint' }).click();
  const dlg = page.getByRole('dialog', { name: /fingerprint/i });
  await dlg.getByLabel(/^Icon number/).fill(String(hash));
  await dlg.getByLabel(/^Name/).fill(printName);
  const cat = dlg.getByLabel('Category');
  await expect(cat.locator('option').first()).toHaveText('Other');
  await cat.selectOption({ label: categoryName });
  await expect(dlg.getByRole('link', { name: 'Manage categories in Settings › Discovery › Detectors' })).toBeVisible();
  await dlg.getByRole('button', { name: 'Create' }).click();
  made.hash = hash;
  await expect(dlg).toHaveCount(0);
  const printRow = page.locator('tbody.fingerprint').filter({ hasText: printName });
  await expect(printRow).toContainText(categoryName);

  // Delete the category: it asks where the fingerprint goes, with Other chosen.
  await page.goto('/settings/discovery/detectors');
  await expect(row).toContainText('1 fingerprint');
  await s.getByRole('button', { name: `Delete category ${categoryName}` }).click();
  const del = page.getByRole('dialog', { name: `Delete "${categoryName}"?` });
  await expect(del).toContainText(`"${categoryName}" is used by 1 icon fingerprint.`);
  await expect(del.getByLabel('Move what uses it to')).toHaveValue('other');
  await del.getByRole('button', { name: 'Move them and delete' }).click();
  await expect(del).toHaveCount(0);
  await expect(page.getByText(`Deleted "${categoryName}"; what used it moved to "Other"`)).toBeVisible();
  await expect(row).toHaveCount(0);

  // The fingerprint is now in Other.
  await page.goto('/settings/discovery/fingerprints');
  await expect(page.locator('tbody.fingerprint').filter({ hasText: printName })).toContainText('Other');
});

// Task 82: icon and background categories have icons too, added and edited exactly as above. An icon
// category and a background category may share a name (the lists are independent). An upload made in a
// category's icon editor lands in Your icons › Uploads, with no question, and becomes its icon.
const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==', 'base64');

let madeKinds: { iconCat?: string; bgCat?: string; iconIds: string[] } = { iconIds: [] };

test.afterEach(async ({ page, context }) => {
  const { iconCat, bgCat, iconIds } = madeKinds;
  madeKinds = { iconIds: [] };
  const csrf = { 'X-CSRF-Token': await getCsrfToken(context) };
  if (iconCat) {
    const cats: Array<{ id: string; name: string }> = await (await page.request.get('/api/icon-categories')).json();
    const c = cats.find((x) => x.name === iconCat);
    if (c) await page.request.delete(`/api/icon-categories/${encodeURIComponent(c.id)}?moveTo=uploads`, { headers: csrf });
  }
  if (bgCat) {
    const cats: Array<{ id: string; name: string }> = await (await page.request.get('/api/backgrounds/categories')).json();
    const c = cats.find((x) => x.name === bgCat);
    if (c) await page.request.delete(`/api/backgrounds/categories/${encodeURIComponent(c.id)}?moveTo=uploaded`, { headers: csrf });
  }
  for (const id of iconIds) await page.request.delete(`/api/icons/${encodeURIComponent(id)}?force=1`, { headers: csrf });
});

const kindSection = (page: Page, kind: 'icon' | 'background') =>
  page.locator('section', { has: page.getByRole('heading', { name: `Your ${kind} categories`, level: 3 }) });

for (const kind of ['icon', 'background'] as const) {
  test(`Settings › ${kind === 'icon' ? 'Icons' : 'Backgrounds'}: add a category, Edit… opens to set its icon, upload its icon (into Uploads, no question)`, async ({ page }) => {
    const p = `${kind[0]}k${Date.now().toString(36)}`;
    // The same name in both lists, on purpose: they are independent.
    const name = `Same ${p}`;
    const picName = `caticon-${p}`;
    const folder = kind === 'icon' ? 'mdi:folder' : 'mdi:folder-image';

    // The other kind already has a category with this name: it does not stop this one.
    const other = kind === 'icon' ? '/api/backgrounds/categories' : '/api/icon-categories';
    const csrf = { 'X-CSRF-Token': await getCsrfToken(page.context()) };
    const r = await page.request.post(other, { headers: csrf, data: kind === 'icon' ? { name } : { id: `e2e-${p}`, name, icon: 'mdi:folder', order: 99 } });
    expect(r.status(), await r.text()).toBe(200);
    if (kind === 'icon') madeKinds.bgCat = name;
    else madeKinds.iconCat = name;

    await page.goto(kind === 'icon' ? '/settings/icons' : '/settings/backgrounds');
    const s = kindSection(page, kind);
    await expect(s).toBeVisible();
    // Add a category (Task 85): one row, Name then Add category; it gets the kind's folder.
    const form = s.locator('[data-category-add-form]');
    await expect(form.getByTestId('icon-summary-text')).toHaveCount(0);
    await form.getByLabel('New category name').fill(name);
    if (kind === 'icon') madeKinds.iconCat = name;
    else madeKinds.bgCat = name;
    await form.getByRole('button', { name: 'Add category' }).click();
    const list = s.getByRole('list', { name: `Your ${kind} categories` });
    const row = list.getByRole('listitem').filter({ hasText: name });
    await expect(row.locator('[data-category-icon]')).toHaveAttribute('data-category-icon', folder);

    // THE Edit category dialog opens straight away on it; Cancel keeps the folder.
    let edit = page.getByRole('dialog', { name: 'Edit category' });
    await expect(edit.getByLabel('Name', { exact: true })).toHaveValue(name);
    await expect(edit.getByTestId('icon-summary-text')).toHaveText(folder);
    await edit.getByRole('button', { name: 'Cancel' }).click();
    await expect(edit).toHaveCount(0);
    await expect(row.locator('[data-category-icon]')).toHaveAttribute('data-category-icon', folder);

    // Edit…: Name and Icon; upload a picture in the icon editor.
    await s.getByRole('button', { name: `Edit category ${name}` }).click();
    edit = page.getByRole('dialog', { name: 'Edit category' });
    await edit.getByRole('button', { name: /Edit icon/ }).click();
    const iconDlg = page.getByRole('dialog', { name: `Icon for ${kind} category "${name}"` });
    await expect(iconDlg.getByTestId('icon-upload-hint')).toContainText('Uploaded pictures go into Your icons › Uploads.');
    await iconDlg.getByLabel('Upload custom icon image').setInputFiles({ name: `${picName}.png`, mimeType: 'image/png', buffer: PNG });
    await expect(page.getByText(`Uploaded "${picName}" to`)).toBeVisible();
    // No question about which icon category it goes in: only the two dialogs are open.
    await expect(page.getByRole('dialog')).toHaveCount(2);
    const all: Array<{ id: string; name: string; categoryId: string; imageUrl?: string }> = await (await page.request.get('/api/icons')).json();
    const pic = all.find((i) => i.name === picName);
    expect(pic, 'the uploaded icon').toBeTruthy();
    madeKinds.iconIds.push(pic!.id);
    expect(pic!.categoryId).toBe('uploads');
    await iconDlg.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(iconDlg).toHaveCount(0);
    await edit.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(edit).toHaveCount(0);
    // The row shows the uploaded picture, after a reload too (the server kept it).
    await expect(row.locator('[data-category-icon]')).toHaveAttribute('data-category-icon', pic!.imageUrl!);
    await expect(row.locator('[data-category-icon] img')).toBeVisible();
    await page.reload();
    await expect(row.locator('[data-category-icon]')).toHaveAttribute('data-category-icon', pic!.imageUrl!);

    // The other kind's category of the same name is untouched.
    const others: Array<{ name: string; icon: string }> = await (await page.request.get(other)).json();
    expect(others.find((c) => c.name === name)?.icon).toBe(kind === 'icon' ? 'mdi:folder-image' : 'mdi:folder');

    // Deleting the picture (Settings › Icons) now lists the category in the in-use question; Locate goes
    // to its Settings page's Your categories.
    await page.goto('/settings/icons');
    await page.getByRole('searchbox', { name: 'Search', exact: true }).fill(picName);
    await page.getByRole('button', { name: `Delete ${picName}` }).click();
    const del = page.getByRole('dialog', { name: /^Delete ".*"\?$/ });
    const places = del.getByRole('list', { name: 'Where it is used' });
    const where = kind === 'icon' ? `Icon category "${name}" in Settings › Icons` : `Background category "${name}" in Settings › Backgrounds`;
    await expect(places.locator('.where')).toHaveText([where]);
    await places.getByRole('button', { name: 'Locate' }).click();
    await expect(page).toHaveURL(kind === 'icon' ? /\/settings\/icons#your-categories$/ : /\/settings\/backgrounds#your-categories$/);
    await expect(kindSection(page, kind).getByRole('list', { name: `Your ${kind} categories` }).getByRole('listitem').filter({ hasText: name })).toBeVisible();
  });
}
