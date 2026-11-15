import { test, expect, type Page } from './fixtures';

// The party easter egg (triple-click the HOPS logo while editing): the owner's dancing HOPS bunny in
// the middle, shimmering hop cones overhead, and "Party time - Escape to cancel" in neon. It runs
// until Escape, a click or tap, leaving edit mode (the vitest, PartyTime.test.ts) or leaving the
// dashboard. Its pictures load only when it starts. The old Konami code does nothing.

async function enterEdit(page: Page) {
	await page.goto('/');
	await page.locator('[aria-label="Enter edit mode"]').click();
	await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
}

async function trigger(page: Page) {
	await enterEdit(page);
	await page.locator('a.logo').click({ clickCount: 3 });
	await expect(page.getByRole('dialog', { name: 'Party time' })).toBeVisible();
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
	test('triple-click while editing: the bunny, the cones and the text; still there after 6 s', async ({ page }) => {
		await page.emulateMedia({ reducedMotion: 'no-preference' });
		const requests = watchPartyRequests(page);
		await enterEdit(page);
		// Nothing of the party loads with the page.
		expect(requests, 'party pictures fetched before the party').toEqual([]);

		await page.locator('a.logo').click({ clickCount: 3 });
		const party = page.getByRole('dialog', { name: 'Party time' });
		await expect(party).toBeVisible();
		await expect(party).toBeFocused();
		const bunny = party.getByTestId('party-bunny');
		await expect(bunny).toBeVisible();
		await expect(bunny).toHaveAttribute('src', '/party/bunny-dance.webp');
		// Served by HOPS itself, and it decodes (a real picture, not a fallback page).
		await expect.poll(() => bunny.evaluate((el: HTMLImageElement) => el.complete && el.naturalWidth)).toBe(360);
		expect(await party.getByTestId('party-cone').count()).toBeGreaterThanOrEqual(5);
		await expect.poll(() => party.locator('[data-testid="party-cone"] img').first().evaluate((el: HTMLImageElement) => el.naturalWidth)).toBe(320);
		await expect(party.getByTestId('party-text')).toContainText('Party time - Escape to cancel');
		for (const url of requests) expect(new URL(url).origin).toBe(new URL(page.url()).origin);

		// The cones sit in the top third of the screen.
		const vh = page.viewportSize()!.height;
		for (const box of await party.getByTestId('party-cone').evaluateAll((els) => els.map((e) => e.getBoundingClientRect().top))) {
			expect(box).toBeLessThan(vh / 3);
		}

		await page.waitForTimeout(6000);
		await expect(party).toBeVisible();
	});

	test('the words are visibly apart, and on a 360 px phone they wrap only between words', async ({ page }) => {
		// Entered at desktop width (the pencil is in a menu on a phone), then the screen narrows.
		await trigger(page);
		for (const width of [1280, 360]) {
			await page.setViewportSize({ width, height: width === 360 ? 740 : 720 });
			const text = page.getByTestId('party-text');
			const words = await text.locator('.word').evaluateAll((ws) =>
				ws.map((w) => Array.from(w.querySelectorAll('.ch'), (c) => c.getBoundingClientRect()).map((r) => ({ l: r.left, r: r.right, t: r.top })))
			);
			expect(words.length).toBe(6); // Party, time, -, Escape, to, cancel

			// Every letter is on the screen, and each word stays on one line.
			for (const w of words) for (const c of w) expect(c.r, `width ${width}`).toBeLessThanOrEqual(width);
			for (const w of words) for (const c of w) expect(Math.abs(c.t - w[0].t), `width ${width}`).toBeLessThan(1);

			// The gap from "Party" to "time" is wider than any gap between letters of a word.
			const [party, time] = words;
			const letterGaps = party.slice(1).map((c, i) => c.l - party[i].r);
			const wordGap = time[0].l - party[party.length - 1].r;
			if (Math.abs(time[0].t - party[0].t) < 1) {
				expect(wordGap, `width ${width}`).toBeGreaterThan(Math.max(...letterGaps) + 4);
			}
			if (width === 1280) {
				expect(Math.abs(time[0].t - party[0].t)).toBeLessThan(1); // one row on a wide screen
				expect(wordGap).toBeGreaterThan(Math.max(...letterGaps) + 4);
			}
		}
		await page.keyboard.press('Escape');
		await expect(page.getByTestId('party-time')).toHaveCount(0);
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

	test('reduced motion: the still pictures and fixed colours', async ({ page }) => {
		await page.emulateMedia({ reducedMotion: 'reduce' });
		await trigger(page);
		const party = page.getByRole('dialog', { name: 'Party time' });
		await expect(party).toHaveAttribute('data-motion', 'still');
		await expect(party.getByTestId('party-bunny')).toHaveAttribute('src', '/party/bunny-still.webp');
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
