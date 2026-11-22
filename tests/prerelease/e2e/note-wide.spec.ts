import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, flourishesDone } from '../helpers';

// Task 108 in a REAL browser: a note on a tab is made wide by dragging its right edge (the folder's width
// handle); its height follows its text, the neighbour it grows over moves aside, and the SAVED layout has
// the new box. A note's dialog has a Look: picking a shape and saving draws it and stores it.

const made: string[] = [];
test.afterEach(async ({ page, context }) => {
  while (made.length) {
    const id = made.pop()!;
    const cfg = await (await page.request.get('/api/config')).json();
    const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
      headers: { 'X-CSRF-Token': await getCsrfToken(context) }
    });
    expect(r.ok(), `cleanup ${id}: ${r.status()}`).toBeTruthy();
  }
});

const body = 'A note that is made wide by dragging its right edge. Its height follows its text, so it is just tall enough.';

async function importNotes(page: Page, context: BrowserContext) {
  const p = `nw${Date.now().toString(36)}`;
  const cfg = await (await page.request.get('/api/config')).json();
  const dash = {
    id: `${p}-dash`, name: `wide ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
    tabs: [{ id: `${p}-tab`, name: 'Main', order: 0, root: { columns: 48, children: [
      { id: `${p}-note`, kind: 'tile', type: 'note', name: 'Wide note', url: '', description: body, openMode: 'newtab',
        size: 'medium', order: 0, placement: { x: 0, y: 0, w: 4, h: 4 } },
      { id: `${p}-link`, kind: 'tile', type: 'link', name: 'Neighbour', url: 'https://neighbour.example.lan/', icon: 'mdi:lan',
        openMode: 'newtab', size: 'medium', order: 1, placement: { x: 12, y: 0, w: 4, h: 4 } }
    ] } }]
  };
  const doc = {
    format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard',
    config: { layoutVersion: cfg.layoutVersion, dashboards: [dash] }
  };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'wide.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  made.push(dash.id);
  return { path: `/${p}`, dashId: dash.id, id: (s: string) => `${p}-${s}` };
}

const node = (page: Page, id: string) => page.locator(`.tab-canvas [data-node-id="${id}"]`).first();

async function saveDraft(page: Page) {
  const save = page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: /Save/ });
  await expect(save).toBeEnabled();
  const saved = page.waitForResponse((r) => r.request().method() === 'PUT' && /\/api\/dashboards\//.test(r.url()));
  await save.click();
  const r = await saved;
  expect(r.status(), await r.text()).toBe(200);
}

async function savedTiles(page: Page, dashId: string) {
  const d = (await (await page.request.get('/api/config')).json()).dashboards.find((x: { id: string }) => x.id === dashId);
  return d.tabs[0].root.children as { id: string; shape?: string; placement: { x: number; y: number; w: number; h: number } }[];
}

test('drag a note\'s right edge to make it wide: its height follows its text, the neighbour moves aside, and it is saved', async ({ page, context }) => {
  await page.setViewportSize({ width: 1920, height: 1000 });
  const f = await importNotes(page, context);
  const errors: string[] = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.goto(f.path);
  await expect(node(page, f.id('note'))).toBeVisible();
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();

  const n = node(page, f.id('note'));
  // The note has only the width handle; the link tile has none.
  await expect(n.locator(':scope > [data-resize]')).toHaveCount(1);
  await expect(n.locator(':scope > [data-resize="right"]')).toHaveAttribute('aria-label', 'Drag to change width of Wide note');
  await expect(node(page, f.id('link')).locator('[data-resize]')).toHaveCount(0);

  await flourishesDone(page);
  const b0 = (await n.boundingBox())!;
  const cell = b0.width / 4;
  const h = (await n.locator(':scope > [data-resize="right"]').boundingBox())!;
  const x0 = h.x + h.width / 2, y0 = h.y + h.height / 2;
  await page.mouse.move(x0, y0);
  await page.mouse.down();
  for (let i = 1; i <= 20; i++) {
    await page.mouse.move(x0 + (26 * cell * i) / 20, y0);
    await page.waitForTimeout(16);
  }
  await page.waitForTimeout(120);
  await expect(page.locator('.drag-layer .target')).toBeVisible();
  await page.mouse.up();
  await saveDraft(page);

  const tiles = await savedTiles(page, f.dashId);
  const note = tiles.find((t) => t.id === f.id('note'))!;
  const link = tiles.find((t) => t.id === f.id('link'))!;
  expect(note.placement.x).toBe(0);
  expect(note.placement.w).toBe(30);
  // Its height follows its text (counted so that it fits down to a 1280 px screen): a few rows for a heading
  // and a line of text, never more than its old square here.
  expect(note.placement.h).toBeGreaterThanOrEqual(2);
  expect(note.placement.h).toBeLessThanOrEqual(4);
  // The neighbour it grew over moved directly below it.
  expect(link.placement.y).toBeGreaterThanOrEqual(note.placement.y + note.placement.h);

  // Drawn at that box, with all its text inside it.
  await flourishesDone(page);
  const b1 = (await n.boundingBox())!;
  expect(Math.abs(b1.width - 30 * cell)).toBeLessThanOrEqual(2);
  expect(Math.abs(b1.height - note.placement.h * cell)).toBeLessThanOrEqual(2);
  const face = n.locator('.entry');
  await expect(face).toHaveClass(/wide-note/);
  const bodyEl = face.locator('.note-body');
  await expect(bodyEl).toHaveText(body);
  const bb = (await bodyEl.boundingBox())!;
  expect(bb.y + bb.height).toBeLessThanOrEqual(b1.y + b1.height + 1);
  expect(errors).toEqual([]);
});

test('pick a note shape in its dialog: it is drawn, and saved', async ({ page, context }) => {
  const f = await importNotes(page, context);
  const errors: string[] = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.goto(f.path);
  await page.locator('[aria-label="Enter edit mode"]').click();
  await node(page, f.id('note')).dblclick();
  const dlg = page.getByRole('dialog', { name: 'Edit note: Wide note' });
  const look = dlg.getByRole('radiogroup', { name: 'Look' });
  await expect(look.getByRole('radio')).toHaveCount(7);
  await expect(look.getByRole('radio', { name: 'Plain' })).toBeChecked();
  await look.getByText('Sticky note', { exact: true }).click();
  await expect(look.getByRole('radio', { name: 'Sticky note' })).toBeChecked();
  await dlg.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(dlg).toHaveCount(0);

  const face = node(page, f.id('note')).locator('.entry');
  await expect(face).toHaveAttribute('data-note-shape', 'sticky');
  await expect(face.locator('.note-shape[data-note-shape="sticky"] path.paper')).toHaveCount(1);
  await saveDraft(page);
  expect((await savedTiles(page, f.dashId)).find((t) => t.id === f.id('note'))!.shape).toBe('sticky');

  // After a reload, in view mode, it is still a sticky note: yellow paper with its text on it.
  await page.reload();
  const viewFace = node(page, f.id('note')).locator('.entry');
  await expect(viewFace).toHaveAttribute('data-note-shape', 'sticky');
  const fill = await viewFace.locator('path.paper').evaluate((el) => getComputedStyle(el).fill);
  expect(fill).toBe('rgb(253, 230, 138)');
  await expect(viewFace.locator('.note-title')).toHaveText('Wide note');
  expect(errors).toEqual([]);
});

test('Task 111: pick a round pin in a colour, and tape on all corners: each is drawn, saved, and still there after a reload', async ({ page, context }) => {
  // Editing needs a window 720 px or wider (Task 109).
  await page.setViewportSize({ width: 1280, height: 900 });
  const f = await importNotes(page, context);
  const errors: string[] = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.goto(f.path);
  await page.locator('[aria-label="Enter edit mode"]').click();
  await node(page, f.id('note')).dblclick();
  let dlg = page.getByRole('dialog', { name: 'Edit note: Wide note' });
  const look = dlg.getByRole('radiogroup', { name: 'Look' });
  // No Pin or Tape choice until the shape needs one.
  await expect(dlg.getByRole('radiogroup', { name: 'Pin' })).toHaveCount(0);
  await look.getByText('Pinned note', { exact: true }).click();
  const pins = dlg.getByRole('radiogroup', { name: 'Pin' });
  await expect(pins.getByRole('radio')).toHaveCount(4);
  await expect(pins.getByRole('radio', { name: 'Push pin' })).toBeChecked();
  await pins.getByText('Round pin', { exact: true }).click();
  await dlg.locator('[data-pin-colour-choice]').getByRole('button', { name: 'Blue', exact: true }).click();
  await dlg.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(dlg).toHaveCount(0);
  const face = node(page, f.id('note')).locator('.entry');
  await expect(face.locator('.note-pin')).toHaveAttribute('data-pin', 'round');
  await saveDraft(page);
  let saved = (await savedTiles(page, f.dashId)).find((t) => t.id === f.id('note')) as Record<string, unknown>;
  expect([saved.shape, saved.pin, saved.pinColor]).toEqual(['pinned', 'round', '#3b82f6']);

  await page.reload();
  let viewFace = node(page, f.id('note')).locator('.entry');
  await expect(viewFace.locator('.note-pin')).toHaveAttribute('data-pin', 'round');
  await expect(viewFace.locator('.note-pin')).toHaveAttribute('data-pin-colour', '#3b82f6');
  await expect(viewFace.locator('.note-pin path.pin-needle')).toHaveCount(1);

  // Now tape on all corners.
  await page.locator('[aria-label="Enter edit mode"]').click();
  await node(page, f.id('note')).dblclick();
  dlg = page.getByRole('dialog', { name: 'Edit note: Wide note' });
  await dlg.getByRole('radiogroup', { name: 'Look' }).getByText('Taped note', { exact: true }).click();
  await expect(dlg.getByRole('radiogroup', { name: 'Pin' })).toHaveCount(0);
  const tapes = dlg.getByRole('radiogroup', { name: 'Tape' });
  await expect(tapes.getByRole('radio', { name: 'Top', exact: true })).toBeChecked();
  await tapes.getByText('All corners', { exact: true }).click();
  await dlg.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(dlg).toHaveCount(0);
  await saveDraft(page);
  saved = (await savedTiles(page, f.dashId)).find((t) => t.id === f.id('note')) as Record<string, unknown>;
  // The pin is kept for when the note is pinned again.
  expect([saved.shape, saved.tape, saved.pin, saved.pinColor]).toEqual(['taped', 'corners', 'round', '#3b82f6']);

  await page.reload();
  viewFace = node(page, f.id('note')).locator('.entry');
  await expect(viewFace.locator('.note-shape')).toHaveAttribute('data-note-tape', 'corners');
  await expect(viewFace.locator('path.tape')).toHaveCount(4);
  // The tape never covers the note's text.
  const shapeBox = (await viewFace.locator('.note-shape').boundingBox())!;
  const title = (await viewFace.locator('.note-title').boundingBox())!;
  expect(title.y - shapeBox.y).toBeGreaterThan(8);
  expect(errors).toEqual([]);
});

test('Task 111 fix round 2: a Medium note with tape on all corners holds the same text as a plain one, with no More…', async ({ page, context }) => {
  const p = `nt${Date.now().toString(36)}`;
  const cfg = await (await page.request.get('/api/config')).json();
  const text = 'Some text on the note, a line or two of it.';
  const looks: [string, Record<string, unknown>][] = [['plain', {}], ['top', { shape: 'taped', tape: 'top' }], ['topc', { shape: 'taped', tape: 'top-corners' }], ['all', { shape: 'taped', tape: 'corners' }]];
  const dash = {
    id: `${p}-dash`, name: `tape ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
    tabs: [{ id: `${p}-tab`, name: 'Main', order: 0, root: { columns: 48, children: looks.map(([id, look], i) => ({
      id: `${p}-${id}`, kind: 'tile', type: 'note', name: 'Medium', url: '', description: text, openMode: 'newtab',
      size: 'medium', order: i, placement: { x: i * 5, y: 0, w: 4, h: 4 }, ...look })) } }]
  };
  const doc = { format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard', config: { layoutVersion: cfg.layoutVersion, dashboards: [dash] } };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'tape.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  made.push(dash.id);
  for (const width of [1920, 1280]) {
    await page.setViewportSize({ width, height: 900 });
    await page.goto(`/${p}`);
    await flourishesDone(page);
    // Wait for the overflow check: at 1280 a Medium note is too small to draw its body, so a plain one shows More….
    await expect(node(page, `${p}-plain`).getByTestId('note-more')).toHaveCount(width === 1280 ? 1 : 0);
    const more = async (id: string) => node(page, `${p}-${id}`).getByTestId('note-more').isVisible();
    // Tape on all corners keeps only a small room at the bottom: the note holds what a plain note holds.
    const plain = await more('plain');
    for (const [id] of looks) expect(await more(id), `${id} at ${width}`).toBe(plain);
    // At 1920 the text fits: no More… on any of them.
    expect(plain).toBe(width === 1280);
  }
});

