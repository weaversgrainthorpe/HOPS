import { test, expect, type Page } from './fixtures';
import { getCsrfToken, deleteDashboardsNamed, seedDashboard } from '../helpers';
import { startSites, type FixtureSites } from './fileSitesSite';

// Settings › Discovery › Sites from a file (Tasks 104, 126, 142 and 146; phase 3.7c): upload a Caddyfile naming two
// fake sites on loopback (the wiki twice: checked once, the copy listed with its result's same-page addresses, saying the file has it more than once) and one internet address (a documentation range). HOPS checks every address in a file,
// internet sites too (owner 2026-12-12); this test build (--status-loopback-only, the e2e server's flag) opens nothing
// but this computer, so the internet address is listed under Not checked with the test build's words, and nothing
// leaves the machine. The chosen file's start shows in the box, read-only. Check file goes straight to Settings ›
// Discovery (the latest scan, shown on the page itself), which says how many addresses the file had and where each
// one went. Add one site to a dashboard, give HOPS the same file again (a new check of that file only: the added site's
// row is Added, read-only), paste text naming the other site, which a tile elsewhere has as its away link (its row
// stays in the list, unticked, marked Already a tile, and its Locate goes to that tile), then Clear the check. Real
// browser: the file chooser, the live progress, the Add dialog, Locate and Clear.

const DASH = 'File sites e2e';
const AWAY_DASH = 'File sites away e2e';
const AWAY_PATH = 'file-sites-away-e2e';

let sites: FixtureSites;

async function headers(page: Page) {
	return { 'X-CSRF-Token': await getCsrfToken(page.context()) };
}

/** No scan may be running (a file check needs the one scan slot). */
async function cleanSlate(page: Page) {
	const h = await headers(page);
	const running = async (): Promise<boolean> => {
		const r = await page.request.get('/api/discovery/scan');
		expect(r.ok(), `the latest scan: ${r.status()}`).toBeTruthy();
		return (await r.json()).scan?.state === 'running';
	};
	if (await running()) {
		const c = await page.request.post('/api/discovery/scan/cancel', { headers: h });
		expect([200, 404, 409].includes(c.status()), `cancel the scan: ${c.status()}`).toBeTruthy();
	}
	await expect.poll(running, { message: 'the earlier scan stopped', timeout: 15_000 }).toBe(false);
}

test.describe.configure({ mode: 'serial' });

