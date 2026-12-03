import { test, expect } from './fixtures';
import { getCsrfToken } from '../helpers';

// Settings › Backgrounds › Manage categories (Tasks 60 and 96), in a real browser: open the dialog with the
// button beside the upload buttons, add a category, close it; upload a background and move it into the
// category, and see it in the Category list with its count; then delete the category in the dialog (its
// background moves to Uploads).

// A 1×1 PNG.
const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64');

let made: { pictureId?: string; categoryName?: string } = {};

test.afterEach(async ({ page, context }) => {
  const { pictureId, categoryName } = made;
  made = {};
  const csrf = { 'X-CSRF-Token': await getCsrfToken(context) };
  if (pictureId) await page.request.delete(`/api/backgrounds/${pictureId}`, { headers: csrf });
  if (categoryName) {
    const cats: Array<{ id: string; name: string }> = await (await page.request.get('/api/backgrounds/categories')).json();
    const c = cats.find((x) => x.name === categoryName);
    if (c) await page.request.delete(`/api/backgrounds/categories/${encodeURIComponent(c.id)}?moveTo=uploaded`, { headers: csrf });
  }
});

test('Settings › Backgrounds: add a category, upload a background (into Uploads) and move it there with Edit…, see it in the Category list, delete it', async ({ page }) => {
  const p = `bgc${Date.now().toString(36)}`;
  const categoryName = `Racks ${p}`;
  const pictureName = `Rack ${p}`;

  await page.goto('/settings/backgrounds');
  // No categories section on the page: one Manage categories button, after Upload and From address.
  await expect(page.locator('[data-category-add-form]')).toHaveCount(0);
  const addRow = page.getByRole('group', { name: 'Background actions' });
  await expect(addRow.getByRole('button').last()).toHaveText('Manage categories');
  await addRow.getByRole('button', { name: 'Manage categories' }).click();
  const section = page.getByRole('dialog', { name: 'Background categories' });
  await expect(section).toBeVisible();
  await expect(section.getByText("Built-in categories can't be changed or deleted, but you can use them.")).toBeVisible();
  await expect(section.getByRole('list', { name: 'Built-in categories' }).getByRole('listitem').first()).toHaveText('Uploads');
  await expect(section.getByRole('list', { name: 'Built-in categories' }).getByRole('button')).toHaveCount(0);

  // Add it.
  await section.getByLabel('New category name').fill(categoryName);
  made.categoryName = categoryName;
  await section.getByRole('button', { name: 'Add category' }).click();
  const row = section.getByRole('list', { name: 'Your categories' }).getByRole('listitem').filter({ hasText: categoryName });
  await expect(row).toContainText('0 backgrounds');
  // Edit… opens straight after adding, to choose an icon (Task 85); it has none (Task 87), and Cancel
  // leaves it with none.
  const edit = page.getByRole('dialog', { name: 'Edit category' });
  await expect(edit.getByLabel('Name', { exact: true })).toHaveValue(categoryName);
  await expect(edit.getByTestId('icon-summary-text')).toHaveText('No icon');
  await edit.getByRole('button', { name: 'Cancel' }).click();
  await expect(edit).toHaveCount(0);

  // A second one with the same name in another case is refused in plain words.
  await section.getByLabel('New category name').fill(categoryName.toUpperCase());
  await section.getByRole('button', { name: 'Add category' }).click();
  await expect(section.getByRole('alert')).toHaveText(`There is already a category called "${categoryName.toUpperCase()}".`);
  // Close it (the ×): the page's Category list has the new category at once.
  await section.getByRole('button', { name: 'Close' }).click();
  await expect(section).toHaveCount(0);
  await expect(page.getByLabel('Category', { exact: true }).locator('option', { hasText: `${categoryName} (0)` })).toHaveCount(1);

  // Upload a background: it goes into Uploads (Task 95: no upload chooses its category); its Edit… moves it.
  await expect(page.getByRole('group', { name: 'Background actions' }).getByRole('combobox')).toHaveCount(0);
  await expect(page.getByTestId('upload-hint')).toHaveText('Uploads go into Uploads in Settings › Backgrounds. To move one, open Settings › Backgrounds and use its Edit…');
  await page.getByLabel('Choose backgrounds to upload').setInputFiles({ name: `${pictureName}.png`, mimeType: 'image/png', buffer: PNG });
  await expect(page.getByText('Uploaded 1 background.')).toBeVisible();
  const pic = page.getByRole('list', { name: 'Your backgrounds' }).locator(':scope > li').filter({ hasText: pictureName });
  await expect(pic).toBeVisible();
  made.pictureId = (await pic.getAttribute('data-bg-id')) ?? undefined;
  await expect(pic).toContainText('Uploads');
  await pic.getByRole('button', { name: `Edit ${pictureName}` }).click();
  const editPic = page.getByRole('dialog', { name: 'Edit background' });
  await editPic.getByRole('combobox', { name: 'Category' }).selectOption({ label: categoryName });
  await editPic.getByRole('button', { name: /Save/ }).click();
  await expect(editPic).toHaveCount(0);

  // It is in the page's Category list with its count, and choosing it shows the background.
  const filter = page.getByLabel('Category', { exact: true });
  await expect(filter.locator('option', { hasText: `${categoryName} (1)` })).toHaveCount(1);
  await filter.selectOption({ label: `${categoryName} (1)` });
  await expect(pic).toBeVisible();

  // Delete it in the dialog: it holds a background, so it asks where the background goes (Uploads first).
  await filter.selectOption({ index: 0 });
  await addRow.getByRole('button', { name: 'Manage categories' }).click();
  await expect(row).toContainText('1 background');
  await row.getByRole('button', { name: `Delete category ${categoryName}` }).click();
  const dlg = page.getByRole('dialog', { name: `Delete "${categoryName}"?` });
  await expect(dlg).toContainText(`"${categoryName}" has 1 background.`);
  await expect(dlg.getByLabel('Move its backgrounds to')).toHaveValue('uploaded');
  await dlg.getByRole('button', { name: 'Move backgrounds and delete' }).click();
  await expect(dlg).toBeHidden();
  await expect(row).toHaveCount(0);
  made.categoryName = undefined;
  // The delete question opened over the dialog, and the dialog stays open after it.
  await expect(section).toBeVisible();
  await section.getByRole('button', { name: 'Close' }).click();
  await expect(section).toHaveCount(0);
  await expect(pic).toContainText('Uploads');
});

