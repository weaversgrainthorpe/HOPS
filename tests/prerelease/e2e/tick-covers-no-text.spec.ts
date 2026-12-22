import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, flourishesDone, seedDashboard } from '../helpers';
import type { Item as WireItem, Folder } from '../../../frontend/src/lib/generated/wire';

// Task 5.A8c, W7 (owner, 2026-12-22: "a", final): in edit mode a tile's tick box is an overlay over the top-left corner
// of the tile's icon, so it covers no text (R9: "Text is never covered by a tick box"), for every tile size (Small,
// Small+, Medium, Medium+, Large), on a tab and inside a folder, and a minimised folder (drawn as a tile, its preview its
// icon) likewise. View mode stays exactly as it was: switching modes moves no name, icon or description (R9).
//
// Measured: every visible text box of the item (its name, its description) against its tick box's box, with every tick
// box shown (one item ticked). Not here, and said in the task's hand-back: a Small tile whose name takes two lines at
// full size has about 20 px under its name, too little for the 24 px badge, and a tile with No icon keeps the corner.
// Screenshots (no-text-*.png) go to the test's folder under test-results.

let seq = 0;
const made: string[] = [];
const SIZES: [WireItem['size'], number][] = [['small', 2], ['smallplus', 3], ['medium', 4], ['mediumplus', 6], ['large', 8]];

async function seed(page: Page, context: BrowserContext) {
  const p = `tnt${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const link = (key: string, size: WireItem['size'], name: string, extra: Partial<WireItem> = {}): WireItem => ({
    id: id(key), kind: 'link', name, icon: 'mdi:home-assistant', size,
    link: { url: `https://${key}.example.lan/`, openMode: 'newtab', statusCheck: false }, ...extra
  });
  const items: WireItem[] = [];
  let x = 0;
  for (const [s, n] of SIZES) {
    // A long name (cut or shrunk), with a description; a short one; one with a status dot.
    items.push({ ...link(`d-${s}`, s, 'Home Assistant', { description: 'Lights and heating' }), placement: { x, y: 0 } });
    items.push({ ...link(`n-${s}`, s, 'NAS'), placement: { x, y: 8 } });
    items.push({ ...link(`c-${s}`, s, 'Home Assistant', { link: { url: `https://c-${s}.example.lan/`, openMode: 'newtab', statusCheck: true } }), placement: { x, y: 16 } });
    x += n;
  }
  const part = (open: boolean, contentSize: Folder['contentSize'], kids: WireItem[]): Folder =>
    ({ open, shape: 'rounded', showTitle: true, stopsStatusChecks: false, contentSize, items: kids });
  // A folder open on the tab for each tile size, its tiles inside it.
  (['small', 'medium', 'large'] as const).forEach((cs, k) => items.push({
    id: id(`fo-${cs}`), kind: 'folder', name: `Servers ${cs}`, size: 'medium', placement: { x: k * 16, y: 24, w: 16, h: 16 },
    // (A Large tile fills a page of this folder: it holds only the first.)
    folder: part(true, cs, [link(`f-${cs}-a`, cs, 'Home Assistant', { description: 'Lights and heating' }), ...(cs === 'large' ? [] : [link(`f-${cs}-b`, cs, 'NAS')])])
  }));
  // Minimised folders, Small, Medium and Large.
  (['small', 'medium', 'large'] as const).forEach((s, k) => items.push({
    id: id(`fm-${s}`), kind: 'folder', name: 'Media', size: s, placement: { x: k * 12, y: 40, w: 12, h: 12 },
    folder: part(false, 'medium', [link(`fm-${s}-a`, 'medium', 'Inner')])
  }));
  const d = await seedDashboard(page, context, `no text ${p}`, `/${p}`, [{ id: id('tab'), name: 'Main', stopsStatusChecks: false, items }]);
  made.push(d.id);
  return { path: d.path, id };
}

test.afterEach(async ({ page, context }) => {
  while (made.length) {
    const id = made.pop()!;
    const cfg = await (await page.request.get('/api/config')).json();
    const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
    expect(typeof rev, `cleanup: dashboard ${id} has a revision`).toBe('number');
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, { headers: { 'X-CSRF-Token': await getCsrfToken(context) } });
    expect(r.ok(), `cleanup: delete dashboard ${id}: ${r.status()}`).toBeTruthy();
  }
});

/** Every item's text boxes (name, description) and its icon's box, from its outer top-left (px), keyed by its id. */
const measureText = (page: Page) => page.evaluate(() => {
  const out: Record<string, { text: number[][]; icon: number[] | null }> = {};
  for (const h of document.querySelectorAll<HTMLElement>('.tab-canvas [data-node-id]')) {
    const face = h.querySelector<HTMLElement>(':scope > [data-item-face], :scope > * > [data-item-face]');
    if (!face) continue;
    const hb = h.getBoundingClientRect();
    const text: number[][] = [];
    const walk = document.createTreeWalker(face, NodeFilter.SHOW_TEXT);
    for (let n = walk.nextNode(); n; n = walk.nextNode()) {
      const el = n.parentElement!;
      if (!n.textContent?.trim() || el.closest('.sr-only') || el.closest('[data-node-id]') !== h) continue;
      const cs = getComputedStyle(el);
      if (cs.visibility === 'hidden' || cs.display === 'none') continue;
      const r = document.createRange();
      r.selectNodeContents(n);
      // What is drawn: each line clipped by the boxes that clip it (a Small name's lines past its two are hidden).
      const clips: DOMRect[] = [];
      for (let a: HTMLElement | null = el; a && a !== h; a = a.parentElement) if (getComputedStyle(a).overflow !== 'visible') clips.push(a.getBoundingClientRect());
      for (const q of r.getClientRects()) {
        let [l, t, rr, b] = [q.left, q.top, q.right, q.bottom];
        for (const c of clips) [l, t, rr, b] = [Math.max(l, c.left), Math.max(t, c.top), Math.min(rr, c.right), Math.min(b, c.bottom)];
        if (rr - l > 0.5 && b - t > 0.5) text.push([l - hb.left, t - hb.top, rr - hb.left, b - hb.top]);
      }
    }
    const ic = face.querySelector<HTMLElement>('.tc-icon');
    const ib = ic && ic.closest('[data-node-id]') === h ? ic.getBoundingClientRect() : null;
    out[h.getAttribute('data-node-id')!] = { text, icon: ib ? [ib.left - hb.left, ib.top - hb.top, ib.width, ib.height] : null };
  }
  return out;
});

