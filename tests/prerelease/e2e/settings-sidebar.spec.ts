import { test, expect, type Page, type Browser, type BrowserContext } from './fixtures';
import { signInDialog, closeContext } from '../helpers';

// Settings is a sidebar of sections,
// each its own page with its own address; the content uses the width; the sidebar meets WCAG AA;
// on phones the sidebar is a section menu at the top. In a REAL browser: history, layout and
// computed colours need Chromium.

const PAGES = [
  { label: 'Dashboards', path: '/settings/dashboards', heading: 'Dashboards' },
  { label: 'Global settings', path: '/settings/global', heading: 'Global settings' },
  { label: 'Backups', path: '/settings/backups', heading: 'Backups' },
  { label: 'Password', path: '/settings/password', heading: 'Password' },
  { label: 'Factory reset', path: '/settings/reset', heading: 'Factory reset' },
  { label: 'Icons', path: '/settings/icons', heading: 'Icons' },
  { label: 'Backgrounds', path: '/settings/backgrounds', heading: 'Backgrounds' },
  { label: 'Database', path: '/settings/database', heading: 'Database' },
];
const ALL_ITEMS = ['Dashboards', 'Icons', 'Backgrounds', 'Global settings', 'Discovery', 'HOPS helpers', 'Backups', 'Database', 'Logs', 'Password', 'Factory reset', 'Sign out'];

const sidebar = (p: Page) => p.getByRole('navigation', { name: 'Settings sections' });
// The section links only (a section's sub-pages list repeats names such as "Dashboards").
const sideItem = (p: Page, name: string) => sidebar(p).locator('a.side-item').filter({ hasText: new RegExp(`^\\s*${name}\\s*$`) });
const urlOf = (path: string) => new RegExp(`${path.replace(/\//g, '\\/')}$`);

async function expectOn(p: Page, pg: (typeof PAGES)[number]) {
  await expect(p).toHaveURL(urlOf(pg.path));
  await expect(p.getByRole('heading', { name: pg.heading, level: 2, exact: true })).toBeVisible();
  // Exactly one current item, and it is this page's.
  await expect(sidebar(p).locator('[aria-current="page"]')).toHaveCount(1);
  await expect(sideItem(p, pg.label)).toHaveAttribute('aria-current', 'page');
}

async function anonPage(browser: Browser): Promise<{ page: Page; ctx: BrowserContext }> {
  const ctx = await browser.newContext({
    baseURL: test.info().project.use.baseURL, serviceWorkers: 'block', storageState: { cookies: [], origins: [] }
  });
  return { page: await ctx.newPage(), ctx };
}

