import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, flourishesDone, seedDashboard } from '../helpers';
import type { Item as WireItem, Folder } from '../../../frontend/src/lib/generated/wire';

// Task 5.A8c, W7 (owner, 2026-12-22: "a", final): in edit mode a tile's tick box is an overlay over the top-left corner
// of the tile's icon, so it covers no text (R9: "Text is never covered by a tick box"), for every tile size (Small,
// Small+, Medium, Medium+, Large), on a tab and inside a folder, and a minimised folder (drawn as a tile, its preview its
// icon) likewise. View mode stays exactly as it was: switching modes moves no name, icon or description (R9).
//
// Measured: every visible text box of the item (its name, its description) against its tick box's box, with every tick
// box shown (one item ticked). Screenshots (no-text-*.png) go to the test's folder under test-results.
//
// Task 5.B1b part 0 (controller, 2026-12-22: "R9 is firm: fix, don't accept"): a Small or Small+ tile (or minimised
// folder) whose name takes two lines has too little room under its name for the 24 px badge, and a tile with No icon has
// its text in the corner. There a smaller tick box (down to 12 px, the edit handle's smallest) lies where it covers no
// text, and it is still a 24 x 24 px click target inside its item (Folder's bar-fix pattern). The second test below.
// Medium likewise (owner, 2026-12-22: "yes to all three"); sizes above Medium always keep 24 px.
//
// Notes aren't measured here: their tick box may lie over their heading in edit mode, by the owner's ruling (2026-12-22,
// "yes to all three"), because a note full of text has no free place.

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

/**
 * Wait until every finite animation or transition on the tab has ended: the hovered tile's lift (translateY, 0.2 s)
 * runs back after the pointer leaves, and a box measured mid-way is a px off. Endless ones (a status dot's pulse) aren't
 * waited for.
 */
const transitionsDone = (page: Page) => page.evaluate(() => Promise.all(document.getAnimations()
  .filter((a) => a.playState === 'running' && Number.isFinite(Number(a.effect?.getComputedTiming().endTime)))
  .map((a) => a.finished.catch(() => null))));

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
  await transitionsDone(page);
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

/**
 * Every item's tick box, edit handle and centre as drawn, from its outer top-left (px): the badge's box, the box its
 * click lands in (its ::before when it is drawn under 24 px, else itself), what is drawn at a point inside that target
 * but outside the badge, and whether it shows.
 */
const measureTicks = (page: Page, ids: string[]) => page.evaluate((ids) => Object.fromEntries(ids.map((id) => {
  const h = document.querySelector<HTMLElement>(`.tab-canvas [data-node-id="${id}"]`);
  const t = h?.querySelector<HTMLElement>(':scope > [data-tick-box]');
  if (!h || !t) return [id, null];
  // In the window, so a press can be tried (elementFromPoint sees only what is in it); clear of the sticky bars.
  h.scrollIntoView({ block: 'center', inline: 'nearest', behavior: 'instant' });
  const hb = h.getBoundingClientRect(), r = t.getBoundingClientRect();
  const rel = (q: { left: number; top: number; right: number; bottom: number }) => [q.left - hb.left, q.top - hb.top, q.right - hb.left, q.bottom - hb.top];
  const b = getComputedStyle(t, '::before');
  const hit = b.content !== 'none' && b.content !== 'normal' && b.display !== 'none'
    ? (() => {
      const bl = r.left + t.clientLeft + parseFloat(b.left), bt = r.top + t.clientTop + parseFloat(b.top);
      return { left: bl, top: bt, right: bl + parseFloat(b.width), bottom: bt + parseFloat(b.height) };
    })()
    : r;
  // A point inside the target but outside the badge (or the badge's centre when they are one): what is there?
  const pts: [number, number][] = [[hit.left + 1, hit.top + 1], [hit.right - 1, hit.bottom - 1], [hit.left + 1, hit.bottom - 1], [hit.right - 1, hit.top + 1]];
  const out = pts.find(([x, y]) => x < r.left || x > r.right || y < r.top || y > r.bottom) ?? [r.left + r.width / 2, r.top + r.height / 2];
  const at = document.elementFromPoint(out[0], out[1]);
  const eh = h.querySelector<HTMLElement>(':scope > [data-edit-handle]')?.getBoundingClientRect();
  const middleTicks = document.elementFromPoint(hb.left + hb.width / 2, hb.top + hb.height / 2)?.closest('[data-tick-box]') === t;
  return [id, {
    middleTicks,
    box: rel(r), hit: rel(hit), item: [hb.width, hb.height], shown: getComputedStyle(t).opacity === '1',
    hitReaches: !!at?.closest('[data-tick-box]') && at.closest('[data-tick-box]') === t, handle: eh && eh.width > 0 ? rel(eh) : null
  }];
})), ids);

