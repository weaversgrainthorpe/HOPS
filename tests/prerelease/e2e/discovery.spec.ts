import { test, expect } from './fixtures';
import type { Item as WireItem } from '../../../frontend/src/lib/generated/wire';
import { deleteDashboardsNamed, getCsrfToken, openDiscovery, readDashboard, startScan } from '../helpers';

// Network discovery — the 2.0 headline feature. We don't run an actual
// scan against the LAN (slow, and the test instance has no LAN
// peers). Instead we exercise the surfaces that don't need real hosts:
//   - Settings › Discovery loads (it shows the latest scan itself)
//   - creating a scan against 127.0.0.1/32 returns a scan id
//   - the detector list loads and the bundled detector count is sane

// Discovery is a Settings section at /settings/discovery… (the old /admin/discovery…
// addresses redirect; discovery-settings.spec.ts covers the layout and the redirects).

test('discovery index page loads', async ({ page }) => {
  await openDiscovery(page);
  // Either the empty-state message or the latest scan's own line, on the page itself
  await expect(
    page.getByText(/No scan yet/).or(page.getByTestId('scan-line')),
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

  // Phase 3.7c: Settings › Discovery shows the latest scan itself; an old scan's address opens it there.
  await page.goto(`/settings/discovery/${created.id}`);
  await expect(page).toHaveURL(/\/settings\/discovery$/);
  await expect(page.getByRole('heading', { name: 'Discovery', level: 2, exact: true })).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId('scan-line')).toContainText('127.0.0.1/32 · Light scan ·', { timeout: 10_000 });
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

// Phase 3.7b b17: a result's Edit… is the tile dialog with the tile's own icon and link settings: the site's own page
// icon (drawn from the copy HOPS holds, never the site's address), how it opens, its away address and its status
// check (a wait of up to 120 seconds). Saved on the result, and Add makes the tile with them.
test("a result's Edit… sets its icon and link settings, and Add makes the tile with them", async ({ page }) => {
  await startScan(page, { leaveRunning: true });
  await expect
    .poll(async () => (await (await page.request.get('/api/discovery/scan')).json()).scan?.state, { timeout: 60_000 })
    .toBe('complete');
  const scan = (await (await page.request.get('/api/discovery/scan')).json()).scan;
  const row = (scan.results as { id: number; pageIconHeld: boolean; added: boolean; url: string }[]).find((r) => r.pageIconHeld && !r.added);
  expect(row, 'a result whose page icon HOPS holds').toBeTruthy();
  const id = row!.id;

  await page.goto('/settings/discovery');
  await page.locator(`tbody[data-result-id="${id}"] button.edit-row`).click();
  const dlg = page.getByRole('dialog', { name: /^Edit the tile to add: / });
  await expect(dlg).toBeVisible();
  // Owner ruling N5 (2026-12-12): Use the page's own icon is a shortcut like No icon, with No icon's look, beside it
  // in the icon row.
  const box = async (l: import('@playwright/test').Locator) => (await l.boundingBox())!;
  const summary = dlg.locator('.icon-summary');
  // Another icon chosen: both shortcuts, side by side, same height; neither covers the summary's "Edit icon" (when
  // the row can't fit them beside the summary, they go under it together), and none leaves the row.
  await dlg.getByRole('button', { name: /Edit icon/ }).click();
  const iconDlg = page.getByRole('dialog', { name: 'Edit icon' });
  await iconDlg.getByRole('combobox', { name: /^Icon name/ }).fill('mdi:server');
  await iconDlg.getByRole('button', { name: 'Save' }).click();
  await expect(iconDlg).toHaveCount(0);
  await expect(dlg.getByTestId('icon-summary-text')).toHaveText('Built-in icon: server');
  const noIconBox = await box(dlg.getByRole('button', { name: 'No icon' }));
  const usePageBox = await box(dlg.getByRole('button', { name: "Use the page's own icon" }));
  const summaryBox = await box(summary);
  const ctaBox = await box(summary.locator('.edit-cta'));
  const rowBox = await box(dlg.locator('.icon-row'));
  expect(usePageBox.height).toBe(noIconBox.height);
  expect(usePageBox.y).toBe(noIconBox.y);
  expect(usePageBox.x).toBeGreaterThan(noIconBox.x + noIconBox.width);
  expect(ctaBox.x + ctaBox.width, '"Edit icon" inside the summary').toBeLessThanOrEqual(summaryBox.x + summaryBox.width);
  const besideSummary = noIconBox.x >= summaryBox.x + summaryBox.width;
  const underSummary = noIconBox.y >= summaryBox.y + summaryBox.height && Math.abs(noIconBox.x - rowBox.x) < 1;
  expect(besideSummary || underSummary, 'the shortcuts are beside the summary or together under it').toBe(true);
  expect(usePageBox.x + usePageBox.width).toBeLessThanOrEqual(rowBox.x + rowBox.width + 0.5);
  await dlg.getByRole('button', { name: "Use the page's own icon" }).scrollIntoViewIfNeeded();
  await dlg.screenshot({ path: test.info().outputPath('row-edit-shortcuts.png') });
  // No icon, then back to the page's own icon with its own button.
  await dlg.getByRole('button', { name: 'No icon' }).click();
  await expect(dlg.getByTestId('icon-summary-text')).toHaveText('No icon (name and description only)');
  const usePage = dlg.getByRole('button', { name: "Use the page's own icon" });
  await usePage.scrollIntoViewIfNeeded();
  await dlg.screenshot({ path: test.info().outputPath('row-edit-no-icon.png') });
  await usePage.click();
  await expect(dlg.getByTestId('icon-summary-text')).toHaveText("The page's own icon");
  // The page's own icon chosen: No icon alone, beside the summary on its line, as in every tile dialog.
  const aloneBox = await box(dlg.getByRole('button', { name: 'No icon' }));
  const pageSummaryBox = await box(summary);
  expect(aloneBox.y).toBe(pageSummaryBox.y);
  expect(aloneBox.x).toBeGreaterThan(pageSummaryBox.x + pageSummaryBox.width);
  const img = dlg.getByTestId('icon-summary-image');
  await expect(img).toHaveAttribute('src', `/api/discovery/scan/results/${id}/page-icon`);
  await expect.poll(() => img.evaluate((el) => (el as HTMLImageElement).naturalWidth), { message: 'the held picture drew' }).toBeGreaterThan(0);
  await img.scrollIntoViewIfNeeded();
  await dlg.screenshot({ path: test.info().outputPath('row-edit-icon.png') });
  await dlg.getByLabel('When clicked, open').selectOption('sametab');
  await dlg.getByLabel('Away address (optional)').fill('https://hops.example.com/');
  await dlg.getByRole('group', { name: 'Status check' }).getByLabel('On').check();
  await expect(dlg.getByTestId('status-unplaced')).toBeVisible();
  await dlg.getByLabel('Wait for an answer for').fill('120');
  await dlg.screenshot({ path: test.info().outputPath('row-edit-dialog.png') });
  await dlg.getByRole('button', { name: 'Save' }).click();
  await expect(dlg).toBeHidden();
  const saved = (await (await page.request.get('/api/discovery/scan')).json()).scan.results.find((r: { id: number }) => r.id === id);
  expect(saved.edits).toMatchObject({
    icon: 'page', openMode: 'sametab', awayUrl: 'https://hops.example.com/', statusCheck: true, checkTimeoutSeconds: 120, edited: true
  });

  const name = 'Found by b17';
  const add = await page.request.post('/api/discovery/scan/add', {
    headers: { 'X-CSRF-Token': await getCsrfToken(page.context()), 'Content-Type': 'application/json' },
    data: JSON.stringify({ target: { newDashboard: { name }, newTab: { name: 'Home' } }, ids: [id] }),
  });
  expect(add.ok(), await add.text()).toBeTruthy();
  try {
    const cfg = await (await page.request.get('/api/config')).json();
    const d = cfg.dashboards.find((x: { name: string }) => x.name === name);
    const dash = await readDashboard(page, d.id);
    const tiles = JSON.stringify(dash);
    // Add files each tile in its category's folder: every link tile, at any depth.
    const links: WireItem[] = [];
    const walk = (items: WireItem[]) => items.forEach((it) => (it.folder ? walk(it.folder.items) : it.link && links.push(it)));
    dash.tabs.forEach((t) => walk(t.items));
    expect(links, tiles).toHaveLength(1);
    const tile = links[0];
    expect(tile, tiles).toBeTruthy();
    expect(tile!.link).toMatchObject({ openMode: 'sametab', awayUrl: 'https://hops.example.com/', statusCheck: true, timeoutSeconds: 120 });
    // The page's own icon became one of yours, and the tile points at it.
    expect(tile!.icon).toMatch(/^yours:\d+$/);
  } finally {
    await deleteDashboardsNamed(page, [name]);
  }
});

// Phase 3.7b b26: a built-in app icon (HOPS's own row, app:hops) comes with the address HOPS serves it at, so the
// row, its Edit…, the Detectors list and a detector's Edit… draw its picture, never "Icon missing".
test("a built-in app icon shows its picture on the row, the Detectors list and in Edit…", async ({ page }) => {
  await startScan(page, { leaveRunning: true });
  await expect
    .poll(async () => (await (await page.request.get('/api/discovery/scan')).json()).scan?.state, { timeout: 60_000 })
    .toBe('complete');
  const scan = (await (await page.request.get('/api/discovery/scan')).json()).scan;
  type Row = { id: number; icon: string; edits: { icon?: string } };
  const row = (scan.results as Row[]).find((r) => r.icon === 'app:hops' && !r.edits.icon);
  expect(row, "this HOPS's own row, with HOPS's own icon").toBeTruthy();
  const entry = (scan.icons as { ref: string; address?: string }[]).find((e) => e.ref === 'app:hops');
  expect(entry?.address, "the scan's entry for HOPS's own icon").toBe('/api/icons/dashboard/hops.svg');

  const missing = async (dlg: import('@playwright/test').Locator) => {
    await expect(dlg.getByTestId('icon-summary-image')).toBeVisible();
    await expect(dlg.getByTestId('icon-summary-image')).toHaveAttribute('src', /^\/api\/icons\/dashboard\/hops/);
    await expect(dlg.getByTestId('icon-missing-note')).toHaveCount(0);
    await expect(dlg.getByTestId('icon-summary-text')).not.toHaveText(/Icon missing/);
  };

  await page.goto('/settings/discovery');
  const body = page.locator(`tbody[data-result-id="${row!.id}"]`);
  await expect(body.getByTestId('row-icon').locator('img')).toHaveAttribute('src', /^\/api\/icons\/dashboard\/hops/);
  await body.locator('button.edit-row').click();
  const rowDlg = page.getByRole('dialog', { name: /^Edit the tile to add: / });
  await expect(rowDlg).toBeVisible();
  await missing(rowDlg);
  await rowDlg.getByRole('button', { name: 'Cancel' }).click();
  await expect(rowDlg).toHaveCount(0);

  // A detector of yours with HOPS's own icon: listed and edited with its picture.
  const name = `E2E app icon ${Date.now()}`;
  const made = await page.request.post('/api/discovery/detectors', {
    headers: { 'X-CSRF-Token': await getCsrfToken(page.context()), 'Content-Type': 'application/json' },
    data: JSON.stringify({ name, icon: 'app:hops', category: 'other', ports: [8123], rules: { 'title-contains': ['b26-app-icon'] },
      confidence: 'medium', enabled: true }),
  });
  expect(made.status(), await made.text()).toBe(201);
  const ref = (await made.json()).ref as string;
  try {
    const list = await (await page.request.get('/api/discovery/detectors')).json();
    expect((list.icons as { ref: string; address?: string }[]).find((e) => e.ref === 'app:hops')?.address).toBe('/api/icons/dashboard/hops.svg');
    await page.goto('/settings/discovery/detectors');
    await page.getByRole('group', { name: 'Show' }).getByRole('button', { name: /^Yours / }).click();
    const det = page.locator('tbody.detector').filter({ hasText: name });
    await expect(det.locator('td.icon-cell img')).toHaveAttribute('src', /^\/api\/icons\/dashboard\/hops/);
    await det.getByRole('button', { name: `Edit detector ${name}`, exact: true }).click();
    const detDlg = page.getByRole('dialog').filter({ has: page.getByLabel(/^Ports/) });
    await expect(detDlg).toBeVisible();
    await missing(detDlg);
    await detDlg.getByRole('button', { name: 'Cancel' }).click();
  } finally {
    await page.request.delete(`/api/discovery/detectors/${encodeURIComponent(ref)}?withResults=1`,
      { headers: { 'X-CSRF-Token': await getCsrfToken(page.context()) } });
  }
});