test('1366 px: every tile\'s tick box lies over its icon\'s corner and covers no text, on a tab and in a folder; nothing moves', async ({ page, context }) => {
  test.setTimeout(90_000);
  await page.setViewportSize({ width: 1366, height: 1600 });
  const f = await seed(page, context);
  const errors: string[] = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.goto(f.path);
  await expect(page.locator(`[data-node-id="${f.id('d-large')}"]`)).toBeVisible();
  await flourishesDone(page);
  await page.mouse.move(1, 1);
  const view = await measureText(page);
  await page.screenshot({ path: test.info().outputPath('no-text-view.png'), fullPage: true });

  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
  await flourishesDone(page);
  // Tick one: every tick box shows.
  await page.locator(`[data-node-id="${f.id('n-large')}"]`).hover({ position: { x: 30, y: 30 } });
  await page.locator(`[data-node-id="${f.id('n-large')}"] > [data-tick-box]`).click();
  await page.mouse.move(1, 1);
  await flourishesDone(page);
  const edit = await measureText(page);
  await page.screenshot({ path: test.info().outputPath('no-text-edit.png'), fullPage: true });

  const keys = [
    ...SIZES.flatMap(([s]) => [`d-${s}`, `n-${s}`, `c-${s}`]),
    ...(['small', 'medium', 'large'] as const).flatMap((cs) => (cs === 'large' ? [`f-${cs}-a`] : [`f-${cs}-a`, `f-${cs}-b`])),
    ...(['small', 'medium', 'large'] as const).map((s) => `fm-${s}`)
  ];
  const ticks = await page.evaluate((ids) => Object.fromEntries(ids.map((id) => {
    const h = document.querySelector<HTMLElement>(`.tab-canvas [data-node-id="${id}"]`)!;
    const t = h.querySelector<HTMLElement>(':scope > [data-tick-box]');
    const hb = h.getBoundingClientRect();
    const r = t?.getBoundingClientRect();
    return [id, r ? { box: [r.left - hb.left, r.top - hb.top, r.right - hb.left, r.bottom - hb.top], shown: getComputedStyle(t!).opacity === '1', item: [hb.width, hb.height] } : null];
  })), keys.map(f.id));

  const covered: string[] = [];
  const notOverIcon: string[] = [];
  const moved: string[] = [];
  const outside: string[] = [];
  for (const k of keys) {
    const id = f.id(k);
    const t = ticks[id];
    expect(t, `${k}: a tick box`).not.toBeNull();
    expect(t!.shown, `${k}: its tick box shows`).toBe(true);
    const [l, top, r, b] = t!.box;
    const [w, h] = t!.item;
    if (l < 0.5 || top < 0.5 || r > w - 0.5 || b > h - 0.5) outside.push(`${k}: (${l.toFixed(1)}, ${top.toFixed(1)}) on a ${w.toFixed(0)} px item`);
    for (const q of edit[id].text) {
      if (Math.min(r, q[2]) - Math.max(l, q[0]) > 0.5 && Math.min(b, q[3]) - Math.max(top, q[1]) > 0.5) covered.push(`${k}: text at (${q.map((v) => v.toFixed(0)).join(', ')}) under its tick box at (${l.toFixed(0)}, ${top.toFixed(0)})`);
    }
    // Over its icon's box: it meets the icon's top-left corner area (within the icon's box, or clamped to the tile).
    const ic = edit[id].icon;
    if (!ic) notOverIcon.push(`${k}: no icon box`);
    else if (Math.min(r, ic[0] + ic[2]) - Math.max(l, ic[0]) < 6 || Math.min(b, ic[1] + ic[3]) - Math.max(top, ic[1]) < 6) notOverIcon.push(`${k}: its tick box at (${l.toFixed(0)}, ${top.toFixed(0)}) is not over its icon at (${ic[0].toFixed(0)}, ${ic[1].toFixed(0)})`);
    // R9: nothing of the item moved between view and edit mode.
    const v = JSON.stringify(view[id].text.map((q) => q.map((n) => Math.round(n)))), e = JSON.stringify(edit[id].text.map((q) => q.map((n) => Math.round(n))));
    if (v !== e) moved.push(`${k}: its text was at ${v} in view mode and ${e} in edit mode`);
    if (JSON.stringify(view[id].icon?.map(Math.round)) !== JSON.stringify(edit[id].icon?.map(Math.round))) moved.push(`${k}: its icon moved`);
  }
  // All four lists at once, so a failure shows every problem.
  expect({ covered, notOverIcon, outside, moved }, 'a tick box over text, not over its icon\'s corner or past its item; something that moved')
    .toEqual({ covered: [], notOverIcon: [], outside: [], moved: [] });
  expect(errors).toEqual([]);
});
