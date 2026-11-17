import { test, expect, type Page, type BrowserContext, type Browser } from './fixtures';
import { spawn, type ChildProcess } from 'node:child_process';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';
import { getCsrfToken, closeContext } from '../helpers';
import { hopsCommand } from '../hops-bin';
import { ADMIN_USERNAME, ADMIN_INITIAL_PASSWORD, ADMIN_TEST_PASSWORD } from '../constants';

// Every uploaded icon is in the library (Batch I, 2026-11-08), in a REAL browser and server at
// 1280 px: an icon uploaded from a tile's editor is in Settings › Icons and the picker's
// "Your icons", and the tile editor names it; an icon file with no library entry (as HOPS 3.1 and
// earlier left them) is added at start, named after the tile that uses it, with "where used".
// Synthetic images only.

const PNG = Buffer.from(
	'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==',
	'base64'
);
const tag = () => Date.now().toString(36) + Math.random().toString(36).slice(2, 5);
const grid = (page: Page) => page.getByRole('list', { name: 'Your icons' });
// An icon's group (Task 46: the tiles that use it are listed inside it, so only the top-level items).
const card = (page: Page, name: string) => grid(page).locator(':scope > li').filter({ has: page.getByRole('button', { name, exact: true }) });

function dashDoc(p: string, layoutVersion: number, tile: Record<string, unknown>) {
	const dash = {
		id: `${p}-dash`, name: `Icons lib ${p}`, order: 0, path: `/${p}`, revision: 1,
		settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
		tabs: [{ id: `${p}-tab`, name: 'Main', order: 0, root: { columns: 48, children: [
			{ id: `${p}-t1`, kind: 'tile', type: 'link', url: 'https://synthetic.example.lan/', openMode: 'newtab', size: 'small', order: 0,
				placement: { x: 0, y: 0, w: 2, h: 2 }, ...tile }
		] } }]
	};
	return { dash, doc: { format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard', config: { layoutVersion, dashboards: [dash] } } };
}

async function importDoc(page: Page, context: BrowserContext, doc: unknown) {
	const r = await page.request.post('/api/config/import', {
		headers: { 'X-CSRF-Token': await getCsrfToken(context) },
		multipart: { file: { name: 'icons.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
	});
	expect(r.status(), await r.text()).toBe(200);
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
		for (const id of madeIcons.splice(0)) {
			const r = await page.request.delete(`/api/icons/${id}?force=1`, { headers });
			expect([200, 404], `cleanup icon ${id}`).toContain(r.status());
		}
	});

	test("an icon uploaded from a tile's editor is in Settings › Icons and the picker's Your icons", async ({ page, context }) => {
		const p = `il${tag()}`;
		const tileName = `Tile ${p}`;
		const fileStem = `logo-${p}`;
		const cfg = await (await page.request.get('/api/config')).json();
		const { dash, doc } = dashDoc(p, cfg.layoutVersion, { name: tileName, icon: 'mdi:server' });
		await importDoc(page, context, doc);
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
		await expect(iconDlg.getByTestId('icon-edit-image-label')).toHaveText(`Uploaded icon: ${iconName}`);
		const all = await (await page.request.get('/api/icons')).json();
		const made = all.find((i: { name: string }) => i.name === iconName);
		expect(made, 'the upload is a library icon').toBeTruthy();
		madeIcons.push(made.id);
		expect(made.categoryId).toBe('uploads');

		// The tile editor's summary names it (never "Custom uploaded icon").
		await iconDlg.locator('button[data-action="close"]').click();
		await expect(dlg.getByTestId('icon-summary-text')).toHaveText(`Uploaded icon: ${iconName}`);

		// The picker's Your icons lists it.
		await dlg.getByRole('button', { name: /Edit icon/ }).click();
		await iconDlg.getByRole('button', { name: /Browse/ }).click();
		const picker = page.getByRole('dialog', { name: 'Choose an icon' });
		await picker.getByRole('button', { name: /Your icons/ }).click();
		await expect(picker.locator('.icon-card').filter({ hasText: iconName })).toHaveCount(1);
		await picker.getByRole('button', { name: 'Close icon picker' }).click();
		await iconDlg.locator('button[data-action="close"]').click();
		await dlg.getByRole('button', { name: 'Save', exact: true }).click();
		await expect(dlg).toHaveCount(0);
		// The dashboard is saved from the editing toolbar.
		await page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: /Save/ }).click();
		await expect.poll(async () => {
			const c = await (await page.request.get('/api/config')).json();
			return JSON.stringify(c.dashboards.find((d: { id: string }) => d.id === dash.id));
		}).toContain(made.imageUrl);

		// Settings › Icons lists it, used by the tile.
		await page.goto('/settings/icons');
		await expect(card(page, iconName)).toBeVisible();
		await expect(card(page, iconName)).toContainText('Uploads');
		await expect(card(page, iconName).locator('[data-used]')).toHaveText('used by 1 tile');
	});
});

