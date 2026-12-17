import { test, expect, type Page, type BrowserContext } from './fixtures';
import { hopsCommand } from '../hops-bin';
import { spawn, execFileSync, type ChildProcess } from 'node:child_process';
import * as fs from 'node:fs';
import * as net from 'node:net';
import * as os from 'node:os';
import * as path from 'node:path';
import { ADMIN_INITIAL_PASSWORD, ADMIN_TEST_PASSWORD } from '../constants';

// Settings › Global settings: saved against in use, Restart HOPS, and the port lock-out care, in a
// REAL browser and server. This starts its own HOPS on its own data directory (a restart would
// interrupt the shared test server):
// - a saved "Applies after restart" setting is listed (by its label) from the server, so a reload
//   keeps it; its row says what HOPS still uses;
// - Restart HOPS asks first, restarts HOPS in place, and says when it is back: the list is empty;
// - a port another program uses is refused before saving, with the reason;
// - a start that can't use the saved port goes back to the last one that worked, and says so.
// Synthetic data only: a fresh data directory.

const PORT = String(Number(process.env.HOPS_TEST_PORT || '18080') + 15);
const BUSY_PORT = Number(process.env.HOPS_TEST_PORT || '18080'); // the shared test server holds it
/** A port that is free when the admin saves it, and that another program (this spec) takes before HOPS restarts. */
const TAKEN_PORT = Number(process.env.HOPS_TEST_PORT || '18080') + 17;
const BASE = `http://localhost:${PORT}`;

let child: ChildProcess | null = null;
let dataDir = '';

async function startServer() {
	child = spawn(...hopsCommand(dataDir), { stdio: 'ignore' });
	const deadline = Date.now() + 20_000;
	for (;;) {
		try {
			if ((await fetch(`${BASE}/api/health`)).ok) return;
		} catch { /* not up yet */ }
		if (Date.now() > deadline) throw new Error('the restart-hops HOPS did not start');
		await new Promise((r) => setTimeout(r, 200));
	}
}

async function stopServer() {
	const c = child;
	child = null;
	if (!c || c.exitCode !== null) return;
	const exited = new Promise((r) => c.once('exit', r));
	c.kill('SIGTERM');
	await exited;
}

// Before the first start: the port in the older form's settings table, which the first start brings over (as
// the test harness does).
function setStoredPort(port: string) {
	execFileSync('python3', ['-I', '-c', `
import sqlite3, sys
c = sqlite3.connect(sys.argv[1])
c.execute("CREATE TABLE IF NOT EXISTS app_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP)")
c.execute("INSERT OR REPLACE INTO app_settings(key, value) VALUES('server.port', ?)", (sys.argv[2],))
c.commit()
`, path.join(dataDir, 'hops.db'), port]);
}

test.describe.configure({ mode: 'serial' });

