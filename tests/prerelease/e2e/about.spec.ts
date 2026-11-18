import { test, expect } from './fixtures';

// The About dialog lists v3's features, each with its icon drawn from the offline bundle
// (no request to the Iconify API), and says nothing about folder shapes or the v2 upgrade.

const FEATURES = [
  'Multiple dashboards', 'Tabbed organisation', 'Drag-and-drop editing', 'Backgrounds & slideshows',
  '8 theme presets', 'Status checks, per tile, with on/off switches above', 'Custom icon uploads', 'Homer / Dashy / Heimdall import',
  'Dashboard QR codes', 'Automatic safety backups', 'Secure sign-in', 'Text size controls',
  'Folders (nested, paged)', 'Network discovery', 'Add to HOPS from any web page', 'Home & away addresses',
  'SSH and note tiles', 'Dead link & duplicate finder', 'Search & keyboard navigation', 'Undo / redo while editing',
  "Add to your phone's home screen", 'Animations (optional)'
];

test('About lists v3 features with offline icons', async ({ page }) => {
  const iconify: string[] = [];
  page.on('request', (r) => {
    if (/iconify\.design|api\.simplesvg|api\.unisvg/.test(r.url())) iconify.push(r.url());
  });
  await page.goto('/');
  await page.getByRole('button', { name: 'About HOPS' }).click();
  const dlg = page.getByRole('dialog', { name: 'HOPS' });
  await expect(dlg).toBeVisible();
  const items = dlg.locator('.features li');
  await expect(items).toHaveText(FEATURES);
  for (let i = 0; i < FEATURES.length; i++) {
    await expect(items.nth(i).locator('svg'), `${FEATURES[i]} has its icon`).toBeVisible();
  }
  await expect(dlg.locator('.features')).not.toContainText(/shape|v2|upgrade/i);
  expect(iconify, 'no icon fetched from the network').toEqual([]);
});

// Task 53: About is the shared dialog, and its Offline copy is one line of normal text beside the data
// folder (never the big version-number style), saying what the copy is for. At phone width it wraps.
test('About: Offline copy is a plain line, not a version box; the dialog wraps at 375 px', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: /^About HOPS/ }).click();
  const dlg = page.getByRole('dialog', { name: 'HOPS' });
  await expect(dlg).toBeVisible();
  await page.setViewportSize({ width: 375, height: 800 });
  await expect(dlg.locator('.version-item')).toHaveCount(2);
  const line = dlg.getByTestId('offline-copy');
  await expect(line).toContainText(/^\s*Offline copy: \S.{20,}/);
  await expect(line.locator('xpath=ancestor::*[contains(@class,"version-info")]')).toHaveCount(0);
  const style = await line.evaluate((e) => ({ family: getComputedStyle(e).fontFamily, weight: getComputedStyle(e).fontWeight }));
  expect(style.family).not.toMatch(/monospace/);
  expect(Number(style.weight)).toBeLessThan(600);
  await expect(line.locator('xpath=following-sibling::p[1]')).toHaveClass(/data-dir/);
  // No sideways scroll in the dialog at phone width.
  const body = dlg.locator('.modal-body');
  expect(await body.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThanOrEqual(0);
  // Closed like every dialog: the × top right (an information dialog has no footer Close).
  await expect(dlg.locator('.modal-footer')).toHaveCount(0);
  await dlg.locator('.modal-header').getByRole('button', { name: 'Close' }).click();
  await expect(dlg).toHaveCount(0);
});
