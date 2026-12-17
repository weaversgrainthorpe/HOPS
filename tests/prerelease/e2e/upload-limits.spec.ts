import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, setSetting, settingNow, putSettingBack, seedDashboard, type SettingWas } from '../helpers';
import type { Item as WireItem } from '../../../frontend/src/lib/generated/wire';

// The upload limits read plainly,
// in MB, with no "min"; a value under 1 MB (or empty/invalid) is refused and not saved; and an upload over a limit
// is refused with a message naming the limit and the file's size. In a REAL browser and server. (A limit an older
// HOPS saved above today's ceiling is lowered by the upgrade, which lists it: the upgrade proof's "a 3.1.0 limit
// above today's ceiling is lowered by the upgrade, which lists it" checks it, upgrade/upgrade.spec.ts.)

const MB = 1048576;
const KEYS = {
	import: 'upload.max_bytes_import',
	background: 'upload.max_bytes_background',
	icon: 'upload.max_bytes_icon'
};

async function storedValue(page: Page, key: string): Promise<string> {
	const list = await (await page.request.get('/api/settings')).json();
	return String(list.settings.find((s: { key: string }) => s.key === key).value);
}

async function rowFor(page: Page, label: string) {
	const input = page.getByLabel(label, { exact: true });
	await expect(input).toBeVisible();
	return { input, row: page.locator('.row').filter({ has: input }) };
}

test.describe('upload limits in the settings page', () => {
	// What a test saves on the page is put back exactly as it was afterwards (nothing saved stays nothing saved).
	let importWas: SettingWas | null = null;
	test.beforeEach(async ({ page }) => {
		importWas = await settingNow(page, KEYS.import);
	});
	test.afterEach(async ({ page }) => {
		if (importWas) await putSettingBack(page, importWas);
		importWas = null;
	});

	test('each limit is labelled plainly and shown in MB, with no "min"', async ({ page }) => {
		await page.goto('/settings/global');
		await expect(page.getByRole('heading', { name: 'Uploads', level: 3 })).toBeVisible();
		const cases: [string, string, string][] = [
			['Largest import file', '50', '200 MB'],
			['Largest background', '25', '100 MB'],
			['Largest icon', '2', '10 MB']
		];
		for (const [label, value, ceiling] of cases) {
			const { input, row } = await rowFor(page, label);
			await expect(input).toHaveValue(value);
			await expect(row).toContainText('MB');
			// Nothing is saved for it yet: the tag beside the name says the default, and the small print the range.
			await expect(row.locator('.label-text .badge')).toHaveText(`Default (${value} MB)`);
			await expect(row.locator('.meta')).toHaveText(`Can be set from 1 MB to ${ceiling}`);
			await expect(row).not.toContainText(/\bmin\b/i);
			await expect(row).not.toContainText(String(Number(value) * MB));
		}
	});

	test('a value under 1 MB, empty or invalid is refused with a message and not saved; a good one saves in bytes', async ({ page }) => {
		await page.goto('/settings/global');
		const { input, row } = await rowFor(page, 'Largest import file');
		const before = await storedValue(page, KEYS.import);
		for (const bad of ['0.5', '', 'abc']) {
			await input.fill(bad);
			await row.getByRole('button', { name: 'Save', exact: true }).click();
			await expect(row.locator('.field-error')).toHaveText('Must be at least 1 MB');
			expect(await storedValue(page, KEYS.import), `"${bad}" must not be saved`).toBe(before);
		}
		await input.fill('75');
		await row.getByRole('button', { name: 'Save', exact: true }).click();
		await expect(row.locator('.field-error')).toHaveCount(0);
		await expect.poll(() => storedValue(page, KEYS.import)).toBe(String(75 * MB));
		// Back to the default through the UI.
		await row.getByRole('button', { name: 'Reset to default' }).click();
		await expect(input).toHaveValue('50');
		await row.getByRole('button', { name: 'Save', exact: true }).click();
		await expect.poll(() => storedValue(page, KEYS.import)).toBe(String(50 * MB));
	});

	test('leaving with an edited row asks Save / Discard / Stay; Save saves it and goes on', async ({ page }) => {
		await page.goto('/settings/global');
		const { input } = await rowFor(page, 'Largest import file');
		const before = await storedValue(page, KEYS.import);
		await input.fill('80');
		const dashboards = page.getByRole('link', { name: 'Dashboards', exact: true }).first();
		await dashboards.click();
		const ask = page.getByRole('dialog', { name: 'Unsaved changes' });
		await expect(ask).toBeVisible();
		// Stay keeps the edit and the page.
		await ask.getByRole('button', { name: 'Stay' }).click();
		await expect(page).toHaveURL(/\/settings\/global/);
		await expect(input).toHaveValue('80');
		// Save saves it (the page's own Save), then opens Dashboards.
		await dashboards.click();
		await ask.getByRole('button', { name: 'Save' }).click();
		await expect(page).toHaveURL(/\/settings\/dashboards/);
		await expect.poll(() => storedValue(page, KEYS.import)).toBe(String(80 * MB));
		// Back to what it was, through the UI; then Discard leaves an edit unsaved.
		await page.goto('/settings/global');
		const again = await rowFor(page, 'Largest import file');
		await again.input.fill(String(Number(before) / MB));
		await again.row.getByRole('button', { name: 'Save', exact: true }).click();
		await expect.poll(() => storedValue(page, KEYS.import)).toBe(before);
		await again.input.fill('90');
		await page.getByRole('link', { name: 'Dashboards', exact: true }).first().click();
		await page.getByRole('dialog', { name: 'Unsaved changes' }).getByRole('button', { name: 'Discard' }).click();
		await expect(page).toHaveURL(/\/settings\/dashboards/);
		expect(await storedValue(page, KEYS.import)).toBe(before);
	});
});

