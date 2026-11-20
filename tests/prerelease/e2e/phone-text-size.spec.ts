// Phones: the top bar and its ☰ menu (Task 91), and editing with one ⋯ per tile and folder.
// On a phone (480 px and narrower) the bar keeps the logo, status dot, title, Search, ☰ and the gear; ☰
// ("Menu") holds Text size (the two A buttons), Theme, Edit dashboard, Help, About HOPS and Sign out. At
// 320, 360, 375, 390 and 414 px, view and edit mode, signed in and signed out: every bar control is a tap
// target of at least 40 px, nothing overlaps or leaves the screen, the page never scrolls sideways, and the
// title stays centred where it can be (else as near the centre as the wider side allows). The menu's text-size
// buttons are 40 px too and work there: A+ grows the stacked (phone) layout's tile text, A- shrinks it.
// Editing on a phone, each tile and folder shows one ⋯ (its menu) in place of its tick box and pencil; its
// Tick brings the tick boxes back while anything is ticked.
import { test, expect, type Page, type BrowserContext, type Browser } from './fixtures';
import { getCsrfToken, closeContext, setUsableWidth } from '../helpers';

const WIDTHS = [320, 360, 375, 390, 414];
const MIN_TAP = 40;

let seq = 0;
const made: string[] = [];

test.afterEach(async ({ page, context }) => {
  // This browser remembers the text size: back to the default for the next test.
  await page.evaluate(() => localStorage.setItem('hops_text_size', 'medium')).catch(() => {});
  while (made.length) {
    const id = made.pop()!;
    const cfg = await (await page.request.get('/api/config')).json();
    const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
    expect(typeof rev, `cleanup: dashboard ${id} has a revision`).toBe('number');
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
      headers: { 'X-CSRF-Token': await getCsrfToken(context) }
    });
    expect(r.status(), await r.text()).toBe(200);
  }
});

/** A one-tab dashboard called `name` with a few tiles of each size (the phone stacks them). */
async function phoneDash(page: Page, context: BrowserContext, name: string, header?: Record<string, unknown>, withFolder = false) {
  const p = `pts${Date.now().toString(36)}${(seq++).toString(36)}`;
  const tile = (id: string, label: string, size: string, x: number, s: number) => ({
    kind: 'tile', id: `${p}-${id}`, name: label, url: `http://${id}.test`, icon: 'mdi:home', description: 'A description',
    openMode: 'newtab', size, order: 0, placement: { x, y: 0, w: s, h: s }
  });
  const dash = {
    id: `${p}-dash`, name, order: 0, path: `/${p}`, revision: 1, ...(header ? { header } : {}),
    settings: {
      statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null,
      editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null
    },
    tabs: [{ id: `${p}-tab`, name: 'Main', order: 0, root: { columns: 24, children: [
      tile('a', 'Router', 'medium', 0, 2), tile('b', 'NAS', 'small', 2, 1), tile('c', 'Printer', 'large', 3, 4),
      ...(withFolder ? [{
        kind: 'folder', id: `${p}-f`, name: 'Media', display: 'expanded', shape: 'rounded', size: 'medium', contentSize: 'medium',
        placement: { x: 0, y: 4, w: 8, h: 6 },
        content: { children: [{ kind: 'tile', id: `${p}-in`, name: 'Inside', url: 'http://in.test', icon: 'mdi:home', openMode: 'newtab', size: 'medium', order: 0 }] }
      }] : [])
    ] } }]
  };
  const doc = { format: 'hops-export', schemaVersion: 3, exportType: 'single-dashboard', config: { layoutVersion: 2, dashboards: [dash] } };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'pts.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  made.push(dash.id);
  return { path: dash.path };
}

async function anonPage(browser: Browser): Promise<{ page: Page; ctx: BrowserContext }> {
  const ctx = await browser.newContext({
    baseURL: test.info().project.use.baseURL, serviceWorkers: 'block', storageState: { cookies: [], origins: [] }
  });
  return { page: await ctx.newPage(), ctx };
}

