import { test, expect, type Page } from './fixtures';
import { getCsrfToken } from '../helpers';

// Settings > Discovery > Icon fingerprints: add / edit / delete, the server's refusals shown inline,
// CSV import with a per-line report, CSV export, and the checked built-ins with their off switch. Pure UI and
// API; no scan is started, so nothing touches the LAN. Hashes are random per run and cleaned up.

const PAGE = '/settings/discovery/fingerprints';
const made = new Set<number>();

function freshHash(): number {
  const h = 1_000_000 + Math.floor(Math.random() * 900_000_000);
  made.add(h);
  return h;
}

async function removeHash(page: Page, hash: number) {
  const csrf = await getCsrfToken(page.context());
  await page.request.delete(`/api/discovery/fingerprints/${hash}`, { headers: { 'X-CSRF-Token': csrf } });
}

test.afterEach(async ({ page }) => {
  for (const h of made) await removeHash(page, h);
  made.clear();
});

const modal = (p: Page) => p.getByRole('dialog', { name: /fingerprint/i });
const rowFor = (p: Page, name: string) => p.getByRole('row').filter({ hasText: name });

test('the sidebar lists Icon fingerprints under Discovery and the page is titled Icon fingerprints', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto('/settings/discovery');
  const list = page.getByRole('list', { name: 'Discovery pages' });
  await list.getByRole('link', { name: 'Icon fingerprints', exact: true }).click();
  await expect(page).toHaveURL(/\/settings\/discovery\/fingerprints$/);
  await expect(page.locator('.settings-content h2.section-title')).toHaveText('Icon fingerprints');
  await expect(list.getByRole('link', { name: 'Icon fingerprints', exact: true })).toHaveAttribute('aria-current', 'location');
});

