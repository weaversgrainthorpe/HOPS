import { test, expect } from './fixtures';
import { getCsrfToken } from '../helpers';

// Batch I (Task 8 concern 1), in a REAL browser: on the narrowest phone (320 px) a folder open 8 levels
// deep has no room for its ‹ › arrows. Its bar shows the more-pages note in their place — visible, inside
// the bar, never nothing — and a tap on it shows the next page. Synthetic data only.

test.use({ viewport: { width: 320, height: 800 } });

const made: string[] = [];
test.afterEach(async ({ page, context }) => {
	while (made.length) {
		const id = made.pop()!;
		const cfg = await (await page.request.get('/api/config')).json();
		const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
		const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
			headers: { 'X-CSRF-Token': await getCsrfToken(context) }
		});
		expect(r.ok(), `cleanup ${id}: ${r.status()}`).toBeTruthy();
	}
});

// A tab shape (folder-flat) keeps its tab open in place where there is room; at 8 deep, with no room for its
// ‹ ›, it draws the bar with the note instead (the existing fallback), never a tab with no way to page.
for (const shape of ['rounded', 'folder-flat'] as const)
test(`320 px, a folder open 8 levels deep: the note in its bar, and a tap pages it (${shape})`, async ({ page, context }) => {
	const p = `mp${Date.now().toString(36)}${shape === 'rounded' ? 'r' : 't'}`;
	const kid = (i: number) => ({ id: `${p}-x${i}`, kind: 'tile', type: 'link', name: `X${i}`, url: 'https://synthetic.example.lan/', icon: 'mdi:server', openMode: 'newtab', size: 'medium', order: 0 });
	const look = { display: 'collapsed', icon: 'mdi:folder', iconBgColor: '#334455', size: 'medium', contentSize: 'medium', shape };
	let chain: Record<string, unknown> = { id: `${p}-L8`, kind: 'folder', name: 'Level 8', ...look, content: { children: Array.from({ length: 30 }, (_, i) => kid(i)) } };
	for (let d = 7; d >= 1; d--) chain = { id: `${p}-L${d}`, kind: 'folder', name: `Level ${d}`, ...look, content: { children: [chain] } };
	const box = { id: `${p}-L0`, kind: 'folder', name: 'Box', display: 'expanded', size: 'medium', contentSize: 'medium', placement: { x: 0, y: 0, w: 48, h: 60 }, content: { children: [chain] } };
	const cfg = await (await page.request.get('/api/config')).json();
	const dash = {
		id: `${p}-dash`, name: `More pages ${p}`, order: 0, path: `/${p}`, revision: 1,
		settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
		tabs: [{ id: `${p}-tab`, name: 'Main', order: 0, root: { columns: 48, children: [box] } }]
	};
	const doc = { format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard', config: { layoutVersion: cfg.layoutVersion, dashboards: [dash] } };
	const r = await page.request.post('/api/config/import', {
		headers: { 'X-CSRF-Token': await getCsrfToken(context) },
		multipart: { file: { name: 'deep.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
	});
	expect(r.status(), await r.text()).toBe(200);
	made.push(dash.id);

	await page.goto(dash.path);
	// Open L1..L8 in place, each inside the one before.
	for (let d = 1; d <= 8; d++) {
		const f = page.locator(`[data-node-id="${p}-L${d}"]`).first();
		await f.click();
		await expect(page.locator(`[data-folder-bar="${p}-L${d}"]`)).toBeVisible();
	}
	const bar = page.locator(`[data-folder-bar="${p}-L8"]`);
	const note = bar.locator(`[data-more-pages="${p}-L8"]`);
	await expect(note).toBeVisible();
	await expect(bar.locator('nav')).toHaveCount(0);
	await expect(note).toHaveAttribute('aria-label', /^Level 8: more tiles, page 1 of \d+\./);
	// It is inside the bar, and its › is drawn.
	const bb = (await bar.boundingBox())!;
	const nb = (await note.boundingBox())!;
	expect(nb.width).toBeGreaterThanOrEqual(24);
	expect(nb.x).toBeGreaterThanOrEqual(bb.x - 0.5);
	expect(nb.x + nb.width).toBeLessThanOrEqual(bb.x + bb.width + 0.5);
	await expect(note.locator('.more-glyph')).toBeVisible();
	// A tap shows the next page.
	await note.click();
	await expect(note).toHaveAttribute('data-folder-page', '1');
	await expect(note).toHaveAttribute('aria-label', /page 2 of/);
	// Seven levels deep (L7) does not page here: no note there.
	await expect(page.locator(`[data-folder-bar="${p}-L7"] [data-more-pages]`)).toHaveCount(0);
	// The fallback: L8 draws the bar (no tab); a tab shape above it, with room, keeps its tab.
	await expect(bar.locator('[data-folder-tab]')).toHaveCount(0);
	await expect(page.locator(`[data-open-in-place="${p}-L8"] > [data-folder-shape]`)).toHaveAttribute('data-folder-shape', 'rounded');
	if (shape === 'folder-flat') await expect(page.locator(`[data-folder-bar="${p}-L1"] > [data-folder-tab="${p}-L1"]`)).toBeVisible();
});

// Fix round 1, I1 (Jonathan, 2026-11-09: "say so on tap"): 9 levels deep is the deepest a folder can be
// drawn at 320 px (with its note); a tap on a folder 10 deep does not open it and says why.
test('320 px, opening down to the limit: 9 deep shows its note; a tap 10 deep says to minimise a folder above', async ({ page, context }) => {
	const p = `md${Date.now().toString(36)}`;
	const kid = (id: string) => ({ id: `${p}-${id}`, kind: 'tile', type: 'link', name: id, url: 'https://synthetic.example.lan/', icon: 'mdi:server', openMode: 'newtab', size: 'medium', order: 0 });
	const look = { display: 'collapsed', icon: 'mdi:folder', iconBgColor: '#334455', size: 'medium', contentSize: 'medium' };
	const l10 = { id: `${p}-L10`, kind: 'folder', name: 'Level 10', ...look, content: { children: [kid('y0'), kid('y1')] } };
	let chain: Record<string, unknown> = { id: `${p}-L9`, kind: 'folder', name: 'Level 9', ...look, content: { children: [l10, ...Array.from({ length: 30 }, (_, i) => kid(`x${i}`))] } };
	for (let d = 8; d >= 1; d--) chain = { id: `${p}-L${d}`, kind: 'folder', name: `Level ${d}`, ...look, content: { children: [chain] } };
	const box = { id: `${p}-L0`, kind: 'folder', name: 'Box', display: 'expanded', size: 'medium', contentSize: 'medium', placement: { x: 0, y: 0, w: 48, h: 60 }, content: { children: [chain] } };
	const cfg = await (await page.request.get('/api/config')).json();
	const dash = {
		id: `${p}-dash`, name: `Too deep ${p}`, order: 0, path: `/${p}`, revision: 1,
		settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
		tabs: [{ id: `${p}-tab`, name: 'Main', order: 0, root: { columns: 48, children: [box] } }]
	};
	const doc = { format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard', config: { layoutVersion: cfg.layoutVersion, dashboards: [dash] } };
	const r = await page.request.post('/api/config/import', {
		headers: { 'X-CSRF-Token': await getCsrfToken(context) },
		multipart: { file: { name: 'deeper.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
	});
	expect(r.status(), await r.text()).toBe(200);
	made.push(dash.id);

	await page.goto(dash.path);
	for (let d = 1; d <= 9; d++) {
		await page.locator(`[data-node-id="${p}-L${d}"]`).first().click();
		await expect(page.locator(`[data-folder-bar="${p}-L${d}"]`)).toBeVisible();
	}
	const note9 = page.locator(`[data-more-pages="${p}-L9"]`);
	await expect(note9).toBeVisible();
	expect((await note9.boundingBox())!.width).toBeGreaterThanOrEqual(24);

	// 10 deep: not opened; the message says why.
	await page.locator(`[data-node-id="${p}-L10"]`).first().click();
	await expect(page.locator('.toast', { hasText: 'Too many folders open to show this one here. Minimise one above it.' })).toBeVisible();
	await expect(page.locator(`[data-folder-bar="${p}-L10"]`)).toHaveCount(0);
	await expect(note9).toBeVisible();
});

// (R11, a folder 8 deep at 320 px in edit mode keeping its tick box in the bar with the more-pages note, was
// removed in Task 92: a phone shows dashboards only, so there is no edit mode at 320 px, and at 720 px, the
// narrowest window that edits, that bar and its note do not arise.)

// Task 117 fix round 2 (owner ruling 2026-11-21, option b): editing at 1024 px, a folder open in place on small
// cells (here 8 levels deep) draws its tick box small, and its target is 24 px across but under 24 px tall (it
// stops where its first inner row starts). That is allowed under WCAG 2.5.8's "equivalent" exception: its menu's
// Tick / Untick does exactly what the tick box does, at full size.
test('1024 px, edit mode, a folder open 8 levels deep: its menu ticks and unticks it, as its small tick box does', async ({ page, context }) => {
	test.setTimeout(120_000);
	const p = `mpt${Date.now().toString(36)}`;
	const kid = (i: number) => ({ id: `${p}-x${i}`, kind: 'tile', type: 'link', name: `X${i}`, url: 'https://synthetic.example.lan/', icon: 'mdi:server', openMode: 'newtab', size: 'medium', order: 0 });
	const look = { display: 'collapsed', shape: 'rounded', size: 'medium', contentSize: 'medium' };
	let chain: Record<string, unknown> = { id: `${p}-L8`, kind: 'folder', name: 'Level 8', ...look, content: { children: Array.from({ length: 30 }, (_, i) => kid(i)) } };
	for (let d = 7; d >= 1; d--) chain = { id: `${p}-L${d}`, kind: 'folder', name: `Level ${d}`, ...look, content: { children: [chain] } };
	const box = { id: `${p}-L0`, kind: 'folder', name: 'Box', display: 'expanded', size: 'medium', contentSize: 'medium', placement: { x: 0, y: 0, w: 48, h: 60 }, content: { children: [chain] } };
	const cfg = await (await page.request.get('/api/config')).json();
	const dash = { id: `${p}-dash`, name: `Deep ticks ${p}`, order: 0, path: `/${p}`, revision: 1,
		settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
		tabs: [{ id: `${p}-tab`, name: 'Main', order: 0, root: { columns: 48, children: [box] } }] };
	const doc = { format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard', config: { layoutVersion: cfg.layoutVersion, dashboards: [dash] } };
	const r = await page.request.post('/api/config/import', { headers: { 'X-CSRF-Token': await getCsrfToken(context) }, multipart: { file: { name: 'd.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } } });
	expect(r.status(), await r.text()).toBe(200);
	made.push(dash.id);
	await page.setViewportSize({ width: 1024, height: 800 });
	await page.goto(dash.path);
	await page.locator('[aria-label="Enter edit mode"]').click();
	await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
	const settled = async (l: ReturnType<typeof page.locator>) => {
		let last = '';
		await expect.poll(async () => {
			const b = await l.boundingBox();
			const now = b ? `${b.x.toFixed(1)},${b.y.toFixed(1)},${b.width.toFixed(1)}` : 'none';
			const same = now === last;
			last = now;
			return same;
		}, { intervals: [200], timeout: 10_000 }).toBe(true);
	};
	for (let d = 1; d <= 8; d++) {
		const t = page.locator(`[data-node-id="${p}-L${d}"] .folder-collapsed-tile`).first();
		await settled(t);
		await t.click();
		await expect(page.locator(`[data-folder-bar="${p}-L${d}"]`)).toBeVisible();
	}
	const bar = page.locator(`[data-folder-bar="${p}-L8"]`);
	await settled(bar);
	const tick = bar.locator(':scope > .icon-slot > [data-tick-box]');
	await expect(tick).toHaveAttribute('aria-checked', 'false');
	// The small target the ruling allows: 24 px across, shorter than 24 px here (it never covers an inner item).
	const target = await tick.evaluate((e) => { const cs = getComputedStyle(e, '::before'); return [parseFloat(cs.width), parseFloat(cs.height)]; });
	expect(target[0], 'its target is 24 px across').toBeGreaterThanOrEqual(24);
	expect(target[1], 'its target here is under 24 px tall (the case the menu covers)').toBeLessThan(24);

	// Its menu (from the keyboard: the menu key on its name), Tick: the folder is ticked, as its tick box would.
	await bar.locator('.title-close').first().focus();
	await page.keyboard.press('Shift+F10');
	const menu = page.getByRole('menu');
	await expect(menu).toBeVisible();
	await menu.getByRole('menuitem', { name: 'Tick', exact: true }).click();
	await expect(tick).toHaveAttribute('aria-checked', 'true');
	await expect(tick).toHaveAttribute('aria-label', 'Select Level 8');
	// Again: Untick takes it out.
	await bar.click({ button: 'right', position: { x: 60, y: 4 } });
	await expect(menu).toBeVisible();
	await menu.getByRole('menuitem', { name: 'Untick', exact: true }).click();
	await expect(tick).toHaveAttribute('aria-checked', 'false');
});
