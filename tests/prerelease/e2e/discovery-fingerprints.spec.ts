import { test, expect, type Page } from './fixtures';
import { getCsrfToken } from '../helpers';
import { startIconSite, deleteFingerprintsNamed, type IconSite } from './siteIconSite';

// Settings > Discovery > Icon fingerprints: add / edit / delete, the server's refusals shown inline,
// CSV import with a per-line report, CSV export, and the checked built-ins with their off switch. Pure UI and
// API; no scan is started, so nothing touches the LAN. Hashes are random per run and cleaned up.
// Task 89: Add fingerprint asks for a site's address and gets its icon (a fixture site on loopback);
// the list and the dialogs show the site icon's picture, never its number.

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

const madeNames: string[] = [];
let icons: IconSite;
test.beforeAll(async () => { icons = await startIconSite(); });
test.afterAll(async () => { await icons.close(); });

test.afterEach(async ({ page }) => {
  for (const h of made) await removeHash(page, h);
  made.clear();
  await deleteFingerprintsNamed(page, madeNames.splice(0));
});

/** Add fingerprint › Site address › Get icon. */
async function getIcon(page: Page, address: string) {
  await modal(page).getByLabel('Site address').fill(address);
  await modal(page).getByRole('button', { name: 'Get icon' }).click();
}

const modal = (p: Page) => p.getByRole('dialog', { name: /fingerprint/i });
// One fingerprint is one <tbody>: its fields line, then its actions line (as Discovery's results).
const rowFor = (p: Page, name: string) => p.locator('tbody.fingerprint').filter({ hasText: name });

test('the sidebar lists Icon fingerprints under Discovery and the page is titled Icon fingerprints', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto('/settings/discovery');
  const list = page.getByRole('list', { name: 'Discovery pages' });
  await list.getByRole('link', { name: 'Icon fingerprints', exact: true }).click();
  await expect(page).toHaveURL(/\/settings\/discovery\/fingerprints$/);
  await expect(page.locator('.settings-content h2.section-title')).toHaveText('Icon fingerprints');
  await expect(list.getByRole('link', { name: 'Icon fingerprints', exact: true })).toHaveAttribute('aria-current', 'location');
});

test('add (by the site\'s address), edit and delete a fingerprint; its site icon shows, never a number', async ({ page }) => {
  const id = `add${Date.now().toString(36)}`;
  const name = `E2E print ${id}`;
  madeNames.push(name, `${name} renamed`);
  await page.goto(PAGE);
  await expect(page.getByRole('button', { name: 'Add fingerprint' })).toBeVisible();

  await page.getByRole('button', { name: 'Add fingerprint' }).click();
  await expect(modal(page)).toBeVisible();
  await expect(modal(page).getByLabel(/number/i)).toHaveCount(0);
  await getIcon(page, await icons.site(id));
  await expect(modal(page).getByTestId('fp-site-icon').getByAltText('Site icon')).toHaveAttribute('src', /^data:image\/png;base64,/);
  await modal(page).getByLabel(/^Name/).fill(name);
  await modal(page).getByLabel('Category').selectOption('other');
  // THE icon field: Choose an icon opens the one icon editor (Task 68b); type the name there.
  await modal(page).getByRole('button', { name: /Choose an icon/ }).click();
  const iconDlg = page.getByRole('dialog', { name: 'Edit icon' });
  await iconDlg.getByRole('combobox', { name: /Iconify icon name/ }).fill('mdi:dns');
  // The icon dialog's Save keeps its change (its × would throw it away: tenet 5).
  await iconDlg.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(modal(page).getByTestId('icon-summary-text')).toHaveText('mdi:dns');
  await modal(page).getByRole('button', { name: 'Create' }).click();
  await expect(modal(page)).toHaveCount(0);

  const row = rowFor(page, name);
  await expect(row).toBeVisible();
  // The list carries no picture: each loads from its own admin-only address, and really draws.
  const listImg = row.locator('td.site-icon-cell img');
  await expect(listImg).toHaveAttribute('src', /^\/api\/discovery\/fingerprints\/-?\d+\/site-icon$/);
  await expect.poll(() => listImg.evaluate((i: HTMLImageElement) => i.complete && i.naturalWidth)).toBe(16);
  const listBody = await (await page.request.get('/api/discovery/fingerprints')).text();
  expect(listBody).not.toContain('data:');
  await expect(row).toContainText('Yours');
  await expect(page.getByRole('columnheader', { name: 'Site icon' })).toBeVisible();
  await expect(page.getByRole('columnheader', { name: /number/i })).toHaveCount(0);

  // The same site again: already recognised, with a link to it; Create is off.
  await page.getByRole('button', { name: 'Add fingerprint' }).click();
  await getIcon(page, await icons.site(id));
  await expect(modal(page).getByRole('link', { name: `Already recognised as "${name}"` })).toBeVisible();
  await expect(modal(page).getByRole('button', { name: 'Create' })).toBeDisabled();
  await modal(page).getByRole('button', { name: 'Cancel' }).click();

  // Edit: the stored picture shows read-only (no address), the name changes.
  await page.getByRole('button', { name: `Edit ${name}` }).click();
  await expect(modal(page).getByTestId('fp-site-icon').getByAltText('Site icon')).toHaveAttribute('src', /\/site-icon$/);
  await expect(modal(page).getByLabel('Site address')).toHaveCount(0);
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
  expect((body.fingerprints as { name: string }[]).some((f) => f.name === renamed)).toBe(false);
});

