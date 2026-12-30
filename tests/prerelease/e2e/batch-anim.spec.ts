import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, seedDashboard } from '../helpers';
import type { Item as WireItem } from '../../../frontend/src/lib/generated/wire';

// Batch A animations, proved in a REAL browser (Jonathan, round 2: "is it working or just too quick?"):
// every element.animate() call is recorded as it is made (its element, declared timing and keyframes),
// and while the effect plays the page's own document.getAnimations() is asked whether it is running.
//   2. Settings › HOPS helpers: a computer that comes online pulses its dot with two soft rings (1.5 s);
//      a new one slides in (600 ms).
//   4. Undo / Redo: what changed glows (1.5 s), an accent outline on the tile.
//   5. Switching tabs: the new tab's content slides 120 px in, 1500 ms, from the side of the change.
// (1, the remote script tile's ring over its icon, is in ssh-script.spec.ts: it needs the real helper.)

type Rec = { testid: string; cls: string; tag: string; parent: string; duration: number; delay: number; frames: { transform?: string; opacity?: number }[] };

async function probe(page: Page) {
	await page.addInitScript(() => {
		const recs: unknown[] = [];
		(window as unknown as { __anims: unknown[] }).__anims = recs;
		const orig = Element.prototype.animate;
		Element.prototype.animate = function (this: Element, f: Keyframe[] | PropertyIndexedKeyframes | null, o?: number | KeyframeAnimationOptions) {
			const a = orig.call(this, f, o);
			try {
				const t = a.effect!.getComputedTiming();
				recs.push({
					testid: this.getAttribute('data-testid') ?? '',
					cls: this.getAttribute('class') ?? '',
					tag: this.tagName.toLowerCase(),
					parent: this.parentElement?.getAttribute('class') ?? '',
					duration: Number(t.duration),
					delay: Number(t.delay ?? 0),
					frames: (a.effect as KeyframeEffect).getKeyframes().map((k) => ({
						...(k.transform !== undefined ? { transform: String(k.transform) } : {}),
						...(k.opacity !== undefined ? { opacity: Number(k.opacity) } : {})
					}))
				});
			} catch {
				/* recording never changes what the page does */
			}
			return a;
		};
	});
}
const recs = (page: Page) => page.evaluate(() => (window as unknown as { __anims: Rec[] }).__anims.slice());
const clearRecs = (page: Page) => page.evaluate(() => { (window as unknown as { __anims: unknown[] }).__anims.length = 0; });
/** Running animations now (document.getAnimations()), on elements matching `sel`. */
const runningOn = (page: Page, sel: string) =>
	page.evaluate((s) => document.getAnimations().filter((a) => {
		const t = (a.effect as KeyframeEffect | null)?.target;
		return a.playState === 'running' && !!t && t.matches(s);
	}).length, sel);

let seq = 0;
const made: string[] = [];
// The wire form (data rework §4.1), seeded through seedDashboard: a tile on a tab placed by its corner on the
// 48-column grid (its size sets its span).
const kid = (id: string, name: string, x: number): WireItem => ({
	id, kind: 'link', name, icon: 'mdi:lan', size: 'medium', placement: { x, y: 0 },
	link: { url: `https://${name.toLowerCase()}.example.lan/`, openMode: 'newtab', statusCheck: false }
});

async function importDash(page: Page, context: BrowserContext) {
	const p = `banim${Date.now().toString(36)}${(seq++).toString(36)}`;
	const id = (s: string) => `${p}-${s}`;
	const d = await seedDashboard(page, context, `anim ${p}`, `/${p}`, [
		{ id: id('t1'), name: 'One', stopsStatusChecks: false, items: [kid(id('a'), 'Alpha', 0), kid(id('b'), 'Bravo', 6)] },
		{ id: id('t2'), name: 'Two', stopsStatusChecks: false, items: [kid(id('c'), 'Charlie', 0)] }
	]);
	made.push(d.id);
	return { path: d.path, id };
}

test.afterEach(async ({ page, context }) => {
	while (made.length) {
		const id = made.pop()!;
		const cfg = await (await page.request.get('/api/config')).json();
		const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
		if (rev === undefined) continue;
		await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, { headers: { 'X-CSRF-Token': await getCsrfToken(context) } });
	}
});

