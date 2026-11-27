import { test, expect, type Page } from './fixtures';
import { RELEASE } from '../hops-bin';
import { PARTY_THEMES, themePictures, areaOnScreen, type PartyTheme } from '../../../frontend/src/lib/components/partyThemes';

// The party easter egg (triple-click the HOPS logo while editing): one of five themes, each a
// full-screen backdrop, the owner's HOPS bunny in the middle, hops placed to suit the scene, and the
// theme's tagline on its own dark band with "Escape to cancel" under it. It runs until Escape, a click
// or tap, leaving edit mode (the vitest, PartyTime.test.ts) or leaving the dashboard. Its pictures load
// only when it starts, and only the chosen theme's. The old Konami code does nothing.
//
// The harness's dev build (-tags dev) shows the themes in order, one per party (per browser tab);
// the release build (HOPS_TEST_BUILD=release) picks at random, so these tests read which one is on.

const CYCLE_KEY = 'hops.partyCycle';

async function enterEdit(page: Page) {
	await page.goto('/');
	await page.locator('[aria-label="Enter edit mode"]').click();
	await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
}

async function trigger(page: Page): Promise<PartyTheme> {
	await enterEdit(page);
	return tripleClick(page);
}

async function tripleClick(page: Page): Promise<PartyTheme> {
	await page.locator('a.logo').click({ clickCount: 3 });
	const party = page.getByRole('dialog', { name: 'Party time' });
	await expect(party).toBeVisible();
	const id = await party.getAttribute('data-theme');
	const theme = PARTY_THEMES.find((t) => t.id === id);
	expect(theme, `unknown theme ${id}`).toBeTruthy();
	return theme!;
}

/** Every request for a party picture, from the moment this is called. */
function watchPartyRequests(page: Page) {
	const seen: string[] = [];
	page.on('request', (r) => {
		if (new URL(r.url()).pathname.startsWith('/party/')) seen.push(r.url());
	});
	return seen;
}

