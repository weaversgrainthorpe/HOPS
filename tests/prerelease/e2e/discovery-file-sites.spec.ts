import { test, expect, type Page } from './fixtures';
import { getCsrfToken, deleteDashboardsNamed } from '../helpers';
import { startSites, type FixtureSites } from './fileSitesSite';

// Settings › Discovery › Sites from a file (Task 104): upload a Caddyfile naming two fake sites on
// loopback (127.0.0.1 counts as yours) and one public address (a documentation range, left out at
// upload: never stored or opened), see the counts, open the check's results and add one site to a dashboard, check
// again (nothing new), then forget the list. Real browser: the file chooser, the live progress and
// the Add dialog.

const DASH = 'File sites e2e';

let sites: FixtureSites;

async function headers(page: Page) {
	return { 'X-CSRF-Token': await getCsrfToken(page.context()) };
}

/** No scan may be running (a file check needs the one scan slot), and nothing is remembered. */
async function cleanSlate(page: Page) {
	const h = await headers(page);
	const active = async (): Promise<string[]> => {
		const r = await page.request.get('/api/discovery/scans');
		expect(r.ok(), `list scans: ${r.status()}`).toBeTruthy();
		return ((await r.json()).scans ?? [])
			.filter((s: { state: string }) => s.state === 'running' || s.state === 'pending')
			.map((s: { id: string }) => s.id);
	};
	for (const id of await active()) {
		const c = await page.request.post(`/api/discovery/scans/${id}/cancel`, { headers: h });
		expect([200, 202, 204, 409].includes(c.status()), `cancel scan ${id}: ${c.status()}`).toBeTruthy();
	}
	await expect.poll(active, { message: 'earlier scans stopped', timeout: 15_000 }).toEqual([]);
	const f = await page.request.delete('/api/discovery/file-sites', { headers: h });
	expect(f.status(), `forget: ${await f.text()}`).toBe(204);
}

test.describe.configure({ mode: 'serial' });

