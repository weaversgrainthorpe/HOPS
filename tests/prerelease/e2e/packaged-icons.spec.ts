import { test, expect, type Page, type Route } from './fixtures';
import * as fs from 'node:fs';
import * as path from 'node:path';
import { fileURLToPath } from 'node:url';
import { getCsrfToken, deleteDashboardsNamed, seedDashboard } from '../helpers';
import type { PictureAdded, Tab as WireTab } from '../../../frontend/src/lib/generated/wire';
import { HOPS_ICON_ROUTE, parseHopsIconRequest, refuseOutsideHops, type HopsIconRequest } from './outsideHops';

// Settings › Icons' built-in icons, in a REAL browser and server. Since rework 3.4 they are rows of THE one list of
// icons (owner 2026-11-29: one mixed list of built-ins and yours, each built-in marked Built-in; one Source
// drop-down: All icons, Yours, All built-in, each set; one Category drop-down, listing a set's own categories once
// that set is the Source and HOPS's otherwise, each category with nothing in it left out (owner 2026-12-04: "One list,
// no notes"); HOPS's categories for app logos; built-ins get Edit…, never Delete). Checked here: one search across every icon, the
// Source drop-down, every built-in icon drawn with no internet (Task 171: every address outside HOPS is refused; any
// icon not in the page is sent by HOPS after a pause, in one batch, or shows "Preview unavailable" when HOPS's icon
// address fails), the Category list, "where used" for a built-in icon, and the "All icons are inside HOPS" note
// stating the real shipped counts.

type IconifyRequest = HopsIconRequest;
const parseIconifyRequest = parseHopsIconRequest;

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

/** How many icons a set shows (its visible ones), read from the package HOPS ships it from. */
function visibleIcons(prefix: string): number {
	const here = path.dirname(fileURLToPath(import.meta.url));
	const j = JSON.parse(fs.readFileSync(path.join(here, `../../../frontend/node_modules/@iconify-json/${prefix}/icons.json`), 'utf8'));
	return Object.values(j.icons as Record<string, { hidden?: boolean }>).filter((d) => !d.hidden).length;
}

const fmt = (n: number) => n.toLocaleString('en-GB');
/** A Source's count in the one list's answer (GET /api/icons: every Source with how many it holds). */
async function sourceCount(page: Page, key: string): Promise<number> {
	const res = await page.request.get('/api/icons?size=1');
	expect(res.ok(), 'the one list answers').toBe(true);
	const got = ((await res.json()).sources as { key: string; count: number }[]).find((x) => x.key === key);
	expect(got, `Source ${key}`).toBeTruthy();
	return got!.count;
}
const num = (t: string | null) => Number((t ?? '').match(/\(([\d,]+)\)$/)![1].replace(/,/g, ''));
const results = (page: Page) => page.getByRole('list', { name: 'Icons', exact: true });
/** A row of the one list, by its pointer ("app:plex", "mdi:server"). */
const rowOf = (page: Page, ref: string) => results(page).locator(`:scope > li[data-picture-ref="${ref}"]`);
/** The pointers the list shows, in order. */
const refs = (page: Page) => results(page).locator(':scope > li[data-picture-ref]').evaluateAll((els) => els.map((e) => e.getAttribute('data-picture-ref')!));
// The page's one search, at the top: it filters the one list.
const search = (page: Page) => page.getByRole('searchbox', { name: 'Search', exact: true });
const source = (page: Page) => page.getByLabel('Source', { exact: true });
const pager = (page: Page) => page.locator('[data-pager="pictures-icon-manage"]');
const found = (page: Page) => page.locator('[data-found]');

async function openIcons(page: Page) {
	await page.goto('/settings/icons');
	await expect(page.getByRole('heading', { name: 'Icons', level: 2 })).toBeVisible();
	await expect(results(page)).toBeVisible();
}

/**
 * Does `change` and waits for the list read it starts (GET /api/icons whose address `want`s) to be drawn: the list is
 * read from the server after each change (a short pause first, so typing isn't a read per key).
 */
async function listRead(page: Page, change: () => Promise<unknown>, want: (u: URL) => boolean) {
	const read = page.waitForResponse((r) => {
		const u = new URL(r.url());
		return u.pathname === '/api/icons' && want(u);
	});
	await change();
	await read;
	await expect(page.locator('ul.picture-rows.stale-data')).toHaveCount(0);
}
const param = (u: URL, k: string) => u.searchParams.get(k) ?? '';

