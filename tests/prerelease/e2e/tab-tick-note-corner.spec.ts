import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, releaseEditLeases, flourishesDone } from '../helpers';

// Task 137 (owner checklist, 2026-11-23), end to end in Chromium:
// A. "consistent everywhere except on tabs": a tab's tick box sits INSIDE the tab's top-left corner, by the same
//    rule as tiles, notes and folders (handleFit tickInset: 2 px for a 48 px tab; on the open tab, past its 2 px
//    sides and 4 px top strip), and the tab's icon and name start clear of it (--tick-room), the same in view and
//    edit mode (the tab row keeps its width). Checked on the open tab, coloured tabs, tabs with icons, at the Small
//    and Large text sizes, on a narrow window's tab rail (720 px) and on a phone's (view mode only: a phone has no
//    edit mode); ticking (tick box and Ctrl-click), the ticked ring, the edit handle and the keyboard focus ring
//    still work.
// B. "tiles, folders all have rounded corners": every paper note (Sticky, Pinned, Taped with its tape anywhere, Index
//    card) has the Rounded corner (8 px, --rounded-radius) on every corner (Sticky's folded bottom-right excepted), and
//    its box (its selection and focus rings) the same; Speech and Thought bubbles keep their own.
// Screenshots go to design/feedback/task-137/.

const OUT = '../../design/feedback/task-137';
let seq = 0;
const made: string[] = [];
type Child = Record<string, unknown>;

const PAPER: [string, Child][] = [
  ['sticky', {}], ['pinned', {}], ['pinned', { pin: 'tack' }], ['taped', {}], ['taped', { tape: 'top-corners' }], ['taped', { tape: 'corners' }], ['index-card', {}]
];
const BUBBLES = ['speech', 'thought'];

