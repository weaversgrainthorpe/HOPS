import { test, expect, type Page } from './fixtures';
import { getCsrfToken, uniqueName } from '../helpers';
import { startIconSite, type IconSite } from './siteIconSite';

// Manage detectors: pattern and certificate-name fields. A pattern that matches the empty string is
// refused with the reason and nothing is stored; a certificate-name-only detector saves. No scan runs.

const PAGE = '/settings/discovery/detectors';
const modal = (p: Page) => p.getByRole('dialog').filter({ has: p.getByLabel(/^Ports/) });
const csrfHeaders = async (p: Page) => ({ 'X-CSRF-Token': await getCsrfToken(p.context()), 'Content-Type': 'application/json' });

const created: string[] = [];
test.afterEach(async ({ page }) => {
  const h = await csrfHeaders(page);
  for (const id of created) await page.request.delete(`/api/discovery/detectors/${id}`, { headers: h });
  created.length = 0;
});

async function userDetectorNames(page: Page): Promise<string[]> {
  const r = await page.request.get('/api/discovery/detectors');
  const body = await r.json();
  const list = (Array.isArray(body) ? body : body.detectors ?? []) as { id: string; name: string; source?: string }[];
  return list.map((d) => d.name);
}

async function fillBasics(page: Page, name: string) {
  await page.getByRole('button', { name: 'Add detector' }).click();
  await expect(modal(page)).toBeVisible();
  await modal(page).getByLabel(/^Name/).fill(name);
  await modal(page).getByLabel(/^Ports/).fill('8123');
}

// Poll the API until the detector exists, then register its id for cleanup. Called right after the
// create click and before any UI assertion, so a failing assertion cannot leak the detector.
async function trackByName(page: Page, name: string) {
  await expect
    .poll(async () => {
      const r = await page.request.get('/api/discovery/detectors');
      const body = await r.json();
      const list = (Array.isArray(body) ? body : body.detectors ?? []) as { id: string; name: string }[];
      return list.find((d) => d.name === name)?.id ?? '';
    }, { message: `detector ${name} should exist in the API` })
    .not.toBe('');
  const r = await page.request.get('/api/discovery/detectors');
  const body = await r.json();
  const list = (Array.isArray(body) ? body : body.detectors ?? []) as { id: string; name: string }[];
  const hit = list.find((d) => d.name === name);
  if (hit) created.push(hit.id);
}

test('a body pattern that matches the empty string is refused with the reason and nothing is stored', async ({ page }) => {
  const name = uniqueName('E2E pat');
  await page.goto(PAGE);
  await fillBasics(page, name);
  await modal(page).getByLabel('Page text patterns (one per line)').fill('.*');
  await modal(page).getByRole('button', { name: 'Create' }).click();
  await expect(modal(page).locator('.error')).toContainText('matches the empty string');
  await expect(modal(page)).toBeVisible();
  await modal(page).getByRole('button', { name: 'Cancel' }).click();
  await expect(page.locator('tbody.detector').filter({ hasText: name })).toHaveCount(0);
  expect(await userDetectorNames(page)).not.toContain(name);
});

test('the server refuses the same pattern too (API 400 with the reason, nothing stored)', async ({ page }) => {
  const name = uniqueName('E2E api');
  await page.goto(PAGE);
  const r = await page.request.post('/api/discovery/detectors', {
    headers: await csrfHeaders(page),
    data: { name, ports: [8123], bodyPatterns: ['.*'], confidence: 'medium', enabled: true, category: 'other' },
  });
  expect(r.status()).toBe(400);
  expect(await r.text()).toContain('matches the empty string');
  expect(await userDetectorNames(page)).not.toContain(name);
});

test('a certificate-name-only detector saves and appears in the list', async ({ page }) => {
  const name = uniqueName('E2E cert');
  await page.goto(PAGE);
  // Start on Built-in: the new detector would be hidden there.
  await page.getByRole('group', { name: 'Show' }).getByRole('button', { name: /^Built-in / }).click();
  await fillBasics(page, name);
  await modal(page).getByLabel('Certificate names (one per line)').fill('e2e-cert-host');
  await modal(page).getByRole('button', { name: 'Create' }).click();
  await trackByName(page, name);
  await expect(modal(page)).toHaveCount(0);
  // The list pages (Task 67): straight after Create it shows All and the page holding the new row, marked.
  const row = page.locator('tbody.detector').filter({ hasText: name });
  await expect(row).toBeVisible();
  await expect(row).toHaveAttribute('data-copy-hit', /^(pulse|still)$/);
  // The mark is drawn on the row's cells (an outline on a <tr> is unreliable and the table clips it).
  const firstCell = row.locator('tr').first().locator('td').first();
  expect(await firstCell.evaluate((td) => getComputedStyle(td).boxShadow)).not.toBe('none');
  await expect(page.getByRole('group', { name: 'Show' }).getByRole('button', { name: /^All / })).toHaveAttribute('aria-pressed', 'true');
});