test.describe('batch A animations in a real browser', () => {
	test.use({ viewport: { width: 1280, height: 900 } });

	test('5: switching tabs slides the new tab in, 120 px from the side of the change, 1500 ms; not on load', async ({ page, context }) => {
		const f = await importDash(page, context);
		await probe(page);
		await page.goto(f.path);
		await expect(page.locator(`[data-node-id="${f.id('a')}"]`)).toBeVisible();
		await page.waitForTimeout(300);
		expect((await recs(page)).filter((r) => r.cls.includes('tab-canvas')), 'nothing on first load').toEqual([]);

		await page.getByRole('tab', { name: 'Switch to Two tab' }).click();
		await expect(page.locator(`[data-node-id="${f.id('c')}"]`)).toBeVisible();
		await page.waitForTimeout(150);
		expect(await runningOn(page, '.tab-canvas'), 'it is playing now').toBe(1);
		const next = (await recs(page)).filter((r) => r.cls.includes('tab-canvas'));
		expect(next).toHaveLength(1);
		expect(next[0].duration).toBe(1500);
		expect(next[0].frames[0]).toMatchObject({ transform: 'translateX(120px)', opacity: 0 });
		await page.waitForTimeout(1500);
		// Afterwards: no transform left on the content, and the panel has its own overflow back.
		expect(await page.evaluate(() => getComputedStyle(document.querySelector('.tab-canvas')!).transform)).toBe('none');
		expect(await page.evaluate(() => (document.querySelector('.canvas-panel') as HTMLElement).style.overflowX)).toBe('');

		await clearRecs(page);
		await page.getByRole('tab', { name: 'Switch to One tab' }).click();
		await page.waitForTimeout(100);
		const back = (await recs(page)).filter((r) => r.cls.includes('tab-canvas'));
		expect(back[0].frames[0].transform).toBe('translateX(-120px)');
	});

	test('4: Undo and Redo glow what changed: an accent outline on the tile, 1.5 s', async ({ page, context }) => {
		const f = await importDash(page, context);
		await probe(page);
		await page.goto(f.path);
		await page.locator('[aria-label="Enter edit mode"]').click();
		await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
		const a = page.locator(`.tab-canvas [data-node-id="${f.id('a')}"]`);
		await a.click();
		await page.keyboard.press('Delete');
		await page.getByRole('dialog', { name: /Delete/ }).getByRole('button', { name: 'Delete' }).click();
		await expect(a).toHaveCount(0);
		await page.waitForTimeout(400);
		expect((await recs(page)).filter((r) => r.testid === 'flourish-glow'), 'an edit never glows').toEqual([]);

		await page.keyboard.press('Control+z');
		await expect(a).toBeVisible();
		await page.waitForTimeout(300);
		// On screen now: the glow layer inside Alpha's tile, playing.
		const glow = a.locator('[data-testid="flourish-glow"]');
		await expect(glow).toHaveCount(1);
		expect(await runningOn(page, '[data-testid="flourish-glow"]')).toBe(1);
		const op = Number(await glow.evaluate((el) => getComputedStyle(el).opacity));
		expect(op, 'clearly visible a moment in').toBeGreaterThan(0.5);
		const border = await glow.evaluate((el) => getComputedStyle(el).borderTopWidth);
		expect(parseFloat(border)).toBeGreaterThanOrEqual(3);
		const g = (await recs(page)).filter((r) => r.testid === 'flourish-glow');
		expect(g).toHaveLength(1);
		expect(g[0].duration).toBe(1500);
		await page.waitForTimeout(1500);
		await expect(page.locator('[data-testid="flourish-glow"]')).toHaveCount(0);

		await clearRecs(page);
		await page.keyboard.press('Control+Shift+z');
		await expect(a).toHaveCount(0);
		await page.keyboard.press('Control+z');
		await page.waitForTimeout(300);
		expect((await recs(page)).filter((r) => r.testid === 'flourish-glow').length, 'undo glows again').toBe(1);
	});

	test('2: Settings › HOPS helpers: a computer coming online pulses with two rings (1.5 s); a new one slides in (600 ms); not on load', async ({ page }) => {
		const base = { account: 'jo', os: 'linux', arch: 'amd64', version: '3.2.0', link: 1, factsAt: new Date().toISOString(), factsShortened: { os: false, arch: false, version: false, account: false }, createdAt: new Date().toISOString(), lastSeen: new Date().toISOString() };
		let list = [{ ...base, id: 'aa11', name: 'anim-pc', online: false }];
		await page.route('**/api/helpers', (route) =>
			route.request().method() === 'GET' ? route.fulfill({ json: list }) : route.continue());
		await probe(page);
		await page.goto('/settings/helpers');
		const row = (name: string) => page.getByRole('listitem', { name });
		await expect(row('anim-pc')).toHaveAttribute('data-state', 'offline');
		// The page reads the global Animations setting itself.
		await expect.poll(() => page.evaluate(() => fetch('/api/settings').then((r) => r.ok))).toBe(true);
		await page.waitForTimeout(300);
		expect(await recs(page), 'nothing on first load').toEqual([]);

		list = [{ ...base, id: 'aa11', name: 'anim-pc', online: true }, { ...base, id: 'bb22', name: 'new-pc', online: true }];
		await expect(row('anim-pc')).toHaveAttribute('data-state', /online|outdated/, { timeout: 8000 });
		await page.waitForTimeout(200);
		expect(await runningOn(page, '.dot'), 'the dot pulses now').toBe(1);
		expect(await runningOn(page, '[data-testid="flourish-pulse-ring"]'), 'its rings are out').toBeGreaterThanOrEqual(1);
		const r = await recs(page);
		const dot = r.filter((x) => x.cls.includes('dot'));
		expect(dot).toHaveLength(1);
		expect(dot[0].duration).toBe(1500);
		const rings = r.filter((x) => x.testid === 'flourish-pulse-ring');
		expect(rings.map((x) => x.delay)).toEqual([0, 500]);
		expect(rings.every((x) => x.parent.includes('dot'))).toBe(true);
		const slide = r.filter((x) => x.tag === 'li');
		expect(slide).toHaveLength(1);
		expect(slide[0].duration).toBe(600);
		expect(slide[0].frames[0]).toMatchObject({ opacity: 0 });
		await page.waitForTimeout(1600);
		await expect(page.locator('[data-testid="flourish-pulse-ring"]')).toHaveCount(0);
	});
});