// Task 123: From address's previewed picture, before it is added, has the bigger view on hover, as the
// list's pictures do. The Preview answer is a local stub (the 1×1 PNG above): no internet, nothing added.
test('Settings › Backgrounds › From address: hovering the previewed picture shows the bigger view with its name, before it is added', async ({ page }) => {
  await page.route('**/api/backgrounds/from-address', (route) =>
    route.request().method() === 'POST'
      ? route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ dataUrl: `data:image/png;base64,${PNG.toString('base64')}`, contentType: 'image/png', bytes: PNG.length }) })
      : route.continue()
  );
  await page.goto('/settings/backgrounds');
  await page.getByRole('group', { name: 'Background actions' }).getByRole('button', { name: 'From address' }).click();
  const form = page.getByTestId('background-from-address');
  await form.getByLabel("Background's web address").fill('https://example.invalid/sky.png');
  await form.getByRole('button', { name: 'Preview', exact: true }).click();
  const thumb = form.getByRole('button', { name: 'Preview sky' });
  await expect(thumb).toBeVisible();
  await thumb.hover();
  const pop = page.locator('[data-preview-pop]');
  await expect(pop).toBeVisible();
  await expect(pop).toContainText('sky');
  await expect(pop).toContainText('From address, not added yet');
  await page.keyboard.press('Escape');
  await expect(pop).toHaveCount(0);
});
