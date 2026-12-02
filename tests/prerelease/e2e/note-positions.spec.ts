import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, flourishesDone, readDashboard, seedDashboard } from '../helpers';
import type { Item as WireItem, Note } from '../../../frontend/src/lib/generated/wire';

// Task 139 (owner, 2026-11-23): where a note's tail, bubbles, pin and fold go, and a pinned note's droop. Checked in a
// real browser, light and dark:
// - a Speech bubble's tail, a Thought bubble's bubbles and a Sticky note's fold sit on the chosen side;
// - a Pinned note's pin sits on the chosen side, and in edit mode it is clear of the tick box and the pencil;
// - a drooping note's computed transform is a turn of about 3 degrees (clockwise for a Left pin, anticlockwise for a
//   Right one), the same in edit mode as in view mode (Task 194, owner 2026-11-27: "Droop in both modes"); its paper is
//   never cut by the tab, a folder or the window; More… on it still opens, and a click lands on it;
// - the choices are set in the note's dialog and saved.
// Screenshots of every option, view and edit mode, light and dark, go to the task's shots folder.

let seq = 0;
const made: string[] = [];
const OUT_DIR = '../../.superpowers/sdd/2026-11-12-security-and-polish/task-139-shots';
const LONG = 'A drooping note hangs from its pin. '.repeat(30).trim();

const NOTES: [string, Record<string, unknown>, { x: number; y: number; w: number; h: number }][] = [
  ['speech-left', { shape: 'speech' }, { x: 0, y: 0, w: 8, h: 8 }],
  ['speech-centre', { shape: 'speech', noteTail: 'centre' }, { x: 8, y: 0, w: 8, h: 8 }],
  ['speech-right', { shape: 'speech', noteTail: 'right' }, { x: 16, y: 0, w: 8, h: 8 }],
  ['thought-left', { shape: 'thought' }, { x: 24, y: 0, w: 8, h: 8 }],
  ['thought-centre', { shape: 'thought', noteTail: 'centre' }, { x: 32, y: 0, w: 8, h: 8 }],
  ['thought-right', { shape: 'thought', noteTail: 'right' }, { x: 40, y: 0, w: 8, h: 8 }],
  ['sticky-right', { shape: 'sticky' }, { x: 0, y: 9, w: 8, h: 8 }],
  ['sticky-left', { shape: 'sticky', noteFold: 'left' }, { x: 8, y: 9, w: 8, h: 8 }],
  ['pin-centre', { shape: 'pinned' }, { x: 16, y: 9, w: 8, h: 8 }],
  ['pin-left', { shape: 'pinned', notePinAt: 'left' }, { x: 24, y: 9, w: 8, h: 8 }],
  ['pin-right', { shape: 'pinned', notePinAt: 'right', pin: 'tack' }, { x: 32, y: 9, w: 8, h: 8 }],
  // A centre pin never droops: a save drops its droop (decision 4), so it is seeded as a save leaves it.
  ['pin-centre-droop', { shape: 'pinned' }, { x: 40, y: 9, w: 8, h: 8 }],
  // Drooping notes at the tab's left and right edges (the overhang meets the tab's edge), a small one and a wide one.
  ['droop-left', { shape: 'pinned', notePinAt: 'left', noteDroop: true, description: LONG }, { x: 0, y: 18, w: 8, h: 8 }],
  ['droop-small', { shape: 'pinned', notePinAt: 'right', noteDroop: true, pin: 'round', pinColor: '#3b82f6' }, { x: 10, y: 18, w: 4, h: 4 }],
  ['droop-wide', { shape: 'pinned', notePinAt: 'left', noteDroop: true }, { x: 16, y: 18, w: 24, h: 4 }],
  ['droop-right', { shape: 'pinned', notePinAt: 'right', noteDroop: true, color: '#fde68a' }, { x: 40, y: 18, w: 8, h: 8 }]
];

/** The note's own part (the wire form) and its item fields, from one look: description and colour are the item's. */
function noteOf(look: Record<string, unknown>): { note: Note; item: Partial<WireItem> } {
  const { description, color, ...note } = look as unknown as Note & { description?: string; color?: string };
  return { note: { ...note, noteDroop: note.noteDroop ?? false }, item: { ...(description !== undefined ? { description: description as string } : {}), ...(color ? { color: color as string } : {}) } };
}

