import { test, expect, type Page } from './fixtures';
import { getCsrfToken } from '../helpers';
import type { CategoryList, DiscoveryCategoriesAnswer, PictureList } from '../../../frontend/src/lib/generated/wire';

// Settings › Discovery › Detectors' Manage categories dialog (Tasks 63 and 96), in a real browser: add a
// category with an icon (owner ruling AI3), edit its name and icon in the one Edit category dialog, put
// a detector in it, then delete the category, moving its uses to Other. No scan
// is started, so nothing touches the LAN. Everything made is cleaned up.
// Task 82 and Task 87: every category, of every kind, can have its own icon (optional): icon and
// background categories are added and edited with the same form and dialog, a new one starts with no
// icon, and an upload in a category's icon editor goes straight into Uploads with no question.

let made: { detectorId?: string; categoryName?: string } = {};

test.afterEach(async ({ page, context }) => {
  const { detectorId, categoryName } = made;
  made = {};
  const csrf = { 'X-CSRF-Token': await getCsrfToken(context) };
  if (detectorId) await page.request.delete(`/api/discovery/detectors/${encodeURIComponent(detectorId)}?withResults=1`, { headers: csrf });
  if (categoryName) {
    const r = (await (await page.request.get('/api/discovery/categories')).json()) as DiscoveryCategoriesAnswer;
    const c = r.categories.find((x) => x.name === categoryName);
    if (c) await page.request.delete(`/api/discovery/categories/${encodeURIComponent(c.ref)}?moveTo=other`, { headers: csrf });
  }
});

// THE Manage categories dialog (Task 96): the button beside Add detector opens it.
const section = (page: Page) => page.getByRole('dialog', { name: 'Discovery categories' });
async function openManager(page: Page) {
  const actions = page.locator('.section-header .section-actions');
  await expect(actions.getByRole('button').last()).toHaveText(/Add detector/);
  await actions.getByRole('button', { name: 'Manage categories' }).click();
  await expect(section(page)).toBeVisible();
}