test.describe('Sites from a file', () => {
	test.beforeAll(async () => {
		sites = await startSites(['Fixture Wiki', 'Fixture Notes']);
	});
	test.afterAll(async () => {
		await sites?.close();
	});

	test('upload a Caddyfile, add a site, check again, forget', async ({ page }) => {
		test.setTimeout(120_000);
		await page.setViewportSize({ width: 1280, height: 900 });
		await page.goto('/settings/discovery/file');
		await cleanSlate(page);
		await page.reload();
		await expect(page.getByRole('heading', { name: 'Sites from a file', level: 2 })).toBeVisible();
		await expect(page.getByText('No remembered addresses yet.')).toBeVisible();

		const [wiki, notes] = sites.bases;
		const caddyfile = [
			'# My reverse proxy',
			`${wiki} {`,
			'\trespond "wiki"',
			'}',
			`${notes} {`,
			'\trespond "notes"',
			'}',
			'# docs: http://192.0.2.10/help',
			''
		].join('\n');
		await page.getByTestId('file-sites-input').setInputFiles({ name: 'Caddyfile', mimeType: 'text/plain', buffer: Buffer.from(caddyfile) });

		// What the file held (UploadResults), then the check's summary once it ends.
		const report = page.getByTestId('upload-report');
		await expect(report).toContainText('Found 3 addresses in the file (2 new to HOPS).');
		// The public IP address is left out before anything is stored (Task 113, F2), and said.
		await expect(report).toContainText("1 address in this file isn't on your home network, so HOPS left it out. HOPS keeps no list of public sites.");
		// The report takes the focus (keyboard and screen-reader users keep their place).
		await expect(report.getByText('Found 3 addresses in the file (2 new to HOPS).')).toBeFocused();
		const summary = page.getByTestId('check-summary');
		await expect(summary).toBeVisible({ timeout: 60_000 });
		await expect(summary).toContainText(/2\s*are yours/);
		await expect(summary).not.toContainText('ignored: not on your home network'); // never stored, so never judged
		await expect(summary).toContainText(/2\s*answered/);
		// Only the two home addresses are remembered.
		await expect(page.locator('h3', { hasText: 'Remembered addresses' })).toContainText('(2)');
		await expect(page.getByTestId('remembered')).toContainText('Last uploaded');
		// Each address's last answer, in words (the list is open, with its search).
		await expect(page.getByTestId('kept-list').getByRole('searchbox', { name: 'Search' })).toBeVisible();
		await expect(page.locator(`tr[data-address="${wiki}"]`)).toContainText('Answered');
		await expect(page.getByTestId('ignored-list')).toHaveCount(0);
		await expect(page.locator('body')).not.toContainText('192.0.2.10');

		// The check's results: "From your file", full addresses, Check again (no Re-scan).
		await report.getByRole('link', { name: 'See what was found' }).click();
		await expect(page).toHaveURL(/\/settings\/discovery\/(?!file$)[^/]+$/);
		const firstCheck = page.url().split('/').pop()!;
		await expect(page.getByRole('heading', { name: 'Check results', level: 2 })).toBeVisible();
		await expect(page).toHaveTitle('Check results — HOPS');
		await expect(page.locator('.sub')).toContainText('From your file');
		await expect(page.locator('.sub')).not.toContainText('from-file');
		const rows = page.locator('table.results tbody.result');
		await expect(rows).toHaveCount(2, { timeout: 15_000 });
		// Each row shows the full remembered address (the order is the server's; the set is what matters).
		const shown = (await page.locator('.file-address').allInnerTexts()).map((t) => t.trim().replace(/\/$/, '')).sort();
		expect(shown).toEqual([wiki, notes].sort());
		await expect(page.getByRole('button', { name: 'Re-scan' })).toHaveCount(0);
		await expect(page.getByRole('button', { name: 'Check again' })).toBeVisible();

		// Add the wiki to a new dashboard.
		for (const box of await rows.locator('input[type="checkbox"]').all()) await box.uncheck();
		// The row's name is in its name box, so the row is found by its address.
		const exact = (b: string) => new RegExp(`^\\s*${b.replace(/[.]/g, '\\.')}/?\\s*$`);
		const wikiRow = rows.filter({ has: page.locator('.file-address', { hasText: exact(wiki) }) });
		await expect(wikiRow.locator('input[type="text"]').first()).toHaveValue('Fixture Wiki');
		await wikiRow.locator('input[type="checkbox"]').check();
		await page.getByRole('button', { name: 'Add 1 to dashboard' }).click();
		const dialog = page.getByRole('dialog', { name: 'Add 1 tile to a dashboard' });
		await dialog.getByLabel('A new dashboard').check();
		await dialog.getByLabel('New dashboard name').fill(DASH);
		await dialog.getByLabel('New tab name').fill('Found');
		await dialog.getByRole('button', { name: 'Add', exact: true }).click();
		await expect(dialog).toHaveCount(0, { timeout: 15_000 });
		// Add opens the new dashboard, with the site's tile on it.
		await expect(page.getByText('Fixture Wiki', { exact: true })).toBeVisible({ timeout: 15_000 });
		const cfg = JSON.stringify(await (await page.request.get('/api/config')).json());
		expect(cfg).toContain(DASH);
		expect(cfg).toContain(wiki.replace('http://', ''));

		try {
			await page.goto(`/settings/discovery/${firstCheck}`);
			await expect(page.getByText('1 already added ·')).toBeVisible();
			// Check again: a new check, compared with the first one, with nothing new.
			await page.getByRole('button', { name: 'Check again' }).click();
			await expect(page).not.toHaveURL(new RegExp(`/${firstCheck}$`));
			await expect(page.getByTestId('diff-summary')).toContainText('0 new, 0 gone', { timeout: 60_000 });
			await expect(page.getByTestId('nothing-new')).toContainText('Nothing new since the');
			await expect(page.locator('table.results tbody.result')).toHaveCount(0);

			// The list page names both checks "From your file".
			await page.goto('/settings/discovery');
			await expect(page.locator('table.scans tbody tr td:nth-child(2)').filter({ hasText: 'From your file' })).toHaveCount(2);
			await expect(page.locator('table.scans')).not.toContainText('from-file');

			// Forget these: asks first, then the list is empty.
			await page.goto('/settings/discovery/file');
			await expect(page.locator('h3', { hasText: 'Remembered addresses' })).toContainText('(2)');
			await page.getByRole('button', { name: 'Forget these' }).click();
			const ask = page.getByRole('dialog', { name: 'Forget the remembered addresses?' });
			await expect(ask).toContainText("This can't be undone.");
			await ask.getByRole('button', { name: 'Forget these' }).click();
			await expect(page.getByText('No remembered addresses yet.')).toBeVisible();
			// Nothing remembered and never checked: the button reads Check now (PW3-11), off.
			await expect(page.getByRole('button', { name: 'Check now' })).toBeDisabled();
		} finally {
			await deleteDashboardsNamed(page, [DASH]);
		}
	});

	test('at 720 px (the narrowest Settings) the page fits the width', async ({ page }) => {
		await page.setViewportSize({ width: 720, height: 800 });
		await page.goto('/settings/discovery/file');
		await expect(page.getByRole('heading', { name: 'Sites from a file', level: 2 })).toBeVisible();
		await expect(page.getByRole('button', { name: 'Find sites' })).toBeVisible();
		expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
	});
});