test.describe('settings: sidebar and separate pages', () => {
  test('/settings opens Dashboards; each sidebar item opens its own address; Back/Forward and bookmarks work', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto('/settings');
    await expectOn(page, PAGES[0]);
    await expect(sidebar(page).locator('.side-item')).toHaveText(ALL_ITEMS);

    // Forward through every section by the sidebar.
    for (const pg of PAGES.slice(1)) {
      await sideItem(page, pg.label).click();
      await expectOn(page, pg);
    }
    // Discovery is a section too, at /settings/discovery, highlighted like the others.
    await sideItem(page, 'Discovery').click();
    await expectOn(page, { label: 'Discovery', path: '/settings/discovery', heading: 'Discovery' });

    // Back walks the same pages in reverse, each with its highlight; /settings itself is not in
    // the history (it redirected), so Back from Dashboards leaves Settings.
    for (const pg of [...PAGES].reverse()) {
      await page.goBack();
      await expectOn(page, pg);
    }
    // Forward again.
    for (const pg of PAGES.slice(1)) {
      await page.goForward();
      await expectOn(page, pg);
    }

    // Bookmarks: a fresh load of each address opens that page.
    for (const pg of PAGES) {
      await page.goto(pg.path);
      await expectOn(page, pg);
    }
  });

  for (const width of [1280, 1920]) {
    test(`at ${width}px the content uses the width beside the sidebar (no centred narrow column)`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto('/settings/global');
      await expect(page.locator('.row').first()).toBeVisible();
      const m = await page.evaluate(() => {
        const r = (sel: string) => document.querySelector(sel)!.getBoundingClientRect();
        const side = document.querySelector('nav[aria-label="Settings sections"]')!.closest('aside')!.getBoundingClientRect();
        return {
          view: window.innerWidth, doc: document.documentElement.scrollWidth,
          // The page's own width: the root's scrollbar-gutter: stable keeps the scrollbar's room even
          // where the scrollbar draws over the page, so innerWidth (and here the root's clientWidth)
          // overstate what the page can use; the body's width is what lays out.
          laid: document.body.getBoundingClientRect().width,
          sideLeft: side.left, sideRight: side.right,
          content: { left: r('.settings-content').left, width: r('.settings-content').width },
          row: { left: r('.row').left, width: r('.row').width },
        };
      });
      expect(m.doc, 'no sideways scroll').toBeLessThanOrEqual(m.view);
      expect(m.sideLeft, 'the sidebar sits at the left edge').toBeLessThanOrEqual(1);
      // The content starts right beside the sidebar: no big empty margin between them.
      expect(m.content.left - m.sideRight, 'gap between the sidebar and the content').toBeLessThanOrEqual(48);
      // And it is as wide as the space allows. superseded the old ~1100px cap: the content
      // uses the FULL width beside the sidebar (paragraphs keep their own 75ch measure).
      const room = m.laid - m.sideRight - 2 * 32;
      expect(m.content.width, `content width at ${width}px`).toBeGreaterThanOrEqual(room - 2);
      expect(m.content.width).toBeLessThanOrEqual(room + 0.5);
      // The setting rows really use it (not a narrow column inside a wide box).
      expect(m.row.width, 'a setting row fills the content width').toBeGreaterThanOrEqual(m.content.width - 2);
    });
  }

  test('sidebar contrast (computed colours): every item, the current item, hover and keyboard focus meet WCAG AA', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto('/settings/backups');
    await expectOn(page, PAGES[2]);

    // Contrast from the browser's computed colours: the text colour against the first opaque
    // background behind it (semi-transparent layers are blended in), per WCAG 2.x relative luminance.
    const measure = (sel: string) => page.evaluate((selector) => {
      type RGBA = [number, number, number, number];
      const parse = (c: string): RGBA => {
        const m = c.match(/rgba?\(([^)]+)\)/);
        if (!m) throw new Error(`unparsed colour ${c}`);
        const p = m[1].split(/[ ,/]+/).filter(Boolean).map(Number);
        return [p[0], p[1], p[2], p.length > 3 ? p[3] : 1];
      };
      const over = (top: RGBA, under: RGBA): RGBA => {
        const a = top[3] + under[3] * (1 - top[3]);
        if (a === 0) return [0, 0, 0, 0];
        return [0, 1, 2].map((i) => (top[i] * top[3] + under[i] * under[3] * (1 - top[3])) / a).concat(a) as RGBA;
      };
      const background = (el: Element | null): RGBA => {
        const layers: RGBA[] = [];
        for (let e = el; e; e = e.parentElement) {
          const bg = parse(getComputedStyle(e).backgroundColor);
          if (bg[3] > 0) layers.push(bg);
          if (bg[3] >= 1) break;
        }
        let out: RGBA = [255, 255, 255, 1]; // the canvas
        for (const l of layers.reverse()) out = over(l, out);
        return out;
      };
      const lum = (c: RGBA) => {
        const ch = c.slice(0, 3).map((v) => {
          const s = v / 255;
          return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
        });
        return 0.2126 * ch[0] + 0.7152 * ch[1] + 0.0722 * ch[2];
      };
      const ratio = (a: RGBA, b: RGBA) => {
        const [l1, l2] = [lum(a), lum(b)].sort((x, y) => y - x);
        return (l1 + 0.05) / (l2 + 0.05);
      };
      return Array.from(document.querySelectorAll(selector)).map((el) => {
        const cs = getComputedStyle(el);
        const bg = background(el);
        const fg = over(parse(cs.color), bg);
        const outlineVisible = cs.outlineStyle !== 'none' && parseFloat(cs.outlineWidth) >= 2;
        const sideBg = background(el.closest('aside'));
        return {
          name: (el.textContent ?? '').trim(),
          text: ratio(fg, bg),
          bg: cs.backgroundColor,
          outline: outlineVisible ? ratio(over(parse(cs.outlineColor), sideBg), sideBg) : 0,
          outlineVsItem: outlineVisible ? ratio(over(parse(cs.outlineColor), bg), bg) : 0,
          // A ring drawn outside the item (outline-offset >= 0) sits on the sidebar, not on the item.
          ringOutside: parseFloat(cs.outlineOffset) >= 0,
        };
      });
    }, sel);

    const items = await measure('nav[aria-label="Settings sections"] .side-item');
    expect(items.map((i) => i.name)).toEqual(ALL_ITEMS);
    for (const i of items) expect(i.text, `${i.name}: text contrast`).toBeGreaterThanOrEqual(4.5);
    const [title] = await measure('aside h1');
    expect(title.text, 'the sidebar title').toBeGreaterThanOrEqual(4.5);

    // The current item is clearly highlighted: its own background, unlike every other item's.
    const current = items.find((i) => i.name === 'Backups')!;
    for (const i of items.filter((x) => x.name !== 'Backups')) {
      expect(i.bg, `${i.name} is not highlighted like the current item`).not.toBe(current.bg);
    }
    const [cur] = await measure('nav[aria-label="Settings sections"] [aria-current="page"]');
    expect(cur.text, 'current item text').toBeGreaterThanOrEqual(4.5);

    // Hover keeps AA.
    await sideItem(page, 'Password').hover();
    const hovered = (await measure('nav[aria-label="Settings sections"] a:hover'))[0];
    expect(hovered.name).toBe('Password');
    expect(hovered.text, 'hovered item text').toBeGreaterThanOrEqual(4.5);
    await page.mouse.move(900, 600);

    // Keyboard focus is visible: a ring (≥ 3:1 against the sidebar, WCAG 1.4.11) on every item,
    // the current one included, and the focused item's text keeps AA.
    await sideItem(page, 'Dashboards').focus();
    for (const name of ALL_ITEMS) {
      if (name !== 'Dashboards') await page.keyboard.press('Tab');
      const [f] = await measure('nav[aria-label="Settings sections"] .side-item:focus-visible');
      expect(f?.name, `Tab reaches ${name}`).toBe(name);
      expect(f.outline, `${name}: focus ring vs the sidebar`).toBeGreaterThanOrEqual(3);
      if (!f.ringOutside) expect(f.outlineVsItem, `${name}: focus ring vs its own background`).toBeGreaterThanOrEqual(3);
      expect(f.text, `${name}: focused text`).toBeGreaterThanOrEqual(4.5);
    }
  });

  test('720px (the narrowest Settings; narrower shows a panel instead, Task 109): the sidebar is beside the page; it fits, and it navigates', async ({ page }) => {
    await page.setViewportSize({ width: 720, height: 844 });
    await page.goto('/settings/dashboards');
    await expectOn(page, PAGES[0]);
    const menu = sidebar(page);
    const menuBox = (await menu.boundingBox())!;
    const h2 = (await page.getByRole('heading', { name: 'Dashboards', level: 2 }).boundingBox())!;
    expect(menuBox.x + menuBox.width, 'the sidebar is beside the page content').toBeLessThanOrEqual(h2.x);
    const w = await page.evaluate(() => ({ doc: document.documentElement.scrollWidth, view: window.innerWidth }));
    expect(w.doc, 'no sideways scroll').toBeLessThanOrEqual(w.view);
    const items = menu.locator('.side-item');
    await expect(items).toHaveText(ALL_ITEMS);
    for (let i = 0; i < ALL_ITEMS.length; i++) {
      const b = (await items.nth(i).boundingBox())!;
      expect(b.x, `${ALL_ITEMS[i]}: left edge`).toBeGreaterThanOrEqual(0);
      expect(b.x + b.width, `${ALL_ITEMS[i]}: right edge`).toBeLessThanOrEqual(w.view + 0.5);
      expect(b.height, `${ALL_ITEMS[i]}: a usable target`).toBeGreaterThanOrEqual(32);
    }
    await menu.getByRole('link', { name: 'Password', exact: true }).click();
    await expectOn(page, PAGES[3]);
    const after = await page.evaluate(() => document.documentElement.scrollWidth);
    expect(after).toBeLessThanOrEqual(w.view);
  });

  // Owner, 2026-12-23: "it can sometimes be difficult to scroll the Settings section on the left, or even to know
  // there are more below/above". Taller than the window, the list scrolls by itself, with a scrollbar.
  const list = (p: Page) => p.locator('.sidebar-inner');
  const listBox = (p: Page) => list(p).evaluate((el) => {
    const r = el.getBoundingClientRect();
    return { top: r.top, bottom: r.bottom, bar: (el as HTMLElement).offsetWidth - el.clientWidth, over: el.scrollHeight - el.clientHeight, at: el.scrollTop, view: window.innerHeight };
  });

  test('a short window: the list has its own scrollbar, reaches Sign out without moving the page, and is never cut off', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 500 });
    await page.goto('/settings/global');
    await expect(page.locator('.row').first()).toBeVisible();
    await expect(sidebar(page).locator('.sub-item').first()).toBeVisible();
    const top = await listBox(page);
    expect(top.over, 'the list is taller than its room').toBeGreaterThan(0);
    expect(top.bottom, 'its bottom edge is inside the window').toBeLessThanOrEqual(top.view);
    expect(top.bar, 'a scrollbar you can see and drag').toBeGreaterThanOrEqual(8);

    // The wheel over the list moves the list, not the page.
    await sideItem(page, 'Dashboards').hover();
    await page.mouse.wheel(0, 3000);
    const signOut = sidebar(page).getByRole('button', { name: 'Sign out' });
    await expect(signOut).toBeInViewport({ ratio: 1 });
    expect(await page.evaluate(() => window.scrollY), 'the page stayed where it was').toBe(0);
  });

  test('a short window: the list follows the group in view as the page scrolls', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 500 });
    await page.goto('/settings/global');
    await expect(page.locator('.row').first()).toBeVisible();
    const subs = sidebar(page).locator('.sub-item');
    await expect(subs.first()).toBeVisible();
    await page.mouse.move(900, 300);
    await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
    await expect(subs.last()).toHaveAttribute('aria-current', 'location');
    await expect(subs.last()).toBeInViewport({ ratio: 1 });
    const y = await page.evaluate(() => window.scrollY);
    await page.evaluate(() => window.scrollTo(0, 0));
    await expect(subs.first()).toHaveAttribute('aria-current', 'location');
    await expect(subs.first()).toBeInViewport({ ratio: 1 });
    expect(y, 'the page did scroll').toBeGreaterThan(0);
  });

  // Batch 5 A8j: the light theme's hover colour for a plain link outranked every other link's own, so the item you are
  // on, and the cog, turned dark blue on blue under the pointer (2.0:1).
  test('pointing at the page you are on, or at the cog, leaves it readable, light and dark', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 1000 });
    await page.goto('/settings/backups');
    for (const mode of ['light', 'dark']) {
      await page.evaluate((m) => localStorage.setItem('hops_theme', m), mode);
      await page.reload();
      await expect(page.locator('html')).toHaveAttribute('data-theme', mode);
      for (const [what, link] of [['the current item', sideItem(page, 'Backups')], ['the cog', page.locator('a.admin-link')]] as const) {
        await link.hover();
        const own = await link.evaluate((el) => {
          const probe = document.createElement('span');
          probe.style.color = 'var(--on-accent)';
          el.parentElement!.appendChild(probe);
          const c = getComputedStyle(probe).color;
          probe.remove();
          return c;
        });
        await expect(link, `${what}, ${mode}: the text colour made for the accent`).toHaveCSS('color', own);
      }
    }
  });

  test('a tall window: the whole list fits, with no scrollbar', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 1400 });
    await page.goto('/settings/backups');
    await expectOn(page, PAGES[2]);
    const b = await listBox(page);
    expect(b.over, 'nothing to scroll').toBeLessThanOrEqual(0);
    expect(b.bottom).toBeLessThanOrEqual(b.view);
  });

  test('logged out, a deep settings address asks for the password in place and then shows that page', async ({ browser }) => {
    const { page: anon, ctx } = await anonPage(browser);
    try {
      await anon.goto('/settings/backups');
      const dlg = anon.getByRole('dialog', { name: 'Sign in' });
      await expect(dlg).toBeVisible();
      await expect(dlg).toContainText('Sign in to open Settings.');
      await expect(anon).toHaveURL(/\/settings\/backups$/);
      // Nothing admin behind the dialog.
      await expect(sidebar(anon)).toHaveCount(0);
      await expect(anon.getByRole('button', { name: 'Create backup' })).toHaveCount(0);
      await signInDialog(anon);
      await expectOn(anon, PAGES[2]);
      await expect(anon.getByRole('button', { name: 'Create backup' })).toBeVisible();
    } finally {
      await closeContext(ctx);
    }
  });

  test('Factory reset is only on its own page', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    for (const pg of PAGES) {
      await page.goto(pg.path);
      await expectOn(page, pg);
      if (pg.path === '/settings/global') await expect(page.locator('.row').first()).toBeVisible();
      const reset = page.getByRole('button', { name: /Factory reset/i });
      if (pg.path === '/settings/reset') await expect(reset).toHaveCount(1);
      else await expect(reset, `no Factory reset on ${pg.path}`).toHaveCount(0);
    }
  });
});

test.describe('Settings › Backups is the backups page itself', () => {
  test('the list and its actions are on the page directly: no button that opens a popup', async ({ page }) => {
    await page.goto('/settings/backups');
    await expect(page.getByRole('heading', { name: 'Backups', level: 2 })).toBeVisible();
    await expect(page.locator('#backups .backup-item').first()).toBeVisible();
    await expect(page.getByRole('button', { name: 'Create backup' })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Open Backups' })).toHaveCount(0);
    await expect(page.getByRole('dialog')).toHaveCount(0);
  });
});