/** Chooses a Source by its name ("Font Awesome"), whatever its count, and waits for the list it gives. */
async function chooseSource(page: Page, name: string) {
	const opts = await source(page).locator('option').evaluateAll((els) => els.map((e) => [(e as HTMLOptionElement).value, e.textContent ?? '']));
	const hit = opts.find(([, l]) => l.replace(/ \([\d,]+\)$/, '') === name);
	expect(hit, `Source ${name}`).toBeTruthy();
	await listRead(page, () => source(page).selectOption(hit![0]), (u) => param(u, 'source') === hit![0]);
}
/** Types a search and waits for the list it gives. */
const searchFor = (page: Page, q: string) => listRead(page, () => search(page).fill(q), (u) => param(u, 'q') === q.trim());
/** Rows per page, and waits for the list it gives. */
const rowsPerPage = (page: Page, n: number) =>
	listRead(page, () => pager(page).getByLabel('Rows per page').selectOption(String(n)), (u) => param(u, 'size') === String(n));
/** Chooses a Category (by its value) and waits for the list it gives. */
const chooseCategory = (page: Page, value: string) =>
	listRead(page, () => page.getByLabel('Category', { exact: true }).selectOption(value), (u) => param(u, 'category') === value);

/** Every row the filters give, on one page (Rows per page 200; the list must fit). */
async function allRefs(page: Page, expected: number) {
	expect(expected).toBeLessThanOrEqual(200);
	if (await pager(page).count()) await rowsPerPage(page, 200);
	await expect(results(page).locator(':scope > li')).toHaveCount(expected);
	return refs(page);
}

