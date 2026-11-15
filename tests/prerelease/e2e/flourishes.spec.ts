import { test, expect, type Page, type BrowserContext, type Locator } from './fixtures';
import { getCsrfToken } from '../helpers';
import { recordWaapi, waapi, clearWaapi, waapiSettled, drawn, ran, parseTransform, reachedEnd, type WaapiRecord } from '../waapi';

// Visual flourishes, in a REAL
// browser. For each one we check three things:
// - it really runs: we record it through the Web Animations API (its declared timing and keyframes,
//   and that it ran to its end on the document timeline) and measure how long it ran and how far it
//   travels or scales. Never by sampling frames: under load a frame sampler is starved and misses most
//   of what was drawn (see ../waapi.ts);
// - it plays nothing under Off, or under On with reduced motion;
// - the saved result is identical with and without animations.
// The flourishes:
//   1. a folder opens or minimises;
//   2. drill in and up;
//   3. a page change;
//   4. delete (and undo of a delete);
//   5. the edit glide (undo and redo included);
//   6. the Save tick (on success only);
//   7. a new tile pops in;
//   8. Duplicate: a cell splitting (batch T);
//   9. the status dot pulses on a change (never on first load), in view mode too.

let seq = 0;
const made: string[] = [];
type Child = Record<string, unknown>;
type AnyNode = { id: string; kind: string; content?: { children: AnyNode[] } };

// Every tile's status check is Off unless it says otherwise (written out, though a tile with no
// setting is Off too). Only Stat has a dot, so the status flourish
// measured below is Stat's alone.
const kid = (id: string, name: string, extra: Child = {}): Child => ({
  id, kind: 'tile', type: 'link', name, url: `https://${name.toLowerCase()}.example.lan/`, icon: 'mdi:lan',
  openMode: 'newtab', size: 'medium', order: 0, statusCheck: { enabled: false }, ...extra
});
const tile = (id: string, name: string, x: number, y: number, extra: Child = {}): Child =>
  kid(id, name, { placement: { x, y, w: 2, h: 2 }, ...extra });

/**
 * Tiles Tee, You, Vee and Stat (status checked) in a row. Below them: a minimised folder "Mini"
 * holding a sub-folder "Sub" (with K1) and K2, and an open folder "Pages" with 24 tiles (several pages).
 */
async function importDash(page: Page, context: BrowserContext) {
  const p = `m6f${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const dash = {
    id: id('dash'), name: `flourish ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: {
      statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null,
      editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null
    },
    tabs: [{ id: id('tab'), name: 'Main', order: 0, root: { columns: 24, children: [
      tile(id('t'), 'Tee', 0, 0), tile(id('u'), 'You', 3, 0), tile(id('v'), 'Vee', 6, 0),
      tile(id('s'), 'Stat', 9, 0, { statusCheck: { type: 'http', enabled: true, interval: 60 } }),
      {
        id: id('c'), kind: 'folder', name: 'Mini', display: 'collapsed', shape: 'rounded', size: 'medium', contentSize: 'medium',
        placement: { x: 0, y: 4, w: 8, h: 8 }, content: { children: [
          { id: id('sub'), kind: 'folder', name: 'Sub', display: 'collapsed', shape: 'rounded', size: 'medium', contentSize: 'medium',
            content: { children: [kid(id('k1'), 'K1')] } },
          kid(id('k2'), 'K2')
        ] }
      },
      {
        id: id('pg'), kind: 'folder', name: 'Pages', display: 'expanded', shape: 'rounded', size: 'medium', contentSize: 'medium',
        placement: { x: 10, y: 4, w: 8, h: 8 },
        content: { children: Array.from({ length: 24 }, (_, i) => kid(id(`p${i}`), `P${i}`)) }
      }
    ] } }]
  };
  const doc = {
    format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard',
    config: { layoutVersion: 2, dashboards: [dash] }
  };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'm6f.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  made.push(id('dash'));
  return { path: `/${p}`, id, prefix: p, dashId: id('dash') };
}
type Dash = Awaited<ReturnType<typeof importDash>>;

type Mode = 'on' | 'off' | 'always';
async function setAnimations(page: Page, context: BrowserContext, mode: Mode) {
  const r = await page.request.put('/api/settings/display.animations', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    data: { value: mode }
  });
  expect(r.status(), await r.text()).toBe(200);
}

