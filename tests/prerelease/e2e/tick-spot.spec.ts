import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, flourishesDone, seedDashboard } from '../helpers';
import type { Item as WireItem, Placement, Folder, Note } from '../../../frontend/src/lib/generated/wire';
import { tickInsetPx, tickSpotPx, tickTextPx } from '../tickInset';

// Task 120 (owner, 2026-11-22, "tick boxes are still in different places"), revised by Task 134 (owner, 2026-11-22:
// "they need to be inside the corner of the selected item"). In edit mode every tick box (tiles of every size, notes
// of every shape, minimised folders, folders open on the tab and folders open inside a folder) is a 24 px badge
// INSIDE its item's top-left corner, the same rule for every kind (handleFit tickBadgeSpot: the edit handle's inset
// mirrored, 2–4 px, 1 px on a 50 px item). Task 5.A8c (W7, owner 2026-12-22: "a"): a tile with an icon, and a
// minimised folder, has it over its icon's top-left corner instead, so it covers no text (tickSpotPx; its own spec is
// tick-covers-no-text.spec.ts). Task 5.B1b (R9 firm): where that would still cover its text, it goes where it covers
// none, drawn smaller on a Small, Small+ or Medium item with no room for 24 px (its click target stays 24 px). Checked here, on
// tiles that touch (the grid has no gap), at the tab's top-left cell and inside folders:
// - the same spot from every item's corner, unless a neighbour's resize grip or the badge of the folder it is in lies
//   there (then moved further in just enough);
// - its box lies within its item's box;
// - shown in full and clickable: the badge itself is what lies at its centre and round it (nothing clips or covers it);
// - it never overlaps an edit handle (its own item's or a neighbour's) nor another tick box;
// - on a Pinned note it is clear of the pin; a corner tape lies under it;
// - its keyboard focus ring shows.
// Screenshots (ticks-*.png) go to each test's folder under test-results.

let seq = 0;
const made: string[] = [];
const SHAPES = ['plain', 'speech', 'thought', 'sticky', 'pinned', 'taped', 'index-card'];
/** handleFit.tickInset (no corner here is rounder than the badge), passed into the page as source. */
const INSET_SRC = tickInsetPx.toString();
/** handleFit.tickBadgeSpot with a tile's icon, passed into the page as source. */
const SPOT_SRC = tickSpotPx.toString();
/** TickBox's measure of an item's text lines, passed into the page as source. */
const TEXT_SRC = tickTextPx.toString();

/** Seeded through seedDashboard, the wire form (48 columns): a tile placed by its corner (its Size is its span), a
 *  note likewise unless wider than its size, a folder by its open box. */