async function importAll(page: Page, context: BrowserContext) {
  const p = `npo${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  // The wire form (data rework §4.1), seeded through seedDashboard: a note on a tab keeps its own box (w, h).
  const items: WireItem[] = NOTES.map(([k, look, pl]) => {
    const { note, item } = noteOf(look);
    const size = pl.w === 4 ? 'medium' : 'large';
    // A note keeps its own box only when wider than its size (a save refuses one that isn't).
    const placement = pl.w > (size === 'medium' ? 4 : 8) ? pl : { x: pl.x, y: pl.y };
    return { id: id(k), kind: 'note', name: k, description: 'Some body text on the note.', size, placement, note, ...item };
  });
  // A folder open on the tab with drooping notes inside it, the first at its left edge.
  const kid = (k: string, look: Record<string, unknown>): WireItem =>
    ({ id: id(k), kind: 'note', name: k, description: 'Inside a folder.', size: 'medium', note: noteOf(look).note });
  items.push({ id: id('fo'), kind: 'folder', name: 'Open folder', size: 'medium', placement: { x: 0, y: 27, w: 24, h: 10 },
    folder: { stopsStatusChecks: false, open: true, shape: 'rounded', showTitle: true, contentSize: 'medium', items: [
      kid('fo-droop-left', { shape: 'pinned', notePinAt: 'left', noteDroop: true }),
      kid('fo-droop-right', { shape: 'pinned', notePinAt: 'right', noteDroop: true })] } });
  // A plain note for the dialog test.
  items.push({ id: id('dialog'), kind: 'note', name: 'Dialog note', description: 'Set in the dialog.', size: 'large',
    placement: { x: 24, y: 27 }, note: { noteDroop: false } });
  const d = await seedDashboard(page, context, `positions ${p}`, `/${p}`, [{ stopsStatusChecks: false, id: id('tab'), name: 'Main', items }]);
  made.push(d.id);
  return { path: d.path, id, dashId: d.id };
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

/** Where each note's pieces sit, as fractions across the note's own (unturned) width, and its droop. */
async function where(page: Page, prefix: string) {
  return page.evaluate((prefix) => {
    const out: Record<string, { tail?: number; trail?: number; fold?: number; pin?: number; angle: number; transform: string }> = {};
    // A piece's centre across the note's own box, in the note's own frame (so a turn doesn't change it).
    const across = (el: SVGGraphicsElement) => {
      const b = el.getBBox();
      const svg = el.ownerSVGElement!;
      return (b.x + b.width / 2) / svg.viewBox.baseVal.width;
    };
    for (const host of document.querySelectorAll<HTMLElement>(`.tab-canvas [data-node-id^="${prefix}-"]`)) {
      if (host.querySelector('[data-node-id]')) continue; // a folder: its notes are measured themselves
      const k = host.dataset.nodeId!.slice(prefix.length + 1);
      const shape = host.querySelector('.note-shape');
      const box = host.querySelector<HTMLElement>('.entry-container');
      if (!shape || !box) continue;
      const tf = getComputedStyle(box).transform;
      const m = tf === 'none' ? null : new DOMMatrix(tf);
      const r: (typeof out)[string] = { angle: m ? (Math.atan2(m.b, m.a) * 180) / Math.PI : 0, transform: tf };
      const papers = shape.querySelectorAll<SVGPathElement>('path.paper');
      if (shape.getAttribute('data-note-shape') === 'speech') {
        // The tail's tip: the paper's lowest point.
        const p = papers[0];
        const n = p.getTotalLength();
        let best = { x: 0, y: -1 };
        for (let i = 0; i <= 400; i++) {
          const q = p.getPointAtLength((n * i) / 400);
          if (q.y > best.y) best = { x: q.x, y: q.y };
        }
        r.tail = best.x / p.ownerSVGElement!.viewBox.baseVal.width;
      }
      if (papers[1]) r.trail = across(papers[1]);
      const fold = shape.querySelector<SVGPathElement>('path.fold');
      if (fold) r.fold = across(fold);
      const pin = shape.querySelector<SVGGElement>('.note-pin');
      if (pin) r.pin = across(pin);
      out[k] = r;
    }
    return out;
  }, prefix);
}

/** Problems with a drooping note's paper: cut by the tab, a clipping container or the window. */
async function droopClipping(page: Page, prefix: string) {
  return page.evaluate((prefix) => {
    const problems: string[] = [];
    let n = 0;
    for (const host of document.querySelectorAll<HTMLElement>(`.tab-canvas [data-node-id^="${prefix}-"]`)) {
      if (host.querySelector('[data-node-id]')) continue; // a folder: its notes are measured themselves
      const box = host.querySelector<HTMLElement>('.entry-container');
      if (!box || getComputedStyle(box).transform === 'none') continue;
      n++;
      const paper = host.querySelector<SVGGeometryElement>('.note-shape path.paper')!;
      const m = paper.getScreenCTM()!;
      const len = paper.getTotalLength();
      const pts = Array.from({ length: 200 }, (_, i) => new DOMPoint(paper.getPointAtLength((len * i) / 199).x, paper.getPointAtLength((len * i) / 199).y).matrixTransform(m));
      const r = { left: Math.min(...pts.map((q) => q.x)), right: Math.max(...pts.map((q) => q.x)), top: Math.min(...pts.map((q) => q.y)), bottom: Math.max(...pts.map((q) => q.y)) };
      const k = host.dataset.nodeId!.slice(prefix.length + 1);
      if (r.left < -0.5 || r.right > document.documentElement.clientWidth + 0.5) problems.push(`${k}: past the window's side`);
      for (let a = host.parentElement; a; a = a.parentElement) {
        const cs = getComputedStyle(a);
        if (cs.overflowX !== 'visible' || cs.overflowY !== 'visible' || a.classList.contains('tab-canvas')) {
          const c = a.getBoundingClientRect();
          const cut = [c.left - r.left, r.right - c.right, c.top - r.top, r.bottom - c.bottom].map((v) => +v.toFixed(1));
          if (cut.some((v) => v > 0.5)) problems.push(`${k}: cut by ${a.className.split(' ')[0] || a.tagName} (${cut.join(', ')})`);
        }
        if (a.classList.contains('tab-canvas')) break;
      }
    }
    return { n, problems };
  }, prefix);
}

