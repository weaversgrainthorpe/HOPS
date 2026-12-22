import { test, expect, type Page, type BrowserContext, type Locator } from './fixtures';
import { getCsrfToken, readDashboard, seedDashboard } from '../helpers';
import type { Tab as WireTab } from '../../../frontend/src/lib/generated/wire';
import { HOPS_ICON_ROUTE, parseHopsIconRequest, refuseOutsideHops, type HopsIconRequest } from './outsideHops';

// The icon-name field in "Edit icon" has a readable placeholder and hint, and type-ahead suggestions
// drawn from the icons built into HOPS (the page's own icons, every other built-in icon sent by HOPS
// itself, and the Dashboard Icons). Driven with the real keyboard. Task 171: no request ever leaves
// HOPS; the specs watch (and, where they say so, hold up or refuse) HOPS's own icon address.

let made = '';
let madeTile = '';
let outside: string[] = [];

type IconifyRequest = HopsIconRequest;
const parseIconifyRequest = parseHopsIconRequest;

/** An answer drawing a square for every requested name (in the Iconify form HOPS sends). */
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

/** Waits until every suggestion's picture slot shows an icon or the "unavailable" glyph (with
 *  the given label) — never loading, never blank. Returns the unavailable names (no prefix). */
async function expectEveryPictureSettled(options: Locator, unavailableLabel: string): Promise<{ unavailable: string[] }> {
	const unavailable: string[] = [];
	const n = await options.count();
	for (let i = 0; i < n; i++) {
		const opt = options.nth(i);
		const slot = opt.locator('[data-preview]');
		await expect(slot).toHaveAttribute('data-preview', /^(ready|unavailable)$/, { timeout: 15_000 });
		await expect(slot.locator('svg')).toBeVisible();
		const state = await slot.getAttribute('data-preview');
		if (state !== 'ready') {
			await expect(slot).toHaveAttribute('aria-label', unavailableLabel);
			await expect(slot).toHaveAttribute('title', unavailableLabel);
			// The option's Iconify name (its label may be a library name such as "Server OS").
			const name = (await opt.getAttribute('data-icon')) || '';
			unavailable.push(name.replace(/^[^:]+:/, ''));
		}
	}
	return { unavailable };
}

/** Requests to HOPS's icon address hold only names from the visible list, at most one batch per
 *  set, and every expected name was asked. */
function expectBatched(reqs: IconifyRequest[], expected: string[], visible: string[]) {
	const perPrefix = new Map<string, number>();
	for (const r of reqs) {
		perPrefix.set(r.prefix, (perPrefix.get(r.prefix) || 0) + 1);
		for (const n of r.names) expect(visible).toContain(`${r.prefix}:${n}`);
	}
	for (const [k, c] of perPrefix) expect(c, `requests for ${k}`).toBe(1);
	const asked = new Set(reqs.flatMap((r) => r.names));
	for (const n of expected) expect(asked.has(n), `${n} was asked for`).toBe(true);
}

async function seedAndOpenIconEditor(page: Page, context: BrowserContext): Promise<Locator> {
	const p = `m6ta${Date.now().toString(36)}`;
	const id = (s: string) => `${p}-${s}`;
	const tabs: WireTab[] = [{ stopsStatusChecks: false, id: id('tab'), name: 'Main', items: [
		{ id: id('t'), kind: 'link', name: 'Anchor', icon: 'mdi:lan', size: 'medium', placement: { x: 0, y: 0 },
			link: { statusCheck: false, url: 'https://anchor.example.lan/', openMode: 'newtab' } }
	] }];
	const d = await seedDashboard(page, context, `Typeahead ${p}`, `/${p}`, tabs);
	made = d.id;
	madeTile = id('t');
	await page.goto(`/${p}`);
	await page.locator('[aria-label="Enter edit mode"]').click();
	await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
	await page.locator(`[data-node-id="${id('t')}"]`).dblclick();
	const dlg = page.getByRole('dialog', { name: 'Edit tile' });
	await expect(dlg).toBeVisible();
	await dlg.getByRole('button', { name: 'Edit icon' }).click();
	const field = page.getByRole('combobox', { name: /^Icon name/ });
	await expect(field).toBeVisible();
	return field;
}

// No test here may reach outside HOPS (Task 171): every such request is refused and recorded, and
// each test fails if there was one.
test.beforeEach(async ({ page }, testInfo) => {
	outside = await refuseOutsideHops(page, String(testInfo.project.use.baseURL));
});