test('Discovery: add a category, set its icon in the Edit… that opens, edit it, use it on a detector, delete it moving its uses to Other', async ({ page }) => {
  const p = `dc${Date.now().toString(36)}`;
  const firstName = `Bench ${p}`;
  const categoryName = `Lab ${p}`;
  const detName = `E2E lab detector ${p}`;

  // Add it, on the Detectors page.
  await page.goto('/settings/discovery/detectors');
  // No categories section on the page: only the dialog has it.
  await expect(page.locator('[data-category-add-form]')).toHaveCount(0);
  await openManager(page);
  const s = section(page);
  await expect(s.getByRole('list', { name: 'Built-in categories' }).getByRole('listitem').first()).toHaveText('Other');
  await expect(s.getByText("Built-in categories can't be changed or deleted, but you can use them.")).toBeVisible();
  // The add form (Task 85): one row, Name then Add category; no Icon field.
  const form = s.locator('[data-category-add-form]');
  await expect(form.getByTestId('icon-summary-text')).toHaveCount(0);
  await form.getByLabel('New category name').fill(firstName);
  made.categoryName = firstName;
  await form.getByRole('button', { name: 'Add category' }).click();
  // THE Edit category dialog opens straight away on the new one, with No icon (Task 87); one is chosen there.
  let edit = page.getByRole('dialog', { name: 'Edit category' });
  await expect(edit.getByLabel('Name', { exact: true })).toHaveValue(firstName);
  await expect(edit.getByTestId('icon-summary-text')).toHaveText('No icon');
  await edit.getByRole('button', { name: /Choose an icon/ }).click();
  // The icon editor's title says what the icon is for (Task 82).
  let iconDlg = page.getByRole('dialog', { name: `Icon for detector category "${firstName}"` });
  await iconDlg.getByRole('combobox', { name: /^Icon name/ }).fill('mdi:flask');
  await iconDlg.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(iconDlg).toHaveCount(0);
  await expect(edit.getByTestId('icon-summary-text')).toHaveText('Built-in icon: flask');
  await edit.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(edit).toHaveCount(0);
  const list = s.getByRole('list', { name: 'Your categories' });
  const firstRow = list.getByRole('listitem').filter({ hasText: firstName });
  await expect(firstRow).toContainText('0 detectors · 0 scan results');
  await expect(firstRow.locator('[data-category-icon]')).toHaveAttribute('data-category-icon', 'mdi:flask');
  await expect(firstRow.getByRole('button')).toHaveText(['Edit…', 'Delete']);

  // Edit…: one dialog with Name and Icon, Cancel and Save.
  await s.getByRole('button', { name: `Edit category ${firstName}` }).click();
  edit = page.getByRole('dialog', { name: 'Edit category' });
  await expect(edit.getByRole('button', { name: 'Cancel' })).toBeVisible();
  await edit.getByLabel('Name', { exact: true }).fill(categoryName);
  await edit.getByRole('button', { name: /Edit icon/ }).click();
  iconDlg = page.getByRole('dialog', { name: `Icon for detector category "${categoryName}"` });
  await iconDlg.getByRole('combobox', { name: /^Icon name/ }).fill('mdi:test-tube');
  await iconDlg.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(iconDlg).toHaveCount(0);
  await expect(edit.getByTestId('icon-summary-text')).toHaveText('Built-in icon: test tube');
  await edit.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(edit).toHaveCount(0);
  made.categoryName = categoryName;
  const row = list.getByRole('listitem').filter({ hasText: categoryName });
  await expect(row.locator('[data-category-icon]')).toHaveAttribute('data-category-icon', 'mdi:test-tube');
  // The server keeps it: a reload (with the dialog's address) shows the same.
  await page.goto('/settings/discovery/detectors?manage=categories');
  await expect(row.locator('[data-category-icon]')).toHaveAttribute('data-category-icon', 'mdi:test-tube');

  // A built-in's name is refused in plain words.
  await form.getByLabel('New category name').fill('media');
  await s.getByRole('button', { name: 'Add category' }).click();
  await expect(form.getByRole('alert')).toHaveText('There is already a category called "media".');

  // Use it on a new detector.
  await page.goto('/settings/discovery/detectors');
  await page.getByRole('button', { name: 'Add detector' }).click();
  const dlg = page.getByRole('dialog').filter({ has: page.getByLabel(/^Ports/) });
  await dlg.getByLabel(/^Name/).fill(detName);
  await dlg.getByLabel(/^Ports/).fill('8123');
  await dlg.getByLabel(/^Title contains/).fill(`lab-title-${p}`);
  const cat = dlg.getByLabel('Category');
  await expect(cat.locator('option').first()).toHaveText('Other');
  await cat.selectOption({ label: categoryName });
  // Inside the dialog it is plain text: following a link would throw away the dialog's changes (Task 123).
  await expect(dlg.locator('[data-manage-link="discovery-categories"]')).toHaveText('Categories are managed in Settings › Discovery › Detectors › Manage categories.');
  await expect(dlg.locator('[data-manage-link="discovery-categories"] a')).toHaveCount(0);
  await dlg.getByRole('button', { name: 'Create' }).click();
  await expect(dlg).toHaveCount(0);
  const detRow = page.locator('tbody.detector').filter({ hasText: detName });
  await expect(detRow).toContainText(categoryName);
  made.detectorId = (await detRow.getAttribute('data-detector-id')) ?? undefined;

  // Delete the category: it asks where the detector goes, with Other chosen.
  await page.goto('/settings/discovery/detectors');
  await openManager(page);
  await expect(row).toContainText('1 detector ·');
  await s.getByRole('button', { name: `Delete category ${categoryName}` }).click();
  const del = page.getByRole('dialog', { name: `Delete "${categoryName}"?` });
  await expect(del).toContainText(`"${categoryName}" is used by 1 detector.`);
  await expect(del.getByLabel('Move what uses it to')).toHaveValue('other');
  await del.getByRole('button', { name: 'Move them and delete' }).click();
  await expect(del).toHaveCount(0);
  await expect(page.getByText(`Deleted "${categoryName}"; what used it moved to "Other"`)).toBeVisible();
  await expect(row).toHaveCount(0);
  // Closing it reads the detectors again and takes the request off the address.
  await s.getByRole('button', { name: 'Close' }).click();
  await expect(s).toHaveCount(0);

  // The detector is now in Other.
  await page.goto('/settings/discovery/detectors');
  await expect(page.locator('tbody.detector').filter({ hasText: detName })).toContainText('Other');
});

