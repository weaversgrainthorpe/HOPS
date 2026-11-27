import { test, expect } from './fixtures';
import type { Page } from '@playwright/test';

// About HOPS's latest-version line and the dot on ⓘ (Task 57, on demand only since 66b). HOPS asks GitHub
// only when Check now is pressed, and no test presses it for real: the endpoint's answers are mocked in the browser.

const NEWER = {
  state: 'newer',
  current: '3.2.0',
  latest: '3.2.1',
  url: 'https://github.com/weaversgrainthorpe/HOPS/releases/tag/v3.2.1',
  checkedAt: new Date().toISOString(),
  stale: false
};
const CURRENT = { ...NEWER, state: 'current', latest: '3.2.0', url: 'https://github.com/weaversgrainthorpe/HOPS/releases/tag/v3.2.0' };

async function answerWith(page: Page, body: object) {
  await page.route('**/api/version/latest', (route) =>
    route.request().method() === 'GET'
      ? route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) })
      : route.abort()
  );
}

/** Where each button in the bar's right-hand group is. */
async function barBoxes(page: Page) {
  return page.locator('.nav-right > *:visible').evaluateAll((els) =>
    els.map((e) => {
      const r = e.getBoundingClientRect();
      return `${e.className.split(' ')[0]}@${Math.round(r.x)},${Math.round(r.y)},${Math.round(r.width)}x${Math.round(r.height)}`;
    })
  );
}

test('a signed-in admin sees the dot and the line; nothing in the bar moves', async ({ page }) => {
  await answerWith(page, CURRENT);
  await page.goto('/');
  const plain = page.getByRole('button', { name: 'About HOPS', exact: true });
  await expect(plain).toBeVisible();
  await expect(page.getByTestId('newer-dot')).toHaveCount(0);
  // The bar is measured once the dashboard is in it (its Home/Away and pencil come with the dashboard).
  await expect(page.locator('.tab-canvas [data-node-id]').first()).toBeVisible();
  await expect(page.locator('.navbar .edit-toggle')).toBeVisible();
  const before = await barBoxes(page);

  await page.unroute('**/api/version/latest');
  await answerWith(page, NEWER);
  await page.reload();
  const about = page.getByRole('button', { name: 'About HOPS — a newer version is available', exact: true });
  await expect(about).toBeVisible();
  await expect(about.getByTestId('newer-dot')).toBeVisible();
  await expect(page.locator('.tab-canvas [data-node-id]').first()).toBeVisible();
  await expect(page.locator('.navbar .edit-toggle')).toBeVisible();
  expect(await barBoxes(page), 'the dot is an overlay: the bar does not move').toEqual(before);

  await about.click();
  const dlg = page.getByRole('dialog', { name: 'HOPS' });
  const line = dlg.getByTestId('latest-version');
  await expect(line).toContainText('A newer HOPS is available: 3.2.1.');
  const link = line.getByRole('link', { name: "What's new and how to upgrade →" });
  await expect(link).toHaveAttribute('href', NEWER.url);
  await expect(link).toHaveAttribute('target', '_blank');
  await expect(line).toContainText(/Checked \d/);
  await expect(dlg.getByRole('button', { name: 'Check now' })).toBeVisible();
});

test('before any check: HOPS says it does not check by itself, and there is no dot', async ({ page }) => {
  await answerWith(page, { state: 'never', current: '3.2.0', stale: false });
  await page.goto('/');
  await expect(page.getByRole('button', { name: 'About HOPS', exact: true })).toBeVisible();
  await expect(page.getByTestId('newer-dot')).toHaveCount(0);
  await page.getByRole('button', { name: 'About HOPS', exact: true }).click();
  const line = page.getByRole('dialog', { name: 'HOPS' }).getByTestId('latest-version');
  await expect(line).toContainText("HOPS doesn't check by itself. Check now asks GitHub for the latest version");
  await expect(line).toContainText("GitHub sees this server's IP address");
});

test("a viewer has About, but never sees the dot, the newer-version line or Check now", async ({ browser }) => {
  const ctx = await browser.newContext({
    baseURL: test.info().project.use.baseURL, serviceWorkers: 'block', storageState: { cookies: [], origins: [] }
  });
  const page = await ctx.newPage();
  await answerWith(page, NEWER);
  await page.goto('/');
  await expect(page.getByRole('navigation').first()).toBeVisible();
  await expect(page.getByTestId('newer-dot')).toHaveCount(0);
  // About is for everyone (Task 193), with its plain name: the dot and "a newer version" are the admin's.
  await expect(page.getByRole('button', { name: 'About HOPS', exact: true })).toBeVisible();
  await expect(page.getByTestId('latest-version')).toHaveCount(0);
  await page.getByRole('button', { name: 'About HOPS', exact: true }).click();
  const dlg = page.getByRole('dialog', { name: 'HOPS' });
  await expect(dlg).toBeVisible();
  await expect(dlg.getByRole('button', { name: 'Check now' })).toHaveCount(0);
  // Owner 2026-11-27: "A visitor's About shows which version this is, and nothing about checking for newer
  // versions, which only the admin can do."
  await expect(dlg.locator('.version-item').first()).toBeVisible();
  await expect(dlg.getByTestId('latest-version')).toHaveCount(0);
  await expect(dlg).not.toContainText('3.2.1');
  await ctx.close();
});
