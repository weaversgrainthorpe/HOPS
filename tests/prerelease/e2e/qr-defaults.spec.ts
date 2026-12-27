import { test, expect, type Page, type Browser } from './fixtures';
import { hopsCommand } from '../hops-bin';
import { spawn, execFileSync, type ChildProcess } from 'node:child_process';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';
import { fileURLToPath } from 'node:url';
import jsQR from 'jsqr';
import { openSettings, closeContext, seedSettings } from '../helpers';
import { ADMIN_INITIAL_PASSWORD, ADMIN_TEST_PASSWORD } from '../constants';

// A dashboard's QR code has the HOPS
// bunny in its centre, in the modal and in the downloaded SVG, and it still decodes.
// Upload limits still at the old v2.2.1 defaults move to the new defaults at
// startup, said by a line of the upgrade's list, whose notice stays, across restarts, until dismissed.

/** Render an SVG in the browser onto a white canvas and decode it with jsQR (test-only devDependency;
 *  Playwright's Chromium on Linux has no BarcodeDetector). */
async function decodeSvg(page: Page, svg: string, size: number): Promise<string | null> {
	const rgba = await page.evaluate(
		async ({ svg, size }) => {
			const img = new Image();
			// A data: URL (the page's CSP allows data: images, not blob:).
			const url = 'data:image/svg+xml;base64,' + btoa(unescape(encodeURIComponent(svg)));
			await new Promise<void>((res, rej) => {
				img.onload = () => res();
				img.onerror = () => rej(new Error('the SVG did not load as an image'));
				img.src = url;
			});
			const pad = Math.round(size / 8);
			const c = document.createElement('canvas');
			c.width = c.height = size + 2 * pad;
			const ctx = c.getContext('2d')!;
			ctx.fillStyle = '#fff';
			ctx.fillRect(0, 0, c.width, c.height);
			ctx.drawImage(img, pad, pad, size, size);
			URL.revokeObjectURL(url);
			return Array.from(ctx.getImageData(0, 0, c.width, c.height).data);
		},
		{ svg, size }
	);
	const side = Math.sqrt(rgba.length / 4);
	return jsQR(Uint8ClampedArray.from(rgba), side, side)?.data ?? null;
}

