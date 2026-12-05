import { test, expect, type Page, type BrowserContext } from './fixtures';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';
import { getCsrfToken } from '../helpers';
import { RELEASE } from '../hops-bin';

// Nothing in the backups folder is hidden, on a REAL HOPS (its list, its leftover Delete with CSRF and body, and the
// page reading them), not only with a mocked list:
// - a backup file HOPS has no details of (a copy put in the folder by hand) is listed below the backups by its file
//   name, with Delete only, and Delete asks first and removes the file;
// - a backup whose file has gone says so on its row; Restore, Download and the pin are dimmed, and Delete takes it
//   off the list.
// Synthetic data only: two backups this spec makes on the shared test server, and a copy of one of them.

type Listed = { backups: { name: string; reason: string; fileMissing?: boolean }[]; leftovers: { backupFiles: { name: string }[] } };

/** The shared test server's backups folder (start-test-server.sh writes where its database is). */
function backupsFolder(): string {
	const port = process.env.HOPS_TEST_PORT || '18080';
	const info = path.join(process.env.TMPDIR || os.tmpdir(), `hops-prerelease-data-${port}.json`);
	if (!fs.existsSync(info)) throw new Error(`${info} is missing: the test server was not started by start-test-server.sh`);
	const db = JSON.parse(fs.readFileSync(info, 'utf8')).db as string;
	return path.join(path.dirname(db), 'backups');
}

async function list(page: Page): Promise<Listed> {
	const r = await page.request.get('/api/backups');
	expect(r.status(), await r.text()).toBe(200);
	return (await r.json()) as Listed;
}

/** Create backup, as the button does; answers the new backup's name. */
async function makeBackup(page: Page, context: BrowserContext): Promise<string> {
	const before = new Set((await list(page)).backups.map((b) => b.name));
	const r = await page.request.post('/api/backups', { headers: { 'X-CSRF-Token': await getCsrfToken(context) }, data: { reason: 'by-you' } });
	expect(r.status(), await r.text()).toBe(200);
	const made = (await list(page)).backups.find((b) => !before.has(b.name));
	expect(made, 'the new backup is listed').toBeTruthy();
	return made!.name;
}

// A name no backup HOPS makes has: its date is long before any test run.
const COPY = 'hops-backup-2001-02-03_04-05-06Z_manual.db.gz';

test.describe('backups: files with no details and backups whose file is gone', () => {
	test.afterAll(() => {
		const copy = path.join(backupsFolder(), COPY);
		if (fs.existsSync(copy)) fs.rmSync(copy);
	});

	test('a copied-in backup file is listed with Delete; a backup whose file is gone says so and can only be deleted', async ({ page, context }) => {
		const folder = backupsFolder();
		const kept = await makeBackup(page, context);
		const gone = await makeBackup(page, context);
		fs.copyFileSync(path.join(folder, kept), path.join(folder, COPY));
		fs.rmSync(path.join(folder, gone));

		await page.goto('/settings/backups');
		const panel = page.locator('#backups');

		// The file with no details: below the backups, with the line saying what these are, and Delete only.
		const leftover = panel.locator(`[data-leftover-backup="${COPY}"]`);
		await expect(leftover).toBeVisible();
		await expect(leftover).toContainText("not in HOPS's list of backups");
		await expect(panel.getByTestId('leftover-backups-intro')).toContainText("Files in the backups folder that aren't in the list above.");
		const firstBackup = panel.locator('[data-backup-name]').first();
		expect(await firstBackup.evaluate((a, b) => !!(a.compareDocumentPosition(b!) & Node.DOCUMENT_POSITION_FOLLOWING), await leftover.elementHandle())).toBe(true);
		await expect(leftover.getByRole('button', { name: /^Restore/ })).toHaveCount(0);

		// The backup whose file is gone: said on its row; Restore, Download and the pin dimmed.
		const missing = panel.locator(`[data-backup-name="${gone}"]`);
		await expect(missing.getByTestId('backup-file-missing')).toContainText("This backup's file isn't in HOPS's backups folder, so it can't be restored or downloaded.");
		await expect(missing.getByRole('button', { name: /^Restore the backup from / })).toBeDisabled();
		await expect(missing.getByRole('button', { name: /^Download the backup from / })).toBeDisabled();
		await expect(missing.getByRole('link', { name: /^Download/ })).toHaveCount(0);
		await expect(missing.getByRole('button', { name: /^Pin the backup from / })).toBeDisabled();
		// The backup whose file is still there keeps its buttons.
		await expect(panel.locator(`[data-backup-name="${kept}"]`).getByRole('button', { name: /^Restore the backup from / })).toBeEnabled();

		// Delete on the file with no details: asked first, by its name in quotes; then the file is gone from disk.
		await leftover.getByRole('button', { name: `Delete "${COPY}"` }).click();
		const ask = page.locator('[aria-labelledby="confirm-title"]');
		await expect(ask).toContainText(`Delete "${COPY}"?`);
		await ask.getByRole('button', { name: 'Delete', exact: true }).click();
		await expect(page.locator('.toast', { hasText: `Deleted "${COPY}"` })).toBeVisible();
		await expect(leftover).toHaveCount(0);
		expect(fs.existsSync(path.join(folder, COPY))).toBe(false);
		expect(fs.existsSync(path.join(folder, kept)), 'the backup it was copied from is untouched').toBe(true);

		// Delete on the backup whose file is gone: the question says only its line goes; then it is off the list.
		await missing.getByRole('button', { name: /^Delete the backup from / }).click();
		await expect(ask).toContainText("Its file is already gone from HOPS's backups folder; this only takes it off the list.");
		await ask.getByRole('button', { name: 'Delete', exact: true }).click();
		await expect(missing).toHaveCount(0);
		const after = await list(page);
		expect(after.backups.some((b) => b.name === gone)).toBe(false);
		expect(after.backups.some((b) => b.name === kept)).toBe(true);
		expect(after.leftovers.backupFiles.some((f) => f.name === COPY)).toBe(false);
	});
});

// The look-only preview (a -tags dev build: the shared test server is one) says at the top of Settings › Backups that
// backups work but a backup can't be restored yet (owner checkpoint 2026-12-05: proved in a real browser). A release
// build has no look-only preview, so there the banner must not be shown at all.
test.describe('backups: the look-only banner', () => {
	test('the banner at the top of Settings › Backups says backups work and a backup can\'t be restored yet', async ({ page }) => {
		await page.goto('/settings/backups');
		const panel = page.locator('#backups');
		await expect(panel).toBeVisible();
		const banner = page.locator('[data-notice-id="look-only-preview"]');
		if (RELEASE) {
			await expect(banner).toHaveCount(0);
			return;
		}
		await expect(banner).toBeVisible();
		await expect(banner).toContainText('Look-only preview: while HOPS moves to its new storage, only ');
		await expect(banner).toContainText("settings and backups work; everything else is switched off, and a backup can't be restored yet.");
		// At the top: above the backups panel, and on screen without scrolling.
		const b = (await banner.boundingBox())!;
		const p = (await panel.boundingBox())!;
		expect(b.y + b.height, 'the banner is above the backups panel').toBeLessThanOrEqual(p.y);
		expect(b.y, 'the banner is on screen when the page opens').toBeLessThan(page.viewportSize()!.height);
	});
});
