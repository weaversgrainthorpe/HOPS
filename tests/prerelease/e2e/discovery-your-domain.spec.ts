import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, openDiscovery } from '../helpers';

// Task 138: Settings › Discovery › Your domain, in a real browser. Saved, it is there after a reload (and on
// Settings › Global settings › Discovery, the same setting); a bad value is refused on the row, saying what to
// fix. Only the throwaway test HOPS is contacted: saving a domain makes no request to it.

async function clearDomain(page: Page, context: BrowserContext) {
  const r = await page.request.put('/api/settings/discovery.domain', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context), 'Content-Type': 'application/json' },
    data: { value: '' }
  });
  expect(r.ok(), await r.text()).toBeTruthy();
}

test.afterEach(async ({ page, context }) => {
  await clearDomain(page, context);
});

const row = (p: Page) => p.getByTestId('domain-setting');
const box = (p: Page) => row(p).getByLabel('Your domain');

test('Your domain: saved, it shows after a reload; a bad value is refused with how to fix it', async ({ page, context }) => {
  await clearDomain(page, context);
  await openDiscovery(page);
  await expect(box(page)).toHaveValue('');
  await expect(box(page)).toHaveAttribute('placeholder', 'e.g. example.com');
  await expect(row(page)).toContainText('A scan then tries https://<machine name>.<your domain>/');

  // A bad value: refused on the row, the edit kept.
  await box(page).fill('https://example.com/');
  await row(page).getByRole('button', { name: /^Save/ }).click();
  await expect(row(page).getByRole('alert')).toContainText('without https:// in front');
  await expect(box(page)).toHaveValue('https://example.com/');

  // A good one, typed with capitals: saved as HOPS keeps it.
  await box(page).fill('Example.COM');
  await row(page).getByRole('button', { name: /^Save/ }).click();
  await expect(box(page)).toHaveValue('example.com');
  await expect(row(page).getByRole('alert')).toHaveCount(0);

  await page.reload();
  await expect(box(page)).toHaveValue('example.com');
  await expect(row(page).getByRole('button', { name: /^Save/ })).toBeDisabled();

  // The same setting on Settings › Global settings › Discovery.
  await page.goto('/settings/global#discovery');
  await expect(page.locator('#setting-discovery\\.domain')).toHaveValue('example.com');
});