test.describe('QR code with the HOPS bunny', () => {
	test('the modal shows the bunny centred, the download has it, and it decodes to the dashboard URL', async ({ page }) => {
		const cfg = await (await page.request.get('/api/config')).json();
		const dash = cfg.dashboards[0];
		expect(dash, 'the test server has a dashboard').toBeTruthy();
		await openSettings(page);
		await page.getByRole('button', { name: `Show QR code for ${dash.name}`, exact: true }).click();
		const dlg = page.getByRole('dialog', { name: 'QR code' });
		// The dashboard name labels the code, so it is large (>= 22px) and full-contrast text.
		const nameEl = dlg.locator('.dashboard-name');
		await expect(nameEl).toHaveText(dash.name);
		expect(parseFloat(await nameEl.evaluate((el) => getComputedStyle(el).fontSize))).toBeGreaterThanOrEqual(22);
		await expect(dlg).toBeVisible();

		// The bunny is drawn, in the centre, no wider than 20% of the code, on its dark blue backing.
		const qr = dlg.locator('.qr-frame > svg');
		const logo = qr.locator('svg[data-qr-logo]');
		const backing = qr.locator('rect[data-qr-backing]');
		await expect(logo).toBeVisible();
		await expect(backing).toBeVisible();
		// Measure once the dialog's opening animation has finished.
		await page.evaluate(() => Promise.all(document.getAnimations().map((a) => a.finished)));
		const q = (await qr.boundingBox())!;
		// The HOPS icon's tile (its blue rounded square) is what shows; the nested <svg>'s own box also
		// counts artwork the tile clips off (it bleeds past the tile for the maskable icon), so measure the tile.
		const l = (await logo.locator(':scope > rect').first().boundingBox())!;
		expect(Math.abs(l.x + l.width / 2 - (q.x + q.width / 2))).toBeLessThan(1);
		expect(Math.abs(l.y + l.height / 2 - (q.y + q.height / 2))).toBeLessThan(1);
		expect(l.width).toBeLessThanOrEqual(q.width * 0.2 + 0.5);
		expect(await backing.evaluate((el) => getComputedStyle(el).fill)).toBe('rgb(30, 41, 59)');

		// The URL the modal shows (and the code must carry): this server's origin + the dashboard.
		const shown = (await dlg.locator('.url-text').getAttribute('title'))!;
		expect(shown.startsWith(new URL(page.url()).origin + '/')).toBe(true);
		expect(shown.endsWith(dash.path.replace(/^\//, ''))).toBe(true);

		// The downloaded SVG contains the bunny and decodes to the URL the modal shows.
		const [download] = await Promise.all([page.waitForEvent('download'), dlg.getByRole('button', { name: 'Download QR code' }).click()]);
		const file = await download.path();
		const svg = fs.readFileSync(file!, 'utf8');
		expect(svg).toContain('data-qr-logo');
		expect(svg).toContain('data-qr-backing');
		expect(svg).toContain('hopsqr-bunnyGradient');
		// Labelled with the dashboard's name above the code, so a printed copy says what it opens.
		expect(svg).toContain('data-qr-name');
		expect(svg).toContain(`>${dash.name}</text>`);
		for (const size of [320, 200]) {
			expect(await decodeSvg(page, svg, size), `decodes at ${size}px`).toBe(shown);
		}
		// The modal's own SVG is the same code.
		const inline = await qr.evaluate((el) => el.outerHTML);
		expect(await decodeSvg(page, inline, 320)).toBe(shown);
	});
});

// The old defaults can only be found before the server loads its settings, so this starts its own
// HOPS on its own data directory, seeded as HOPS 2.2.1 left its database: its tables and seeds (the store's own
// fixtures, copied from the release), its admin (admin/admin, to change at first sign-in, as 2.2.1 made it) and a
// v2 dashboards document, so the upgrade reads it as 2.2.1 data. A settings table alone would be a fresh install
// given its port (the dev build's switch), whose defaults are today's.
test.describe('settings at an old default move to the new default', () => {
	const REPO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../..');
	const PORT = String(Number(process.env.HOPS_TEST_PORT || '18080') + 8);
	const MB = 1048576;
	let child: ChildProcess | null = null;
	let dataDir = '';

	async function start() {
		child = spawn(...hopsCommand(dataDir), { stdio: 'ignore', env: { ...process.env, TZ: 'UTC' } }); // no time zone saved: the notice asks
		const deadline = Date.now() + 20_000;
		for (;;) {
			try {
				if ((await fetch(`http://localhost:${PORT}/api/health`)).ok) break;
			} catch { /* not up yet */ }
			if (Date.now() > deadline) throw new Error('the defaults-test HOPS did not start');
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
		dataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'hops-defaults-'));
		// Every v2.2.1 setting at its v2.2.1 default, except the icon limit, which the admin set.
		const oldTables = path.join(REPO, 'backend/internal/store/testdata/oldtables');
		execFileSync('python3', ['-c', `
import re, sqlite3, sys
c = sqlite3.connect(sys.argv[1])
def run(script):
  # Each statement, as the release ran it: an ALTER adding a column already there is skipped (addColumnIfMissing).
  for stmt in script.split(";\\n"):
    s = "\\n".join(l for l in stmt.split("\\n") if not l.strip().startswith("--")).strip()
    m = re.match(r"ALTER TABLE (\\w+) ADD COLUMN (\\w+)", s)
    if not s or (m and any(r[1] == m.group(2) for r in c.execute("PRAGMA table_info(" + m.group(1) + ")"))):
      continue
    c.execute(s)
run(open(sys.argv[2]).read())
run(open(sys.argv[3]).read())
# bcrypt of "admin" (ADMIN_INITIAL_PASSWORD), as 2.2.1 stored its first admin: to change at first sign-in.
c.execute("INSERT INTO users (username, password_hash, must_change_password) VALUES ('admin', ?, 1)",
  ('$2a$10$5RY2Qcri7WuhZ7ysI63KsuhQR/twtX6Xf5CbyR6D7wq0B4EMSWEcS',))
c.execute("INSERT INTO config (id, data) VALUES (1, ?)", (open(sys.argv[4]).read(),))
c.commit()
`, path.join(dataDir, 'hops.db'), path.join(oldTables, 'v2.2.1.sql'), path.join(oldTables, 'v2.2.1-seeds.sql'),
			path.join(REPO, 'backend/internal/configdoc/testdata/v2_basic.json')]);
		// Its settings, into the app_settings table 2.2.1 made, by the one seed (helpers.ts seedSettings).
		seedSettings(path.join(dataDir, 'hops.db'), {
			'server.port': PORT, 'log.level': 'info', 'proxy.trusted_cidrs': '[]',
			'auth.login_rate_limit_per_min': '20', 'auth.session_lifetime_hours': '8760',
			'editmode.idle_timeout_minutes': '15', 'status.checks_enabled': 'true',
			'status.check_interval_minutes': '5', 'status.check_timeout_seconds': '10',
			'upload.max_bytes_import': '52428800', 'upload.max_bytes_background': '52428800',
			'upload.max_bytes_icon': String(4 * 1048576),
			'http.read_header_timeout_seconds': '10', 'http.read_timeout_seconds': '60',
			'http.write_timeout_seconds': '120', 'http.idle_timeout_seconds': '120',
			'discovery.max_parallel_probes': '128', 'discovery.per_host_timeout_seconds': '1'
		});
		await start();
	});

	test.afterAll(async () => {
		await stop();
		if (dataDir) fs.rmSync(dataDir, { recursive: true, force: true });
	});

	async function signIn(browser: Browser) {
		const ctx = await browser.newContext({ baseURL: `http://localhost:${PORT}`, serviceWorkers: 'block', storageState: { cookies: [], origins: [] } });
		const page = await ctx.newPage();
		await page.goto('/settings/global');
		const dlg = page.getByRole('dialog', { name: 'Sign in' });
		await dlg.getByLabel('Password', { exact: true }).fill(ADMIN_INITIAL_PASSWORD);
		await dlg.getByLabel('Password', { exact: true }).press('Enter');
		await expect(page.getByRole('heading', { name: 'Set a new password' })).toBeVisible({ timeout: 10_000 });
		await page.fill('input#current-password', ADMIN_INITIAL_PASSWORD);
		await page.fill('input#new-password', ADMIN_TEST_PASSWORD);
		await page.fill('input#confirm-password', ADMIN_TEST_PASSWORD);
		await page.click('button:has-text("Set password")');
		await expect(page.getByRole('heading', { name: 'Set a new password' })).toHaveCount(0, { timeout: 15_000 });
		await page.getByRole('navigation', { name: 'Settings sections' }).getByRole('link', { name: 'Global settings', exact: true }).click();
		await expect(page).toHaveURL(/\/settings\/global$/);
		return { ctx, page };
	}

	test('moves the untouched background limit, keeps the admin-set icon limit, and says so until dismissed', async ({ browser }) => {
		const { ctx, page } = await signIn(browser);
		try {
			// Owner, 2026-12-05 ("Lines in the list"): the move is a line of the upgrade's list, in its one notice behind
			// "Show the list", with the same facts: which limit moved, from what to what, and that the limits the admin
			// had changed were left (the icon limit has no line of its own). R3.6c (Ruling R29): the reader's words,
			// where first, then what to do; the one settings line says the admin's own were kept. Round 29: the list is
			// the upgrade's one report, behind "Show the report".
			const notice = page.locator('.server-notice').filter({ hasText: 'HOPS upgraded your data to' });
			const lines = notice.locator('details.list li');
			// Owner, 2026-12-05: the list's two small headings, each over its own lines.
			const group = (heading: string) =>
				notice.locator('.line-group').filter({ has: page.locator('.line-group-heading', { hasText: heading }) }).locator('li');
			const moved = `"Largest background" was at the old default, 50 MB, so it now has HOPS 3.2.0's default, 25 MB. To change it:`;
			// Owner, 2026-12-09 ("much better"): the settings line says only that nothing else changed, as another line
			// (the limit moved) reports a settings change.
			const left = 'No other changes. Nothing to do.';
			async function saysTheMove() {
				await expect(notice).toHaveCount(1);
				await notice.getByText('Show the report', { exact: true }).click();
				await expect(lines.filter({ hasText: moved })).toHaveCount(1);
				await expect(lines.filter({ hasText: left })).toHaveCount(1);
				await expect(lines.filter({ hasText: '"Largest icon"' })).toHaveCount(0);
				await expect(group('You may want to look at').filter({ hasText: moved })).toHaveCount(1);
				await expect(group('Nothing to do').filter({ hasText: left })).toHaveCount(1);
				// Owner, 2026-12-23: in each group the lines are gathered by what they are about, each heading once.
				for (const g of await notice.locator('.line-group').all()) {
					const topics = await g.locator('.line-topic-heading').allTextContents();
					expect(topics.length).toBeGreaterThan(0);
					expect(new Set(topics).size, `each heading once: ${topics.join(', ')}`).toBe(topics.length);
					expect(topics).not.toContain('Other');
				}
				await expect(notice.locator('.line-topic').filter({ has: page.locator('.line-topic-heading', { hasText: 'Settings' }) })
					.locator('li').filter({ hasText: moved })).toHaveCount(1);
			}
			await saysTheMove();

			// Owner, 2026-12-23 ("There appears no way of getting rid of" the time zone notice): Dismiss hides it
			// for good.
			const utc = page.locator('.server-notice').filter({ hasText: 'HOPS is using UTC for dates and times' });
			await expect(utc).toHaveCount(1);
			await utc.getByRole('button', { name: 'Dismiss' }).click();
			await expect(utc).toHaveCount(0);
			await page.reload();
			await expect(notice).toHaveCount(1);
			await expect(utc).toHaveCount(0);

			const bg = page.getByLabel('Largest background', { exact: true });
			await expect(bg).toHaveValue('25');
			await expect(page.locator('.row').filter({ has: bg })).toContainText('Default (25 MB)');
			await expect(page.getByLabel('Largest icon', { exact: true })).toHaveValue('4');
			await expect(page.getByLabel('Largest import file', { exact: true })).toHaveValue('50');
			const list = await (await page.request.get('/api/settings')).json();
			const val = (k: string) => String(list.settings.find((s: { key: string }) => s.key === k).value);
			expect(val('upload.max_bytes_background')).toBe(String(25 * MB));
			expect(val('upload.max_bytes_icon')).toBe(String(4 * MB));
			expect(val('upload.max_bytes_import')).toBe(String(50 * MB));

			// A restart before dismissing: the notice is still there, the values unchanged.
			await stop();
			await start();
			await page.reload();
			await saysTheMove();
			await expect(page.getByLabel('Largest background', { exact: true })).toHaveValue('25');
			await expect(page.getByLabel('Largest icon', { exact: true })).toHaveValue('4');

			// Dismissed: gone, and still gone after a reload and a restart.
			await notice.getByRole('button', { name: 'Dismiss' }).click();
			await expect(notice).toHaveCount(0);
			await page.reload();
			await expect(page.getByLabel('Largest background', { exact: true })).toHaveValue('25');
			await expect(notice).toHaveCount(0);
			await stop();
			await start();
			await page.reload();
			await expect(page.getByLabel('Largest background', { exact: true })).toHaveValue('25');
			await expect(notice).toHaveCount(0);
		} finally {
			await closeContext(ctx);
		}
	});
});