async function seedSmall(page: Page, context: BrowserContext) {
  const p = `tns${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const link = (key: string, size: WireItem['size'], name: string, extra: Partial<WireItem> = {}): WireItem => ({
    id: id(key), kind: 'link', name, icon: 'mdi:home-assistant', size,
    link: { url: `https://${key}.example.lan/`, openMode: 'newtab', statusCheck: false }, ...extra
  });
  // Names that take two lines on a Small or Small+ tile; with a status dot; a description; No icon (one, two and three
  // lines). Then the same at Medium and up, where a 24 px badge has room (it keeps its full size there).
  const rows: [string, string, Partial<WireItem>][] = [
    ['pi', 'Pi-hole admin', {}],
    ['ha', 'Home Assistant', { description: 'Lights and heating' }],
    ['dot', 'Pi-hole admin', { link: { url: 'https://dot.example.lan/', openMode: 'newtab', statusCheck: true } }],
    ['t1', 'NAS', { icon: 'none' }],
    ['t2', 'Pi-hole admin', { icon: 'none' }],
    ['t3', 'Text only tile', { icon: 'none' }]
  ];
  const items: WireItem[] = [];
  rows.forEach(([k, name, extra], r) => {
    let x = 0;
    for (const [s, n] of SIZES) {
      items.push({ ...link(`${k}-${s}`, s, name, extra), placement: { x, y: r * 8 } });
      x += n;
    }
  });
  const part = (open: boolean, contentSize: Folder['contentSize'], kids: WireItem[]): Folder =>
    ({ open, shape: 'rounded', showTitle: true, stopsStatusChecks: false, contentSize, items: kids });
  // Folders open on the tab with Small, Small+ and Medium tiles inside; minimised folders of those sizes with a two-line name.
  (['small', 'smallplus', 'medium'] as const).forEach((cs, k) => items.push({
    id: id(`fo-${cs}`), kind: 'folder', name: `Servers ${cs}`, size: 'medium', placement: { x: k * 16, y: 48, w: 16, h: 16 },
    folder: part(true, cs, [link(`f-${cs}-pi`, cs, 'Pi-hole admin'), link(`f-${cs}-t1`, cs, 'NAS', { icon: 'none' }), link(`f-${cs}-t2`, cs, 'Pi-hole admin', { icon: 'none' })])
  }));
  (['small', 'smallplus', 'medium'] as const).forEach((s, k) => items.push({
    id: id(`fm-${s}`), kind: 'folder', name: 'Pi-hole admin', size: s, placement: { x: k * 12, y: 64, w: 12, h: 12 },
    folder: part(false, 'medium', [link(`fm-${s}-a`, 'medium', 'Inner')])
  }));
  const d = await seedDashboard(page, context, `small ticks ${p}`, `/${p}`, [{ id: id('tab'), name: 'Main', stopsStatusChecks: false, items }]);
  made.push(d.id);
  const keys = [
    ...rows.flatMap(([k]) => SIZES.map(([s]) => `${k}-${s}`)),
    ...(['small', 'smallplus', 'medium'] as const).flatMap((cs) => [`f-${cs}-pi`, `f-${cs}-t1`, `f-${cs}-t2`]),
    'fm-small', 'fm-smallplus', 'fm-medium'
  ];
  return { path: d.path, id, keys };
}