test('an unknown category: the form resets it to Other and says so; the server still refuses it', async ({ page }) => {
  const hash = freshHash();
  await page.goto(PAGE);
  await page.getByRole('button', { name: 'Add fingerprint' }).click();
  await modal(page).getByLabel(/^Name/).fill('Bad category');
  // The select only offers valid categories; force one the server does not know.
  await modal(page).getByLabel('Category').evaluate((el: HTMLSelectElement) => {
    const o = document.createElement('option');
    o.value = 'nonsense'; o.textContent = 'Nonsense';
    el.appendChild(o);
    el.value = 'nonsense';
    el.dispatchEvent(new Event('change', { bubbles: true }));
  });
  // The field puts an unknown value back to Other and says its category no longer exists.
  await expect(modal(page).getByTestId('category-gone')).toContainText('Its category no longer exists');
  await expect(modal(page).getByLabel('Category')).toHaveValue('other');
  await modal(page).getByRole('button', { name: 'Cancel' }).click();
  await expect(rowFor(page, 'Bad category')).toHaveCount(0);

  // A direct request with an unknown category is still refused, with the reason.
  const csrf = await getCsrfToken(page.context());
  const res = await page.request.post('/api/discovery/fingerprints', {
    headers: { 'X-CSRF-Token': csrf },
    data: { hash, name: 'Bad category', category: 'nonsense', icon: '' },
  });
  expect(res.status()).toBe(400);
  expect(await res.text()).toContain('unknown category');
});

test('an address with a path uses the site\'s main page icon and says so', async ({ page }) => {
  const id = `path${Date.now().toString(36)}`;
  await page.goto(PAGE);
  await page.getByRole('button', { name: 'Add fingerprint' }).click();
  await getIcon(page, `${await icons.site(id)}admin?from=e2e`);
  await expect(modal(page).getByTestId('fp-used-root')).toHaveText("HOPS uses the site's main page icon, as a scan does.");
  await modal(page).getByRole('button', { name: 'Cancel' }).click();
});

test('Get icon says plainly when the address doesn\'t answer or the site has no icon; Create first asks for the icon', async ({ page }) => {
  await page.goto(PAGE);
  await page.getByRole('button', { name: 'Add fingerprint' }).click();
  await modal(page).getByLabel(/^Name/).fill('No icon yet');
  await modal(page).getByRole('button', { name: 'Create' }).click();
  await expect(modal(page).getByRole('alert')).toContainText("Get the site's icon first");
  await getIcon(page, icons.closed);
  await expect(modal(page).getByRole('alert').first()).toContainText('no answer from that address');
  await getIcon(page, icons.plain);
  await expect(modal(page).getByRole('alert').first()).toContainText('That site has no icon');
  await expect(modal(page).getByAltText('Site icon')).toHaveCount(0);
  await modal(page).getByRole('button', { name: 'Cancel' }).click();
});

