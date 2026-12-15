import { test, expect, type Page } from './fixtures';
import path from 'node:path';
import { readFile, copyFile } from 'node:fs/promises';
import { getCsrfToken } from '../helpers';

// Task 195 (owner, 2026-11-27): outside pictures are copied in ONCE when old data arrives; the ones HOPS
// can't copy are removed and listed on Settings › Database › Removed pictures, which the admin notice
// links straight to. Download text and Download CSV; Delete asks first. Check database's Outside
// pictures part says "none found". Only loopback addresses: HOPS's own (a 404) and a port nothing
// listens on (no network). HOPS_SHOTS_DIR (test tooling only) saves the screenshots and the downloads.

const SHOTS = process.env.HOPS_SHOTS_DIR;

async function importOutside(page: Page, base: string, file: string): Promise<{ status: number; body: { notCarried?: string[]; changes?: string[] } }> {
	const p = `t195${Date.now().toString(36)}`;
	const id = (s: string) => `${p}-${s}`;
	const dash = {
		id: id('dash'), name: `Outside ${p}`, order: 0, path: `/${p}`, revision: 1,
		// Refused at once: nothing listens on port 1 (Couldn't reach the site).
		background: { type: 'image', value: 'http://127.0.0.1:1/sky.jpg', fit: 'cover', opacity: 1 },
		settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
		tabs: [{
			id: id('tab'), name: 'Main', order: 0,
			root: { columns: 24, children: [{
				// HOPS's own address, a picture that isn't there (The site said this picture isn't there).
				id: id('t1'), kind: 'tile', type: 'link', name: 'Old logo', url: 'https://old.example.lan/', icon: '',
				iconUrl: `${base}/icons/no-such-picture-195.png`, openMode: 'newtab', size: 'medium', order: 0, placement: { x: 0, y: 0, w: 2, h: 2 }
			}] }
		}]
	};
	const doc = { format: 'hops-export', schemaVersion: 3, exportedAt: '2026-11-27T10:00:00Z', exportType: 'single-dashboard', config: { layoutVersion: 2, dashboards: [dash] } };
	const r = await page.request.post('/api/config/import', {
		headers: { 'X-CSRF-Token': await getCsrfToken(page.context()) },
		multipart: { file: { name: file, mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
	});
	return { status: r.status(), body: await r.json() };
}

test('an import removes what it can\'t copy in; the notice links to the list; Download text and CSV; Delete asks first', async ({ page }, testInfo) => {
	test.setTimeout(90_000);
	const base = String(testInfo.project.use.baseURL).replace(/\/$/, '');
	const file = `outside-${Date.now().toString(36)}.json`;
	const { status, body } = await importOutside(page, base, file);
	expect(status).toBe(200);
	// Counted under Check these, and each place under You may want to look at, with why when HOPS knows it.
	expect((body.notCarried ?? []).join('\n')).toContain("HOPS couldn't copy 2 pictures the file uses into HOPS, so they were removed.");
	const changes = (body.changes ?? []).join('\n');
	expect(changes).toContain("used a picture from a website as its background, and HOPS couldn't copy it (HOPS couldn't reach the website), so it was removed");
	expect(changes).toContain('the tile "Old logo" used a picture from a website as its icon, and HOPS couldn\'t copy it, so it was removed');

	// Signed in on a dashboard (not Settings): a short message with a button straight to the list.
	await page.goto('/');
	const toastMsg = page.locator('.toast', { hasText: "HOPS removed pictures from other sites that it couldn't copy in" });
	await expect(toastMsg).toBeVisible();
	if (SHOTS) await toastMsg.screenshot({ path: path.join(SHOTS, 'task-195-signin-toast.png') });
	await toastMsg.getByRole('button', { name: 'Open the list' }).click();
	await expect(page).toHaveURL(/\/settings\/database\/removed-pictures$/);

	for (const theme of ['light', 'dark'] as const) {
		await page.addInitScript((t) => localStorage.setItem('hops_theme', t), theme);
		await page.goto('/settings/backups');
		await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
		// The notice: what happened, and a link straight to the list.
		const notice = page.locator('.server-notice', { hasText: `Some pictures couldn't be kept when "${file}" was imported` }).first();
		await expect(notice).toBeVisible();
		await expect(notice).toContainText('See which, and where they were used, on Settings › Database › Removed pictures.');
		if (SHOTS) await notice.screenshot({ path: path.join(SHOTS, `task-195-notice-${theme}.png`) });
		await notice.getByRole('link', { name: 'Settings › Database › Removed pictures' }).click();
		await expect(page).toHaveURL(/\/settings\/database\/removed-pictures$/);
		const rec = page.locator('section.record', { hasText: `When "${file}" was imported` });
		await expect(rec).toBeVisible();
		await expect(rec.locator('[data-removed-row]')).toHaveCount(2);
		await expect(rec).toContainText("Icon removed: HOPS couldn't copy it. It shows HOPS's plain icon now.");
		await expect(rec).toContainText("Background removed: HOPS couldn't reach the website. It shows what's behind it now.");
		await expect(rec.getByRole('button', { name: /^Locate / }).first()).toBeVisible();
		if (SHOTS) await page.screenshot({ path: path.join(SHOTS, `task-195-list-${theme}.png`), fullPage: true });
	}

	// Downloads: the text file and the CSV, each with the rows and UTC times with a Z.
	for (const [button, ext] of [['Download text', 'txt'], ['Download CSV', 'csv']] as const) {
		const [dl] = await Promise.all([page.waitForEvent('download'), page.getByRole('button', { name: button }).click()]);
		expect(dl.suggestedFilename()).toMatch(new RegExp(`^hops-removed-pictures-\\d{4}-\\d{2}-\\d{2}\\.${ext}$`));
		const saved = testInfo.outputPath(dl.suggestedFilename());
		await dl.saveAs(saved);
		const text = await readFile(saved, 'utf8');
		expect(text).toContain('/icons/no-such-picture-195.png');
		expect(text).toContain('http://127.0.0.1:1/sky.jpg');
		expect(text).toMatch(/\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z/);
		if (SHOTS) await copyFile(saved, path.join(SHOTS, `task-195-download-sample.${ext}`));
	}

	// Delete asks the shared question first; then the list goes.
	const rec = page.locator('section.record', { hasText: `When "${file}" was imported` });
	await rec.getByRole('button', { name: /^Delete the list from / }).click();
	const dialog = page.getByRole('dialog');
	await expect(dialog).toContainText("This can't be undone.");
	await dialog.getByRole('button', { name: 'Delete' }).click();
	await expect(rec).toHaveCount(0);
});

test('Check database: Outside pictures says none found; found ones are listed with Remove them (shown with HOPS\'s answer mocked)', async ({ page }) => {
	test.setTimeout(90_000);
	for (const theme of ['light', 'dark'] as const) {
		await page.addInitScript((t) => localStorage.setItem('hops_theme', t), theme);
		await page.goto('/settings/database');
		await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
		await page.getByRole('button', { name: 'Check database' }).click();
		const line = page.locator('[data-part="outside"]');
		await expect(line).toContainText('Outside pictures: none found', { timeout: 30_000 });
		// The check has finished (the line says when it ran), so the result stays drawn.
		await expect(page.getByTestId('database-check-last')).toContainText('Last checked');
		await expect(page.getByTestId('database-check-ok')).toBeVisible();
		if (SHOTS) await page.getByTestId('database-check-checked').screenshot({ path: path.join(SHOTS, `task-195-check-none-${theme}.png`) });
	}
	// What a found one looks like: the page drawn from a check result with one (mocked for the picture only).
	const status = {
		running: false,
		last: {
			outcome: 'ok', full: true, trigger: 'button', startedAt: '2026-11-27T10:00:00Z', checkedAt: '2026-11-27T10:00:02Z', tookMs: 2000,
			physical: 'sound', count: 0, findings: [], dataChecked: true,
			parts: [
				{ part: 'file', state: 'ok', problems: 0, sizeBytes: 1048576 },
				{ part: 'tables', state: 'ok', problems: 0, required: 3, requiredFound: 3, inFile: 30 },
				{ part: 'links', state: 'ok', problems: 0, linkKinds: 6 },
				{ part: 'data', state: 'ok', problems: 0, counts: { dashboardsTotal: 2, dashboards: 2, tabs: 3, folders: 4, tiles: 20, notes: 1, pictures: 9 } },
				{ part: 'outside', state: 'problems', problems: 1, outside: [{ address: 'https://pics.example.invalid/logo.png', picture: 'icon', key: 'k1', iconUses: [{ kind: 'dashboard', id: 'x', name: 'Home', dashboard: 'Home', dashboardId: 'x', dashboardPath: '/home' }] }] },
				{ part: 'backups', state: 'ok', problems: 0, backupsChecked: 4 }
			]
		}
	};
	await page.route('**/api/backups/check', (route) => route.request().method() === 'GET' ? route.fulfill({ json: status }) : route.continue());
	for (const theme of ['light', 'dark'] as const) {
		await page.addInitScript((t) => localStorage.setItem('hops_theme', t), theme);
		await page.goto('/settings/database');
		const box = page.getByTestId('database-check-outside');
		await expect(box).toContainText('1 picture is at a web address on another site.');
		await box.getByRole('button', { name: 'Remove them' }).click();
		await expect(page.getByRole('region', { name: 'Remove them preview' })).toContainText('This picture would be removed');
		if (SHOTS) await page.screenshot({ path: path.join(SHOTS, `task-195-check-found-${theme}.png`), fullPage: true });
		await page.getByRole('region', { name: 'Remove them preview' }).getByRole('button', { name: 'Cancel' }).click();
	}
});
