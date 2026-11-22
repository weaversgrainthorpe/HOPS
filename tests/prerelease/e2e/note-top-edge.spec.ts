import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, flourishesDone } from '../helpers';

// Task 132 (owner, 2026-11-22): a note's drawn box starts at the top of its tile, so its tick box and edit pencil
// sit on the box's corners; a pin or tape lies across the box's top edge, part on it and part above it (no further
// than the tick box reaches, 8 px), like a real pin or tape. Checked here in a real browser, for every shape, pin
// and tape at Small, Medium and Large, a wide note, a note on the tab's top row and notes at the top of a folder open
// on the tab and of a folder open in place (whose body clips):
// - the box's top is the tile's top;
// - a pin or tape crosses that edge and is never cut off by the tab or any container round it;
// - the heading starts below the pin or tape;
// - in edit mode the tick box and the pencil are what lie at their own centres (nothing covers them).
// Screenshots go to design/feedback/task-132/ (every shape at Medium and Small, edit mode with ticks, light and dark,
// plus the Sample's Home note).

let seq = 0;
const made: string[] = [];
const OUT_DIR = '../../design/feedback/task-132';

/** The looks checked: every shape, each pin and each tape position. */
const LOOKS: [string, Record<string, unknown>][] = [
  ['plain', {}], ['speech', { shape: 'speech' }], ['thought', { shape: 'thought' }], ['sticky', { shape: 'sticky' }],
  ['pin-push', { shape: 'pinned' }], ['pin-round', { shape: 'pinned', pin: 'round', pinColor: '#3b82f6' }],
  ['pin-flat', { shape: 'pinned', pin: 'flat', pinColor: '#22c55e' }], ['pin-tack', { shape: 'pinned', pin: 'tack' }],
  ['tape-top', { shape: 'taped' }], ['tape-topc', { shape: 'taped', tape: 'top-corners' }], ['tape-all', { shape: 'taped', tape: 'corners' }],
  ['card', { shape: 'index-card' }]
];

