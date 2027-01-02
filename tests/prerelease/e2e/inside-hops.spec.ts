import { test, expect, type Page, type BrowserContext } from './fixtures';
import { createServer, type Server } from 'node:http';
import { createServer as createNetServer, type AddressInfo } from 'node:net';
import { getCsrfToken, seedDashboard } from '../helpers';
import type { Item as WireItem, Notice, Tab as WireTab } from '../../../frontend/src/lib/generated/wire';

// R3.6-IH: a tile set to open Inside HOPS whose site doesn't let other pages show it: said in Check all links now,
// in the tile's dialog and in the Inside HOPS window. The tile dialog's check is the real one, against a test site
// this spec starts on 127.0.0.1 (the test server checks only this computer: --status-loopback-only). Check all links
// now's answer is mocked, as in dead-links.spec.ts: on the shared test server it would check every other spec's tiles
// too. The server's side is proved by internal/status/frame_test.go and internal/api/frame_check_test.go. Nothing
// leaves this machine.

let site: Server;
let base = '';
let closed = '';
const made: string[] = [];

test.beforeAll(async () => {
  site = createServer((req, res) => {
    if (req.url === '/deny') res.setHeader('X-Frame-Options', 'DENY');
    res.setHeader('Content-Type', 'text/html');
    res.end(`<!doctype html><title>Test site</title><p>Test site</p>${req.url === '/fields' ? '<input id="one"><input id="two">' : ''}`);
  });
  await new Promise<void>((ok) => site.listen(0, '127.0.0.1', ok));
  base = `http://127.0.0.1:${(site.address() as AddressInfo).port}`;
  // A port with nothing listening: HOPS can't reach it.
  const probe = createNetServer();
  await new Promise<void>((ok) => probe.listen(0, '127.0.0.1', ok));
  closed = `127.0.0.1:${(probe.address() as AddressInfo).port}`;
  await new Promise<void>((ok) => probe.close(() => ok()));
});

test.afterAll(async () => {
  await new Promise<void>((ok) => site.close(() => ok()));
});

test.afterEach(async ({ page, context }) => {
  while (made.length) {
    const id = made.pop()!;
    const cfg = await (await page.request.get('/api/config')).json();
    const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
    expect(typeof rev).toBe('number');
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, { headers: { 'X-CSRF-Token': await getCsrfToken(context) } });
    expect(r.ok()).toBeTruthy();
  }
});

async function setup(page: Page, context: BrowserContext) {
  const p = `inside${Date.now().toString(36)}`;
  const tile = (id: string, name: string, url: string, openMode: string, x: number): WireItem => ({
    id: `${p}-${id}`, kind: 'link', name, icon: 'mdi:lan', size: 'medium', placement: { x, y: 0 }, link: { statusCheck: false, url, openMode }
  });
  const tabs: WireTab[] = [{ stopsStatusChecks: false, id: `${p}-t1`, name: 'Main', items: [
    tile('refuser', 'Refuser', `${base}/deny`, 'iframe', 0),
    tile('fine', 'Fine', `${base}/ok`, 'iframe', 6),
    tile('away', 'Faraway', `http://${closed}/`, 'iframe', 12),
    tile('asker', 'Asker', `${base}/ok`, 'popup', 18)
  ] }];
  const name = `Inside ${p}`;
  const d = await seedDashboard(page, context, name, `/${p}`, tabs);
  made.push(d.id);
  return { p, path: d.path, name, dash: d.id };
}

/** Check all links now's answer for the seeded tiles: Refuser won't open inside HOPS; Faraway didn't answer. */
async function mockCheck(page: Page, f: Awaited<ReturnType<typeof setup>>) {
  const row = (id: string, name: string, url: string, reason: string) => ({
    id: `${f.p}-${id}`, name, url, dashboardId: f.dash, dashboardPath: f.path, dashboardName: f.name, tabId: `${f.p}-t1`,
    folderIds: [], path: [f.name, 'Main'], reason, ssh: false, watched: false
  });
  const answer = {
    id: 'scan1', state: 'done', total: 3, sshTotal: 0, checked: 3, answered: 2,
    failed: [{ ...row('away', 'Faraway', `http://${closed}/`, "Offline: the site didn't answer, as nothing is listening at that address"), kind: 'connect' }],
    notChecked: { sshScripts: 0, notes: 0, noAddress: 0, notWeb: 0, blocked: 0 },
    insideHops: { checked: 2, refused: [row('refuser', 'Refuser', `${base}/deny`, '')], unknown: [], unanswered: 1 },
    startedAt: new Date().toISOString(), finishedAt: new Date().toISOString()
  };
  await page.route('**/api/dead-links/check-all**', (r) =>
    r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(r.request().method() === 'GET' && !r.request().url().includes('id=') ? { last: null } : answer) })
  );
}