test.describe('oversize uploads are refused with a message naming the limit and the size', () => {
	const restore: SettingWas[] = [];
	let made: string | null = null;

	test.afterEach(async ({ page, context }) => {
		while (restore.length) await putSettingBack(page, restore.pop()!);
		if (made) {
			const id = made;
			made = null;
			const cfg = await (await page.request.get('/api/config')).json();
			const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
			const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
				headers: { 'X-CSRF-Token': await getCsrfToken(context) }
			});
			expect(r.ok(), `cleanup: delete ${id}`).toBeTruthy();
		}
	});

	async function limitTo1MB(page: Page, key: string) {
		restore.push(await setSetting(page, key, String(MB)));
	}

	const big = (name: string, mimeType: string) => ({ name, mimeType, buffer: Buffer.alloc(Math.round(1.5 * MB), 0x20) });

	test('the server refuses each oversize upload (413) with the limit and the size', async ({ page, context }) => {
		for (const k of Object.values(KEYS)) await limitTo1MB(page, k);
		const csrf = await getCsrfToken(context);
		const cases: [string, string, string][] = [
			['/api/config/import', 'application/json', 'largest file you can import'],
			['/api/backgrounds', 'image/png', 'largest background image'],
			['/api/icons/upload', 'image/png', 'largest icon file']
		];
		for (const [url, mime, phrase] of cases) {
			const r = await page.request.post(url, { headers: { 'X-CSRF-Token': csrf }, multipart: { file: big('big.dat', mime) } });
			expect(r.status(), url).toBe(413);
			const msg = (await r.json()).error as string;
			expect(msg).toContain('1.5 MB');
			expect(msg).toContain('is 1 MB');
			expect(msg).toContain(phrase);
		}
	});

	test('Import: an oversize file is refused in the dialog, naming the limit and the size', async ({ page }) => {
		await limitTo1MB(page, KEYS.import);
		await page.goto('/settings/dashboards');
		await page.getByRole('button', { name: 'Import' }).click();
		await page.locator('input[type="file"][accept=".json,.yml,.yaml,.sqlite"]').setInputFiles(big('huge.json', 'application/json'));
		await expect(page.getByText(/This file is 1\.5 MB, but the largest file you can import is 1 MB/)).toBeVisible();
	});

	/** Seed one dashboard through seedDashboard, the wire form (3.1's 24-column cells doubled). */
	async function seedDash(page: Page, context: BrowserContext) {
		const p = `m5ul${Date.now().toString(36)}`;
		const id = (s: string) => `${p}-${s}`;
		const kid = (key: string, name: string): WireItem => ({
			id: id(key), kind: 'link', name, icon: 'mdi:lan', size: 'medium',
			link: { url: `https://${name.toLowerCase()}.example.lan/`, openMode: 'newtab', statusCheck: false }
		});
		const d = await seedDashboard(page, context, `Upload limits ${p}`, `/${p}`, [{ id: id('tab'), name: 'Main', stopsStatusChecks: false, items: [
			{ ...kid('anchor', 'Anchor'), placement: { x: 0, y: 0 } },
			{ id: id('f'), kind: 'folder', name: 'Folder f', size: 'medium', placement: { x: 0, y: 4, w: 16, h: 12 },
				folder: { open: true, shape: 'rounded', showTitle: true, stopsStatusChecks: false, contentSize: 'medium', items: [kid('ft', 'Inner')] } }
		] }]);
		made = d.id;
		await page.goto(`/${p}`);
		await expect(page.locator(`[data-node-id="${id('anchor')}"]`)).toBeVisible();
		await page.locator('[aria-label="Enter edit mode"]').click();
		await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
		return id;
	}

	test('Background upload: an oversize image is refused in the picker, naming the limit and the size', async ({ page, context }) => {
		await limitTo1MB(page, KEYS.background);
		const id = await seedDash(page, context);
		// On the name, right of the folder's tick box (which sits in its top-left corner, where a
		// double-click would tick and untick it instead).
		await page.locator(`[data-node-id="${id('f')}"]`).dblclick({ position: { x: 60, y: 20 } });
		const dlg = page.getByRole('dialog', { name: 'Edit folder' });
		await expect(dlg).toBeVisible();
		// A double-click on the folder's name area edits it: it stays open (fix round 1 of batch F).
		await page.waitForTimeout(400);
		await expect(page.locator(`[data-node-id="${id('f')}"]`)).toHaveClass(/\bopen\b/);
		await dlg.getByRole('button', { name: /^Background/ }).click();
		const picker = page.getByRole('dialog', { name: 'Folder background' });
		await picker.getByRole('radio', { name: 'Its own background' }).check();
		await picker.getByRole('button', { name: /^Image$/ }).click();
		await picker.getByLabel('Choose backgrounds to upload').setInputFiles(big('huge.png', 'image/png'));
		await expect(picker.getByRole('alert')).toContainText(/This file is 1\.5 MB, but the largest background image allowed is 1 MB/);
	});

	test('Icon upload: an oversize icon is refused in the tile editor, naming the limit and the size', async ({ page, context }) => {
		await limitTo1MB(page, KEYS.icon);
		const id = await seedDash(page, context);
		await page.locator(`[data-node-id="${id('anchor')}"]`).dblclick();
		const dlg = page.getByRole('dialog', { name: 'Edit tile' });
		await expect(dlg).toBeVisible();
		await dlg.getByRole('button', { name: 'Edit icon' }).click();
		await page.getByLabel('Upload custom icon image').setInputFiles(big('huge.png', 'image/png'));
		await expect(page.locator('.error-text')).toContainText(/This file is 1\.5 MB, but the largest icon file allowed is 1 MB/);
	});
});
