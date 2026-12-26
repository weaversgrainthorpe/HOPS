import { test, expect, type Page, type BrowserContext } from './fixtures';
import { hopsCommand } from '../hops-bin';
import { spawn, execFileSync, type ChildProcess } from 'node:child_process';
import * as fs from 'node:fs';
import { createHash } from 'node:crypto';
import * as os from 'node:os';
import * as path from 'node:path';
import { fileURLToPath } from 'node:url';
import { ADMIN_INITIAL_PASSWORD, ADMIN_TEST_PASSWORD } from '../constants';
import { seedDashboard, seedSettings } from '../helpers';
import type { PictureList, Tab as WireTab } from '../../../frontend/src/lib/generated/wire';

// Option B): backups keep their images, in a REAL browser and server. This starts its own
// HOPS on its own data directory (a restore restarts the server, which the shared test server
// can't survive):
// - delete an icon, restore a backup from before the delete, and the image displays again;
// - a backup downloads as a .zip that holds the image and a manifest;
// - an uploaded archive, restored, brings its images back even when HOPS no longer has them;
// - a tampered picture in an added archive is left out and said, a broken archive is refused, a legacy .db is added;
// - a restore gives back the exact version of a picture; a picture file nothing knows is cleared only after a preview.
// On the new tables since rework 3.6b: one pictures folder named by fingerprint, no attic.
// Synthetic data only: a fresh data directory and a generated 1×1 PNG.

const REPO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../..');
const PORT = String(Number(process.env.HOPS_TEST_PORT || '18080') + 11);
const BASE = `http://localhost:${PORT}`;

const PNG = Buffer.from(
	'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==',
	'base64'
);

let child: ChildProcess | null = null;
let dataDir = '';
let workDir = '';

