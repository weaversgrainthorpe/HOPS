import { test, expect, type Page, type BrowserContext } from './fixtures';
import { execFileSync } from 'node:child_process';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';
import { getCsrfToken, settingNow, putSettingBack, type SettingWas } from '../helpers';

// Backup retention and the backups additions, in a REAL browser and server:
// - Number of backups kept works (Settings › Global settings › Backups, Task 172), the Backups page says what is kept,
//   and "Clean up now" previews what it would delete, with reasons, before deleting;
// - a backup downloads as a file;
// - a valid uploaded backup is listed (not restored); an invalid one shows a visible reason.
// Synthetic data only.

const backupsDialog = (page: Page) => page.locator('#backups');

async function openBackups(page: Page) {
	await page.goto('/settings/backups');
	await expect(backupsDialog(page).locator('.backup-item').first()).toBeVisible();
}

async function list(page: Page) {
	return (await (await page.request.get('/api/backups')).json()) as {
		backups: { name: string; pinned: boolean; damaged?: boolean }[];
		retention: { count: number; unreadable?: boolean };
	};
}

/** n automatic backups, through real saves: each dashboard create and delete takes one. */
async function makeAutomaticBackups(page: Page, context: BrowserContext, n: number) {
	for (let i = 0; i < n; i += 2) {
		const csrf = await getCsrfToken(context);
		const p = `bk${Date.now().toString(36)}${i}`;
		const c = await page.request.post('/api/dashboards', { headers: { 'X-CSRF-Token': csrf }, data: { name: `Backups ${p}`, path: `/${p}` } });
		expect(c.status(), await c.text()).toBe(200);
		const { id, revision } = await c.json();
		const d = await page.request.delete(`/api/dashboards/${id}?revision=${revision}`, { headers: { 'X-CSRF-Token': csrf } });
		expect(d.status(), await d.text()).toBe(200);
	}
}

