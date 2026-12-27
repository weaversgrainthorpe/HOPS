import { test, expect, type Page, type BrowserContext } from './fixtures';
import { hopsCommand } from '../hops-bin';
import { spawn, execFileSync, type ChildProcess } from 'node:child_process';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';
import { fileURLToPath } from 'node:url';
import { ADMIN_INITIAL_PASSWORD, ADMIN_TEST_PASSWORD } from '../constants';
import { seedDashboard, uniquePng, seedSettings } from '../helpers';

// A restore in a REAL browser and server (3.6b browser review S10): a working restore through the dialog, with its
// pinned safety backup; one refused because the safety backup can't be made (nothing changes, said in red); and
// one that fails when HOPS restarts (HOPS goes on with its data, says which backup and which step, with Details,
// and lists the backup's unpacked copy with Download and Delete); and a backup HOPS 3.1 made, added from a file and
// converted as it is restored (Task 199); and a factory reset pressed on Settings › Factory reset (3.9 b12), whose
// pinned safety backup is listed the same way. It starts its own HOPS on its own data folder (a
// restore restarts the server, which the shared test server can't survive). Synthetic data only.

const REPO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../..');

const PORT = String(Number(process.env.HOPS_TEST_PORT || '18080') + 12);
const BASE = `http://localhost:${PORT}`;

let child: ChildProcess | null = null;
let dataDir = '';
/** This spec's own HOPS's log, attached to a test that fails: it says what a restart did and where HOPS answers. */
let logFile = '';

async function startServer() {
	const log = fs.openSync(logFile, 'a');
	child = spawn(...hopsCommand(dataDir), { stdio: ['ignore', log, log] });
	fs.closeSync(log); // the child has its own copy
	await expect.poll(async () => {
		try {
			return (await fetch(`${BASE}/api/health`)).ok;
		} catch {
			return false; // not up yet
		}
	}, { message: 'the backups-restore HOPS did not start', timeout: 20_000 }).toBe(true);
}

async function stopServer() {
	const c = child;
	child = null;
	if (!c || c.exitCode !== null) return;
	const exited = new Promise((r) => c.once('exit', r));
	c.kill('SIGTERM');
	await exited;
}

test.describe.configure({ mode: 'serial' });