const settle = (page: Page) => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
type Box = { left: number; right: number; top: number; bottom: number };
const overlaps = (a: Box, b: Box) =>
  Math.min(a.right, b.right) - Math.max(a.left, b.left) > 0.5 && Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top) > 0.5;

const menuBtn = (page: Page) => page.locator('.navbar').getByRole('button', { name: 'Menu', exact: true });
const navMenu = (page: Page) => page.locator('.navbar').getByRole('menu', { name: 'Menu', exact: true });
const down = (page: Page) => navMenu(page).getByRole('menuitem', { name: 'Decrease text size' });
const up = (page: Page) => navMenu(page).getByRole('menuitem', { name: 'Increase text size' });
const sideways = (page: Page) =>
  page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.getBoundingClientRect().width);

/** Close the ☰ menu if it is open (a press on ☰ toggles it). */
async function closeMenu(page: Page) {
  if ((await menuBtn(page).getAttribute('aria-expanded')) === 'true') await menuBtn(page).click();
  await expect(navMenu(page)).toBeHidden();
}

/**
 * The phone bar holds with the text-size buttons in it: both show, each a tap target of at least 40 px
 * that a tap at its centre reaches (nothing covers it); every other bar control is 40 px too; nothing
 * overlaps (each text-size button on its own, the logo, version, status dot, title and every other
 * control) or leaves the screen; no sideways scroll; the title whole and centred, or else as near the
 * centre as the wider side allows.
 */