for (const theme of ['light', 'dark'] as const) {
  test(`${theme}: tail, bubbles, fold and pin on the chosen side; a drooping note turns the same in both modes`, async ({ page, context }) => {
    test.setTimeout(120_000);
    await page.addInitScript((t) => localStorage.setItem('hops_theme', t), theme);
    await page.setViewportSize({ width: 1280, height: 1400 });
    const f = await importAll(page, context);
    const errors: string[] = [];
    page.on('pageerror', (e) => errors.push(e.message));
    await page.goto(f.path);
    await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
    await expect(node(page, f.id('droop-right'))).toBeVisible();
    await flourishesDone(page);
    const prefix = f.id('x').slice(0, -2);

    // View mode.
    const v = await where(page, prefix);
    expect(v['speech-left'].tail).toBeLessThan(0.3);
    expect(v['speech-centre'].tail).toBeGreaterThan(0.38);
    expect(v['speech-centre'].tail).toBeLessThan(0.55);
    expect(v['speech-right'].tail).toBeGreaterThan(0.7);
    expect(v['speech-right'].tail).toBeCloseTo(1 - v['speech-left'].tail!, 2);
    expect(v['thought-left'].trail).toBeLessThan(0.35);
    expect(v['thought-centre'].trail).toBeGreaterThan(0.4);
    expect(v['thought-centre'].trail).toBeLessThan(0.55);
    expect(v['thought-right'].trail).toBeCloseTo(1 - v['thought-left'].trail!, 2);
    expect(v['sticky-right'].fold).toBeGreaterThan(0.85);
    expect(v['sticky-left'].fold).toBeCloseTo(1 - v['sticky-right'].fold!, 2);
    expect(v['pin-left'].pin).toBeLessThan(0.35);
    expect(v['pin-centre'].pin).toBeGreaterThan(0.4);
    expect(v['pin-centre'].pin).toBeLessThan(0.65);
    expect(v['pin-right'].pin).toBeGreaterThan(0.65);
    // Droop: a turn about the pin, clockwise for a Left pin, anticlockwise for a Right one; not with the pin centred.
    for (const k of ['droop-left', 'fo-droop-left']) expect(v[k].angle, k).toBeCloseTo(3, 1);
    for (const k of ['droop-right', 'droop-small', 'fo-droop-right']) expect(v[k].angle, k).toBeCloseTo(-3, 1);
    expect(v['droop-wide'].angle).toBeGreaterThan(0);
    expect(v['droop-wide'].angle).toBeLessThan(3);
    for (const k of ['pin-left', 'pin-right', 'pin-centre-droop', 'speech-left', 'sticky-left']) expect(v[k].transform, k).toBe('none');
    const clipView = await droopClipping(page, prefix);
    expect(clipView.n).toBe(6);
    expect(clipView.problems).toEqual([]);

    // A click lands on a drooping note, and More… on it opens all of its text.
    const dl = node(page, f.id('droop-left'));
    const hit = await dl.locator('button.entry').evaluate((el) => {
      const b = el.getBoundingClientRect();
      const at = document.elementFromPoint(b.left + b.width / 2, b.top + b.height / 2);
      return !!at && el.contains(at);
    });
    expect(hit).toBe(true);
    await dl.getByTestId('note-more').click();
    await expect(page.getByTestId('note-full-text')).toContainText('A drooping note hangs from its pin.');
    await page.getByRole('dialog').getByRole('button', { name: /close/i }).first().click();
    await expect(page.getByTestId('note-full-text')).toHaveCount(0);
    await page.screenshot({ path: `${OUT_DIR}/view-${theme}.png`, fullPage: true });

    // Edit mode: every note turned exactly as in view mode (Task 194); each pin clear of its tick box and its pencil,
    // which stay on the tile's own box, never inside the turned note.
    await page.locator('[aria-label="Enter edit mode"]').click();
    await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
    await flourishesDone(page);
    const e = await where(page, prefix);
    for (const k of Object.keys(v)) expect(e[k]?.transform, `${k} in edit mode`).toBe(v[k].transform);
    const clipEdit = await droopClipping(page, prefix);
    expect(clipEdit.n).toBe(6);
    expect(clipEdit.problems).toEqual([]);
    expect(e['pin-left'].pin).toBeCloseTo(v['pin-left'].pin!, 3);
    // Tick one note: every tick box shows.
    await node(page, f.id('speech-left')).hover();
    await node(page, f.id('speech-left')).locator(':scope > [data-tick-box]').click();
    await expect(node(page, f.id('pin-left')).locator(':scope > [data-tick-box]')).toBeVisible();
    for (const k of ['pin-left', 'pin-centre', 'pin-right', 'droop-left', 'droop-right', 'droop-small', 'droop-wide', 'fo-droop-left', 'fo-droop-right']) {
      const n = node(page, f.id(k));
      await n.locator('.entry').hover({ position: { x: 30, y: 60 } });
      await expect(n.locator(':scope > [data-edit-handle]')).toHaveCSS('opacity', '1');
      await expect(n.locator('.entry-container [data-edit-handle], .entry-container [data-tick-box]')).toHaveCount(0);
      const overlap = await n.evaluate((host) => {
        const pin = [...host.querySelectorAll<SVGGeometryElement>('.note-pin path:not(.pin-shine)')].flatMap((el) => {
          const m = el.getScreenCTM()!;
          const len = el.getTotalLength();
          return Array.from({ length: 60 }, (_, i) => new DOMPoint(el.getPointAtLength((len * i) / 59).x, el.getPointAtLength((len * i) / 59).y).matrixTransform(m));
        });
        const out: string[] = [];
        for (const sel of [':scope > [data-tick-box]', '[data-edit-handle]']) {
          const c = host.querySelector<HTMLElement>(sel);
          if (!c) { out.push(`${sel} missing`); continue; }
          const r = c.getBoundingClientRect();
          if (pin.some((q) => q.x > r.left + 0.5 && q.x < r.right - 0.5 && q.y > r.top + 0.5 && q.y < r.bottom - 0.5)) out.push(`the pin lies on ${sel}`);
          const at = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
          if (!(at && (c === at || c.contains(at)))) out.push(`${sel} covered at its centre`);
        }
        return out;
      });
      expect.soft(overlap, `${k} in edit mode`).toEqual([]);
    }
    // More… is there in edit mode too (Task 194 fix round 1): its click opens all of the note's text and neither ticks
    // the note nor opens its dialog.
    await dl.getByTestId('note-more').click();
    await expect(page.getByTestId('note-full-text')).toContainText('A drooping note hangs from its pin.');
    await expect(page.getByRole('dialog', { name: /^Edit note/ })).toHaveCount(0);
    await page.getByRole('dialog').getByRole('button', { name: /close/i }).first().click();
    await expect(page.getByTestId('note-full-text')).toHaveCount(0);
    await expect(dl).not.toHaveClass(/\bselected\b/);
    await expect(dl.locator(':scope > [data-tick-box]')).not.toBeChecked();
    await page.mouse.move(2, 2);
    await page.screenshot({ path: `${OUT_DIR}/edit-${theme}.png`, fullPage: true });
    expect(errors).toEqual([]);
  });
}