/**
 * An earlier spec's import may have left a notice of removed pictures, which HOPS says in a message on the first page
 * outside Settings, and a message may be on top of a window. Whether it comes is asked of HOPS, so it is waited for,
 * never raced; it is told once per sign-in (removedNoticeToast.ts), so dismissing it once is enough for a test.
 */
async function dismissRemovedPictures(page: Page) {
  const r = await page.request.get('/api/config');
  expect(r.ok()).toBeTruthy();
  const notices: Notice[] = (await r.json()).notices ?? [];
  if (!notices.some((n) => n.picturesRemoved === true)) return;
  const message = page.locator('.toast', { hasText: "Some pictures couldn't be kept" });
  await message.getByRole('button', { name: 'Dismiss' }).click();
  await expect(message).toHaveCount(0);
}

const shot = (page: Page, name: string) => page.screenshot({ path: test.info().outputPath(`${name}.png`) });

for (const mode of ['light', 'dark'] as const) {
  test(`Inside HOPS: a site that won't open there is said in Check all links now, the tile's dialog and its window (${mode})`, async ({ page, context }) => {
    await context.addInitScript((m) => localStorage.setItem('hops_theme', m), mode);
    const f = await setup(page, context);
    await mockCheck(page, f);

    // Check all links now: the refusing tile in its own group, with Locate; the unreachable one is counted.
    await page.goto('/settings/dashboards/dead-links');
    const box = page.getByTestId('check-all-links');
    await box.getByRole('button', { name: 'Check all links now' }).click();
    const refused = box.locator('[data-inside-group="refused"]');
    await expect(refused).toBeVisible();
    await expect(refused).toContainText("Won't open inside HOPS");
    await expect(refused.locator('[data-inside-row]')).toHaveCount(1);
    const row = refused.locator(`[data-inside-row="${f.p}-refuser"]`);
    await expect(row).toContainText('Refuser');
    await expect(row.getByRole('button', { name: 'Locate' })).toBeVisible();
    await expect(box.locator('[data-inside-summary]')).toHaveText(
      "1 tile set to open Inside HOPS didn't answer (listed above), so HOPS couldn't check whether it opens there."
    );
    await refused.scrollIntoViewIfNeeded();
    await shot(page, `dead-links-group-${mode}`);

    // The tile's dialog: choosing Inside HOPS asks the site, and says it won't open there.
    await row.getByRole('button', { name: 'Edit…' }).click();
    const dialog = page.getByRole('dialog');
    const how = dialog.getByLabel('When clicked, open');
    await how.selectOption('newtab');
    await how.selectOption('iframe');
    const line = dialog.getByTestId('open-frame-check');
    await expect(line).toHaveText(
      "This site doesn't let other pages show it, so Inside HOPS shows a blank window. To open it, choose In a new tab or In this tab."
    );
    await how.scrollIntoViewIfNeeded();
    // The choice and its line take the section's full width, as every field with a line under it (Address): the
    // chosen text isn't cut, and the line isn't squeezed into a narrow column (review R2-1).
    const fits = await how.evaluate((el) => el.scrollWidth <= el.clientWidth);
    expect(fits, 'the chosen text in "When clicked, open" is cut').toBe(true);
    const lineBox = (await line.boundingBox())!;
    const urlBox = (await dialog.locator('#url').boundingBox())!;
    expect(Math.abs(lineBox.width - urlBox.width), `line ${lineBox.width} px, Address ${urlBox.width} px`).toBeLessThanOrEqual(1);
    await shot(page, `dialog-wont-open-${mode}`);
    await dialog.getByRole('button', { name: 'Cancel' }).click();

    // The unreachable tile: "couldn't check", and why.
    const away = box.locator(`[data-check-failed="${f.p}-away"]`);
    await away.getByRole('button', { name: 'Edit…' }).click();
    await how.selectOption('newtab');
    await how.selectOption('iframe');
    await expect(line).toHaveText(
      "Couldn't check whether this site opens inside HOPS, because the site didn't answer, as nothing is listening at that address. If its window stays blank, choose In a new tab or In this tab."
    );
    await how.scrollIntoViewIfNeeded();
    await shot(page, `dialog-couldnt-check-${mode}`);
    await dialog.getByRole('button', { name: 'Cancel' }).click();

    // Clicking the tile: the Inside HOPS window says what a blank window may mean, with the way out.
    await page.goto(f.path);
    await dismissRemovedPictures(page);
    await page.getByRole('button', { name: 'Open Refuser' }).click();
    const win = page.getByRole('dialog');
    await expect(win.getByTestId('frame-blank-hint')).toContainText('Blank? This site may not allow being shown inside HOPS.');
    await expect(win.getByRole('button', { name: 'Open in a new tab' })).toBeVisible();
    // The window's own entrance has ended (finished, or replaced), so the picture shows it where it stays.
    await win.evaluate((el) => Promise.allSettled(el.getAnimations({ subtree: true }).map((a) => a.finished)));
    await shot(page, `window-blank-line-${mode}`);
    await win.getByRole('button', { name: 'Close' }).click();
    await page.getByRole('button', { name: 'Open Asker' }).click();
    await expect(win.locator('#popup-modal-title')).toHaveText('Asker');
    await win.evaluate((el) => Promise.allSettled(el.getAnimations({ subtree: true }).map((a) => a.finished)));
    await shot(page, `window-ask-each-time-${mode}`);
  });
}

