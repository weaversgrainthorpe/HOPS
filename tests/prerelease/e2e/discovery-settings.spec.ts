import { test, expect, type Page, type Browser, type BrowserContext } from './fixtures';
import { getCsrfToken, signInDialog, openDiscovery, startScan, closeContext } from '../helpers';

// Discovery is a normal Settings
// section. It and its sub-pages live at /settings/discovery…, inside the settings layout: the
// sidebar stays, with Discovery highlighted on every sub-page; the title, width and header actions
// match the other sections; no back arrow. Old /admin/discovery… addresses redirect. In a REAL
// browser: layout, history and redirects need Chromium.

const sidebar = (p: Page) => p.getByRole('navigation', { name: 'Settings sections' });

/** A scan to visit (started, then cancelled, by the shared helper: one scan at a time). */
async function scanId(page: Page): Promise<string> {
	return startScan(page);
}

/** On a Discovery page inside the settings layout: the sidebar with Discovery current, the h2 title, the browser-tab title, no back arrow. */
async function expectDiscoveryPage(page: Page, path: RegExp, heading: string) {
	await expect(page).toHaveURL(path);
	await expect(sidebar(page)).toBeVisible();
	await expect(sidebar(page).locator('[aria-current="page"]')).toHaveCount(1);
	// The section item (its sub-list's first page is called Discovery too).
	await expect(sidebar(page).locator('a.side-item').filter({ hasText: /^\s*Discovery\s*$/ })).toHaveAttribute('aria-current', 'page');
	// The browser tab names the page, as on every settings page.
	await expect(page).toHaveTitle(`${heading} — HOPS`);
	const h2 = page.locator('.settings-content h2.section-title');
	await expect(h2).toHaveCount(1);
	await expect(h2).toHaveText(heading);
	await expect(page.getByRole('heading', { level: 1, name: heading })).toHaveCount(0);
	await expect(page.getByRole('button', { name: /^Back to/ })).toHaveCount(0);
}

async function anonPage(browser: Browser): Promise<{ page: Page; ctx: BrowserContext }> {
	const ctx = await browser.newContext({
		baseURL: test.info().project.use.baseURL, serviceWorkers: 'block', storageState: { cookies: [], origins: [] }
	});
	return { page: await ctx.newPage(), ctx };
}

