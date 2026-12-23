import { test, expect, type Page, type BrowserContext } from './fixtures';
import { hopsCommand } from '../hops-bin';
import { spawn, type ChildProcess } from 'node:child_process';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';
import { fileURLToPath } from 'node:url';
import { createDashboardViaUI, seedSettings } from '../helpers';
import { ADMIN_INITIAL_PASSWORD, ADMIN_TEST_PASSWORD } from '../constants';

// Backups never fail silently in a REAL browser and server. This starts its
// own HOPS on its own data directory whose backups folder is made read-only after the first
// start, so every backup fails for real:
// - the failed startup backup is a visible notice (with its time and reason) in Settings, with no
//   Dismiss, until a backup succeeds;
// - a save still goes through, and its "backup failed" warning stays on screen in the editor;
// - a restore is refused (nothing restored) and the dialog says why.
// Synthetic data only: a fresh data directory, nothing copied from anywhere.

const REPO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../..');
const PORT = String(Number(process.env.HOPS_TEST_PORT || '18080') + 9);
const BASE = `http://localhost:${PORT}`;

let child: ChildProcess | null = null;
let dataDir = '';
let backupsDir = '';
// What the running HOPS has logged (its log goes to stderr): the first start's end is read from it.
let serverLog = '';

async function startServer() {
	serverLog = '';
	child = spawn(...hopsCommand(dataDir), { stdio: ['ignore', 'ignore', 'pipe'] });
	child.stderr?.on('data', (b: Buffer) => { serverLog += b.toString(); });
	const deadline = Date.now() + 20_000;
	for (;;) {
		try {
			if ((await fetch(`${BASE}/api/health`)).ok) return;
		} catch { /* not up yet */ }
		if (Date.now() > deadline) throw new Error('the backups-test HOPS did not start');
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

// The backup files themselves (".db", or ".db.gz" since Task 187), never their marks or image records.
const backupFiles = () => (fs.existsSync(backupsDir) ? fs.readdirSync(backupsDir).filter((n) => n.startsWith('hops-backup-') && /\.db(\.gz)?$/.test(n)) : []);
// The first start's start-up backups: "done" when finished and nothing of one in the making is left; a failed
// start-up backup is never done (the poll shows what it read).
const firstStartDone = () => {
	if (/failed to create startup backup/.test(serverLog)) return 'the first start-up backup failed';
	if (!/startup backup created|the safety backup before the upgrade is this start's backup/.test(serverLog)) return 'not yet';
	if (backupFiles().length === 0) return 'no backup file';
	const temps = fs.readdirSync(backupsDir).filter((n) => n.startsWith('.'));
	return temps.length === 0 ? 'done' : `temporary files left: ${temps.join(', ')}`;
};
// The new admin password a restore sets (Task 187): a backup never holds one.
const RESTORED_PASSWORD = 'restored-pass-187';

test.describe.configure({ mode: 'serial' });

test.describe('backups never fail silently', () => {
	let ctx: BrowserContext;
	let page: Page;
	/** Restore from the backup's row: the dialog asks for the new admin password twice (Task 187). */
	const restoreFromRow = async (name: string, password: string) => {
		await page.locator(`#backups [data-backup-name="${name}"]`).getByRole('button', { name: /^Restore the backup from / }).click();
		const dlg = page.getByRole('dialog', { name: /^Restore the backup from / });
		await dlg.getByLabel('New admin password', { exact: true }).fill(password);
		await dlg.getByLabel('Confirm new admin password', { exact: true }).fill(password);
		await dlg.getByRole('button', { name: 'Restore', exact: true }).click();
	};

	test.beforeAll(async ({ browser }) => {
		test.skip(process.getuid?.() === 0, 'root ignores directory permissions');
		dataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'hops-backups-'));
		backupsDir = path.join(dataDir, 'backups');
		seedSettings(path.join(dataDir, 'hops.db'), { 'server.port': PORT });
		// First start: a working startup backup (a real HOPS database to try restoring later). Stopped only once
		// its start-up work is over: its start-up backup is made (or it says the safety backup before the upgrade
		// is this start's backup) and no temporary file of a backup in the making is left in the backups folder.
		// Stopped any earlier, it can leave one, which the second start can't remove from the read-only folder
		// (rightly a notice of its own, but not what this spec tests).
		await startServer();
		await expect.poll(() => firstStartDone(), { timeout: 10_000 }).toBe('done');
		await stopServer();
		// Second start with a read-only backups folder: the startup backup fails.
		fs.chmodSync(backupsDir, 0o555);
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
		if (backupsDir && fs.existsSync(backupsDir)) fs.chmodSync(backupsDir, 0o755);
		if (dataDir) fs.rmSync(dataDir, { recursive: true, force: true });
	});

	const startupNotice = () => page.locator('.server-notice[role="alert"]', { hasText: 'The automatic backup taken when HOPS started failed at' });

	test('the failed startup backup is a visible notice with its time and reason, and no Dismiss', async () => {
		await page.goto('/settings/dashboards');
		const n = startupNotice();
		await expect(n).toBeVisible();
		await expect(n).toHaveAttribute('role', 'alert');
		// The moment in this browser's time, in the Date and time style (default "18 Nov 2026, 14:02").
		await expect(n).toContainText(/started failed at \d{1,2} \w{3} \d{4}, \d{2}:\d{2}:/);
		await expect(n).toContainText(/couldn't create a file it needs|isn't allowed to use a file/);
		await expect(n.getByRole('button', { name: 'Dismiss' })).toHaveCount(0);
		// It persists across a reload (it lasts until a backup succeeds).
		await page.reload();
		await expect(startupNotice()).toBeVisible();
	});

	test('a save still goes through, and its backup warning stays on screen in the editor', async () => {
		await createDashboardViaUI(page, 'Backup safety');
		// Clear any earlier toasts so the one checked is the editor save's.
		const closers = page.locator('.toast .toast-close');
		while ((await closers.count()) > 0) await closers.first().click();
		const toolbar = page.getByRole('toolbar', { name: 'Editing' });
		await toolbar.getByRole('button', { name: 'Add tile' }).click();
		const dlg = page.getByRole('dialog', { name: 'New tile' });
		await dlg.locator('input#name').fill('Router');
		await dlg.locator('input#url').fill('https://router.example.lan/');
		await dlg.getByRole('button', { name: 'Create' }).click();
		const saved = page.waitForResponse((r) => r.request().method() === 'PUT' && /\/api\/dashboards\//.test(r.url()));
		await toolbar.getByRole('button', { name: /Save/ }).click();
		const resp = await saved;
		expect(resp.status(), 'the save is not blocked by the failed backup').toBe(200);
		// 3.6a's reviewed sentence: the change was made, what HOPS couldn't do, and what to do.
		const lead = "Your change was made, but HOPS couldn't make the backup it takes before each change";
		expect((await resp.json()).warning).toContain(lead);
		const warn = page.locator('.toast.toast-warning', { hasText: lead });
		await expect(warn).toBeVisible();
		await expect(warn).toContainText('Check that HOPS can use its data folder (About HOPS, ⓘ in the top bar, shows where); the next change makes one.');
		// Not a 4-second flash: still there well after an ordinary toast would have gone.
		await page.waitForTimeout(6_000);
		await expect(warn).toBeVisible();
		const stored = await (await page.request.get('/api/config')).json();
		expect(JSON.stringify(stored)).toContain('https://router.example.lan/');
	});

	test('a restore is refused when the safety backup fails, and the dialog says so', async () => {
		await page.goto('/settings/backups');
		const modal = page.locator('#backups');
		const name = backupFiles()[0];
		await restoreFromRow(name, ADMIN_TEST_PASSWORD);
		const msg = modal.locator('.action-error');
		await expect(msg).toBeVisible();
		await expect(msg).toContainText("Couldn't take a safety backup first, so nothing was restored");
		// The cause in plain words (Task 30), never the raw SQLite / OS error.
		await expect(msg).toContainText(/couldn't create a file it needs|isn't allowed to use a file/);
		// Nothing was staged and the server is still up (no restart).
		expect(fs.existsSync(path.join(dataDir, 'hops.db.restore-pending'))).toBe(false);
		expect((await fetch(`${BASE}/api/health`)).ok).toBe(true);
	});

	test('the notice goes once a backup works again', async () => {
		fs.chmodSync(backupsDir, 0o755);
		const modal = page.locator('#backups');
		await modal.getByRole('button', { name: 'Create backup' }).click();
		await expect(page.locator('.toast', { hasText: /Created ("|the backup)/ })).toBeVisible();
		await expect(modal.locator('.problem')).toHaveCount(0);
		await page.keyboard.press('Escape');
		await expect(page.locator('.server-notice[role="alert"]')).toHaveCount(0);
	});

	// Task 169: Check database runs the full check in the real server, and says the result with when.
	// Task 172: it is on Settings › Database. Task 187: it checks every backup too, as a fifth part.
	test('Check database is on Settings › Database, runs the full check, checks the backups and says No problems found, with when', async ({}, testInfo) => {
		await page.goto('/settings/backups');
		await expect(page.locator('#backups').getByRole('button', { name: 'Check database' })).toHaveCount(0);
		await page.goto('/settings/database');
		await expect(page.getByRole('heading', { name: 'Database', level: 2 })).toBeVisible();
		const modal = page.getByTestId('database-check');
		await expect(modal.getByTestId('database-check-last')).toContainText('Last checked', { timeout: 10_000 });
		await modal.getByRole('button', { name: 'Check database' }).click();
		await expect(modal.getByTestId('database-check-ok')).toContainText('No problems found', { timeout: 15_000 });
		await expect(modal.getByTestId('database-check-last')).toContainText('(Check database, the full check)');
		await expect(modal.getByTestId('database-check-couldnt')).toHaveCount(0);
		// Task 178: under the result, what was checked, one line per part, each fine, with the real counts.
		const checked = modal.getByTestId('database-check-checked');
		await expect(checked).toContainText(/What was checked \(full check, .*2\d{3}.*, took /);
		await expect(checked.locator('[data-part="file"]')).toContainText(/The database file: the whole file read \(\d[\d.]* (KB|MB)\), no damage/);
		await expect(checked.locator('[data-part="tables"]')).toHaveText(/^\s*HOPS's tables: \d[\d,]* tables in all\s*$/);
		await expect(checked.locator('[data-part="links"]')).toContainText(/Links between records: \d+ kinds? of link, none broken/);
		await expect(checked.locator('[data-part="data"]')).toContainText(/Your saved data: [1-9]\d* dashboards?, \d+ tabs?, \d+ folders?, \d+ tiles?(, \d+ of them (a note|notes))?, [1-9][\d,]* (icon or picture|icons and pictures) in use, no problems/);
		await expect(checked.locator('[data-part="backups"]')).toContainText(/Backups: [1-9][\d,]* checked, none damaged/);
		for (const part of ['file', 'tables', 'links', 'data', 'backups']) await expect(checked.locator(`[data-part="${part}"]`)).toHaveAttribute('data-tone', 'ok');
		await checked.scrollIntoViewIfNeeded();
		await page.screenshot({ path: testInfo.outputPath('database-what-was-checked.png') });
	});

	// Task 169 Q1: a copy of a damaged database kept aside is never hidden: listed with Download and
	// Delete, and Delete asks first. (Synthetic file in this spec's own data folder.)
	test('a damaged copy kept aside is listed on Settings › Backups, and Delete asks first', async () => {
		const name = 'hops.db.damaged-2026-11-25_05-00-00';
		fs.writeFileSync(path.join(dataDir, name), 'not a database');
		await page.goto('/settings/backups');
		const modal = page.locator('#backups');
		const row = modal.locator(`[data-damaged-copy="${name}"]`);
		await expect(row).toContainText('Damaged copy kept from', { timeout: 10_000 });
		await expect(row).not.toContainText(name); // its time, never the UTC file name
		// Junk can't be scrubbed: Download says first that it holds sign-in records and secret keys.
		await row.getByRole('button', { name: /^Download Damaged copy kept from/ }).click();
		const ask = page.locator('[aria-labelledby="confirm-title"]');
		await expect(ask).toContainText("don't send it to anyone");
		await ask.getByRole('button', { name: 'Cancel' }).click();
		await row.getByRole('button', { name: /^Delete Damaged copy kept from/ }).click();
		await page.locator('[aria-labelledby="confirm-title"]').getByRole('button', { name: 'Delete', exact: true }).click();
		await expect(row).toHaveCount(0);
		expect(fs.existsSync(path.join(dataDir, name))).toBe(false);
	});

	// Task 4.1: what Settings › Backups lists for the admin to look at is said by Check database as worth knowing (an
	// information card, with where), never as a problem with the database. (Synthetic file in this spec's own data folder.)
	test('Check database says a database copy set aside is listed on Settings › Backups, as an information card', async ({}, testInfo) => {
		const name = 'hops.db.damaged-2026-11-26_05-00-00Z';
		fs.writeFileSync(path.join(dataDir, name), 'not a database');
		try {
			await page.goto('/settings/database');
			const modal = page.getByTestId('database-check');
			await expect(modal.getByTestId('database-check-last')).toContainText('Last checked', { timeout: 10_000 });
			await modal.getByRole('button', { name: 'Check database' }).click();
			const card = modal.getByTestId('database-check-backups-files');
			await expect(card).toContainText("HOPS's database is sound", { timeout: 15_000 });
			await expect(card).toContainText('Settings › Backups lists things for you to look at: 1 copy of the database HOPS set aside.');
			await expect(card).toContainText('HOPS never deletes them by itself.');
			await expect(card.getByRole('link', { name: 'Settings › Backups' })).toHaveAttribute('href', '/settings/backups');
			await expect(modal.getByTestId('database-check-ok')).toHaveCount(0);
			await expect(modal.getByTestId('database-check-problems')).toHaveCount(0);
			const line = modal.getByTestId('database-check-checked').locator('[data-part="backups"]');
			await expect(line).toContainText(/Backups: [1-9][\d,]* checked, none damaged\. Settings › Backups also lists: 1 copy of the database HOPS set aside/);
			await expect(line).toHaveAttribute('data-tone', 'warning');
			await card.scrollIntoViewIfNeeded();
			await page.screenshot({ path: testInfo.outputPath('database-check-files-to-look-at.png') });
		} finally {
			if (fs.existsSync(path.join(dataDir, name))) fs.unlinkSync(path.join(dataDir, name));
		}
	});

	test('a working restore takes its safety backup, restarts, and is applied on the next start', async () => {
		// The dashboard made above exists now; the backup just created holds it. Delete it, then
		// restore that backup: the dashboard comes back.
		const before = await (await page.request.get('/api/config')).json();
		const dash = before.dashboards.find((d: { name: string }) => d.name === 'Backup safety');
		expect(dash).toBeTruthy();
		const csrf = (await ctx.cookies()).find((c) => c.name === 'hops_csrf')?.value ?? '';
		const del = await page.request.delete(`/api/dashboards/${dash.id}?revision=${dash.revision}`, { headers: { 'X-CSRF-Token': csrf } });
		expect(del.ok()).toBe(true);
		const manual = backupFiles().filter((n) => n.endsWith('_manual.db.gz')).sort().pop()!;
		const upBefore = (await (await page.request.get('/api/health')).json()).bootId as string;
		expect(upBefore, 'the server says which start it is').toMatch(/^[0-9a-f]{16}$/);
		await page.goto('/settings/backups');
		const modal = page.locator('#backups');
		// Task 187: the Restore dialog asks for the new admin password, which the restored HOPS takes.
		await restoreFromRow(manual, RESTORED_PASSWORD);
		// The page waits for the new start (Task 62): "Restoring…", never a stale "a restore is waiting".
		await expect(modal.getByTestId('restore-status')).toContainText('Restoring… HOPS is restarting to apply the backup.');
		await expect(modal.getByTestId('restore-waiting')).toHaveCount(0);
		// HOPS starts itself again (same process): no service manager needed.
		await expect.poll(async () => {
			// Never "a restore is waiting" while the restart runs: checked on every try (Task 62).
			expect(await modal.getByTestId('restore-waiting').count(), 'no waiting banner during the restart').toBe(0);
			try {
				const id = (await (await page.request.get('/api/health')).json()).bootId as string;
				return typeof id === 'string' && id !== '' && id !== upBefore;
			} catch {
				return false;
			}
		}, { timeout: 20000 }).toBe(true);
		expect(child!.exitCode, 'HOPS restarted in place, never exited').toBeNull();
		expect(backupFiles().some((n) => n.endsWith('_pre-restore.db.gz')), 'the safety backup was taken').toBe(true);
		expect(fs.existsSync(path.join(dataDir, 'hops.db.restore-pending')), 'the staged restore was applied').toBe(false);
		const after = await (await page.request.get('/api/config')).json();
		expect(after.dashboards.some((d: { name: string }) => d.name === 'Backup safety'), 'the restored data is live').toBe(true);

		// The restore signed everyone out: the page opens Backups afresh and asks to sign in; after
		// signing in it shows the restored state, with no "a restore is waiting" (Task 62).
		const signIn = page.getByRole('dialog', { name: 'Sign in' });
		await expect(signIn).toBeVisible({ timeout: 15_000 });
		// The backup's own password is never used: the one given in the Restore dialog signs in.
		await signIn.getByLabel('Password', { exact: true }).fill(RESTORED_PASSWORD);
		await signIn.getByLabel('Password', { exact: true }).press('Enter');
		await expect(signIn).toHaveCount(0, { timeout: 10_000 });
		expect(new URL(page.url()).pathname).toBe('/settings/backups');
		await expect(page.locator(`#backups [data-backup-name="${manual}"]`).getByRole('button', { name: /^Restore the backup from / })).toBeVisible();
		await expect(page.getByTestId('restore-waiting')).toHaveCount(0);
		await expect(page.getByTestId('restore-status')).toHaveCount(0);
	});
});