test.describe('party time', () => {
	test("triple-click while editing: the theme's backdrop, bunny, hops and tagline; still there after 6 s", async ({ page }) => {
		await page.emulateMedia({ reducedMotion: 'no-preference' });
		const requests = watchPartyRequests(page);
		await enterEdit(page);
		// Nothing of the party loads with the page.
		expect(requests, 'party pictures fetched before the party').toEqual([]);

		const theme = await tripleClick(page);
		if (!RELEASE) expect(theme.id, 'the dev build starts at the first theme').toBe('disco');
		const party = page.getByRole('dialog', { name: 'Party time' });
		await expect(party).toBeFocused();
		const bunny = party.getByTestId('party-bunny');
		await expect(bunny).toBeVisible();
		await expect(bunny).toHaveAttribute('src', theme.bunny.anim);
		// Served by HOPS itself, and they decode (real pictures, not a fallback page).
		await expect.poll(() => bunny.evaluate((el: HTMLImageElement) => el.complete && el.naturalWidth)).toBeGreaterThanOrEqual(320);
		const backdrop = party.getByTestId('party-backdrop');
		await expect.poll(() => backdrop.evaluate((el: HTMLImageElement) => el.complete && el.naturalWidth)).toBeGreaterThan(1000);
		await expect(backdrop).toHaveClass(/loaded/);
		expect(await party.getByTestId('party-hop').count()).toBe(theme.hop.at.length);
		await expect.poll(() => party.locator('[data-testid="party-hop"] img').first().evaluate((el: HTMLImageElement) => el.naturalWidth)).toBe(320);
		await expect(party.getByTestId('party-text')).toContainText(theme.tagline);
		await expect(party.getByTestId('party-hint')).toHaveText('Escape to cancel');
		await expect(party.getByRole('alert')).toHaveCount(0);

		// Only this theme's pictures, all from HOPS itself.
		const own = new Set(themePictures(theme));
		for (const url of requests) {
			expect(new URL(url).origin).toBe(new URL(page.url()).origin);
			expect(own.has(new URL(url).pathname), url).toBe(true);
		}

		await page.waitForTimeout(6000);
		await expect(party).toBeVisible();
	});

	test('the dev build shows the next theme each party, and every theme draws', async ({ page }) => {
		test.skip(RELEASE, 'the release build picks a theme at random (PartyTime.test.ts covers the pick)');
		await enterEdit(page);
		for (const want of [...PARTY_THEMES, PARTY_THEMES[0]]) {
			const theme = await tripleClick(page);
			expect(theme.id).toBe(want.id);
			const party = page.getByRole('dialog', { name: 'Party time' });
			await expect(party.getByTestId('party-text')).toContainText(want.tagline);
			await expect.poll(() => party.getByTestId('party-bunny').evaluate((el: HTMLImageElement) => el.complete && el.naturalWidth)).toBeGreaterThan(0);
			await expect(party.getByTestId('party-backdrop')).toHaveClass(/loaded/);
			if (want.extra) expect(await party.getByTestId('party-extra').count()).toBe(want.extra.at.length);
			await expect(party.getByRole('alert')).toHaveCount(0);
			await page.keyboard.press('Escape');
			await expect(page.getByTestId('party-time')).toHaveCount(0);
		}
	});

	test('the words are visibly apart, and on the narrowest window that edits (720 px) they wrap only between words, never inside a quoted name', async ({ page }) => {
		// The longest tagline (disco) where the build lets the test choose it.
		await page.goto('/');
		if (!RELEASE) await page.evaluate((k) => sessionStorage.setItem(k, '4'), CYCLE_KEY);
		// Entered at desktop width, then the screen narrows. The party runs only while editing, and a screen
		// narrower than 720 px can't edit (Task 109), so 720 px is the narrowest it is seen at.
		const theme = await trigger(page);
		if (!RELEASE) expect(theme.id).toBe('disco');
		const tagWords = theme.tagline.split(' ');
		for (const width of [1280, 720]) {
			await page.setViewportSize({ width, height: width === 720 ? 740 : 720 });
			const text = page.getByTestId('party-text');
			const words = await text.locator('.word').evaluateAll((ws) =>
				ws.map((w) => Array.from(w.querySelectorAll('.ch'), (c) => c.getBoundingClientRect()).map((r) => ({ l: r.left, r: r.right, t: r.top })))
			);
			expect(words.length).toBe(tagWords.length);

			// Every letter is on the screen, and each word stays on one line.
			for (const w of words) for (const c of w) expect(c.r, `width ${width}`).toBeLessThanOrEqual(width);
			for (const w of words) for (const c of w) expect(Math.abs(c.t - w[0].t), `width ${width}`).toBeLessThan(1);

			// The gap between the first two words is wider than any gap between letters of a word.
			const [first, second] = words;
			const letterGaps = first.slice(1).map((c, i) => c.l - first[i].r);
			if (Math.abs(second[0].t - first[0].t) < 1) {
				expect(second[0].l - first[first.length - 1].r, `width ${width}`).toBeGreaterThan(Math.max(0, ...letterGaps) + 4);
			}
			// A name in quote marks (the song) stays on one row.
			const quoted = tagWords.flatMap((t, i) => (t.startsWith('"') ? [i] : []));
			for (const start of quoted) {
				const end = tagWords.findIndex((t, i) => i >= start && t.endsWith('"'));
				for (let i = start + 1; i <= end; i++) expect(Math.abs(words[i][0].t - words[start][0].t), `width ${width}`).toBeLessThan(1);
			}
			// The hint sits under the tagline, on screen.
			const hint = await page.getByTestId('party-hint').boundingBox();
			const tag = await text.boundingBox();
			expect(hint!.y).toBeGreaterThanOrEqual(tag!.y + tag!.height - 1);
			expect(hint!.x + hint!.width).toBeLessThanOrEqual(width);
		}
		// Narrower still, editing ends, and the party with it.
		await page.setViewportSize({ width: 360, height: 740 });
		await expect(page.getByRole('toolbar', { name: 'Editing' })).toHaveCount(0);
		await expect(page.getByTestId('party-time')).toHaveCount(0);
	});

	test('disco: no hop cone sits on the mirror ball, on a desktop or the narrowest screen that edits, even after a resize', async ({ page }) => {
		test.skip(RELEASE, 'the release build picks a theme at random; PartyTime.test.ts covers the geometry');
		const theme = await trigger(page);
		expect(theme.id).toBe('disco');
		const party = page.getByRole('dialog', { name: 'Party time' });
		// A window narrower than 720 px never edits, so never parties (Task 109): 720 px tall and short instead.
		for (const [width, height] of [[1280, 800], [720, 844], [720, 740], [1920, 1080], [1024, 400]]) {
			await page.setViewportSize({ width, height });
			// The party notices its new size a moment later, and the cones move to their new places then.
			await expect(async () => {
				// The cones as drawn (the part of the picture that is not see-through), at rest.
				const got = await party.evaluate((el) => ({
					w: el.clientWidth,
					h: el.clientHeight,
					cones: Array.from(el.querySelectorAll('[data-testid="party-hop"]'), (c) => {
						const r = c.getBoundingClientRect();
						return { l: r.left + r.width * (78 / 320), r: r.left + r.width * (242 / 320), t: r.top + r.height * (30 / 320), b: r.top + r.height * (290 / 320) };
					})
				}));
				const ball = areaOnScreen(theme.keepClear!, got.w, got.h);
				expect(got.cones.length).toBe(theme.hop.at.length);
				for (const c of got.cones) {
					const overlaps = c.l < ball.right && c.r > ball.left && c.t < ball.bottom && c.b > ball.top;
					expect(overlaps, `${width}x${height}: cone ${JSON.stringify(c)} on ball ${JSON.stringify(ball)}`).toBe(false);
					expect(c.l, `${width}x${height}`).toBeGreaterThanOrEqual(0);
					expect(c.r, `${width}x${height}`).toBeLessThanOrEqual(got.w);
				}
			}).toPass({ timeout: 5000 });
		}
		await page.keyboard.press('Escape');
	});

	test('the server convoy and the bottles really move across the screen', async ({ page }) => {
		test.skip(RELEASE, 'the release build picks a theme at random');
		await page.emulateMedia({ reducedMotion: 'no-preference' });
		for (const [place, id] of [['2', 'server-room'], ['3', 'high-seas']] as const) {
			await page.goto('/');
			await page.evaluate(([k, v]) => sessionStorage.setItem(k, v), [CYCLE_KEY, place]);
			const theme = await trigger(page);
			expect(theme.id).toBe(id);
			const party = page.getByRole('dialog', { name: 'Party time' });
			const xs = () => party.locator('[data-testid="party-hop"]').evaluateAll((els) => els.map((e) => e.getBoundingClientRect().left));
			const names = await party.locator('[data-testid="party-hop"]').first().evaluate((el) =>
				el.getAnimations({ subtree: true }).filter((a) => a.playState === 'running').map((a) => (a as CSSAnimation).animationName)
			);
			expect(names.some((n) => n.includes('move-cross')), names.join()).toBe(true);
			expect(names.some((n) => n.includes(id === 'server-room' ? 'move-hop' : 'move-rock')), names.join()).toBe(true);
			const before = await xs();
			await page.waitForTimeout(1200);
			const after = await xs();
			expect(after.every((x, i) => Math.abs(x - before[i]) > 2), `${id} ${before} -> ${after}`).toBe(true);
			await page.keyboard.press('Escape');
			await expect(page.getByTestId('party-time')).toHaveCount(0);
		}
	});

	test('Escape ends it, focus goes back, and nothing else reacts', async ({ page }) => {
		await trigger(page);
		await page.keyboard.press('Escape');
		await expect(page.getByTestId('party-time')).toHaveCount(0);
		await expect(page.locator('a.logo')).toBeFocused();
		// Still editing: Escape only ended the party.
		await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
		await expect(page.locator('img[src^="/party/"]')).toHaveCount(0);
	});

	test('a click anywhere ends it', async ({ page }) => {
		await trigger(page);
		await page.mouse.click(40, page.viewportSize()!.height - 40);
		await expect(page.getByTestId('party-time')).toHaveCount(0);
	});

	test('a backdrop that fails to load leaves the dark overlay and says so', async ({ page }) => {
		await page.route('**/party/*/backdrop.webp', (r) => r.fulfill({ status: 500, body: 'no' }));
		await trigger(page);
		const party = page.getByRole('dialog', { name: 'Party time' });
		await expect(party.getByTestId('party-backdrop')).toHaveCount(0);
		await expect(party.getByRole('alert')).toContainText("didn't load");
		await expect(party.getByTestId('party-bunny')).toBeVisible();
		await page.keyboard.press('Escape');
		await expect(page.getByTestId('party-time')).toHaveCount(0);
	});

	test('reduced motion: the still pictures and fixed colours', async ({ page }) => {
		await page.emulateMedia({ reducedMotion: 'reduce' });
		const theme = await trigger(page);
		const party = page.getByRole('dialog', { name: 'Party time' });
		await expect(party).toHaveAttribute('data-motion', 'still');
		await expect(party.getByTestId('party-bunny')).toHaveAttribute('src', theme.bunny.still);
		const running = await party.evaluate((el) => el.getAnimations({ subtree: true }).filter((a) => a.playState === 'running').length);
		expect(running).toBe(0);
	});

	test('outside edit mode a triple-click does nothing', async ({ page }) => {
		const requests = watchPartyRequests(page);
		await page.goto('/');
		await expect(page.locator('a.logo')).toBeVisible();
		await page.locator('a.logo').click({ clickCount: 3 });
		await page.waitForTimeout(500);
		await expect(page.getByTestId('party-time')).toHaveCount(0);
		expect(requests).toEqual([]);
	});

	test('the old Konami code does nothing', async ({ page }) => {
		await enterEdit(page);
		await page.locator('body').click({ position: { x: 5, y: 300 } });
		for (const k of ['ArrowUp', 'ArrowUp', 'ArrowDown', 'ArrowDown', 'ArrowLeft', 'ArrowRight', 'ArrowLeft', 'ArrowRight', 'b', 'a']) {
			await page.keyboard.press(k);
		}
		await page.waitForTimeout(500);
		await expect(page.getByTestId('party-time')).toHaveCount(0);
		await expect(page.locator('.party-mode')).toHaveCount(0);
	});
});
