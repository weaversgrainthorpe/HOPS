import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken } from '../helpers';

// Task 115: a built-in icon that comes in a light and a dark version is drawn in the one that shows up
// against what is behind it: a tile's colour (changed in Edit tile, it switches at once), and the
// theme in a picker. The stored icon name never changes. Synthetic data, real browser and server.

const D = '/api/icons/dashboard/';
let seq = 0;
const made: string[] = [];

async function importDash(page: Page, context: BrowserContext, tile: Record<string, unknown>) {
	const p = `iv${Date.now().toString(36)}${(seq++).toString(36)}`;
	const dash = {
		id: `${p}-dash`, name: `Icon versions ${p}`, order: 0, path: `/${p}`, revision: 1,
		settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
		tabs: [{ id: `${p}-tab`, name: 'Main', order: 0, root: { columns: 24, children: [
			{ id: `${p}-t1`, kind: 'tile', type: 'link', name: 'Git', url: 'https://git.example.lan/', openMode: 'newtab', size: 'medium', order: 0,
				placement: { x: 0, y: 0, w: 2, h: 2 }, ...tile }
		] } }]
	};
	const doc = { format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard', config: { layoutVersion: 2, dashboards: [dash] } };
	const r = await page.request.post('/api/config/import', {
		headers: { 'X-CSRF-Token': await getCsrfToken(context) },
		multipart: { file: { name: 'iv.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
	});
	expect(r.status(), await r.text()).toBe(200);
	made.push(dash.id);
	return { path: `/${p}`, tileId: `${p}-t1`, dashId: dash.id };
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
		const f = await importDash(page, context, { color: '#000000', iconUrl: `${D}github.svg` });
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
			const c = await (await page.request.get('/api/config')).json();
			const d = c.dashboards.find((x: { id: string }) => x.id === f.dashId);
			const t = d.tabs[0].root.children[0];
			return `${t.color} ${t.iconUrl}`;
		}).toBe(`#ffffff ${D}github.svg`);
	});

	test('the other version can\'t be loaded (as offline, not kept): the chosen icon shows, never a broken picture', async ({ page, context }) => {
		const f = await importDash(page, context, { color: '#000000', iconUrl: `${D}github.svg` });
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
		const base = picker.locator('[data-key="dashboard:pigallery2"] img');
		await expect(base).toBeVisible({ timeout: 15_000 });
		// Every file is still listed; each preview is drawn in the version that suits the picker's dark background.
		await expect(picker.locator('[data-key="dashboard:pigallery2-dark"]')).toBeVisible();
		expect(await fileOf(base)).toBe(`${D}pigallery2-dark.svg`);

		await page.goto('/settings/icons');
		await page.getByRole('searchbox', { name: 'Search', exact: true }).fill('pigallery2');
		const card = page.getByRole('list', { name: 'Built-in icons' }).locator('[data-key="dashboard:pigallery2"] img');
		await expect(card).toBeVisible({ timeout: 15_000 });
		expect(await fileOf(card)).toBe(`${D}pigallery2-dark.svg`);
	});
});
