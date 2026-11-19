import { test, expect, type Page, type Locator, type TestInfo } from './fixtures';
import { getCsrfToken } from '../helpers';

// Task 85 (owner, 2026-11-19): "Add a category" is one row, the Name box on the left (filling the space)
// and Add category on the right; on a narrow width the button wraps under the box, full width. It is
// never clipped, wherever the form is drawn: the three Settings pages at desktop width and at 375 px,
// the icon picker and the background picker. Each check measures the drawn boxes and attaches a
// screenshot of the form.

type Box = { x: number; y: number; width: number; height: number };

async function boxOf(l: Locator): Promise<Box> {
  const b = await l.boundingBox();
  expect(b, 'drawn').toBeTruthy();
  return b!;
}

/** The form's button and box are fully inside the form and the screen; one row, or the button wrapped under the box, full width. */
async function formFits(page: Page, form: Locator, testInfo: TestInfo, label: string, expectWrapped: boolean) {
  await form.scrollIntoViewIfNeeded();
  const input = form.getByLabel('New category name');
  const button = form.getByRole('button', { name: 'Add category' });
  await expect(button).toBeVisible();
  const f = await boxOf(form);
  const i = await boxOf(input);
  const b = await boxOf(button);
  const vw = page.viewportSize()!.width;
  for (const [what, x] of [['the Name box', i], ['Add category', b]] as const) {
    expect(x.x, `${label}: ${what} starts inside the form`).toBeGreaterThanOrEqual(f.x);
    expect(x.x + x.width, `${label}: ${what} ends inside the form`).toBeLessThanOrEqual(f.x + f.width + 0.5);
    expect(x.x + x.width, `${label}: ${what} ends on screen`).toBeLessThanOrEqual(vw + 0.5);
  }
  // Nothing inside the form is cut off: what the form draws fits its own width.
  expect(await form.evaluate((el) => el.scrollWidth <= el.clientWidth + 1), `${label}: no overflow in the form`).toBe(true);
  if (expectWrapped) {
    expect(b.y, `${label}: the button is under the box`).toBeGreaterThanOrEqual(i.y + i.height - 0.5);
    expect(Math.abs(b.width - i.width), `${label}: the button is as wide as the box`).toBeLessThanOrEqual(1);
  } else {
    expect(Math.abs(b.y + b.height - (i.y + i.height)), `${label}: the button is on the box's row`).toBeLessThanOrEqual(2);
    expect(b.x, `${label}: the button is right of the box`).toBeGreaterThanOrEqual(i.x + i.width);
  }
  // No Icon field in the add form.
  await expect(form.getByTestId('icon-summary-text')).toHaveCount(0);
  await testInfo.attach(`${label}.png`, { body: await form.screenshot(), contentType: 'image/png' });
}

const PAGES = [
  ['/settings/icons', 'Your icon categories'],
  ['/settings/backgrounds', 'Your background categories'],
  ['/settings/discovery/detectors', 'Your detector categories']
] as const;

test('Settings pages: Add a category is one row at desktop width, and the button wraps full width at 375 px', async ({ page }, testInfo) => {
  for (const [path, heading] of PAGES) {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(path);
    const s = page.locator('section', { has: page.getByRole('heading', { name: heading, level: 3 }) });
    const form = s.locator('[data-category-add-form]');
    await expect(form).toBeVisible();
    await formFits(page, form, testInfo, `${path} desktop`, false);
    await page.setViewportSize({ width: 375, height: 667 });
    await formFits(page, form, testInfo, `${path} 375px`, true);
  }
});

test('the icon picker: Add a category is one row, fully inside the picker', async ({ page }, testInfo) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/settings/discovery/fingerprints');
  await page.getByRole('button', { name: 'Add fingerprint' }).click();
  await page.getByRole('dialog', { name: 'Add fingerprint' }).getByRole('button', { name: /Choose an icon/ }).click();
  await page.getByRole('dialog', { name: 'Edit icon' }).getByRole('button', { name: /Browse/ }).click();
  const dlg = page.getByRole('dialog', { name: 'Choose an icon' });
  const form = dlg.locator('[data-category-add-form]');
  await expect(form).toBeVisible();
  await formFits(page, form, testInfo, 'icon picker desktop', false);
  await expect(form.getByTestId('category-icon-note')).toHaveText('It gets the folder icon. Change it with Edit… in Settings › Icons.');
});

test('the background picker: Add a category is one row, fully inside the picker', async ({ page, context }, testInfo) => {
  const p = `t85${Date.now().toString(36)}`;
  const dashId = `${p}-dash`;
  const dash = {
    id: dashId, name: `add form ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
    tabs: [{ id: `${p}-tab`, name: 'Main', order: 0, root: { columns: 24, children: [] } }]
  };
  const doc = {
    format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard',
    config: { layoutVersion: 2, dashboards: [dash] }
  };
  const csrf = { 'X-CSRF-Token': await getCsrfToken(context) };
  const r = await page.request.post('/api/config/import', {
    headers: csrf,
    multipart: { file: { name: 't85.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  try {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(`/${p}`);
    await page.locator('[aria-label="Enter edit mode"]').click();
    await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
    await page.getByRole('button', { name: 'Edit dashboard' }).click();
    const dlg = page.getByRole('dialog', { name: 'Edit dashboard' });
    await dlg.getByRole('tab', { name: 'Background' }).click();
    await dlg.getByRole('button', { name: /^Image$/ }).click();
    const form = dlg.locator('[data-category-add-form]');
    await expect(form).toBeVisible();
    await formFits(page, form, testInfo, 'background picker desktop', false);
    await expect(form.getByTestId('category-icon-note')).toHaveText('It gets the folder icon. Change it with Edit… in Settings › Backgrounds.');
    await dlg.getByRole('button', { name: 'Cancel' }).click();
  } finally {
    const cfg = await (await page.request.get('/api/config')).json();
    const rev = cfg.dashboards.find((d: { id: string }) => d.id === dashId)?.revision;
    if (typeof rev === 'number') {
      const d = await page.request.delete(`/api/dashboards/${encodeURIComponent(dashId)}?revision=${rev}`, { headers: csrf });
      expect(d.ok(), `cleanup: delete dashboard: ${d.status()}`).toBeTruthy();
    }
  }
});
