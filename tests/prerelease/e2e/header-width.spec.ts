// Reported: "on the header the left part has a lot of space to its left and the right part a lot of
// space on its right". The header's contents span the full width with the same 2rem gutter as the
// tab bar and canvas below, so on a wide screen the logo lines up with the tabs and the controls with
// the canvas's right edge.
import { test, expect } from './fixtures';

test.use({ viewport: { width: 1920, height: 900 } });

test('header contents use the full width, aligned with the tab bar and canvas', async ({ page }) => {
  await page.goto('/');
  const nav = page.locator('.nav-content');
  await expect(nav).toBeVisible();
  const navBox = (await nav.boundingBox())!;
  // The page's width: the window less the scrollbar's room, which the page always keeps (Task 38:
  // scrollbar-gutter, so nothing moves sideways when a scrollbar comes or goes).
  const pageW = await page.evaluate(() => document.body.getBoundingClientRect().width);
  expect(navBox.x).toBeLessThanOrEqual(1);
  expect(navBox.width).toBeGreaterThanOrEqual(pageW - 2);

  const firstLeft = await nav.evaluate((el) => (el.firstElementChild as HTMLElement).getBoundingClientRect().left);
  const right = page.locator('.nav-right');
  const rightEdge = await right.evaluate((el) => el.getBoundingClientRect().right);
  expect(firstLeft).toBeGreaterThanOrEqual(30);
  expect(firstLeft).toBeLessThanOrEqual(40);
  expect(pageW - rightEdge).toBeGreaterThanOrEqual(30);
  expect(pageW - rightEdge).toBeLessThanOrEqual(40);

  const tabs = page.locator('.dashboard-header');
  if (await tabs.count()) {
    const tabsLeft = await tabs.first().evaluate((el) => {
      const r = el.getBoundingClientRect();
      return r.left + parseFloat(getComputedStyle(el).paddingLeft);
    });
    expect(Math.abs(firstLeft - tabsLeft)).toBeLessThanOrEqual(8);
  }
});
