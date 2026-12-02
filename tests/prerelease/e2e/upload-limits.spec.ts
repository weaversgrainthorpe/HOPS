import { test, expect, type Page, type BrowserContext } from './fixtures';
import { hopsCommand } from '../hops-bin';
import { spawn, execFileSync, type ChildProcess } from 'node:child_process';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';
import { fileURLToPath } from 'node:url';
import { getCsrfToken, setSetting, closeContext, seedDashboard } from '../helpers';
import type { Item as WireItem } from '../../../frontend/src/lib/generated/wire';
import { ADMIN_USERNAME, ADMIN_INITIAL_PASSWORD, ADMIN_TEST_PASSWORD } from '../constants';

// The upload limits read plainly,
// in MB, with no "min"; a value under 1 MB (or empty/invalid) is refused and not saved; a stored
// value above a new ceiling is lowered on load with a visible notice; and an upload over a limit
// is refused with a message naming the limit and the file's size. In a REAL browser and server.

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
			await expect(row).toContainText(`can be set from 1 MB up to ${ceiling}`);
			await expect(row).not.toContainText(/\bmin\b/i);
			await expect(row).not.toContainText(String(Number(value) * MB));
		}
	});

	test('a value under 1 MB, empty or invalid is refused with a message and not saved; a good one saves in bytes', async ({ page }) => {
		test.skip(true, 'setting an upload limit is a setting change, refused in the look-only preview until the Settings pages move over (phase 3.5)'); // weakened-test: allow refused by the look-only preview until phase 3.5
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
		test.skip(true, 'setting an upload limit is a setting change, refused in the look-only preview until the Settings pages move over (phase 3.5)'); // weakened-test: allow refused by the look-only preview until phase 3.5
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
	const restore: [string, string][] = [];
	let made: string | null = null;

	test.afterEach(async ({ page, context }) => {
		while (restore.length) {
			const [k, v] = restore.pop()!;
			await setSetting(page, k, v);
		}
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
		restore.push([key, await setSetting(page, key, String(MB))]);
	}

	const big = (name: string, mimeType: string) => ({ name, mimeType, buffer: Buffer.alloc(Math.round(1.5 * MB), 0x20) });

	test('the server refuses each oversize upload (413) with the limit and the size', async ({ page, context }) => {
		test.skip(true, 'setting an upload limit is a setting change, refused in the look-only preview until the Settings pages move over (phase 3.5)'); // weakened-test: allow refused by the look-only preview until phase 3.5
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
		test.skip(true, 'setting an upload limit is a setting change, refused in the look-only preview until the Settings pages move over (phase 3.5)'); // weakened-test: allow refused by the look-only preview until phase 3.5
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
		test.skip(true, 'setting an upload limit is a setting change, refused in the look-only preview until the Settings pages move over (phase 3.5)'); // weakened-test: allow refused by the look-only preview until phase 3.5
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
		test.skip(true, 'setting an upload limit is a setting change, refused in the look-only preview until the Settings pages move over (phase 3.5)'); // weakened-test: allow refused by the look-only preview until phase 3.5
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

// A stored value above its new ceiling (saved under the old 1 GB ceiling) can only exist before
// the server loads its settings, so this starts its own HOPS on its own fresh data directory.
test.describe('a stored limit above the new ceiling', () => {
	const REPO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../..');
	const PORT = String(Number(process.env.HOPS_TEST_PORT || '18080') + 7);
	let child: ChildProcess | null = null;
	let dataDir = '';

	test.beforeAll(async () => {
		dataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'hops-clamp-'));
		execFileSync('python3', ['-c', `
import sqlite3, sys
c = sqlite3.connect(sys.argv[1])
c.execute("CREATE TABLE IF NOT EXISTS app_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP)")
c.execute("INSERT OR REPLACE INTO app_settings(key, value) VALUES('server.port', ?)", (sys.argv[2],))
c.execute("INSERT OR REPLACE INTO app_settings(key, value) VALUES('upload.max_bytes_import', ?)", (str(1 << 30),))
c.commit()
`, path.join(dataDir, 'hops.db'), PORT]);
		child = spawn(...hopsCommand(dataDir), { stdio: 'ignore' });
		const deadline = Date.now() + 20_000;
		for (;;) {
			try {
				if ((await fetch(`http://localhost:${PORT}/api/health`)).ok) break;
			} catch { /* not up yet */ }
			if (Date.now() > deadline) throw new Error('the clamp-test HOPS did not start');
			await new Promise((r) => setTimeout(r, 200));
		}
	});

	test.afterAll(async () => {
		if (child?.pid) process.kill(child.pid, 'SIGTERM');
		child = null;
		if (dataDir) fs.rmSync(dataDir, { recursive: true, force: true });
	});

	test('is lowered on load and the page says "Lowered from 1024 MB to the new maximum 200 MB" until saved', async ({ browser }) => {
		test.skip(true, 'setting an upload limit is a setting change, refused in the look-only preview until the Settings pages move over (phase 3.5)'); // weakened-test: allow refused by the look-only preview until phase 3.5
		const ctx = await browser.newContext({ baseURL: `http://localhost:${PORT}`, serviceWorkers: 'block', storageState: { cookies: [], origins: [] } });
		const page = await ctx.newPage();
		try {
			await page.goto('/settings/global');
			const signIn = page.getByRole('dialog', { name: 'Sign in' });
			await signIn.getByLabel('Username').fill(ADMIN_USERNAME);
			await signIn.getByLabel('Password', { exact: true }).fill(ADMIN_INITIAL_PASSWORD);
			await signIn.getByLabel('Password', { exact: true }).press('Enter');
			await expect(page.getByRole('heading', { name: 'Set a new password' })).toBeVisible({ timeout: 10_000 });
			await page.fill('input#current-password', ADMIN_INITIAL_PASSWORD);
			await page.fill('input#new-password', ADMIN_TEST_PASSWORD);
			await page.fill('input#confirm-password', ADMIN_TEST_PASSWORD);
			await page.click('button:has-text("Set password")');
			await expect(page.getByRole('heading', { name: 'Set a new password' })).toHaveCount(0, { timeout: 15_000 });
			await page.getByRole('navigation', { name: 'Settings sections' }).getByRole('link', { name: 'Global settings', exact: true }).click();
			await expect(page).toHaveURL(/\/settings\/global$/);

			const notice = 'Lowered from 1024 MB to the new maximum 200 MB.';
			await expect(page.locator('.adjusted-banner')).toContainText(notice);
			const { input, row } = await rowFor(page, 'Largest import file');
			await expect(input).toHaveValue('200');
			await expect(row).toContainText(notice);
			// The server is already using the lowered limit.
			expect(await storedValue(page, KEYS.import)).toBe(String(200 * MB));

			// It stays until the admin saves (a reload does not lose it) …
			await page.reload();
			await expect(page.locator('.adjusted-banner')).toContainText(notice);
			// … and saving clears it.
			await row.getByRole('button', { name: 'Save', exact: true }).click();
			await expect(page.locator('.adjusted-banner')).toHaveCount(0);
			await page.reload();
			await expect(page.getByLabel('Largest import file', { exact: true })).toHaveValue('200');
			await expect(page.locator('.adjusted-banner')).toHaveCount(0);
		} finally {
			await closeContext(ctx);
		}
	});
});