test.describe('Sites from a file', () => {
	test.beforeAll(async () => {
		sites = await startSites(['Fixture Wiki', 'Fixture Notes']);
	});
	test.afterAll(async () => {
		await sites?.close();
	});

	test('upload a Caddyfile, add a site, give the same file again, paste', async ({ page }) => {
		test.setTimeout(150_000);
		await page.setViewportSize({ width: 1280, height: 900 });
		await page.goto('/settings/discovery/file');
		await cleanSlate(page);
		await page.reload();
		await expect(page.getByRole('heading', { name: 'Sites from a file', level: 2 })).toBeVisible();
		// Task 142 / phase 3.7c: the top of the page says a check replaces the latest scan or check and HOPS never keeps
		// the file; no list is remembered between checks. The about line: up to Largest import file (50 MB by
		// default), and every address is checked, at home or on the internet.
		const lede = page.getByTestId('file-sites-lede');
		await expect(lede).toContainText('it checks up to 1,000 addresses from it (any more are listed under Not checked), the same way a scan does.');
		await expect(lede).toContainText('A new check replaces your latest scan or check; its results show on Settings › Discovery.');
		await expect(lede).toContainText('HOPS never keeps the file itself: to check again later, give it the file again.');
		await expect(page.getByTestId('file-sources')).toContainText('Reverse proxy settings:');
		const about = page.getByTestId('file-sites-about');
		await expect(about).toContainText('Any text file up to 50 MB (the Largest import file setting, on Settings › Global settings › Uploads).');
		await expect(about).toContainText('HOPS checks the web addresses in it, on your home network or on the internet: it opens each page to read its name and icon (the icon is saved in HOPS only when you add the site).');
		await expect(about).toContainText('It checks up to 1,000 addresses from one file and lists the rest as not checked. Each address that answers with a page is a result of its own; addresses that open the same page share one.');
		await expect(page.getByTestId('remembered')).toHaveCount(0);
		await expect(page.getByRole('button', { name: /Check (now|again)|Forget/ })).toHaveCount(0);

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
			`# the wiki again: ${wiki}`,
			''
		].join('\n');
		const giveFile = async () => {
			const area = page.getByTestId('file-input-area');
			await expect(area.getByRole('button', { name: 'Upload a file' })).toBeVisible();
			await area.getByTestId('file-sites-input').setInputFiles({ name: 'Caddyfile', mimeType: 'text/plain', buffer: Buffer.from(caddyfile) });
			// Choosing starts nothing: the file fills the input area (name, size, ×), and the box shows the file's start,
			// read-only (phase 3.7c c8): this file is short, so all of it.
			await expect(area.getByTestId('chosen-file')).toContainText('Caddyfile');
			const box = area.getByLabel('or paste the text here:');
			await expect(box).toBeDisabled();
			await expect(box).toHaveValue(caddyfile);
			await expect(area.getByTestId('chosen-hint')).toHaveText('This is the start of the file you chose. Check file reads all of it. To paste text instead, remove the file (×).');
			await expect(page).toHaveURL(/\/settings\/discovery\/file$/);
			await area.getByRole('button', { name: 'Check file' }).click();
			// Straight to Settings › Discovery, which shows the latest scan or check itself (phase 3.7c); the new check
			// replaces the one before.
			await expect(page).toHaveURL(/\/settings\/discovery$/);
			await expect(page.getByText('Started checking the addresses in your file')).toBeVisible();
		};
		await giveFile();

		// The check is on Settings › Discovery, as a scan: "From your file", full addresses; no Re-scan for a check (to
		// check a file again, Sites from a file is in the header) and no second "Check a file" (E1 (a)).
		await expect(page.getByRole('heading', { name: 'Discovery', level: 2 })).toBeVisible();
		await expect(page).toHaveTitle('Discovery — HOPS');
		await expect(page.locator('.sub')).toContainText('From your file');
		await expect(page.locator('.sub')).not.toContainText('from-file');
		const rows = page.locator('table.results[aria-label="Sites found"] tbody.result');
		await expect(rows).toHaveCount(2, { timeout: 60_000 });
		const header = page.locator('.section-header');
		await expect(header.getByRole('button', { name: 'Sites from a file', exact: true })).toBeVisible();
		await expect(page.getByTestId('check-a-file')).toHaveCount(0);
		await expect(page.getByRole('button', { name: 'Check again' })).toHaveCount(0);
		await expect(page.getByRole('button', { name: 'Re-scan' })).toHaveCount(0);
		// Where every address went (Task 142; the counts line since phase 3.7c c3): only the groups that aren't 0.
		const groups = page.getByTestId('file-groups');
		await expect(page.getByTestId('file-found')).toHaveText("Your file had 4 addresses: 2 became results, 1 opened the same page as another address and 1 wasn't checked.", { timeout: 30_000 });
		await expect(page.getByTestId('already-tile')).toHaveCount(0);
		// The internet address is checked like any other (owner 2026-12-12): this test build opens only this computer,
		// so it is under Not checked, with its full address from the file and the test build's words; never opened.
		await expect(groups.locator('li[data-testid^="file-line-"]')).toHaveCount(2);
		// The file names the wiki twice (owner 2026-12-13): checked once, the second time listed with the result's
		// same-page addresses, saying the file has it more than once.
		const samePage = groups.getByTestId('file-line-same-page');
		await expect(samePage.locator('summary')).toHaveText('Same page as another address in your file (1)');
		await samePage.locator('summary').click();
		await expect(samePage.locator('tbody tr td')).toHaveText([wiki, 'Your file has this address more than once. HOPS treated them as one.']);
		await expect(page.locator('body')).not.toContainText('Other paths');
		const notChecked = groups.getByTestId('file-line-not-checked');
		await expect(notChecked.locator('summary')).toHaveText('Not checked (1)');
		await notChecked.locator('summary').click();
		await expect(notChecked.locator('thead th')).toHaveText(['Address', 'Why']);
		await expect(notChecked.locator('tbody tr td')).toHaveText(['http://192.0.2.10/help', 'This test build of HOPS opens only addresses on this computer']);
		await expect(groups.getByTestId('file-line-public')).toHaveCount(0);
		await expect(page.locator('body')).not.toContainText('Public sites');
		await expect(page.getByTestId('file-not-adding-up')).toHaveCount(0);
		// Each row shows the full address from the file (the order is the server's; the set is what matters).
		const shown = (await page.locator('.file-address').allInnerTexts()).map((t) => t.trim().replace(/\/$/, '')).sort();
		expect(shown).toEqual([wiki, notes].sort());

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
		// The wiki's tile has the row's address (so the next check of the file shows the row as Added).
		// The wire form (GET /api/config): items, a folder's under its `folder` part, a link tile's address in `link`.
		type Node = { id: string; kind?: string; link?: { url?: string }; folder?: { items?: Node[] } };
		const doc = (await (await page.request.get('/api/config')).json()) as { dashboards: Array<{ name: string; tabs: Array<{ items: Node[] }> }> };
		// Added tiles go in their category's folder: walk folders too.
		const all = (list: Node[]): Node[] => list.flatMap((n) => [n, ...all(n.folder?.items ?? [])]);
		const wikiTile = all(doc.dashboards.find((d) => d.name === DASH)!.tabs.flatMap((t) => t.items)).find((n) => n.kind === 'link' && (n.link?.url ?? '').startsWith(wiki))!;
		expect(wikiTile, 'the added wiki tile').toBeTruthy();

		try {
			await page.goto('/settings/discovery');
			await expect(page.getByText('1 already added ·')).toBeVisible();

			// The same file again: a new check of that file only, replacing the first. The wiki's address is now a tile's,
			// so its row is Added (phase 3.7b: Added follows a tile with the row's address, worked out when the scan is
			// read): read-only, no tick box, counted in "already added", and Tick all leaves it out.
			await page.goto('/settings/discovery/file');
			await giveFile();
			await expect(page.getByTestId('file-found')).toHaveText("Your file had 4 addresses: 2 became results, 1 opened the same page as another address and 1 wasn't checked.", { timeout: 60_000 });
			await expect(page.getByTestId('file-line-not-checked').locator('summary')).toHaveText('Not checked (1)');
			await expect(rows).toHaveCount(2);
			const again = rows.filter({ has: page.locator('.file-address', { hasText: exact(wiki) }) });
			const notesRow = rows.filter({ has: page.locator('.file-address', { hasText: exact(notes) }) });
			await expect(again.locator('.badge', { hasText: /^Added$/ })).toHaveAttribute('title', "A tile on one of your dashboards already has this address: it won't be added again.");
			await expect(again.locator('input[type="checkbox"]')).toHaveCount(0);
			await expect(again.getByTestId('already-tile')).toHaveCount(0);
			await expect(page.getByText('1 already added ·')).toBeVisible();
			await page.locator('[data-tick-all] input').check();
			await expect(notesRow.locator('input[type="checkbox"]')).toBeChecked();
			await expect(page.getByRole('button', { name: 'Add 1 to dashboard' })).toBeVisible();

			// Settings › Discovery shows the latest check itself, named "From your file" (HOPS keeps one scan, the
			// latest): no list of scans.
			await page.goto('/settings/discovery');
			await expect(page.locator('.sub')).toContainText('From your file');
			await expect(page.locator('table.scans')).toHaveCount(0);

			// A tile elsewhere whose away link is the notes site's address (made-up home address, status checks off).
			const away = await seedDashboard(page, page.context(), AWAY_DASH, `/${AWAY_PATH}`, [{
				id: `${AWAY_PATH}-tab`, name: 'Main', stopsStatusChecks: false, items: [{
					id: `${AWAY_PATH}-tile`, kind: 'link', name: 'Notes away', icon: 'mdi:note-text', size: 'medium', placement: { x: 0, y: 0 },
					link: { url: 'https://notes.example.lan/', awayUrl: notes, openMode: 'sametab', statusCheck: false }
				}]
			}]);

			// Paste the text and click Check file: the same way, straight to Settings › Discovery, about that text only.
			// The notes site is that tile's away link, so its row stays in the list, unticked, marked Already a tile
			// (Task 146); its closed list names the tile, with Locate.
			await page.goto('/settings/discovery/file');
			const area = page.getByTestId('file-input-area');
			await area.getByLabel('or paste the text here:').fill(`My notes\n${notes}\n`);
			await area.getByRole('button', { name: 'Check file' }).click();
			await expect(page).toHaveURL(/\/settings\/discovery$/);
			await expect(page.getByText('Started checking the addresses in your file')).toBeVisible();
			await expect(page.getByTestId('file-found')).toHaveText(
				'Your file had 1 address, and it became a result. 1 is already on your dashboards (left unticked).',
				{ timeout: 60_000 }
			);
			await expect(page.getByTestId('file-already')).toHaveText('1 is already on your dashboards (left unticked).');
			await expect(page.getByTestId('file-groups').locator('li[data-testid^="file-line-"]')).toHaveCount(0);
			await expect(rows).toHaveCount(1);
			const pasted = rows.filter({ has: page.locator('.file-address', { hasText: exact(notes) }) });
			const mark = pasted.getByTestId('already-tile');
			await expect(mark).toHaveText('Already a tile (1)');
			// Closed at first.
			await expect(mark).toHaveAttribute('aria-expanded', 'false');
			await expect(pasted.getByTestId('already-places')).toHaveCount(0);
			await expect(pasted.locator('input[type="checkbox"]')).not.toBeChecked();
			// Tick all leaves it out.
			await expect(page.locator('[data-tick-all] input')).toBeDisabled();
			await expect(pasted.locator('input[type="checkbox"]')).not.toBeChecked();
			// Opened (on the full-width line under the row): the tile, where it is and how it matched; Locate
			// goes to it in this tab and marks it.
			await mark.click();
			const placesList = pasted.getByTestId('already-places');
			await expect(placesList.locator('li .where')).toHaveText([`${AWAY_DASH} › Main › Notes away – its away link`]);
			await placesList.getByRole('button', { name: 'Locate' }).click();
			await expect(page).toHaveURL(new RegExp(`${away.path}$`));
			const tile = page.locator(`.tab-canvas [data-node-id="${AWAY_PATH}-tile"]`);
			await expect(tile).toBeVisible();
			await expect(tile).toHaveAttribute('data-search-hit', /pulse|still/);
			await page.goto('/settings/discovery');
			await expect(page.locator('.sub')).toContainText('From your file');

			// Clear the check (held decision 2 "a"): it asks first, then the page says there is no scan.
			const clear = header.getByRole('button', { name: 'Clear', exact: true });
			await expect(clear).toBeEnabled({ timeout: 30_000 });
			await clear.click();
			const ask = page.getByRole('dialog', { name: 'Clear the latest check?' });
			await expect(ask).toContainText("Its results go, and nothing else changes: your tiles stay as they are. This can't be undone.");
			await ask.getByRole('button', { name: 'Clear', exact: true }).click();
			await expect(page.getByText('Cleared the check')).toBeVisible();
			await expect(page.getByTestId('no-scan')).toBeVisible();
			await expect(page.getByTestId('scan-line')).toHaveCount(0);
			await expect(rows).toHaveCount(0);
			const after = await page.request.get('/api/discovery/scan');
			expect(after.ok(), `the latest scan: ${after.status()}`).toBeTruthy();
			expect((await after.json()).scan ?? null, 'no scan or check is kept after Clear').toBeNull();
		} finally {
			await deleteDashboardsNamed(page, [DASH, AWAY_DASH]);
		}
	});

	test('at 720 px (the narrowest Settings) the page fits the width', async ({ page }) => {
		await page.setViewportSize({ width: 720, height: 800 });
		await page.goto('/settings/discovery/file');
		await expect(page.getByRole('heading', { name: 'Sites from a file', level: 2 })).toBeVisible();
		await expect(page.getByRole('button', { name: 'Check file' })).toBeVisible();
		expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
	});
});