async function phoneBarHolds(page: Page, label: string, o: { whole: boolean } = { whole: true }) {
  await closeMenu(page);
  await expect.poll(() => sideways(page), { message: `${label}: no sideways scroll`, timeout: 2000 }).toBeLessThanOrEqual(0);
  await settle(page);
  await expect(menuBtn(page), `${label}: ☰ in the bar`).toBeVisible();
  // Text size is in ☰, not in the bar.
  await expect(page.locator('.navbar .nav-right > .text-size'), `${label}: no text-size buttons in the bar`).toHaveCount(0);
  const r = await page.evaluate(() => {
    const view = document.documentElement.getBoundingClientRect().width;
    const shown = (e: Element) => { const b = e.getBoundingClientRect(); return b.width > 0 && b.height > 0 && getComputedStyle(e).visibility !== 'hidden'; };
    const box = (e: Element) => { const b = e.getBoundingClientRect(); return { left: b.left, right: b.right, top: b.top, bottom: b.bottom, w: b.width, h: b.height }; };
    const name = (e: Element) => `${e.getAttribute('aria-label') ?? e.className} ${(e.getAttribute('aria-label') ? '' : (e.textContent ?? '').trim())}`.trim().slice(0, 60);
    // The pieces: the logo, version, status dot, title and every right-hand control (☰ among them).
    const els = [...document.querySelectorAll(
      '.navbar .logo img, .navbar .version, .navbar .backend-dot-btn, .navbar .custom-text, .navbar .center-title, .navbar .switcher-compact, .navbar .nav-right > *'
    )].filter(shown);
    // Tap targets: the right-hand controls (buttons and links), ☰ and the title's switcher.
    const taps = [...document.querySelectorAll('.navbar .nav-right > button, .navbar .nav-right > a, .navbar .nav-menu-btn, .navbar .switcher-btn')].filter(shown);
    // Each tap target's centre hits that target (not something drawn over it).
    const covered = taps.filter((e) => {
      const b = e.getBoundingClientRect();
      const hit = document.elementFromPoint((b.left + b.right) / 2, (b.top + b.bottom) / 2);
      return !(hit && (hit === e || e.contains(hit)));
    }).map(name);
    const bar = document.querySelector('.navbar .nav-content') as HTMLElement;
    const bs = getComputedStyle(bar);
    const bb = bar.getBoundingClientRect();
    const title = document.querySelector('.navbar .center-title');
    const text = title?.querySelector('.title-text') as HTMLElement | null;
    const sides = (['.navbar .nav-left', '.navbar .nav-right'] as const).map((sel) => document.querySelector(sel)!.getBoundingClientRect());
    return {
      view, sideways: document.documentElement.scrollWidth - view,
      gap: parseFloat(bs.columnGap) || 0,
      leftSide: { right: sides[0].right, width: sides[0].width },
      rightSide: { left: sides[1].left, width: sides[1].width },
      barMid: (bb.left + parseFloat(bs.paddingLeft) + bb.right - parseFloat(bs.paddingRight)) / 2,
      title: title && shown(title) ? box(title) : null,
      titleCut: text ? text.scrollWidth > text.clientWidth + 0.5 : null,
      pieces: els.map((e) => ({ n: name(e), ...box(e) })),
      taps: taps.map((e) => ({ n: name(e), ...box(e) })),
      covered
    };
  });
  expect(r.sideways, `${label}: no sideways scroll`).toBeLessThanOrEqual(0);
  expect(r.taps.filter((t) => t.n === 'Menu').length, `${label}: ☰ is a tap target`).toBe(1);
  for (const t of r.taps) {
    expect(Math.min(t.w, t.h), `${label}: ${t.n} is a ${MIN_TAP} px tap target (${t.w.toFixed(1)} x ${t.h.toFixed(1)})`)
      .toBeGreaterThanOrEqual(MIN_TAP - 0.01);
  }
  expect(r.covered, `${label}: every control's centre reaches it`).toEqual([]);
  for (let i = 0; i < r.pieces.length; i++) {
    const a = r.pieces[i];
    expect(a.left, `${label}: ${a.n} on screen`).toBeGreaterThanOrEqual(-0.5);
    expect(a.right, `${label}: ${a.n} on screen`).toBeLessThanOrEqual(r.view + 0.5);
    for (let j = i + 1; j < r.pieces.length; j++) {
      const b = r.pieces[j];
      expect(overlaps(a, b), `${label}: ${a.n} / ${b.n} overlap`).toBe(false);
    }
  }
  if (r.title) {
    if (o.whole) expect(r.titleCut, `${label}: the title is whole`).toBe(false);
    const mid = (r.title.left + r.title.right) / 2;
    const off = Math.abs(mid - r.barMid);
    if (off > 1) {
      // Not centrable here: off towards the narrower side, right up against the wider one.
      const rightWider = r.rightSide.width > r.leftSide.width;
      expect(mid < r.barMid, `${label}: off centre only away from the wider side`).toBe(rightWider);
      const slack = rightWider ? r.rightSide.left - r.title.right : r.title.left - r.leftSide.right;
      expect(slack, `${label}: the title is as near the centre as the wider side allows`).toBeLessThanOrEqual(r.gap + 1);
    }
  }
  await menuHolds(page, label);
}

/**
 * The ☰ menu, opened: on screen, no sideways scroll, and both text-size buttons 40 px tap targets that a tap at
 * the centre reaches. Left open (the caller presses on).
 */
async function menuHolds(page: Page, label: string) {
  await reveal(page, label);
  const m = (await navMenu(page).boundingBox())!;
  const view = await page.evaluate(() => document.documentElement.getBoundingClientRect().width);
  expect(m.x, `${label}: the menu is on screen`).toBeGreaterThanOrEqual(-0.5);
  expect(m.x + m.width, `${label}: the menu is on screen`).toBeLessThanOrEqual(view + 0.5);
  expect(await sideways(page), `${label}: the open menu adds no sideways scroll`).toBeLessThanOrEqual(0);
  for (const [name, b] of [['Decrease text size', down(page)], ['Increase text size', up(page)]] as const) {
    const bb = (await b.boundingBox())!;
    expect(Math.min(bb.width, bb.height), `${label}: ${name} is a ${MIN_TAP} px tap target`).toBeGreaterThanOrEqual(MIN_TAP - 0.01);
    // Tappable: a real tap at its centre lands on it (trial: checks actionability without pressing).
    if (await b.isEnabled()) await b.click({ trial: true, timeout: 3000 });
  }
}

