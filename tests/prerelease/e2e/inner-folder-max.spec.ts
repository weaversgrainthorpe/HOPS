import { test, expect, type Page, type BrowserContext, type Locator } from '@playwright/test';
import { getCsrfToken, flourishesDone } from '../helpers';

// 3.2 batch D2 (R2, R4, R5): a folder inside a folder has a maximum in its own tiles — 4 x 3 by default.
// Open, it draws its contents at no more than that, shrunk to what they take (2 tiles: a small folder);
// more pages, its arrows in its title bar (20 tiles: 4 x 3 a page). Nothing is drawn past its parent, and
// there is never a "too small" or "not enough room" message. In a REAL browser at 1280 and 1024.

let seq = 0;
const made: string[] = [];
type Child = Record<string, unknown>;

const kid = (id: string, name: string): Child => ({
  id, kind: 'tile', type: 'link', name, url: `https://${name.toLowerCase()}.example.lan/`, icon: 'mdi:lan',
  openMode: 'newtab', size: 'medium', order: 0
});
const folder = (id: string, name: string, box: { x: number; y: number; w: number; h: number } | null, children: Child[]): Child => ({
  id, kind: 'folder', name, display: 'expanded', shape: 'rounded', size: 'medium', contentSize: 'medium',
  ...(box ? { placement: box } : {}), content: { children }
});
const kids = (id: (s: string) => string, n: number, prefix: string) =>
  Array.from({ length: n }, (_, i) => kid(id(`${prefix.toLowerCase()}${i + 1}`), `${prefix}${i + 1}`));

/** Import one dashboard on the 3.2 grid (48 columns, layoutVersion 3), one Main tab. */
async function importDash(page: Page, context: BrowserContext, children: (id: (s: string) => string) => Child[]) {
  const p = `d2m${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const dash = {
    id: id('dash'), name: `max ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: {
      statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null,
      editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null
    },
    tabs: [{ id: id('tab'), name: 'Main', order: 0, root: { columns: 48, children: children(id) } }]
  };
  const doc = {
    format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard',
    config: { layoutVersion: 3, dashboards: [dash] }
  };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'd2m.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  made.push(id('dash'));
  return { path: `/${p}`, id };
}

test.afterEach(async ({ page, context }) => {
  while (made.length) {
    const id = made.pop()!;
    const cfg = await (await page.request.get('/api/config')).json();
    const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
    expect(typeof rev, `cleanup: dashboard ${id} has a revision`).toBe('number');
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
      headers: { 'X-CSRF-Token': await getCsrfToken(context) }
    });
    expect(r.ok(), `cleanup: delete dashboard ${id}: ${r.status()} ${await r.text()}`).toBeTruthy();
  }
});

const node = (page: Page, id: string) => page.locator(`.tab-canvas [data-node-id="${id}"]`).first();
const inPlace = (scope: Page | Locator, id: string) => scope.locator(`[data-open-in-place="${id}"]`).first();
const header = (l: Locator) => l.locator(':scope > .inplace-header');
const openSub = (page: Page, name: string, n: number) =>
  page.getByRole('button', { name: new RegExp(`^${name}, folder with ${n} item`) }).click();
/** Every flourish and every finite animation (1.5–2 s with animations On) has ended: boxes at rest. */
async function settled(page: Page) {
  await flourishesDone(page);
  await page.evaluate(() =>
    Promise.all(document.getAnimations().filter((a) => a.effect?.getComputedTiming().iterations !== Infinity).map((a) => a.finished.catch(() => null)))
  );
}
const rect = async (l: Locator) => {
  const b = await l.boundingBox();
  if (!b) throw new Error('no box');
  return b;
};
/** The inner folder's items shown on its page (its own, not deeper ones). */
const shownIn = (f: Locator) => f.locator(':scope > .inplace-body > .page [data-container-id] > [data-node-id]');

