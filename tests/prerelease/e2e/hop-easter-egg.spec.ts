import { test, expect, type Page } from '@playwright/test';
import { releaseEditLeases } from '../helpers';

// The hopping-bunny easter egg (triple-click the HOPS logo while editing): the HOPS rabbit hops across
// and eats hop plants of three cones each. With reduced motion asked for, nothing hops: the rabbit and
// its plants show still for about 2 s, fading in and then out.

async function trigger(page: Page) {
	await page.goto('/');
	await page.locator('[aria-label="Enter edit mode"]').click();
	await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
	await page.locator('a.logo').click({ clickCount: 3 });
	await expect(page.getByTestId('hop-animation')).toBeAttached();
}

const xOf = (page: Page, sel: string) =>
	page.locator(sel).evaluate((el) => el.getBoundingClientRect().x);
const opacityOf = (page: Page, sel: string) =>
	page.locator(sel).evaluate((el) => Number(getComputedStyle(el).opacity));

test.describe('hop easter egg', () => {
	// Each test ends in edit mode on the Sample. Playwright closes the page without its pagehide
	// release, so without this the next test's Edit is refused: the Sample is "being edited in another
	// browser" for 2 minutes.
	test.afterEach(async ({ page }) => {
		await releaseEditLeases(page);
	});

	test('reduced motion: the rabbit and its plants stay still, fade in and out over about 2 s', async ({ page }) => {
		await page.emulateMedia({ reducedMotion: 'reduce' });
		await trigger(page);
		const egg = page.getByTestId('hop-animation');
		await expect(egg.locator('.hop-plant')).toHaveCount(5);

		// Fades in: visible within a moment, then fully shown.
		await expect.poll(() => opacityOf(page, '.hopper'), { timeout: 1500 }).toBeGreaterThan(0.95);
		const x0 = await xOf(page, '.hopper');
		const plantX0 = await xOf(page, '.plant-3');
		await page.waitForTimeout(500);
		// Nothing hops and nothing is eaten.
		expect(Math.abs((await xOf(page, '.hopper')) - x0)).toBeLessThan(0.5);
		expect(Math.abs((await xOf(page, '.plant-3')) - plantX0)).toBeLessThan(0.5);
		expect(await opacityOf(page, '.plant-3')).toBeGreaterThan(0.95);
		const names = await page.locator('.hopper').evaluate((el) => el.getAnimations().map((a) => (a as CSSAnimation).animationName));
		expect(names.some((n) => /hop-across/.test(n)), `animations ${names}`).toBe(false);

		// Fades out, and is gone by the end (about 2 s, well before the 3 s the egg lasts).
		await expect.poll(() => opacityOf(page, '.hopper'), { timeout: 2500 }).toBeLessThan(0.05);
		await expect(egg).toHaveCount(0, { timeout: 2000 });
	});

	test('no preference: the rabbit hops across', async ({ page }) => {
		await page.emulateMedia({ reducedMotion: 'no-preference' });
		await trigger(page);
		const x0 = await xOf(page, '.hopper');
		await expect.poll(() => xOf(page, '.hopper'), { timeout: 2000 }).toBeGreaterThan(x0 + 100);
	});
});
