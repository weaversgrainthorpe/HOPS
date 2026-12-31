import { test, expect, type Page } from './fixtures';
import { getCsrfToken, uniqueName } from '../helpers';

// Manage detectors: pattern and certificate-name fields. A pattern that matches every page is
// refused with the reason and nothing is stored; a certificate-name-only detector saves. No scan runs.

const PAGE = '/settings/discovery/detectors';
const modal = (p: Page) => p.getByRole('dialog').filter({ has: p.getByLabel(/^Ports/) });
const csrfHeaders = async (p: Page) => ({ 'X-CSRF-Token': await getCsrfToken(p.context()), 'Content-Type': 'application/json' });

const created: string[] = [];
test.afterEach(async ({ page }) => {
  const h = await csrfHeaders(page);
  for (const ref of created) await page.request.delete(`/api/discovery/detectors/${encodeURIComponent(ref)}?withResults=1`, { headers: h });
  created.length = 0;
});

async function userDetectorNames(page: Page): Promise<string[]> {
  const r = await page.request.get('/api/discovery/detectors');
  const body = await r.json();
  return (body.detectors as { name: string }[]).map((d) => d.name);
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
      return (body.detectors as { ref: string; name: string }[]).find((d) => d.name === name)?.ref ?? '';
    }, { message: `detector ${name} should exist in the API` })
    .not.toBe('');
  const r = await page.request.get('/api/discovery/detectors');
  const body = await r.json();
  const hit = (body.detectors as { ref: string; name: string }[]).find((d) => d.name === name);
  if (hit) created.push(hit.ref);
}

test('a body pattern that matches every page is refused with the reason and nothing is stored', async ({ page }) => {
  const name = uniqueName('E2E pat');
  await page.goto(PAGE);
  await fillBasics(page, name);
  await modal(page).getByLabel('Page text patterns (one per line)').fill('.*');
  await modal(page).getByRole('button', { name: 'Create' }).click();
  // The server's words for the same rule (one wording, review 3.7b M2).
  await expect(modal(page).getByRole('alert')).toHaveText('Couldn\'t save the detector, nothing was changed: ".*" in "Page text patterns" ' +
    'matches every page, so it would recognise any site. Make it match something in particular, then save.');
  await expect(modal(page).getByRole('alert')).toBeInViewport(); // beside Create, wherever the form is scrolled to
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
    data: { name, ports: [8123], rules: { 'body-pattern': ['.*'] }, confidence: 'medium', enabled: true, category: 'other' },
  });
  expect(r.status()).toBe(400);
  expect(await r.text()).toContain('matches every page');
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
  const list = body.detectors as { name: string; rules: Record<string, string[]> }[];
  expect(list.find((d) => d.name === name)?.rules['body-pattern']).toEqual(['pi-?hole']);
});

// Task 68 (task-67-row-mark.png): each detector's buttons are inside the table and fully visible at
// 1024 to 1920 px (on their own line under the row, as Discovery's results), and on the narrowest Settings
// screen too (720 px: narrower, Settings says to widen the window, Task 109).
for (const width of [720, 1024, 1280, 1920]) {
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

// Site icons are no longer used (3.2): the editor has no Site icons, and a detector of yours that has
// nothing else to match is flagged on its row. It can be turned off and deleted; turning it on is refused.
test.describe('detectors with nothing to match', () => {
  test('the editor has no Site icons, and a detector with no rule is refused without naming site icons', async ({ page }) => {
    await page.goto(PAGE);
    await fillBasics(page, uniqueName('E2E norule'));
    await expect(modal(page).getByText('Site icons')).toHaveCount(0);
    await expect(modal(page).getByRole('button', { name: 'Add site icon' })).toHaveCount(0);
    await modal(page).getByRole('button', { name: 'Create' }).click();
    await expect(modal(page).getByRole('alert')).toHaveText("Couldn't save the detector, nothing was changed: add at least one thing to " +
      'match: page text, page title, header, pattern or certificate name. Then save.');
    await modal(page).getByRole('button', { name: 'Cancel', exact: true }).last().click();
  });

  test('a detector left with no rule shows the note; Turn on is refused; Delete deletes it', async ({ page }) => {
    const name = uniqueName('E2E nothing');
    const h = await csrfHeaders(page);
    const base = { name, icon: '', category: 'other', description: '', ports: [8123], urlPath: '', confidence: 'medium' };
    const made = await page.request.post('/api/discovery/detectors', { headers: h, data: { ...base, rules: { 'title-contains': ['e2e-nothing-title'] }, enabled: true } });
    expect(made.status(), await made.text()).toBeLessThan(300);
    const ref = (await made.json()).ref as string;
    created.push(ref);
    // What a detector that only had site icons is now: Off, with nothing to match (the server allows that).
    const off = await page.request.put(`/api/discovery/detectors/${encodeURIComponent(ref)}`, { headers: h, data: { ...base, rules: {}, enabled: false } });
    expect(off.status(), await off.text()).toBe(200);

    await page.goto(PAGE);
    const row = page.locator('tbody.detector').filter({ hasText: name });
    await expect(row.getByTestId('nothing-to-match-note')).toHaveText(
      'This detector has nothing to match any more: site icons are no longer used. Add another thing to match, or delete it.'
    );
    await row.getByRole('button', { name: `Turn on detector ${name}` }).click();
    await expect(page.locator('.alert-error.notice')).toContainText(`Couldn't turn on "${name}"`);
    await expect(page.locator('.alert-error.notice')).toContainText('nothing to match a site by');
    await expect(row.getByText('Off', { exact: true })).toBeVisible();
    await row.getByRole('button', { name: `Delete detector ${name}` }).click();
    await page.getByRole('dialog').getByRole('button', { name: 'Delete' }).click();
    await expect(row).toHaveCount(0);
    expect(await userDetectorNames(page)).not.toContain(name);
  });
});