// The adoption runs at start, so this starts its own HOPS: a tile uses /icons/<hash>.png while
// HOPS is stopped the file is put in place with no library entry (as 3.1 left them), and the next
// start adds it to Uploads, named after the tile, with the tile under "where used".
test.describe('an icon file without a library entry is added at start', () => {
	test.use({ viewport: { width: 1280, height: 900 } });
	const PORT = String(Number(process.env.HOPS_TEST_PORT || '18080') + 14);
	let child: ChildProcess | null = null;
	let dataDir = '';

	async function start() {
		child = spawn(...hopsCommand(dataDir), { stdio: 'ignore' });
		const deadline = Date.now() + 20_000;
		for (;;) {
			try {
				if ((await fetch(`http://localhost:${PORT}/api/health`)).ok) break;
			} catch { /* not up yet */ }
			if (Date.now() > deadline) throw new Error('the adoption-test HOPS did not start');
			await new Promise((r) => setTimeout(r, 200));
		}
	}
	async function stop() {
		const c = child;
		child = null;
		if (!c?.pid) return;
		const gone = new Promise((r) => c.once('exit', r));
		process.kill(c.pid, 'SIGTERM');
		await gone;
	}

	test.beforeAll(async () => {
		dataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'hops-adopt-'));
		// The port HOPS binds is a setting: seed it before the first start.
		const { execFileSync } = await import('node:child_process');
		execFileSync('python3', ['-c', `
import sqlite3, sys
c = sqlite3.connect(sys.argv[1])
c.execute("CREATE TABLE IF NOT EXISTS app_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP)")
c.execute("INSERT OR REPLACE INTO app_settings(key, value) VALUES('server.port', ?)", (sys.argv[2],))
c.commit()
`, path.join(dataDir, 'hops.db'), PORT]);
		await start();
	});

	test.afterAll(async () => {
		await stop();
		if (dataDir) fs.rmSync(dataDir, { recursive: true, force: true });
	});

	async function signIn(browser: Browser) {
		const ctx = await browser.newContext({ baseURL: `http://localhost:${PORT}`, serviceWorkers: 'block', storageState: { cookies: [], origins: [] }, viewport: { width: 1280, height: 900 } });
		const page = await ctx.newPage();
		await page.goto('/settings/icons');
		const dlg = page.getByRole('dialog', { name: 'Sign in' });
		await dlg.getByLabel('Username').fill(ADMIN_USERNAME);
		await dlg.getByLabel('Password', { exact: true }).fill(ADMIN_INITIAL_PASSWORD);
		await dlg.getByLabel('Password', { exact: true }).press('Enter');
		await expect(page.getByRole('heading', { name: 'Set a new password' })).toBeVisible({ timeout: 10_000 });
		await page.fill('input#current-password', ADMIN_INITIAL_PASSWORD);
		await page.fill('input#new-password', ADMIN_TEST_PASSWORD);
		await page.fill('input#confirm-password', ADMIN_TEST_PASSWORD);
		await page.click('button:has-text("Set password")');
		await expect(page.getByRole('heading', { name: 'Set a new password' })).toHaveCount(0, { timeout: 15_000 });
		return { ctx, page };
	}

	test('the file is in Settings › Icons, named after its tile, with the tile under where used', async ({ browser }) => {
		const { ctx, page } = await signIn(browser);
		try {
			const hash = 'a1b2c3d4e5f60718293a4b5c6d7e8f90';
			const p = `ad${tag()}`;
			const tileName = `Orphan tile ${p}`;
			const cfg = await (await page.request.get('/api/config')).json();
			const { dash, doc } = dashDoc(p, cfg.layoutVersion, { name: tileName, iconUrl: `/icons/${hash}.png` });
			await importDoc(page, ctx, doc);
			const before = await (await page.request.get('/api/icons')).json();
			expect(before.filter((i: { imageUrl?: string }) => i.imageUrl === `/icons/${hash}.png`)).toHaveLength(0);

			// Stopped: the file arrives with no library entry, as 3.1 left them.
			await stop();
			fs.mkdirSync(path.join(dataDir, 'icons'), { recursive: true });
			fs.writeFileSync(path.join(dataDir, 'icons', `${hash}.png`), PNG);
			await start();

			await page.goto('/settings/icons');
			await expect(card(page, tileName)).toBeVisible();
			await expect(card(page, tileName)).toContainText('Uploads');
			await expect(card(page, tileName).locator('[data-used]')).toHaveText('used by 1 tile');
			// No notice: it was added.
			await expect(page.locator('.server-notice').filter({ hasText: "couldn't add" })).toHaveCount(0);

			// A second start adds nothing more (idempotent), and the file is still there.
			await stop();
			await start();
			const after = await (await page.request.get('/api/icons')).json();
			expect(after.filter((i: { imageUrl?: string }) => i.imageUrl === `/icons/${hash}.png`)).toHaveLength(1);
			expect(fs.existsSync(path.join(dataDir, 'icons', `${hash}.png`))).toBe(true);
		} finally {
			await closeContext(ctx);
		}
	});
});
