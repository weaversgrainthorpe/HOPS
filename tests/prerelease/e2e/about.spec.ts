import { test, expect } from './fixtures';
import { refuseOutsideHops } from './outsideHops';

// The About dialog lists v3's features, each with its icon drawn from the offline bundle
// (no request to the Iconify API), and says nothing about folder shapes or the v2 upgrade.

const FEATURES = [
  'Everything set in the browser: no config files',
  'Multiple dashboards, each with its own tabs',
  'Folders inside folders, in seven looks',
  'Tiles in five sizes: drag and drop, tick several, undo and redo',
  'Link, SSH, SSH script and note tiles',
  'Run scripts on your computers through the HOPS helper',
  'Search every dashboard; keyboard navigation',
  'Home and away addresses',
  '8 theme presets, dark, light or auto, previewed live',
  'Backgrounds and slideshows on dashboards, tabs and folders',
  'About 15,270 built-in icons, all working with no internet, plus your own',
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
  "Viewing needs no password; changing anything, and running script tiles, needs the admin's (unless a tile lets visitors)",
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