/** Make sure both text-size buttons show: open ☰ (pressing them keeps it open). */
async function reveal(page: Page, label: string) {
  if ((await menuBtn(page).getAttribute('aria-expanded')) !== 'true') await menuBtn(page).click();
  await expect(menuBtn(page)).toHaveAttribute('aria-expanded', 'true');
  await expect(down(page), `${label}: A- shows in ☰`).toBeVisible();
  await expect(up(page), `${label}: A+ shows in ☰`).toBeVisible();
}

/** The stacked layout's tile text sizes (px), Medium, Small and Large tile names. */
async function tileText(page: Page) {
  return page.evaluate(() => {
    const stacked = document.querySelector('.tab-canvas .container-stacked');
    const px = (n: string) => {
      const el = [...document.querySelectorAll('.tab-canvas .entry .title')].find((e) => e.textContent?.trim() === n);
      return el ? parseFloat(getComputedStyle(el).fontSize) : NaN;
    };
    return { stacked: !!stacked, medium: px('Router'), small: px('NAS'), large: px('Printer') };
  });
}

/** A+ grows the stacked layout's tile text and A- shrinks it (and the bar still holds at each size). */
async function buttonsWork(page: Page, label: string, o: { whole: boolean }) {
  const base = await tileText(page);
  expect(base.stacked, `${label}: the phone (stacked) layout`).toBe(true);
  for (const k of ['medium', 'small', 'large'] as const) expect(base[k], `${label}: ${k} tile text`).toBeGreaterThan(0);
  await reveal(page, label);
  await up(page).click();
  await expect.poll(async () => (await tileText(page)).medium, { message: `${label}: A+ grows the tile text` }).toBeGreaterThan(base.medium);
  const bigger = await tileText(page);
  expect(bigger.small, `${label}: A+ grows Small tile text`).toBeGreaterThan(base.small);
  expect(bigger.large, `${label}: A+ grows Large tile text`).toBeGreaterThan(base.large);
  await phoneBarHolds(page, `${label}, one size up`, o);
  await reveal(page, label);
  await down(page).click();
  await expect.poll(async () => (await tileText(page)).medium, { message: `${label}: A- back` }).toBe(base.medium);
  await reveal(page, label);
  await down(page).click();
  await expect.poll(async () => (await tileText(page)).medium, { message: `${label}: A- shrinks the tile text` }).toBeLessThan(base.medium);
  const smaller = await tileText(page);
  expect(smaller.small, `${label}: A- shrinks Small tile text`).toBeLessThan(base.small);
  expect(smaller.large, `${label}: A- shrinks Large tile text`).toBeLessThan(base.large);
  await phoneBarHolds(page, `${label}, one size down`, o);
  await reveal(page, label);
  await up(page).click();
  await expect.poll(async () => (await tileText(page)).medium, { message: `${label}: back to the start` }).toBe(base.medium);
}

async function enterEdit(page: Page) {
  // Phones hide the pencil: start editing wide, then narrow.
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.getByRole('button', { name: 'Enter edit mode' }).click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
}

