import { test, expect, type Page } from './fixtures';
import { getCsrfToken, uniqueName } from '../helpers';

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
  await expect(page.getByRole('row').filter({ hasText: name })).toHaveCount(0);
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
  const row = page.getByRole('row').filter({ hasText: name });
  await expect(row).toBeVisible();
  await expect(row).toHaveAttribute('data-copy-hit', /^(pulse|still)$/);
  // The mark is drawn on the row's cells (an outline on a <tr> is unreliable and the table clips it).
  const firstCell = row.locator('td').first();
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
  await expect(page.getByRole('row').filter({ hasText: name })).toBeVisible();
  const r = await page.request.get('/api/discovery/detectors');
  const body = await r.json();
  const list = (Array.isArray(body) ? body : body.detectors ?? []) as { name: string; bodyPatterns?: string[] }[];
  expect(list.find((d) => d.name === name)?.bodyPatterns).toEqual(['pi-?hole']);
});
