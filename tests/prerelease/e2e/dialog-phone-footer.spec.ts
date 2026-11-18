import { test, expect, type Page, type Locator } from './fixtures';

// Task 53 fix round 1 (I2): on a phone (375×667), a tall dialog on the shared Modal fits the screen,
// footer included: its buttons are fully on screen and can be clicked. About, Theme settings and the
// icon picker moved onto Modal in Task 53. Each is opened at desktop width (where its button is),
// then the screen is made phone-sized.

const W = 375;
const H = 667;

async function footerFits(page: Page, dlg: Locator, button: string) {
  await page.setViewportSize({ width: W, height: H });
  const btn = dlg.locator('.modal-footer').getByRole('button', { name: button, exact: true });
  await expect(btn).toBeVisible();
  // Let the resize settle, then check the button's whole box is inside the screen.
  await expect.poll(async () => {
    const b = await btn.boundingBox();
    return !!b && b.y >= 0 && b.x >= 0 && b.y + b.height <= H && b.x + b.width <= W;
  }, `${button} is fully on screen`).toBe(true);
  // Clickable where it is drawn: nothing covers it (a trial click needs it to receive the pointer).
  await btn.click({ trial: true });
  return btn;
}

test('About: its × (top right, no footer Close) is on screen and clickable on a phone', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: /^About HOPS/ }).click();
  const dlg = page.getByRole('dialog', { name: 'HOPS' });
  const close = dlg.locator('.modal-header').getByRole('button', { name: 'Close' });
  await expect(close).toBeInViewport({ ratio: 1 });
  await close.click();
  await expect(dlg).toHaveCount(0);
});

test('Theme settings: Cancel and Save in the footer are on screen and clickable on a phone', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: 'Theme settings' }).click();
  const dlg = page.getByRole('dialog', { name: 'Theme settings' });
  await footerFits(page, dlg, 'Save');
  const cancel = await footerFits(page, dlg, 'Cancel');
  await cancel.click();
  await expect(dlg).toHaveCount(0);
});

test('icon picker: a click chooses, so no footer and no Cancel; its × is on screen and closes it on a phone (Task 68b)', async ({ page }) => {
  await page.goto('/settings/discovery/fingerprints');
  await page.getByRole('button', { name: 'Add fingerprint' }).click();
  // THE icon field: Choose an icon opens the one icon editor; Browse opens the picker inside it.
  await page.getByRole('dialog', { name: 'Add fingerprint' }).getByRole('button', { name: /Choose an icon/ }).click();
  await page.getByRole('dialog', { name: 'Edit icon' }).getByRole('button', { name: /Browse/ }).click();
  const dlg = page.getByRole('dialog', { name: 'Choose an icon' });
  await expect(dlg).toBeVisible();
  await expect(dlg.locator('.modal-footer')).toHaveCount(0);
  await expect(dlg.getByRole('button', { name: 'Cancel' })).toHaveCount(0);
  await page.setViewportSize({ width: W, height: H });
  const close = dlg.locator('.modal-header').getByRole('button', { name: 'Close' });
  await expect(close).toBeInViewport({ ratio: 1 });
  await close.click();
  await expect(dlg).toHaveCount(0);
});
