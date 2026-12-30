import { test, expect } from './fixtures';
import { refuseOutsideHops } from './outsideHops';
import { closeContext } from '../helpers';

// The About dialog lists v3's features, each with its icon drawn from the offline bundle
// (no request to the Iconify API), and says nothing about folder shapes or the v2 upgrade.

const FEATURES = [
  'Everything set in the browser: no config files',
  'Multiple dashboards, each with its own tabs',
  'Folders inside folders, in 7 looks',
  'Tiles in 5 sizes: drag and drop, tick several, undo and redo',
  'Link, SSH, remote script and note tiles',
  'Run scripts on your computers through the HOPS helper',
  'Search every dashboard; keyboard navigation',
  'Home and away addresses',
  '8 theme presets, dark, light or auto, previewed live',
  'Backgrounds and slideshows on dashboards, tabs and folders',
  'About 16,940 built-in icons plus your own, all kept inside HOPS, so they always show, with or without the internet',
  'Text size and Recently used, chosen per browser',
  'Animations and date style, set once for everyone',
  'Status checks you turn on per tile',
  'Network discovery of 90+ homelab services',
  'Dead link and duplicate finder',
  'Add to HOPS bookmark for any web page',
  'Automatic backups; download, upload and restore',
  'Export and import; tiles from Homer, Dashy and Heimdall',
  "An offline copy when HOPS can't be reached (over https)",
  "Dashboard QR codes and your phone's home screen",
  "Viewing needs no password; changing anything, and running remote script tiles, needs the admin's (unless a tile lets visitors)",
  'Check for a newer HOPS when you ask',
  'Restart HOPS from Settings'
];

test('About lists v3 features with offline icons', async ({ page }, testInfo) => {
  // Nothing may leave HOPS (Task 171): refused, and checked at the end.
  const iconify = await refuseOutsideHops(page, String(testInfo.project.use.baseURL));
  await page.goto('/');
  await page.getByRole('button', { name: 'About HOPS' }).click();
  const dlg = page.getByRole('dialog', { name: 'HOPS' });
  await expect(dlg).toBeVisible();
  const items = dlg.locator('.features li');
  await expect(items).toHaveText(FEATURES);
  for (let i = 0; i < FEATURES.length; i++) {
    await expect(items.nth(i).locator('svg'), `${FEATURES[i]} has its icon`).toBeVisible();
  }
  await expect(dlg.locator('.features')).not.toContainText(/shape|v2|upgrade/i);
  expect(iconify, 'nothing fetched from outside HOPS').toEqual([]);
});

// Task 53: About is the shared dialog, and its Offline copy is one line of normal text beside the data
// folder (never the big version-number style), saying what the copy is for. At phone width it wraps.
test('About: Offline copy is a plain line, not a version box; the dialog wraps at 375 px', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: /^About HOPS/ }).click();
  const dlg = page.getByRole('dialog', { name: 'HOPS' });
  await expect(dlg).toBeVisible();
  // Task 80: the Version box is centred in the dialog, as the rest of About, and as wide as its version:
  // on one line where there is room.
  const centredOneLine = async (oneLine: boolean) => {
    const v = await dlg.locator('.version-item').boundingBox();
    const b = await dlg.locator('.modal-body').evaluate((e) => {
      const r = e.getBoundingClientRect();
      const cs = getComputedStyle(e);
      return { left: r.left + parseFloat(cs.paddingLeft), right: r.right - parseFloat(cs.paddingRight) - (e.offsetWidth - e.clientWidth) };
    });
    expect(v && Math.abs(v.x + v.width / 2 - (b.left + b.right) / 2) <= 2, 'Version box centred').toBeTruthy();
    const value = dlg.locator('.version-item .value');
    const rects = await value.evaluate((e) => { const r = document.createRange(); r.selectNodeContents(e); return new Set([...r.getClientRects()].map((x) => Math.round(x.top))).size; });
    // At phone width it may wrap, but only after a dot or a dash: every line ends with one.
    if (oneLine) expect(rects, 'version on one line').toBe(1);
    else {
      const ends = await value.evaluate((e) => {
        const r = document.createRange();
        const text = e.textContent ?? '';
        const out: string[] = [];
        let last = -1;
        const walker = document.createTreeWalker(e, NodeFilter.SHOW_TEXT);
        let i = 0;
        for (let n = walker.nextNode(); n; n = walker.nextNode()) {
          for (let k = 0; k < (n.textContent ?? '').length; k++, i++) {
            r.setStart(n, k);
            r.setEnd(n, k + 1);
            const top = Math.round(r.getBoundingClientRect().top);
            if (last !== -1 && top !== last) out.push(text[i - 1]);
            last = top;
          }
        }
        return out;
      });
      for (const ch of ends) expect('.-', `breaks only after a dot or dash, not "${ch}"`).toContain(ch);
    }
  };
  await centredOneLine(true);
  await page.setViewportSize({ width: 375, height: 800 });
  await centredOneLine(false);
  // One Version line (the page's and the server's version are one), inside the dialog's width.
  const version = dlg.locator('.version-item');
  await expect(version).toHaveCount(1);
  await expect(version.locator('.caption')).toHaveText('Version');
  await expect(version.locator('.value')).toHaveText(/^\d+\.\d+\.\d+/);
  const vBox = await version.boundingBox();
  const dBox = await dlg.locator('.modal-body').boundingBox();
  expect(vBox && dBox && vBox.x + vBox.width <= dBox.x + dBox.width + 1, 'Version line fits the dialog').toBeTruthy();
  const line = dlg.getByTestId('offline-copy');
  await expect(line).toContainText(/^\s*Offline copy: \S.{20,}/);
  await expect(line.locator('xpath=ancestor::*[contains(@class,"version-info")]')).toHaveCount(0);
  const style = await line.evaluate((e) => ({ family: getComputedStyle(e).fontFamily, weight: getComputedStyle(e).fontWeight }));
  expect(style.family).not.toMatch(/monospace/);
  expect(Number(style.weight)).toBeLessThan(600);
  await expect(line.locator('xpath=following-sibling::p[1]')).toHaveClass(/data-dir/);
  // No sideways scroll in the dialog at phone width.
  const body = dlg.locator('.modal-body');
  expect(await body.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThanOrEqual(0);
  // Closed like every dialog: the × top right (an information dialog has no footer Close).
  await expect(dlg.locator('.modal-footer')).toHaveCount(0);
  await dlg.locator('.modal-header').getByRole('button', { name: 'Close' }).click();
  await expect(dlg).toHaveCount(0);
});