// The Inside HOPS and Ask each time windows are drawn over the whole page, above the header and the tab bar: their
// title, Close and bottom edge are on screen and belong to the window, at a desktop, a smaller and a phone size
// (review IH-2).
for (const [w, h] of [[1280, 720], [1024, 768], [390, 844]] as const) {
  test(`the Inside HOPS and Ask each time windows sit above the header, whole on screen (${w}×${h})`, async ({ page, context }) => {
    const f = await setup(page, context);
    await page.setViewportSize({ width: w, height: h });
    await page.goto(f.path);
    await dismissRemovedPictures(page);
    for (const [tile, title] of [['Refuser', 'iframe-modal-title'], ['Asker', 'popup-modal-title']] as const) {
      await page.getByRole('button', { name: `Open ${tile}` }).click();
      const win = page.getByRole('dialog');
      await expect(win.locator(`#${title}`)).toHaveText(tile);
      await win.evaluate((el) => Promise.allSettled(el.getAnimations({ subtree: true }).map((a) => a.finished)));
      const box = (await win.boundingBox())!;
      expect(box.x, 'left edge on screen').toBeGreaterThanOrEqual(0);
      expect(box.y, 'top edge on screen').toBeGreaterThanOrEqual(0);
      expect(box.x + box.width, 'right edge on screen').toBeLessThanOrEqual(w);
      expect(box.y + box.height, 'bottom edge on screen').toBeLessThanOrEqual(h);
      const centre = async (l: import('@playwright/test').Locator) => {
        const b = (await l.boundingBox())!;
        return { x: b.x + b.width / 2, y: b.y + b.height / 2 };
      };
      const points = {
        title: await centre(win.locator(`#${title}`)),
        close: await centre(win.getByRole('button', { name: 'Close' })),
        bottom: { x: box.x + box.width / 2, y: box.y + box.height - 3 }
      };
      for (const [what, pt] of Object.entries(points)) {
        const inWindow = await win.evaluate((el, p) => {
          const hit = document.elementFromPoint(p.x, p.y);
          return !!hit && el.contains(hit);
        }, pt);
        expect(inWindow, `${tile}: the window's ${what} is on top`).toBe(true);
      }
      await win.getByRole('button', { name: 'Close' }).click();
      await expect(win).toHaveCount(0);
    }
  });
}

// Task 9.97 (F8): the page inside belongs to another site, so HOPS can't see its keys; Tab from its last field went on to
// the dashboard the window covers.
test('Tab and Shift+Tab stay in the Inside HOPS window, going round through the page in it', async ({ page, context }) => {
  const p = `insidetab${Date.now().toString(36)}`;
  const d = await seedDashboard(page, context, `Inside ${p}`, `/${p}`, [{ stopsStatusChecks: false, id: `${p}-t1`, name: 'Main', items: [
    { id: `${p}-fields`, kind: 'link', name: 'Fields', icon: 'mdi:lan', size: 'medium', placement: { x: 0, y: 0 }, link: { statusCheck: false, url: `${base}/fields`, openMode: 'iframe' } }
  ] }]);
  made.push(d.id);
  await page.goto(d.path);
  await dismissRemovedPictures(page);
  await page.getByRole('button', { name: 'Open Fields' }).click();
  const win = page.getByRole('dialog');
  const site = page.frameLocator('iframe[title="Fields"]');
  const close = win.getByRole('button', { name: 'Close' });
  await expect(site.locator('#two')).toBeVisible();
  await expect(close).toBeFocused();
  for (let round = 0; round < 2; round++) {
    await page.keyboard.press('Tab');
    await expect(win.getByRole('button', { name: 'Open in a new tab' })).toBeFocused();
    await page.keyboard.press('Tab');
    await expect(site.locator('#one')).toBeFocused();
    await page.keyboard.press('Tab');
    await expect(site.locator('#two')).toBeFocused();
    await page.keyboard.press('Tab');
    await expect(close).toBeFocused();
  }
  for (let i = 0; i < 9; i++) {
    await page.keyboard.press('Shift+Tab');
    expect(await win.evaluate((el) => el.contains(document.activeElement)), `Shift+Tab ${i + 1} stays in the window`).toBe(true);
  }
});