// A press on the icon editor's Save takes the focus from the name box on the way DOWN. Closing the suggestions
// then took away the "Loading…" line under the box, so the short dialog's buttons moved up under the pointer, the
// release landed below Save, and Save did nothing, with no word (the test above failed this way about one run in
// six, Task R3.7c c13). The suggestions' read is held here, so "Loading…" is still showing when Save is pressed,
// near its lower edge, as a person may press it.
test("the icon editor's Save, pressed while the suggestions are still loading, saves: nothing moves under the pointer", async ({ page }) => {
  const name = `Held ${Date.now().toString(36)}`;
  const csrf = { 'X-CSRF-Token': await getCsrfToken(page.context()) };
  const r = await page.request.post('/api/discovery/categories', { headers: csrf, data: { name } });
  expect(r.ok(), `add the category: ${r.status()} ${await r.text()}`).toBeTruthy();
  made.categoryName = name;
  let release!: () => void;
  const held = new Promise<void>((done) => (release = done));
  const suggestRead = /\/api\/icons\?.*\bq=/;
  await page.route(suggestRead, async (route) => { await held; await route.continue(); });

  await page.goto('/settings/discovery/detectors');
  await openManager(page);
  await section(page).getByRole('button', { name: `Edit category ${name}` }).click();
  const edit = page.getByRole('dialog', { name: 'Edit category' });
  await edit.getByRole('button', { name: /Choose an icon/ }).click();
  const iconDlg = page.getByRole('dialog', { name: `Icon for detector category "${name}"` });
  await iconDlg.getByRole('combobox', { name: /^Icon name/ }).fill('mdi:test-tube');
  await expect(iconDlg.locator('#icon-suggest-status')).toHaveText('Loading…');
  const save = iconDlg.getByRole('button', { name: 'Save', exact: true });
  const box = await save.boundingBox();
  expect(box, 'the Save button is drawn').toBeTruthy();
  await save.click({ position: { x: box!.width / 2, y: box!.height - 4 } });
  await expect(iconDlg).toHaveCount(0);
  await expect(edit.getByTestId('icon-summary-text')).toHaveText('Built-in icon: test tube');
  // The held read is let go and answered, so nothing is left waiting when the test ends.
  const answered = page.waitForResponse((res) => suggestRead.test(res.url()));
  release();
  await answered;
});

// Task 82 and Task 87: icon and background categories can have icons too (optional), added and edited exactly as above. An icon
// category and a background category may share a name (the lists are independent). An upload made in a
// category's icon editor lands in Uploads in Settings › Icons, with no question, and becomes its icon. Since rework
// 3.4 the icon and background categories are the category tables: GET answers {categories, max}, each category by
// its ref with its icon as an entry (ref "" when it has none); yours are deleted by pointer.
const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==', 'base64');

let madeKinds: { iconCat?: string; bgCat?: string; iconRefs: string[]; iconed?: { kind: 'icon' | 'background'; name: string } } = { iconRefs: [] };

/** A kind's categories (the category tables, rework 3.4). */
async function categoriesOf(page: Page, base: string) {
  const r = await page.request.get(base);
  expect(r.ok(), `read ${base}: ${r.status()}`).toBeTruthy();
  return ((await r.json()) as CategoryList).categories;
}

/** Deletes a category of yours by name, its pictures moving to Uploads. */
async function deleteCategory(page: Page, kind: 'icon' | 'background', name: string, csrf: Record<string, string>) {
  const base = kind === 'icon' ? '/api/icon-categories' : '/api/backgrounds/categories';
  const c = (await categoriesOf(page, base)).find((x) => x.name === name);
  if (!c) return;
  const r = await page.request.delete(`${base}/${encodeURIComponent(c.ref)}?moveTo=${kind === 'icon' ? 'uploads' : 'uploaded'}`, { headers: csrf });
  expect(r.ok(), `cleanup: delete ${kind} category ${name}: ${r.status()} ${await r.text()}`).toBeTruthy();
}

test.afterEach(async ({ page, context }) => {
  const { iconCat, bgCat, iconRefs, iconed } = madeKinds;
  madeKinds = { iconRefs: [] };
  const csrf = { 'X-CSRF-Token': await getCsrfToken(context) };
  if (iconed) await deleteCategory(page, iconed.kind, iconed.name, csrf);
  if (iconCat) await deleteCategory(page, 'icon', iconCat, csrf);
  if (bgCat) await deleteCategory(page, 'background', bgCat, csrf);
  for (const ref of iconRefs) {
    const r = await page.request.delete(`/api/icons/${encodeURIComponent(ref)}?clear=1`, { headers: csrf });
    expect(r.ok(), `cleanup: delete icon ${ref}: ${r.status()} ${await r.text()}`).toBeTruthy();
  }
});

