// Settings follow the text size and the theme (Task 40, the owner: "why don't settings pages follow text
// sizes? It's probably their most relevant place. Same with theme"):
//  - the text-size buttons (A↓ A↑) and Theme settings are in the top bar on every page, Settings included;
//  - a text-size change visibly changes Settings' text and its fields;
//  - at the largest size on a 1024 px window every settings page is usable: no sideways page scroll, the
//    sidebar and the content side by side (wrapping is fine);
//  - the theme button on Settings changes the one theme dashboards use (this browser's), and back;
//  - at 375 px Settings' bar, with the two buttons added, still fits.
import { test, expect, type Page } from './fixtures';

const PAGES = [
  { path: '/settings/dashboards', heading: 'Dashboards' },
  { path: '/settings/global', heading: 'Global settings' },
  { path: '/settings/discovery', heading: 'Discovery' },
  { path: '/settings/backups', heading: 'Backups' },
  { path: '/settings/logs', heading: 'Logs' },
  { path: '/settings/helpers', heading: 'HOPS helpers' },
  { path: '/settings/icons', heading: 'Icons' },
  { path: '/settings/password', heading: 'Password' },
  { path: '/settings/reset', heading: 'Factory reset' }
];

const bar = (page: Page) => page.locator('.navbar');
const down = (page: Page) => bar(page).getByRole('button', { name: 'Decrease text size' });
const up = (page: Page) => bar(page).getByRole('button', { name: 'Increase text size' });
const themeBtn = (page: Page) => bar(page).getByRole('button', { name: 'Theme settings' });

async function open(page: Page, path: string, heading: string) {
  await page.goto(path);
  await expect(page.getByRole('heading', { level: 2, name: heading, exact: true })).toBeVisible();
  await expect(page.getByText(/^Loading…$/)).toHaveCount(0);
}

/** Step the text size to its smallest (Small) or largest (Extra large) with the bar's buttons. */
async function textSizeTo(page: Page, end: 'small' | 'xlarge') {
  const b = end === 'small' ? down(page) : up(page);
  for (let i = 0; i < 4 && (await b.isEnabled()); i++) await b.click();
  await expect(b).toBeDisabled();
}

const px = (page: Page, sel: string) =>
  page.locator(sel).first().evaluate((el) => parseFloat(getComputedStyle(el).fontSize));

test.afterEach(async ({ page }) => {
  // This browser's choices back to their defaults, for the specs after this one.
  await page.evaluate(() => {
    localStorage.setItem('hops_text_size', 'medium');
    localStorage.setItem('hops_theme', 'dark');
  }).catch(() => {});
});

test('Settings has the text-size buttons and Theme settings in its bar, and a text-size change resizes its text and fields', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await open(page, '/settings/global', 'Global settings');
  await expect(down(page)).toBeVisible();
  await expect(up(page)).toBeVisible();
  await expect(themeBtn(page)).toBeVisible();

  await textSizeTo(page, 'small');
  const small = {
    heading: await px(page, '.settings-main h2'),
    side: await px(page, '.sidebar .side-item'),
    field: await px(page, '.settings-main input:not([type="checkbox"]):not([type="radio"]):not([type="range"]), .settings-main select'),
    button: await px(page, '.settings-main button')
  };
  await textSizeTo(page, 'xlarge');
  const large = {
    heading: await px(page, '.settings-main h2'),
    side: await px(page, '.sidebar .side-item'),
    field: await px(page, '.settings-main input:not([type="checkbox"]):not([type="radio"]):not([type="range"]), .settings-main select'),
    button: await px(page, '.settings-main button')
  };
  expect(large.heading, `the page heading grows (${small.heading} → ${large.heading} px)`).toBeGreaterThan(small.heading * 1.3);
  expect(large.side, `the sidebar's sections grow (${small.side} → ${large.side} px)`).toBeGreaterThan(small.side * 1.3);
  expect(large.field, `a field's text grows (${small.field} → ${large.field} px)`).toBeGreaterThan(small.field * 1.3);
  expect(large.button, `a button's text grows (${small.button} → ${large.button} px)`).toBeGreaterThan(small.button * 1.3);
  // The choice is the same one dashboards use: still Extra large on a dashboard.
  await page.goto('/sample');
  await expect(up(page)).toBeDisabled();
  expect(await page.evaluate(() => document.documentElement.style.fontSize)).toBe('20px');
});