test.afterEach(async ({ page, context }) => {
  await setAnimations(page, context, 'on'); // the default, for every other spec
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

/** Every animation the page starts (recordWaapi), and when a drag begins (the shared cancel runs then). */
async function record(page: Page) {
  await recordWaapi(page);
  await page.addInitScript(() => {
    new MutationObserver(() => {
      const w = window as unknown as { __dragAt?: number };
      // On the document timeline, the clock the animations run on (recordWaapi's times).
      if (document.body.classList.contains('hops-dragging') && w.__dragAt === undefined) w.__dragAt = Number(document.timeline.currentTime ?? 0);
    }).observe(document, { attributes: true, subtree: true, attributeFilter: ['class'] });
  });
}
/** The flourishes recorded so far (every animation on a data-flourish element or a delete's copy), once they have all ended. */
async function samples(page: Page): Promise<WaapiRecord[]> {
  await waapiSettled(page);
  return (await waapi(page)).filter((r) => r.what !== 'other');
}
const clear = async (page: Page) => {
  await clearWaapi(page);
  await page.evaluate(() => { delete (window as unknown as { __dragAt?: number }).__dragAt; });
};

/**
 * One flourish kind, measured from its animations: how many played, whether each reached its declared end (reachedEnd),
 * how long the longest ran on the document timeline (ms), its programmed duration, the furthest its
 * centre travels in its keyframes, the largest size change against where it starts or ends (a
 * ratio), and the opacity range.
 */
function stats(all: WaapiRecord[], kind: string, id?: string) {
  const s = all.filter((x) => x.what === kind && (id === undefined || x.id === id));
  if (s.length === 0) return { n: 0, finished: false, ms: 0, dur: 0, travel: 0, scale: 0, minOp: 1, maxOp: 0 };
  const d = s.map((x) => drawn(x));
  return {
    n: s.length,
    finished: s.every(reachedEnd),
    ms: Math.max(...s.map(ran)),
    dur: Math.max(...s.map((x) => x.duration)),
    travel: Math.max(...d.map((x) => x.travel)),
    scale: Math.max(...d.map((x) => x.scale)),
    minOp: Math.min(...d.map((x) => x.minOp)),
    maxOp: Math.max(...d.map((x) => x.maxOp))
  };
}

const node = (page: Page, id: string) => page.locator(`.tab-canvas [data-node-id="${id}"]`).first();
const box = async (l: Locator) => {
  const b = await l.boundingBox();
  if (!b) throw new Error('no box');
  return b;
};
// Long enough for any flourish to end (they run 1.5–2 s since 2026-11-08).
const settle = (page: Page, ms = 2300) => page.waitForTimeout(ms);

async function enterEdit(page: Page) {
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
}
async function open(page: Page, f: Dash) {
  const errors: string[] = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.goto(f.path);
  await expect(node(page, f.id('t'))).toBeVisible();
  return errors;
}

/** Grab `l` at its centre and travel in small steps to (x1, y1), then drop. */
async function dragTo(page: Page, l: Locator, x1: number, y1: number) {
  const s = await box(l);
  const x0 = s.x + s.width / 2, y0 = s.y + s.height / 2;
  await page.mouse.move(x0, y0);
  await page.mouse.down();
  for (let i = 1; i <= 20; i++) {
    await page.mouse.move(x0 + ((x1 - x0) * i) / 20, y0 + ((y1 - y0) * i) / 20);
    await page.waitForTimeout(16);
  }
  await page.waitForTimeout(150);
  await page.mouse.up();
}

// ---- the flows (each one plays one or more flourishes) ----

/**
 * 1 + 2 + 3 in view mode: open Mini, open Sub in place inside it (3.2: folders open in place, no drilling)
 * and close it again, minimise Mini; Pages next and previous.
 */
async function viewFlows(page: Page, f: Dash) {
  await node(page, f.id('c')).locator('.folder-collapsed-tile').click();
  await expect(page.locator(`[data-folder-minimise="${f.id('c')}"]`)).toBeVisible();
  await settle(page);
  await node(page, f.id('sub')).locator('.folder-collapsed-tile').click();
  await expect(page.locator(`[data-open-in-place="${f.id('sub')}"]`)).toBeVisible();
  await settle(page);
  await page.getByRole('button', { name: 'Minimise Sub', exact: true }).click();
  await expect(node(page, f.id('sub'))).toBeVisible();
  await settle(page);
  await page.locator(`[data-folder-minimise="${f.id('c')}"]`).click();
  await expect(node(page, f.id('c')).locator('.folder-collapsed-tile')).toBeVisible();
  await settle(page);
  const pages = page.locator(`[data-node-id="${f.id('pg')}"]`);
  await pages.getByRole('button', { name: 'Next page' }).click();
  await settle(page, 1800);
  await pages.getByRole('button', { name: 'Previous page' }).click();
  await settle(page, 1800);
}

/** 4 + 5 + 7 in edit mode: delete Tee and undo it; copy-paste You; drag Vee away, undo and redo. */
async function editFlows(page: Page, f: Dash) {
  await node(page, f.id('t')).click();
  await page.keyboard.press('Delete');
  await page.getByRole('dialog', { name: /Delete/ }).getByRole('button', { name: 'Delete' }).click();
  await expect(node(page, f.id('t'))).toHaveCount(0);
  await settle(page);
  await page.keyboard.press('Control+z');
  await expect(node(page, f.id('t'))).toBeVisible();
  await settle(page);
  await node(page, f.id('u')).click();
  await page.keyboard.press('Control+c');
  await page.keyboard.press('Control+v');
  await expect(page.locator('.tab-canvas [data-node-id]').filter({ hasText: 'You' })).toHaveCount(2);
  await settle(page);
  await page.keyboard.press('Escape');
  const v = await box(node(page, f.id('v')));
  await dragTo(page, node(page, f.id('v')), v.x + v.width / 2 + 700, v.y + v.height / 2);
  await settle(page);
  await page.keyboard.press('Control+z');
  await settle(page);
  await page.keyboard.press('Control+Shift+z');
  await settle(page);
}

async function save(page: Page) {
  const btn = page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: /^Save/ });
  await expect(btn).toBeEnabled();
  const saved = page.waitForResponse((r) => r.request().method() === 'PUT' && /\/api\/dashboards\//.test(r.url()));
  await btn.click();
  const r = await saved;
  expect(r.status(), await r.text()).toBe(200);
  await settle(page, 2300);
}

/** The saved tab root with this dashboard's id prefix stripped and generated ids replaced by NEW. */
async function savedShape(page: Page, f: Dash): Promise<unknown> {
  const d = (await (await page.request.get('/api/config')).json()).dashboards.find((x: { id: string }) => x.id === f.dashId);
  expect(d, 'the dashboard is saved').toBeTruthy();
  const norm = (ns: AnyNode[]): unknown =>
    ns.map((n) => ({
      ...n,
      id: n.id.startsWith(`${f.prefix}-`) ? n.id.slice(f.prefix.length + 1) : 'NEW',
      ...(n.content ? { content: { ...n.content, children: norm(n.content.children) } } : {})
    }));
  return norm(d.tabs[0].root.children);
}

test.describe('visual flourishes', () => {
  test.use({ viewport: { width: 1280, height: 1000 } });

  test('1, 2, 3: folder open / minimise, open in place / close and a page change really animate', async ({ page, context }) => {
    await setAnimations(page, context, 'on');
    const f = await importDash(page, context);
    await record(page);
    const errors = await open(page, f);
    await clear(page);
    await viewFlows(page, f);
    const s = await samples(page);

    const opened = stats(s, 'folder-open', f.id('c'));
    expect(opened.dur, 'open: 1.5 s (every animation drawn out to 1.5–2 s, 2026-11-08)').toBe(1500);
    expect(opened.finished, 'open: it runs to its end').toBe(true);
    expect(opened.ms, 'open: on screen for most of it').toBeGreaterThanOrEqual(180);
    expect(opened.scale, 'open: it grows from its tile (its size changes by > 30%)').toBeGreaterThan(0.3);
    const minimised = stats(s, 'folder-minimise', f.id('c'));
    expect(minimised.dur).toBe(1500);
    expect(minimised.finished).toBe(true);
    expect(minimised.ms).toBeGreaterThanOrEqual(180);
    expect(minimised.scale, 'minimise: it shrinks back into its tile').toBeGreaterThan(0.3);

    // Open in place (3.2): the folder's block zooms forward from its tile; closing shrinks it back.
    const drillIn = stats(s, 'drill-in', f.id('sub'));
    expect(drillIn.dur).toBe(1500);
    expect(drillIn.finished).toBe(true);
    expect(drillIn.ms).toBeGreaterThanOrEqual(180);
    expect(drillIn.scale, 'open in place: the block zooms forward from its tile').toBeGreaterThan(0.3);
    const drillUp = stats(s, 'drill-up', f.id('sub'));
    expect(drillUp.finished).toBe(true);
    expect(drillUp.ms).toBeGreaterThanOrEqual(180);
    expect(drillUp.scale, 'close: the tile shrinks back from the block').toBeGreaterThan(0.3);
    const recede = stats(s, 'recede', f.id('c'));
    expect(recede.n, 'the outer folder recedes and comes forward').toBeGreaterThan(0);
    expect(recede.scale, 'slightly (2-4%)').toBeGreaterThan(0.015);
    expect(recede.scale).toBeLessThan(0.06);

    const pg = s.filter((x) => x.what === 'page' && x.id === f.id('pg'));
    expect(pg.length).toBeGreaterThan(0);
    // Two slides: next (from the right, moving left), then previous (from the left, moving right).
    expect(pg.length, 'two page slides').toBe(2);
    const next = stats([pg[0]], 'page'), prev = stats([pg[1]], 'page');
    expect(next.dur).toBe(1500);
    expect(next.finished).toBe(true);
    expect(next.ms).toBeGreaterThanOrEqual(150);
    expect(next.travel, 'the page visibly slides').toBeGreaterThanOrEqual(40);
    const nextPath = drawn(pg[0]), prevPath = drawn(pg[1]);
    expect(nextPath.first.x, 'next: it comes in from the right').toBeGreaterThan(nextPath.last.x);
    expect(prev.finished).toBe(true);
    expect(prev.travel).toBeGreaterThanOrEqual(40);
    expect(prevPath.first.x, 'previous: it comes in from the left').toBeLessThan(prevPath.last.x);
    await expect(page.locator('[data-flourish]')).toHaveCount(0);
    expect(errors).toEqual([]);
  });

  test('4, 5, 7: delete shrinks and fades, undo pops back, paste pops in, undo / redo glide; the dropped item keeps its own landing', async ({ page, context }) => {
    await setAnimations(page, context, 'on');
    const f = await importDash(page, context);
    await record(page);
    const errors = await open(page, f);
    await enterEdit(page);
    await clear(page);

    // 4. Delete: a copy of Tee shrinks and fades where it was.
    await node(page, f.id('t')).click();
    await page.keyboard.press('Delete');
    await page.getByRole('dialog', { name: /Delete/ }).getByRole('button', { name: 'Delete' }).click();
    await expect(node(page, f.id('t'))).toHaveCount(0, { timeout: 150 }); // the draft changed at once
    await settle(page);
    let s = await samples(page);
    const del = stats(s, 'delete');
    expect(del.dur).toBe(1500);
    expect(del.finished).toBe(true);
    expect(del.ms).toBeGreaterThanOrEqual(150);
    expect(del.scale, 'it shrinks').toBeGreaterThan(0.25);
    expect(del.minOp, 'and fades').toBeLessThan(0.3);
    await expect(page.locator('[data-testid="flourish-ghost"]')).toHaveCount(0);

    // 4. Undo of the delete: Tee pops back in at its spot.
    await clear(page);
    await page.keyboard.press('Control+z');
    await expect(node(page, f.id('t'))).toBeVisible();
    await settle(page);
    s = await samples(page);
    const back = stats(s, 'pop-in', f.id('t'));
    expect(back.dur).toBe(1500);
    expect(back.finished).toBe(true);
    expect(back.ms).toBeGreaterThanOrEqual(150);
    expect(back.scale, 'it pops (scale 0.6 → 1.05 → 1)').toBeGreaterThan(0.25);

    // 7. Paste: the new tile pops in.
    await clear(page);
    await node(page, f.id('u')).click();
    await page.keyboard.press('Control+c');
    await page.keyboard.press('Control+v');
    await settle(page);
    s = await samples(page);
    const pasted = s.filter((x) => x.what === 'pop-in');
    expect(pasted.length, 'the pasted tile pops in').toBeGreaterThan(0);
    expect(pasted[0].id.startsWith(f.prefix), 'it is the NEW tile').toBe(false);
    expect(stats(s, 'pop-in').scale).toBeGreaterThan(0.25);
    await page.keyboard.press('Escape');

    // The dropped item keeps its own landing: no glide on Vee at the drop.
    await clear(page);
    const v0 = await box(node(page, f.id('v')));
    await dragTo(page, node(page, f.id('v')), v0.x + v0.width / 2 + 700, v0.y + v0.height / 2);
    await settle(page);
    s = await samples(page);
    expect(stats(s, 'glide', f.id('v')).n, 'the dropped item does not glide').toBe(0);
    const v1 = await box(node(page, f.id('v')));
    expect(v1.x - v0.x).toBeGreaterThan(300);

    // 5. Undo / redo: Vee glides back and forth (~220 ms).
    await clear(page);
    await page.keyboard.press('Control+z');
    await settle(page);
    s = await samples(page);
    const undoGlide = stats(s, 'glide', f.id('v'));
    expect(undoGlide.dur).toBe(1500);
    expect(undoGlide.finished).toBe(true);
    expect(undoGlide.ms).toBeGreaterThanOrEqual(130);
    expect(undoGlide.travel, 'undo: it glides back').toBeGreaterThanOrEqual(40);
    await clear(page);
    await page.keyboard.press('Control+Shift+z');
    await settle(page);
    s = await samples(page);
    expect(stats(s, 'glide', f.id('v')).travel, 'redo: it glides again').toBeGreaterThanOrEqual(40);
    await expect(page.locator('[data-flourish]')).toHaveCount(0);
    expect(errors).toEqual([]);
  });

  test('5: neighbours reflowed by a delete inside a folder glide to their new spots', async ({ page, context }) => {
    await setAnimations(page, context, 'on');
    const f = await importDash(page, context);
    await record(page);
    await open(page, f);
    await enterEdit(page);
    await clear(page);
    await node(page, f.id('p0')).click({ button: 'right' });
    await page.getByRole('menuitem', { name: 'Delete', exact: true }).click();
    await page.getByRole('dialog', { name: /Delete/ }).getByRole('button', { name: 'Delete' }).click();
    await settle(page);
    const s = await samples(page);
    const g = stats(s, 'glide', f.id('p1'));
    expect(g.dur).toBe(1500);
    expect(g.travel, 'P1 glides into P0\'s spot').toBeGreaterThanOrEqual(40);
  });

  test('1 in edit mode: a click opens the folder with the open flourish (not the glide)', async ({ page, context }) => {
    await setAnimations(page, context, 'on');
    const f = await importDash(page, context);
    await record(page);
    await open(page, f);
    await enterEdit(page);
    await clear(page);
    await node(page, f.id('c')).locator('.folder-collapsed-tile').click();
    await expect(page.locator(`[data-folder-minimise="${f.id('c')}"]`)).toBeVisible();
    await settle(page);
    const s = await samples(page);
    expect(stats(s, 'folder-open', f.id('c')).scale).toBeGreaterThan(0.3);
    expect(stats(s, 'glide', f.id('c')).n).toBe(0);
  });

  test('Always plays even under reduced motion', async ({ page, context }) => {
    await setAnimations(page, context, 'always');
    await page.emulateMedia({ reducedMotion: 'reduce' });
    const f = await importDash(page, context);
    await record(page);
    await open(page, f);
    await clear(page);
    await node(page, f.id('c')).locator('.folder-collapsed-tile').click();
    await settle(page);
    expect(stats(await samples(page), 'folder-open', f.id('c')).scale).toBeGreaterThan(0.3);
  });

  test('a drag start stops a running flourish at once (shared cancel): nothing is left transformed', async ({ page, context }) => {
    await setAnimations(page, context, 'on');
    const f = await importDash(page, context);
    await record(page);
    await open(page, f);
    await enterEdit(page);
    const v0 = await box(node(page, f.id('v')));
    await dragTo(page, node(page, f.id('v')), v0.x + v0.width / 2 + 700, v0.y + v0.height / 2);
    await settle(page);
    const u = await box(node(page, f.id('u')));
    await page.mouse.move(u.x + u.width / 2, u.y + u.height / 2);
    await clear(page);
    // Undo starts Vee's glide; You is grabbed and dragged while it runs, which stops it.
    await page.keyboard.press('Control+z');
    await page.waitForFunction((id) => document.querySelector(`[data-node-id="${id}"]`)?.getAttribute('data-flourish') === 'glide',
      f.id('v'), { polling: 'raf' });
    await page.mouse.down();
    await page.mouse.move(u.x + u.width / 2 + 40, u.y + u.height / 2 + 40, { steps: 2 });
    await expect(page.locator('body.hops-dragging')).toHaveCount(1);
    const dragAt = await page.evaluate(() => (window as unknown as { __dragAt?: number }).__dragAt ?? 0);
    await expect(page.locator('[data-flourish]')).toHaveCount(0);
    expect(await node(page, f.id('v')).evaluate((el) => el.getAnimations().length), 'nothing left on Vee').toBe(0);
    const g = (await samples(page)).filter((x) => x.what === 'glide' && x.id === f.id('v'));
    expect(g.length, 'the glide had started').toBeGreaterThan(0);
    // Times on the document timeline (the clock the glide runs on).
    expect(g[0].state, 'it was still running when the drag began: it was stopped, never finished').toBe('cancelled');
    expect((g[0].startTime ?? g[0].createdAt) + 220, 'it was still running when the drag began').toBeGreaterThan(dragAt);
    expect(g[g.length - 1].endedAt!, 'and nothing of it was drawn after that').toBeLessThanOrEqual(dragAt + 20);
    await page.keyboard.press('Escape');
    await page.mouse.up();
  });

  test('6: the Save tick shows after a successful save, and never after a failed one', async ({ page, context }) => {
    await setAnimations(page, context, 'on');
    const f = await importDash(page, context);
    await record(page);
    await open(page, f);
    await enterEdit(page);

    // A failed save: the error is visible, no tick.
    await node(page, f.id('t')).click();
    await page.keyboard.press('Delete');
    await page.getByRole('dialog', { name: /Delete/ }).getByRole('button', { name: 'Delete' }).click();
    await settle(page);
    await page.route('**/api/dashboards/**', (r) =>
      r.request().method() === 'PUT' ? r.fulfill({ status: 500, contentType: 'application/json', body: '{"error":"disk full"}' }) : r.fallback());
    await clear(page);
    await page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: /^Save/ }).click();
    await expect(page.getByText(/Failed to save changes/)).toBeVisible();
    await settle(page, 2300);
    expect(stats(await samples(page), 'saved').n, 'no tick after a failed save').toBe(0);
    await page.unroute('**/api/dashboards/**');

    // A successful save: the tick appears, settles and fades (~900 ms).
    await clear(page);
    await save(page);
    const t = stats(await samples(page), 'saved');
    expect(t.dur).toBe(1800);
    expect(t.finished).toBe(true);
    expect(t.ms).toBeGreaterThanOrEqual(600);
    expect(t.maxOp, 'it is seen').toBeGreaterThan(0.9);
    expect(t.scale, 'it pops').toBeGreaterThan(0.1);
    await expect(page.locator('[data-saved-tick]')).toHaveCSS('opacity', '0');
  });

  test('9: a status change pulses the dot twice; first load never does (view mode)', async ({ page, context }) => {
    await setAnimations(page, context, 'on');
    const f = await importDash(page, context);
    let status = 'up';
    await page.route('**/api/status/**', (r) => r.fulfill({
      status: 200, contentType: 'application/json',
      body: JSON.stringify({ status, responseTime: 12, lastChecked: new Date().toISOString(), intervalMinutes: 60, source: 'tile', sourceId: '' })
    }));
    await page.clock.install();
    await record(page);
    await open(page, f);
    const dot = node(page, f.id('s')).locator('.status-badge > [role="img"]');
    await expect(dot).toHaveAttribute('title', /Online/);
    // Stat's is the only dot on the page: every pulse recorded below is its own.
    await expect(page.locator('.status-badge > [role="img"]')).toHaveCount(1);
    await page.waitForTimeout(2300);
    expect(stats(await samples(page), 'status-pulse').n, 'no pulse on first load').toBe(0);

    status = 'down';
    await page.clock.fastForward(31_000); // the 30 s poll
    await expect(dot).toHaveAttribute('title', /Offline/);
    await page.waitForTimeout(2300);
    const s = await samples(page);
    const p = stats(s, 'status-pulse', 'status');
    expect(p.dur).toBe(1800);
    expect(p.finished).toBe(true);
    expect(p.ms).toBeGreaterThanOrEqual(500);
    expect(p.scale, 'it pulses (scale up to 1.6)').toBeGreaterThan(0.3);
    expect(p.n, 'one pulse animation, on the one dot that changed').toBe(1);
    // Two pulses: two peaks of its size, with a dip between them.
    // Its size at each keyframe, in order (the keyframes are what it draws).
    const ws = s.filter((x) => x.what === 'status-pulse').flatMap((x) => x.keyframes.map((k) => parseTransform(k.transform).sx));
    const base = Math.min(...ws), top = Math.max(...ws);
    let peaks = 0, up = false;
    for (const w of ws) {
      if (!up && w > base + (top - base) * 0.7) { peaks++; up = true; }
      if (up && w < base + (top - base) * 0.3) up = false;
    }
    expect(peaks, 'twice').toBe(2);
    await expect(page.locator('[data-flourish]')).toHaveCount(0);

    // The same status again: no pulse.
    await clear(page);
    await page.clock.fastForward(31_000);
    await page.waitForTimeout(2300);
    expect(stats(await samples(page), 'status-pulse').n, 'no pulse without a change').toBe(0);
  });

  test('9: a failed first fetch followed by a reconnect is not a change: no pulse', async ({ page, context }) => {
    await setAnimations(page, context, 'on');
    const f = await importDash(page, context);
    let reachable = false;
    await page.route('**/api/status/**', (r) => reachable
      ? r.fulfill({
          status: 200, contentType: 'application/json',
          body: JSON.stringify({ status: 'up', responseTime: 12, lastChecked: new Date().toISOString(), intervalMinutes: 60, source: 'tile', sourceId: '' })
        })
      : r.abort('failed'));
    await page.clock.install();
    await record(page);
    await open(page, f);
    const dot = node(page, f.id('s')).locator('.status-badge > [role="img"]');
    await expect(dot).toHaveAttribute('title', /unavailable/i); // the failed fetch is shown, never hidden
    reachable = true;
    await page.clock.fastForward(31_000); // the 30 s poll reconnects
    await expect(dot).toHaveAttribute('title', /Online/);
    await page.waitForTimeout(2300);
    expect(stats(await samples(page), 'status-pulse').n, 'no pulse: the first real result is not a change').toBe(0);
  });

  for (const how of ['off', 'reduced motion'] as const) {
    test(`${how === 'off' ? 'Off' : 'On under reduced motion'}: no flourish plays for any of them`, async ({ page, context }) => {
      test.setTimeout(90_000); // every flow, each settled for the 1.5–2 s an animation may take
      await setAnimations(page, context, how === 'off' ? 'off' : 'on');
      if (how === 'reduced motion') await page.emulateMedia({ reducedMotion: 'reduce' });
      const f = await importDash(page, context);
      let status = 'up';
      await page.route('**/api/status/**', (r) => r.fulfill({
        status: 200, contentType: 'application/json',
        body: JSON.stringify({ status, lastChecked: new Date().toISOString(), intervalMinutes: 60 })
      }));
      await page.clock.install();
      await record(page);
      const errors = await open(page, f);
      await expect(node(page, f.id('s')).locator('.status-badge > [role="img"]')).toHaveAttribute('title', /Online/);
      await clear(page);
      status = 'down';
      await page.clock.fastForward(31_000);
      await expect(node(page, f.id('s')).locator('.status-badge > [role="img"]')).toHaveAttribute('title', /Offline/);
      await viewFlows(page, f);
      await enterEdit(page);
      await editFlows(page, f);
      await save(page);
      expect(await samples(page), 'nothing animated').toEqual([]);
      await expect(page.locator('[data-testid="flourish-ghost"]')).toHaveCount(0);
      expect(errors).toEqual([]);
    });
  }

  test('8: Duplicate divides like a cell: the copy ends at its slot and nothing is left transformed; Off just shows it', async ({ page, context }) => {
    // Every membrane (the bridge between the two halves) the page adds: its colour, and where it is drawn.
    await page.addInitScript(() => {
      const w = window as unknown as { __bridges: unknown[] };
      w.__bridges = [];
      new MutationObserver((ms) => {
        for (const m of ms) for (const n of Array.from(m.addedNodes)) {
          if (!(n instanceof HTMLElement) || n.dataset.testid !== 'flourish-bridge') continue;
          const half = n.querySelector<HTMLElement>('[data-membrane-half]');
          w.__bridges.push({
            membrane: n.dataset.membrane, colour: half?.style.backgroundColor ?? '', onBody: n.parentElement === document.body,
            position: n.style.position, hidden: n.getAttribute('aria-hidden'), pointer: n.style.pointerEvents,
            halves: n.querySelectorAll('[data-membrane-half]').length
          });
        }
      }).observe(document, { childList: true, subtree: true });
    });
    for (const mode of ['on', 'off'] as const) {
      await setAnimations(page, context, mode);
      const f = await importDash(page, context);
      await record(page);
      const errors = await open(page, f);
      await enterEdit(page);
      await clear(page);
      const tiles = page.locator('.tab-canvas [data-node-id]').filter({ hasText: 'You' });
      await node(page, f.id('u')).click({ button: 'right' });
      await page.getByRole('menuitem', { name: 'Duplicate' }).click();
      await expect(tiles).toHaveCount(2);
      const ids = await tiles.evaluateAll((ns) => ns.map((n) => n.getAttribute('data-node-id')));
      const copyId = ids.find((x) => x && x !== f.id('u'));
      expect(copyId, 'the copy is drawn').toBeTruthy();
      const copy = node(page, copyId!);
      await settle(page, 2400);
      const s = await samples(page);
      if (mode === 'on') {
        const o = stats(s, 'split', f.id('u'));
        const c = stats(s, 'split', copyId!);
        expect(o.n, 'the original splits').toBe(1);
        expect(c.n, 'the copy splits off it').toBe(1);
        expect(o.dur).toBe(2000);
        expect(o.finished && c.finished).toBe(true);
        expect(c.ms).toBeGreaterThanOrEqual(800);
        expect(o.scale, 'the original swells and wobbles').toBeGreaterThan(0.02);
        expect(c.travel, 'the copy slides out to its slot').toBeGreaterThanOrEqual(40);
        expect(c.minOp, 'the copy is whole from the start (no fade)').toBe(1);
        expect(stats(s, 'pop-in', copyId!).n, 'no pop-in on top of the split').toBe(0);
        // Both faces round up like a cell (their corners: one animation each, on the tile's face).
        expect(s.filter((x) => x.what === 'split' && x.id === '').length, 'both faces round up').toBe(2);
        // One membrane, in the tile's resting colour, in its own overlay (never inside the dashboard's
        // elements), gone at the end (checked below).
        const bridges = await page.evaluate(() => (window as unknown as { __bridges: Record<string, unknown>[] }).__bridges);
        expect(bridges).toHaveLength(1);
        expect(bridges[0]).toMatchObject({ membrane: 'own', onBody: true, position: 'fixed', hidden: 'true', pointer: 'none', halves: 2 });
        expect(String(bridges[0].colour)).toBe('var(--bg-secondary)');
      } else {
        expect(s, 'Off: nothing animated').toEqual([]);
        expect(await page.evaluate(() => (window as unknown as { __bridges: unknown[] }).__bridges)).toEqual([]);
      }
      await expect(page.locator('[data-testid="flourish-bridge"]')).toHaveCount(0);
      // The copy rests at its slot: nothing left running or transformed, and its box no longer moves.
      await expect(page.locator('[data-flourish]')).toHaveCount(0);
      // Then the new copy's brief outline (Task 31: shown after Duplicate, ~1.5 s) has come and gone.
      await expect(copy).not.toHaveAttribute('data-copy-hit', /.+/, { timeout: 4000 });
      for (const id of [f.id('u'), copyId!]) {
        const el = node(page, id);
        expect(await el.evaluate((n) => n.getAnimations({ subtree: true }).filter((a) => a.playState === 'running').length)).toBe(0);
        expect(await el.evaluate((n) => getComputedStyle(n).transform)).toBe('none');
      }
      const b1 = await box(copy);
      await settle(page, 300);
      const b2 = await box(copy);
      expect(Math.abs(b1.x - b2.x) + Math.abs(b1.y - b2.y)).toBeLessThan(1);
      expect(errors).toEqual([]);
    }
  });

  test('the saved result is identical with animations On and Off', async ({ page, context }) => {
    test.setTimeout(120_000); // every flow twice, each settled for the 1.5–2 s an animation may take
    const shapes: unknown[] = [];
    for (const mode of ['on', 'off'] as const) {
      await setAnimations(page, context, mode);
      const f = await importDash(page, context);
      await open(page, f);
      await viewFlows(page, f);
      await enterEdit(page);
      await editFlows(page, f);
      await save(page);
      shapes.push(await savedShape(page, f));
    }
    expect(shapes[0]).toEqual(shapes[1]);
  });
});