test.describe('restoring a backup, and a factory reset', () => {
	let ctx: BrowserContext;
	let page: Page;
	const backupsDialog = () => page.locator('#backups');
	type Listed = { backups: { name: string; reason: string; pinned: boolean }[]; startupPending?: boolean };
	const list = async () => (await (await page.request.get('/api/backups')).json()) as Listed;
	const csrf = async () => ({ 'X-CSRF-Token': (await ctx.cookies()).find((c) => c.name === 'hops_csrf')?.value ?? '' });
	const bootId = async () => (await (await page.request.get('/api/health')).json()).bootId as string;

	async function openBackups() {
		await page.goto('/settings/backups');
		await expect(backupsDialog().getByRole('button', { name: 'Create backup' })).toBeEnabled();
	}

	/** Create backup, as the button does; answers the new backup's name. */
	async function createBackup(): Promise<string> {
		const before = new Set((await list()).backups.map((b) => b.name));
		await openBackups();
		await backupsDialog().getByRole('button', { name: 'Create backup' }).click();
		await expect(page.locator('.toast', { hasText: /Created the backup from / })).toBeVisible();
		const made = (await list()).backups.find((b) => !before.has(b.name) && b.reason === 'by-you');
		expect(made, 'the new backup is listed').toBeTruthy();
		return made!.name;
	}

	/** Restore through the dialog, up to the click on Restore. */
	async function askRestore(name: string) {
		await openBackups();
		await backupsDialog().locator(`[data-backup-name="${name}"]`).getByRole('button', { name: /^Restore the backup (from|you added on) / }).click();
		const dlg = page.getByRole('dialog', { name: /^Restore the backup (from|you added on) / });
		await dlg.getByLabel('New admin password', { exact: true }).fill(ADMIN_TEST_PASSWORD);
		await dlg.getByLabel('Confirm new admin password', { exact: true }).fill(ADMIN_TEST_PASSWORD);
		await page.evaluate(() => { (window as unknown as { beforeRestore?: boolean }).beforeRestore = true; });
		await dlg.getByRole('button', { name: 'Restore', exact: true }).click();
	}

	/** Waits for a new start (a boot id other than before), then signs in again (a restore signs everyone out). */
	async function backAndSignIn(before: string) {
		await expect.poll(async () => {
			try {
				const id = await bootId();
				return typeof id === 'string' && id !== '' && id !== before;
			} catch {
				return false;
			}
		}, { timeout: 30_000 }).toBe(true);
		// The page that asked for the restore opens Settings › Backups afresh by itself once it sees HOPS back: wait for
		// that, so the test's own next page never cuts across it.
		await page.waitForFunction(() => !(window as unknown as { beforeRestore?: boolean }).beforeRestore);
		await page.waitForLoadState();
		const login = await page.request.post('/api/auth/login', { data: { password: ADMIN_TEST_PASSWORD } });
		expect(login.ok(), await login.text()).toBe(true);
		await expect.poll(async () => (await list()).startupPending, { timeout: 20_000 }).toBe(false);
	}

	async function dashboardNames() {
		const cfg = await (await page.request.get('/api/config')).json();
		return (cfg.dashboards as { name: string }[]).map((d) => d.name);
	}

	test.beforeAll(async ({ browser }) => {
		dataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'hops-restore-'));
		logFile = `${dataDir}.log`;
		seedSettings(path.join(dataDir, 'hops.db'), { 'server.port': PORT });
		await startServer();
		ctx = await browser.newContext({ baseURL: BASE, serviceWorkers: 'block', acceptDownloads: true, storageState: { cookies: [], origins: [] } });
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

	test.afterEach(async ({}, testInfo) => {
		if (testInfo.status !== testInfo.expectedStatus) await testInfo.attach("this spec's HOPS log", { path: logFile, contentType: 'text/plain' });
	});

	test.afterAll(async () => {
		await ctx?.close();
		await stopServer();
		if (dataDir) fs.rmSync(dataDir, { recursive: true });
		if (logFile && fs.existsSync(logFile)) fs.rmSync(logFile);
	});

	test('a restore through the dialog brings the backup back, after a pinned safety backup', async () => {
		await seedDashboard(page, ctx, 'Kept in the backup', '/kept', [{ stopsStatusChecks: false, id: 'kept-tab', name: 'Main', items: [] }]);
		const b1 = await createBackup();
		await seedDashboard(page, ctx, 'Made after the backup', '/after', [{ stopsStatusChecks: false, id: 'after-tab', name: 'Main', items: [] }]);
		expect(await dashboardNames()).toContain('Made after the backup');
		const before = await bootId();
		await askRestore(b1);
		await expect(backupsDialog().getByTestId('restore-status')).toContainText('HOPS is restarting to apply the backup');
		await backAndSignIn(before);
		const names = await dashboardNames();
		expect(names).toContain('Kept in the backup');
		expect(names).not.toContain('Made after the backup');
		// The list of backups stays, with the safety backup of how things were, pinned.
		const after = (await list()).backups;
		expect(after.some((b) => b.name === b1), 'the restored backup is still listed').toBe(true);
		expect(after.some((b) => b.reason === 'before-restore' && b.pinned), 'a pinned safety backup').toBe(true);
	});

	test('a restore whose safety backup can\'t be made is refused in red, and nothing changes', async () => {
		const b1 = (await list()).backups.find((b) => b.reason === 'by-you')!.name;
		const backups = path.join(dataDir, 'backups');
		const before = await bootId();
		fs.chmodSync(backups, 0o555);
		try {
			await askRestore(b1);
			const msg = backupsDialog().locator('.alert-error');
			await expect(msg).toContainText("Couldn't take a safety backup first, so nothing was restored");
			await expect(msg).not.toContainText('so nothing was restored: Couldn');
		} finally {
			fs.chmodSync(backups, 0o755);
		}
		expect(await bootId(), 'HOPS didn\'t restart').toBe(before);
		expect((await list()).backups.some((b) => b.reason === 'before-restore' && b.pinned)).toBe(true);
		expect(fs.existsSync(path.join(dataDir, 'hops.db.restore-pending')), 'nothing staged').toBe(false);
	});

	test('a restore that fails when HOPS restarts keeps the data, says which backup and step, and lists its copy', async () => {
		const b1 = (await list()).backups.find((b) => b.reason === 'by-you')!.name;
		await seedDashboard(page, ctx, 'Still here after a failed restore', '/still', [{ stopsStatusChecks: false, id: 'still-tab', name: 'Main', items: [] }]);
		const before = await bootId();
		// Staged as the dialog stages it; HOPS restarts about a second later. It is paused at once, and the staged
		// file is spoilt before it goes on, so the restart can't apply it.
		const staged = await page.request.post(`/api/backups/${encodeURIComponent(b1)}`, { headers: await csrf(), data: { password: ADMIN_TEST_PASSWORD } });
		child!.kill('SIGSTOP');
		try {
			expect(staged.status(), await staged.text()).toBe(200);
			fs.writeFileSync(path.join(dataDir, 'hops.db.restore-pending'), 'not a database');
		} finally {
			child!.kill('SIGCONT');
		}
		// Nobody was signed out: the restore didn't happen, so the sign-in from before still works (or signs in again).
		await expect.poll(async () => {
			try {
				return (await bootId()) !== before;
			} catch {
				return false;
			}
		}, { timeout: 30_000 }).toBe(true);
		const check = await (await page.request.get('/api/auth/check')).json();
		if (!check.authenticated) {
			const login = await page.request.post('/api/auth/login', { data: { password: ADMIN_TEST_PASSWORD } });
			expect(login.ok(), await login.text()).toBe(true);
		}
		expect(await dashboardNames(), 'HOPS goes on with the data it had').toContain('Still here after a failed restore');
		await openBackups();
		const failed = backupsDialog().locator('.alert-error[data-problem-kind="restore-failed"]');
		await expect(failed).toContainText(/^Couldn't restore the backup from \d{1,2} \w{3} \d{4}, \d{2}:\d{2}:\d{2} when HOPS restarted \(/);
		await expect(failed).toContainText('HOPS is still running on the data it had before.');
		// Phase 3.6c: the store's notice, kept by its cause; its copy's line names where the copy is listed.
		await expect(failed).toContainText('kept in the list on Settings › Backups as "Restore that failed", with the down-arrow button (Download) and the bin button (Delete)');
		// No Details fold (owner, 2026-12-08: "lets drop the technical details"): the technical side is in HOPS's log.
		await expect(failed.getByText('Details', { exact: true })).toHaveCount(0);
		await expect(failed.locator('pre')).toHaveCount(0);
		const kept = backupsDialog().locator('[data-damaged-copy="hops.db.restore-failed"]');
		await expect(kept).toContainText(/^Restore that failed kept from /);
		await expect(kept.getByRole('button', { name: /^Download Restore that failed kept from/ })).toBeVisible();
		await kept.getByRole('button', { name: /^Delete Restore that failed kept from/ }).click();
		await page.getByRole('dialog').getByRole('button', { name: 'Delete', exact: true }).click();
		await expect(kept).toHaveCount(0);
		expect(fs.existsSync(path.join(dataDir, 'hops.db.restore-failed'))).toBe(false);
	});

	test('a backup HOPS 3.1.0 made is added from a file and restored through the dialog, converted first (Task 199)', async () => {
		// The 3.1 backup, as the Go upgrade tests make one (store's anOldBackup): HOPS 3.1.0's own tables and what it
		// seeds by itself, then the upgrade proof's 3.1 dashboards. Its "Nested minimum" tab holds the folder "Tight",
		// holding a folder, smaller than 3.2 can draw it, so the conversion makes it bigger and moves "Beside" and
		// "Below" down to make room (the placement fix, 2cdc9215).
		const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'hops-restore-31-'));
		try {
			const old = path.join(dir, 'hops-3.1-backup.db');
			execFileSync('python3', ['-I', '-c', `
import sqlite3, sys, json, re
c = sqlite3.connect(sys.argv[1])
# Each statement as the Go tests' execScript runs it: comment lines left out, and an ALTER TABLE … ADD COLUMN
# skipped when the column is already there (3.1.0's addColumnIfMissing).
for f in sys.argv[2:4]:
    for stmt in open(f, encoding="utf-8").read().split(";\\n"):
        s = "\\n".join(l for l in stmt.split("\\n") if not l.strip().startswith("--")).strip()
        if not s:
            continue
        m = re.match(r"ALTER TABLE (\\w+) ADD COLUMN (\\w+) ", s, re.S)
        if m and c.execute("SELECT count(*) FROM pragma_table_info(?) WHERE name = ?", m.groups()).fetchone()[0]:
            continue
        c.execute(s)
exp = json.load(open(sys.argv[4], encoding="utf-8"))
doc = exp["config"]
doc.setdefault("schemaVersion", exp["schemaVersion"])
c.execute("INSERT INTO config (id, data) VALUES (1, ?)", (json.dumps(doc),))
c.commit()
c.close()
`, old,
				path.join(REPO, 'backend/internal/store/testdata/oldtables/v3.1.0.sql'),
				path.join(REPO, 'backend/internal/store/testdata/oldtables/v3.1.0-seeds.sql'),
				path.join(REPO, 'tests/prerelease/upgrade/fixtures/v3-layouts.json')]);

			const today = (await list()).backups;
			expect(today.length, 'backups from the earlier tests').toBeGreaterThan(0);
			await openBackups();
			await backupsDialog().getByLabel('Backup file to upload').setInputFiles(old);
			await expect(page.locator('.toast', { hasText: `Added "hops-3.1-backup.db". It's pinned, so HOPS keeps it until you delete it.` })).toBeVisible();
			const added = (await list()).backups.find((b) => !today.some((t) => t.name === b.name));
			expect(added, 'the 3.1 backup is listed').toBeTruthy();
			expect(added!.pinned, 'an added backup starts pinned').toBe(true);

			const before = await bootId();
			await askRestore(added!.name);
			// The restart page says the older backup is converted first.
			await expect(backupsDialog().getByTestId('restore-status')).toContainText(
				'An older HOPS made this backup, so HOPS converts it first and fetches any pictures it used from other addresses: this can take a few minutes.');
			// HOPS comes back on the port it was on, not the backup's (8080, as HOPS 3.1 was set up), which nothing else
			// uses here unless the tests run on it (owner, 2026-12-26).
			await backAndSignIn(before);

			// The backup's dashboards are back; today's are gone.
			const names = await dashboardNames();
			expect(names).toEqual(expect.arrayContaining(['Upgrade grid', 'Upgrade quiet']));
			expect(names).not.toContain('Still here after a failed restore');
			expect(names).not.toContain('Kept in the backup');

			// Round 29 (owner, 2026-12-08, "One report, not many banners"): the restore says what it did in ONE notice,
			// its report behind "Show the report", with Download and a file in the reports folder. The conversion's
			// list names the folder made bigger and what it moved down; that today's backgrounds list is kept is a line
			// of the same report, not a notice of its own.
			await openBackups();
			// Task 5.A8c (U3): it names the backup that came back by when it was made (seconds, as Settings › Backups does),
			// then when it was restored; a backup whose time isn't known: "HOPS restored a backup (when)".
			const report = page.locator('.server-notice').filter({ hasText:
				/HOPS restored (the backup from \d{1,2} \w{3} \d{4}, \d{2}:\d{2}:\d{2}( \(Before [^)]*\))? on|a backup \() ?\d{1,2} \w{3} \d{4}, \d{2}:\d{2}\)?: / });
			await expect(report).toHaveCount(1);
			await expect(report).toContainText(/The same report is in the file "hops-restore-report-\d{4}-\d{2}-\d{2}_\d{2}-\d{2}-\d{2}Z\.txt", in the reports folder of HOPS's data folder \(About HOPS, ⓘ in the top bar, shows where\)\./);
			await expect(page.locator('.server-notice').filter({ hasText: 'changed how it stores your data' })).toHaveCount(0);
			await expect(page.locator('.server-notice').filter({ hasText: 'was made before backups held the backgrounds list' })
				.filter({ hasNotText: 'HOPS restored ' })).toHaveCount(0);
			await report.getByText('Show the report', { exact: true }).click();
			const grown = report.locator('details.list li').filter({ hasText: '"Tight"' }).filter({ hasText: 'so it is now bigger' });
			await expect(grown).toHaveCount(1);
			await expect(grown).toContainText('Beside');
			await expect(grown).toContainText('Below');
			await expect(report.locator('details.list li').filter({ hasText:
				"was made before backups held the backgrounds list, so Settings › Backgrounds keeps today's list" })).toHaveCount(1);
			// Download gives the same report as a text file, named as the file in the reports folder.
			const [download] = await Promise.all([page.waitForEvent('download'), report.getByRole('button', { name: 'Download' }).click()]);
			expect(download.suggestedFilename()).toMatch(/^hops-restore-report-\d{4}-\d{2}-\d{2}-\d{6}\.txt$/);
			const text = fs.readFileSync(await download.path(), 'utf8');
			// Round 30 (R29-3): the file says its moment exactly as the notice does (to the minute, no zone name).
			const shown = (await report.textContent())!.match(/(HOPS restored .*?): (nothing|\d+ things?) /)![1];
			expect(text.startsWith(`${shown}: `), `the file's lead says "${shown}"`).toBe(true);
			expect(text).toContain('\nNothing to do\n');

			// Today's backups and their pins stay listed, and the safety backup of how things were is pinned.
			const after = (await list()).backups;
			for (const b of [...today, added!]) {
				const now = after.find((a) => a.name === b.name);
				expect(now, `${b.name} is still listed`).toBeTruthy();
				expect(now!.pinned, `${b.name} keeps its pin`).toBe(b.pinned);
			}
			const safety = after.filter((b) => b.reason === 'before-restore' && !today.some((t) => t.name === b.name));
			expect(safety.length, 'one new safety backup').toBe(1);
			expect(safety[0].pinned, 'the safety backup is pinned').toBe(true);
		} finally {
			fs.rmSync(dir, { recursive: true });
		}
	});

	test('a factory reset leaves only Sample 3.2 and Admin tools 3.2, keeps your icon, and lists its pinned safety backup', async () => {
		await seedDashboard(page, ctx, 'Gone after the reset', '/gone-after-reset', [{ stopsStatusChecks: false, id: 'gone-tab', name: 'Main', items: [] }]);
		const up = await page.request.post('/api/icons/upload', {
			headers: await csrf(),
			multipart: { name: 'Kept through the reset', file: { name: 'kept.png', mimeType: 'image/png', buffer: uniquePng() } }
		});
		expect(up.status(), await up.text()).toBe(200);
		const iconRef = ((await up.json()) as { entry: { ref: string } }).entry.ref;
		const before = new Set((await list()).backups.map((b) => b.name));

		await page.goto('/settings/reset');
		await page.getByRole('button', { name: 'Factory reset', exact: true }).click();
		const ask = page.getByRole('dialog', { name: 'Reset all dashboards to the starting ones?' });
		await ask.getByRole('button', { name: 'Reset all dashboards', exact: true }).click();
		await expect(page.locator('.toast', { hasText: 'Reset the dashboards to Sample 3.2 and Admin tools 3.2' })).toBeVisible();

		// Settings › Dashboards lists only the two starting dashboards (Admin tools 3.2 with its Admin only mark).
		await page.goto('/settings/dashboards');
		const rows = page.locator('[data-dashboard-row] .row-title');
		await expect(rows).toHaveText(['Sample 3.2', 'Admin tools 3.2 Admin only']);

		// Your icon is still on Settings › Icons.
		await page.goto('/settings/icons');
		const icons = page.getByRole('list', { name: 'Icons', exact: true });
		await expect(icons).toBeVisible();
		await page.getByRole('searchbox', { name: 'Search', exact: true }).fill('Kept through the reset');
		await expect(icons.locator(`:scope > li[data-picture-ref="${iconRef}"]`)).toBeVisible();

		// Settings › Backups lists the pinned "Before a factory reset" backup.
		const made = (await list()).backups.filter((b) => !before.has(b.name));
		expect(made.map((b) => b.reason), 'one new backup, the safety backup before the reset').toEqual(['before-factory-reset']);
		await openBackups();
		const row = backupsDialog().locator(`[data-backup-name="${made[0].name}"]`);
		await expect(row.locator('.backup-meta')).toContainText('Before a factory reset');
		await expect(row.getByTestId('backup-pinned')).toBeVisible();
	});
});
