import { test, expect, type Page } from './fixtures';
import { getCsrfToken, deleteDashboardsNamed } from '../helpers';
import { startSites, type FixtureSites } from './fileSitesSite';

// Settings › Discovery › Sites from a file (Task 104, Task 126): upload a Caddyfile naming two fake
// sites on loopback (127.0.0.1 counts as yours) and one public address (a documentation range, left
// out at upload: never stored or opened). The upload goes straight to the check's results page (as a
// scan), which says what the file held, what was checked and what was skipped (with Diagnostics).
// Add one site to a dashboard, check again (nothing new), open the folded remembered list, forget
// it, then paste text and Find sites. Real browser: the file chooser, the live progress and the Add
// dialog.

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

	test('upload a Caddyfile, add a site, check again, forget, paste', async ({ page }) => {
		test.setTimeout(150_000);
		await page.setViewportSize({ width: 1280, height: 900 });
		await page.goto('/settings/discovery/file');
		await cleanSlate(page);
		await page.reload();
		await expect(page.getByRole('heading', { name: 'Sites from a file', level: 2 })).toBeVisible();
		// Task 126: the page says what is expected, which sources and formats; nothing remembered, no fold.
		await expect(page.locator('.lede')).toContainText('Already have a list of your sites somewhere?');
		await expect(page.getByTestId('file-sources')).toContainText('Reverse proxy settings:');
		await expect(page.getByTestId('file-sites-about')).toContainText('Any text file up to 5 MB.');
		await expect(page.getByTestId('remembered')).toHaveCount(0);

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
		// Upload a file sits in the one input area, beside the paste box; Find sites starts the check.
		const area = page.getByTestId('file-input-area');
		await expect(area.getByRole('button', { name: 'Upload a file' })).toBeVisible();
		await area.getByTestId('file-sites-input').setInputFiles({ name: 'Caddyfile', mimeType: 'text/plain', buffer: Buffer.from(caddyfile) });
		// Choosing starts nothing: the file fills the input area (name, size, ×), the paste box is off.
		await expect(area.getByTestId('chosen-file')).toContainText('Caddyfile');
		await expect(area.getByLabel('or paste the text here:')).toBeDisabled();
		await expect(page).toHaveURL(/\/settings\/discovery\/file$/);
		await area.getByRole('button', { name: 'Find sites' }).click();

		// Straight to the check's results page, as a scan: "From your file", full addresses, Check again.
		await expect(page).toHaveURL(/\/settings\/discovery\/(?!file$)[^/]+$/);
		const firstCheck = page.url().split('/').pop()!;
		await expect(page.getByRole('heading', { name: 'Check results', level: 2 })).toBeVisible();
		await expect(page).toHaveTitle('Check results — HOPS');
		await expect(page.locator('.sub')).toContainText('From your file');
		await expect(page.locator('.sub')).not.toContainText('from-file');
		const rows = page.locator('table.results tbody.result');
		await expect(rows).toHaveCount(2, { timeout: 60_000 });
		await expect(page.getByRole('button', { name: 'Check again' })).toBeVisible({ timeout: 30_000 });
		// What the old "Last check" summary said, where a scan says it: what the file held and what was
		// checked (the info note), and what was skipped (a note linking to Diagnostics).
		const note = page.getByTestId('file-note');
		await expect(note).toContainText('Your file had 3 addresses (2 new to HOPS).');
		await expect(note).toContainText('HOPS checked 2 addresses on your home network, all from this file. 2 answered.');
		// The public IP address is left out before anything is stored (Task 113, F2), and said.
		const skipped = page.getByTestId('skipped-note');
		await expect(skipped).toContainText("1 of this file's addresses was skipped: it's an internet site, not on your home network. See Discovery › Diagnostics.");
		await expect(page.locator('body')).not.toContainText('192.0.2.10');
		// Each row shows the full remembered address (the order is the server's; the set is what matters).
		const shown = (await page.locator('.file-address').allInnerTexts()).map((t) => t.trim().replace(/\/$/, '')).sort();
		expect(shown).toEqual([wiki, notes].sort());
		await expect(page.getByRole('button', { name: 'Re-scan' })).toHaveCount(0);

		// Diagnostics lists what was skipped, for this check.
		await skipped.getByRole('link', { name: 'Discovery › Diagnostics' }).click();
		await expect(page).toHaveURL(new RegExp(`/settings/discovery/diagnostics\\?scan=${firstCheck}#skipped$`));
		await expect(page.getByTestId('skipped')).toContainText("1 address is an internet site, not on your home network, so it wasn't checked.");
		await page.goto(`/settings/discovery/${firstCheck}`);
		await expect(rows).toHaveCount(2);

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
		// A new dashboard's one tab is Home, as any new dashboard: no tab name to type (owner 2026-11-23).
		await expect(dialog.getByLabel('New tab name')).toHaveCount(0);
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
			// Check again started no upload: only what it checked is said.
			await expect(page.getByTestId('file-note')).toHaveText('HOPS checked 2 remembered addresses on your home network. 2 answered.');

			// The list page names both checks "From your file".
			await page.goto('/settings/discovery');
			await expect(page.locator('table.scans tbody tr td:nth-child(2)').filter({ hasText: 'From your file' })).toHaveCount(2);
			await expect(page.locator('table.scans')).not.toContainText('from-file');

			// The remembered list is folded, with its count; inside, each address's last answer.
			await page.goto('/settings/discovery/file');
			const fold = page.getByTestId('remembered');
			await expect(fold.locator('summary')).toHaveText('Addresses HOPS remembers from your file (2)');
			await expect(page.getByTestId('kept-list')).toBeHidden();
			await fold.locator('summary').click();
			await expect(fold).toContainText('Last uploaded');
			await expect(fold.getByRole('searchbox', { name: 'Search' })).toBeVisible();
			await expect(page.locator(`tr[data-address="${wiki}"]`)).toContainText('Answered');
			await expect(page.getByTestId('ignored-list')).toHaveCount(0);

			// Forget these: asks first, then the fold goes.
			await fold.getByRole('button', { name: 'Forget these' }).click();
			const ask = page.getByRole('dialog', { name: 'Forget the remembered addresses?' });
			await expect(ask).toContainText("This can't be undone.");
			await ask.getByRole('button', { name: 'Forget these' }).click();
			await expect(page.getByTestId('remembered')).toHaveCount(0);

			// Paste the text and click Find sites: the same way, straight to the check's results.
			await area.getByLabel('or paste the text here:').fill(`My notes\n${notes}\n`);
			await area.getByRole('button', { name: 'Find sites' }).click();
			await expect(page).toHaveURL(/\/settings\/discovery\/(?!file$)[^/]+$/);
			// Same site as the last check, so What's new shows nothing new: All lists it.
			await expect(page.getByTestId('file-note')).toContainText('Your file had 1 address (1 new to HOPS).', { timeout: 60_000 });
			await expect(page.getByTestId('file-note')).toContainText('HOPS checked 1 address on your home network, all from this file. 1 answered.', { timeout: 60_000 });
			await page.getByTestId('diff-bar').getByRole('button', { name: /^All/ }).click();
			await expect(page.locator('table.results tbody.result')).toHaveCount(1);
			await expect(page.getByTestId('skipped-note')).toHaveCount(0);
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