async function importDash(page: Page, context: BrowserContext) {
  const p = `ttn${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const cfg = await (await page.request.get('/api/config')).json();
  const notes: Child[] = [];
  [...PAPER, ...BUBBLES.map((s) => [s, {}] as [string, Child])].forEach(([shape, extra], i) =>
    notes.push({
      id: id(`n${i}`), kind: 'tile', type: 'note', name: `${shape} note`, url: '', description: 'Some body text here.', openMode: 'newtab',
      size: 'large', order: i, shape, placement: { x: (i % 5) * 9, y: Math.floor(i / 5) * 9, w: 8, h: 8 }, ...extra
    })
  );
  const tile = (k: string): Child => ({ id: id(k), kind: 'tile', type: 'link', name: 'Alpha', url: `https://${k}.example.lan/`, icon: 'mdi:lan', openMode: 'newtab', size: 'medium', order: 0, placement: { x: 0, y: 0, w: 4, h: 4 } });
  const tabs: Child[] = [
    { key: 'main', name: 'Notes', children: notes },
    { key: 'col', name: 'Coloured', color: '#c2410c', children: [tile('c1')] },
    { key: 'ico', name: 'Icon', icon: 'mdi:home', children: [tile('i1')] },
    { key: 'both', name: 'Both', icon: 'mdi:lan', color: '#2563eb', children: [tile('b1')] },
    { key: 'long', name: 'A much longer tab name', children: [tile('l1')] }
  ];
  const dash = {
    id: id('dash'), name: `Corners ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
    tabs: tabs.map(({ key, children, ...t }, i) => ({ id: id(key as string), order: i, ...t, root: { columns: 48, children } }))
  };
  const doc = { format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard', config: { layoutVersion: cfg.layoutVersion, dashboards: [dash] } };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'ttn.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  made.push(dash.id);
  return { path: `/${p}`, id, tabIds: tabs.map((t) => id(t.key as string)) };
}

test.afterEach(async ({ page, context }) => {
  await releaseEditLeases(page);
  while (made.length) {
    const id = made.pop()!;
    const cfg = await (await page.request.get('/api/config')).json();
    const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
    expect(typeof rev, `cleanup: dashboard ${id} has a revision`).toBe('number');
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, { headers: { 'X-CSRF-Token': await getCsrfToken(context) } });
    expect(r.ok(), `cleanup: delete dashboard ${id}: ${r.status()}`).toBeTruthy();
  }
});

const tabEl = (page: Page, id: string) => page.locator(`[data-tab-button="${id}"]`);
const tabTick = (page: Page, id: string) => tabEl(page, id).locator('xpath=..').locator(':scope > [data-tick-box]');

/** Every tab's box, its icon's and name's left, and (edit mode) its tick box's and edit handle's boxes. */
function measureTabs(page: Page) {
  return page.evaluate(() =>
    [...document.querySelectorAll<HTMLElement>('[data-dashboard-tabs] [data-tab-button]')].map((t) => {
      const box = (e: Element | null | undefined) => {
        if (!e) return null;
        const r = e.getBoundingClientRect();
        return { left: r.left, top: r.top, right: r.right, bottom: r.bottom, width: r.width, height: r.height };
      };
      const c = t.parentElement!;
      return {
        id: t.getAttribute('data-tab-button')!, active: t.classList.contains('active'), tab: box(t)!,
        icon: box(t.querySelector('.tab-icon-backing')), name: box(t.querySelector('.tab-name'))!,
        tick: box(c.querySelector(':scope > [data-tick-box]')), handle: box(c.querySelector(':scope > [data-edit-handle], :scope > .edit-handle'))
      };
    })
  );
}

const RUNS: { label: string; width: number; height: number; text: 'small' | 'medium' | 'large' }[] = [
  { label: 'desktop', width: 1280, height: 1000, text: 'medium' },
  { label: 'small-text', width: 1280, height: 1000, text: 'small' },
  { label: 'large-text', width: 1280, height: 1000, text: 'large' },
  { label: 'narrow', width: 720, height: 900, text: 'medium' }
];

for (const run of RUNS) {
  test(`${run.label}: a tab's tick box is inside its top-left corner, its icon and name clear of it, the row the same width in both modes`, async ({ page, context }) => {
    test.setTimeout(60_000);
    await page.addInitScript((t) => localStorage.setItem('hops_text_size', t), run.text);
    await page.setViewportSize({ width: run.width, height: run.height });
    const f = await importDash(page, context);
    const errors: string[] = [];
    page.on('pageerror', (e) => errors.push(e.message));
    await page.goto(f.path);
    await expect(tabEl(page, f.tabIds[0])).toBeVisible();
    await flourishesDone(page);
    const view = await measureTabs(page);
    expect(view.length).toBe(5);

    await page.locator('[aria-label="Enter edit mode"]').click();
    await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
    await flourishesDone(page);
    const edit = await measureTabs(page);

    const problems: string[] = [];
    for (const t of edit) {
      const v = view.find((x) => x.id === t.id)!;
      // The same width and the same icon and name place in view and edit mode.
      if (Math.abs(v.tab.width - t.tab.width) > 0.5) problems.push(`${t.id}: ${v.tab.width} wide in view mode, ${t.tab.width} in edit mode`);
      if (Math.abs((v.name.left - v.tab.left) - (t.name.left - t.tab.left)) > 0.5) problems.push(`${t.id}: its name moves when edit mode turns on`);
      if (!t.tick || !t.handle) { problems.push(`${t.id}: no tick box or edit handle`); continue; }
      const dx = t.tick.left - t.tab.left, dy = t.tick.top - t.tab.top;
      // The open tab: past its 2 px sides and its 4 px top strip, the same 1 px gap.
      const want = t.active ? { x: 3, y: 5 } : { x: 2, y: 2 };
      if (Math.abs(t.tick.width - 24) > 0.5 || Math.abs(t.tick.height - 24) > 0.5) problems.push(`${t.id}: tick box ${t.tick.width}x${t.tick.height}`);
      // Inside its top-left corner, at the one inset (above), never on the edge.
      if (Math.abs(dx - want.x) > 0.6 || Math.abs(dy - want.y) > 0.6) problems.push(`${t.id}${t.active ? ' (open)' : ''}: tick at (${dx.toFixed(1)}, ${dy.toFixed(1)}), want (${want.x}, ${want.y})`);
      if (dx < 2 || dy < 2 || t.tick.right > t.tab.right || t.tick.bottom > t.tab.bottom) problems.push(`${t.id}: tick not inside with a 2 px inset`);
      // The icon and name start clear of it.
      const first = t.icon ? t.icon.left : t.name.left;
      if (first < t.tick.right) problems.push(`${t.id}: its ${t.icon ? 'icon' : 'name'} starts at ${(first - t.tab.left).toFixed(1)}, before the tick's right (${(t.tick.right - t.tab.left).toFixed(1)})`);
      if (t.name.left < t.tick.right) problems.push(`${t.id}: its name starts before the tick's right`);
      // The edit handle: inside the tab's top-right part, right of the name.
      if (t.handle.right > t.tab.right + 0.5 || t.handle.left < t.name.right - 0.5) problems.push(`${t.id}: edit handle at ${t.handle.left - t.tab.left}..${t.handle.right - t.tab.left}`);
    }
    expect(problems).toEqual([]);
    expect(edit.filter((t) => t.active).length, 'one open tab').toBe(1);
    expect(edit.filter((t) => t.icon).length, 'tabs with icons').toBe(2);

    // Ticking still works: its tick box (on hover), and Ctrl-click; the ticked ring is drawn; nothing switches tab.
    const [a, b] = [f.tabIds[1], f.tabIds[2]];
    await tabTick(page, a).scrollIntoViewIfNeeded();
    await tabEl(page, a).hover();
    await tabTick(page, a).click();
    await expect(tabTick(page, a)).toHaveAttribute('aria-checked', 'true');
    await tabEl(page, b).click({ modifiers: ['ControlOrMeta'] });
    await expect(tabTick(page, b)).toHaveAttribute('aria-checked', 'true');
    await expect(tabEl(page, f.tabIds[0])).toHaveAttribute('aria-selected', 'true');
    const ring = await tabEl(page, a).evaluate((t) => {
      const cs = getComputedStyle(t.parentElement!, '::after');
      return { ticked: t.parentElement!.classList.contains('ticked'), border: cs.borderTopWidth, radius: cs.borderTopLeftRadius };
    });
    expect(ring.ticked).toBe(true);
    expect(ring.border).toBe('3px');
    // The ticked tick box is still at its spot (ticking never moves it).
    const after = (await measureTabs(page)).find((t) => t.id === a)!;
    expect(Math.abs(after.tick!.left - after.tab.left - 2), 'ticked: still 2 px in').toBeLessThanOrEqual(0.6);
    // Its keyboard focus ring shows (the open tab's: the row is one Tab stop, its tick box after the tab).
    const open = f.tabIds[0];
    await tabTick(page, open).focus();
    await page.keyboard.press('Shift+Tab');
    await page.keyboard.press('Tab');
    const focus = await tabTick(page, open).evaluate((e) => ({ focused: e.matches(':focus-visible'), style: getComputedStyle(e).outlineStyle, opacity: getComputedStyle(e).opacity }));
    expect(focus).toEqual({ focused: true, style: 'solid', opacity: '1' });
    // The edit handle opens the tab's dialog.
    await tabEl(page, f.tabIds[3]).hover();
    const bar = page.locator('[data-dashboard-tabs]');
    await page.screenshot({ path: `${OUT}/tabs-${run.label}.png`, clip: await clipOf(page, bar) });
    await tabEl(page, f.tabIds[3]).locator('xpath=..').locator(':scope > .edit-handle, :scope > [data-edit-handle]').click();
    await expect(page.getByRole('dialog')).toBeVisible();
    await page.keyboard.press('Escape');
    expect(errors).toEqual([]);
  });
}