test.describe('Settings › Icons: the built-in icons in the one list', () => {
	const madeDashes: string[] = [];

	let outside: string[] = [];
	test.beforeEach(async ({ page }, testInfo) => {
		// No test may reach outside HOPS (Task 171): every such request is refused, and fails the test.
		outside = await refuseOutsideHops(page, String(testInfo.project.use.baseURL));
	});

	test.afterEach(async ({ page }) => {
		expect(outside, `requests left HOPS: ${outside.join(', ')}`).toEqual([]);
		if (madeDashes.length) await deleteDashboardsNamed(page, madeDashes.splice(0));
	});

	test('searching "plex" finds the Dashboard Icons logo first, drawn with no internet', async ({ page }) => {
		await openIcons(page);
		await searchFor(page, 'plex');
		const plex = rowOf(page, 'app:plex');
		await expect(plex).toBeVisible();
		// First: while a search is typed the list is in Best match order (R3.4 fifth-builder ruling a).
		await expect(page.getByLabel('Sort by')).toHaveValue('best');
		expect((await refs(page))[0]).toBe('app:plex');
		// Its mark names its set (ruling c).
		await expect(plex.locator('.details')).toContainText('Built-in · Dashboard Icons');
		await expect(plex).not.toContainText('Online only');
		// The row's own picture (a place row where the icon is used may show a picture too). Rows are drawn against
		// the theme (Task 115): on this dark theme plex's light version, plex-light.
		await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
		const img = plex.locator('.head img[data-preview="ready"]');
		await expect(img).toHaveAttribute('src', /^\/api\/icons\/dashboard\/plex-light\.svg\?v=[0-9a-f]{10}$/);
		await expect.poll(() => img.evaluate((el: HTMLImageElement) => el.complete && el.naturalWidth > 0)).toBe(true);
		// It is Dashboard Icons' (the Source drop-down agrees).
		await chooseSource(page, 'Dashboard Icons');
		await expect(rowOf(page, 'app:plex')).toBeVisible();
		// A Material Design icon draws too, with no internet; it is Material Design's.
		await chooseSource(page, 'All icons');
		await searchFor(page, 'mdi:server');
		const srv = rowOf(page, 'mdi:server');
		await expect(srv.locator('.details')).toContainText('Built-in · Material Design');
		await expect(srv.locator('.head [data-preview="ready"] svg')).toBeVisible();
		await chooseSource(page, 'Material Design');
		await expect(rowOf(page, 'mdi:server')).toBeVisible();
	});

	test("the Source drop-down (the ruling's order) narrows the results to one set; no match has Clear filters", async ({ page }) => {
		await openIcons(page);
		const labels = (await source(page).locator('option').allTextContents()).map((l) => l.replace(/ \([\d,]+\)$/, ''));
		// Owner 2026-11-29 / controller 2026-12-03: All icons ("Both" until owner 2026-12-04), Yours, All built-in, then
		// each set.
		expect(labels.slice(0, 3)).toEqual(['All icons', 'Yours', 'All built-in']);
		expect(labels.slice(3)).toEqual(expect.arrayContaining(['Dashboard Icons', 'Material Design', 'Simple Icons', 'Font Awesome']));
		await searchFor(page, 'plex');
		await expect(rowOf(page, 'app:plex')).toBeVisible();
		for (const [label, prefix] of [['Simple Icons', /^simple-icons:/], ['Dashboard Icons', /^app:/], ['Material Design', /^mdi:/]] as const) {
			await chooseSource(page, label);
			await expect.poll(async () => (await refs(page)).length > 0 && (await refs(page)).every((r) => prefix.test(r)), { message: label }).toBe(true);
		}
		// (A fresh HOPS has none of yours: Yours alone says "No icons of your own yet", so a set is chosen here.)
		await chooseSource(page, 'Simple Icons');
		await searchFor(page, 'zz-nothing-zz');
		const none = page.locator('[data-picture-list]').getByText('Nothing matches "zz-nothing-zz" in Simple Icons.');
		await expect(none).toBeVisible();
		await listRead(page, () => page.locator('[data-picture-list]').getByRole('button', { name: 'Clear filters' }).click(), (u) => !param(u, 'q') && !param(u, 'source'));
		await expect(search(page)).toHaveValue('');
		await expect(source(page)).toHaveValue('');
	});

	test('results come one page at a time: the folder page buttons, Rows per page remembered in this browser', async ({ page }) => {
		await page.goto('/settings/icons');
		await page.evaluate(() => localStorage.removeItem('hops-rows-per-page:pictures-icon-manage'));
		await openIcons(page);
		await expect(pager(page).getByText(/^Showing 1–50 of [\d,]+/)).toBeVisible();
		await expect(results(page).locator(':scope > li')).toHaveCount(50);
		const nav = page.getByRole('navigation', { name: 'Icons pages' });
		await expect(nav.getByRole('button', { name: 'Page 1' })).toHaveAttribute('aria-current', 'page');
		await nav.getByRole('button', { name: 'Next page' }).click();
		await expect(pager(page).getByText(/^Showing 51–100 of [\d,]+/)).toBeVisible();
		await expect(nav.getByRole('button', { name: 'Page 2' })).toHaveAttribute('aria-current', 'page');
		await pager(page).getByLabel('Rows per page').selectOption('25');
		await expect(results(page).locator(':scope > li')).toHaveCount(25);
		await expect(pager(page).getByText(/^Showing 51–75 of [\d,]+/)).toBeVisible();
		await page.reload();
		await expect(results(page).locator(':scope > li')).toHaveCount(25);
		await expect(pager(page).getByLabel('Rows per page')).toHaveValue('25');
		await page.evaluate(() => localStorage.removeItem('hops-rows-per-page:pictures-icon-manage'));
	});

	test('a thumbnail opens a larger preview, an overlay that stays on screen at 720 px (the narrowest Settings); Escape closes it', async ({ page }) => {
		await page.setViewportSize({ width: 720, height: 740 });
		await openIcons(page);
		await searchFor(page, 'plex');
		const thumb = rowOf(page, 'app:plex').getByRole('button', { name: /^Preview / });
		const before = await page.evaluate(() => document.documentElement.scrollHeight);
		await thumb.click();
		await expect(thumb).toHaveAttribute('aria-expanded', 'true');
		const pop = page.locator('[data-preview-pop]');
		await expect(pop).toBeVisible();
		// The row's mark (Built-in, naming its set) and category, as Edit… says them.
		await expect(pop).toContainText('Built-in · Dashboard Icons');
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

	test('typing in the top search narrows the one list; "Found n of m" counts it, the pager place says Showing', async ({ page }) => {
		// One icon of your own, so the list can be seen narrowing to a real match of yours (removed after).
		const mine = `plexmine-${Date.now().toString(36)}`;
		const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==', 'base64');
		const headers = { 'X-CSRF-Token': await getCsrfToken(page.context()) };
		const up = await page.request.post('/api/icons/upload', {
			headers, multipart: { name: mine, file: { name: `${mine}.png`, mimeType: 'image/png', buffer: PNG } }
		});
		expect(up.status(), await up.text()).toBe(200);
		const { entry } = (await up.json()) as PictureAdded;
		try {
			await openIcons(page);
			const total = num((await source(page).locator('option').first().textContent()) ?? '');
			expect(total).toBeGreaterThan(1);

			await searchFor(page, mine);
			await expect(results(page).locator(':scope > li')).toHaveCount(1);
			await expect(rowOf(page, entry.ref)).toBeVisible();
			await expect(found(page)).toHaveText(`Found 1 of ${fmt(total)}`);

			await searchFor(page, 'zz-nothing-zz');
			await expect(page.getByText('Nothing matches "zz-nothing-zz".')).toHaveCount(1);

			await searchFor(page, 'plex');
			// The count rule (rulebook 47 as amended 2026-11-19): the search says "Found n of m" across the one list;
			// a short list shows no pager and no "Showing" line, a longer one pages ("Showing 1–x of n").
			await expect(found(page)).toHaveText(/^Found [\d,]+ of [\d,]+$/);
			const [matched, of] = ((await found(page).textContent()) ?? '').replace(/,/g, '').match(/\d+/g)!.map(Number);
			expect(of).toBe(total);
			expect(matched).toBeGreaterThan(1);
			expect(matched).toBeLessThan(total);
			// Mine is one of them: the one list holds yours and the built-ins together.
			await expect(rowOf(page, entry.ref)).toBeVisible();
			const shownOf = pager(page).locator('[data-showing]');
			if (matched > 50) {
				await expect(shownOf).toHaveText(/^Showing 1–[\d,]+ of [\d,]+$/);
			} else {
				await expect(shownOf).toHaveCount(0);
				await expect(results(page).locator(':scope > li')).toHaveCount(matched);
			}
			await expect(page.getByRole('searchbox')).toHaveCount(1);
		} finally {
			await page.request.delete(`/api/icons/${encodeURIComponent(entry.ref)}?clear=1`, { headers });
		}
	});

	test('a name not in the page is sent by HOPS after a pause, in one batch, with no internet (Task 171)', async ({ page }) => {
		const requests: IconifyRequest[] = [];
		await page.route(HOPS_ICON_ROUTE, (route: Route) => {
			requests.push(parseIconifyRequest(route.request().url()));
			return route.continue();
		});
		await openIcons(page);
		// The first page's named icons are asked for once it is stable: at most one request for each set.
		await page.waitForTimeout(600);
		const first = requests.map((r) => r.prefix);
		expect(new Set(first).size).toBe(first.length);
		requests.length = 0;
		await search(page).pressSequentially('account-cowboy-hat', { delay: 40 });
		const row = rowOf(page, 'mdi:account-cowboy-hat');
		await expect(row).not.toContainText('Online only');
		await expect(row.locator('.head [data-preview="ready"] svg')).toBeVisible({ timeout: 10_000 });
		// Nothing per keystroke: only whole names from the final results, one request per prefix.
		const visible = await refs(page);
		expect(requests.length).toBeGreaterThan(0);
		expect(requests.length).toBe(1);
		for (const r of requests) for (const n of r.names) expect(visible).toContain(`${r.prefix}:${n}`);
	});

	test('a name not in the page shows "Preview unavailable" when HOPS\'s icon address fails, never a blank', async ({ page }) => {
		await page.route(HOPS_ICON_ROUTE, (route: Route) => route.fulfill({ status: 500, contentType: 'application/json', body: '{"error":"boom"}' }));
		await openIcons(page);
		await searchFor(page, 'account-cowboy-hat');
		const slot = rowOf(page, 'mdi:account-cowboy-hat').locator('.head [data-preview]');
		await expect(slot).toHaveAttribute('data-preview', 'unavailable', { timeout: 15_000 });
		await expect(slot).toHaveAttribute('aria-label', 'Preview unavailable');
		await expect(slot.locator('svg')).toBeVisible();
	});

	test('the Category list (Uploads, Discovered, then A–Z) lists each category with something in it, with its count, and no notes; under Dashboard Icons its counts add up to All; it filters the one list', async ({ page }) => {
		await openIcons(page);
		await expect(page.getByRole('list', { name: 'Built-in categories' })).toHaveCount(0);
		const cat = page.getByLabel('Category', { exact: true });
		await expect(cat.locator('option').first()).toHaveText(/^All categories \([\d,]+\)$/);
		const labels = await cat.locator('option').allTextContents();
		expect(labels[0]).toMatch(/^All categories \([\d,]+\)$/); // every icon, built-in and yours (Task 67)
		expect(labels[1]).toMatch(/^Uploads \([\d,]+\)$/);
		expect(labels[2]).toMatch(/^Discovered \([\d,]+\)$/);
		// There is no "No category" (owner 2026-11-29: an icon of a set with categories of its own is found by those,
		// once that set is the Source; the rest of a set is in its "Other").
		expect(labels.some((l) => /^No category/.test(l))).toBe(false);
		const rest = labels.slice(3).map((l) => l.replace(/ \([\d,]+\)$/, ''));
		// The divider is the "Categories" group heading after Uploads and Discovered (Task 58: a native list ignores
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
		// One list, no notes (owner 2026-12-04, replacing review ruling B13): under All icons the list holds exactly
		// the server's categories with something in them, each with the server's count, plus Uploads and Discovered
		// (where a new icon goes) even when empty. No line about a set's own categories, no note about the counts, and
		// the server sends no setOnly or overlap.
		const answer = (await (await page.request.get('/api/icons?size=1')).json()) as { all: number; categories: { ref: string; name: string; count: number }[] };
		expect(answer).not.toHaveProperty('setOnly');
		expect(answer).not.toHaveProperty('overlap');
		expect(answer.all).toBe(num(labels[0]));
		const listed = answer.categories.filter((c) => c.count > 0 || c.ref === 'uploads' || c.ref === 'found');
		expect([...labels.slice(1)].sort()).toEqual(listed.map((c) => `${c.name} (${fmt(c.count)})`).sort());
		await expect(page.getByTestId('set-only-count')).toHaveCount(0);
		await expect(page.getByTestId('category-overlap-note')).toHaveCount(0);
		await expect(page.getByText(/add up to more than All|In a set's own categories/)).toHaveCount(0);
		// Every app logo is in exactly one of HOPS's categories (Task 154), so with Source Dashboard Icons the
		// counts add up to All.
		await chooseSource(page, 'Dashboard Icons');
		const appLabels = await cat.locator('option').allTextContents();
		expect(appLabels.slice(1).reduce((t, l) => t + num(l), 0)).toBe(num(appLabels[0]));
		await chooseSource(page, 'All icons');
		await chooseCategory(page, 'media');
		const rows = results(page).locator(':scope > li');
		await expect(rows.first().locator('.details')).toContainText('Media & Streaming');
		for (const t of await rows.locator('.details').allTextContents()) expect(t).toContain('Media & Streaming');
	});

	test('"where used" works for a built-in icon used by a seeded tile', async ({ page }) => {
		const p = `pkg${Date.now().toString(36)}`;
		const dashName = `Packaged e2e ${p}`;
		const tabs: WireTab[] = [{ stopsStatusChecks: false, id: `${p}-tab`, name: 'Main', items: [
			{ id: `${p}-t1`, kind: 'link', name: 'Logo tile', icon: 'app:1337x', size: 'small', placement: { x: 0, y: 0 },
				link: { statusCheck: false, url: 'https://synthetic.example.lan/', openMode: 'newtab' } },
			{ id: `${p}-t2`, kind: 'link', name: 'Name tile', icon: 'mdi:abacus', size: 'small', placement: { x: 2, y: 0 },
				link: { statusCheck: false, url: 'https://synthetic2.example.lan/', openMode: 'newtab' } }
		] }];
		await seedDashboard(page, page.context(), dashName, `/${p}`, tabs);
		madeDashes.push(dashName);

		await openIcons(page);
		await searchFor(page, '1337x');
		await expect(rowOf(page, 'app:1337x').locator('[data-used]')).toHaveText('used by 1 tile');
		// The tile is listed under it (Task 46), by name and path.
		await expect(rowOf(page, 'app:1337x').locator('.places > li .row-name')).toHaveText(['Logo tile']);
		await expect(rowOf(page, 'app:1337x').locator('.places > li .path')).toHaveText([`${dashName} › Main`]);
		await searchFor(page, 'mdi:abacus');
		await expect(rowOf(page, 'mdi:abacus').locator('[data-used]')).toHaveText('used by 1 tile');
		await expect(rowOf(page, 'mdi:abacus').locator('.places > li .row-name')).toHaveText(['Name tile']);
		await searchFor(page, '13ft');
		await expect(rowOf(page, 'app:13ft').locator('[data-used]')).toHaveText('not used');
	});

	test('built-in icons have Edit… (rename, move: controller ruling 3) but never Delete, and no fields in the row; "Copy name" copies', async ({ page, context }) => {
		await context.grantPermissions(['clipboard-read', 'clipboard-write']);
		await openIcons(page);
		await searchFor(page, 'plex');
		const plex = rowOf(page, 'app:plex');
		await expect(plex).toBeVisible();
		// A built-in row's own buttons: Edit… and Copy name, never Delete or Rename (a place row where it is used,
		// the Sample's Plex tile, keeps its own Edit…).
		const builtIns = results(page).locator(':scope > li[data-built-in]');
		await expect(builtIns.locator('button:not(.places *)').filter({ hasText: /Delete|Rename/ })).toHaveCount(0);
		await expect(plex.getByRole('button', { name: 'Edit Plex' }).first()).toBeVisible();
		await expect(results(page).locator('input, select, textarea')).toHaveCount(0);
		await plex.getByRole('button', { name: 'Copy name app:plex' }).click();
		await expect(page.getByText('Copied the name "app:plex"')).toBeVisible();
		expect(await page.evaluate(() => navigator.clipboard.readText())).toBe('app:plex');
	});

	test('the "All icons are inside HOPS" note states the real shipped counts', async ({ page }) => {
		// The counts are the one list's Source counts (/api/icons/packaged is gone: R3.4 review N1).
		const apps = await sourceCount(page, 'app');
		// The real Dashboard Icons collection: over two thousand SVGs, not the library's subset.
		expect(apps).toBeGreaterThan(2000);
		// Font Awesome Free ships in HOPS too (Task 144): every style's visible icons, read from the packages HOPS
		// ships them from, added up.
		const fa = ['fa6-solid', 'fa6-regular', 'fa6-brands'].reduce((t, p) => t + visibleIcons(p), 0);
		expect(fa).toBeGreaterThan(1000);
		expect(await sourceCount(page, 'font-awesome')).toBe(fa);
		// Iconoir too (Task R3.6c-IC).
		expect(await sourceCount(page, 'iconoir')).toBe(visibleIcons('iconoir'));
		await openIcons(page);
		const note = page.getByTestId('shipped-counts');
		await expect(note).toHaveText(
			`The built-in icons (${fmt(apps)} app icons, ${fmt(visibleIcons('mdi'))} Material Design icons, ` +
				`${fmt(visibleIcons('simple-icons'))} Simple Icons, ${fmt(fa)} Font Awesome icons and ${fmt(visibleIcons('iconoir'))} Iconoir icons) and your own icons are all kept inside HOPS, so they always show, with or without the internet. ` +
				'Icons can only be chosen from these sets.',
			{ useInnerText: true, timeout: 15_000 }
		);
	});

	test('a failed count says "couldn\'t be counted", never 0', async ({ page }) => {
		// The counts are the one list's Source counts: the list's read fails.
		await page.route(/\/api\/icons(\?.*)?$/, (route) => route.fulfill({ status: 500, contentType: 'application/json', body: '{"error":"embedded files unreadable"}' }));
		await page.goto('/settings/icons');
		await expect(page.getByTestId('shipped-counts')).toContainText("but the built-in icons couldn't be counted");
		await expect(page.getByTestId('shipped-counts')).not.toContainText(/\b0 /);
		await expect(page.getByRole('alert').filter({ hasText: "Couldn't load the icons" })).toBeVisible();
	});

	test('Font Awesome pictures draw in the list (sent by HOPS), not stuck on the loading square (owner NE14, 2026-11-24)', async ({ page }) => {
		const asked: string[] = [];
		page.on('request', (r) => { if (r.url().includes('/api/icons/iconify/fa6-')) asked.push(r.url()); });
		await openIcons(page);
		await chooseSource(page, 'Font Awesome');
		const ready = results(page).locator('.head [data-preview="ready"] svg');
		await expect(ready.first()).toBeVisible({ timeout: 10_000 });
		await expect(results(page).locator('[data-preview="loading"]')).toHaveCount(0, { timeout: 10_000 });
		expect(asked.length).toBeGreaterThan(0);
	});

	test("Font Awesome's own categories (Task 149, one list since owner 2026-12-04): the one Category list lists them; Animals lists only those icons, its count matches; another Source lists HOPS's again, on All; 720 px fits", async ({ page }) => {
		const animals = faAnimals();
		expect(animals.size).toBeGreaterThan(5);
		await page.setViewportSize({ width: 720, height: 844 });
		await openIcons(page);
		const sel = page.getByLabel('Category', { exact: true });
		await expect(sel.locator('option', { hasText: /^Animals / })).toHaveCount(0);
		await chooseSource(page, 'Font Awesome');
		// The same one drop-down: no second "Font Awesome category" list, and no note about the counts.
		await expect(page.getByLabel('Font Awesome category')).toHaveCount(0);
		await expect(page.locator('[id$="-set-category"]')).toHaveCount(0);
		await expect(sel.locator('option').first()).toHaveText(/^All categories \([\d,]+\)$/);
		// The ones its set doesn't categorise are in "Other" within the set (owner 2026-11-29), listed last as "Not in a
		// category" was (R3.4 fifth-builder ruling b).
		await expect(sel.locator('option').last()).toHaveText(/^Other \([\d,]+\)$/);
		await expect(sel.locator('option', { hasText: /^Animals / })).toHaveText(`Animals (${fmt(animals.size)})`);
		// Only categories with something in them: never a list of (0)s.
		for (const l of await sel.locator('option').allTextContents()) expect(l).not.toMatch(/\(0\)$/);
		await expect(page.getByText(/add up to more than All|In a set's own categories/)).toHaveCount(0);
		// Sent as the set's category, never as one of HOPS's.
		await listRead(page, () => sel.selectOption('Animals'), (u) => param(u, 'setCategory') === 'Animals' && param(u, 'category') === '');
		// Every Animals icon on one page, and nothing else.
		expect(new Set(await allRefs(page, animals.size))).toEqual(animals);
		const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
		expect(overflow).toBeLessThanOrEqual(0);
		// Another Source: HOPS's categories again, on All, and the set's choice is gone.
		await chooseSource(page, 'Simple Icons');
		await expect(sel).toHaveValue('');
		await expect(sel.locator('option', { hasText: /^Animals / })).toHaveCount(0);
		await chooseSource(page, 'Font Awesome');
		await expect(sel).toHaveValue('');
	});

	test("Dashboard Icons (owner 2026-11-29): app logos are in HOPS's categories, with no set-category list of their own; Media & Streaming lists only those, its count matches; 720 px fits", async ({ page }) => {
		const apps = await sourceCount(page, 'app');
		await page.setViewportSize({ width: 720, height: 844 });
		await openIcons(page);
		await chooseSource(page, 'Dashboard Icons');
		await expect(source(page).locator('option:checked')).toHaveText(`Dashboard Icons (${fmt(apps)})`);
		// HOPS's own categories for app logos: no "Dashboard Icons category" drop-down (the old option is gone).
		await expect(page.getByLabel('Dashboard Icons category')).toHaveCount(0);
		const cat = page.getByLabel('Category', { exact: true });
		const media = num(await cat.locator('option[value="media"]').textContent());
		expect(media).toBeGreaterThan(5);
		await chooseCategory(page, 'media');
		await expect(found(page)).toHaveText(`Found ${fmt(media)} of ${fmt(apps)}`);
		const keys = await allRefs(page, media);
		expect(keys.every((k) => k.startsWith('app:'))).toBe(true);
		for (const t of await results(page).locator(':scope > li .details').allTextContents()) expect(t).toContain('Media & Streaming');
		expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
		await chooseSource(page, 'Yours');
		await expect(page.getByLabel('Dashboard Icons category')).toHaveCount(0);
	});

	test('Brands (Task 150) is now each set: no "Brands" category; Source Simple Icons lists every Simple Icons icon and only them, and Font Awesome holds its brands; 720 px fits', async ({ page }) => {
		await page.setViewportSize({ width: 720, height: 844 });
		await openIcons(page);
		const cat = page.getByLabel('Category', { exact: true });
		await expect(cat.locator('option').first()).toHaveText(/^All categories \([\d,]+\)$/);
		// The old Brands group is gone (controller ruling 1, 2026-12-03).
		await expect(cat.locator('option', { hasText: /^Brands / })).toHaveCount(0);
		// Every Simple Icons icon (its Source count: the full list).
		await chooseSource(page, 'Simple Icons');
		const si = num(await source(page).locator('option:checked').textContent());
		expect(si).toBeGreaterThanOrEqual(visibleIcons('simple-icons'));
		await expect(pager(page).locator('[data-showing]')).toHaveText(new RegExp(`of ${fmt(si)}$`));
		await rowsPerPage(page, 200);
		expect((await refs(page)).every((k) => k.startsWith('simple-icons:'))).toBe(true);
		// Simple Icons has no categories of its own: all of it is in "Other" within the set, so no drop-down.
		await expect(page.getByLabel('Simple Icons category')).toHaveCount(0);
		// Font Awesome's brands are there under Font Awesome.
		await chooseSource(page, 'Font Awesome');
		await searchFor(page, 'fa6-brands:github');
		await expect(rowOf(page, 'fa6-brands:github')).toBeVisible();
		// None of your own icons are brands.
		await expect(results(page).locator(':scope > li:not([data-built-in])')).toHaveCount(0);
		expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
	});

	test('Symbols (Task 153) is now each set: no "Symbols" category; Material Design and Font Awesome count every icon of theirs; a copy of a Dashboard Icons logo is under its logo\'s HOPS category', async ({ page }) => {
		await page.setViewportSize({ width: 720, height: 844 });
		await openIcons(page);
		const cat = page.getByLabel('Category', { exact: true });
		await expect(cat.locator('option').first()).toHaveText(/^All categories \([\d,]+\)$/);
		await expect(cat.locator('option', { hasText: /^Symbols / })).toHaveCount(0);
		// Every Material Design icon, and only those.
		await chooseSource(page, 'Material Design');
		await expect(source(page).locator('option:checked')).toHaveText(`Material Design (${fmt(visibleIcons('mdi'))})`);
		await rowsPerPage(page, 200);
		expect((await refs(page)).every((k) => /^mdi:/.test(k))).toBe(true);
		// With Source Font Awesome: every style, solid, regular and brands.
		await chooseSource(page, 'Font Awesome');
		const fa = visibleIcons('fa6-solid') + visibleIcons('fa6-regular') + visibleIcons('fa6-brands');
		await expect(source(page).locator('option:checked')).toHaveText(`Font Awesome (${fmt(fa)})`);
		expect((await refs(page)).every((k) => /^fa6-(solid|regular|brands):/.test(k))).toBe(true);
		await expect(results(page).locator(':scope > li:not([data-built-in])')).toHaveCount(0);
		expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);

		// photoprism-light has no library row (a copy of a shipped logo gets none); it is listed with its logo
		// photoprism, which HOPS puts in Media & Streaming (Task 154).
		await chooseSource(page, 'All icons');
		await searchFor(page, 'photoprism-light');
		await chooseCategory(page, 'media');
		await expect(rowOf(page, 'app:photoprism-light')).toHaveCount(1);
		await expect(rowOf(page, 'app:photoprism-light')).toContainText('Media & Streaming');
		await chooseCategory(page, 'other-apps');
		await expect(rowOf(page, 'app:photoprism-light')).toHaveCount(0);
	});

	test('Task 154: every app icon is in a category (no "No category"), Other apps holds the rest, and a copy goes with its logo', async ({ page }) => {
		await openIcons(page);
		const cat = page.getByLabel('Category', { exact: true });
		await expect(cat.locator('option').first()).toHaveText(/^All categories \([\d,]+\)$/);
		// Every built-in icon has a place: there is no "No category" at all.
		await expect(cat.locator('option', { hasText: /^No category/ })).toHaveCount(0);
		const other = cat.locator('option[value="other-apps"]');
		await expect(other).toHaveText(/^Other apps \([1-9][\d,]*\)$/);
		// Development keeps only what a rule put there: far fewer than the 1,300 or so it held.
		expect(num(await cat.locator('option[value="development"]').textContent())).toBeLessThan(400);
		// synology-light (no row of its own) is listed with synology, in synology's category.
		await searchFor(page, 'synology');
		const logoCat = (await rowOf(page, 'app:synology').locator('.details').textContent()) ?? '';
		await expect(rowOf(page, 'app:synology-light')).toBeVisible();
		const options = await cat.locator('option').evaluateAll((els) => els.map((e) => [(e as HTMLOptionElement).value, (e.textContent ?? '').replace(/ \([\d,]+\)$/, '')]));
		const hit = options.find(([v, name]) => v && logoCat.includes(name));
		expect(hit, `synology's category in: ${logoCat}`).toBeTruthy();
		await chooseCategory(page, hit![0]);
		await expect(rowOf(page, 'app:synology')).toBeVisible();
		await expect(rowOf(page, 'app:synology-light')).toBeVisible();
		await expect(rowOf(page, 'app:synology-light')).toContainText(hit![1]);
	});

	test('the narrowest Settings width (720 px): no sideways scrolling', async ({ page }) => {
		await page.setViewportSize({ width: 720, height: 844 });
		await openIcons(page);
		await searchFor(page, 'plex');
		await expect(rowOf(page, 'app:plex')).toBeVisible();
		const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
		expect(overflow).toBeLessThanOrEqual(0);
	});
});
