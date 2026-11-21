import { test, expect, type Page, type Locator, type TestInfo } from './fixtures';

// Task 85 (owner, 2026-11-19): "Add a category" is one row, the Name box on the left (filling the space)
// and Add category on the right; on a narrow width (a box under 14rem) the button wraps under the box, full width. It is
// never clipped, wherever the form is drawn: the Manage categories dialog of the three Settings pages
// (Task 96, opened here by its address, ?manage=categories) at desktop width and at 720 px, the narrowest
// Settings
// (the pickers have no add form since Task 90: picker-uploads.spec.ts). Each check measures the drawn
// boxes and attaches a screenshot of the form.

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
  ['/settings/icons', 'Icon categories'],
  ['/settings/backgrounds', 'Background categories'],
  ['/settings/discovery/detectors', 'Discovery categories']
] as const;

test('Settings pages: Add a category is one row at desktop width and at 720 px, never clipped', async ({ page }, testInfo) => {
  for (const [path, title] of PAGES) {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(`${path}?manage=categories`);
    const dlg = page.getByRole('dialog', { name: title });
    const form = dlg.locator('[data-category-add-form]');
    await expect(form).toBeVisible();
    await formFits(page, form, testInfo, `${path} desktop`, false);
    await page.setViewportSize({ width: 720, height: 667 });
    // 720 px, the narrowest Settings (narrower shows a panel instead, Task 109): the dialog still has room for
    // one row, never clipped. (The wrap under the box, for a box under 14rem, no longer arises in Settings.)
    await formFits(page, form, testInfo, `${path} 720px`, false);
  }
});