async function importAll(page: Page, context: BrowserContext) {
  const p = `tks${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const items: WireItem[] = [];
  const link = (key: string, size: WireItem['size'], x: number, y: number, extra: Partial<WireItem> = {}, check = false) =>
    items.push({
      id: id(key), kind: 'link', name: 'Home Assistant server', icon: 'mdi:server-network', size, placement: { x, y },
      link: { url: `https://${key}.example.lan/`, openMode: 'newtab', statusCheck: check }, ...extra
    });
  // Link tiles of every size, side by side (touching), the first in the tab's top-left cell; a second row right
  // under them without a description, and one with a status dot.
  const sizes: [WireItem['size'], number][] = [['small', 2], ['smallplus', 3], ['medium', 4], ['mediumplus', 6], ['large', 8]];
  let x = 0;
  for (const [s, n] of sizes) {
    link(`d-${s}`, s, x, 0, { description: 'Lights and heating' });
    x += n;
  }
  x = 0;
  for (const [s, n] of sizes) {
    link(`n-${s}`, s, x, 8, {}, s === 'medium');
    x += n;
  }
  // Notes of every shape at Large (touching), Medium (with an icon on every other) and Small; a pinned note with a
  // thumbtack, notes taped at the corners, and a wide note.
  const note = (key: string, shape: string, size: WireItem['size'], pl: Placement, extra: Partial<Note> = {}, item: Partial<WireItem> = {}) =>
    items.push({ id: id(key), kind: 'note', name: `${shape} note heading here`, description: 'Some body text here.', size, placement: pl,
      note: { noteDroop: false, ...(shape === 'plain' ? {} : { shape: shape as Note['shape'] }), ...extra }, ...item });
  SHAPES.forEach((s, i) => {
    note(`L-${s}`, s, 'large', { x: (i % 5) * 8, y: 16 + Math.floor(i / 5) * 8 });
    note(`M-${s}`, s, 'medium', { x: i * 4, y: 32 }, {}, i % 2 ? { icon: 'mdi:lan' } : {});
    note(`S-${s}`, s, 'small', { x: 28 + i * 2, y: 32 });
  });
  note('pin', 'pinned', 'medium', { x: 0, y: 36 }, { pin: 'tack' });
  note('tape', 'taped', 'medium', { x: 4, y: 36 }, { tape: 'corners' });
  note('wide', 'plain', 'medium', { x: 8, y: 36, w: 12, h: 4 });
  // A folder open on the tab, right under the notes, whose first item is a folder (opened in place below) with a
  // tile in its top-left; and two minimised folders beside it.
  const kid = (k: string, name: string, size: WireItem['size'] = 'medium'): WireItem =>
    ({ id: id(k), kind: 'link', name, icon: 'mdi:lan', size, link: { url: `https://${k}.example.lan/`, openMode: 'newtab', statusCheck: false } });
  const part = (open: boolean, contentSize: Folder['contentSize'], kids: WireItem[]): Folder =>
    ({ open, shape: 'rounded', showTitle: true, stopsStatusChecks: false, contentSize, items: kids });
  items.push({ id: id('fo'), kind: 'folder', name: 'Open folder', size: 'medium', placement: { x: 0, y: 40, w: 20, h: 12 }, folder: part(true, 'medium', [
    { id: id('fi'), kind: 'folder', name: 'Inner folder', size: 'medium', folder: part(false, 'small', [kid('fi-a', 'Deep one', 'small'), kid('fi-b', 'Deep two', 'small')]) },
    kid('fo-a', 'Inside one'), kid('fo-b', 'Inside two')]) });
  items.push({ id: id('fm'), kind: 'folder', name: 'Minimised folder', size: 'medium', placement: { x: 20, y: 40, w: 12, h: 8 }, folder: part(false, 'medium', [kid('fm-a', 'Inner')]) });
  // Tiles touching the open folder's bottom edge and, diagonally, its bottom-right corner: their badges must leave
  // its resize grips whole (fix round 1, review I2).
  link('gb', 'medium', 4, 52);
  link('gd', 'medium', 20, 52);
  // (Clear of Minimised folder's box: a folder's placement is its open box, closed or not, so two minimised folders
  // touching side by side is a layout no save can make, only old data could hold.)
  items.push({ id: id('fs'), kind: 'folder', name: 'Small folder', size: 'small', placement: { x: 32, y: 40, w: 12, h: 8 }, folder: part(false, 'medium', [kid('fs-a', 'Inner two')]) });
  const d = await seedDashboard(page, context, `ticks ${p}`, `/${p}`, [{ id: id('tab'), name: 'Main', stopsStatusChecks: false, items }]);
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

const node = (page: Page, id: string) => page.locator(`.tab-canvas [data-node-id="${id}"]`).first();
const own = (page: Page, id: string) => node(page, id).locator(':scope > [data-tick-box]');

// 1024 px (fix round 1, review M4): Small tiles are 40 px there, too small for both badges and a 24 px handle.
const RUNS: { width: number; theme: 'dark' | 'light' }[] = [
  { width: 1920, theme: 'dark' }, { width: 1920, theme: 'light' }, { width: 1280, theme: 'dark' }, { width: 1024, theme: 'dark' }, { width: 720, theme: 'dark' }
];

