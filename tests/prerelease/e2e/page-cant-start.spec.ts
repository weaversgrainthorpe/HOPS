import { test, expect, type Browser, type Page } from './fixtures';

// HOPS's page is drawn by its own scripts. When they can't be loaded, or JavaScript is off, a plain page that is part of
// the HTML says so in HOPS's words (Task 9.60): never an empty page, and never SvelteKit's "500 | Internal Error".

const TITLE = "HOPS couldn't show this page";
const card = (page: Page) => page.locator('#hops-not-shown');

/** A page of its own, signed out, that reports what the security policy refused. */
async function opened(browser: Browser, options: Parameters<Browser['newContext']>[0] = {}) {
  const context = await browser.newContext({ storageState: undefined, serviceWorkers: 'block', ...options });
  const page = await context.newPage();
  const refused: string[] = [];
  page.on('console', (m) => { if (/Content.Security.Policy/i.test(m.text())) refused.push(m.text()); });
  return { page, refused };
}

/** The card's words and ways on, whole, and nothing of SvelteKit's. */
async function expectCard(page: Page, words: RegExp, where = '.not-loaded') {
  await expect(card(page).getByRole('heading', { level: 1, name: TITLE })).toBeVisible();
  await expect(card(page).locator(where)).toBeVisible();
  await expect(card(page).locator(where)).toHaveText(words);
  await expect(page.locator('body')).not.toContainText('Internal Error');
  await expect(card(page).getByRole('link', { name: 'Go home' })).toHaveAttribute('href', '/');
  await expect(card(page).getByRole('link', { name: 'Retry' })).toBeVisible();
}

const colours = (page: Page) => card(page).evaluate((e) => [getComputedStyle(e).backgroundColor, getComputedStyle(e.querySelector('h1')!).color]);
const DARK = ['rgb(15, 23, 42)', 'rgb(241, 245, 249)'];
const LIGHT = ['rgb(248, 250, 252)', 'rgb(15, 23, 42)'];

for (const [what, blocked] of [['every script', /\/_app\/.*\.js/], ['only the pages\' scripts', /\/_app\/immutable\/nodes\/.*\.js/]] as const) {
  test(`${what} can't be loaded: the page says so, and Retry opens HOPS once they can`, async ({ browser }) => {
    const { page, refused } = await opened(browser);
    await page.route(blocked, (r) => r.abort());
    await page.goto('/settings/global');
    await expectCard(page, /Part of HOPS couldn't be loaded/);
    await expect(card(page)).not.toContainText('JavaScript');
    expect(await colours(page), "HOPS's own dark, as nothing else was chosen").toEqual(DARK);
    expect(refused, 'the security policy refused nothing').toEqual([]);
    await page.unroute(blocked);
    await card(page).getByRole('link', { name: 'Retry' }).click();
    await expect(page.locator('.app-root')).toBeVisible();
    await expect(card(page)).toHaveCount(0);
    await expect(page, 'the same address').toHaveURL(/\/settings\/global$/);
  });

  test(`${what} can't be loaded: light where Light was chosen, and where Auto follows a light computer`, async ({ browser }) => {
    for (const [chosen, computer, want] of [['light', 'dark', LIGHT], ['auto', 'light', LIGHT], ['auto', 'dark', DARK], ['dark', 'light', DARK]] as const) {
      const { page } = await opened(browser, { colorScheme: computer });
      await page.addInitScript((t) => localStorage.setItem('hops_theme', t), chosen);
      await page.route(blocked, (r) => r.abort());
      await page.goto('/');
      await expect(card(page)).toBeVisible();
      await expect.poll(() => colours(page), `${chosen} on a ${computer} computer`).toEqual(want);
    }
  });
}

test('JavaScript is off: the page says so, and its links work', async ({ browser }) => {
  const { page } = await opened(browser, { javaScriptEnabled: false, viewport: { width: 390, height: 700 } });
  await page.goto('/some-dashboard');
  await expectCard(page, /HOPS needs JavaScript, and it's turned off in this browser/, 'noscript p');
  await expect(card(page).locator('.not-loaded')).toBeHidden();
  const size = await card(page).evaluate((e) => [e.scrollWidth, e.clientWidth]);
  expect(size[0], 'nothing scrolls sideways').toBeLessThanOrEqual(size[1]);
  const again = page.waitForRequest((r) => r.isNavigationRequest() && new URL(r.url()).pathname === '/some-dashboard', { timeout: 5000 });
  await card(page).getByRole('link', { name: 'Retry' }).click();
  await again; // the page is asked for again: the address alone would be the same after a dead link too
  await expect(page).toHaveURL(/\/some-dashboard$/);
  await card(page).getByRole('link', { name: 'Go home' }).click();
  await expect(page).toHaveURL(/\/$/);
  await page.context().close(); // nothing can be run in a page with no JavaScript, so the clean-up after each test couldn't
});

test('an ordinary start never shows it, a slow one neither', async ({ browser }) => {
  const { page } = await opened(browser);
  const shown: string[] = [];
  await page.exposeFunction('__cardShown', (at: string) => { shown.push(at); });
  await page.addInitScript(() => {
    const look = () => {
      const e = document.getElementById('hops-not-shown');
      if (e && e.getClientRects().length > 0) (window as unknown as { __cardShown: (at: string) => void }).__cardShown(String(performance.now()));
      requestAnimationFrame(look);
    };
    requestAnimationFrame(look);
  });
  // HOPS's layout is held back until the page without it has been looked at.
  let letGo = () => {};
  const held = new Promise<void>((ok) => { letGo = ok; });
  const asked = page.waitForRequest(/\/_app\/immutable\/nodes\/0\..*\.js/);
  await page.route(/\/_app\/immutable\/nodes\/0\..*\.js/, async (r) => {
    await held;
    await r.continue();
  });
  await page.goto('/', { waitUntil: 'commit' });
  await asked;
  await expect(card(page), 'it is there, unseen').toBeAttached();
  await expect(card(page), 'unseen while HOPS is loading').toBeHidden();
  // A browser extension's own errors, thrown and rejected, say nothing about HOPS.
  for (const scheme of ['chrome-extension', 'moz-extension', 'safari-web-extension']) {
    await page.evaluate(`setTimeout(() => { throw new Error('an extension of https://example.com'); });
      void Promise.reject(new Error('an extension of https://example.com'));
      //# sourceURL=${scheme}://abcdef/content.js`);
  }
  await page.evaluate(() => new Promise((ok) => setTimeout(() => requestAnimationFrame(() => requestAnimationFrame(ok)))));
  letGo();
  await expect(page.locator('.app-root')).toBeVisible();
  await expect(card(page), 'gone once HOPS is on screen').toHaveCount(0);
  // A later fault is the running page's to tell: nothing may cover it.
  await page.evaluate(() => { void Promise.reject(new Error('a later fault')); });
  await expect(page.locator('.app-root')).toBeVisible();
  expect(shown).toEqual([]);
});