test('a note whose text does not fit says so: it fades out, and More… shows all of it (fix round 1)', async ({ page, context }) => {
  await page.setViewportSize({ width: 1920, height: 900 });
  const f = await importNotes(page, context);
  const errors: string[] = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.goto(f.path);
  // The square Medium note holds far less than its text: it fades out at the bottom.
  const n = node(page, f.id('note'));
  await expect(n.locator('[data-note-text]')).toHaveClass(/overflowing/);
  const more = n.getByTestId('note-more');
  await expect(more).toBeVisible();
  const mb = (await more.boundingBox())!, nb = (await n.boundingBox())!;
  expect(mb.x + mb.width).toBeLessThanOrEqual(nb.x + nb.width + 1);
  expect(mb.y + mb.height).toBeLessThanOrEqual(nb.y + nb.height + 1);
  await more.click();
  const dlg = page.getByRole('dialog', { name: 'Wide note' });
  await expect(dlg.getByTestId('note-full-text')).toHaveText(body);
  await page.keyboard.press('Escape');
  await expect(dlg).toHaveCount(0);
  // On a 1280 px screen the same note is too small to draw its body at all: More… still says there is more.
  await page.setViewportSize({ width: 1280, height: 900 });
  await expect(n.locator('.note-body')).toHaveCount(0);
  await expect(n.getByTestId('note-more')).toBeVisible();
  expect(errors).toEqual([]);
});

