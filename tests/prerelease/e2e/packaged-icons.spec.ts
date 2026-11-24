import { test, expect, type Page, type Route } from './fixtures';
import * as fs from 'node:fs';
import * as path from 'node:path';
import { fileURLToPath } from 'node:url';
import { getCsrfToken, deleteDashboardsNamed } from '../helpers';

// Settings › Icons › Built-in icons, in a REAL browser and server: one search across the icons
// that ship with HOPS, the source filter, offline drawing (the Iconify API is blocked), online-only
// previews fetched after a pause in one batch (mocked API) or "unavailable" when blocked, the
// built-in categories read-only, "where used" for a packaged icon, no edit or delete, and the
// "Offline and limits" note stating the real shipped counts.

const ICONIFY_HOSTS = /(api\.)?(iconify\.design|simplesvg\.com|unisvg\.com)/;

interface IconifyRequest { host: string; prefix: string; names: string[] }

function parseIconifyRequest(url: string): IconifyRequest {
	const u = new URL(url);
	return {
		host: u.host,
		prefix: u.pathname.replace(/^\//, '').replace(/\.json$/, ''),
		names: (u.searchParams.get('icons') || '').split(',').filter(Boolean)
	};
}

function svgResponse(r: IconifyRequest) {
	return {
		status: 200,
		contentType: 'application/json',
		body: JSON.stringify({
			prefix: r.prefix, width: 24, height: 24,
			icons: Object.fromEntries(r.names.map((n) => [n, { body: '<path d="M2 2h20v20H2z" fill="currentColor"/>' }]))
		})
	};
}

/** The offline bundle's real counts, read from the generated file the app registers. */
function bundleCounts(): { mdi: number; si: number } {
	const here = path.dirname(fileURLToPath(import.meta.url));
	const src = fs.readFileSync(path.join(here, '../../../frontend/src/lib/icons/offline-bundle.ts'), 'utf8');
	const m = src.match(/const collections = (\[.*?\]);\n/s);
	if (!m) throw new Error('offline bundle not readable');
	const cols = JSON.parse(m[1]) as { prefix: string; icons: Record<string, unknown> }[];
	const n = (p: string) => Object.keys(cols.find((c) => c.prefix === p)?.icons ?? {}).length;
	return { mdi: n('mdi'), si: n('simple-icons') };
}

/** Font Awesome's own "Animals" category, every style merged, read from the packages HOPS ships it from (Task 149). */
function faAnimals(): Set<string> {
	const here = path.dirname(fileURLToPath(import.meta.url));
	const keys = new Set<string>();
	for (const p of ['fa6-solid', 'fa6-regular', 'fa6-brands']) {
		const meta = JSON.parse(fs.readFileSync(path.join(here, `../../../frontend/node_modules/@iconify-json/${p}/metadata.json`), 'utf8'));
		for (const n of meta.categories?.Animals ?? []) keys.add(`${p}:${n}`);
	}
	return keys;
}

/** The Dashboard Icons categories HOPS ships (Task 150), read from the generated file the app loads. */
function dashboardCategories(): Record<string, string[]> {
	const here = path.dirname(fileURLToPath(import.meta.url));
	const src = fs.readFileSync(path.join(here, '../../../frontend/src/lib/icons/set-categories-dashboard.ts'), 'utf8');
	const m = src.match(/SET_CATEGORIES = (\{.*\});\n/s);
	if (!m) throw new Error('Dashboard Icons categories not readable');
	const raw = JSON.parse(m[1]).dashboard as Record<string, string>;
	return Object.fromEntries(Object.entries(raw).map(([k, v]) => [k, v.split('\n').filter(Boolean)]));
}

/** How many icons a set shows (its visible ones), read from the package HOPS ships it from. */
function visibleIcons(prefix: string): number {
	const here = path.dirname(fileURLToPath(import.meta.url));
	const j = JSON.parse(fs.readFileSync(path.join(here, `../../../frontend/node_modules/@iconify-json/${prefix}/icons.json`), 'utf8'));
	return Object.values(j.icons as Record<string, { hidden?: boolean }>).filter((d) => !d.hidden).length;
}

const fmt = (n: number) => n.toLocaleString('en-GB');
const results = (page: Page) => page.getByRole('list', { name: 'Built-in icons' });
const cardOf = (page: Page, key: string) => results(page).locator(`[data-key="${key}"]`);
// The page's one search, at the top: it filters Your icons and Built-in icons together.
const search = (page: Page) => page.getByRole('searchbox', { name: 'Search', exact: true });

async function openIcons(page: Page) {
	await page.goto('/settings/icons');
	await expect(page.getByRole('heading', { name: 'Built-in icons', level: 3 })).toBeVisible();
	await expect(results(page)).toBeVisible();
}

/** One of Built-in icons' Source chips (Task 67: the one chip look, each with its count "n in all"). */
const sourceChip = (page: Page, name: string) =>
	page.getByRole('group', { name: 'Source' }).getByRole('button', { name: new RegExp(`^${name} [\\d,]+ in all$`) });

test.describe('Settings › Icons › Built-in icons', () => {
	const madeDashes: string[] = [];

	test.beforeEach(async ({ page }) => {
		// No test may reach the internet: Iconify is refused unless a test routes it itself.
		await page.route(ICONIFY_HOSTS, (route) => route.abort());
	});

	test.afterEach(async ({ page }) => {
		if (madeDashes.length) await deleteDashboardsNamed(page, madeDashes.splice(0));
	});

	test('searching "plex" finds the Dashboard Icons logo first, drawn offline', async ({ page }) => {
		await openIcons(page);
		await search(page).fill('plex');
		const first = results(page).locator(':scope > li').first();
		await expect(first).toHaveAttribute('data-key', 'dashboard:plex');
		await expect(first).toContainText('Dashboard Icons');
		await expect(first).toContainText('Offline');
		// The card's own picture (a place row where the icon is used may show a picture too). Cards
		// are drawn against the theme (Task 115): on this dark theme plex's light version, plex-light.
		await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
		const img = first.locator('img[data-preview="ready"]');
		await expect(img).toHaveAttribute('src', /^\/api\/icons\/dashboard\/plex-light\.svg\?v=[0-9a-f]{10}$/);
		await expect.poll(() => img.evaluate((el: HTMLImageElement) => el.complete && el.naturalWidth > 0)).toBe(true);
		// An offline Material Design icon draws too, with the API blocked.
		await search(page).fill('mdi:server');
		const srv = cardOf(page, 'mdi:server');
		await expect(srv).toContainText('Offline');
		await expect(srv.locator('[data-preview="ready"] svg')).toBeVisible();
	});

	test('the Source chips narrow the results to one set; no match has Clear filters', async ({ page }) => {
		await openIcons(page);
		await search(page).fill('plex');
		await expect(results(page).locator('[data-source="dashboard"]').first()).toBeVisible();
		for (const [label, src] of [['Simple Icons', 'simple-icons'], ['Dashboard Icons', 'dashboard'], ['Material Design', 'mdi']] as const) {
			await sourceChip(page, label).click();
			await expect(sourceChip(page, label)).toHaveAttribute('aria-pressed', 'true');
			const cards = results(page).locator(':scope > li');
			await expect(cards.first()).toHaveAttribute('data-source', src);
			const sources = await cards.evaluateAll((els) => els.map((e) => e.getAttribute('data-source')));
			expect(new Set(sources)).toEqual(new Set([src]));
		}
		await sourceChip(page, 'Icon library').click();
		await search(page).fill('zz-nothing-zz');
		const none = page.locator('#packaged-results [data-empty="no-match"]');
		await expect(none).toContainText('Nothing matches "zz-nothing-zz" in Icon library.');
		await none.getByRole('button', { name: 'Clear filters' }).click();
		await expect(search(page)).toHaveValue('');
		await expect(sourceChip(page, 'All')).toHaveAttribute('aria-pressed', 'true');
	});

	test('results come one page at a time: the folder page buttons, Rows per page remembered in this browser', async ({ page }) => {
		await page.goto('/settings/icons');
		await page.evaluate(() => localStorage.removeItem('hops-rows-per-page:settings-icons-packaged'));
		await openIcons(page);
		const pager = page.locator('[data-pager="settings-icons-packaged"]');
		await expect(pager.getByText(/^Showing 1–50 of [\d,]+/)).toBeVisible();
		await expect(results(page).locator(':scope > li')).toHaveCount(50);
		const nav = page.getByRole('navigation', { name: 'Built-in icons pages' });
		await expect(nav.getByRole('button', { name: 'Page 1' })).toHaveAttribute('aria-current', 'page');
		await nav.getByRole('button', { name: 'Next page' }).click();
		await expect(pager.getByText(/^Showing 51–100 of [\d,]+/)).toBeVisible();
		await expect(nav.getByRole('button', { name: 'Page 2' })).toHaveAttribute('aria-current', 'page');
		await pager.getByLabel('Rows per page').selectOption('25');
		await expect(results(page).locator(':scope > li')).toHaveCount(25);
		await expect(pager.getByText(/^Showing 51–75 of [\d,]+/)).toBeVisible();
		await page.reload();
		await expect(results(page).locator(':scope > li')).toHaveCount(25);
		await expect(page.locator('[data-pager="settings-icons-packaged"]').getByLabel('Rows per page')).toHaveValue('25');
		await page.evaluate(() => localStorage.removeItem('hops-rows-per-page:settings-icons-packaged'));
	});

	test('a thumbnail opens a larger preview, an overlay that stays on screen at 720 px (the narrowest Settings); Escape closes it', async ({ page }) => {
		await page.setViewportSize({ width: 720, height: 740 });
		await openIcons(page);
		await search(page).fill('plex');
		const thumb = cardOf(page, 'dashboard:plex').getByRole('button', { name: /^Preview / });
		const before = await page.evaluate(() => document.documentElement.scrollHeight);
		await thumb.click();
		await expect(thumb).toHaveAttribute("aria-expanded", "true");
		const pop = page.locator('[data-preview-pop]');
		await expect(pop).toBeVisible();
		await expect(pop).toContainText('Dashboard Icons');
		const box = (await pop.boundingBox())!;
		expect(box.x).toBeGreaterThanOrEqual(0);
		expect(box.x + box.width).toBeLessThanOrEqual(720);
		expect(box.width).toBeGreaterThanOrEqual(160);
		// An overlay: the page neither grows nor scrolls sideways.
		expect(await page.evaluate(() => document.documentElement.scrollHeight)).toBe(before);
		expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
		await page.keyboard.press('Escape');
		await expect(pop).toHaveCount(0);
		await thumb.blur();
		await thumb.focus();
		await expect(pop).toBeVisible();
	});

	test('typing in the top search narrows both sections; the headings keep their totals, the pager place says Showing', async ({ page }) => {
		// One icon of your own, so Your icons can be seen narrowing to a real match (removed after).
		const mine = `plexmine-${Date.now().toString(36)}`;
		const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==', 'base64');
		const headers = { 'X-CSRF-Token': await getCsrfToken(page.context()) };
		const up = await page.request.post('/api/icons/upload', {
			headers, multipart: { categoryId: 'uploads', name: mine, file: { name: `${mine}.png`, mimeType: 'image/png', buffer: PNG } }
		});
		expect(up.status(), await up.text()).toBe(200);
		const { id } = (await up.json()) as { id: string };
		try {
			await openIcons(page);
			await expect(page.getByText(/still loading/)).toHaveCount(0);
			const count = (name: 'Your icons' | 'Built-in icons') => page.getByRole('heading', { name: new RegExp(`^${name} \\([\\d,]+\\)$`), level: 3 });
			const n = async (name: 'Your icons' | 'Built-in icons') => Number(((await count(name).textContent()) ?? '').replace(/\D/g, ''));
			await expect(count('Built-in icons')).toHaveText(/\([1-9][\d,]*\)/);
			const before = await n('Built-in icons');

			const yoursBefore = await n('Your icons');
			await search(page).fill(mine);
			await expect(page.getByRole('list', { name: 'Your icons' }).locator(':scope > li')).toHaveCount(1);
			await expect.poll(() => n('Your icons')).toBe(yoursBefore);
			await expect.poll(() => n('Built-in icons')).toBe(before);
			await expect(page.getByText(`Nothing matches "${mine}".`)).toBeVisible();

			await search(page).fill('zz-nothing-zz');
			await expect(page.getByText('Nothing matches "zz-nothing-zz".')).toHaveCount(2);

			await search(page).fill('plex');
			// The count rule (rulebook 47 as amended 2026-11-19): the search says "Found n of m" across both
			// lists; a short list shows no pager and no "Showing" line, a longer one pages ("Showing 1–x of n").
			const found = page.locator('[data-found]');
			await expect(found).toHaveText(/^Found [\d,]+ of [\d,]+ in Your icons and Built-in icons$/);
			const [matched, of] = ((await found.textContent()) ?? '').replace(/,/g, '').match(/\d+/g)!.map(Number);
			expect(of).toBe(before + yoursBefore);
			expect(matched).toBeGreaterThan(1);
			expect(matched).toBeLessThan(before);
			const shownOf = page.locator('[data-pager="settings-icons-packaged"] [data-showing]');
			if ((await page.getByRole('list', { name: 'Built-in icons' }).locator(':scope > li').count()) < matched - 1) {
				await expect(shownOf).toHaveText(/^Showing 1–[\d,]+ of [\d,]+$/);
			} else {
				await expect(shownOf).toHaveCount(0);
			}
			await expect(page.getByRole('searchbox')).toHaveCount(1);
		} finally {
			await page.request.delete(`/api/icons/${id}?force=1`, { headers });
		}
	});

	test('an online-only name previews after a pause, in one batch, with a mocked API', async ({ page }) => {
		const requests: IconifyRequest[] = [];
		await page.route(ICONIFY_HOSTS, (route: Route) => {
			const r = parseIconifyRequest(route.request().url());
			requests.push(r);
			return route.fulfill(svgResponse(r));
		});
		await openIcons(page);
		// The first page (Dashboard Icons, offline) asks for nothing; wait for the full name list.
		await expect(page.getByText(/still loading/)).toHaveCount(0);
		await page.waitForTimeout(600);
		expect(requests).toEqual([]);
		await search(page).pressSequentially('account-cowboy-hat', { delay: 40 });
		const card = cardOf(page, 'mdi:account-cowboy-hat');
		await expect(card).toContainText('Online only');
		await expect(card.locator('[data-preview="ready"] svg')).toBeVisible({ timeout: 10_000 });
		// Nothing per keystroke: only whole names from the final results, one request per prefix.
		const visible = await results(page).locator(':scope > li').evaluateAll((els) => els.map((e) => e.getAttribute('data-key')));
		expect(requests.length).toBeGreaterThan(0);
		expect(requests.length).toBe(1);
		for (const r of requests) for (const n of r.names) expect(visible).toContain(`${r.prefix}:${n}`);
	});

	test('an online-only name shows "Preview unavailable" when the API is blocked, never a blank', async ({ page }) => {
		await openIcons(page);
		await expect(page.getByText(/still loading/)).toHaveCount(0);
		await search(page).fill('account-cowboy-hat');
		const slot = cardOf(page, 'mdi:account-cowboy-hat').locator('[data-preview]');
		await expect(slot).toHaveAttribute('data-preview', 'unavailable', { timeout: 15_000 });
		await expect(slot).toHaveAttribute('aria-label', 'Preview unavailable');
		await expect(slot.locator('svg')).toBeVisible();
	});

	test('the Category list counts every category (Uploads, Discovered, then A–Z) and filters packaged icons', async ({ page }) => {
		await openIcons(page);
		await expect(page.getByRole('list', { name: 'Built-in categories' })).toHaveCount(0);
		const cat = page.getByLabel('Category', { exact: true });
		// The counts show once the full name lists are read (Task 150: Brands and No category count them).
		await expect(cat.locator('option').first()).toHaveText(/^All categories \([\d,]+\)$/);
		const labels = await cat.locator('option').allTextContents();
		expect(labels[0]).toMatch(/^All categories \([\d,]+\)$/); // every icon, both sections (Task 67)
		expect(labels[1]).toMatch(/^Uploads \([\d,]+\)$/);
		expect(labels[2]).toMatch(/^Discovered \([\d,]+\)$/);
		// The last option is No category (Task 148); the rest between are A-Z.
		expect(labels[labels.length - 1]).toMatch(/^No category \([\d,]+\)$/);
		const rest = labels.slice(3, -1).map((l) => l.replace(/ \([\d,]+\)$/, ''));
		const num = (l: string) => Number(l.match(/\(([\d,]+)\)$/)![1].replace(/,/g, ''));
		expect(labels.slice(1).reduce((t, l) => t + num(l), 0)).toBe(num(labels[0])); // the counts add up to All
		// The divider is the "Categories" group heading after "Your icons" (Uploads, Discovered) (Task 58: a native list ignores
		// <hr> styles; the heading is drawn by every browser). It is not an option.
		await expect(cat.locator('hr')).toHaveCount(0);
		await expect(cat.locator('optgroup[label="Categories"]')).toHaveCount(1);
		// Chromium's real accessibility tree of this list only (ariaSnapshot leaves out a select's groups and
		// separators): one node per option, the group's name, and no separator.
		type AX = { nodeId: string; ignored: boolean; role?: { value: string }; name?: { value: string } };
		const cdp = await page.context().newCDPSession(page);
		await cdp.send('DOM.getDocument', { depth: 0 });
		await cdp.send('Accessibility.enable');
		const selId = await cat.getAttribute('id');
		expect(selId).toBeTruthy();
		const { result } = await cdp.send('Runtime.evaluate', { expression: `document.getElementById(${JSON.stringify(selId)})` });
		const { node } = await cdp.send('DOM.describeNode', { objectId: result.objectId! });
		const { nodes: roots } = (await cdp.send('Accessibility.getPartialAXTree', { backendNodeId: node.backendNodeId, fetchRelatives: false })) as { nodes: AX[] };
		const shown: AX[] = [];
		const visited = new Set<string>();
		const walk = async (n: AX) => {
			if (visited.has(n.nodeId)) return; // the partial tree also returns some of the children
			visited.add(n.nodeId);
			if (!n.ignored) shown.push(n);
			const { nodes: kids } = (await cdp.send('Accessibility.getChildAXNodes', { id: n.nodeId })) as { nodes: AX[] };
			for (const k of kids) await walk(k);
		};
		for (const r of roots) await walk(r);
		expect(shown[0]?.role?.value).toBe('combobox');
		expect(shown.filter((n) => n.role?.value === 'separator')).toHaveLength(0);
		expect(shown.filter((n) => n.role?.value === 'group' && n.name?.value === 'Categories')).toHaveLength(1);
		const axOptions = shown.filter((n) => n.role?.value === 'option').map((n) => n.name?.value);
		expect(axOptions).toEqual(labels);
		expect(rest).toEqual([...rest].sort((a, b) => a.localeCompare(b, undefined, { sensitivity: 'base' })));
		expect(labels.find((l) => l.startsWith('Media & Streaming'))).toMatch(/\([1-9][\d,]*\)$/);
		await cat.selectOption('media');
		const cards = results(page).locator(':scope > li');
		await expect(cards.first()).toContainText('Media & Streaming');
		const texts = await cards.allTextContents();
		for (const t of texts) expect(t).toContain('Media & Streaming');
	});

	test('"where used" works for a packaged icon used by a seeded tile', async ({ page }) => {
		const p = `pkg${Date.now().toString(36)}`;
		const dashName = `Packaged e2e ${p}`;
		const dash = {
			id: `${p}-dash`, name: dashName, order: 0, path: `/${p}`, revision: 1,
			settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
			tabs: [{ id: `${p}-tab`, name: 'Main', order: 0, root: { columns: 24, children: [
				{ id: `${p}-t1`, kind: 'tile', type: 'link', name: 'Logo tile', url: 'https://synthetic.example.lan/', iconUrl: '/api/icons/dashboard/1337x.svg',
					openMode: 'newtab', size: 'small', order: 0, placement: { x: 0, y: 0, w: 1, h: 1 } },
				{ id: `${p}-t2`, kind: 'tile', type: 'link', name: 'Name tile', url: 'https://synthetic2.example.lan/', icon: 'mdi:abacus',
					openMode: 'newtab', size: 'small', order: 1, placement: { x: 1, y: 0, w: 1, h: 1 } }
			] } }]
		};
		const doc = { format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard', config: { layoutVersion: 2, dashboards: [dash] } };
		const r = await page.request.post('/api/config/import', {
			headers: { 'X-CSRF-Token': await getCsrfToken(page.context()) },
			multipart: { file: { name: 'pkg.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
		});
		expect(r.status(), await r.text()).toBe(200);
		madeDashes.push(dashName);

		await openIcons(page);
		await search(page).fill('1337x');
		await expect(cardOf(page, 'dashboard:1337x').locator('[data-used]')).toHaveText('used by 1 tile');
		// The tile is listed under it (Task 46), by name and path.
		await expect(cardOf(page, 'dashboard:1337x').locator('.places > li .row-name')).toHaveText(['Logo tile']);
		await expect(cardOf(page, 'dashboard:1337x').locator('.places > li .path')).toHaveText([`${dashName} › Main`]);
		await search(page).fill('mdi:abacus');
		await expect(cardOf(page, 'mdi:abacus').locator('[data-used]')).toHaveText('used by 1 tile');
		await expect(cardOf(page, 'mdi:abacus').locator('.places > li .row-name')).toHaveText(['Name tile']);
		await search(page).fill('13ft');
		await expect(cardOf(page, 'dashboard:13ft').locator('[data-used]')).toHaveText('not used');
	});

	test('packaged icons have no edit or delete controls; "Copy name" copies', async ({ page, context }) => {
		await context.grantPermissions(['clipboard-read', 'clipboard-write']);
		await openIcons(page);
		await search(page).fill('plex');
		await expect(cardOf(page, 'dashboard:plex')).toBeVisible();
		// The card itself has none; a place row where it is used (the Sample's Plex tile) keeps its Edit….
		await expect(results(page).locator('button:not(.places *)').filter({ hasText: /Edit|Delete|Rename/ })).toHaveCount(0);
		await expect(results(page).locator('input, select, textarea')).toHaveCount(0);
		await cardOf(page, 'dashboard:plex').getByRole('button', { name: 'Copy name plex' }).click();
		await expect(page.getByText('Copied the name "plex"')).toBeVisible();
		expect(await page.evaluate(() => navigator.clipboard.readText())).toBe('plex');
	});

	test('the "Working with no internet" note states the real shipped counts', async ({ page }) => {
		const info = await (await page.request.get('/api/icons/packaged')).json();
		// The real Dashboard Icons collection: over two thousand SVGs, not the library's subset.
		expect(info.dashboardIcons.count).toBeGreaterThan(2000);
		expect(info.presetRows).toBeGreaterThan(100);
		// Font Awesome Free ships in HOPS too (Task 144): its count is the server's, every style added up.
		const fa = Object.values(info.fontAwesome as Record<string, number>).reduce((a, c) => a + c, 0);
		expect(fa).toBeGreaterThan(1000);
		const b = bundleCounts();
		await openIcons(page);
		const note = page.getByTestId('shipped-counts');
		await expect(note).toHaveText(
			`The built-in icons (${fmt(info.dashboardIcons.count)} app icons, ${fmt(fa)} Font Awesome icons and ${fmt(b.mdi + b.si)} symbols) show with no internet. ` +
				'Your own icons are kept in HOPS. Any other icon name you type needs the internet the first time it shows.',
			{ useInnerText: true }
		);
	});

	test('a failed count says "couldn\'t be counted", never 0', async ({ page }) => {
		await page.route('**/api/icons/packaged', (route) => route.fulfill({ status: 500, contentType: 'application/json', body: '{"error":"embedded files unreadable"}' }));
		await openIcons(page);
		await expect(page.getByTestId('shipped-counts')).toContainText("the app icons couldn't be counted");
		await expect(page.getByRole('alert').filter({ hasText: "Couldn't load the Dashboard Icons list" })).toBeVisible();
	});

	test('Font Awesome pictures draw in the list (sent by HOPS), not stuck on the loading square (owner NE14, 2026-11-24)', async ({ page }) => {
		const asked: string[] = [];
		page.on('request', (r) => { if (r.url().includes('/api/icons/iconify/fa6-')) asked.push(r.url()); });
		await openIcons(page);
		await sourceChip(page, 'Font Awesome').click();
		const ready = results(page).locator('[data-preview="ready"] svg');
		await expect(ready.first()).toBeVisible({ timeout: 10_000 });
		await expect(results(page).locator('[data-preview="loading"]')).toHaveCount(0, { timeout: 10_000 });
		expect(asked.length).toBeGreaterThan(0);
	});

	test('Font Awesome category (Task 149): Animals lists only those icons, its count matches; another Source hides it; 720 px fits', async ({ page }) => {
		const animals = faAnimals();
		expect(animals.size).toBeGreaterThan(5);
		await page.setViewportSize({ width: 720, height: 844 });
		await openIcons(page);
		await expect(page.getByLabel('Font Awesome category')).toHaveCount(0);
		await sourceChip(page, 'Font Awesome').click();
		const sel = page.getByLabel('Font Awesome category');
		await expect(sel).toBeVisible();
		await expect(sel.locator('option').first()).toHaveText(/^All Font Awesome icons \([\d,]+\)$/);
		await expect(sel.locator('option').last()).toHaveText(/^Not in a category \([\d,]+\)$/);
		await expect(sel.locator('option', { hasText: /^Animals / })).toHaveText(`Animals (${fmt(animals.size)})`);
		await expect(page.getByText('An icon can be in more than one category, so these counts can add up to more than All.')).toBeVisible();
		await sel.selectOption('Animals');
		// Every Animals icon on one page, and nothing else.
		const rows = page.locator('[data-pager="settings-icons-packaged"]').getByLabel('Rows per page');
		if (await rows.count()) await rows.selectOption('200');
		await expect(results(page).locator(':scope > li')).toHaveCount(animals.size);
		const keys = await results(page).locator(':scope > li[data-key]').evaluateAll((els) => els.map((e) => e.getAttribute('data-key')));
		expect(new Set(keys)).toEqual(animals);
		const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
		expect(overflow).toBeLessThanOrEqual(0);
		// Another Source: the drop-down goes, and its choice with it.
		await sourceChip(page, 'Simple Icons').click();
		await expect(page.getByLabel('Font Awesome category')).toHaveCount(0);
		await sourceChip(page, 'Font Awesome').click();
		await expect(page.getByLabel('Font Awesome category')).toHaveValue('');
	});

	test('Dashboard Icons category (Task 150): Media servers lists only those icons, its count matches; 720 px fits', async ({ page }) => {
		const info = await (await page.request.get('/api/icons/packaged')).json();
		const shipped = new Set<string>(info.dashboardIcons.names);
		const media = dashboardCategories()['Media servers'].filter((n) => shipped.has(n));
		expect(media.length).toBeGreaterThan(5);
		await page.setViewportSize({ width: 720, height: 844 });
		await openIcons(page);
		await sourceChip(page, 'Dashboard Icons').click();
		const sel = page.getByLabel('Dashboard Icons category');
		await expect(sel.locator('option').first()).toHaveText(`All Dashboard Icons icons (${fmt(info.dashboardIcons.count)})`);
		await expect(sel.locator('option').last()).toHaveText(/^Not in a category \([\d,]+\)$/);
		await expect(sel.locator('option', { hasText: /^Media servers / })).toHaveText(`Media servers (${fmt(media.length)})`);
		await sel.selectOption('Media servers');
		const rows = page.locator('[data-pager="settings-icons-packaged"]').getByLabel('Rows per page');
		if (await rows.count()) await rows.selectOption('200');
		await expect(results(page).locator(':scope > li')).toHaveCount(media.length);
		const keys = await results(page).locator(':scope > li[data-key]').evaluateAll((els) => els.map((e) => e.getAttribute('data-key')));
		expect(new Set(keys)).toEqual(new Set(media.map((n) => `dashboard:${n}`)));
		expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
		await sourceChip(page, 'Icon library').click();
		await expect(page.getByLabel('Dashboard Icons category')).toHaveCount(0);
	});

	test('Category Brands (Task 150): Simple Icons and Font Awesome brands only, and its count is theirs; 720 px fits', async ({ page }) => {
		await page.setViewportSize({ width: 720, height: 844 });
		await openIcons(page);
		const cat = page.getByLabel('Category', { exact: true });
		await expect(cat.locator('option').first()).toHaveText(/^All categories \([\d,]+\)$/);
		// Every Simple Icons icon (its Source button's count: the full list and the offline bundle's few
		// older names) and every Font Awesome brands icon.
		const si = Number((await sourceChip(page, 'Simple Icons').locator('.count').textContent())!.replace(/,/g, ''));
		expect(si).toBeGreaterThanOrEqual(visibleIcons('simple-icons'));
		const brands = si + visibleIcons('fa6-brands');
		await expect(cat.locator('option', { hasText: /^Brands / })).toHaveText(`Brands (${fmt(brands)})`);
		await cat.selectOption({ label: `Brands (${fmt(brands)})` });
		await expect(page.locator('[data-pager="settings-icons-packaged"] [data-showing]')).toHaveText(new RegExp(`of ${fmt(brands)}$`));
		const pager = page.locator('[data-pager="settings-icons-packaged"]');
		await pager.getByLabel('Rows per page').selectOption('200');
		const sources = async () => results(page).locator(':scope > li[data-source]').evaluateAll((els) => els.map((e) => e.getAttribute('data-source')));
		expect(new Set(await sources())).toEqual(new Set(['simple-icons']));
		// Font Awesome's brands are there too, and only its brands.
		await sourceChip(page, 'Font Awesome').click();
		await expect(pager.locator('[data-showing]')).toHaveText(new RegExp(`of ${fmt(visibleIcons('fa6-brands'))}$`));
		const keys = await results(page).locator(':scope > li[data-key]').evaluateAll((els) => els.map((e) => e.getAttribute('data-key')));
		expect(keys.length).toBeGreaterThan(0);
		expect(keys.every((k) => k!.startsWith('fa6-brands:'))).toBe(true);
		// None of your own icons are brands.
		await expect(page.getByRole('list', { name: 'Your icons' })).toHaveCount(0);
		expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
	});

	test('Category Symbols (Task 153): Material Design and Font Awesome non-brand icons only; a mapped Dashboard Icons app is under its HOPS category', async ({ page }) => {
		await page.setViewportSize({ width: 720, height: 844 });
		await openIcons(page);
		const cat = page.getByLabel('Category', { exact: true });
		await expect(cat.locator('option').first()).toHaveText(/^All categories \([\d,]+\)$/);
		// Every Material Design icon (its Source button's count) and every Font Awesome solid and regular icon.
		const mdi = Number((await sourceChip(page, 'Material Design').locator('.count').textContent())!.replace(/,/g, ''));
		const faOther = visibleIcons('fa6-solid') + visibleIcons('fa6-regular');
		const symbols = mdi + faOther;
		await expect(cat.locator('option', { hasText: /^Symbols / })).toHaveText(`Symbols (${fmt(symbols)})`);
		await cat.selectOption({ label: `Symbols (${fmt(symbols)})` });
		const pager = page.locator('[data-pager="settings-icons-packaged"]');
		await expect(pager.locator('[data-showing]')).toHaveText(new RegExp(`of ${fmt(symbols)}$`));
		await pager.getByLabel('Rows per page').selectOption('200');
		const keys = async () => results(page).locator(':scope > li[data-key]').evaluateAll((els) => els.map((e) => e.getAttribute('data-key')));
		const first = await keys();
		expect(first.length).toBeGreaterThan(0);
		expect(first.every((k) => /^(mdi|fa6-solid|fa6-regular):/.test(k!))).toBe(true);
		// With Source Font Awesome: only solid and regular, never brands.
		await sourceChip(page, 'Font Awesome').click();
		await expect(pager.locator('[data-showing]')).toHaveText(new RegExp(`of ${fmt(faOther)}$`));
		const fa = await keys();
		expect(fa.length).toBeGreaterThan(0);
		expect(fa.every((k) => /^fa6-(solid|regular):/.test(k!))).toBe(true);
		await expect(page.getByRole('list', { name: 'Your icons' })).toHaveCount(0);
		expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);

		// photoprism-light has no library row (a copy of a shipped logo gets none); it is listed with its
		// logo photoprism, which HOPS puts in Media & Streaming (Task 154).
		await sourceChip(page, 'All').click();
		await page.getByRole('searchbox', { name: 'Search' }).fill('photoprism-light');
		await cat.selectOption('media');
		await expect(results(page).locator(':scope > li[data-key="dashboard:photoprism-light"]')).toHaveCount(1);
		await expect(results(page).locator(':scope > li[data-key="dashboard:photoprism-light"]')).toContainText('Media & Streaming');
		await cat.selectOption('__none__');
		await expect(results(page).locator(':scope > li[data-key="dashboard:photoprism-light"]')).toHaveCount(0);
	});

	test('Task 154: every app icon is in a category (No category is empty), Other apps holds the rest, and a copy goes with its logo', async ({ page }) => {
		await openIcons(page);
		const cat = page.getByLabel('Category', { exact: true });
		await expect(cat.locator('option').first()).toHaveText(/^All categories \([\d,]+\)$/);
		// A fresh server has none of your icons, so No category is empty: every built-in icon has a place.
		await expect(cat.locator('option[value="__none__"]')).toHaveText('No category (0)');
		const other = cat.locator('option[value="other-apps"]');
		await expect(other).toHaveText(/^Other apps \([1-9][\d,]*\)$/);
		// Development keeps only what a rule put there: far fewer than the 1,300 or so it held.
		const n = (t: string | null) => Number(t!.match(/\(([\d,]+)\)$/)![1].replace(/,/g, ''));
		expect(n(await cat.locator('option[value="development"]').textContent())).toBeLessThan(400);
		// synology-light (no row of its own) is listed with synology, in synology's category.
		await search(page).fill('synology');
		const logoCat = (await cardOf(page, 'dashboard:synology').textContent()) ?? '';
		await expect(cardOf(page, 'dashboard:synology-light')).toBeVisible();
		const options = await cat.locator('option').evaluateAll((els) => els.map((e) => [(e as HTMLOptionElement).value, (e.textContent ?? '').replace(/ \([\d,]+\)$/, '')]));
		const hit = options.find(([v, name]) => v && !v.startsWith('__') && logoCat.includes(name));
		expect(hit, `synology's category in: ${logoCat}`).toBeTruthy();
		await cat.selectOption(hit![0]);
		await expect(cardOf(page, 'dashboard:synology')).toBeVisible();
		await expect(cardOf(page, 'dashboard:synology-light')).toBeVisible();
		await expect(cardOf(page, 'dashboard:synology-light')).toContainText(hit![1]);
	});

	test('the narrowest Settings width (720 px): no sideways scrolling', async ({ page }) => {
		await page.setViewportSize({ width: 720, height: 844 });
		await openIcons(page);
		await search(page).fill('plex');
		await expect(cardOf(page, 'dashboard:plex')).toBeVisible();
		const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
		expect(overflow).toBeLessThanOrEqual(0);
	});
});