test.afterEach(async ({ page, context }) => {
	expect(outside, `requests left HOPS: ${outside.join(', ')}`).toEqual([]);
	if (!made) return;
	const id = made;
	made = '';
	const cfg = await (await page.request.get('/api/config')).json();
	const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
	const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
		headers: { 'X-CSRF-Token': await getCsrfToken(context) }
	});
	expect(r.ok(), await r.text()).toBe(true);
});

/** WCAG contrast ratio between two CSS rgb()/rgba() colours (alpha ignored: all are opaque here). */
async function contrast(page: Page, fg: string, bg: string): Promise<number> {
	return page.evaluate(([a, b]) => {
		const lum = (c: string) => {
			const [r, g, bl] = (c.match(/[\d.]+/g) || []).slice(0, 3).map(Number).map((v) => {
				const s = v / 255;
				return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
			});
			return 0.2126 * r + 0.7152 * g + 0.0722 * bl;
		};
		const [l1, l2] = [lum(a), lum(b)].sort((x, y) => y - x);
		return (l1 + 0.05) / (l2 + 0.05);
	}, [fg, bg]);
}

test.describe('icon field is readable', () => {
	for (const theme of ['dark', 'light'] as const) {
		test(`placeholder and hint reach 4.5:1 (${theme} theme)`, async ({ page, context }) => {
			await page.addInitScript((t) => localStorage.setItem('hops_theme', t), theme);
			const field = await seedAndOpenIconEditor(page, context);
			await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
			await field.fill('');
			const ph = await field.evaluate((el) => getComputedStyle(el, '::placeholder').color);
			const phOpacity = await field.evaluate((el) => getComputedStyle(el, '::placeholder').opacity);
			const fieldBg = await field.evaluate((el) => getComputedStyle(el).backgroundColor);
			expect(Number(phOpacity)).toBe(1);
			expect(await contrast(page, ph, fieldBg)).toBeGreaterThanOrEqual(4.5);

			const dialog = page.getByRole('dialog', { name: 'Edit icon' });
			const hint = dialog.locator('.hint', { hasText: 'Type a name for suggestions' });
			await expect(hint).toContainText('Type a name for suggestions');
			const dialogBg = await dialog.locator('.body').evaluate((el) => {
				let n: Element | null = el;
				while (n) {
					const c = getComputedStyle(n).backgroundColor;
					if (c && c !== 'rgba(0, 0, 0, 0)' && c !== 'transparent') return c;
					n = n.parentElement;
				}
				return 'rgb(255, 255, 255)';
			});
			const hintColor = await hint.evaluate((el) => getComputedStyle(el).color);
			expect(await contrast(page, hintColor, dialogBg)).toBeGreaterThanOrEqual(4.5);
			// Task 166: the hint no longer sends anyone to iconify.design (only the sets HOPS includes work).
			await expect(hint.locator('a')).toHaveCount(0);
			// The upload hint (where uploads go, and where they are sorted: plain text, no link, Task 123) reads as well.
			// The one upload line everywhere (R3.4 review ruling B5).
			const up = dialog.getByTestId('icon-upload-hint');
			await expect(up).toContainText('Uploads go into Uploads in Settings › Icons. To move one, open Settings › Icons and use its Edit…');
			await expect(up.locator('a')).toHaveCount(0);
			expect(await contrast(page, await up.evaluate((el) => getComputedStyle(el).color), dialogBg)).toBeGreaterThanOrEqual(4.5);
		});
	}
});