test('CSV import reports every line: 2 added (one filed under Other), 1 skipped, 1 refused with its line number', async ({ page }) => {
  const good = freshHash();
  const bad = freshHash();
  const csv = [
    'hash,name,category,icon',
    `${good},Import good ${good},other,mdi:dns`, // line 2: added
    `${good},Import repeat,other,`, // line 3: duplicate of line 2 -> skipped
    `${bad},Import bad,nonsense,`, // line 4: added under Other (its category is not on this HOPS)
    'abc,Import refused,other,', // line 5: refused (not a number)
    '',
  ].join('\n');
  await page.goto(PAGE);
  await page.locator('input[type=file]').setInputFiles({ name: 'fp.csv', mimeType: 'text/csv', buffer: Buffer.from(csv) });

  // Task 74 (D11): first what the import will do, with nothing stored; then Import.
  const preview = page.getByRole('region', { name: 'What the import will do' });
  await expect(preview.getByTestId('import-preview')).toContainText('would add 2, skip 1 and refuse 1');
  await expect(rowFor(page, `Import good ${good}`)).toHaveCount(0);
  await preview.getByRole('button', { name: 'Import 2 fingerprints' }).click();

  const report = page.getByRole('region', { name: 'Import result' });
  await expect(report.getByText('2 added, 1 skipped, 1 refused')).toBeVisible();
  const table = report.getByRole('table', { name: 'Import report' });
  await expect(table.getByRole('row').filter({ hasText: 'added' }).filter({ hasText: `Import good ${good}` })).toContainText('2');
  await expect(table.getByRole('row').filter({ hasText: `Import bad` })).toContainText('filed under Other');
  await expect(table.getByRole('row').filter({ hasText: 'skipped' })).toContainText('duplicate of line 2');
  const refused = table.getByRole('row').filter({ hasText: 'refused' });
  await expect(refused).toContainText('5');

  // The refused-only toggle narrows the report to the refused line.
  await report.getByRole('checkbox', { name: /Refused only/ }).check();
  await expect(table.getByRole('row')).toHaveCount(3); // header + the refused line + the line filed under Other (never hidden)
  await expect(rowFor(page, `Import good ${good}`)).toBeVisible();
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
  expect(dl.suggestedFilename()).toMatch(/^hops-icon-fingerprints-\d{4}-\d{2}-\d{2}\.csv$/);
  const stream = await dl.createReadStream();
  let text = '';
  for await (const chunk of stream) text += chunk.toString();
  expect(text.startsWith('hash,name,category,icon')).toBe(true);
  expect(text).toContain(`${hash},Export ${hash}`);
});

test('the checked built-ins are listed read-only, and one can be switched off and back on', async ({ page }) => {
  await page.goto(PAGE);
  const filters = page.getByRole('group', { name: 'Show' });
  await expect(filters.getByRole('button', { name: /^Built-in \d+ in all/ })).toBeVisible();
  await filters.getByRole('button', { name: /^Built-in/ }).click();
  await expect(page.getByText('This version ships no built-in fingerprints')).toHaveCount(0);
  const row = rowFor(page, 'Sonarr');
  // No picture of a built-in's site icon: its own icon shows there, and never its number.
  await expect(row.locator('td.site-icon-cell [data-testid="site-icon-fallback"]')).toBeVisible();
  await expect(row).not.toContainText('-783485946');
  await expect(row.getByRole('button', { name: /^(Edit|Delete)/ })).toHaveCount(0);
  const csrf = await getCsrfToken(page.context());
  try {
    await row.getByRole('button', { name: /^Turn off/ }).click();
    await expect(row.locator('.badge', { hasText: /^Off$/ })).toBeVisible();
    const off = await page.request.get('/api/discovery/fingerprints/-783485946');
    expect(off.status()).toBe(404); // switched off: it no longer matches
    await row.getByRole('button', { name: /^Turn on/ }).click();
    await expect(row.locator('.badge', { hasText: /^Off$/ })).toHaveCount(0);
    const on = await page.request.get('/api/discovery/fingerprints/-783485946');
    expect(on.status()).toBe(200);
  } finally {
    await page.request.post('/api/discovery/fingerprints/-783485946/builtin', {
      headers: { 'X-CSRF-Token': csrf }, data: { off: false },
    });
  }
});

// Task 68: each fingerprint's buttons are inside the table (their own line under the row, as Detectors
// and Discovery's results), at desktop width and the narrowest Settings screen (481 px: at 480 px and
// narrower Settings needs a bigger screen, Task 92).
for (const width of [481, 1280]) {
  test(`the fingerprints' row buttons are inside the table at ${width} px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/settings/discovery/fingerprints');
    const table = page.locator('table.fingerprints');
    await expect(table).toBeVisible();
    const frame = (await page.locator('.table-scroll').first().boundingBox())!;
    const buttons = table.locator('tbody.fingerprint .row-actions button');
    const n = Math.min(await buttons.count(), 10);
    expect(n).toBeGreaterThan(0);
    for (let i = 0; i < n; i++) {
      const b = (await buttons.nth(i).boundingBox())!;
      expect(b.x).toBeGreaterThanOrEqual(frame.x - 0.5);
      expect(b.x + b.width).toBeLessThanOrEqual(frame.x + frame.width + 0.5);
    }
    expect(await table.locator('.badge').first().evaluate((e) => getComputedStyle(e).textTransform)).toBe('none');
  });
}