test('a valid body-pattern detector saves and the API returns its pattern', async ({ page }) => {
  const name = uniqueName('E2E body');
  await page.goto(PAGE);
  await fillBasics(page, name);
  await modal(page).getByLabel('Page text patterns (one per line)').fill('pi-?hole');
  await modal(page).getByRole('button', { name: 'Create' }).click();
  await trackByName(page, name);
  await expect(modal(page)).toHaveCount(0);
  // The list pages (Task 67): straight after Create it shows the page holding the new row, marked.
  await expect(page.locator('tbody.detector').filter({ hasText: name })).toBeVisible();
  const r = await page.request.get('/api/discovery/detectors');
  const body = await r.json();
  const list = (Array.isArray(body) ? body : body.detectors ?? []) as { name: string; bodyPatterns?: string[] }[];
  expect(list.find((d) => d.name === name)?.bodyPatterns).toEqual(['pi-?hole']);
});

// Task 68 (task-67-row-mark.png): each detector's buttons are inside the table and fully visible at
// 1024 to 1920 px (on their own line under the row, as Discovery's results), and on the narrowest Settings
// screen too (481 px: at 480 px and narrower Settings needs a bigger screen, Task 92).
for (const width of [481, 1024, 1280, 1920]) {
  test(`the detectors' row buttons are inside the table at ${width} px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto(PAGE);
    const table = page.locator('table.detectors');
    await expect(table).toBeVisible();
    const frame = (await page.locator('.table-scroll').first().boundingBox())!;
    const buttons = table.locator('tbody.detector .row-actions button');
    const n = Math.min(await buttons.count(), 12);
    expect(n).toBeGreaterThan(0);
    for (let i = 0; i < n; i++) {
      const b = (await buttons.nth(i).boundingBox())!;
      expect(b.x, `button ${i} left`).toBeGreaterThanOrEqual(frame.x - 0.5);
      expect(b.x + b.width, `button ${i} right`).toBeLessThanOrEqual(frame.x + frame.width + 0.5);
    }
    // Badges say their words as written ("Built-in"), never forced capitals.
    const badge = table.locator('.badge').first();
    expect(await badge.evaluate((e) => getComputedStyle(e).textTransform)).toBe('none');
  });
}

// Task 89: a detector's Site icons are pictures got from a site's address (a fixture site on loopback),
// each with a remove ×; the list row says "site icon × n"; no number is shown anywhere.
test.describe('detector site icons', () => {
  let icons: IconSite;
  test.beforeAll(async () => { icons = await startIconSite(); });
  test.afterAll(async () => { await icons.close(); });

  test('Add site icon gets the picture by address; it saves, shows on edit and can be removed', async ({ page }) => {
    const name = uniqueName('E2E icon');
    const id = `det${Date.now().toString(36)}`;
    await page.goto(PAGE);
    await fillBasics(page, name);
    await expect(modal(page).getByLabel(/number/i)).toHaveCount(0);
    await modal(page).getByRole('button', { name: 'Add site icon' }).click();
    await modal(page).getByLabel('Site address').fill(await icons.site(id));
    await modal(page).getByRole('button', { name: 'Get icon' }).click();
    const chips = modal(page).getByTestId('detector-site-icons');
    await expect(chips.getByAltText('Site icon')).toHaveAttribute('src', /^data:image\/png;base64,/);
    // The same site again is refused: it is already in the list.
    await modal(page).getByRole('button', { name: 'Add site icon' }).click();
    await modal(page).getByLabel('Site address').fill(await icons.site(id));
    await modal(page).getByRole('button', { name: 'Get icon' }).click();
    await expect(modal(page).getByRole('alert')).toHaveText('That site icon is already in the list.');
    await modal(page).getByRole('button', { name: 'Cancel', exact: true }).first().click();
    await modal(page).getByRole('button', { name: 'Create' }).click();
    await trackByName(page, name);
    await expect(modal(page)).toHaveCount(0);

    const row = page.locator('tbody.detector').filter({ hasText: name });
    await expect(row).toContainText('site icon × 1');
    await expect(row).not.toContainText(/icon number/i);

    await row.getByRole('button', { name: /^Edit/ }).click();
    const stored = modal(page).getByTestId('detector-site-icons').getByAltText('Site icon');
    await expect(stored).toHaveAttribute('src', /\/site-icons\/-?\d+$/);
    await expect.poll(() => stored.evaluate((i: HTMLImageElement) => i.complete && i.naturalWidth)).toBe(16);
    await modal(page).getByRole('button', { name: 'Remove site icon 1' }).click();
    await expect(modal(page).getByTestId('detector-site-icons')).toHaveCount(0);
    await modal(page).getByRole('button', { name: 'Save' }).click();
    await expect(modal(page).locator('.error')).toContainText('Add at least one thing to match: page text, page title, header, site icon, pattern or certificate name');
    await modal(page).getByRole('button', { name: 'Cancel', exact: true }).last().click();
  });
});
