import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, openDiscovery } from '../helpers';

// Task 138: Your domain, in a real browser. It is set in one place, Settings › Global settings › Discovery:
// saved, it is there after a reload; a bad value is refused on the row, saying what to fix. Settings › Discovery
// only says what is set, with a link there. Only the throwaway test HOPS is contacted: saving a domain makes no
// request to it.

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

const row = (p: Page) => p.locator('[data-setting="discovery.domain"]');
const box = (p: Page) => p.locator('#setting-discovery\\.domain');
const line = (p: Page) => p.getByTestId('domain-line');

test('Your domain: set in Global settings, refused with how to fix it, kept after a reload, said on Discovery', async ({ page, context }) => {
  await clearDomain(page, context);
  await openDiscovery(page);
  await expect(line(page)).toHaveText("To have scans try each machine's name under your own domain, set Your domain in Settings › Global settings › Discovery.");
  await expect(page.getByTestId('domain-setting')).toHaveCount(0); // nothing to edit on this page

  // The line's link opens the row, in the same tab.
  await line(page).getByRole('link', { name: 'Settings › Global settings › Discovery' }).click();
  await expect(page).toHaveURL(/\/settings\/global#discovery$/);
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

  await openDiscovery(page);
  await expect(line(page)).toHaveText("Your domain: example.com — scans try each machine's name there. Change it in Settings › Global settings › Discovery.");
});