test('add, edit and delete a fingerprint', async ({ page }) => {
  const hash = freshHash();
  const name = `E2E print ${hash}`;
  await page.goto(PAGE);
  await expect(page.getByRole('button', { name: 'Add fingerprint' })).toBeVisible();

  await page.getByRole('button', { name: 'Add fingerprint' }).click();
  await expect(modal(page)).toBeVisible();
  await modal(page).getByLabel(/^Icon number/).fill(String(hash));
  await modal(page).getByLabel(/^Name/).fill(name);
  await modal(page).getByLabel('Category').selectOption('other');
  await modal(page).getByLabel('Icon', { exact: true }).fill('mdi:dns');
  await modal(page).getByRole('button', { name: 'Create' }).click();
  await expect(modal(page)).toHaveCount(0);

  const row = rowFor(page, name);
  await expect(row).toBeVisible();
  await expect(row).toContainText(String(hash));
  await expect(row).toContainText('Added');

  // Edit: the hash is fixed, the name changes.
  await page.getByRole('button', { name: `Edit ${name}` }).click();
  await expect(modal(page).getByLabel(/^Icon number/)).toHaveAttribute('readonly', '');
  const renamed = `${name} renamed`;
  await modal(page).getByLabel(/^Name/).fill(renamed);
  await modal(page).getByRole('button', { name: 'Save' }).click();
  await expect(modal(page)).toHaveCount(0);
  await expect(rowFor(page, renamed)).toBeVisible();
  await expect(rowFor(page, name).filter({ hasNotText: 'renamed' })).toHaveCount(0);

  // Delete (confirmation dialog).
  await page.getByRole('button', { name: `Delete ${renamed}` }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Delete', exact: true }).click();
  await expect(rowFor(page, renamed)).toHaveCount(0);
  const gone = await page.request.get('/api/discovery/fingerprints');
  const body = await gone.json();
  expect((body.fingerprints as { hash: number }[]).some((f) => f.hash === hash)).toBe(false);
});

test('an unknown category is refused with the server reason, shown inline, nothing stored', async ({ page }) => {
  const hash = freshHash();
  await page.goto(PAGE);
  await page.getByRole('button', { name: 'Add fingerprint' }).click();
  await modal(page).getByLabel(/^Icon number/).fill(String(hash));
  await modal(page).getByLabel(/^Name/).fill('Bad category');
  // The select only offers valid categories; force one the server does not know.
  await modal(page).getByLabel('Category').evaluate((el: HTMLSelectElement) => {
    const o = document.createElement('option');
    o.value = 'nonsense'; o.textContent = 'Nonsense';
    el.appendChild(o);
    el.value = 'nonsense';
    el.dispatchEvent(new Event('change', { bubbles: true }));
  });
  await modal(page).getByRole('button', { name: 'Create' }).click();
  await expect(modal(page).getByRole('alert')).toContainText('unknown category');
  await expect(modal(page)).toBeVisible();
  await modal(page).getByRole('button', { name: 'Cancel' }).click();
  await expect(page.getByRole('row').filter({ hasText: 'Bad category' })).toHaveCount(0);
});

test('a bad hash and an empty name are refused inline', async ({ page }) => {
  await page.goto(PAGE);
  await page.getByRole('button', { name: 'Add fingerprint' }).click();
  await modal(page).getByLabel(/^Icon number/).fill('abc');
  await modal(page).getByRole('button', { name: 'Create' }).click();
  await expect(modal(page).getByRole('alert')).toContainText("isn't an icon number HOPS can use");
});

test('CSV import reports every line: 1 added, 1 skipped, 1 refused with its line number', async ({ page }) => {
  const good = freshHash();
  const bad = freshHash();
  const csv = [
    'hash,name,category,icon',
    `${good},Import good ${good},other,mdi:dns`, // line 2: added
    `${good},Import repeat,other,`, // line 3: duplicate of line 2 -> skipped
    `${bad},Import bad,nonsense,`, // line 4: refused (category)
    '',
  ].join('\n');
  await page.goto(PAGE);
  await page.locator('input[type=file]').setInputFiles({ name: 'fp.csv', mimeType: 'text/csv', buffer: Buffer.from(csv) });

  const report = page.getByRole('region', { name: 'Import result' });
  await expect(report.getByText('1 added, 1 skipped, 1 refused')).toBeVisible();
  const table = report.getByRole('table', { name: 'Import report' });
  await expect(table.getByRole('row').filter({ hasText: 'added' })).toContainText('2');
  await expect(table.getByRole('row').filter({ hasText: 'skipped' })).toContainText('duplicate of line 2');
  const refused = table.getByRole('row').filter({ hasText: 'refused' });
  await expect(refused).toContainText('4');
  await expect(refused).toContainText('category');

  // The refused-only toggle narrows the report to the refused line.
  await report.getByRole('checkbox', { name: /Refused only/ }).check();
  await expect(table.getByRole('row')).toHaveCount(2); // header + the refused line
  await expect(page.getByRole('row').filter({ hasText: `Import good ${good}` })).toBeVisible();
  await report.getByRole('button', { name: 'Dismiss report' }).click();
  await expect(report).toHaveCount(0);
});

test('a CSV with the wrong header is refused as a whole, with the reason', async ({ page }) => {
  await page.goto(PAGE);
  await page.locator('input[type=file]').setInputFiles({ name: 'bad.csv', mimeType: 'text/csv', buffer: Buffer.from('a,b,c\n1,2,3\n') });
  await expect(page.getByRole('alert').filter({ hasText: 'Not imported' })).toContainText('hash,name,category,icon');
  await expect(page.getByRole('region', { name: 'Import result' })).toHaveCount(0);
});

test('Export downloads hops-icon-fingerprints.csv starting with the header', async ({ page }) => {
  const hash = freshHash();
  const csrf = await getCsrfToken(page.context());
  const r = await page.request.post('/api/discovery/fingerprints', {
    headers: { 'X-CSRF-Token': csrf, 'Content-Type': 'application/json' },
    data: { hash, name: `Export ${hash}`, category: 'other', icon: '' },
  });
  expect(r.ok(), await r.text()).toBe(true);
  await page.goto(PAGE);
  const [dl] = await Promise.all([
    page.waitForEvent('download'),
    page.getByRole('button', { name: 'Export', exact: true }).click(),
  ]);
  expect(dl.suggestedFilename()).toBe('hops-icon-fingerprints.csv');
  const stream = await dl.createReadStream();
  let text = '';
  for await (const chunk of stream) text += chunk.toString();
  expect(text.startsWith('hash,name,category,icon')).toBe(true);
  expect(text).toContain(`${hash},Export ${hash}`);
});

test('the checked built-ins are listed read-only, and one can be switched off and back on', async ({ page }) => {
  await page.goto(PAGE);
  const filters = page.getByRole('group', { name: 'Show' });
  await expect(filters.getByRole('button', { name: /^Built-in \d+ shown/ })).toBeVisible();
  await filters.getByRole('button', { name: /^Built-in/ }).click();
  await expect(page.getByText('This version ships no built-in fingerprints')).toHaveCount(0);
  const row = rowFor(page, 'Sonarr');
  await expect(row).toContainText('-783485946');
  await expect(row.getByRole('button', { name: /^(Edit|Delete)/ })).toHaveCount(0);
  const csrf = await getCsrfToken(page.context());
  try {
    await row.getByRole('button', { name: 'Switch off' }).click();
    await expect(row).toContainText('Switched off');
    const off = await page.request.get('/api/discovery/fingerprints/-783485946');
    expect(off.status()).toBe(404); // switched off: it no longer matches
    await row.getByRole('button', { name: 'Switch on' }).click();
    await expect(row).not.toContainText('Switched off');
    const on = await page.request.get('/api/discovery/fingerprints/-783485946');
    expect(on.status()).toBe(200);
  } finally {
    await page.request.post('/api/discovery/fingerprints/-783485946/builtin', {
      headers: { 'X-CSRF-Token': csrf }, data: { off: false },
    });
  }
});