// Task 110 (owner BN2), Task 120 (the corner badge): in edit mode a note's tick box sits in the same place on every
// shape, with or without an icon, at every size and wide: a plain note's, the badge on its top-left corner (within
// 2 px, measured from the tile's outer box). Its edit handle too. Screenshots of every shape with the tick showing go
// to design/feedback/task-110/.
const SHAPES = ['plain', 'speech', 'thought', 'sticky', 'pinned', 'taped', 'index-card'];

async function importShapes(page: Page, context: BrowserContext) {
  const p = `ns${Date.now().toString(36)}`;
  const cfg = await (await page.request.get('/api/config')).json();
  const children: unknown[] = [];
  // (Row 0 left empty: a badge on the tab's top row is moved down clear of the selection bar above it, Task 120.)
  SHAPES.forEach((s, i) => {
    const shape = s === 'plain' ? {} : { shape: s };
    children.push({ id: `${p}-L-${s}`, kind: 'tile', type: 'note', name: `Large ${s}`, url: '', description: 'Some body text here.',
      openMode: 'newtab', size: 'large', order: i, ...shape, placement: { x: (i % 5) * 9, y: 1 + Math.floor(i / 5) * 9, w: 8, h: 8 } });
    children.push({ id: `${p}-I-${s}`, kind: 'tile', type: 'note', name: `Icon ${s}`, url: '', icon: 'mdi:lan', description: 'Body.',
      openMode: 'newtab', size: 'large', order: 10 + i, ...shape, placement: { x: (i % 5) * 9, y: 18 + Math.floor(i / 5) * 9, w: 8, h: 8 } });
    children.push({ id: `${p}-W-${s}`, kind: 'tile', type: 'note', name: `Wide ${s}`, url: '', description: 'Some body text here.',
      openMode: 'newtab', size: 'medium', order: 20 + i, ...shape, placement: { x: 0, y: 36 + i * 5, w: 20, h: 4 } });
    // Fix round 1: Small and Medium too, with and without an icon.
    children.push({ id: `${p}-S-${s}`, kind: 'tile', type: 'note', name: `Small ${s}`, url: '', description: 'Body text.',
      openMode: 'newtab', size: 'small', order: 30 + i, ...shape, placement: { x: i * 3, y: 72, w: 2, h: 2 } });
    children.push({ id: `${p}-SI-${s}`, kind: 'tile', type: 'note', name: `Small icon ${s}`, url: '', icon: 'mdi:lan', description: 'Body.',
      openMode: 'newtab', size: 'small', order: 40 + i, ...shape, placement: { x: 24 + i * 3, y: 72, w: 2, h: 2 } });
    children.push({ id: `${p}-M-${s}`, kind: 'tile', type: 'note', name: `Medium ${s}`, url: '', description: 'Some body text here.',
      openMode: 'newtab', size: 'medium', order: 50 + i, ...shape, placement: { x: i * 5, y: 75, w: 4, h: 4 } });
    children.push({ id: `${p}-MI-${s}`, kind: 'tile', type: 'note', name: `Medium icon ${s}`, url: '', icon: 'mdi:lan', description: 'Body.',
      openMode: 'newtab', size: 'medium', order: 60 + i, ...shape, placement: { x: i * 5, y: 80, w: 4, h: 4 } });
  });
  const dash = {
    id: `${p}-dash`, name: `shapes ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
    tabs: [{ id: `${p}-tab`, name: 'Main', order: 0, root: { columns: 48, children } }]
  };
  const doc = { format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard', config: { layoutVersion: cfg.layoutVersion, dashboards: [dash] } };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'shapes.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  made.push(dash.id);
  return { path: `/${p}`, id: (s: string) => `${p}-${s}` };
}

for (const theme of ['dark', 'light'] as const) {
  test(`${theme}: a note's tick box and edit handle sit where a plain note's do, on every shape, at Small, Medium, Large and wide (Task 110)`, async ({ page, context }) => {
    test.setTimeout(90_000);
    await page.addInitScript((t) => localStorage.setItem('hops_theme', t), theme);
    await page.setViewportSize({ width: 1920, height: 1100 });
    const f = await importShapes(page, context);
    await page.goto(f.path);
    await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
    await page.locator('[aria-label="Enter edit mode"]').click();
    await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
    await flourishesDone(page);
    const spot = async (id: string) => {
      const n = node(page, id);
      await n.scrollIntoViewIfNeeded();
      await n.hover();
      const nb = (await n.boundingBox())!;
      const tb = (await n.locator(':scope > [data-tick-box]').boundingBox())!;
      const hb = (await n.locator(':scope > [data-edit-handle]').boundingBox())!;
      // The tick from the left and top edges (the badge on the corner); the handle from the right and top edges.
      return { tl: tb.x - nb.x, tt: tb.y - nb.y, hr: nb.x + nb.width - (hb.x + hb.width), ht: hb.y - nb.y };
    };
    const groups: Record<string, string[]> = { L: ['L', 'I'], W: ['W'], S: ['S', 'SI'], M: ['M', 'MI'] };
    for (const kind of Object.keys(groups)) {
      const ref = await spot(f.id(`${kind}-plain`));
      for (const s of SHAPES) {
        for (const k of groups[kind]) {
          const got = await spot(f.id(`${k}-${s}`));
          for (const key of ['tl', 'tt', 'hr', 'ht'] as const) {
            expect(Math.abs(got[key] - ref[key]), `${theme} ${k}-${s} ${key}: ${got[key]} vs plain ${ref[key]}`).toBeLessThanOrEqual(2);
          }
        }
      }
    }
    // Tick the Large and wide notes (every other tick box then shows, unticked), then the screenshots.
    for (const kind of ['L', 'W', 'S', 'M']) for (const s of SHAPES) {
      const n = node(page, f.id(`${kind}-${s}`));
      await n.scrollIntoViewIfNeeded();
      await n.hover();
      await n.locator(':scope > [data-tick-box]').click();
      await expect(n.locator(':scope > [data-tick-box]')).toHaveAttribute('aria-checked', 'true');
    }
    await page.mouse.move(5, 5);
    await page.screenshot({ path: `../../design/feedback/task-110/note-ticks-${theme}.png`, fullPage: true });
  });
}
