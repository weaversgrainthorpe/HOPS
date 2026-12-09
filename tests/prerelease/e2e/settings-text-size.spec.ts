// Settings follow the text size and the theme (Task 40, the owner: "why don't settings pages follow text
// sizes? It's probably their most relevant place. Same with theme"):
//  - the text-size buttons (A↓ A↑) and Theme settings are in the top bar on every page, Settings included;
//  - a text-size change visibly changes Settings' text and its fields;
//  - at the largest size on a 1024 px window every settings page is usable: no sideways page scroll, the
//    sidebar and the content side by side (wrapping is fine);
//  - the theme button on Settings changes the one theme dashboards use (this browser's), and back;
//  - at 375 px Settings' bar, with the two buttons added, still fits.
import { test, expect, type Page } from './fixtures';
import { setUsableWidth } from '../helpers';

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

/** The text size of `sel`'s first match — the SAME element at every text size (marked the first time). */
const px = (page: Page, sel: string) =>
  page.evaluate(async (sel) => {
    const key = `probe-${sel}`;
    let el = document.querySelector(`[data-size-probe="${CSS.escape(key)}"]`);
    if (!el) {
      el = document.querySelector(sel);
      if (!el) throw new Error(`nothing matches ${sel}`);
      el.setAttribute('data-size-probe', key);
    }
    // At rest: a button eases its look (transition: all), its text size too.
    await Promise.allSettled(el.getAnimations({ subtree: false }).map((a) => a.finished));
    return parseFloat(getComputedStyle(el).fontSize);
  }, sel);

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
  // A field never goes below 16 px (no zoom on iOS), so from Small (16) to Extra large (20) it grows by 1.25
  // (Task 74: Global settings' fields lost their monospace, which Chrome drew smaller and so grew more).
  expect(large.field, `a field's text grows (${small.field} → ${large.field} px)`).toBeGreaterThanOrEqual(small.field * 1.25);
  expect(large.button, `a button's text grows (${small.button} → ${large.button} px)`).toBeGreaterThan(small.button * 1.3);
  // The choice is the same one dashboards use: still Extra large on a dashboard.
  await page.goto('/sample-3-2');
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
      // Nothing on the page reaches past the content's right edge (or the sidebar's) — a control cut off inside
      // a clipped row counts too. Inside a box that scrolls sideways on purpose (a wide table) is fine.
      const scrollsSideways = (el: Element, stop: Element) => {
        for (let a = el.parentElement; a && a !== stop; a = a.parentElement) {
          const o = getComputedStyle(a).overflowX;
          if (o === 'auto' || o === 'scroll') return true;
        }
        return false;
      };
      const past = (sel: string, right: number) => {
        const host = document.querySelector(sel)!;
        return [...host.querySelectorAll('*')]
          .filter((el) => {
            const r = el.getBoundingClientRect();
            if (r.width <= 1 || r.height <= 1) return false; // screen-reader-only text
            if (getComputedStyle(el).visibility === 'hidden') return false;
            return r.right > right + 0.5 && !scrollsSideways(el, host);
          })
          .map((el) => `${el.tagName.toLowerCase()}.${(el.getAttribute('class') ?? '').split(' ')[0]} "${(el.textContent ?? '').trim().slice(0, 30)}" ends at ${el.getBoundingClientRect().right.toFixed(1)}`);
      };
      return {
        cut: [...past('.settings-main', main.right), ...past('.sidebar', side.right)],
        sideways: document.documentElement.scrollWidth - document.documentElement.getBoundingClientRect().width,
        side: { left: side.left, right: side.right },
        main: { left: main.left, right: main.right, width: main.width },
        view: document.documentElement.getBoundingClientRect().width
      };
    });
    expect(m.sideways, `${path}: no sideways page scroll`).toBeLessThanOrEqual(0);
    expect(m.cut, `${path}: nothing reaches past the content or the sidebar`).toEqual([]);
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
  await dlg.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(dlg).toBeHidden();
  await expect(page.locator('html')).toHaveAttribute('data-theme', other.toLowerCase());
  const settingsBg = await page.evaluate(() => getComputedStyle(document.body).backgroundColor);
  await page.goto('/sample-3-2');
  await expect(page.locator('html')).toHaveAttribute('data-theme', other.toLowerCase());
  expect(await page.evaluate(() => getComputedStyle(document.body).backgroundColor), 'the dashboard has the same page colour').toBe(settingsBg);
  await open(page, '/settings/dashboards', 'Dashboards');
  await expect(page.locator('html')).toHaveAttribute('data-theme', other.toLowerCase());
});

for (const width of [375, 320]) test(`${width} px: Settings shows the bigger-screen panel; its bar fits, with text size and theme in its ☰ menu`, async ({ page }) => {
  await page.setViewportSize({ width, height: 812 });
  // A phone shows dashboards only (Task 92): every Settings page is one plain panel.
  await page.goto('/settings/dashboards');
  await expect(page.getByText('Settings needs a bigger screen. Open HOPS on a tablet or computer to change things.')).toBeVisible();
  await expect(page.getByRole('navigation', { name: 'Settings sections' })).toHaveCount(0);
  // A phone's page width (its scrollbar overlays the page).
  await setUsableWidth(page, width, 812);
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.getBoundingClientRect().width), { message: 'no sideways page scroll' }).toBeLessThanOrEqual(0);
  const r = await page.evaluate(() => {
    const shown = (el: Element) => {
      const b = el.getBoundingClientRect();
      return b.width > 0 && b.height > 0 && getComputedStyle(el).visibility !== 'hidden';
    };
    const pieces = [...document.querySelectorAll('.navbar .logo img, .navbar .nav-right > *, .navbar .nav-menu-btn')]
      .filter(shown)
      .map((el) => {
        const b = el.getBoundingClientRect();
        return { n: el.getAttribute('aria-label') ?? el.className, l: b.left, r: b.right, t: b.top, b: b.bottom };
      });
    const overlaps: string[] = [];
    for (let i = 0; i < pieces.length; i++)
      for (let j = i + 1; j < pieces.length; j++) {
        const a = pieces[i], c = pieces[j];
        if (a.n.includes('nav-menu') || c.n.includes('nav-menu')) continue; // ☰'s own wrapper holds ☰
        if (Math.min(a.r, c.r) - Math.max(a.l, c.l) > 0.5 && Math.min(a.b, c.b) - Math.max(a.t, c.t) > 0.5) overlaps.push(`${a.n} / ${c.n}`);
      }
    return { pieces, overlaps, view: document.documentElement.getBoundingClientRect().width };
  });
  expect(r.pieces.some((p) => p.n === 'Menu'), '☰ is in the bar').toBe(true);
  for (const p of r.pieces) {
    expect(p.l, `${p.n}: inside the window`).toBeGreaterThanOrEqual(-0.5);
    expect(p.r, `${p.n}: inside the window`).toBeLessThanOrEqual(r.view + 0.5);
  }
  expect(r.overlaps, 'nothing in the bar overlaps').toEqual([]);
  // Text size and Theme are in ☰, and work there.
  await bar(page).getByRole('button', { name: 'Menu', exact: true }).click();
  const menu = bar(page).getByRole('menu', { name: 'Menu' });
  await expect(menu.getByRole('menuitem', { name: 'Theme' })).toBeVisible();
  await expect(menu.getByRole('menuitem', { name: 'Decrease text size' })).toBeVisible();
  await menu.getByRole('menuitem', { name: 'Increase text size' }).click();
  await expect.poll(() => page.evaluate(() => document.documentElement.style.fontSize), { message: 'A↑ works on Settings' }).toBe('18px');
});
