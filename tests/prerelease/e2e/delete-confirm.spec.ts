// Reported: deleting a tile from its Edit tile dialog asked twice (the dialog's own confirm, with
// stale "undo only by re-creating it" wording, then the editor's), while right-click › Delete asked
// once. Every delete now asks exactly once, with the same words, and is undoable until saved.
import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, seedDashboard } from '../helpers';
import type { Item as WireItem } from '../../../frontend/src/lib/generated/wire';

let made: string | null = null;

// Cleanup is checked, never silent: a delete needs the stored revision, and a leftover dashboard
// changes later specs' navbar (it once failed silently here and cascaded into the switcher specs).
test.afterEach(async ({ page, context }) => {
	if (!made) return;
	const id = made;
	made = null;
	const cfg = await (await page.request.get('/api/config')).json();
	const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
	expect(typeof rev, `cleanup: dashboard ${id} has a revision`).toBe('number');
	const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
		headers: { 'X-CSRF-Token': await getCsrfToken(context) }
	});
	expect(r.ok(), `cleanup: delete dashboard ${id}: ${r.status()} ${await r.text()}`).toBeTruthy();
});

/** Seed one dashboard through seedDashboard, the wire form (48 columns; a tile placed by its corner). */
async function seedDash(page: Page, context: BrowserContext) {
	const p = `delc${Date.now().toString(36)}`;
	const id = (s: string) => `${p}-${s}`;
	const tile = (key: string, name: string, x: number): WireItem => ({
		id: id(key), kind: 'link', name, icon: 'mdi:lan', size: 'medium', placement: { x: 2 * x, y: 0 },
		link: { url: `https://${key}.example.lan/`, openMode: 'newtab', statusCheck: false }
	});
	const d = await seedDashboard(page, context, `Delete confirm ${p}`, `/${p}`,
		[{ id: id('tab'), name: 'Main', stopsStatusChecks: false, items: [tile('a', 'Alpha', 0), tile('b', 'Bravo', 2)] }]);
	made = d.id;
	await page.goto(`/${p}`);
	await expect(page.locator(`[data-node-id="${id('a')}"]`)).toBeVisible();
	await page.locator('[aria-label="Enter edit mode"]').click();
	await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
	return id;
}

const confirmDialog = (page: Page) => page.getByRole('alertdialog').or(page.getByRole('dialog', { name: /^Delete / }));

test('Edit tile › Delete asks once, with the undo wording, and deletes', async ({ page, context }) => {
	const id = await seedDash(page, context);
	await page.locator(`[data-node-id="${id('a')}"]`).dblclick();
	const dlg = page.getByRole('dialog', { name: 'Edit tile' });
	await dlg.getByRole('button', { name: /Delete/ }).click();
	const ask = confirmDialog(page);
	await expect(ask).toHaveCount(1);
	await expect(ask).toContainText('You can undo this (Ctrl+Z) until you leave edit mode.');
	await expect(ask).not.toContainText('re-creating');
	await ask.getByRole('button', { name: 'Delete', exact: true }).click();
	// No second confirmation: the tile is gone and nothing else asks.
	await expect(page.locator(`[data-node-id="${id('a')}"]`)).toHaveCount(0);
	await expect(confirmDialog(page)).toHaveCount(0);
	await expect(dlg).toHaveCount(0);
	// Undoable like any edit.
	await page.keyboard.press('ControlOrMeta+z');
	await expect(page.locator(`[data-node-id="${id('a')}"]`)).toBeVisible();
});

test('right-click › Delete asks once, with the same words', async ({ page, context }) => {
	const id = await seedDash(page, context);
	await page.locator(`[data-node-id="${id('b')}"]`).click({ button: 'right' });
	await page.getByRole('menuitem', { name: 'Delete', exact: true }).click();
	const ask = confirmDialog(page);
	await expect(ask).toHaveCount(1);
	await expect(ask).toContainText('You can undo this (Ctrl+Z) until you leave edit mode.');
	await ask.getByRole('button', { name: 'Delete', exact: true }).click();
	await expect(page.locator(`[data-node-id="${id('b')}"]`)).toHaveCount(0);
	await expect(confirmDialog(page)).toHaveCount(0);
});