test.describe('backups: retention, download, upload', () => {
	let keepBefore: SettingWas | null = null;

	test.afterEach(async ({ page }) => {
		if (keepBefore) await putSettingBack(page, keepBefore);
		keepBefore = null;
	});

	test('Number of backups kept works: the page says so, and Clean up now previews before deleting', async ({ page, context }) => {
		keepBefore = await settingNow(page, 'backup.count');
		await makeAutomaticBackups(page, context, 8);

		// Set it in Settings › Global settings › Backups, as the admin would.
		await page.goto('/settings/global');
		const input = page.getByLabel('Number of backups kept', { exact: true });
		await expect(input).toBeVisible();
		await input.fill('3');
		const row = page.locator('.row').filter({ has: input });
		const saved = page.waitForResponse((r) => r.request().method() === 'PUT' && r.url().includes('/api/settings/backup.count'));
		await row.getByRole('button', { name: 'Save', exact: true }).click();
		expect((await saved).status()).toBe(200);
		expect((await list(page)).retention.count).toBe(3);

		await openBackups(page);
		const dlg = backupsDialog(page);
		// Task 187: "HOPS keeps every backup you pin, plus your newest N others."
		await expect(dlg.getByTestId('backup-retention')).toContainText('HOPS keeps every backup you pin, plus your newest 3 others. Change 3 in Settings › Global settings › Backups.');
		await expect(dlg.getByRole('link', { name: 'Settings › Global settings › Backups' })).toHaveAttribute('href', '/settings/global#backups');

		await dlg.getByRole('button', { name: /Clean up now/ }).click();
		const preview = dlg.getByRole('region', { name: 'Clean up preview' });
		await expect(preview).toContainText('would be deleted, because HOPS keeps every backup you pin, plus your newest 3 others');
		await expect(preview).toContainText('Pinned backups are never deleted.');
		const before = await list(page);
		const auto = before.backups.filter((b) => !b.pinned);
		expect(auto.length).toBeGreaterThan(3);
		// Nothing is deleted by the preview.
		expect((await list(page)).backups.length).toBe(before.backups.length);
		await preview.getByRole('button', { name: /^Delete/ }).click();
		await expect(page.locator('.toast', { hasText: /Deleted \d+ backups?/ })).toBeVisible();
		const after = await list(page);
		// The newest 3 that aren't pinned stay; pinned ones don't count and are untouched (Task 187).
		expect(after.backups.filter((b) => !b.pinned && !b.damaged).length).toBe(3);
		expect(after.backups.filter((b) => b.pinned).length).toBe(before.backups.filter((b) => b.pinned).length);
		// With nothing left to delete, Clean up now goes from the page.
		await openBackups(page);
		await expect(dlg.getByRole('button', { name: /Clean up now/ })).toHaveCount(0);
	});

	test('a backup downloads as one archive (.zip)', async ({ page }) => {
		await openBackups(page);
		const dlg = backupsDialog(page);
		const name = (await dlg.locator('.backup-item').first().getAttribute('data-backup-name'))!;
		const download = page.waitForEvent('download');
		await dlg.locator(`[data-backup-name="${name}"]`).getByRole('link', { name: /^Download the backup from / }).click();
		const d = await download;
		// Named with its made time to the second, in the HOPS time zone, as its row shows it (owner 2026-12-05).
		const shown = (await dlg.locator(`[data-backup-name="${name}"] .backup-when`).textContent())!.trim();
		const m = d.suggestedFilename().match(/^hops-backup-\d{4}-\d{2}-\d{2}-(\d{2})(\d{2})(\d{2})\.zip$/);
		expect(m, d.suggestedFilename()).not.toBeNull();
		expect(shown.endsWith(`${m![1]}:${m![2]}:${m![3]}`), `${shown} / ${d.suggestedFilename()}`).toBe(true);
		const file = await d.path();
		expect(fs.readFileSync(file).subarray(0, 4).toString('latin1')).toBe('PK\u0003\u0004');
	});

	test('a backup taken while signed in downloads with no sign-in and no server secret in it', async ({ page, context }) => {
		// Signed in (the shared session); a CSRF-checked request makes sure the CSRF key exists.
		const session = (await context.cookies()).find((c) => c.name === 'hops_session')?.value ?? '';
		expect(session, 'signed in').not.toBe('');
		await openBackups(page);
		const dlg = backupsDialog(page);
		await dlg.getByRole('button', { name: 'Create backup' }).click();
		// The new backup is named by its date, as its row names it (Task 187 review F2).
		await expect(page.locator('.toast', { hasText: /Created the backup from / })).toBeVisible();
		const name = (await list(page)).backups.find((b) => b.name.endsWith('_manual.db.gz'))!.name;
		await expect(dlg.locator(`.backup-item[data-backup-name="${name}"]`)).toBeVisible();
		const download = page.waitForEvent('download');
		await dlg.locator(`[data-backup-name="${name}"]`).getByRole('link', { name: /^Download the backup from / }).click();
		const file = await (await download).path();
		// Python (isolated mode) reads the archive's database: row counts, and the raw bytes for
		// the cookie value and its SHA-256 (how the session is stored).
		const out = execFileSync('python3', ['-I', '-c', `
import sys, zipfile, sqlite3, tempfile, os, hashlib, json
raw = zipfile.ZipFile(sys.argv[1]).read("hops.db")
fd, p = tempfile.mkstemp(suffix=".db"); os.write(fd, raw); os.close(fd)
c = sqlite3.connect(p)
counts = {t: c.execute("SELECT COUNT(*) FROM " + t).fetchone()[0] for t in ("sessions", "server_secrets", "admin")}
dashboards = c.execute("SELECT COUNT(*) FROM dashboards").fetchone()[0]
c.close(); os.remove(p)
tok = sys.argv[2].encode()
print(json.dumps({"counts": counts, "dashboards": dashboards, "token": tok in raw, "hash": hashlib.sha256(tok).hexdigest().encode() in raw}))
`, file, session], { encoding: 'utf8' });
		const r = JSON.parse(out);
		// No sign-in, no server secret, and no admin row at all: the admin password is never in a backup (Task 187),
		// and since the data rework a backup holds nothing about the admin.
		expect(r.counts).toEqual({ sessions: 0, server_secrets: 0, admin: 0 });
		expect(r.dashboards, 'the dashboards are in it').toBeGreaterThan(0);
		expect(r.token, 'the session cookie value is not in the file').toBe(false);
		expect(r.hash, 'the stored form of the session is not in the file').toBe(false);
		// This browser is still signed in: only the copy was scrubbed.
		expect((await (await page.request.get('/api/auth/check')).json()).authenticated).toBe(true);
	});

	test('a valid uploaded backup is listed; an invalid one shows why it was refused', async ({ page }) => {
		const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'hops-upload-'));
		try {
			await openBackups(page);
			const dlg = backupsDialog(page);
			// A valid one: a backup downloaded from this HOPS. HOPS refuses a backup it already lists (owner checkpoint
			// 2026-12-05), so this one holds a dashboard no other backup has, and its own row is deleted before it is
			// added back.
			const csrf = { 'X-CSRF-Token': await getCsrfToken(page.context()) };
			const p = `up${Date.now().toString(36)}`;
			const dash = await page.request.post('/api/dashboards', { headers: csrf, data: { name: `Upload ${p}`, path: `/${p}` } });
			expect(dash.status(), await dash.text()).toBe(200);
			const { id: dashId, revision: dashRevision } = await dash.json();
			const before = new Set((await list(page)).backups.map((b) => b.name));
			const made = await page.request.post('/api/backups', { headers: csrf, data: { reason: 'by-you' } });
			expect(made.status(), await made.text()).toBe(200);
			const name = (await list(page)).backups.find((b) => !before.has(b.name))!.name;
			const bytes = await (await page.request.get(`/api/backups/${encodeURIComponent(name)}`)).body();
			const good = path.join(dir, 'my-hops.zip');
			fs.writeFileSync(good, bytes);
			// While its backup is listed, adding it is refused, naming that backup to the second; nothing is added.
			await page.reload();
			await expect(dlg.locator('.backup-item').first()).toBeVisible();
			const listed = (await list(page)).backups.length;
			await dlg.getByLabel('Backup file to upload').setInputFiles(good);
			await expect(dlg.getByTestId('backup-already-had')).toHaveText(/^\s*HOPS already has this backup, so there is nothing to do and nothing was added\. In the list of backups on this page it is the one from [^()]*\d\d:\d\d:\d\d \(You made it\)\.\s*$/);
			await expect(dlg.locator('.action-error')).toHaveCount(0);
			expect((await list(page)).backups.length).toBe(listed);
			// Once that backup is deleted, the same file is added.
			const gone = await page.request.delete(`/api/backups/${encodeURIComponent(name)}`, { headers: csrf });
			expect(gone.status(), await gone.text()).toBe(200);
			await page.reload();
			await expect(dlg.locator('.backup-item').first()).toBeVisible();
			const n = (await list(page)).backups.length;
			// Task 174, then 187: the button says it only adds, with its own line naming it.
			await expect(dlg.getByRole('button', { name: 'Add a backup from a file' })).toBeVisible();
			await expect(dlg.getByTestId('backup-add-hint')).toHaveText(/^\s*Add a backup from a file puts a backup you downloaded earlier into the list\. Nothing is restored until you click the circular-arrow button \(Restore\) on its row\.\s*$/);
			await dlg.getByLabel('Backup file to upload').setInputFiles(good);
			// An added backup starts pinned (Task 187): kept until you delete it, and not counted.
			await expect(page.locator('.toast', { hasText: `Added "my-hops.zip". It's pinned, so HOPS keeps it until you delete it.` })).toBeVisible();
			const uploaded = dlg.locator('.backup-item[data-backup-name$="_uploaded.db.gz"]').first();
			await expect(uploaded).toBeVisible();
			await expect(uploaded).toContainText('Added from a file');
			await expect(uploaded).toHaveAttribute('data-pinned', 'true');
			expect((await list(page)).backups.length).toBe(n + 1);

			// Not a database at all.
			const text = path.join(dir, 'notes.db');
			fs.writeFileSync(text, 'these are my notes, not a database');
			await dlg.getByLabel('Backup file to upload').setInputFiles(text);
			await expect(dlg.locator('.action-error')).toContainText("This file can't be used as a backup: this file is not a HOPS backup. Nothing was stored.");
			// A SQLite database that isn't HOPS's.
			const other = path.join(dir, 'other.db');
			execFileSync('python3', ['-c', 'import sqlite3,sys; c=sqlite3.connect(sys.argv[1]); c.execute("CREATE TABLE recipes (id INTEGER PRIMARY KEY, name TEXT)"); c.commit()', other]);
			await dlg.getByLabel('Backup file to upload').setInputFiles(other);
			await expect(dlg.locator('.action-error')).toContainText("This file can't be used as a backup: this file is not a HOPS backup. Nothing was stored.");
			await expect(dlg.locator('.action-error')).not.toContainText("Couldn't upload the backup");
			expect((await list(page)).backups.length).toBe(n + 1);

			// Clean up after ourselves: the uploaded backup is protected, so delete it here.
			const up = (await list(page)).backups.find((b) => b.name.endsWith('_uploaded.db.gz'))!;
			const del = await page.request.delete(`/api/backups/${encodeURIComponent(up.name)}`, { headers: { 'X-CSRF-Token': await getCsrfToken(page.context()) } });
			expect(del.status()).toBe(200);
			const delDash = await page.request.delete(`/api/dashboards/${dashId}?revision=${dashRevision}`, { headers: csrf });
			expect(delDash.status(), await delDash.text()).toBe(200);
		} finally {
			fs.rmSync(dir, { recursive: true, force: true });
		}
	});
});
