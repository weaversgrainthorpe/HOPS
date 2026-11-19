import { test, expect } from './fixtures';
import { getCsrfToken } from '../helpers';

// Settings › Backgrounds › Your categories (Task 60), in a real browser: add a category, upload a picture
// into it, and see it in the Category list with its count, then delete it (its picture moves to Uploads).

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

test('Settings › Backgrounds: add a category, upload into it, see it in the Category list, delete it', async ({ page }) => {
  const p = `bgc${Date.now().toString(36)}`;
  const categoryName = `Racks ${p}`;
  const pictureName = `Rack ${p}`;

  await page.goto('/settings/backgrounds');
  const section = page.locator('section', { has: page.getByRole('heading', { name: 'Your background categories', level: 3 }) });
  await expect(section).toBeVisible();
  await expect(section.getByText("Built-in categories can't be changed or deleted, but you can use them.")).toBeVisible();

  // Add it.
  await section.getByLabel('New category name').fill(categoryName);
  made.categoryName = categoryName;
  await section.getByRole('button', { name: 'Add category' }).click();
  const row = section.getByRole('list', { name: 'Your background categories' }).getByRole('listitem').filter({ hasText: categoryName });
  await expect(row).toContainText('0 pictures');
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

  // Upload a picture into it.
  const uploadInto = page.getByLabel('Upload into');
  await uploadInto.selectOption({ label: categoryName });
  await page.getByLabel('Choose background pictures to upload').setInputFiles({ name: `${pictureName}.png`, mimeType: 'image/png', buffer: PNG });
  await expect(page.getByText('Uploaded 1 background.')).toBeVisible();
  const pic = page.getByRole('list', { name: 'Your backgrounds' }).locator(':scope > li').filter({ hasText: pictureName });
  await expect(pic).toBeVisible();
  made.pictureId = (await pic.getAttribute('data-bg-id')) ?? undefined;

  // It is in the page's Category list with its count, and choosing it shows the picture.
  const filter = page.getByLabel('Category', { exact: true });
  await expect(filter.locator('option', { hasText: `${categoryName} (1)` })).toHaveCount(1);
  await filter.selectOption({ label: `${categoryName} (1)` });
  await expect(pic).toBeVisible();
  await expect(row).toContainText('1 picture');

  // Delete it: it holds a picture, so it asks where the picture goes (Uploads first).
  await filter.selectOption({ index: 0 });
  await row.getByRole('button', { name: `Delete category ${categoryName}` }).click();
  const dlg = page.getByRole('dialog', { name: `Delete "${categoryName}"?` });
  await expect(dlg).toContainText(`"${categoryName}" has 1 picture.`);
  await expect(dlg.getByLabel('Move its pictures to')).toHaveValue('uploaded');
  await dlg.getByRole('button', { name: 'Move pictures and delete' }).click();
  await expect(dlg).toBeHidden();
  await expect(row).toHaveCount(0);
  made.categoryName = undefined;
  await expect(pic).toContainText('Uploads');
});