async function startServer() {
	child = spawn(...hopsCommand(dataDir), { stdio: 'ignore' });
	const deadline = Date.now() + 20_000;
	for (;;) {
		try {
			if ((await fetch(`${BASE}/api/health`)).ok) return;
		} catch { /* not up yet */ }
		if (Date.now() > deadline) throw new Error('the backup-images HOPS did not start');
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

/** Python (isolated mode) on a file, for zip inspection and tampering. */
function py(script: string, ...args: string[]): string {
	return execFileSync('python3', ['-I', '-c', script, ...args], { encoding: 'utf8' });
}

function zipNames(file: string): string[] {
	return JSON.parse(py('import sys,json,zipfile; print(json.dumps(zipfile.ZipFile(sys.argv[1]).namelist()))', file));
}

test.describe.configure({ mode: 'serial' });

test.describe('backups keep their images', () => {
	let ctx: BrowserContext;
	let page: Page;
	let iconUrl = '';
	let iconFile = '';
	let beforeDelete = '';
	let archivePath = '';
	const dashName = 'Images e2e';
	const dashPath = '/imgs';

	const csrf = async () => ({ 'X-CSRF-Token': (await ctx.cookies()).find((c) => c.name === 'hops_csrf')?.value ?? '' });
	const backupsDialog = () => page.locator('#backups');
	type Listed = { backups: { name: string }[]; leftovers: { pictureFiles: { name: string }[]; pictureFilesError?: string } };
	const list = async () => (await (await page.request.get('/api/backups')).json()) as Listed;
	// HOPS's pictures folder holds each picture once, named by its fingerprint (rework 3.4): pictures/<sha256>.<ext>.
	const pictureFile = (name: string) => path.join(dataDir, 'pictures', name);
	const liveFile = () => pictureFile(iconFile);

	async function openBackups(waitForItems = true) {
		await page.goto('/settings/backups');
		if (waitForItems) await expect(backupsDialog().locator('.backup-item').first()).toBeVisible();
		else await expect(backupsDialog().getByRole('button', { name: 'Create backup' })).toBeEnabled();
	}

	/** Restore through the dialog; HOPS starts itself again (same process, no service manager). */
	async function restoreViaUI(name: string) {
		const before = (await (await page.request.get('/api/health')).json()).bootId as string;
		expect(before, 'the server says which start it is').toMatch(/^[0-9a-f]{16}$/);
		await openBackups();
		await backupsDialog().locator(`[data-backup-name="${name}"]`).getByRole('button', { name: /^Restore the backup from / }).click();
		// Task 187: the Restore dialog asks for the new admin password (the same one, so signing in again works).
		const dlg = page.getByRole('dialog', { name: /^Restore the backup from / });
		await dlg.getByLabel('New admin password', { exact: true }).fill(ADMIN_TEST_PASSWORD);
		await dlg.getByLabel('Confirm new admin password', { exact: true }).fill(ADMIN_TEST_PASSWORD);
		await dlg.getByRole('button', { name: 'Restore', exact: true }).click();
		// The page waits for the new start (Task 62): its status line says so (as backups-safety).
		await expect(backupsDialog().getByTestId('restore-status')).toContainText('HOPS is restarting to apply the backup');
		// Back by itself: a fresh start (a new boot id; comparing uptimes missed a restart that followed
		// another quickly) while the very same process is still running.
		await expect.poll(async () => {
			try {
				const id = (await (await page.request.get('/api/health')).json()).bootId as string;
				return typeof id === 'string' && id !== '' && id !== before;
			} catch {
				return false;
			}
		}, { timeout: 20000 }).toBe(true);
		expect(child!.exitCode, 'HOPS restarted in place, never exited').toBeNull();
		// A backup never holds a sign-in, so a restore signs everyone out: sign in again.
		const check = await (await page.request.get('/api/auth/check')).json();
		expect(check.authenticated, 'the restore signed this browser out').toBe(false);
		const login = await page.request.post('/api/auth/login', { data: { password: ADMIN_TEST_PASSWORD } });
		expect(login.ok(), await login.text()).toBe(true);
		// The new start makes its start-up backup in the background (Task 199, B1): wait until the list says it is
		// made, so a count read next is the settled one, not one the start-up backup then joins.
		await expect.poll(async () => (await (await page.request.get('/api/backups')).json()).startupPending, {
			message: "the restored HOPS's start-up backup is still being made",
			timeout: 20000
		}).toBe(false);
	}

	async function dashboard() {
		const cfg = await (await page.request.get('/api/config')).json();
		return cfg.dashboards.find((d: { name: string }) => d.name === dashName) as { id: string; revision: number } | undefined;
	}

	/** Uploads an icon (the one door, rework 3.4): its pointer ("yours:<id>") and its address. */
	async function uploadIcon(name: string, file: string, bytes: Buffer) {
		const up = await page.request.post('/api/icons/upload', {
			headers: await csrf(),
			multipart: { name, file: { name: file, mimeType: 'image/png', buffer: bytes } }
		});
		expect(up.status(), await up.text()).toBe(200);
		const added = (await up.json()) as { entry: { ref: string; address: string } };
		return { ref: added.entry.ref, url: added.entry.address };
	}

	/** Deletes the uploaded icon at url although a tile uses it (the one list, rework 3.4: found among yours by its
	 *  address, deleted by its pointer; ?clear=1 is "Delete anyway", which leaves the tile with no icon). */
	async function deleteIcon(url: string) {
		const r = await page.request.get('/api/icons?source=yours&size=200');
		expect(r.status(), await r.text()).toBe(200);
		const icon = ((await r.json()) as PictureList).rows.find((i) => i.entry.address === url);
		expect(icon, 'the uploaded icon is listed').toBeTruthy();
		const del = await page.request.delete(`/api/icons/${encodeURIComponent(icon!.entry.ref)}?clear=1`, { headers: await csrf() });
		expect(del.status(), await del.text()).toBe(200);
	}
	const deleteUploadedIcon = () => deleteIcon(iconUrl);

	/** The icon is among yours (by its address). */
	async function iconListed(url: string) {
		const r = await page.request.get('/api/icons?source=yours&size=200');
		expect(r.status(), await r.text()).toBe(200);
		return ((await r.json()) as PictureList).rows.some((i) => i.entry.address === url);
	}

	/** The tile's image on the dashboard at urlPath shows; answers its address. */
	async function expectTileImageShows(urlPath = dashPath, src = iconUrl) {
		await page.goto(urlPath);
		const img = page.locator(`img[src="${src}"]`).first();
		await expect(img).toBeVisible();
		await expect.poll(() => img.evaluate((el: HTMLImageElement) => el.complete && el.naturalWidth > 0)).toBe(true);
	}

	test.beforeAll(async ({ browser }) => {
		dataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'hops-images-'));
		workDir = fs.mkdtempSync(path.join(os.tmpdir(), 'hops-images-work-'));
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

		// A fresh install's pictures folder reads fine and holds nothing left over: never a false "couldn't look"
		// error (pentest 2026-10-27 Info, for what was the attic then).
		const fresh = await list();
		expect(fresh.leftovers.pictureFilesError, 'no false leftover-pictures error on a fresh install').toBeUndefined();
		expect(fresh.leftovers.pictureFiles).toEqual([]);
		await openBackups(false);
		await expect(backupsDialog().getByTestId('leftover-pictures-error')).toHaveCount(0);

		// An uploaded icon, used by a tile on a dashboard.
		const uploaded = await uploadIcon('Synthetic router', 'router.png', PNG);
		iconUrl = uploaded.url;
		iconFile = iconUrl.replace(/^\/pictures\//, '');
		expect(fs.existsSync(liveFile()), 'the icon is in the pictures folder').toBe(true);
		// The dashboard, seeded in the wire form: the tile points at the uploaded icon ("yours:<id>").
		const p = 'imgs';
		const tabs: WireTab[] = [{ stopsStatusChecks: false, id: `${p}-tab`, name: 'Main', items: [
			{ id: `${p}-t1`, kind: 'link', name: 'Router', icon: uploaded.ref, size: 'small', placement: { x: 0, y: 0 },
				link: { statusCheck: false, url: 'https://router.example.lan/', openMode: 'newtab' } }
		] }];
		await seedDashboard(page, ctx!, dashName, dashPath, tabs);
		await expectTileImageShows();
	});

	test.afterAll(async () => {
		await ctx?.close();
		await stopServer();
		if (dataDir) fs.rmSync(dataDir, { recursive: true, force: true });
		if (workDir) fs.rmSync(workDir, { recursive: true, force: true });
	});

	test('delete an icon, restore a backup from before the delete, and the image displays', async () => {
		// The backup from before the delete.
		await openBackups();
		await backupsDialog().getByRole('button', { name: 'Create backup' }).click();
		await expect(page.locator('.toast', { hasText: /Created ("|the backup)/ })).toBeVisible();
		beforeDelete = (await list()).backups.find((b) => b.name.endsWith('_manual.db.gz'))!.name;

		// Delete the icon (confirmed although in use) and the dashboard that used it.
		await deleteUploadedIcon();
		const d = (await dashboard())!;
		const dd = await page.request.delete(`/api/dashboards/${d.id}?revision=${d.revision}`, { headers: await csrf() });
		expect(dd.status(), await dd.text()).toBe(200);

		// Gone from your icons, but its file is kept, not destroyed: the backup from before the delete still uses it.
		expect(await iconListed(iconUrl)).toBe(false);
		expect(fs.existsSync(liveFile()), 'the deleted icon is kept while a backup uses it').toBe(true);
		// Kept only for the backup: its address answers not found, as 3.1's did (owner, 2026-12-05).
		expect((await page.request.get(iconUrl)).status(), "the deleted icon's address").toBe(404);
		// Task 187: nothing about kept pictures is shown on a line of its own: a picture a backup uses is no leftover.
		expect((await list()).leftovers.pictureFiles).toEqual([]);
		await openBackups();
		await expect(backupsDialog().getByRole('button', { name: 'Delete leftover pictures' })).toHaveCount(0);

		await restoreViaUI(beforeDelete);
		expect(await dashboard(), 'the restored data is live').toBeTruthy();
		expect(await iconListed(iconUrl), 'the icon is back among yours').toBe(true);
		expect(fs.existsSync(liveFile())).toBe(true);
		expect((await page.request.get(iconUrl)).status(), "the restored icon's address").toBe(200);
		await expectTileImageShows();
	});

	test('a backup downloads as a .zip holding the image and a manifest', async () => {
		await openBackups();
		const download = page.waitForEvent('download');
		await backupsDialog().locator(`[data-backup-name="${beforeDelete}"]`).getByRole('link', { name: /^Download the backup from / }).click();
		const dl = await download;
		expect(dl.suggestedFilename()).toMatch(/^hops-backup-\d{4}-\d{2}-\d{2}-\d{6}\.zip$/); // the one namer (owner 2026-12-05)
		archivePath = path.join(workDir, dl.suggestedFilename());
		await dl.saveAs(archivePath);
		const names = zipNames(archivePath);
		expect(names.sort()).toEqual(['hops.db', 'pictures/' + iconFile, 'manifest.json'].sort());
		const man = JSON.parse(py('import sys,zipfile; print(zipfile.ZipFile(sys.argv[1]).read("manifest.json").decode())', archivePath));
		expect(man.format).toBe('hops-backup-archive');
		expect(man.hopsVersion).toBeTruthy();
		expect(man.missing).toEqual([]);
		expect(man.files.map((f: { path: string }) => f.path).sort()).toEqual(['hops.db', 'pictures/' + iconFile].sort());
		// Nothing missing: no warning in the dialog.
		await expect(backupsDialog().locator('.action-warning')).toHaveCount(0);
	});

	test('an uploaded archive, restored, brings its images back', async () => {
		// Make HOPS forget the image entirely: delete the icon and dashboard again, then every backup, so the
		// picture sweep removes its file (nothing uses it any more).
		await deleteUploadedIcon();
		const d = (await dashboard())!;
		expect((await page.request.delete(`/api/dashboards/${d.id}?revision=${d.revision}`, { headers: await csrf() })).status()).toBe(200);
		for (const b of (await list()).backups) {
			const r = await page.request.delete(`/api/backups/${encodeURIComponent(b.name)}`, { headers: await csrf() });
			expect(r.status(), await r.text()).toBe(200);
		}
		expect(fs.existsSync(liveFile()), 'swept once no backup uses it').toBe(false);

		// Upload the archive through the dialog.
		await openBackups(false);
		await backupsDialog().getByLabel('Backup file to upload').setInputFiles(archivePath);
		// Task 187: an added backup starts pinned; the toast names the file you chose.
		await expect(page.locator('.toast', { hasText: `Added "${path.basename(archivePath)}". It's pinned, so HOPS keeps it until you delete it.` })).toBeVisible();
		await expect(backupsDialog().locator('.action-warning')).toHaveCount(0);
		const uploaded = (await list()).backups.find((b) => b.name.endsWith('_uploaded.db.gz'))!.name;
		// The picture comes in with the backup it belongs to, kept for it; your icons don't show it until it is restored.
		expect(fs.existsSync(liveFile()), 'the image came in with the archive').toBe(true);
		expect(await iconListed(iconUrl), 'not among your icons until it is restored').toBe(false);

		await restoreViaUI(uploaded);
		expect(await dashboard()).toBeTruthy();
		expect(await iconListed(iconUrl)).toBe(true);
		await expectTileImageShows();
	});

	test('a tampered picture is left out of an added backup, and said; a broken archive is refused; a legacy .db is added', async () => {
		// HOPS refuses a file holding a backup it already lists (owner checkpoint 2026-12-05), whatever else is wrong
		// with it, and the backups made since the restore hold this archive's data: delete them first.
		const deleteAllBackups = async () => {
			for (const b of (await list()).backups) {
				const r = await page.request.delete(`/api/backups/${encodeURIComponent(b.name)}`, { headers: await csrf() });
				expect(r.status(), await r.text()).toBe(200);
			}
		};
		await deleteAllBackups();
		const sha = (b: Buffer) => createHash('sha256').update(b).digest('hex');
		// Every picture file HOPS holds is named by its own fingerprint: a kept tampered picture would break this.
		const picturesHeld = () => fs.readdirSync(path.join(dataDir, 'pictures')).filter((n) => /^[0-9a-f]{64}\./.test(n));
		const expectPicturesWhole = () => {
			for (const n of picturesHeld()) {
				expect(sha(fs.readFileSync(pictureFile(n))), `${n} holds the picture its name says`).toBe(n.replace(/\..*$/, ''));
			}
		};
		/** A copy of the archive src with one byte of the picture `name` changed after the manifest was written. */
		const tamper = (src: string, name: string, dst: string) => py(`
import sys, zipfile
src, name, dst = sys.argv[1], sys.argv[2], sys.argv[3]
with zipfile.ZipFile(src) as zin, zipfile.ZipFile(dst, "w") as zout:
    for n in zin.namelist():
        b = zin.read(n)
        if n == name:
            b = b[:-1] + bytes([b[-1] ^ 0xFF])
        zout.writestr(n, b)
`, src, name, dst);
		const tamperedBytes = (b: Buffer) => Buffer.concat([b.subarray(0, -1), Buffer.from([b[b.length - 1] ^ 0xff])]);
		const err = backupsDialog().locator('.action-error');
		const warning = backupsDialog().locator('.action-warning');
		const addedToast = (file: string) =>
			page.locator('.toast', { hasText: `Added "${file}". It's pinned, so HOPS keeps it until you delete it.` });

		// A path that leaves its folder: the archive itself is broken, so it is refused and nothing is stored.
		const before = (await list()).backups.length;
		const escape = path.join(workDir, 'escape.zip');
		py(`
import sys, zipfile
src, dst = sys.argv[1], sys.argv[2]
with zipfile.ZipFile(src) as zin, zipfile.ZipFile(dst, "w") as zout:
    for n in zin.namelist():
        zout.writestr(n, zin.read(n))
    zout.writestr("../../evil.png", b"x")
`, archivePath, escape);
		await openBackups(false);
		await backupsDialog().getByLabel('Backup file to upload').setInputFiles(escape);
		await expect(err).toContainText("This file can't be used as a backup: it is damaged or incomplete.");
		await expect(err).toContainText('Nothing was stored');
		expect((await list()).backups.length).toBe(before);

		// (b) A tampered picture HOPS already holds (the icon the restore above brought back): the bad copy is left out,
		// and the backup is added whole with HOPS's own copy, so the screen says only that it was added.
		const held = fs.readFileSync(liveFile());
		const tamperedHeld = path.join(workDir, 'tampered-held.zip');
		tamper(archivePath, 'pictures/' + iconFile, tamperedHeld);
		await backupsDialog().getByLabel('Backup file to upload').setInputFiles(tamperedHeld);
		await expect(addedToast('tampered-held.zip')).toBeVisible();
		await expect(err).toHaveCount(0);
		await expect(warning).toHaveCount(0);
		expect((await list()).backups.length).toBe(before + 1);
		expect(fs.readFileSync(liveFile()).equals(held), "HOPS's own copy of the picture is unchanged").toBe(true);
		expect(picturesHeld(), 'the tampered copy is not kept').not.toContain(sha(tamperedBytes(held)) + '.png');
		expectPicturesWhole();
		await deleteAllBackups(); // the legacy .db below holds the same data

		// A legacy plain database: added, with the warning on screen.
		const legacy = path.join(workDir, 'legacy.db');
		py('import sys,zipfile; open(sys.argv[2],"wb").write(zipfile.ZipFile(sys.argv[1]).read("hops.db"))', archivePath, legacy);
		await backupsDialog().getByLabel('Backup file to upload').setInputFiles(legacy);
		await expect(addedToast('legacy.db')).toBeVisible();
		await expect(warning).toContainText('legacy.db: This file holds no pictures. If you restore it, what used an icon or background HOPS ' +
			"doesn't have goes without it (a tile shows HOPS's plain icon, anything else has no icon, and a lost background shows what's behind it), and the restore's report says where.");
		expect((await list()).backups.length).toBe(1);
		await deleteAllBackups();

		// (a) A tampered picture HOPS doesn't hold: a second icon, on a dashboard of its own, in a backup downloaded as
		// an archive; then HOPS forgets it entirely (icon, dashboard and every backup that used it).
		const D = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNQmODwHwADtAHwdI4/QAAAAABJRU5ErkJggg==', 'base64');
		const d = await uploadIcon('Synthetic switch', 'switch.png', D);
		const dFile = d.url.replace(/^\/pictures\//, '');
		expect(dFile).not.toBe(iconFile);
		const dPath = '/tampered';
		await seedDashboard(page, ctx!, 'Tampered e2e', dPath, [{ stopsStatusChecks: false, id: 'tam-tab', name: 'Main', items: [
			{ id: 'tam-t1', kind: 'link', name: 'Switch', icon: d.ref, size: 'small', placement: { x: 0, y: 0 },
				link: { statusCheck: false, url: 'https://switch.example.lan/', openMode: 'newtab' } }
		] }]);
		const made = await page.request.post('/api/backups', { headers: await csrf(), data: { reason: 'by-you' } });
		expect(made.status(), await made.text()).toBe(200);
		const madeName = (await made.json()).name as string;
		await openBackups();
		const download = page.waitForEvent('download');
		await backupsDialog().locator(`[data-backup-name="${madeName}"]`).getByRole('link', { name: /^Download the backup from / }).click();
		const withD = path.join(workDir, 'with-switch.zip');
		await (await download).saveAs(withD);
		expect(zipNames(withD), 'the archive holds the second icon').toContain('pictures/' + dFile);
		const heldD = fs.readFileSync(pictureFile(dFile));
		await deleteIcon(d.url);
		const td = (await (await page.request.get('/api/config')).json()).dashboards
			.find((x: { name: string }) => x.name === 'Tampered e2e') as { id: string; revision: number };
		expect((await page.request.delete(`/api/dashboards/${td.id}?revision=${td.revision}`, { headers: await csrf() })).status()).toBe(200);
		await deleteAllBackups();
		expect(fs.existsSync(pictureFile(dFile)), 'HOPS no longer holds the second icon').toBe(false);

		const tamperedNew = path.join(workDir, 'tampered-new.zip');
		tamper(withD, 'pictures/' + dFile, tamperedNew);
		await openBackups(false);
		await backupsDialog().getByLabel('Backup file to upload').setInputFiles(tamperedNew);
		await expect(addedToast('tampered-new.zip')).toBeVisible();
		await expect(err).toHaveCount(0);
		await expect(warning).toContainText('tampered-new.zip: 1 picture it uses was missing or damaged in the file, so HOPS kept the backup ' +
			"without it. If you restore it, what used that picture goes without it (a tile shows HOPS's plain icon, anything else has no icon, and a lost background shows what's behind it), and the restore's report says where.");
		expect((await list()).backups.length).toBe(1);
		expect(fs.existsSync(pictureFile(dFile)), 'the tampered picture is not kept under its listed name').toBe(false);
		expect(picturesHeld(), 'the tampered picture is not kept under its own name').not.toContain(sha(tamperedBytes(heldD)) + '.png');
		expectPicturesWhole();
		// The icon the restore above brought back is untouched, for the test below.
		expect(fs.readFileSync(liveFile()).equals(held)).toBe(true);
	});

	test('a restore gives back the exact version of an image the backup used', async () => {
		// The scenario: B1's tile uses picture A; it is deleted, a different picture C arrives under the same name
		// and is deleted too; restoring B1 must give A, never C.
		const A = PNG;
		const C = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64');
		expect(A.equals(C)).toBe(false);
		// A is the icon the restore above brought back; a second dashboard's tile uses it too.
		const a = (((await (await page.request.get('/api/icons?source=yours&size=200')).json()) as PictureList).rows
			.find((i) => i.entry.address === iconUrl))!;
		expect(a, 'picture A is among yours').toBeTruthy();
		// A background too (3.6b browser review S3): the tab's background, uploaded, deleted after B1, back after the restore.
		const B = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGPgOiH3HwADwAHwzye1qAAAAABJRU5ErkJggg==', 'base64');
		const bgUp = await page.request.post('/api/backgrounds', {
			headers: await csrf(),
			multipart: { name: 'Synthetic wall', file: { name: 'wall.png', mimeType: 'image/png', buffer: B } }
		});
		expect(bgUp.status(), await bgUp.text()).toBe(200);
		const bg = ((await bgUp.json()) as { entry: { ref: string; address: string } }).entry;
		const verPath = '/ver';
		await seedDashboard(page, ctx!, 'Versions e2e', verPath, [{ stopsStatusChecks: false, id: 'ver-tab', name: 'Main',
			background: { kind: 'picture', picture: bg.ref }, items: [
			{ id: 'ver-t1', kind: 'link', name: 'Versioned', icon: a.entry.ref, size: 'small', placement: { x: 0, y: 0 },
				link: { statusCheck: false, url: 'https://versioned.example.lan/', openMode: 'newtab' } }
		] }]);
		// An upload is stored decoded and re-encoded: version A is the file HOPS keeps, named by its fingerprint.
		const storedA = fs.readFileSync(liveFile());
		expect(createHash('sha256').update(storedA).digest('hex'), 'the file is named by its fingerprint').toBe(iconFile.replace(/\.png$/, ''));
		const b1 = await page.request.post('/api/backups', { headers: await csrf(), data: { reason: 'by-you' } });
		expect(b1.status(), await b1.text()).toBe(200);
		const b1Name = (await b1.json()).name as string;

		await deleteIcon(iconUrl);
		const delBg = await page.request.delete(`/api/backgrounds/${encodeURIComponent(bg.ref)}?clear=1`, { headers: await csrf() });
		expect(delBg.status(), await delBg.text()).toBe(200);
		expect((await page.request.get(bg.address)).status(), "a deleted background's address answers not found").toBe(404);
		const c = await uploadIcon('Synthetic router', 'router.png', C);
		expect(c.url).not.toBe(iconUrl);
		await deleteIcon(c.url);

		await restoreViaUI(b1Name);
		await expectTileImageShows(verPath, iconUrl);
		await expect(page.locator(`img[src="${c.url}"]`)).toHaveCount(0);
		const served = await page.request.get(iconUrl);
		expect(served.status()).toBe(200);
		expect(Buffer.from(await served.body()).equals(storedA), 'the restored image is version A').toBe(true);
		// The background is back: listed among yours, served, and shown behind the restored dashboard's tab.
		const bgs = (await (await page.request.get('/api/backgrounds?source=yours&size=200')).json()) as PictureList;
		expect(bgs.rows.some((r) => r.entry.address === bg.address), 'the background is among yours again').toBe(true);
		expect((await page.request.get(bg.address)).status()).toBe(200);
		await expect.poll(() => page.evaluate((addr) => [...document.querySelectorAll('*')]
			.some((e) => getComputedStyle(e).backgroundImage.includes(addr)), bg.address)).toBe(true);
	});

	test('a picture file nothing knows is kept, explained, and cleared only after a confirmed preview', async () => {
		// A picture file in HOPS's pictures folder with no row (a crash, or a sweep that couldn't delete it), named as
		// HOPS names its pictures.
		const bytes = Buffer.from('synthetic unknown image');
		const name = createHash('sha256').update(bytes).digest('hex') + '.png';
		const file = pictureFile(name);
		fs.writeFileSync(file, bytes);

		await openBackups();
		// A backup's clean-up runs with Create backup: the file is still kept after it (3.6b browser review S1).
		await backupsDialog().getByRole('button', { name: 'Create backup' }).click();
		await expect(page.locator('.toast', { hasText: /Created the backup from / })).toBeVisible();
		expect(fs.existsSync(file), 'kept until you delete it').toBe(true);
		const notice = backupsDialog().locator('.unknown-row');
		await expect(notice).toContainText("1 leftover picture: pictures in HOPS's folder that no dashboard or backup uses. HOPS keeps them until you delete them.");
		await expect(notice).not.toContainText(name);

		await backupsDialog().getByRole('button', { name: 'Delete leftover pictures' }).click();
		const preview = backupsDialog().getByRole('region', { name: 'Leftover pictures preview' });
		await expect(preview).toContainText('1 picture file nothing uses');
		await expect(preview).toContainText('would be deleted for good');
		expect(fs.existsSync(file), 'nothing deleted by the preview').toBe(true);
		await preview.getByRole('button', { name: /^Delete (it|these \d+)$/ }).click();
		await expect(page.locator('.toast', { hasText: /Deleted \d+ leftover pictures?/ })).toBeVisible();
		expect(fs.existsSync(file)).toBe(false);
		expect(fs.existsSync(liveFile()), 'the pictures in use stay').toBe(true);
	});
});
