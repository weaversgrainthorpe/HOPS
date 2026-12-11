import { test, expect } from './fixtures';
import { getCsrfToken, openDiscovery, startScan } from '../helpers';

// Network discovery — the 2.0 headline feature. We don't run an actual
// scan against the LAN (slow, and the test instance has no LAN
// peers). Instead we exercise the surfaces that don't need real hosts:
//   - the scan-list page loads
//   - creating a scan against 127.0.0.1/32 returns a scan id
//   - the detector list loads and the bundled detector count is sane

// Discovery is a Settings section at /settings/discovery… (the old /admin/discovery…
// addresses redirect; discovery-settings.spec.ts covers the layout and the redirects).

test('discovery index page loads', async ({ page }) => {
  await openDiscovery(page);
  // Either the empty-state message or the latest scan's row
  await expect(
    page.getByText(/No scan yet/).or(page.locator('table.scans')),
  ).toBeVisible({ timeout: 10_000 });
});

test('detector list returns the bundled set; the page sorts with Sort by and pages with the shared pager', async ({ page, request }) => {
  const resp = await request.get('/api/discovery/detectors');
  expect(resp.ok()).toBeTruthy();
  const body = await resp.json();
  // Bundled count is high — assert at least 30 to keep the test robust
  // to small additions/removals.
  expect(Array.isArray(body.detectors)).toBeTruthy();
  expect(body.detectors.length).toBeGreaterThan(30);

  // Page renders without errors
  await page.goto('/settings/discovery/detectors');
  await expect(page.getByRole('heading', { name: 'Detectors', level: 2 })).toBeVisible({ timeout: 10_000 });
  await expect(page.getByText(/detector/i).first()).toBeVisible({ timeout: 10_000 });
  // Task 67: the one sort control (Sort by, as Settings › Icons), headers that don't sort, and the
  // shared pager (more than 25 detectors), its count "Showing 1–x of n".
  const table = page.locator('table.detectors');
  await expect(table.locator('thead button')).toHaveCount(0);
  const sort = page.getByRole('combobox', { name: 'Sort by' });
  await expect(sort.locator('option')).toHaveText(['Name', 'Category', 'Ports', 'Source']);
  await expect(page.getByRole('navigation', { name: 'Detectors pages' })).toBeVisible();
  await expect(page.locator('[data-pager="settings-detectors"] [data-showing]')).toHaveText(/^Showing 1–\d+ of \d+$/);
  await sort.selectOption('category');
  await expect(sort).toHaveValue('category');
  // The chips' counts are totals: "n in all".
  await expect(page.getByRole('group', { name: 'Show' }).getByRole('button', { name: /^All \d+ in all$/ })).toBeVisible();
});

test('create a discovery scan against loopback and confirm it lands', async ({ page, context, request }) => {
  const created = { id: await startScan(page) };
  expect(created.id).toBeTruthy();

  // The detail page should be reachable
  await page.goto(`/settings/discovery/${created.id}`);
  await expect(page.getByRole('heading', { name: 'Scan results', level: 2 })).toBeVisible({ timeout: 10_000 });
  await expect(page.getByText(/scan results|scanning/i).first()).toBeVisible({ timeout: 10_000 });
});

// Task 116: every scan records what it did with this computer's gateway, and Diagnostics says it.
// The suite scans loopback only, so the router is never checked (nor contacted), and the scan says so.
// Phase 3.7b: Diagnostics reads the latest scan (the only one HOPS keeps), on /api/discovery/scan/diagnostics.
test("a finished loopback scan's Diagnostics says the router wasn't checked", async ({ page }) => {
  await startScan(page, { leaveRunning: true });
  await expect
    .poll(async () => (await (await page.request.get('/api/discovery/scan')).json()).scan?.state, { timeout: 60_000 })
    .toBe('complete');
  await page.goto('/settings/discovery/diagnostics');
  const section = page.getByTestId('gateway');
  await expect(section.getByRole('heading', { name: "This computer's gateway", level: 3 })).toBeVisible({ timeout: 10_000 });
  await expect(section.getByText("This scan only covers this computer, so the router wasn't checked.")).toBeVisible();

  // Phase 3.7b b15b: a row's page icon is the picture HOPS holds from the scan, sent by HOPS itself (never the site's
  // address), as a picture, never kept by a cache. The loopback scan finds this HOPS, whose page has an icon.
  const scan = (await (await page.request.get('/api/discovery/scan')).json()).scan;
  const held = (scan.results as { id: number; pageIconHeld: boolean }[]).filter((r) => r.pageIconHeld);
  expect(held.length, 'rows whose page icon HOPS holds').toBeGreaterThan(0);
  for (const r of held) {
    const resp = await page.request.get(`/api/discovery/scan/results/${r.id}/page-icon`);
    expect(resp.status()).toBe(200);
    expect(resp.headers()['content-type']).toMatch(/^image\/(png|jpeg|gif|webp|svg\+xml|x-icon)$/);
    expect(resp.headers()['cache-control']).toContain('no-store');
  }
});