test.describe('Discovery is a normal Settings section', () => {
	test('the sidebar link opens /settings/discovery, highlighted, with the section header and actions', async ({ page }) => {
		await page.setViewportSize({ width: 1280, height: 900 });
		await page.goto('/settings/dashboards');
		const link = sidebar(page).getByRole('link', { name: 'Discovery', exact: true });
		await expect(link).toHaveAttribute('href', '/settings/discovery');
		await link.click();
		await expectDiscoveryPage(page, /\/settings\/discovery$/, 'Discovery');
		// Its own actions sit in the section header, on the title's row, like Dashboards' Import / New dashboard.
		const header = page.locator('.settings-content .section-header');
		for (const name of ['Sites from a file', 'Detectors', 'Diagnostics', 'New scan']) {
			await expect(header.getByRole('button', { name, exact: true })).toBeVisible();
		}
		// Phase 3.7c: the page shows the latest scan itself; there is no list of scans to open one from.
		await expect(page.locator('table.scans')).toHaveCount(0);
		const title = (await header.locator('h2').boundingBox())!;
		const newScan = (await header.getByRole('button', { name: 'New scan' }).boundingBox())!;
		expect(Math.abs(title.y + title.height / 2 - (newScan.y + newScan.height / 2)), 'actions on the title row').toBeLessThan(20);
	});

	test('the title matches the other sections (size) and the content uses the same width beside the sidebar', async ({ page }) => {
		await page.setViewportSize({ width: 1920, height: 900 });
		await page.goto('/settings/global');
		const globalH2 = await page.locator('.settings-content h2.section-title').evaluate((el) => getComputedStyle(el).fontSize);
		const globalBox = (await page.locator('.settings-content').boundingBox())!;
		for (const path of ['/settings/discovery', '/settings/discovery/new', '/settings/discovery/diagnostics', '/settings/discovery/detectors']) {
			await page.goto(path);
			const h2 = page.locator('.settings-content h2.section-title');
			await expect(h2).toBeVisible();
			expect(await h2.evaluate((el) => getComputedStyle(el).fontSize), `${path} title size`).toBe(globalH2);
			const m = await page.evaluate(() => {
				const side = document.querySelector('nav[aria-label="Settings sections"]')!.closest('aside')!.getBoundingClientRect();
				const content = document.querySelector('.settings-content')!.getBoundingClientRect();
				const body = document.querySelector('.settings-content .page-body')!.firstElementChild!.getBoundingClientRect();
				return { view: window.innerWidth, doc: document.documentElement.scrollWidth, sideRight: side.right, content, body };
			});
			expect(m.doc, `${path}: no sideways scroll`).toBeLessThanOrEqual(m.view);
			expect(m.content.left - m.sideRight, `${path}: content beside the sidebar`).toBeLessThanOrEqual(48);
			expect(Math.abs(m.content.width - globalBox.width), `${path}: same content width as Global settings`).toBeLessThanOrEqual(1);
			// No centred narrow column of its own inside the content.
			expect(m.body.left - m.content.left, `${path}: page starts at the content's left edge`).toBeLessThanOrEqual(1);
		}
	});

	// The latest scan's results (on Settings › Discovery itself since phase 3.7c) at 1280 beside the sidebar: nothing
	// in it may spill sideways (the page, the content, or any table inside it).
	test("the latest scan's results at 1280: nothing overflows sideways beside the sidebar", async ({ page }) => {
		await scanId(page);
		await page.setViewportSize({ width: 1280, height: 900 });
		await page.goto('/settings/discovery');
		await expectDiscoveryPage(page, /\/settings\/discovery$/, 'Discovery');
		await expect(page.getByTestId('scan-line')).toContainText('127.0.0.1/32', { timeout: 10_000 });
		const m = await page.evaluate(() => {
			const content = document.querySelector('.settings-content') as HTMLElement;
			const c = content.getBoundingClientRect();
			const spill = [...content.querySelectorAll<HTMLElement>('*')]
				.filter((e) => { const b = e.getBoundingClientRect(); return b.width > 0 && b.right > c.right + 1; })
				.map((e) => `${e.tagName.toLowerCase()}.${e.className}`.slice(0, 60));
			return { view: window.innerWidth, doc: document.documentElement.scrollWidth, content: content.scrollWidth - content.clientWidth, spill };
		});
		expect(m.doc, 'no sideways page scroll').toBeLessThanOrEqual(m.view);
		expect(m.content, 'the content does not scroll sideways').toBeLessThanOrEqual(0);
		expect(m.spill, 'nothing pokes out past the content box').toEqual([]);
	});

	test('every sub-page keeps the sidebar with Discovery highlighted; navigation is by the header and Back', async ({ page }) => {
		await openDiscovery(page);
		await page.locator('.section-header').getByRole('button', { name: 'New scan', exact: true }).click();
		await expectDiscoveryPage(page, /\/settings\/discovery\/new$/, 'New discovery scan');
		await page.getByRole('button', { name: 'Cancel', exact: true }).click();
		await expectDiscoveryPage(page, /\/settings\/discovery$/, 'Discovery');

		// Diagnostics works from scan results: with none it is off (and says why); with some it opens.
		const diag = page.locator('.section-header').getByRole('button', { name: 'Diagnostics', exact: true });
		if (await diag.isDisabled()) {
			await expect(page.locator('.section-header [title="Not available until there is a scan: Diagnostics shows what your latest scan or file check found."]')).toHaveCount(1);
			await sidebar(page).getByRole('link', { name: 'Diagnostics', exact: true }).click();
		} else {
			await diag.click();
		}
		await expectDiscoveryPage(page, /\/settings\/discovery\/diagnostics$/, 'Diagnostics');
		await page.goBack();
		await expectDiscoveryPage(page, /\/settings\/discovery$/, 'Discovery');

		await page.locator('.section-header').getByRole('button', { name: 'Detectors', exact: true }).click();
		await expectDiscoveryPage(page, /\/settings\/discovery\/detectors$/, 'Detectors');
		await expect(page.locator('.section-header').getByRole('button', { name: 'Add detector' })).toBeVisible();

		// With a scan, Settings › Discovery shows it, with Clear in the header beside New scan.
		await scanId(page);
		await page.goto('/settings/discovery');
		await expectDiscoveryPage(page, /\/settings\/discovery$/, 'Discovery');
		await expect(page.locator('.section-header').getByRole('button', { name: 'Clear', exact: true })).toBeVisible();
		await expect(page.locator('.section-header').getByRole('button', { name: 'Delete' })).toHaveCount(0);

		// Another section from it: the sidebar moves the highlight.
		await sidebar(page).getByRole('link', { name: 'Backups', exact: true }).click();
		await expect(page).toHaveURL(/\/settings\/backups$/);
		await expect(sidebar(page).getByRole('link', { name: 'Backups', exact: true })).toHaveAttribute('aria-current', 'page');
		await page.goBack();
		await expectDiscoveryPage(page, /\/settings\/discovery$/, 'Discovery');
		await expect(page.getByTestId('scan-line')).toBeVisible();
	});

	test('Clear asks first; No keeps the scan; Clear empties it, and the page and Diagnostics say there is no scan', async ({ page }) => {
		const header = page.locator('.section-header');
		const clear = header.getByRole('button', { name: 'Clear', exact: true });
		// (Off while one runs, with why: page.test.ts, where the running state can be held.)
		await startScan(page);
		await page.goto('/settings/discovery');
		await expectDiscoveryPage(page, /\/settings\/discovery$/, 'Discovery');
		await expect(page.getByTestId('scan-line')).toBeVisible();
		await expect(clear).toBeEnabled();
		await expect(clear).toHaveAttribute('data-icon', 'mdi:eraser');

		// No keeps the scan.
		await clear.click();
		const ask = page.getByRole('dialog', { name: 'Clear the latest scan?' });
		await expect(ask).toContainText("Its results go, and nothing else changes: your tiles stay as they are. This can't be undone.");
		await ask.getByRole('button', { name: 'Cancel' }).click();
		await expect(ask).toHaveCount(0);
		await expect(page.getByTestId('scan-line')).toBeVisible();

		// Clear clears it, and the page says so.
		await clear.click();
		await page.getByRole('dialog', { name: 'Clear the latest scan?' }).getByRole('button', { name: 'Clear', exact: true }).click();
		await expect(page.getByText('Cleared the scan')).toBeVisible();
		await expect(page.getByTestId('no-scan')).toHaveText(
			"No scan yet, or you cleared the last one. Click New scan to find what's running on your home network, or Sites from a file to check a list you already have."
		);
		await expect(page.getByTestId('scan-line')).toHaveCount(0);
		await expect(clear).toBeDisabled();
		await expect(clear).toHaveAttribute('title', 'There is no scan or check to clear.');
		await expect(header.getByRole('button', { name: 'Diagnostics', exact: true })).toBeDisabled();

		// Diagnostics says the same, with where the buttons are.
		await page.goto('/settings/discovery/diagnostics');
		await expect(page.getByTestId('no-scan')).toHaveText(
			"No scan yet, or you cleared the last one. On Settings › Discovery, click New scan to find what's running on your home network, or Sites from a file to check a list you already have."
		);
	});

	test('old /admin/discovery… addresses redirect to the matching new ones (bookmarks keep working)', async ({ page }) => {
		const id = await scanId(page);
		const cases: [string, RegExp, string][] = [
			['/admin/discovery', /\/settings\/discovery$/, 'Discovery'],
			['/admin/discovery/new', /\/settings\/discovery\/new$/, 'New discovery scan'],
			['/admin/discovery/diagnostics', /\/settings\/discovery\/diagnostics$/, 'Diagnostics'],
			['/admin/discovery/detectors', /\/settings\/discovery\/detectors$/, 'Detectors'],
			// An old scan's address (phase 3.7c): Settings › Discovery, which shows the latest scan itself.
			[`/admin/discovery/${id}`, /\/settings\/discovery$/, 'Discovery'],
			[`/settings/discovery/${id}`, /\/settings\/discovery$/, 'Discovery'],
			['/settings/discovery/42', /\/settings\/discovery$/, 'Discovery']
		];
		for (const [from, to, heading] of cases) {
			await page.goto(from);
			await expectDiscoveryPage(page, to, heading);
		}
		// The query string survives (Edit & re-scan passes the targets this way).
		await page.goto('/admin/discovery/new?targets=10.9.8.0%2F30&intensity=light');
		await expect(page).toHaveURL(/\/settings\/discovery\/new\?targets=10\.9\.8\.0%2F30&intensity=light$/);
		await expect(page.getByText('10.9.8.0/30').first()).toBeVisible();
		// The redirect replaces the old address: Back never returns to it.
		await page.goto('/settings/global');
		await page.goto('/admin/discovery/diagnostics');
		await expect(page).toHaveURL(/\/settings\/discovery\/diagnostics$/);
		await page.goBack();
		await expect(page).toHaveURL(/\/settings\/global$/);
		// The same for an old scan's address.
		await page.goto(`/settings/discovery/${id}`);
		await expect(page).toHaveURL(/\/settings\/discovery$/);
		await page.goBack();
		await expect(page).toHaveURL(/\/settings\/global$/);
	});

	test('logged out, a Discovery address asks for the password in place and then shows that page', async ({ browser }) => {
		const { page: anon, ctx } = await anonPage(browser);
		try {
			await anon.goto('/admin/discovery/detectors');
			await expect(anon).toHaveURL(/\/settings\/discovery\/detectors$/);
			await signInDialog(anon);
			await expectDiscoveryPage(anon, /\/settings\/discovery\/detectors$/, 'Detectors');
		} finally {
			await closeContext(ctx);
		}
	});

	test('720 px (the narrowest Settings, Task 109): the full layout, the sidebar beside the page, Discovery current on a sub-page', async ({ page }) => {
		// Settings needs a window at least 720 px wide (owner ruling 2026-11-21, Task 109): there it has its full layout.
		await page.setViewportSize({ width: 720, height: 844 });
		await page.goto('/settings/discovery/diagnostics');
		await expectDiscoveryPage(page, /\/settings\/discovery\/diagnostics$/, 'Diagnostics');
		const menu = (await sidebar(page).boundingBox())!;
		const h2 = (await page.locator('h2.section-title').boundingBox())!;
		expect(menu.x + menu.width).toBeLessThanOrEqual(h2.x);
		expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(720);
	});
});