async function importAll(page: Page, context: BrowserContext) {
  const p = `nte${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const cfg = await (await page.request.get('/api/config')).json();
  const children: Record<string, unknown>[] = [];
  let order = 0;
  const note = (key: string, size: string, pl: { x: number; y: number; w: number; h: number }, look: Record<string, unknown>, name = 'Note heading') =>
    children.push({ id: id(key), kind: 'tile', type: 'note', name, url: '', description: 'Some body text on the note.',
      openMode: 'newtab', size, order: order++, placement: pl, ...look });
  // Small on the tab's top row (its top edge), Medium below link tiles (the item above), then Large.
  LOOKS.forEach(([k, look], i) => note(`S-${k}`, 'small', { x: i * 2, y: 0, w: 2, h: 2 }, look));
  LOOKS.forEach(([k], i) => children.push({ id: id(`a-${k}`), kind: 'tile', type: 'link', name: 'Above', url: `https://${k}.example.lan/`,
    icon: 'mdi:lan', openMode: 'newtab', size: 'small', order: order++, placement: { x: i * 4, y: 3, w: 2, h: 2 } }));
  LOOKS.forEach(([k, look], i) => note(`M-${k}`, 'medium', { x: i * 4, y: 5, w: 4, h: 4 }, look));
  LOOKS.forEach(([k, look], i) => note(`L-${k}`, 'large', { x: (i % 6) * 8, y: 10 + Math.floor(i / 6) * 9, w: 8, h: 8 }, look));
  // Wide pinned and taped notes.
  note('W-pin', 'medium', { x: 0, y: 28, w: 24, h: 4 }, { shape: 'pinned' }, 'A wide pinned note');
  note('W-tape', 'medium', { x: 24, y: 28, w: 24, h: 4 }, { shape: 'taped' }, 'A wide taped note');
  // A folder open on the tab and, inside it, a folder opened in place (its body clips), each with a pinned note and a
  // taped note in their top row.
  const kidNote = (k: string, look: Record<string, unknown>) =>
    ({ id: id(k), kind: 'tile', type: 'note', name: 'Inside', url: '', description: 'Text.', openMode: 'newtab', size: 'medium', order: 0, ...look });
  children.push({ id: id('fo'), kind: 'folder', name: 'Open folder', display: 'expanded', shape: 'rounded', size: 'medium', contentSize: 'medium',
    placement: { x: 0, y: 33, w: 24, h: 14 }, order: order++, content: { children: [
      kidNote('fo-pin', { shape: 'pinned' }), kidNote('fo-tape', { shape: 'taped' }),
      { id: id('fi'), kind: 'folder', name: 'Inner folder', display: 'collapsed', shape: 'rounded', size: 'medium', contentSize: 'medium',
        order: 0, content: { children: [kidNote('fi-pin', { shape: 'pinned' }), kidNote('fi-tape', { shape: 'taped', tape: 'top-corners' })] } }] } });
  const dash = {
    id: id('dash'), name: `notes ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
    tabs: [{ id: id('tab'), name: 'Main', order: 0, root: { columns: 48, children } }]
  };
  const doc = { format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard', config: { layoutVersion: cfg.layoutVersion, dashboards: [dash] } };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'notes.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  made.push(dash.id);
  return { path: `/${p}`, id };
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

/** Every note on the tab measured: what is wrong with its box, its pin or tape, its heading, its tick box and pencil. */
async function measure(page: Page, edit: boolean) {
  return page.evaluate((edit) => {
    const problems: string[] = [];
    // A drawn piece's real outline on screen (a rotated group's box is looser than what it draws): points along it.
    const outline = (el: SVGGeometryElement) => {
      const m = el.getScreenCTM();
      const n = el.getTotalLength();
      if (!m || !(n > 0)) return null;
      const pts = Array.from({ length: 97 }, (_, i) => new DOMPoint(el.getPointAtLength((n * i) / 96).x, el.getPointAtLength((n * i) / 96).y).matrixTransform(m));
      const xs = pts.map((q) => q.x), ys = pts.map((q) => q.y);
      return { left: Math.min(...xs), right: Math.max(...xs), top: Math.min(...ys), bottom: Math.max(...ys) };
    };
    const decoOf = (face: Element) => [...face.querySelectorAll<SVGGeometryElement>('.note-pin path:not(.pin-shine), .note-shape path.tape')]
      .map(outline).filter((r): r is NonNullable<typeof r> => !!r);
    const notes = [...document.querySelectorAll<HTMLElement>('.tab-canvas .entry.entry-note')].filter((e) => e.offsetParent !== null);
    let reach = 0;
    for (const face of notes) {
      const host = face.closest<HTMLElement>('[data-node-id]')!;
      const id = host.dataset.nodeId!.replace(/^[^-]+-/, '');
      const b = face.getBoundingClientRect();
      // The tile's inside (inside its 1 px edge, which a shaped note leaves clear): where its drawing starts.
      const t = { top: b.top + face.clientTop, left: b.left + face.clientLeft };
      const paper = face.querySelector('.note-shape path.paper');
      // The box's top is the tile's top (a plain note is the tile's own surface). A Thought bubble's bumps: within 1 px.
      if (paper) {
        const p = paper.getBoundingClientRect();
        if (Math.abs(p.top - t.top) > 1.01) problems.push(`${id}: its box starts ${(p.top - t.top).toFixed(1)} px below the tile's top`);
      }
      const deco = decoOf(face);
      if (!deco.length) continue;
      reach++;
      const top = Math.min(...deco.map((r) => r.top)), bottom = Math.max(...deco.map((r) => r.bottom));
      // Across the top edge: part above (at most 8 px), part on the box. (Fewer px above only where the room is less.)
      if (!(top < t.top + 0.5)) problems.push(`${id}: its pin or tape doesn't reach the top edge (${(top - t.top).toFixed(1)} px below)`);
      if (top < t.top - 8.6) problems.push(`${id}: its pin or tape reaches ${(t.top - top).toFixed(1)} px above the note`);
      if (!(bottom > t.top + 1)) problems.push(`${id}: its pin or tape isn't on the box`);
      // Never cut off: every container round it that clips (up to the tab) has it inside, and so does the tab.
      for (let a = face.parentElement; a; a = a.parentElement) {
        const cs = getComputedStyle(a);
        const clips = cs.overflowY !== 'visible' || a.classList.contains('tab-canvas');
        if (clips) {
          const r = a.getBoundingClientRect();
          if (top < r.top + a.clientTop - 0.5) problems.push(`${id}: its pin or tape is cut off by ${a.className.split(' ')[0] || a.tagName} (${(r.top + a.clientTop - top).toFixed(1)} px)`);
        }
        if (a.classList.contains('tab-canvas')) break;
      }
      // The heading starts below the pin or the top tape (corner strips keep clear of its box: unit-tested).
      const title = face.querySelector('.note-title, .tc-name');
      const corner = face.querySelector('.note-shape')?.getAttribute('data-note-tape');
      if (title && !(corner === 'corners' || corner === 'top-corners')) {
        const h = title.getBoundingClientRect();
        const pinPart = decoOf(face).filter((r) => r.right > h.left && r.left < h.right);
        const low = Math.max(...pinPart.map((r) => r.bottom), -Infinity);
        if (pinPart.length && h.top < low - 0.5) problems.push(`${id}: its heading starts ${(low - h.top).toFixed(1)} px above the bottom of its pin or tape`);
      }
      if (edit) {
        // The tick box and the pencil are what lie at their own centres: nothing covers them.
        for (const sel of [':scope > [data-tick-box]', '.edit-handle, [data-edit-handle]']) {
          const c = host.querySelector(sel) as HTMLElement | null;
          // Only what shows (every tick box while ticking; the pencil of the hovered note).
          if (!c || c.offsetParent === null || Number(getComputedStyle(c).opacity) < 0.5 || getComputedStyle(c).pointerEvents === 'none') continue;
          const r = c.getBoundingClientRect();
          const at = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
          // Only what is on the tab counts (at 720 px the page scrolls under its stuck header and the fixed Editing bar).
          if (!at || !at.closest('.tab-canvas')) continue;
          if (!(c === at || c.contains(at))) problems.push(`${id}: ${sel} is covered at its centre by ${at?.className ?? 'nothing'}`);
        }
      }
    }
    return { problems, notes: notes.length, reach };
  }, edit);
}

