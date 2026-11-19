import { test, expect, type Page } from './fixtures';
import { getCsrfToken } from '../helpers';

// Your categories at the bottom of Settings › Discovery › Detectors (Task 63), in a real browser: add a
// category with an icon (owner ruling AI3), edit its name and icon in the one Edit category dialog, put
// an icon fingerprint in it, then delete the category, moving its uses to Other. No scan
// is started, so nothing touches the LAN. Everything made is cleaned up.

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

test('Discovery: add a category with an icon, edit it, use it on a fingerprint, delete it moving its uses to Other', async ({ page }) => {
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
  // The add form: Name, then THE icon field (starting on the folder), then Add category.
  const form = s.locator('[data-category-add-form]');
  await form.getByLabel('New category name').fill(firstName);
  await expect(form.getByTestId('icon-summary-text')).toHaveText('mdi:folder');
  await form.getByRole('button', { name: /Edit icon/ }).click();
  let iconDlg = page.getByRole('dialog', { name: 'Edit icon' });
  await iconDlg.getByRole('combobox', { name: /Iconify icon name/ }).fill('mdi:flask');
  await iconDlg.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(form.getByTestId('icon-summary-text')).toHaveText('mdi:flask');
  made.categoryName = firstName;
  await form.getByRole('button', { name: 'Add category' }).click();
  const list = s.getByRole('list', { name: 'Your detector categories' });
  const firstRow = list.getByRole('listitem').filter({ hasText: firstName });
  await expect(firstRow).toContainText('0 detectors · 0 fingerprints · 0 scan results');
  await expect(firstRow.locator('[data-category-icon]')).toHaveAttribute('data-category-icon', 'mdi:flask');
  await expect(firstRow.getByRole('button')).toHaveText(['Edit…', 'Delete']);

  // Edit…: one dialog with Name and Icon, Cancel and Save.
  await s.getByRole('button', { name: `Edit category ${firstName}` }).click();
  const edit = page.getByRole('dialog', { name: 'Edit category' });
  await expect(edit.getByRole('button', { name: 'Cancel' })).toBeVisible();
  await edit.getByLabel('Name', { exact: true }).fill(categoryName);
  await edit.getByRole('button', { name: /Edit icon/ }).click();
  iconDlg = page.getByRole('dialog', { name: 'Edit icon' });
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