// A phone shows dashboards only (no edit mode, Task 92): its tab rail keeps the same room at the tab's left, so a tab
// looks the same as on a desktop in view mode.
test('phone: the tab rail\'s tabs keep the tick room at their left (view mode)', async ({ page, context }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const f = await importDash(page, context);
  await page.goto(f.path);
  await expect(tabEl(page, f.tabIds[0])).toBeVisible();
  await flourishesDone(page);
  const tabs = await measureTabs(page);
  expect(tabs.length).toBe(5);
  for (const t of tabs) {
    const edge = t.active ? 2 : 1;
    expect(Math.abs((t.icon ?? t.name).left - t.tab.left - (edge + 30)), `${t.id}: its icon or name starts after the tick room`).toBeLessThanOrEqual(0.6);
  }
  await page.screenshot({ path: `${OUT}/tabs-phone.png`, clip: await clipOf(page, page.locator('[data-dashboard-tabs]')) });
});

async function clipOf(page: Page, el: ReturnType<Page['locator']>) {
  const b = (await el.boundingBox())!;
  const vw = page.viewportSize()!.width;
  return { x: 0, y: Math.max(0, b.y - 12), width: vw, height: b.height + 24 };
}

/**
 * Each note's paper corners (px), measured on its drawn paper: along each corner's diagonal, how far in the fill
 * starts gives the outer radius (r(1 − 1/√2) in from the edge line, plus its half pixel). Its box's own corner too.
 */
function measureNotes(page: Page) {
  return page.evaluate(() =>
    [...document.querySelectorAll<HTMLElement>('.tab-canvas .entry-note')].map((n) => {
      const shape = n.getAttribute('data-note-shape') ?? 'plain';
      const path = n.querySelector<SVGPathElement>('path.paper');
      const out: Record<string, number> = {};
      if (path) {
        const b = path.getBBox();
        const corners: Record<string, [number, number, number, number]> = {
          tl: [b.x, b.y, 1, 1], tr: [b.x + b.width, b.y, -1, 1], bl: [b.x, b.y + b.height, 1, -1], br: [b.x + b.width, b.y + b.height, -1, -1]
        };
        for (const [k, [x, y, sx, sy]] of Object.entries(corners)) {
          let t = 0;
          while (t < 20 && !path.isPointInFill(new DOMPoint(x + sx * t, y + sy * t))) t += 0.02;
          out[k] = Math.round((t / (1 - Math.SQRT1_2) + 0.5) * 10) / 10;
        }
      }
      const cs = getComputedStyle(n);
      return { shape, name: n.getAttribute('aria-label') ?? '', corners: out, box: parseFloat(cs.borderTopLeftRadius), tape: n.querySelector('[data-note-tape]')?.getAttribute('data-note-tape') ?? null };
    })
  );
}

