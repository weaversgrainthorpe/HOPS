import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, seedDashboard } from '../helpers';
import type { Item as WireItem } from '../../../frontend/src/lib/generated/wire';
import { refuseOutsideHops } from './outsideHops';

// Every uploaded icon is in the library (Batch I, 2026-11-08), in a REAL browser and server at
// 1280 px: an icon uploaded from a tile's editor is in Settings › Icons and the picker's
// "Your icons", and the tile editor names it. (An icon file HOPS 3.1 left with no library entry is
// added to Uploads by the upgrade: the upgrade proof's "3.1.0 icon files without a library entry are
// added to Uploads on the upgrade" checks it, upgrade/upgrade.spec.ts.) Synthetic images only.

const PNG = Buffer.from(
	'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==',
	'base64'
);
const tag = () => Date.now().toString(36) + Math.random().toString(36).slice(2, 5);
// The one list (owner 2026-11-29: no Yours/Built-in sections).
const grid = (page: Page) => page.getByRole('list', { name: 'Icons' });
// An icon's group (Task 46: the tiles that use it are listed inside it, so only the top-level items).
const card = (page: Page, name: string) => grid(page).locator(':scope > li').filter({ has: page.getByRole('button', { name, exact: true }) });

/** A one-tile dashboard seeded through seedDashboard (the wire form; the tile placed by its corner). */
async function seedTileDash(page: Page, context: BrowserContext, p: string, tile: Partial<WireItem> & { name: string }) {
	const d = await seedDashboard(page, context, `Icons lib ${p}`, `/${p}`, [{ id: `${p}-tab`, name: 'Main', stopsStatusChecks: false, items: [
		{ id: `${p}-t1`, kind: 'link', size: 'small', placement: { x: 0, y: 0 }, link: { url: 'https://synthetic.example.lan/', openMode: 'newtab', statusCheck: false }, ...tile }
	] }]);
	return { id: d.id, path: d.path };
}