test.describe('the text-size buttons on phones', () => {
  // A short title stays whole at every phone width; a longer one ("v3 Showcase") has room to be whole
  // at 414 (below that it shortens with an ellipsis, never overlapping anything).
  for (const [title, wholeFrom] of [['Home', 0], ['v3 Showcase', 414]] as const) {
    test(`"${title}": at 320, 360, 390 and 414, signed in (view and edit) and signed out: both buttons show, 40 px tap targets, no overlap, and A+/A- change the stacked tiles' text`, async ({ page, context, browser }) => {
      test.setTimeout(180_000);
      const d = await phoneDash(page, context, title);
      await page.setViewportSize({ width: 1280, height: 800 });
      await page.goto(d.path);
      await expect(page.locator('.tab-canvas [data-node-id]').first()).toBeVisible();
      for (const editing of [false, true]) {
        if (editing) await enterEdit(page);
        for (const width of WIDTHS) {
          // A phone's page width (its scrollbar overlays the page), not a window less a desktop scrollbar's gutter.
          await setUsableWidth(page, width, 800);
          const label = `"${title}", signed in, ${editing ? 'edit' : 'view'} at ${width}`;
          const o = { whole: width >= wholeFrom };
          await phoneBarHolds(page, label, o);
          await buttonsWork(page, label, o);
        }
      }
      const { page: anon, ctx } = await anonPage(browser);
      try {
        for (const width of WIDTHS) {
          await anon.setViewportSize({ width, height: 800 });
          if (width === WIDTHS[0]) {
            await anon.goto(d.path);
            await expect(anon.locator('.tab-canvas [data-node-id]').first()).toBeVisible();
          }
          await setUsableWidth(anon, width, 800);
          const label = `"${title}", signed out at ${width}`;
          const o = { whole: width >= wholeFrom };
          await phoneBarHolds(anon, label, o);
          await buttonsWork(anon, label, o);
        }
      } finally {
        await closeContext(ctx);
      }
    });
  }

  test('at the largest and smallest text sizes, 320–414, signed in view and edit: the bar still holds and both buttons stay', async ({ page, context }) => {
    test.setTimeout(180_000);
    const d = await phoneDash(page, context, 'Home');
    await page.setViewportSize({ width: 414, height: 800 });
    await page.goto(d.path);
    await expect(page.locator('.tab-canvas [data-node-id]').first()).toBeVisible();
    const rootPx = () => page.evaluate(() => getComputedStyle(document.documentElement).fontSize);
    for (const editing of [false, true]) {
      if (editing) await enterEdit(page);
      for (const size of ['20px', '14px']) {
        await page.setViewportSize({ width: 414, height: 800 });
        await reveal(page, `text ${size}`);
        while ((await rootPx()) !== size) await (size === '20px' ? up(page) : down(page)).click();
        await expect(size === '20px' ? up(page) : down(page), `${size}: at the end of the range`).toBeDisabled();
        for (const width of WIDTHS) {
          await setUsableWidth(page, width, 800);
          await phoneBarHolds(page, `text ${size}, ${editing ? 'edit' : 'view'} at ${width}`);
        }
      }
    }
  });
  test('☰ at 375 x 812 and at 320 with the largest text: its items in order, its keys, Escape back to ☰, a press outside closes it; wider than a phone there is no ☰', async ({ page, context }) => {
    const d = await phoneDash(page, context, 'Home');
    await page.setViewportSize({ width: 375, height: 812 });
    await page.goto(d.path);
    await expect(page.locator('.tab-canvas [data-node-id]').first()).toBeVisible();
    // The bar: Search, ☰ and the gear on the right; none of the menu's controls.
    const bar = page.locator('.navbar .nav-right');
    await expect(bar.getByRole('button', { name: 'Search' })).toBeVisible();
    await expect(menuBtn(page)).toBeVisible();
    await expect(bar.getByRole('link', { name: 'Settings' })).toBeVisible();
    for (const name of ['Theme settings', 'Enter edit mode', 'Help', 'About HOPS', 'Sign out', 'Decrease text size']) {
      await expect(bar.getByRole('button', { name, exact: true }), `${name} is not in the bar`).toHaveCount(0);
    }
    await expect(menuBtn(page)).toHaveAttribute('aria-expanded', 'false');
    await menuBtn(page).click();
    await expect(navMenu(page)).toBeVisible();
    // Its rows, in order (signed in): Text size, Theme, Edit dashboard, Help, About HOPS, Sign out.
    const rows = await navMenu(page).evaluate((m) =>
      [...m.children].map((el) => (el.getAttribute('role') === 'group' ? 'Text size' : (el.querySelector('.switcher-name')?.textContent ?? '').trim()))
    );
    expect(rows).toEqual(['Text size', 'Theme', 'Edit dashboard', 'Help', 'About HOPS', 'Sign out']);
    // Each row has its icon.
    expect(await navMenu(page).locator('.switcher-mark svg').count(), 'an icon on every row').toBe(6);
    await expect(down(page), 'opening moves focus to the first item').toBeFocused();
    await menuHolds(page, '375, open');
    // Text size keeps it open; the arrows move; Escape closes it and focus returns to ☰.
    await up(page).click();
    await expect(navMenu(page), 'a text-size press keeps it open').toBeVisible();
    await down(page).click();
    await page.keyboard.press('ArrowDown');
    await page.keyboard.press('ArrowDown');
    await expect(navMenu(page).getByRole('menuitem', { name: 'Theme' })).toBeFocused();
    await page.keyboard.press('Escape');
    await expect(navMenu(page)).toBeHidden();
    await expect(menuBtn(page), 'Escape returns focus to ☰').toBeFocused();
    // A press outside closes it.
    await menuBtn(page).click();
    await expect(navMenu(page)).toBeVisible();
    await page.locator('.tab-canvas').click({ position: { x: 5, y: 5 } });
    await expect(navMenu(page), 'a press outside closes it').toBeHidden();
    // Theme opens Theme settings.
    await menuBtn(page).click();
    await navMenu(page).getByRole('menuitem', { name: 'Theme' }).click();
    await expect(page.getByRole('dialog', { name: /Theme settings/ })).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(page.getByRole('dialog', { name: /Theme settings/ })).toBeHidden();
    // 320 with the largest text size: the bar and the open menu still hold, no sideways scroll.
    await setUsableWidth(page, 320, 812);
    await reveal(page, '320');
    while (await up(page).isEnabled()) await up(page).click();
    expect(await page.evaluate(() => getComputedStyle(document.documentElement).fontSize)).toBe('20px');
    // The open menu holds at 320 with the largest text (its widest row: Text size and the two A buttons).
    await menuHolds(page, '320, largest text, open');
    await phoneBarHolds(page, '320, largest text', { whole: true });
    await closeMenu(page);
    expect(await sideways(page), '320, largest text: no sideways scroll').toBeLessThanOrEqual(0);
    await reveal(page, '320');
    while (await down(page).isEnabled()) await down(page).click();
    await closeMenu(page);
    // Wider than a phone: no ☰; the bar's own buttons are back.
    await page.setViewportSize({ width: 800, height: 812 });
    await expect(menuBtn(page)).toHaveCount(0);
    await expect(page.locator('.navbar').getByRole('button', { name: 'Increase text size' })).toBeVisible();
    await expect(page.locator('.navbar').getByRole('button', { name: 'Theme settings' })).toBeVisible();
    await expect(page.locator('.navbar').getByRole('button', { name: 'Enter edit mode' })).toBeVisible();
  });

  test('editing on a phone, from ☰: one ⋯ per tile and folder (no tick box or pencil); ⋯ opens its menu; Tick brings the tick boxes back; 320 with the largest text holds', async ({ page, context }) => {
    test.setTimeout(120_000);
    const d = await phoneDash(page, context, 'Home', undefined, true);
    await page.setViewportSize({ width: 375, height: 812 });
    await page.goto(d.path);
    await expect(page.locator('.tab-canvas [data-node-id]').first()).toBeVisible();
    await menuBtn(page).click();
    await navMenu(page).getByRole('menuitem', { name: 'Edit dashboard' }).click();
    await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
    await menuBtn(page).click();
    await expect(navMenu(page).getByRole('menuitem', { name: 'Stop editing' }), 'it now reads Stop editing').toBeVisible();
    await closeMenu(page);
    const canvas = page.locator('.tab-canvas');
    const names = ['Router', 'NAS', 'Printer', 'Media', 'Inside'];
    for (const n of names) await expect(canvas.getByRole('button', { name: `Options for ${n}`, exact: true }), `⋯ on ${n}`).toBeVisible();
    await expect(canvas.locator('[data-tick-box]'), 'no tick boxes while nothing is ticked').toHaveCount(0);
    await expect(canvas.getByRole('button', { name: /^Edit / }), 'no pencils').toHaveCount(0);
    // ⋯ sits in a tile's top-right corner and never covers its centre (a tap there is the tile's).
    const hit = await page.evaluate(() => {
      const out: string[] = [];
      for (const cell of document.querySelectorAll<HTMLElement>('.tab-canvas .cell[data-node-id]')) {
        const r = cell.getBoundingClientRect();
        const at = document.elementFromPoint((r.left + r.right) / 2, (r.top + r.bottom) / 2);
        if (at?.closest('[data-options-handle]')) out.push(cell.dataset.nodeId ?? '');
        const b = cell.querySelector('[data-options-handle]')!.getBoundingClientRect();
        if (b.right > r.right + 0.5 || b.top < r.top - 0.5 || b.left < (r.left + r.right) / 2) out.push(`${cell.dataset.nodeId}: not top right`);
      }
      return out;
    });
    expect(hit, '⋯ is top right and never over a tile\'s centre').toEqual([]);
    // ⋯ opens the tile's own menu, on screen.
    await canvas.getByRole('button', { name: 'Options for Router', exact: true }).click();
    const tileMenu = page.getByRole('menu', { name: 'Tile actions: Router' });
    await expect(tileMenu).toBeVisible();
    const mb = (await tileMenu.boundingBox())!;
    expect(mb.x).toBeGreaterThanOrEqual(0);
    expect(mb.x + mb.width).toBeLessThanOrEqual(375.5);
    await expect(tileMenu.getByRole('menuitem', { name: 'Edit…' })).toBeVisible();
    await tileMenu.getByRole('menuitem', { name: 'Tick' }).click();
    await expect(tileMenu).toBeHidden();
    // Ticked: every tile's and folder's tick box is back, Router's ticked; ⋯ stays.
    await expect(canvas.getByRole('checkbox', { name: 'Select Router' })).toHaveAttribute('aria-checked', 'true');
    await expect(canvas.locator('[data-tick-box]')).toHaveCount(names.length);
    await canvas.getByRole('checkbox', { name: 'Select NAS' }).click();
    await expect(canvas.getByRole('checkbox', { name: 'Select NAS' })).toHaveAttribute('aria-checked', 'true');
    await expect(canvas.getByRole('checkbox', { name: 'Select Router' }), 'ticking another keeps the first').toHaveAttribute('aria-checked', 'true');
    // Unticking both: only the ⋯ buttons again.
    await canvas.getByRole('checkbox', { name: 'Select Router' }).click();
    await canvas.getByRole('checkbox', { name: 'Select NAS' }).click();
    await expect(canvas.locator('[data-tick-box]')).toHaveCount(0);
    // The folder's ⋯ opens the folder's menu.
    await canvas.getByRole('button', { name: 'Options for Media', exact: true }).click();
    await expect(page.getByRole('menu', { name: 'Folder actions: Media' })).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(page.getByRole('menu', { name: 'Folder actions: Media' })).toBeHidden();
    // 320 with the largest text: still no sideways scroll, every ⋯ shows.
    await setUsableWidth(page, 320, 812);
    await reveal(page, 'edit 320');
    while (await up(page).isEnabled()) await up(page).click();
    await closeMenu(page);
    await expect.poll(() => sideways(page), { message: 'editing at 320, largest text: no sideways scroll' }).toBeLessThanOrEqual(0);
    for (const n of names) await expect(canvas.getByRole('button', { name: `Options for ${n}`, exact: true })).toBeVisible();
    await phoneBarHolds(page, 'editing at 320, largest text');
    await closeMenu(page);
    await reveal(page, 'edit 320');
    while (await down(page).isEnabled()) await down(page).click();
    await closeMenu(page);
  });
  test('the title hidden: signed in, the compact switcher and both text-size buttons fit at 320–414, view and edit', async ({ page, context }) => {
    test.setTimeout(120_000);
    const d = await phoneDash(page, context, 'No title here', { showLeft: true, showCenter: false });
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto(d.path);
    await expect(page.locator('.tab-canvas [data-node-id]').first()).toBeVisible();
    const compact = page.locator('.navbar').getByRole('button', { name: 'Dashboards — switch dashboard', exact: true });
    for (const editing of [false, true]) {
      if (editing) await enterEdit(page);
      for (const width of WIDTHS) {
        await page.setViewportSize({ width, height: 800 });
        const label = `title hidden, ${editing ? 'edit' : 'view'} at ${width}`;
        await phoneBarHolds(page, label);
        await expect(compact, `${label}: the compact switcher`).toBeVisible();
        await compact.click({ trial: true, timeout: 3000 });
        await buttonsWork(page, label, { whole: true });
      }
    }
  });
  test('a shortened title is never silent: its full text is the tooltip — signed in (the switcher) and signed out', async ({ page, context, browser }) => {
    // (Long enough to be shortened at 360 beside the phone's controls.)
    const d = await phoneDash(page, context, 'v3 Showcase of everything');
    await page.setViewportSize({ width: 360, height: 800 });
    await page.goto(d.path);
    await expect(page.locator('.tab-canvas [data-node-id]').first()).toBeVisible();
    const sw = page.locator('.navbar').getByRole('button', { name: 'v3 Showcase of everything — switch dashboard', exact: true });
    await expect(sw).toHaveAttribute('title', 'v3 Showcase of everything — switch dashboard');
    const cut = await page.locator('.navbar .title-text').evaluate((e) => e.scrollWidth > e.clientWidth + 0.5);
    expect(cut, 'shortened at 360 signed in (else this test proves nothing)').toBe(true);
    await expect(page.locator('.navbar .title-text')).toHaveAttribute('title', 'v3 Showcase of everything');
    const { page: anon, ctx } = await anonPage(browser);
    try {
      await anon.setViewportSize({ width: 360, height: 800 });
      await anon.goto(d.path);
      await expect(anon.locator('.navbar .center-title')).toHaveAttribute('title', 'v3 Showcase of everything');
      await expect(anon.locator('.navbar .title-text')).toHaveAttribute('title', 'v3 Showcase of everything');
      expect(await anon.locator('.navbar .title-text').evaluate((e) => e.scrollWidth > e.clientWidth + 0.5), 'shortened at 360 signed out').toBe(true);
    } finally {
      await closeContext(ctx);
    }
  });

  test('the bar fits again once web fonts load (a font swap changes the title width without resizing the bar)', async ({ page, context }) => {
    const d = await phoneDash(page, context, 'Sample');
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto(d.path);
    await expect(page.locator('.tab-canvas [data-node-id]').first()).toBeVisible();
    const level = () => page.evaluate(() => [...document.querySelector('.navbar .nav-content')!.classList].filter((c) => /^c\d$/.test(c)).length);
    await settle(page);
    const base = await level();
    // A "fallback font" far wider than the real one, fitted to by a resize; then the real font arrives.
    await page.addStyleTag({ content: '.navbar .title-text { letter-spacing: 40px; }' });
    // (A frame between the two sizes, so the bar's ResizeObserver sees both.)
    await page.setViewportSize({ width: 1240, height: 800 });
    await settle(page);
    await page.waitForTimeout(100);
    await page.setViewportSize({ width: 1280, height: 800 });
    await expect.poll(level, { message: 'the wide stand-in font needs more compaction' }).toBeGreaterThan(base);
    await page.waitForTimeout(300); // fitBar has settled (not a level it passed through while measuring)
    expect(await level(), 'settled on more compaction').toBeGreaterThan(base);
    await page.evaluate(() => document.querySelectorAll('style').forEach((s) => { if (s.textContent?.includes('letter-spacing: 40px')) s.remove(); }));
    await settle(page);
    await page.waitForTimeout(300);
    expect(await level(), 'nothing else re-fits the bar (the case under test)').toBeGreaterThan(base);
    await page.evaluate(() => document.fonts.dispatchEvent(new Event('loadingdone')));
    await expect.poll(level, { message: 'fonts loaded: the bar re-fits, back where it started' }).toBe(base);
  });
});