test('every paper note has the Rounded corner (8 px) on its paper and its box; the bubbles keep their own', async ({ page, context }) => {
  test.setTimeout(60_000);
  await page.setViewportSize({ width: 1280, height: 1100 });
  const f = await importDash(page, context);
  const errors: string[] = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.goto(f.path);
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
  await flourishesDone(page);
  const notes = await measureNotes(page);
  const problems: string[] = [];
  const paper = notes.filter((n) => ['sticky', 'pinned', 'taped', 'index-card'].includes(n.shape));
  expect(paper.length, 'paper notes').toBe(PAPER.length);
  for (const n of paper) {
    for (const [k, r] of Object.entries(n.corners)) {
      if (n.shape === 'sticky' && k === 'br') continue; // its fold
      if (Math.abs(r - 8) > 1) problems.push(`${n.shape}${n.tape ? ` (${n.tape})` : ''} ${k}: paper corner ${r} px`);
    }
    if (n.box !== 8) problems.push(`${n.shape}: its box's corner is ${n.box} px`);
  }
  // Sticky's bottom-right is its fold: cut straight across, far further in than any rounded corner.
  const sticky = paper.find((n) => n.shape === 'sticky')!;
  expect(sticky.corners.br, 'the sticky note\'s fold').toBeGreaterThan(20);
  for (const n of notes.filter((x) => BUBBLES.includes(x.shape))) if (n.box !== 12) problems.push(`${n.shape}: its box's corner changed to ${n.box}`);
  expect(problems).toEqual([]);

  // A ticked paper note: its selection ring (the box's edge and shadow) takes the same 8 px corner.
  const first = page.locator('.tab-canvas [data-node-id]').filter({ has: page.locator('[data-note-shape="sticky"]') }).first();
  await first.hover();
  await first.locator(':scope > [data-tick-box]').click();
  await expect(first.locator(':scope > [data-tick-box]')).toHaveAttribute('aria-checked', 'true');
  await page.mouse.move(1, 1);
  await flourishesDone(page);
  await page.screenshot({ path: `${OUT}/notes-edit.png`, clip: { x: 0, y: 0, width: 1280, height: 1100 } });
  expect(errors).toEqual([]);
});

// The owner's own view: the Sample's Home and Look tabs, editing on.
test('the Sample, Home and Look tabs, editing on: tab ticks in their corners, paper notes rounded (screenshots)', async ({ page }) => {
  test.setTimeout(60_000);
  await page.setViewportSize({ width: 1280, height: 1400 });
  await page.goto('/sample');
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
  await flourishesDone(page);
  const tabs = await measureTabs(page);
  for (const t of tabs) {
    expect(t.tick, `${t.id}: tick box`).not.toBeNull();
    expect(t.tick!.left - t.tab.left, `${t.id}: tick left inset`).toBeGreaterThanOrEqual(2);
    expect(t.tick!.top - t.tab.top, `${t.id}: tick top inset`).toBeGreaterThanOrEqual(2);
    expect(t.name.left, `${t.id}: name clear of the tick`).toBeGreaterThanOrEqual(t.tick!.right);
  }
  await page.locator('[data-dashboard-tabs] [data-tab-button]').first().hover();
  await page.screenshot({ path: `${OUT}/sample-home-edit.png`, clip: { x: 0, y: 0, width: 1280, height: 1000 } });
  await page.getByRole('tab', { name: 'Switch to Look tab' }).click();
  await flourishesDone(page);
  const notes = (await measureNotes(page)).filter((n) => ['sticky', 'pinned', 'taped', 'index-card'].includes(n.shape));
  expect(notes.length, 'the Look tab\'s paper notes').toBeGreaterThanOrEqual(5);
  for (const n of notes) for (const [k, r] of Object.entries(n.corners)) if (!(n.shape === 'sticky' && k === 'br')) expect(Math.abs(r - 8), `${n.shape} ${k}: ${r}`).toBeLessThanOrEqual(1);
  await page.locator('[data-dashboard-tabs] [data-tab-button]').last().hover();
  await page.screenshot({ path: `${OUT}/sample-look-edit.png`, fullPage: true });
});
