import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, readDashboard, seedDashboard } from '../helpers';
import type { Item as WireItem, Tab as WireTab } from '../../../frontend/src/lib/generated/wire';

// Task 115: a built-in icon that comes in a light and a dark version is drawn in the one that shows up
// against what is behind it: a tile's colour (changed in Edit tile, it switches at once), and the
// theme in a picker. The stored icon name never changes. Synthetic data, real browser and server.

const D = '/api/icons/dashboard/';
let seq = 0;
const made: string[] = [];

/** Seed one Medium link tile (the wire form, through seedDashboard), with `tile`'s fields over the defaults. */
async function importDash(page: Page, context: BrowserContext, tile: Partial<WireItem>) {
	const p = `iv${Date.now().toString(36)}${(seq++).toString(36)}`;
	const tabs: WireTab[] = [{ stopsStatusChecks: false, id: `${p}-tab`, name: 'Main', items: [
		{ id: `${p}-t1`, kind: 'link', name: 'Git', placement: { x: 0, y: 0 }, link: { statusCheck: false, url: 'https://git.example.lan/', openMode: 'newtab' }, ...tile }
	] }];
	const d = await seedDashboard(page, context, `Icon versions ${p}`, `/${p}`, tabs);
	made.push(d.id);
	return { path: d.path, tileId: `${p}-t1`, dashId: d.id };
}

test.afterEach(async ({ page, context }) => {
	while (made.length) {
		const id = made.pop()!;
		const cfg = await (await page.request.get('/api/config')).json();
		const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
		const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
			headers: { 'X-CSRF-Token': await getCsrfToken(context) }
		});
		expect(r.ok(), `cleanup: delete dashboard ${id}: ${r.status()}`).toBeTruthy();
	}
});

/** The drawn file of an <img>, without the ?v= version. */
const fileOf = async (img: ReturnType<Page['locator']>) => ((await img.getAttribute('src')) ?? '').replace(/\?.*$/, '');

test.describe('built-in icons use their light or dark version', () => {
	test.use({ viewport: { width: 1280, height: 900 } });
	test.beforeEach(async ({ page }) => {
		await page.addInitScript(() => localStorage.setItem('hops_theme', 'dark'));
	});

	test('a dark tile draws github-light; changing it to a light colour draws github; the stored name stays', async ({ page, context }) => {
		const f = await importDash(page, context, { color: '#000000', icon: 'app:github' });
		await page.goto(f.path);
		const img = page.locator(`.tab-canvas [data-node-id="${f.tileId}"] .icon-backing img`);
		await expect(img).toBeVisible();
		await expect.poll(() => fileOf(img)).toBe(`${D}github-light.svg`);
		// The picture really loads (the file exists and is served).
		await expect.poll(() => img.evaluate((el: HTMLImageElement) => el.complete && el.naturalWidth > 0)).toBe(true);

		await page.locator('[aria-label="Enter edit mode"]').click();
		await page.locator(`[data-node-id="${f.tileId}"]`).dblclick();
		const dlg = page.getByRole('dialog', { name: 'Edit tile' });
		await dlg.getByRole('group', { name: 'Colour' }).getByRole('button', { name: 'White', exact: true }).click();
		await dlg.getByRole('button', { name: 'Save', exact: true }).click();
		await expect(dlg).toHaveCount(0);
		await expect.poll(() => fileOf(img)).toBe(`${D}github.svg`);

		await page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: /Save/ }).click();
		await expect.poll(async () => {
			const t = (await readDashboard(page, f.dashId)).tabs[0].items[0];
			return `${t.color} ${t.icon}`;
		}).toBe('#ffffff app:github'); // the stored pointer never changes; only the drawn version does
	});

	test('the other version can\'t be loaded (as offline, not kept): the chosen icon shows, never a broken picture', async ({ page, context }) => {
		const f = await importDash(page, context, { color: '#000000', icon: 'app:github' });
		await page.route(/\/api\/icons\/dashboard\/github-light\.svg/, (r) => r.abort());
		await page.goto(f.path);
		const img = page.locator(`.tab-canvas [data-node-id="${f.tileId}"] .icon-backing img`);
		await expect.poll(() => fileOf(img)).toBe(`${D}github.svg`);
		await expect.poll(() => img.evaluate((el: HTMLImageElement) => el.complete && el.naturalWidth > 0)).toBe(true);
	});

	test('the dark theme: pigallery2 shows its white version in the icon picker and in Settings › Icons', async ({ page, context }) => {
		const f = await importDash(page, context, { icon: 'mdi:server' });
		await page.goto(f.path);
		await page.locator('[aria-label="Enter edit mode"]').click();
		await page.locator(`[data-node-id="${f.tileId}"]`).dblclick();
		const dlg = page.getByRole('dialog', { name: 'Edit tile' });
		await dlg.getByRole('button', { name: /Edit icon/ }).click();
		const iconDlg = page.getByRole('dialog', { name: 'Edit icon' });
		await iconDlg.getByRole('button', { name: /Browse/ }).click();
		const picker = page.getByRole('dialog', { name: 'Choose an icon' });
		await picker.getByRole('searchbox', { name: 'Search' }).fill('pigallery2');
		// The one list (rework 3.4): a row by its pointer, its picture in the row's head.
		const row = (scope: ReturnType<Page['locator']>, ref: string) => scope.getByRole('list', { name: 'Icons', exact: true }).locator(`:scope > li[data-picture-ref="${ref}"]`);
		const base = row(picker, 'app:pigallery2').locator('.head img');
		await expect(base).toBeVisible({ timeout: 15_000 });
		// Every file is still listed; each preview is drawn in the version that suits the picker's dark background.
		await expect(row(picker, 'app:pigallery2-dark')).toBeVisible();
		expect(await fileOf(base)).toBe(`${D}pigallery2-dark.svg`);

		await page.goto('/settings/icons');
		await page.getByRole('searchbox', { name: 'Search', exact: true }).fill('pigallery2');
		const card = row(page.locator('body'), 'app:pigallery2').locator('.head img');
		await expect(card).toBeVisible({ timeout: 15_000 });
		expect(await fileOf(card)).toBe(`${D}pigallery2-dark.svg`);
	});
});