test('the dialog sets each choice, only for its shape, and saves it', async ({ page, context }) => {
  test.setTimeout(90_000);
  await page.setViewportSize({ width: 1280, height: 1400 });
  const f = await importAll(page, context);
  await page.goto(f.path);
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
  await node(page, f.id('dialog')).dblclick();
  const dlg = page.getByRole('dialog', { name: 'Edit note: Dialog note' });
  const group = (name: string) => dlg.getByRole('radiogroup', { name, exact: true });
  const pick = (g: string, label: string) => group(g).locator('label').filter({ hasText: new RegExp(`^\\s*${label}\\s*$`) }).click();
  await dlg.locator('label.shape-choice').filter({ hasText: 'Speech bubble' }).click();
  await expect(group('Tail')).toBeVisible();
  await expect(group('Fold')).toHaveCount(0);
  await pick('Tail', 'Right');
  await dlg.locator('label.shape-choice').filter({ hasText: 'Sticky note' }).click();
  await pick('Fold', 'Left');
  await dlg.locator('label.shape-choice').filter({ hasText: 'Pinned note' }).click();
  await expect(group('Droop')).toHaveCount(0);
  await pick('Pin position', 'Right');
  await expect(group('Droop')).toBeVisible();
  await pick('Droop', 'Droops');
  await dlg.locator('[data-pin-at-choice]').screenshot({ path: `${OUT_DIR}/dialog-pin-position.png` });
  await dlg.locator('[data-droop-choice]').screenshot({ path: `${OUT_DIR}/dialog-droop.png` });
  await dlg.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(dlg).toHaveCount(0);
  // On the chosen side, and drooping already while editing (Task 194: the same in both modes).
  await expect(node(page, f.id('dialog')).locator('.note-shape')).toHaveAttribute('data-note-pin-at', 'right');
  // Measured once the dialog has gone and the note has been measured in its new shape (a read in the same frame as
  // the shape change can see the note's first, unmeasured box).
  await flourishesDone(page);
  const tfEdit = await node(page, f.id('dialog')).locator('.entry-container').evaluate((el) => getComputedStyle(el).transform);
  expect(tfEdit).not.toBe('none');
  await page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: 'Save' }).click();
  await page.locator('[aria-label="Exit edit mode"]').click();
  await expect(page.locator('[aria-label="Enter edit mode"]')).toBeVisible();
  const tile = (await readDashboard(page, f.dashId)).tabs[0].items.find((c) => c.id === f.id('dialog'))!;
  // What the Pinned shape shows is saved; the tail and fold set under the other shapes are hidden by it, so the save
  // drops them and says so (decision 4).
  expect(tile.note).toMatchObject({ shape: 'pinned', notePinAt: 'right', noteDroop: true });
  expect(tile.note).not.toHaveProperty('noteTail');
  expect(tile.note).not.toHaveProperty('noteFold');
  // In view mode, it droops (a Right pin: anticlockwise), exactly as it did while editing.
  const tf = await node(page, f.id('dialog')).locator('.entry-container').evaluate((el) => getComputedStyle(el).transform);
  expect(tf).toBe(tfEdit);
  const m = tf.match(/matrix\(([^)]+)\)/)!;
  const [a, b] = m[1].split(',').map(Number);
  expect((Math.atan2(b, a) * 180) / Math.PI).toBeCloseTo(-3, 1);
});