for (const { width, theme } of RUNS) {
  test(`${width} px, ${theme}: every tick box sits inside its item's top-left corner, whole, clickable and clear of every handle`, async ({ page, context }) => {
    test.setTimeout(120_000);
    await page.addInitScript((t) => localStorage.setItem('hops_theme', t), theme);
    // Tall enough to show the whole tab without scrolling, with the floating edit toolbar below its last row (the
    // screenshot has no stuck bar over it; at 720 px the tab is about 2,500 px tall).
    await page.setViewportSize({ width, height: 3000 });
    const f = await importAll(page, context);
    const errors: string[] = [];
    page.on('pageerror', (e) => errors.push(e.message));
    await page.goto(f.path);
    await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
    await page.locator('[aria-label="Enter edit mode"]').click();
    await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
    // Open the inner folder in place (its tick box is then a badge inside its parent's body, which clips).
    await node(page, f.id('fi')).locator('.folder-collapsed-tile').click();
    await expect(page.locator(`.tab-canvas [data-open-in-place="${f.id('fi')}"]`)).toBeVisible();
    await flourishesDone(page);
    // Tick a few with the mouse: then every tick box shows. Not the folders fo and fi that hold fi-a: a ticked folder's
    // items show no tick box of their own (Task 130 part B), and every badge here is measured, the nested ones too.
    await node(page, f.id('d-small')).hover();
    for (const k of ['d-small', 'n-medium', 'L-pinned', 'tape', 'fm', 'fi-a']) {
      // fi-a sits in a folder open in place on tiny cells (1024 px): its badge can lie under that folder's own inner
      // bottom grip, which passes a click through to what is under it (ResizeHandles beneath()); Playwright's
      // actionability check doesn't know that, so it is clicked through.
      await own(page, f.id(k)).click(k === 'fi-a' ? { force: true } : undefined);
      await expect(own(page, f.id(k))).toHaveAttribute('aria-checked', 'true');
    }
    await page.mouse.move(1, 1);
    await flourishesDone(page);

    const m = await page.evaluate(({ INSET_SRC, SPOT_SRC, TEXT_SRC }) => {
      const inset = new Function(`return ${INSET_SRC}`)() as (w: number, h: number) => number;
      type Line = { left: number; top: number; right: number; bottom: number };
      type Spot = (w: number, h: number, icon: { left: number; top: number } | null, handle: { left: number; bottom: number }, text: Line[], mayShrink: boolean) => { left: number; top: number; size: number };
      const spotOf = new Function(`return ${SPOT_SRC}`)() as Spot;
      const textOf = new Function(`return ${TEXT_SRC}`)() as (h: HTMLElement) => Line[];
      const outside: string[] = [];
      const meets = (a: DOMRect, b: DOMRect) => Math.min(a.right, b.right) - Math.max(a.left, b.left) > 0.5 && Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top) > 0.5;
      const items = [...document.querySelectorAll('.tab-canvas [data-node-id]')].filter((h) => h.querySelector(':scope > [data-tick-box]'));
      const spots: string[] = [];
      const hidden: string[] = [];
      const handles: string[] = [];
      const pins: string[] = [];
      const badges: { id: string; r: DOMRect }[] = [];
      const moved: string[] = [];
      const edge: string[] = [];
      for (const h of items) {
        const id = h.getAttribute('data-node-id')!.replace(/^[^-]+-/, '');
        const t = h.querySelector(':scope > [data-tick-box]') as HTMLElement;
        const r = t.getBoundingClientRect();
        const hr = h.getBoundingClientRect();
        badges.push({ id, r });
        // Inside its item: its box within the item's box (an item under 26 px across or down can't hold a 24 px badge,
        // and one moved below the badge of the folder it is in may reach past it: both only on tiny folder cells).
        const tiny = hr.width < 26 || hr.height < 26;
        const underOuter = !!h.parentElement?.closest('[data-node-id]')?.querySelector(':scope > [data-tick-box]') && r.top - hr.top > 5;
        if (!tiny && !underOuter && (r.left < hr.left - 0.01 || r.top < hr.top - 0.01 || r.right > hr.right + 0.01 || r.bottom > hr.bottom + 0.01)) {
          outside.push(`${id}: (${(r.left - hr.left).toFixed(1)}, ${(r.top - hr.top).toFixed(1)}) on a ${hr.width.toFixed(0)}x${hr.height.toFixed(0)} item`);
        }
        // The same spot from its corner (the inset from the item's layout size), or over its icon's corner (a tile with
        // an icon, a minimised folder), unless something lies there.
        const W = (h as HTMLElement).offsetWidth, H = (h as HTMLElement).offsetHeight;
        const i = inset(W, H);
        const face = h.querySelector(':scope > [data-item-face], :scope > * > [data-item-face]');
        const ic = face?.querySelector('.tc-icon');
        const ib = ic && ic.closest('[data-node-id]') === h ? ic.getBoundingClientRect() : null;
        const eh = h.querySelector(':scope > [data-edit-handle]')?.getBoundingClientRect();
        // Its text, and its size class (a Small, Small+ or Medium item's badge may be drawn smaller, clear of its text).
        const tc = face?.querySelector('.tc');
        const mayShrink = !!tc && tc.closest('[data-node-id]') === h && (tc.classList.contains('small') || tc.classList.contains('smallplus') || tc.classList.contains('medium'));
        const want = spotOf(W, H, ib ? { left: ib.left - hr.left, top: ib.top - hr.top } : null, eh ? { left: eh.left - hr.left, bottom: eh.bottom - hr.top } : { left: W, bottom: 0 }, textOf(h as HTMLElement), mayShrink);
        // Its size: 24 px, unless the rule draws it smaller.
        if (Math.abs(r.width - want.size) > 0.5 || Math.abs(r.height - want.size) > 0.5) spots.push(`${id}: ${r.width}x${r.height}, not ${want.size} px`);
        const dx = r.left - hr.left, dy = r.top - hr.top;
        const exact = Math.abs(dx - want.left) <= 0.6 && Math.abs(dy - want.top) <= 0.6;
        const un = new DOMRect(hr.left + want.left, hr.top + want.top, want.size, want.size);
        let atEdge = false;
        // …a neighbour's resize grip (it moves aside so the grip stays whole)…
        for (const sib of h.parentElement?.children ?? []) if (sib !== h) for (const g of sib.querySelectorAll('.rh')) if (g.getBoundingClientRect().width > 0 && meets(un, g.getBoundingClientRect())) atEdge = true;
        // …or the badge of the folder it is in (open in place on small cells): it goes below that one.
        const outer = h.parentElement?.closest('[data-node-id]')?.querySelector(':scope > [data-tick-box]');
        if (outer && meets(un, outer.getBoundingClientRect())) atEdge = true;
        if (atEdge) edge.push(id);
        if (!exact) {
          if (!atEdge) console.log(`moved with nothing there: ${id} (${dx.toFixed(2)}, ${dy.toFixed(2)}), its spot (${want.left}, ${want.top})`);
          moved.push(id);
          if (dx < want.left - 0.6 || dy < want.top - 0.6) spots.push(`${id}: (${dx.toFixed(1)}, ${dy.toFixed(1)}) further out than its spot (${want.left}, ${want.top})`);
        }
        // Whole and on top: the badge is what lies at its centre and 8 px round it (a third of a smaller one).
        const cx = r.left + r.width / 2, cy = r.top + r.height / 2, d = Math.min(8, r.width / 3);
        for (const [px, py] of [[cx, cy], [cx - d, cy], [cx + d, cy], [cx, cy - d], [cx, cy + d]]) {
          let at = document.elementFromPoint(px, py);
          // The folder it is in has its own inner resize grips over the edge of its own items, by design: a click on
          // the grip there passes through to what is under it (ResizeHandles beneath()), so under the grip the badge
          // must be next; the grip stays whole (review I2).
          if (at?.matches('.rh.inner') && at.parentElement?.closest('[data-node-id]')?.contains(h)) {
            const grip = at;
            at = document.elementsFromPoint(px, py).find((e) => !grip.contains(e)) ?? null;
          }
          if (!at || !(at === t || t.contains(at))) {
            hidden.push(`${id} at (${(px - hr.left).toFixed(0)}, ${(py - hr.top).toFixed(0)}): ${at ? `${at.tagName.toLowerCase()}.${String(at.getAttribute('class') ?? '').split(' ')[0]} of ${at.closest('[data-node-id]')?.getAttribute('data-node-id')?.replace(/^[^-]+-/, '')}` : 'nothing'}`);
            break;
          }
        }
        // Its pin (a Pinned note): clear of it.
        for (const part of h.querySelectorAll('.note-pin > :not(.pin-shadow)')) {
          const q = part.getBoundingClientRect();
          if (meets(r, q)) pins.push(`${id}: over its pin by ${(r.right - q.left).toFixed(1)} x ${(r.bottom - q.top).toFixed(1)} px`);
        }
      }
      // No badge over any edit handle (its own item's or a neighbour's; shown or not: the handles' boxes), nor over
      // another badge.
      const eh = [...document.querySelectorAll('.tab-canvas [data-edit-handle]')].map((e) => ({ id: e.closest('[data-node-id]')?.getAttribute('data-node-id')?.replace(/^[^-]+-/, ''), r: e.getBoundingClientRect(), w: e.getBoundingClientRect().width, host: e.closest('[data-node-id]')!.getBoundingClientRect().width }));
      // The one named exception (review I1): an item under 50 px across or down has no room for its own badge, a
      // 24 px handle and the next tile's badge; its handle keeps its size from before and a badge may lie over a few
      // px of it (the item's menu has Edit…). Only handles of items 50 px and up are held to "never meet".
      const roomy = (id: string | undefined) => {
        const h = [...document.querySelectorAll('.tab-canvas [data-node-id]')].find((n) => n.getAttribute('data-node-id')?.endsWith(`-${id}`));
        const r = h?.getBoundingClientRect();
        return !!r && r.width >= 50 && r.height >= 50;
      };
      const tight = eh.filter((e) => e.w > 0 && !roomy(e.id)).map((e) => e.id);
      for (const b of badges) {
        for (const e of eh) if (e.w > 0 && roomy(e.id) && meets(b.r, e.r)) handles.push(`${b.id}'s tick box over ${e.id}'s edit handle (${e.w.toFixed(1)} px, on a ${e.host.toFixed(1)} px item)`);
        for (const o of badges) if (o !== b && o.id < b.id && meets(b.r, o.r)) handles.push(`${b.id}'s and ${o.id}'s tick boxes`);
      }
      const small = eh.filter((e) => e.w > 0 && e.w < 24).map((e) => `${e.id}: ${e.w.toFixed(1)}`);
      // Every neighbour's resize grip stays whole: it is what lies at its centre (review I2).
      const grips: string[] = [];
      for (const g of document.querySelectorAll('.tab-canvas .rh')) {
        const q = g.getBoundingClientRect();
        if (q.width <= 0) continue;
        const at = document.elementFromPoint(q.left + q.width / 2, q.top + q.height / 2);
        if (at !== g && !g.contains(at)) grips.push(`${g.getAttribute('data-resize') ?? g.className} of ${g.closest('[data-node-id]')?.getAttribute('data-node-id')?.replace(/^[^-]+-/, '')}: under ${at?.closest('[data-node-id]')?.getAttribute('data-node-id')?.replace(/^[^-]+-/, '')}'s ${at?.tagName.toLowerCase()}`);
      }
      // Task 134 part C (owner 2026-11-22: folder names make room): no tick box over any folder's name or icon, on
      // a folder open on the tab (its bar, or its tab). Tiles and minimised folders are checked in
      // tick-covers-no-text.spec.ts (Task 5.A8c: their badge lies over their icon's corner). Folders open in place
      // (their bar room is part of the folder-size geometry, reported) are not checked here.
      const folderText: string[] = [];
      const ticks = badges.map((b) => b.r);
      for (const fo of document.querySelectorAll('.tab-canvas .folder.open[data-node-id]')) {
        if (fo.matches('.inplace') || fo.parentElement?.closest('[data-node-id]')) continue;
        const bar = fo.querySelector(':scope > .folder-header');
        if (!bar) continue;
        const rects: DOMRect[] = [];
        for (const t of bar.querySelectorAll('.title-text, .tab-name')) {
          const walker = document.createTreeWalker(t, NodeFilter.SHOW_TEXT);
          for (let n = walker.nextNode(); n; n = walker.nextNode()) {
            const range = document.createRange();
            range.selectNodeContents(n);
            rects.push(...[...range.getClientRects()].filter((q) => q.width > 0));
          }
        }
        for (const ic of bar.querySelectorAll('.icon-slot img, .icon-slot svg')) {
          const q = ic.getBoundingClientRect();
          if (q.width > 0) rects.push(q);
        }
        const id = fo.getAttribute('data-node-id')!.replace(/^[^-]+-/, '');
        for (const q of rects) for (const t of ticks) if (meets(t, q)) folderText.push(`${id}: a tick box over its name or icon at (${q.left.toFixed(0)}, ${q.top.toFixed(0)})`);
      }
      return { n: items.length, moved: moved.sort(), edge: edge.sort(), spots, outside, hidden, handles, pins, small: small.filter((x) => roomy(x.split(':')[0])), grips, tight, folderText };
    }, { INSET_SRC, SPOT_SRC, TEXT_SRC });
    expect(m.n, 'tick boxes measured').toBeGreaterThan(40);
    expect.soft(m.spots, 'a tick box not at the one spot').toEqual([]);
    expect.soft(m.outside, 'a tick box reaching past its item').toEqual([]);
    expect.soft(m.folderText, 'a tick box over a folder\'s name or icon').toEqual([]);
    expect.soft(m.hidden, 'a tick box clipped or covered').toEqual([]);
    expect.soft(m.handles, 'a tick box over an edit handle or another tick box').toEqual([]);
    expect.soft(m.pins, 'a tick box over a pin').toEqual([]);
    expect.soft(m.grips, 'a resize grip covered').toEqual([]);
    // Small tiles at 1024 px are 40 px: the named exception is really exercised there, and nowhere at 1280 and up.
    if (width === 1024) expect(m.tight.length, 'items under 50 px at 1024').toBeGreaterThan(0);
    if (width >= 1280) expect(m.tight, 'no item under 50 px at 1280 and up').toEqual([]);
    // Every item 50 px and up has a full 24 px edit handle.
    expect.soft(m.small, 'an edit handle under 24 px on an item 50 px and up').toEqual([]);
    // Exactly the badges with a neighbour's grip (or the folder's own badge) at their spot moved further in; no other.
    expect(m.moved, 'the badges moved in are exactly those with something at their spot').toEqual(m.edge);

    // The keyboard focus ring shows on a badge.
    await own(page, f.id('n-small')).focus();
    await page.keyboard.press('Shift+Tab');
    await page.keyboard.press('Tab');
    const ring = await own(page, f.id('n-small')).evaluate((e) => {
      const cs = getComputedStyle(e);
      return { focused: e.matches(':focus-visible'), style: cs.outlineStyle, width: cs.outlineWidth, opacity: cs.opacity };
    });
    expect(ring).toEqual({ focused: true, style: 'solid', width: '2px', opacity: '1' });
    await own(page, f.id('n-small')).blur();
    await page.mouse.move(1, 1);
    expect(errors).toEqual([]);
    await page.screenshot({ path: test.info().outputPath(`ticks-${width}-${theme}.png`), fullPage: true });
    // (After the screenshot: opening a menu on an unticked item selects just it.)
    if (width === 1024) {
      // Its full-size way to edit (the named exception): a 40 px Small tile's menu has Edit….
      await node(page, f.id('n-small')).click({ button: 'right', position: { x: 20, y: 30 } });
      await expect(page.getByRole('menu').getByRole('menuitem', { name: /^Edit/ })).toBeVisible();
      await page.keyboard.press('Escape');
    }
  });
}