for (const W of [1280, 1024]) {
  test(`at ${W}: an inner folder with 2 tiles draws small; with 20 it draws 4 x 3 and pages; nothing overflows its parent; never "too small"`, async ({ page, context }) => {
    await page.setViewportSize({ width: W, height: 1100 });
    const f = await importDash(page, context, (id) => [
      folder(id('svc'), 'Services', { x: 0, y: 0, w: 40, h: 30 }, [
        kid(id('plex'), 'Plex'),
        { ...folder(id('two'), 'Two', null, kids(id, 2, 'T')), display: 'collapsed' },
        { ...folder(id('twenty'), 'Twenty', null, kids(id, 20, 'N')), display: 'collapsed' }
      ])
    ]);
    await page.goto(f.path);
    const svc = node(page, f.id('svc'));
    await expect(svc).toBeVisible();
    const cell = (await rect(node(page, f.id('plex')))).width / 4; // a Medium tile is 4 cells
    const noOverflow = async (what: string) => {
      const s = await rect(svc);
      const all = await svc.locator('[data-node-id]').evaluateAll((els) => els.map((e) => { const b = e.getBoundingClientRect(); return { id: e.getAttribute('data-node-id'), l: b.left, t: b.top, r: b.right, b: b.bottom }; }));
      for (const n of all) {
        expect(n.l, `${what}: ${n.id} left`).toBeGreaterThanOrEqual(s.x - 0.5);
        expect(n.t, `${what}: ${n.id} top`).toBeGreaterThanOrEqual(s.y - 0.5);
        expect(n.r, `${what}: ${n.id} right`).toBeLessThanOrEqual(s.x + s.width + 0.5);
        expect(n.b, `${what}: ${n.id} bottom`).toBeLessThanOrEqual(s.y + s.height + 0.5);
      }
      await expect(page.locator('body')).not.toContainText(/too small|not enough room/i);
      await expect(page.locator('[data-folder-too-small], [data-folder-open-no-room]')).toHaveCount(0);
    };

    // Two tiles: one row of two, shrunk to them (never narrower than its title bar).
    await openSub(page, 'Two', 2);
    await settled(page);
    const two = inPlace(svc, f.id('two'));
    await expect(two).toBeVisible();
    await expect(shownIn(two)).toHaveCount(2);
    await expect(header(two).getByRole('navigation', { name: /pages$/ })).toHaveCount(0);
    const tb = await rect(two);
    // 4 + 1 cells tall (a row of Mediums and its chrome); across, two Mediums and its chrome, or its bar.
    expect(Math.abs(tb.height - 5 * cell), `${W}: Two is one row tall (${tb.height} px, cell ${cell})`).toBeLessThanOrEqual(2);
    expect(tb.width, `${W}: Two is narrower than a 4-across folder`).toBeLessThan(17 * cell - 2);
    expect(tb.width, `${W}: Two holds its two tiles`).toBeGreaterThanOrEqual(9 * cell - 2);
    // Its bar fits: the name shows and nothing in it overflows.
    const overflow = await header(two).evaluate((h) => h.scrollWidth - h.clientWidth);
    expect(overflow, `${W}: Two's bar`).toBeLessThanOrEqual(0);
    await noOverflow(`${W} Two`);

    // Twenty tiles: drawn at its maximum, 4 x 3 Mediums, and pages (12, then 8).
    await openSub(page, 'Twenty', 20);
    await settled(page);
    const twenty = inPlace(svc, f.id('twenty'));
    await expect(twenty).toBeVisible();
    await expect(shownIn(twenty)).toHaveCount(12);
    const nb = await rect(twenty);
    expect(Math.abs(nb.width - 17 * cell), `${W}: Twenty is 4 Mediums and its chrome across (${nb.width} px)`).toBeLessThanOrEqual(2);
    expect(Math.abs(nb.height - 13 * cell), `${W}: Twenty is 3 Mediums and its chrome down (${nb.height} px)`).toBeLessThanOrEqual(2);
    const nav = header(twenty).getByRole('navigation', { name: /pages$/ });
    await expect(nav).toBeVisible();
    await noOverflow(`${W} Twenty page 1`);
    await nav.getByRole('button', { name: 'Next page' }).click();
    await settled(page);
    await expect(shownIn(twenty)).toHaveCount(8);
    await noOverflow(`${W} Twenty page 2`);
    // The saved layout is not touched by opening and paging (its stored maximum stays absent).
    const cfg = await (await page.request.get('/api/config')).json();
    const d = cfg.dashboards.find((x: { id: string }) => x.id === f.id('dash'));
    expect(JSON.stringify(d)).not.toContain('maxTiles');
  });
}