test.describe('uploaded icons are in the library', () => {
	test.use({ viewport: { width: 1280, height: 900 } });
	const madeDashes: string[] = [];
	const madeIcons: string[] = [];

	test.afterEach(async ({ page, context }) => {
		const headers = { 'X-CSRF-Token': await getCsrfToken(context) };
		for (const id of madeDashes.splice(0)) {
			const cfg = await (await page.request.get('/api/config')).json();
			const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
			const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, { headers });
			expect(r.ok(), `cleanup ${id}: ${r.status()}`).toBeTruthy();
		}
		// By pointer (yours:<id>); ?clear=1 deletes one still used (the one list's Delete anyway).
		for (const ref of madeIcons.splice(0)) {
			const r = await page.request.delete(`/api/icons/${encodeURIComponent(ref)}?clear=1`, { headers });
			expect([200, 404], `cleanup icon ${ref}`).toContain(r.status());
		}
	});

	test("an icon uploaded from a tile's editor is in Settings › Icons and the picker's list", async ({ page, context }) => {
		const p = `il${tag()}`;
		const tileName = `Tile ${p}`;
		const fileStem = `logo-${p}`;
		const dash = await seedTileDash(page, context, p, { name: tileName, icon: 'mdi:server' });
		madeDashes.push(dash.id);

		await page.goto(dash.path);
		await page.locator('[aria-label="Enter edit mode"]').click();
		await page.locator(`[data-node-id="${p}-t1"]`).dblclick();
		const dlg = page.getByRole('dialog', { name: 'Edit tile' });
		await dlg.getByRole('button', { name: /Edit icon/ }).click();
		const iconDlg = page.getByRole('dialog', { name: 'Edit icon' });
		await iconDlg.getByLabel('Upload custom icon image').setInputFiles({ name: `${fileStem}.png`, mimeType: 'image/png', buffer: PNG });
		// Named after the file, without its extension (the same rule everywhere: nameFromFile and the server).
		const iconName = fileStem;
		// One of yours is "Your icon: <name>" (the one list: no separate Uploaded section).
		await expect(iconDlg.getByTestId('icon-edit-image-label')).toHaveText(`Your icon: ${iconName}`);
		// The one list's answer (Source Yours, searched by its name).
		const all = await (await page.request.get(`/api/icons?source=yours&q=${encodeURIComponent(iconName)}`)).json();
		const made = all.rows.find((i: { name: string }) => i.name === iconName);
		expect(made, 'the upload is a library icon').toBeTruthy();
		madeIcons.push(made.entry.ref);
		expect(made.categoryName).toBe('Uploads');

		// The tile editor's summary names it (never "Custom uploaded icon"), once the icon dialog is saved.
		await iconDlg.getByRole('button', { name: 'Save', exact: true }).click();
		await expect(dlg.getByTestId('icon-summary-text')).toHaveText(`Your icon: ${iconName}`);

		// The picker lists it.
		await dlg.getByRole('button', { name: /Edit icon/ }).click();
		await iconDlg.getByRole('button', { name: /Browse/ }).click();
		const picker = page.getByRole('dialog', { name: 'Choose an icon' });
		// The picker is Settings › Icons' own list: it lists it, with Choose.
		await picker.getByRole('searchbox', { name: 'Search' }).fill(iconName);
		await expect(picker.getByRole('list', { name: 'Icons' }).getByRole('button', { name: `Choose ${iconName}` })).toHaveCount(1);
		await picker.locator('.modal-header .close-btn').click();
		await iconDlg.locator('.modal-header .close-btn').click();
		await dlg.getByRole('button', { name: 'Save', exact: true }).click();
		await expect(dlg).toHaveCount(0);
		// The dashboard is saved from the editing toolbar.
		await page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: /Save/ }).click();
		await expect.poll(async () => {
			const c = await (await page.request.get('/api/config')).json();
			return JSON.stringify(c.dashboards.find((d: { id: string }) => d.id === dash.id));
		}).toContain(`"${made.entry.ref}"`);

		// Settings › Icons lists it, used by the tile.
		await page.goto('/settings/icons');
		await page.getByRole('searchbox', { name: 'Search' }).fill(iconName);
		await expect(card(page, iconName)).toBeVisible();
		await expect(card(page, iconName)).toContainText('Uploads');
		await expect(card(page, iconName).locator('[data-used]')).toHaveText('used by 1 tile');
	});

	// Task 68b: the picker searches what Settings › Icons searches (Material Design and Simple Icons
	// too), and choosing an icon stores its Iconify name on the tile, as typing it in the icon editor
	// does. Task 171: an icon not in the page is sent by HOPS and carries no "Online only" mark; every
	// address outside HOPS is refused, and none is asked for.
	test('the picker finds mdi:test-tube by "test-tube", drawn with no internet, and choosing it sets the tile\'s icon', async ({ page, context }, testInfo) => {
		const outside = await refuseOutsideHops(context, String(testInfo.project.use.baseURL));
		const p = `it${tag()}`;
		const dash = await seedTileDash(page, context, p, { name: `Tube ${p}`, icon: 'mdi:server' });
		madeDashes.push(dash.id);

		await page.goto(dash.path);
		await page.locator('[aria-label="Enter edit mode"]').click();
		await page.locator(`[data-node-id="${p}-t1"]`).dblclick();
		const dlg = page.getByRole('dialog', { name: 'Edit tile' });
		await dlg.getByRole('button', { name: /Edit icon/ }).click();
		const iconDlg = page.getByRole('dialog', { name: 'Edit icon' });
		await iconDlg.getByRole('button', { name: /Browse/ }).click();
		const picker = page.getByRole('dialog', { name: 'Choose an icon' });
		await picker.getByRole('searchbox', { name: 'Search' }).fill('test-tube');
		// One list (owner 2026-11-29): each row is marked Built-in, naming its set (R3.4 fifth-builder ruling c), or
		// with its origin; a built-in's ref is its name.
		const row = picker.locator('[data-picture-ref="mdi:test-tube"]');
		await expect(row).toBeVisible({ timeout: 15_000 });
		await expect(row.locator('[data-source-tag]')).toHaveText(['Built-in · Material Design']);
		await expect(picker.locator('[data-online-tip]')).toHaveCount(0);
		await expect(row.locator('[data-preview="ready"] svg')).toBeVisible({ timeout: 15_000 });
		// Settings › Icons finds the same icons for the same search, in the same order.
		const pickerKeys = await picker.locator('[data-picture-ref]').evaluateAll((els) => els.map((e) => e.getAttribute('data-picture-ref')));
		// A built-in row is named by its icon's name ("Test Tube"); its ref is the set name it saves.
		await row.getByRole('button', { name: 'Choose Test Tube', exact: true }).click();
		await expect(picker).toHaveCount(0);
		await iconDlg.getByRole('button', { name: 'Save', exact: true }).click();
		await expect(dlg.getByTestId('icon-summary-text')).toHaveText('Built-in icon: test tube');
		await dlg.getByRole('button', { name: 'Save', exact: true }).click();
		await expect(dlg).toHaveCount(0);
		await page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: /Save/ }).click();
		await expect.poll(async () => {
			const c = await (await page.request.get('/api/config')).json();
			return JSON.stringify(c.dashboards.find((d: { id: string }) => d.id === dash.id));
		}).toContain('"icon":"mdi:test-tube"');

		await page.goto('/settings/icons');
		await page.getByRole('searchbox', { name: 'Search' }).fill('test-tube');
		const builtIn = page.getByRole('list', { name: 'Icons' });
		await expect(builtIn.locator('[data-picture-ref="mdi:test-tube"]')).toBeVisible({ timeout: 15_000 });
		const pageKeys = await builtIn.locator('[data-picture-ref]').evaluateAll((els) => els.map((e) => e.getAttribute('data-picture-ref')));
		expect(pageKeys).toEqual(pickerKeys);
		expect(outside, `requests left HOPS: ${outside.join(', ')}`).toEqual([]);
	});
});