// Owner, 2026-12-23: HOPS scans only the home network. 203.0.113.0/24 is a documentation range nobody has.
test('New scan refuses an address on the internet, says why and what to do, and starts nothing', async ({ page }) => {
	const latest = async () => (await (await page.request.get('/api/discovery/scan')).json()).scan?.startedAt ?? null;
	const before = await latest();
	await page.goto('/settings/discovery/new?targets=203.0.113.0%2F24&intensity=light');
	await expect(page.locator('.chips code')).toHaveText(['203.0.113.0/24']);
	const why = "203.0.113.0/24 is on the internet, not your home network, so HOPS won't scan it. " +
		'Check it for a typing mistake. To add internet sites, use Settings › Discovery › Sites from a file.';
	await expect(page.getByTestId('targets-problem')).toHaveText(why);
	await expect(page.getByRole('button', { name: /^Start scan/ })).toBeDisabled();
	// Out of the list, it can go; a range far too big for one scan is said as on the internet too, as it is typed.
	await page.getByRole('button', { name: 'Remove 203.0.113.0/24' }).click();
	await page.locator('#target-input').fill('52.0.0.1-52.255.255.255');
	await expect(page.getByText('52.0.0.1-52.255.255.255 includes addresses on the internet, such as 52.0.0.1,')).toBeVisible();
	await page.locator('#target-input').fill('52.0.0.0-25.256.256.256');
	await expect(page.getByText("25.256.256.256 isn't an address HOPS can scan. It must be 4 numbers from 0 to 255, like 192.168.1.5.")).toBeVisible();
	await expect(page.getByRole('button', { name: 'Add', exact: true })).toBeDisabled();
	// And HOPS itself refuses one sent to it all the same.
	const sent = await page.request.post('/api/discovery/scan', {
		headers: { 'X-CSRF-Token': await getCsrfToken(page.context()) }, data: { ranges: '203.0.113.0/24', intensity: 'light' },
	});
	expect([sent.status(), await sent.text()]).toEqual([400, expect.stringContaining(why)]);
	expect(await latest()).toBe(before);
});
