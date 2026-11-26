import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, uniqueName } from '../helpers';

// Task 109 (owner ruling 2026-11-21), in a REAL browser: editing and Settings need a window at least 720 px
// wide. At 600 px, signed in, the top bar has no pencil and no gear; a greyed-out button in the pencil's
// place carries the words "To edit or open Settings, make this window at least 720 px wide." (hover and
// screen reader), and a click shows them as a short message. Settings and the old /admin addresses show the same words in place of the page. Widened
// to 1280 px, the pencil is back and editing works. Synthetic data only.

const TEXT = 'To edit or open Settings, make this window at least 720 px wide.';
const made: string[] = [];

async function newDashboard(page: Page, context: BrowserContext): Promise<string> {
	const p = uniqueName('editwidth').toLowerCase();
	const r = await page.request.post('/api/dashboards', {
		headers: { 'X-CSRF-Token': await getCsrfToken(context) },
		data: { name: `Width ${p}`, path: `/${p}` }
	});
	expect(r.ok(), await r.text()).toBeTruthy();
	made.push((await r.json()).id);
	return `/${p}`;
}

test.afterEach(async ({ page, context }) => {
	while (made.length) {
		const id = made.pop()!;
		const d = (await (await page.request.get('/api/config')).json()).dashboards.find((x: { id: string }) => x.id === id);
		if (!d) continue;
		const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${d.revision}`, {
			headers: { 'X-CSRF-Token': await getCsrfToken(context) }
		});
		expect(r.ok(), `delete ${id}: ${r.status()}`).toBeTruthy();
	}
});

test('600 px, signed in: the note in the pencil\'s place, Settings and /admin say the same; at 1280 px editing works', async ({ page, context }) => {
	const path = await newDashboard(page, context);
	await page.setViewportSize({ width: 600, height: 800 });
	await page.goto(path);
	const bar = page.locator('.nav-right');
	const note = bar.getByTestId('edit-too-narrow');
	await expect(note).toBeVisible();
	await expect(note).toHaveAccessibleName(TEXT);
	await expect(note).toHaveAttribute('title', TEXT);
	await expect(bar.getByRole('button', { name: 'Enter edit mode' })).toHaveCount(0);
	await expect(bar.getByRole('link', { name: /^Settings( \(you're signed in\))?$/ })).toHaveCount(0);
	// Still signed in (never signed out at this width), and nothing pops up.
	await expect(bar.getByRole('button', { name: 'Sign out' })).toBeVisible();
	// (aria-disabled: Playwright won't press a control it reads as disabled unless forced, as a person can.)
	await note.click({ force: true });
	// The click shows the same words as a short message (a touch screen has no hover), once.
	const msg = page.locator('.toast').filter({ hasText: TEXT });
	await expect(msg).toHaveCount(1);
	await note.click({ force: true });
	await expect(msg).toHaveCount(1);
	await expect(page.getByRole('toolbar', { name: 'Editing' })).toHaveCount(0);
	await expect(page.getByRole('dialog')).toHaveCount(0);
	// Keyboard users reach it with Tab.
	await note.focus();
	await expect(note).toBeFocused();

	for (const address of ['/settings', '/settings/global', '/admin/discovery']) {
		await page.goto(address);
		const panel = page.getByTestId('needs-bigger-screen');
		await expect(panel, address).toContainText(TEXT);
		await expect(page.getByRole('navigation', { name: 'Settings sections' }), address).toHaveCount(0);
		await expect(page.getByRole('dialog'), address).toHaveCount(0);
	}

	await page.setViewportSize({ width: 1280, height: 800 });
	await page.goto(path);
	await expect(bar.getByTestId('edit-too-narrow')).toHaveCount(0);
	await expect(bar.getByRole('link', { name: "Settings (you're signed in)", exact: true })).toBeVisible();
	await bar.getByRole('button', { name: 'Enter edit mode' }).click();
	await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
	await bar.getByRole('button', { name: 'Exit edit mode' }).click();
	await expect(page.getByRole('toolbar', { name: 'Editing' })).toHaveCount(0);
});