// Task 193 (owner 2026-11-27): "help and about should always be visible", signed in or not. A visitor has Help
// and About in the top bar at 1280 px and in ☰ at 400 px, each opens, About has no Check now and no
// data folder and nothing about newer versions, and neither asks HOPS for anything only the admin may see (no refused request, no message).
test('signed out: Help and About are in the top bar (1280 px) and in ☰ (400 px), and each opens', async ({ browser }) => {
  const ctx = await browser.newContext({
    baseURL: test.info().project.use.baseURL, serviceWorkers: 'block', storageState: { cookies: [], origins: [] },
    viewport: { width: 1280, height: 800 }
  });
  try {
    const page = await ctx.newPage();
    const refused: string[] = [];
    page.on('response', (r) => {
      if (r.status() === 401 || r.status() === 403) refused.push(`${r.status()} ${new URL(r.url()).pathname}`);
    });
    const asked: string[] = [];
    page.on('request', (r) => asked.push(new URL(r.url()).pathname));
    const errors: string[] = [];
    page.on('pageerror', (e) => errors.push(e.message));
    await page.goto('/');
    const bar = page.locator('.navbar');
    await expect(bar.getByRole('button', { name: 'Enter edit mode' })).toBeVisible();

    const openBoth = async (open: (name: string) => Promise<void>) => {
      await open('Help');
      const help = page.getByRole('dialog', { name: 'Help' });
      await expect(help).toBeVisible();
      await help.locator('.modal-header').getByRole('button', { name: 'Close' }).click();
      await expect(help).toHaveCount(0);
      await open('About HOPS');
      const about = page.getByRole('dialog', { name: 'HOPS' });
      await expect(about).toBeVisible();
      // Which version this is, and nothing about newer versions (owner, 2026-11-27).
      await expect(about.locator('.version-item').first()).toBeVisible();
      await expect(about.getByTestId('latest-version')).toHaveCount(0);
      await expect(about.getByRole('button', { name: 'Check now' })).toHaveCount(0);
      await expect(about.locator('.data-dir')).toHaveCount(0);
      await expect(about.locator('.features li')).toHaveCount(FEATURES.length);
      await about.locator('.modal-header').getByRole('button', { name: 'Close' }).click();
      await expect(about).toHaveCount(0);
    };

    for (const width of [1280]) {
      await page.setViewportSize({ width, height: 800 });
      for (const name of ['Help', 'About HOPS']) await expect(bar.getByRole('button', { name, exact: true }), `${name} at ${width} px`).toBeVisible();
      await openBoth(async (name) => bar.getByRole('button', { name, exact: true }).click());
    }

    await page.setViewportSize({ width: 400, height: 800 });
    const menuBtn = bar.getByRole('button', { name: 'Menu', exact: true });
    await expect(menuBtn).toBeVisible();
    await openBoth(async (name) => {
      await menuBtn.click();
      await bar.getByRole('menu', { name: 'Menu' }).getByRole('menuitem', { name, exact: true }).click();
    });

    expect(asked.filter((p) => p === '/api/about'), 'never asks for the data folder').toEqual([]);
    expect(refused, 'nothing refused for a visitor').toEqual([]);
    await expect(page.locator('.toast')).toHaveCount(0);
    expect(errors).toEqual([]);
  } finally {
    await closeContext(ctx);
  }
});