test.describe('icon type-ahead', () => {
	// Task 5.A8c (U6): with a long badge ("Built-in · Dashboard Icons") the name was squeezed out of every built-in
	// row; only a short one ("Uploaded") left room. Every row shows its name, whole or cut with an ellipsis, beside its
	// badge, and neither runs past the row.
	test('every suggestion shows its name beside its badge, whatever the badge says', async ({ page, context }) => {
		await page.route(HOPS_ICON_ROUTE, (route) => route.fulfill(svgResponse(parseIconifyRequest(route.request().url()))));
		const field = await seedAndOpenIconEditor(page, context);
		await field.click();
		await field.press('ControlOrMeta+a');
		await field.press('Backspace');
		await field.pressSequentially('router');
		await expect(field).toHaveValue('router');
		const options = page.getByRole('listbox', { name: 'Icon suggestions' }).getByRole('option');
		await expect(options.first()).toBeVisible();
		const rows = await options.evaluateAll((els) => els.map((e) => {
			const r = e.getBoundingClientRect();
			const label = e.querySelector('.suggestion-label') as HTMLElement;
			const tag = e.querySelector('[data-source-tag]') as HTMLElement | null;
			const l = label.getBoundingClientRect();
			const t = tag?.getBoundingClientRect();
			return { name: label.textContent ?? '', tag: tag?.textContent ?? '', labelW: l.width, right: Math.max(l.right, t?.right ?? 0), rowRight: r.right,
				nameWhole: label.scrollWidth <= label.clientWidth + 0.5, nameWidth: label.scrollWidth };
		}));
		expect(rows.some((r) => /Built-in/.test(r.tag)), 'a built-in row is among them').toBe(true);
		for (const r of rows) {
			expect(r.name.trim(), `a row with the badge "${r.tag}" has a name`).not.toBe('');
			// At least six characters' room (about 6 × 8 px in the mono font), or the whole name when it is shorter.
			expect(r.labelW, `"${r.name}" (${r.tag}): its name shows`).toBeGreaterThanOrEqual(Math.min(r.nameWidth, 48) - 0.5);
			expect(r.right, `"${r.name}" (${r.tag}): stays inside its row`).toBeLessThanOrEqual(r.rowRight + 0.5);
		}
	});

	test('suggests the top 8 from every icon name and narrows as you type; pictures are asked of HOPS after a pause (HOPS\'s icon address refusing)', async ({ page, context }) => {
		const external: IconifyRequest[] = [];
		await page.route(HOPS_ICON_ROUTE, (route) => { external.push(parseIconifyRequest(route.request().url())); return route.abort(); });
		const field = await seedAndOpenIconEditor(page, context);
		await field.focus();
		await page.keyboard.press('ControlOrMeta+a');
		await page.keyboard.press('Backspace');
		// The top 8 of the one icon list (Task 68b fix round 1; the server's list, R3.4), for names that are neither in
		// the page's own icons nor Icon library rows, so every picture is asked of HOPS after the pause.
		await page.keyboard.type('mdi:account-c');
		// Nothing is asked for while typing.
		expect(external).toEqual([]);
		const list = page.getByRole('listbox', { name: 'Icon suggestions' });
		await expect(list).toBeVisible();
		await expect(field).toHaveAttribute('aria-expanded', 'true');
		const options = list.getByRole('option');
		const labels = () => options.locator('.suggestion-label').allTextContents();
		const icons = () => options.evaluateAll((els) => els.map((e) => e.getAttribute('data-icon') || ''));
		await expect(options).toHaveCount(8);
		await expect(options.first()).toHaveAttribute('aria-selected', 'true');
		// The type-ahead's order (Best match, R3.4 fifth-builder ruling a): prefix matches, shorter names first, then
		// A–Z. Each suggestion is labelled by its name and carries its key (the one list's rows, R3.4).
		expect(await icons()).toEqual(['mdi:account-cog', 'mdi:account-card', 'mdi:account-cash', 'mdi:account-check',
			'mdi:account-child', 'mdi:account-clock', 'mdi:account-cancel', 'mdi:account-circle']);
		expect(await labels()).toEqual(['Account Cog', 'Account Card', 'Account Cash', 'Account Check', 'Account Child',
			'Account Clock', 'Account Cancel', 'Account Circle']);
		const first = await icons();
		// After the pause the others were asked of HOPS in one batch; its icon address is refused here,
		// so each shows the "unavailable" glyph — never an empty box.
		const stage1 = await expectEveryPictureSettled(options, 'Preview unavailable');
		expect(stage1.unavailable.length).toBeGreaterThan(0);
		expectBatched(external, stage1.unavailable, first);
		const stage1Count = external.length;

		// Narrows as typing continues; again nothing while typing.
		await page.keyboard.type('og');
		expect(external.length).toBe(stage1Count);
		await expect(options).toHaveCount(2);
		expect(await icons()).toEqual(['mdi:account-cog', 'mdi:account-cog-outline']);
		expect(await labels()).toEqual(['Account Cog', 'Account Cog Outline']);
		const second = await icons();
		const stage2 = await expectEveryPictureSettled(options, 'Preview unavailable');
		await page.waitForTimeout(800);
		// Only names not tried before were asked for (failures are remembered), only from this list,
		// and the half-typed text was never asked for.
		const fresh = external.slice(stage1Count);
		const tried = new Set(stage1.unavailable);
		expectBatched(fresh, stage2.unavailable.filter((n) => !tried.has(n)), second);
		for (const r of external) expect(r.names).not.toContain('account-co');
		await expect(list.locator('.suggestion-placeholder')).toHaveCount(0);
	});

	test('a half name is never fetched; the visible suggestions are, after a pause; a known name previews', async ({ page, context }) => {
		const requested: IconifyRequest[] = [];
		await page.route(HOPS_ICON_ROUTE, (route) => {
			requested.push(parseIconifyRequest(route.request().url()));
			return route.continue();
		});
		const field = await seedAndOpenIconEditor(page, context);
		await field.focus();
		await page.keyboard.press('ControlOrMeta+a');
		await page.keyboard.type('mdi:account-cowb');
		expect(requested).toEqual([]); // nothing while typing
		const options = page.getByRole('listbox', { name: 'Icon suggestions' }).getByRole('option');
		await expect(options.first()).toBeVisible();
		await page.waitForTimeout(1200); // well past the pause
		// Each suggestion's key (its label is the icon's name, R3.4).
		const visible = await options.evaluateAll((els) => els.map((e) => e.getAttribute('data-icon') || ''));
		const names = requested.flatMap((r) => r.names);
		expect(names).not.toContain('account-cowb');
		for (const n of names) expect(visible).toContain(`mdi:${n}`);
		await expect(page.locator('#icon-preview-status')).toContainText('not a known icon name');
		await page.keyboard.type('oy-hat');
		await expect(page.locator('.icon-preview svg')).toBeVisible();
		expect(requested.flatMap((r) => r.names).filter((n) => n === 'account-cowboy-hat')).toHaveLength(1);
		expect(requested.flatMap((r) => r.names)).not.toContain('account-cowb');
		await expect(page.locator('#icon-preview-status')).toBeEmpty();
	});

	test('HOPS\'s icon address failing: a known name not in the page says HOPS couldn\'t send it, never a blank', async ({ page, context }) => {
		const requested: IconifyRequest[] = [];
		await page.route(HOPS_ICON_ROUTE, (route) => { requested.push(parseIconifyRequest(route.request().url())); return route.fulfill({ status: 500, body: 'boom' }); });
		const field = await seedAndOpenIconEditor(page, context);
		await field.focus();
		await page.keyboard.press('ControlOrMeta+a');
		await page.keyboard.type('mdi:account-cowboy-hat');
		await expect(page.locator('#icon-preview-status')).toHaveText("Preview unavailable: HOPS couldn't send this icon. Reload the page; if it keeps happening, please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue, with what Settings › Logs shows (until HOPS next restarts).", { timeout: 15_000 });
		await expect(page.locator('.icon-preview svg')).toHaveCount(0);
		const options = page.getByRole('listbox', { name: 'Icon suggestions' }).getByRole('option');
		// Each suggestion's key (its label is the icon's name, R3.4).
		const visible = await options.evaluateAll((els) => els.map((e) => e.getAttribute('data-icon') || ''));
		const names = new Set(requested.flatMap((r) => r.names));
		expect(names.has('account-cowboy-hat')).toBe(true);
		for (const n of names) expect(visible).toContain(`mdi:${n}`);
		await expectEveryPictureSettled(options, 'Preview unavailable');
		// One of the page's own icons still previews at once.
		await page.keyboard.press('ControlOrMeta+a');
		await page.keyboard.type('mdi:server');
		await expect(page.locator('.icon-preview svg')).toBeVisible();
		await expect(page.locator('#icon-preview-status')).toBeEmpty();
	});

	test('no internet (every address outside HOPS refused): every suggestion still draws, sent by HOPS (Task 171)', async ({ page, context }) => {
		const requested: IconifyRequest[] = [];
		await page.route(HOPS_ICON_ROUTE, (route) => {
			requested.push(parseIconifyRequest(route.request().url()));
			return route.continue();
		});
		const field = await seedAndOpenIconEditor(page, context);
		await field.focus();
		await page.keyboard.press('ControlOrMeta+a');
		await page.keyboard.type('mdi:account-cowb');
		const options = page.getByRole('listbox', { name: 'Icon suggestions' }).getByRole('option');
		await expect(options.first()).toBeVisible();
		const n = await options.count();
		for (let i = 0; i < n; i++) await expect(options.nth(i).locator('[data-preview="ready"] svg')).toBeVisible({ timeout: 10_000 });
		// Simple Icons too: a name not in the page, drawn from HOPS, and previewed.
		await page.keyboard.press('ControlOrMeta+a');
		await page.keyboard.type('simple-icons:forgejo');
		await expect(page.locator('.icon-preview svg')).toBeVisible({ timeout: 10_000 });
		await expect(page.locator('#icon-preview-status')).toBeEmpty();
		expect(requested.some((r) => r.prefix === 'simple-icons' && r.names.includes('forgejo'))).toBe(true);
		expect(requested.length).toBeGreaterThan(0);
	});

	test('with HOPS answering, every suggestion draws its icon after the pause; retyping asks again for nothing', async ({ page, context }) => {
		const requested: IconifyRequest[] = [];
		await page.route(HOPS_ICON_ROUTE, (route) => {
			requested.push(parseIconifyRequest(route.request().url()));
			return route.continue();
		});
		const field = await seedAndOpenIconEditor(page, context);
		await field.focus();
		await page.keyboard.press('ControlOrMeta+a');
		await page.keyboard.type('mdi:account-c');
		expect(requested).toEqual([]);
		const options = page.getByRole('listbox', { name: 'Icon suggestions' }).getByRole('option');
		await expect(options).toHaveCount(8);
		for (let i = 0; i < 8; i++) await expect(options.nth(i).locator('[data-preview="ready"] svg')).toBeVisible();
		const visible = await options.evaluateAll((els) => els.map((e) => e.getAttribute('data-icon') || ''));
		// One batched request for the prefix, holding only names from the list.
		expect(requested).toHaveLength(1);
		expect(requested[0].prefix).toBe('mdi');
		expect(requested[0].names.length).toBeGreaterThan(0);
		for (const n of requested[0].names) expect(visible).toContain(`mdi:${n}`);
		// Retype the same prefix: the pictures are in memory, nothing is asked again.
		await page.keyboard.press('ControlOrMeta+a');
		await page.keyboard.press('Backspace');
		await page.keyboard.type('mdi:account-c');
		for (let i = 0; i < 8; i++) await expect(options.nth(i).locator('[data-preview="ready"] svg')).toBeVisible();
		await page.waitForTimeout(800);
		expect(requested).toHaveLength(1);
	});

	test('a slow answer from HOPS shows the loading mark, then the icons', async ({ page, context }) => {
		await page.route(HOPS_ICON_ROUTE, async (route) => {
			await new Promise((r) => setTimeout(r, 1500));
			await route.fulfill(svgResponse(parseIconifyRequest(route.request().url()))).catch(() => {});
		});
		const field = await seedAndOpenIconEditor(page, context);
		await field.focus();
		await page.keyboard.press('ControlOrMeta+a');
		await page.keyboard.type('mdi:account-cowb');
		const options = page.getByRole('listbox', { name: 'Icon suggestions' }).getByRole('option');
		await expect(options.first()).toBeVisible();
		await page.waitForTimeout(500); // past the pause, before the answer
		await expect(options.locator('[data-preview="loading"]').first()).toBeVisible();
		await expect(options.locator('[data-preview="loading"]').first()).toHaveAttribute('aria-label', 'Loading preview');
		const n = await options.count();
		for (let i = 0; i < n; i++) await expect(options.nth(i).locator('[data-preview="ready"] svg')).toBeVisible({ timeout: 10_000 });
	});

	test('the names list is its own chunk: not loaded with the dashboard, loaded when the icon editor opens', async ({ page, context }) => {
		const chunks: { url: string; names: boolean }[] = [];
		page.on('response', async (res) => {
			if (!/\/_app\/immutable\/.*\.js$/.test(res.url())) return;
			const body = await res.text().catch(() => '');
			chunks.push({ url: res.url(), names: body.includes('account-cowboy-hat') });
		});
		const field = await seedAndOpenIconEditor(page, context);
		await expect(field).toBeVisible();
		await expect.poll(() => chunks.filter((c) => c.names).length).toBe(1);
		const namesChunk = chunks.find((c) => c.names)!.url;
		// Reload the dashboard in view mode: the names chunk is not fetched.
		chunks.length = 0;
		await page.reload();
		await expect(page.locator('[aria-label="Enter edit mode"]')).toBeVisible();
		await page.waitForLoadState('networkidle');
		expect(chunks.length).toBeGreaterThan(0);
		expect(chunks.some((c) => c.url === namesChunk || c.names)).toBe(false);
	});

	test('a failure to load the full names list is shown, bundled names still suggested', async ({ page, context }) => {
		// The names list is a hashed chunk; recognise it by its content and refuse it.
		await page.route('**/_app/immutable/**/*.js', async (route) => {
			const res = await route.fetch();
			const body = await res.text();
			if (body.includes('account-cowboy-hat')) return route.abort();
			return route.fulfill({ response: res, body });
		});
		const field = await seedAndOpenIconEditor(page, context);
		await field.focus();
		await page.keyboard.press('ControlOrMeta+a');
		await page.keyboard.type('mdi:serv');
		const list = page.getByRole('listbox', { name: 'Icon suggestions' });
		await expect(list.getByRole('option').first()).toHaveAttribute('data-icon', 'mdi:server');
		await expect(page.locator('#icon-suggest-status')).toContainText("Couldn't load the full icon names list");
	});

	test('arrow keys move, Tab accepts the highlighted suggestion', async ({ page, context }) => {
		const field = await seedAndOpenIconEditor(page, context);
		await field.focus();
		await page.keyboard.press('ControlOrMeta+a');
		await page.keyboard.type('mdi:server-m');
		const options = page.getByRole('listbox', { name: 'Icon suggestions' }).getByRole('option');
		await expect(options).toHaveCount(2);
		await page.keyboard.press('ArrowDown');
		await expect(options.nth(1)).toHaveAttribute('aria-selected', 'true');
		await expect(options.nth(0)).toHaveAttribute('aria-selected', 'false');
		const activeId = await options.nth(1).getAttribute('id');
		await expect(field).toHaveAttribute('aria-activedescendant', activeId!);
		await page.keyboard.press('ArrowDown'); // wraps
		await expect(options.nth(0)).toHaveAttribute('aria-selected', 'true');
		await page.keyboard.press('ArrowUp'); // wraps back
		await expect(options.nth(1)).toHaveAttribute('aria-selected', 'true');
		await page.keyboard.press('Tab');
		await expect(field).toHaveValue('mdi:server-minus-outline');
		await expect(field).toBeFocused();
		await expect(page.getByRole('listbox', { name: 'Icon suggestions' })).toHaveCount(0);
		await expect(field).toHaveAttribute('aria-expanded', 'false');
		// With the list closed, Tab moves on as usual.
		await page.keyboard.press('Tab');
		await expect(field).not.toBeFocused();

		// The tile editor picks the accepted icon up on the icon dialog's Save (its × would throw it away).
		await page.getByRole('dialog', { name: 'Edit icon' }).getByRole('button', { name: 'Save', exact: true }).click();
		await page.getByRole('dialog', { name: 'Edit tile' }).getByRole('button', { name: 'Edit icon' }).click();
		await expect(page.getByRole('combobox', { name: /^Icon name/ })).toHaveValue('mdi:server-minus-outline');
	});

	test('Enter accepts, Escape closes the list but not the dialog', async ({ page, context }) => {
		const field = await seedAndOpenIconEditor(page, context);
		await field.focus();
		await page.keyboard.press('ControlOrMeta+a');
		await page.keyboard.type('mdi:serv');
		const list = page.getByRole('listbox', { name: 'Icon suggestions' });
		await expect(list.getByRole('option').first()).toHaveAttribute('data-icon', 'mdi:server');
		await page.keyboard.press('Escape');
		await expect(list).toHaveCount(0);
		await expect(page.getByRole('dialog', { name: 'Edit icon' })).toBeVisible();
		await expect(field).toHaveValue('mdi:serv');
		// ArrowDown reopens; Enter accepts the top suggestion.
		await page.keyboard.press('ArrowDown');
		await expect(list).toBeVisible();
		await page.keyboard.press('Enter');
		await expect(field).toHaveValue('mdi:server');
		await expect(list).toHaveCount(0);
		await expect(page.getByRole('dialog', { name: 'Edit icon' })).toBeVisible();
		await expect(page.getByRole('dialog', { name: 'Edit tile' })).toBeVisible();
		// A second Escape with the list closed closes the Edit icon dialog as before.
		await page.keyboard.press('Escape');
		await expect(page.getByRole('dialog', { name: 'Edit icon' })).toHaveCount(0);
	});

	test('says so when no names match', async ({ page, context }) => {
		const field = await seedAndOpenIconEditor(page, context);
		await field.focus();
		await page.keyboard.press('ControlOrMeta+a');
		await page.keyboard.type('mdi:zzqqxx');
		await expect(page.locator('#icon-suggest-status')).toContainText('No matching icons');
		await expect(page.getByRole('listbox', { name: 'Icon suggestions' })).toHaveCount(0);
		// Tab is not swallowed when there is nothing to accept.
		await page.keyboard.press('Tab');
		await expect(field).toHaveValue('mdi:zzqqxx');
		await expect(field).not.toBeFocused();
	});

	// Task 115: what is DRAWN follows the theme (ICON_VARIANTS "proxmox": the -light file on a dark
	// backdrop, the base file on a light one); what is STORED is always the base name.
	for (const [theme, file] of [['dark', 'proxmox-light'], ['light', 'proxmox']] as const) {
		test(`suggests imported dashboard-icons; accepting one sets the picture (${theme} theme: ${file}.svg drawn, proxmox.svg stored)`, async ({ page, context }) => {
			await page.addInitScript((t) => localStorage.setItem('hops_theme', t), theme);
			const field = await seedAndOpenIconEditor(page, context);
			await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
			const drawn = new RegExp(`^/api/icons/dashboard/${file}\\.svg\\?v=[0-9a-f]{10}$`);
			await field.focus();
			await page.keyboard.press('ControlOrMeta+a');
			await page.keyboard.type('proxmo');
			const options = page.getByRole('listbox', { name: 'Icon suggestions' }).getByRole('option');
			// The one icon search's first result, tagged with its set (as Settings › Icons and the picker).
			await expect(options.first()).toContainText(/proxmox/i);
			await expect(options.first()).toContainText('Dashboard Icons');
			await expect(options.first().locator('img')).toHaveAttribute('src', drawn);
			await page.keyboard.press('Enter');
			const dialog = page.getByRole('dialog', { name: 'Edit icon' });
			await expect(dialog.locator('img.custom-icon-preview')).toHaveAttribute('src', drawn);
			// Kept: Edit icon's Save, the tile's Save, then the dashboard's Save. The saved tile names the base file.
			await dialog.getByRole('button', { name: 'Save' }).click();
			await expect(dialog).toHaveCount(0);
			const tileDlg = page.getByRole('dialog', { name: 'Edit tile' });
			await tileDlg.getByRole('button', { name: 'Save' }).click();
			await expect(tileDlg).toHaveCount(0);
			const saved = page.waitForResponse((r) => r.request().method() === 'PUT' && new URL(r.url()).pathname === `/api/dashboards/${made}`);
			await page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: 'Save' }).click();
			expect((await saved).ok()).toBe(true);
			const tile = (await readDashboard(page, made)).tabs[0].items.find((n) => n.id === madeTile);
			expect(tile, 'the saved tile').toBeTruthy();
			// The saved tile points at the built-in by its key (the wire form): its file is drawn from it.
			expect(tile!.icon).toBe('app:proxmox');
		});
	}

	test("a failure to read the icon list is said in the type-ahead, never shown as no matching icons", async ({ page, context }) => {
		// The type-ahead reads the one icon list (GET /api/icons?q=…, R3.4); /api/icons/packaged is gone (R3.4 review N1).
		await page.route(/\/api\/icons\?.*\bq=/, (route) => route.fulfill({ status: 500, contentType: 'application/json', body: '{"error":"the list is unreadable"}' }));
		const field = await seedAndOpenIconEditor(page, context);
		await field.focus();
		await page.keyboard.press('ControlOrMeta+a');
		await page.keyboard.type('mdi:serv');
		const status = page.locator('#icon-suggest-status');
		await expect(status).toContainText("Couldn't look up the icons: the list is unreadable");
		await expect(status).not.toContainText('No matching icons.');
		await expect(page.getByRole('listbox', { name: 'Icon suggestions' }).getByRole('option')).toHaveCount(0);
	});
});
