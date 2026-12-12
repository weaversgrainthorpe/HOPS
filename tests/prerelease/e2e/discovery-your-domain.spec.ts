import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, openDiscovery, startScan } from '../helpers';

// Tasks 138 and 140: Your domain, in a real browser. It is typed for each scan on Settings › Discovery › New scan
// (owner ruling, Task 140): the box starts with the domain the last network scan used; a bad value is refused under
// the box, saying what to fix, and no scan starts; a good one is kept by the scan (its results say it) and
// remembered for the next form. It is not on Global settings, and Settings › Discovery no longer points there.
// Only the throwaway test HOPS is contacted: the one scan started is of this computer only (127.0.0.1), Listen
// only, and cancelled at once; the address suggestion is answered here, so no real network is ever shown.

async function setRemembered(page: Page, context: BrowserContext, value: string) {
  const r = await page.request.put('/api/settings/discovery.domain', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context), 'Content-Type': 'application/json' },
    data: { value }
  });
  expect(r.ok(), await r.text()).toBeTruthy();
}

/** When the latest scan started (null: no scan): a scan that starts changes it. */
async function latestStarted(page: Page): Promise<string | null> {
  const r = await page.request.get('/api/discovery/scan');
  expect(r.ok(), `the latest scan: ${r.status()}`).toBeTruthy();
  return (await r.json()).scan?.startedAt ?? null;
}

test.afterEach(async ({ page, context }) => {
  await setRemembered(page, context, '');
});

const box = (p: Page) => p.locator('#domain');
const start = (p: Page) => p.getByRole('button', { name: /^Start scan/ });

async function openNewScan(page: Page) {
  await page.route('**/api/discovery/suggest-cidr', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ cidr: '127.0.0.1/32' }) })
  );
  await page.goto('/settings/discovery/new');
  await expect(page.getByRole('heading', { name: 'New discovery scan', level: 2 })).toBeVisible();
  await expect(page.locator('.chips code')).toHaveText(['127.0.0.1/32']);
}

test('Your domain: typed on New scan, refused with how to fix it, kept by the scan and remembered', async ({ page, context }) => {
  // Frees the one scan slot (any earlier scan is stopped) and leaves no scan running.
  await startScan(page);
  await setRemembered(page, context, 'example.com');

  // The box starts with the remembered domain, with the help text and the example.
  await openNewScan(page);
  await expect(page.getByLabel('Your domain (optional)')).toHaveValue('example.com');
  await expect(box(page)).toHaveAttribute('placeholder', 'e.g. example.com');
  await expect(page.getByTestId('domain-hint')).toContainText('A scan then tries https://<machine name>.<your domain>/');
  // The radio itself is hidden inside its card: choosing is clicking the card.
  await page.locator('label.intensity-card', { hasText: 'Listen only' }).click();
  await expect(page.getByRole('radio', { name: /Listen only/ })).toBeChecked();

  // A bad value: refused under the box, the edit kept, no scan started, Start off until it is changed.
  const before = await latestStarted(page);
  await box(page).fill('https://example.com/');
  await start(page).click();
  await expect(page.getByTestId('domain-error')).toContainText('without https:// in front');
  await expect(box(page)).toHaveValue('https://example.com/');
  await expect(start(page)).toBeDisabled();
  await expect(page).toHaveURL(/\/settings\/discovery\/new$/);
  expect(await latestStarted(page)).toBe(before);

  // A good one, typed with capitals: the scan keeps it as HOPS keeps it, and its results say it.
  await box(page).fill('Lab.Example.COM');
  await expect(page.getByTestId('domain-error')).toHaveCount(0);
  await start(page).click();
  // Start scan goes to Settings › Discovery, which shows the latest scan itself (phase 3.7c).
  await expect(page).toHaveURL(/\/settings\/discovery$/);
  const cancel = await page.request.post('/api/discovery/scan/cancel', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) }
  });
  expect([200, 409].includes(cancel.status()), `cancel: ${cancel.status()}`).toBeTruthy();
  await expect(page.locator('.sub')).toContainText('Your domain: lab.example.com');

  // The next New scan starts with it.
  await openNewScan(page);
  await expect(box(page)).toHaveValue('lab.example.com');

  // Not on Global settings, and Settings › Discovery doesn't point there.
  await page.goto('/settings/global');
  await expect(page.locator('[data-setting="discovery.max_scan_minutes"]')).toBeVisible();
  await expect(page.locator('[data-setting="discovery.domain"]')).toHaveCount(0);
  await openDiscovery(page);
  await expect(page.getByTestId('domain-line')).toHaveCount(0);
});