for (const width of [1920, 1366, 1280, 1024, 720]) {
  test(`${width} px: a Small, Small+ or Medium tile's tick box is drawn smaller where 24 px would cover its text, covers none, and is still a 24 px target; nothing moves`, async ({ page, context }) => {
    test.setTimeout(90_000);
    await page.setViewportSize({ width, height: 1600 });
    const f = await seedSmall(page, context);
    const errors: string[] = [];
    page.on('pageerror', (e) => errors.push(e.message));
    await page.goto(f.path);
    await expect(page.locator(`[data-node-id="${f.id('t3-large')}"]`)).toBeVisible();
    await flourishesDone(page);
    await page.mouse.move(1, 1);
    const view = await measureText(page);
    await page.screenshot({ path: test.info().outputPath(`no-text-small-view-${width}.png`), fullPage: true });

    await page.locator('[aria-label="Enter edit mode"]').click();
    await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
    await flourishesDone(page);
    await page.locator(`[data-node-id="${f.id('pi-large')}"]`).hover({ position: { x: 30, y: 30 } });
    await page.locator(`[data-node-id="${f.id('pi-large')}"] > [data-tick-box]`).click();
    await page.mouse.move(1, 1);
    await flourishesDone(page);
    await transitionsDone(page);
    const edit = await measureText(page);
    const ticks = await measureTicks(page, f.keys.map(f.id));
    await page.screenshot({ path: test.info().outputPath(`no-text-small-edit-${width}.png`), fullPage: true });

    const covered: string[] = [], size: string[] = [], outside: string[] = [], target: string[] = [], moved: string[] = [], noRoom: string[] = [];
    for (const k of f.keys) {
      const id = f.id(k);
      const t = ticks[id];
      expect(t, `${k}: a tick box`).not.toBeNull();
      expect(t!.shown, `${k}: its tick box shows`).toBe(true);
      const [l, top, r, b] = t!.box;
      const [w, h] = t!.item;
      const side = r - l;
      // Small, Small+ or Medium: a tile on the tab (`pi-small`), in a folder of that size (`f-small-pi`), a minimised folder.
      const small = /-(small(plus)?|medium)$|^f-(small(plus)?|medium)-/.test(k);
      // Drawn 24 px, or on a Small, Small+ or Medium item from 12 px up (HANDLE_TINY_PX), and square.
      if (Math.abs(side - (b - top)) > 0.5 || side > 24.5 || side < (small ? 11.5 : 23.5)) size.push(`${k}: ${side.toFixed(1)} x ${(b - top).toFixed(1)} px`);
      if (l < 0.5 || top < 0.5 || r > w - 0.5 || b > h - 0.5) outside.push(`${k}: its badge (${l.toFixed(1)}, ${top.toFixed(1)}) on a ${w.toFixed(0)} px item`);
      const under = edit[id].text.filter((q) => Math.min(r, q[2]) - Math.max(l, q[0]) > 0.5 && Math.min(b, q[3]) - Math.max(top, q[1]) > 0.5);
      if (under.length) {
        const line = `${k} at ${w.toFixed(0)} px: text at ${under.map((q) => `(${q.map((v) => v.toFixed(0)).join(', ')})`).join(', ')} under its ${side.toFixed(0)} px tick box at (${l.toFixed(0)}, ${top.toFixed(0)})`;
        // Covered text fails wherever the item has room anywhere for its smallest badge clear of its text; where it has
        // none at all, no place could help: said in the output (and in the task's hand-back), never passed over quietly.
        if (roomFor(w, h, small ? 12 : 24, edit[id].text, t!.handle)) covered.push(line);
        else noRoom.push(`${line}: no ${small ? 12 : 24} px place in it is clear of its text`);
      }
      // Its click target: 24 x 24 px, inside the item, clear of its edit handle, and a press there reaches the tick box.
      const [hl, ht, hr, hb] = t!.hit;
      if (Math.abs(hr - hl - 24) > 0.5 || Math.abs(hb - ht - 24) > 0.5) target.push(`${k}: its target is ${(hr - hl).toFixed(1)} x ${(hb - ht).toFixed(1)} px`);
      if (hl < -0.5 || ht < -0.5 || hr > w + 0.5 || hb > h + 0.5) target.push(`${k}: its target reaches past its item (${hl.toFixed(1)}, ${ht.toFixed(1)}, ${hr.toFixed(1)}, ${hb.toFixed(1)}) on ${w.toFixed(0)} px`);
      const e = t!.handle;
      if (e && w >= 50 && Math.min(hr, e[2]) - Math.max(hl, e[0]) > 0.5 && Math.min(hb, e[3]) - Math.max(ht, e[1]) > 0.5) target.push(`${k}: its target meets its edit handle`);
      // The middle of the item is the item's: a click there opens a folder or selects a tile (an item under about 50 px
      // has no room for that). Asked of the browser, which gives a click to what starts up to a px after it.
      if (Math.min(w, h) >= 49.9 && t!.middleTicks) target.push(`${k}: a click in the middle of its ${w.toFixed(1)} px item reaches its tick box`);
      if (!t!.hitReaches) target.push(`${k}: a press inside its target doesn't reach the tick box`);
      const v = JSON.stringify(view[id].text.map((q) => q.map((n) => Math.round(n)))), ed = JSON.stringify(edit[id].text.map((q) => q.map((n) => Math.round(n))));
      if (v !== ed) moved.push(`${k}: its text was at ${v} in view mode and ${ed} in edit mode`);
      if (JSON.stringify(view[id].icon?.map(Math.round)) !== JSON.stringify(edit[id].icon?.map(Math.round))) moved.push(`${k}: its icon moved from ${JSON.stringify(view[id].icon?.map(Math.round))} to ${JSON.stringify(edit[id].icon?.map(Math.round))}`);
    }
    for (const n of noRoom) test.info().annotations.push({ type: 'no room for a tick box clear of text', description: n });
    if (noRoom.length) console.log(`[tick-covers-no-text] ${width} px: ${noRoom.length} item(s) with no room anywhere for a tick box clear of their text:\n  ${noRoom.join('\n  ')}`);
    expect({ covered, size, outside, target, moved }, 'text under a tick box where there was room for one clear of it; a badge of the wrong size or past its item; a target not 24 px, past its item, on its handle or not reaching it; something that moved')
      .toEqual({ covered: [], size: [], outside: [], target: [], moved: [] });
    expect(errors).toEqual([]);
  });
}

/**
 * Is there a square of side `s` anywhere in a w x h item, 1 px in from its edges, off its centre (a click there must
 * reach the item) and off its edit handle, that lies over none of `text`? Searched every half px, so the tick box's
 * own rule (three places) is held to every place there is.
 */
function roomFor(w: number, h: number, s: number, text: number[][], handle: number[] | null): boolean {
  const over = (a: number[], q: number[]) => Math.min(a[2], q[2]) - Math.max(a[0], q[0]) > 0.5 && Math.min(a[3], q[3]) - Math.max(a[1], q[1]) > 0.5;
  for (let y = 1; y + s <= h - 1; y += 0.5) for (let x = 1; x + s <= w - 1; x += 0.5) {
    const a = [x, y, x + s, y + s];
    if (x < w / 2 && w / 2 < x + s && y < h / 2 && h / 2 < y + s) continue;
    if (handle && over(a, handle)) continue;
    if (!text.some((q) => over(a, q))) return true;
  }
  return false;
}