test.describe('Restart HOPS and the port', () => {
	let ctx: BrowserContext;
	let page: Page;
	const KEY = 'http.idle_timeout_seconds';
	const restartPanel = () => page.getByTestId('restart-panel');

	test.beforeAll(async ({ browser }) => {
		dataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'hops-restart-'));
		setStoredPort(PORT);
		await startServer();
		ctx = await browser.newContext({ baseURL: BASE, serviceWorkers: 'block', storageState: { cookies: [], origins: [] } });
		page = await ctx.newPage();
		await page.goto('/settings');
		const signIn = page.getByRole('dialog', { name: 'Sign in' });
		await signIn.getByLabel('Password', { exact: true }).fill(ADMIN_INITIAL_PASSWORD);
		await signIn.getByLabel('Password', { exact: true }).press('Enter');
		await expect(page.getByRole('heading', { name: 'Set a new password' })).toBeVisible({ timeout: 10_000 });
		await page.fill('input#current-password', ADMIN_INITIAL_PASSWORD);
		await page.fill('input#new-password', ADMIN_TEST_PASSWORD);
		await page.fill('input#confirm-password', ADMIN_TEST_PASSWORD);
		await page.click('button:has-text("Set password")');
		await expect(page.getByRole('heading', { name: 'Set a new password' })).toHaveCount(0, { timeout: 15_000 });
	});

	test.afterAll(async () => {
		await ctx?.close();
		await stopServer();
		if (dataDir) fs.rmSync(dataDir, { recursive: true, force: true });
	});

	test('a saved restart setting is listed by its label, from the server, so a reload keeps it', async () => {
		await page.goto('/settings/global#advanced');
		await expect(restartPanel()).toContainText('Nothing you saved is waiting for a restart.');
		const input = page.locator(`[id="setting-${KEY}"]`);
		const row = page.locator('.row', { has: input });
		await input.fill('300');
		await row.getByRole('button', { name: 'Save', exact: true }).click();
		await expect(row.getByRole('button', { name: 'Save', exact: true })).toBeDisabled();
		const banner = page.getByTestId('restart-banner');
		await expect(banner).toHaveText('Applies after restart: Keep an idle connection open for. HOPS keeps using the old value until it restarts.');
		await expect(row.getByTestId(`pending-${KEY}`)).toHaveText('Saved. HOPS still uses 2 minutes until it restarts.');

		await page.reload();
		await expect(page.getByTestId('restart-banner')).toContainText('Keep an idle connection open for');
		await expect(page.getByTestId('restart-banner')).not.toContainText(KEY);
	});

	test('Restart HOPS asks first, restarts HOPS in place and says when it is back', async () => {
		await page.goto('/settings/global');
		const before = (await (await page.request.get('/api/health')).json()).bootId as string;
		await restartPanel().getByRole('button', { name: 'Restart HOPS' }).click();
		const ask = page.locator('[aria-labelledby="confirm-title"]');
		await expect(ask).toContainText('Restart HOPS?');
		await expect(ask).toContainText('Keep an idle connection open for');
		// Also affected (owner, 2026-11-18): only this browser is signed in, so just the viewer sentence.
		await expect(ask).toContainText('Also affected: anyone viewing a dashboard will see it reload.');
		await ask.getByRole('button', { name: 'Cancel' }).click();
		// Another browser signs in: the question says so, with how recently it was active ("the admin", never "you").
		const other = await page.context().browser()!.newContext({ baseURL: BASE, storageState: { cookies: [], origins: [] } });
		try {
			const login = await other.request.post('/api/auth/login', { data: { password: ADMIN_TEST_PASSWORD } });
			expect(login.ok()).toBe(true);
			await restartPanel().getByRole('button', { name: 'Restart HOPS' }).click();
			await expect(ask).toContainText('Also affected: the admin is signed in on 1 other browser (active just now). Anyone viewing a dashboard will see it reload.');
		} finally {
			await other.close();
		}
		// Cancel restarts nothing.
		await ask.getByRole('button', { name: 'Cancel' }).click();
		await page.waitForTimeout(1500);
		expect((await (await page.request.get('/api/health')).json()).bootId).toBe(before);

		const backups = async () => ((await (await page.request.get('/api/backups')).json()).backups as { name: string }[]).map((b) => b.name);
		const before2 = await backups();
		await restartPanel().getByRole('button', { name: 'Restart HOPS' }).click();
		await ask.getByRole('button', { name: 'Restart HOPS', exact: true }).click();
		await expect(page.getByTestId('restart-status')).toHaveText('HOPS restarted. Everything you saved is now in use.', { timeout: 30_000 });
		await expect(restartPanel()).toContainText('Nothing you saved is waiting for a restart.');
		const after = (await (await page.request.get('/api/health')).json()).bootId as string;
		expect(after).not.toBe(before);
		// The restart probe (what the page loads from a new port): a picture only for a new start.
		const probe = await page.request.get(`/api/restart-probe.png?not=${before}`);
		expect(probe.status()).toBe(200);
		expect(probe.headers()['content-type']).toBe('image/png');
		expect((await page.request.get(`/api/restart-probe.png?not=${after}`)).status()).toBe(404);
		expect(child!.exitCode, 'HOPS restarted in place, never exited').toBeNull();
		// No start-up backup for a restart from Settings (it would push older automatic backups out).
		await page.waitForTimeout(2000);
		expect(await backups()).toEqual(before2);
	});

	test('a port another program uses is refused before saving, with the reason', async () => {
		await page.goto('/settings/global#server');
		const input = page.locator('[id="setting-server.port"]');
		const row = page.locator('.row', { has: input });
		await input.fill(String(BUSY_PORT));
		await row.getByRole('button', { name: 'Save', exact: true }).click();
		await expect(row.locator('.field-error')).toContainText(`port ${BUSY_PORT} is already used by another program on this computer`);
		await expect(row.locator('.field-error')).toContainText('Nothing was changed');
		const stored = (await (await page.request.get('/api/settings')).json()).settings.find((s: { key: string }) => s.key === 'server.port').value;
		expect(stored).toBe(PORT);
		// Listen on: --host (the harness passes it) decides, and the row says so.
		await expect(page.locator('[id="setting-server.listen"]')).toBeDisabled();
		await expect(page.getByTestId('read-only-server.listen')).toContainText('--host 127.0.0.1');
	});

	test('a start that can\'t use the saved port goes back to the last one that worked, and says so', async () => {
		// The admin saves a free port on Settings › Global settings; another program takes it before HOPS restarts.
		await page.goto('/settings/global#server');
		const input = page.locator('[id="setting-server.port"]');
		const row = page.locator('.row', { has: input });
		await input.fill(String(TAKEN_PORT));
		await row.getByRole('button', { name: 'Save', exact: true }).click();
		await expect(page.getByTestId('pending-server.port')).toContainText(`HOPS still uses ${PORT} until it restarts`);
		const saved = (await (await page.request.get('/api/settings')).json()).settings.find((s: { key: string }) => s.key === 'server.port').value;
		expect(saved, 'the port is saved').toBe(String(TAKEN_PORT));
		const other = net.createServer();
		await new Promise<void>((ok, fail) => { other.once('error', fail); other.listen(TAKEN_PORT, '127.0.0.1', () => ok()); });
		try {
			await stopServer();
			await startServer(); // answers on PORT: the last port that worked
			await page.goto('/settings/global');
			const banner = page.getByTestId('listen-fallback');
			await expect(banner).toContainText(`HOPS couldn't use the saved port ${TAKEN_PORT} when it started`);
			await expect(banner).toContainText('already used by another program');
			await expect(banner).toContainText(`using port ${PORT}`);
			await expect(page.getByTestId('restart-banner')).toContainText('Port HOPS answers on');
			await expect(page.getByTestId('pending-server.port')).toContainText(`HOPS still uses ${PORT} until it restarts`);
			// The same, as a notice on the dashboards' Settings for an admin (never only a log line).
			const notices = (await (await page.request.get('/api/config')).json()).notices as { id: string; text: string }[];
			expect(notices.find((n) => n.id === 'listen-fallback')?.text).toContain(`using port ${PORT}`);
		} finally {
			await new Promise((done) => other.close(done));
		}
	});
});