const RUNS: { width: number; theme: 'dark' | 'light' }[] = [
  { width: 1920, theme: 'dark' }, { width: 1920, theme: 'light' }, { width: 1280, theme: 'dark' }, { width: 1280, theme: 'light' }, { width: 720, theme: 'dark' }
];

for (const { width, theme } of RUNS) {
  test(`${width} px, ${theme}: every note's box starts at its tile's top, its pin or tape across that edge, never cut off`, async ({ page, context }) => {
    test.setTimeout(120_000);
    await page.addInitScript((t) => localStorage.setItem('hops_theme', t), theme);
    await page.setViewportSize({ width, height: 2600 });
    const f = await importAll(page, context);
    const errors: string[] = [];
    page.on('pageerror', (e) => errors.push(e.message));
    await page.goto(f.path);
    await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
    await expect(node(page, f.id('L-card'))).toBeVisible();
    await flourishesDone(page);

    const v = await measure(page, false);
    expect(v.notes, 'notes measured in view mode').toBeGreaterThan(36);
    expect(v.reach, 'notes with a pin or tape').toBeGreaterThan(20);
    expect.soft(v.problems, `${width} ${theme} view mode`).toEqual([]);
    await page.screenshot({ path: `${OUT_DIR}/view-${width}-${theme}.png`, fullPage: true });

    await page.locator('[aria-label="Enter edit mode"]').click();
    await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
    // Open the inner folder in place (its body clips): its notes' pin and tape keep inside it.
    await node(page, f.id('fi')).locator('.folder-collapsed-tile').click();
    await expect(page.locator(`.tab-canvas [data-open-in-place="${f.id('fi')}"]`)).toBeVisible();
    await flourishesDone(page);
    // Tick two notes: every tick box shows.
    for (const k of ['M-pin-push', 'S-tape-top']) {
      await node(page, f.id(k)).hover();
      await node(page, f.id(k)).locator(':scope > [data-tick-box]').click();
    }
    await expect(page.locator('.tab-canvas [data-tick-box]').first()).toBeVisible();
    const e = await measure(page, true);
    expect(e.notes, 'notes measured in edit mode').toBeGreaterThan(36);
    expect.soft(e.problems, `${width} ${theme} edit mode`).toEqual([]);
    // Each note with a pin or tape hovered: its pencil shows, and it and the tick box are on top at their centres.
    let pencils = 0;
    for (const k of [...LOOKS.flatMap(([l]) => (/^(pin|tape)/.test(l) ? [`S-${l}`, `M-${l}`, `L-${l}`] : [])), 'W-pin', 'W-tape', 'fo-pin', 'fo-tape', 'fi-pin', 'fi-tape']) {
      const n = node(page, f.id(k));
      await n.locator('.entry').hover({ position: { x: 4, y: 30 } });
      await expect(n.locator(':scope > [data-edit-handle], :scope > .entry-container > [data-edit-handle]').first()).toHaveCSS('opacity', '1');
      const h = await measure(page, true);
      expect.soft(h.problems, `${width} ${theme} edit mode, ${k} hovered`).toEqual([]);
      pencils++;
    }
    expect(pencils).toBe(27);
    // Every shape at Small (top row) and Medium, with their tick boxes; the Large row; the folders.
    const tab = await page.locator('.tab-canvas').boundingBox();
    const big = await node(page, f.id('W-pin')).boundingBox();
    if (tab && big) {
      await page.screenshot({ path: `${OUT_DIR}/edit-small-medium-${width}-${theme}.png`, clip: { x: tab.x - 4, y: tab.y - 16, width: tab.width + 8, height: (big.y - tab.y) * 0.5 } });
    }
    await page.screenshot({ path: `${OUT_DIR}/edit-${width}-${theme}.png`, fullPage: true });
    // Hovered: the pencil on a Medium pinned note and on a Medium taped note, close up.
    for (const k of ['M-pin-push', 'M-tape-top', 'S-pin-push', 'M-tape-topc']) {
      await node(page, f.id(k)).hover();
      const b = await node(page, f.id(k)).boundingBox();
      if (b) await page.screenshot({ path: `${OUT_DIR}/hover-${k}-${width}-${theme}.png`, clip: { x: b.x - 16, y: b.y - 16, width: b.width + 32, height: b.height + 24 } });
    }
    expect(errors).toEqual([]);
  });
}