const kindSection = (page: Page, kind: 'icon' | 'background') =>
  page.getByRole('dialog', { name: kind === 'icon' ? 'Icon categories' : 'Background categories' });

for (const kind of ['icon', 'background'] as const) {
  test(`Settings › ${kind === 'icon' ? 'Icons' : 'Backgrounds'}: add a category, Edit… opens to set its icon, upload its icon (into Uploads, no question)`, async ({ page }) => {
    const p = `${kind[0]}k${Date.now().toString(36)}`;
    // The same name in both lists, on purpose: they are independent.
    const name = `Same ${p}`;
    const picName = `caticon-${p}`;

    // The other kind already has a category with this name: it does not stop this one.
    const other = kind === 'icon' ? '/api/backgrounds/categories' : '/api/icon-categories';
    const csrf = { 'X-CSRF-Token': await getCsrfToken(page.context()) };
    const r = await page.request.post(other, { headers: csrf, data: kind === 'icon' ? { name } : { name, icon: 'mdi:folder' } });
    expect(r.status(), await r.text()).toBe(200);
    if (kind === 'icon') madeKinds.bgCat = name;
    else madeKinds.iconCat = name;
    // A category with an icon in the same list, so a row with no icon can be lined up against it.
    const iconedName = `Iconed ${p}`;
    const r2 = await page.request.post(kind === 'icon' ? '/api/icon-categories' : '/api/backgrounds/categories', {
      headers: csrf, data: { name: iconedName, icon: 'mdi:beach' }
    });
    expect(r2.status(), await r2.text()).toBe(200);
    madeKinds.iconed = { kind, name: iconedName };

    await page.goto(kind === 'icon' ? '/settings/icons' : '/settings/backgrounds');
    await page.getByRole('button', { name: 'Manage categories' }).click();
    const s = kindSection(page, kind);
    await expect(s).toBeVisible();
    // Add a category (Task 85): one row, Name then Add category; it starts with no icon (Task 87).
    const form = s.locator('[data-category-add-form]');
    await expect(form.getByTestId('icon-summary-text')).toHaveCount(0);
    await form.getByLabel('New category name').fill(name);
    if (kind === 'icon') madeKinds.iconCat = name;
    else madeKinds.bgCat = name;
    await form.getByRole('button', { name: 'Add category' }).click();
    const list = s.getByRole('list', { name: 'Your categories' });
    const row = list.getByRole('listitem').filter({ hasText: name });
    await expect(row.locator('[data-category-icon]')).toHaveAttribute('data-category-icon', '');
    await expect(row.locator('[data-category-icon]')).toHaveAttribute('data-no-icon', '');

    // THE Edit category dialog opens straight away on it, with No icon; Cancel leaves it with none.
    let edit = page.getByRole('dialog', { name: 'Edit category' });
    await expect(edit.getByLabel('Name', { exact: true })).toHaveValue(name);
    await expect(edit.getByTestId('icon-summary-text')).toHaveText('No icon');
    await edit.getByRole('button', { name: 'Cancel' }).click();
    await expect(edit).toHaveCount(0);
    await expect(row.locator('[data-category-icon]')).toHaveAttribute('data-category-icon', '');
    // The names still line up: the no-icon row's name starts where the others' do (an icon-wide space).
    const nameX = async (li: typeof row) => (await li.locator('.cat-name').boundingBox())!.x;
    const iconedRow = list.getByRole('listitem').filter({ hasText: `Iconed ${p}` });
    await expect(iconedRow.locator('[data-category-icon]')).toHaveAttribute('data-category-icon', 'mdi:beach');
    expect(Math.abs((await nameX(row)) - (await nameX(iconedRow)))).toBeLessThan(1);

    // Edit…: Name and Icon; upload a picture in the icon editor.
    await s.getByRole('button', { name: `Edit category ${name}` }).click();
    edit = page.getByRole('dialog', { name: 'Edit category' });
    await edit.getByRole('button', { name: /Choose an icon/ }).click();
    const iconDlg = page.getByRole('dialog', { name: `Icon for ${kind} category "${name}"` });
    // The one upload line everywhere (R3.4 review ruling B5).
    await expect(iconDlg.getByTestId('icon-upload-hint')).toContainText('Uploads go into Uploads in Settings › Icons. To move one, open Settings › Icons and use its Edit…');
    await iconDlg.getByLabel('Upload custom icon image').setInputFiles({ name: `${picName}.png`, mimeType: 'image/png', buffer: PNG });
    await expect(page.getByText(`Uploaded "${picName}" to`)).toBeVisible();
    // No question about which icon category it goes in: only the three dialogs are open (Manage
    // categories, Edit category and the icon editor, each over the one before).
    await expect(page.getByRole('dialog')).toHaveCount(3);
    // One of your icons now, in Uploads (the one list's Source Yours, searched by its name).
    const res = await page.request.get(`/api/icons?source=yours&q=${encodeURIComponent(picName)}`);
    expect(res.ok(), `read the icon list: ${res.status()}`).toBeTruthy();
    const pic = ((await res.json()) as PictureList).rows.find((i) => i.name === picName);
    expect(pic, 'the uploaded icon').toBeTruthy();
    madeKinds.iconRefs.push(pic!.entry.ref);
    expect(pic!.entry.ref).toMatch(/^yours:\d+$/);
    expect(pic!.category).toBe('uploads');
    await iconDlg.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(iconDlg).toHaveCount(0);
    await edit.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(edit).toHaveCount(0);
    // The row shows the uploaded picture (the category holds its pointer), after a reload too (the server kept it).
    await expect(row.locator('[data-category-icon]')).toHaveAttribute('data-category-icon', pic!.entry.ref);
    await expect(row.locator('[data-category-icon] img')).toBeVisible();
    await page.reload();
    await page.getByRole('button', { name: 'Manage categories' }).click();
    await expect(row.locator('[data-category-icon]')).toHaveAttribute('data-category-icon', pic!.entry.ref);
    await expect(row.locator('[data-category-icon] img')).toBeVisible();

    // The other kind's category of the same name is untouched.
    const others = await categoriesOf(page, other);
    expect(others.find((c) => c.name === name)?.icon.ref).toBe(kind === 'icon' ? '' : 'mdi:folder');

    // Deleting the picture (Settings › Icons) now lists the category in the in-use question; Locate opens
    // its Settings page's Manage categories dialog, with the category marked (Task 96).
    await page.goto('/settings/icons');
    await page.getByRole('searchbox', { name: 'Search', exact: true }).fill(picName);
    await page.getByRole('button', { name: `Delete ${picName}` }).click();
    const del = page.getByRole('dialog', { name: /^Delete ".*"\?$/ });
    const places = del.getByRole('list', { name: 'Where it is used' });
    const where = kind === 'icon' ? `Icon category "${name}" in Settings › Icons` : `Background category "${name}" in Settings › Backgrounds`;
    await expect(places.locator('.where')).toHaveText([where]);
    await places.getByRole('button', { name: 'Locate' }).click();
    // Locate closes the question (Task 87 fix round 1), also when the place is on this same page.
    await expect(del).toHaveCount(0);
    await expect(page).toHaveURL(kind === 'icon' ? /\/settings\/icons\?manage=categories&category=/ : /\/settings\/backgrounds\?manage=categories&category=/);
    await expect(kindSection(page, kind).getByRole('list', { name: 'Your categories' }).getByRole('listitem').filter({ hasText: name })).toBeVisible();
    // Only the dialog is open: the question stayed closed.
    await expect(page.getByRole('dialog')).toHaveCount(1);

    // No icon (Task 87): Edit… › No icon › Save stores an empty icon; the row then shows no picture.
    const s2 = kindSection(page, kind);
    await s2.getByRole('button', { name: `Edit category ${name}` }).click();
    const edit2 = page.getByRole('dialog', { name: 'Edit category' });
    await edit2.getByRole('button', { name: 'No icon' }).click();
    await expect(edit2.getByTestId('icon-summary-text')).toHaveText('No icon');
    await edit2.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(edit2).toHaveCount(0);
    const row2 = s2.getByRole('list', { name: 'Your categories' }).getByRole('listitem').filter({ hasText: name });
    await expect(row2.locator('[data-category-icon]')).toHaveAttribute('data-no-icon', '');
    const mine = await categoriesOf(page, kind === 'icon' ? '/api/icon-categories' : '/api/backgrounds/categories');
    expect(mine.find((c) => c.name === name)?.icon.ref).toBe('');
  });
}