test('Extra large at 1024 px: every settings page is usable, with no sideways scroll', async ({ page }) => {
  await page.setViewportSize({ width: 1024, height: 800 });
  await open(page, '/settings/dashboards', 'Dashboards');
  await textSizeTo(page, 'xlarge');
  for (const { path, heading } of PAGES) {
    await open(page, path, heading);
    const m = await page.evaluate(() => {
      const side = document.querySelector('.sidebar')!.getBoundingClientRect();
      const main = document.querySelector('.settings-main')!.getBoundingClientRect();
      return {
        sideways: document.documentElement.scrollWidth - document.documentElement.clientWidth,
        side: { left: side.left, right: side.right },
        main: { left: main.left, right: main.right, width: main.width },
        view: document.documentElement.clientWidth
      };
    });
    expect(m.sideways, `${path}: no sideways page scroll`).toBeLessThanOrEqual(0);
    expect(m.main.left, `${path}: the content beside the sidebar`).toBeGreaterThanOrEqual(m.side.right - 0.5);
    expect(m.main.right, `${path}: the content inside the window`).toBeLessThanOrEqual(m.view + 0.5);
    expect(m.main.width, `${path}: the content has room to read`).toBeGreaterThan(500);
  }
});

test('the theme button on Settings changes the one theme: Settings and dashboards follow it', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await open(page, '/settings/dashboards', 'Dashboards');
  const before = await page.evaluate(() => document.documentElement.getAttribute('data-theme'));
  const other = before === 'light' ? 'Dark' : 'Light';
  await themeBtn(page).click();
  const dlg = page.getByRole('dialog', { name: 'Theme settings' });
  await expect(dlg).toBeVisible();
  await dlg.getByRole('radio', { name: new RegExp(`^${other}`) }).click();
  await dlg.getByRole('button', { name: 'Apply theme' }).click();
  await expect(dlg).toBeHidden();
  await expect(page.locator('html')).toHaveAttribute('data-theme', other.toLowerCase());
  const settingsBg = await page.evaluate(() => getComputedStyle(document.body).backgroundColor);
  await page.goto('/sample');
  await expect(page.locator('html')).toHaveAttribute('data-theme', other.toLowerCase());
  expect(await page.evaluate(() => getComputedStyle(document.body).backgroundColor), 'the dashboard has the same page colour').toBe(settingsBg);
  await open(page, '/settings/dashboards', 'Dashboards');
  await expect(page.locator('html')).toHaveAttribute('data-theme', other.toLowerCase());
});

test('375 px: Settings\' bar fits with the text-size and theme buttons in it', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 });
  await open(page, '/settings/dashboards', 'Dashboards');
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), { message: 'no sideways page scroll' }).toBeLessThanOrEqual(0);
  const r = await page.evaluate(() => {
    const shown = (el: Element) => {
      const b = el.getBoundingClientRect();
      return b.width > 0 && b.height > 0 && getComputedStyle(el).visibility !== 'hidden';
    };
    const pieces = [...document.querySelectorAll('.navbar .logo img, .navbar .nav-right > :not(.text-size), .navbar .text-size-more, .navbar .text-size-btn')]
      .filter(shown)
      .map((el) => {
        const b = el.getBoundingClientRect();
        return { n: el.getAttribute('aria-label') ?? el.className, l: b.left, r: b.right, t: b.top, b: b.bottom };
      });
    const overlaps: string[] = [];
    for (let i = 0; i < pieces.length; i++)
      for (let j = i + 1; j < pieces.length; j++) {
        const a = pieces[i], c = pieces[j];
        if (Math.min(a.r, c.r) - Math.max(a.l, c.l) > 0.5 && Math.min(a.b, c.b) - Math.max(a.t, c.t) > 0.5) overlaps.push(`${a.n} / ${c.n}`);
      }
    return { pieces, overlaps, view: document.documentElement.clientWidth };
  });
  expect(r.pieces.filter((p) => /text size/i.test(p.n)).length, 'the text-size buttons are in the bar').toBeGreaterThanOrEqual(1);
  expect(r.pieces.some((p) => p.n === 'Theme settings'), 'Theme settings is in the bar').toBe(true);
  for (const p of r.pieces) {
    expect(p.l, `${p.n}: inside the window`).toBeGreaterThanOrEqual(-0.5);
    expect(p.r, `${p.n}: inside the window`).toBeLessThanOrEqual(r.view + 0.5);
  }
  expect(r.overlaps, 'nothing in the bar overlaps').toEqual([]);
});