for (const theme of ['dark', 'light'] as const) {
  test(`the Sample's Home note, ${theme}: its box starts at its tile's top, the pin across its top edge`, async ({ page }) => {
    await page.addInitScript((t) => localStorage.setItem('hops_theme', t), theme);
    await page.setViewportSize({ width: 1280, height: 1400 });
    await page.goto('/sample');
    await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
    const n = node(page, 's32-note');
    await expect(n).toBeVisible();
    await flourishesDone(page);
    const v = await measure(page, false);
    expect.soft(v.problems, `Sample Home ${theme}`).toEqual([]);
    expect(v.reach).toBeGreaterThan(0);
    // Its text still all shows (no More…).
    await expect(n.locator('[data-testid="note-more"]')).toHaveCount(0);
    const b = await n.boundingBox();
    if (b) await page.screenshot({ path: `${OUT_DIR}/sample-home-${theme}.png`, clip: { x: 0, y: Math.max(0, b.y - 220), width: 1280, height: b.height + 240 } });
    await page.locator('[aria-label="Enter edit mode"]').click();
    await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
    await n.hover();
    const e = await measure(page, true);
    expect.soft(e.problems, `Sample Home ${theme}, edit mode`).toEqual([]);
    if (b) await page.screenshot({ path: `${OUT_DIR}/sample-home-edit-${theme}.png`, clip: { x: 0, y: Math.max(0, b.y - 220), width: 1280, height: b.height + 240 } });
  });
}
