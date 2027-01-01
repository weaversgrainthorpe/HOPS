import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, seedDashboard, storeFolderBox } from '../helpers';
import type { Folder, Item as WireItem } from '../../../frontend/src/lib/generated/wire';

// Owner ruling 2026-11-20 (Task 107), "Full name when viewing": in view mode a folder's name has the whole bar,
// as in 3.1 — no room kept at its end for the edit handle, no empty handle slot — and the − always shows, even
// on a folder stored below its minimum (whose warning counts for the bar). In edit mode the name shortens to make
// room for the edit handle, which shows on hover. Synthetic data; 1280 px wide, as the upgrade proof.

const made: string[] = [];

// The wire form (data rework §4.1), seeded through seedDashboard: a tab's 48-column grid; a folder's items are an
// ordered list with no placements.
const kid = (id: string, name: string, size: WireItem['size'] = 'small'): WireItem => ({
  id, kind: 'link', name, icon: 'mdi:lan', size,
  link: { url: `https://${name.toLowerCase()}.example.lan/`, openMode: 'newtab', statusCheck: false }
});

async function importDash(page: Page, context: BrowserContext) {
  const p = `fnv${Date.now().toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const d = await seedDashboard(page, context, `Folder names ${p}`, `/${p}`, [{
    id: id('tab'), name: 'Main', stopsStatusChecks: false, items: [
      {
        id: id('small'), kind: 'folder', name: 'Small, small items', size: 'small', placement: { x: 0, y: 0, w: 16, h: 12 },
        folder: { open: true, shape: 'rounded', showTitle: true, stopsStatusChecks: false, contentSize: 'small',
          items: [kid(id('a'), 'Alpha'), kid(id('b'), 'Beta')] }
      },
      {
        id: id('tight'), kind: 'folder', name: 'Tight', size: 'medium', placement: { x: 20, y: 0, w: 20, h: 16 },
        // A folder inside it, as the upgrade proof's b3-f: its minimum counts room for that folder open.
        folder: { open: true, shape: 'rounded', showTitle: true, stopsStatusChecks: false, contentSize: 'medium', items: [
          { id: id('inner'), kind: 'folder', name: 'Inner', size: 'medium',
            folder: { open: false, shape: 'rounded', showTitle: true, stopsStatusChecks: false, contentSize: 'medium',
              items: [kid(id('c'), 'Gamma', 'medium'), kid(id('d'), 'Delta', 'medium')] } },
          kid(id('e'), 'Epsilon', 'medium')
        ] }
      }
    ]
  }]);
  made.push(d.id);
  // 6 of 48 columns: 150 px at 1280, the upgrade proof's f-sm (3 of 3.1's 24); below a save's minimum, as an older
  // HOPS left it, so stored straight into the tables. Tight likewise at 6 x 12 (3 x 6 of 24).
  storeFolderBox(d.id, id('small'), 6, 10);
  storeFolderBox(d.id, id('tight'), 6, 12);
  return { path: d.path, id, dash: d.id };
}

/** Store `folderId` at w×8 cells of 48 (w 6: 150 px at 1280): below Medium's minimum (an old save). */
function storedTooSmall(dash: string, folderId: string, w = 6) {
  storeFolderBox(dash, folderId, w, 8);
}

test.afterEach(async ({ page, context }) => {
  await page.unrouteAll({ behavior: 'ignoreErrors' });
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

/** The bar as drawn: the name's room (its text box), the bar's content width, and where the − is. */
async function measure(page: Page, folderId: string) {
  return page.locator(`.tab-canvas [data-node-id="${folderId}"]`).first().evaluate((n) => {
    const bar = n.querySelector(':scope > .folder-header') as HTMLElement;
    const cs = getComputedStyle(bar);
    const content = bar.clientWidth - parseFloat(cs.paddingLeft) - parseFloat(cs.paddingRight);
    const text = bar.querySelector('.title-text') as HTMLElement;
    const ctl = bar.querySelector(':scope > .folder-controls') as HTMLElement;
    const slot = bar.querySelector(':scope > .handle-slot') as HTMLElement | null;
    const icon = bar.querySelector(':scope > .icon-slot') as HTMLElement | null;
    const shownW = (e: HTMLElement | null) => (e && getComputedStyle(e).display !== 'none' ? e.getBoundingClientRect().width : 0);
    // The tick box's unseen spacer, first in the bar (Task 134 part C), and the --tick-room it is made from.
    const before = getComputedStyle(bar, '::before');
    const spacerW = before.display !== 'none' && before.content !== 'none' ? parseFloat(before.width) || 0 : 0;
    const tickRoom = parseFloat(getComputedStyle(document.documentElement).getPropertyValue('--tick-room'));
    const remPx = parseFloat(getComputedStyle(document.documentElement).fontSize);
    const nr = n.getBoundingClientRect(), cr = ctl.getBoundingClientRect();
    return {
      content, gap: parseFloat(cs.columnGap) || 0, nameRoom: text.getBoundingClientRect().width,
      ctlShown: getComputedStyle(ctl).display !== 'none' && cr.width > 0, ctlW: cr.width, ctlInside: cr.right <= nr.right + 0.5,
      iconW: shownW(icon), spacerW, tickRoom, remPx, slotShown: !!slot && getComputedStyle(slot).display !== 'none',
      handleShown: !!slot?.querySelector('.edit-handle') && getComputedStyle(slot.querySelector('.edit-handle')!).opacity !== '0'
    };
  });
}

test.use({ viewport: { width: 1280, height: 800 } });

test('view mode: a small folder\'s name has the whole bar, as in 3.1, and its − shows; edit mode makes room for the handle', async ({ page, context }) => {
  const { path, id, dash } = await importDash(page, context);
  await page.goto(path);
  const folder = page.locator(`.tab-canvas [data-node-id="${id('small')}"]`).first();
  await expect(folder).toBeVisible();

  const v = await measure(page, id('small'));
  // 3.1's bar: [name, flex 1][gap][−]. The name's room is the bar's content less the − and one gap (and the icon
  // with its gap, if one is drawn): no end room for a handle, no empty slot's gap. Since Task 134 part C (owner
  // 2026-11-22, folder names make room) the bar starts with the tick box's unseen spacer and its gap, so the name
  // starts clear of the tick box: the folder's 1 px edge, the 1rem padding, the spacer and the 0.5rem gap make
  // --tick-room (30 px), so the spacer is 30 − 1 − 16 − 8 = 5 px, and with its gap it takes 13 px from the name.
  expect(v.spacerW, `the tick box's spacer is ${v.spacerW} px`).toBeCloseTo(v.tickRoom - 1 - v.remPx - 0.5 * v.remPx, 1);
  const want = v.content - v.spacerW - v.gap - v.ctlW - v.gap - (v.iconW ? v.iconW + v.gap : 0);
  expect(v.slotShown, 'view mode draws no handle slot').toBe(false);
  expect(Math.abs(v.nameRoom - want), `the name's room ${v.nameRoom.toFixed(1)} px, as in 3.1 ${want.toFixed(1)} px`).toBeLessThanOrEqual(1);
  expect(v.ctlShown, 'the − shows in view mode').toBe(true);
  expect(v.ctlInside, 'the − is inside the folder').toBe(true);
  await expect(folder.locator('.folder-controls button').first()).toBeVisible();

  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
  await folder.locator(':scope > .folder-header').hover();
  const e = await measure(page, id('small'));
  expect(e.slotShown, 'edit mode has the handle slot').toBe(true);
  await expect(folder.locator(':scope > .folder-header > .handle-slot .edit-handle')).toBeVisible();
  // The name shortens for the handle: by its reach (--handle-hang, 33.2 px) at least, less a pixel's rounding.
  expect(v.nameRoom - e.nameRoom, `edit mode's name room ${e.nameRoom.toFixed(1)} px vs view mode's ${v.nameRoom.toFixed(1)} px`).toBeGreaterThan(30);
});

test('view mode: a folder stored below its minimum keeps its − (its warning hides it only in edit mode)', async ({ page, context }) => {
  const { path, id, dash } = await importDash(page, context);
  storedTooSmall(dash, id('tight'));
  await page.goto(path);
  const folder = page.locator(`.tab-canvas [data-node-id="${id('tight')}"]`).first();
  await expect(folder).toBeVisible();
  // It is counted as holding a warning (the box's notes), as the upgrade proof's b3-f at its 3.1 size.
  await expect(folder.locator(':scope > .folder-header.w1')).toHaveCount(1);
  const v = await measure(page, id('tight'));
  expect(v.ctlShown, 'the − shows in view mode').toBe(true);
  expect(v.ctlInside, 'the − is inside the folder').toBe(true);
  expect(v.slotShown, 'view mode draws no handle slot').toBe(false);
  await expect(folder.locator('.title-text')).toHaveText('Tight');
  expect(await folder.locator('.title-text').evaluate((t) => t.scrollWidth <= t.clientWidth), '"Tight" is shown in full').toBe(true);

  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
  await folder.locator(':scope > .folder-header').hover();
  await expect(folder.locator(':scope > .folder-header > .handle-slot .edit-handle')).toBeVisible();
  // Edit mode only: its warning hides the − in this narrow bar (Task 107 kept that to edit mode; the folder's
  // menu has Minimise), and the name keeps its least width.
  const e = await measure(page, id('tight'));
  expect(e.ctlShown, 'edit mode: the − gives way to the warning').toBe(false);
  expect(e.nameRoom, 'edit mode: the name keeps some text').toBeGreaterThan(0);
});

/** How far the − ends inside the bar's content (its right edge to the bar's content edge; negative: in the padding). */
function ctlRightOf(minus: ReturnType<Page['locator']>) {
  return minus.evaluate((b) => {
    const bar = b.closest('.folder-header') as HTMLElement;
    const cs = getComputedStyle(bar);
    return bar.getBoundingClientRect().right - parseFloat(cs.paddingRight) - b.getBoundingClientRect().right;
  });
}

/** The name's close target as drawn: its box, whether it can be seen, and its focus ring. */
async function nameTarget(page: Page, folderId: string) {
  const t = page.locator(`.tab-canvas [data-node-id="${folderId}"] > .folder-header .title-close`).first();
  return t.evaluate((el) => {
    const r = el.getBoundingClientRect();
    const cs = getComputedStyle(el);
    return { w: r.width, h: r.height, visible: cs.visibility === 'visible', focusVisible: el.matches(':focus-visible'), outline: cs.outlineStyle, outlineW: parseFloat(cs.outlineWidth) };
  });
}

test('view mode: the name, a close button, keeps a 24 x 24 px target and a ring you can see, or leaves the Tab order to the −', async ({ page, context }) => {
  const { path, id, dash } = await importDash(page, context);
  // 5 of 48 cells (125 px at 1280; the name's least room beside the −); then 4 (100 px), too narrow for the
  // name's 24 px beside the red mark and the − (Task 117: it shrank to 0 px and stayed a Tab stop).
  storedTooSmall(dash, id('tight'), 5);
  await page.goto(path);
  const folder = page.locator(`.tab-canvas [data-node-id="${id('tight')}"]`).first();
  await expect(folder).toBeVisible();
  const close = folder.locator(':scope > .folder-header .title-close');
  const minus = folder.locator(':scope > .folder-header .folder-controls button').first();
  let v = await measure(page, id('tight'));
  expect(v.ctlShown && v.ctlInside, 'the − shows, inside the folder').toBe(true);
  // Task 145: the tick box's spacer gives way in view mode here, so the − stays inside the bar's content too.
  expect(await ctlRightOf(minus), 'the − ends inside the bar\'s content').toBeGreaterThanOrEqual(-0.5);
  // Keyboard focus: Tab from the − back to the name.
  await minus.focus();
  await page.keyboard.press('Shift+Tab');
  await expect(close).toBeFocused();
  const t = await nameTarget(page, id('tight'));
  expect(t.w, `the name's target is ${t.w.toFixed(1)} px wide`).toBeGreaterThanOrEqual(24);
  expect(t.h, `the name's target is ${t.h.toFixed(1)} px tall`).toBeGreaterThanOrEqual(24);
  expect(t.visible && t.focusVisible, 'the name is drawn and shows its focus ring').toBe(true);
  expect(t.outline, 'a solid ring').toBe('solid');
  expect(t.outlineW, 'a 2 px ring').toBeGreaterThanOrEqual(2);

  await page.unrouteAll({ behavior: 'ignoreErrors' });
  storedTooSmall(dash, id('tight'), 4);
  await page.goto(path);
  await expect(folder).toBeVisible();
  await expect(folder.locator(':scope > .folder-header.view-note')).toHaveCount(1);
  v = await measure(page, id('tight'));
  // The − (the same action, a 24 px target) stays where it was, inside the folder's content.
  expect(v.ctlShown, 'the − shows').toBe(true);
  expect(await ctlRightOf(minus), 'the − ends inside the bar\'s content').toBeGreaterThanOrEqual(-0.5);
  const n = await nameTarget(page, id('tight'));
  expect(n.visible, 'too narrow for 24 px: the name is not drawn').toBe(false);
  // The −, the close control there, names the folder (its accessible name and its hover text).
  await expect(minus).toHaveAttribute('aria-label', 'Minimise Tight');
  await expect(minus).toHaveAttribute('title', 'Minimise Tight');
  // Not a Tab stop then (nothing hidden can take focus), so no Tab stop has a ring you can't see.
  expect(await close.evaluate((el) => { (el as HTMLElement).focus(); return document.activeElement === el; }), 'the name takes no focus').toBe(false);
  await expect(folder).toHaveAttribute('aria-label', 'Tight folder');
});

// Task 9.60: turning edit mode on cuts no name. The handle's room is given up only while the handle shows, and the red
// note for a picture that can't be loaded gives way before the name does (as "max 4 × 2" does in a folder open in another).
const LOST_PICTURE = 'preset:smooth-blue.jpg';
const NAME = 'Empty rounded';

async function importNames(page: Page, context: BrowserContext) {
  const p = `fnw${Date.now().toString(36)}`;
  const folder = (fid: string, x: number, w: number, background?: Folder['background']): WireItem => ({
    id: `${p}-${fid}`, kind: 'folder', name: NAME, size: 'medium', placement: { x, y: 0, w, h: 8 },
    folder: { open: true, shape: 'rounded', showTitle: true, stopsStatusChecks: false, contentSize: 'medium', items: [], ...(background ? { background } : {}) }
  });
  const lost: Folder['background'] = { kind: 'picture', picture: LOST_PICTURE, opacity: 1, fit: 'cover' };
  const d = await seedDashboard(page, context, `Names ${p}`, `/${p}`, [{ id: `${p}-tab`, name: 'Main', stopsStatusChecks: false,
    items: [folder('plain', 0, 10), folder('lost', 12, 12, lost), folder('narrow', 26, 9, lost),
      { ...folder('wide', 0, 16, lost), placement: { x: 0, y: 10, w: 16, h: 8 } }, { ...folder('colour', 20, 16), placement: { x: 20, y: 10, w: 16, h: 8 } }] }]);
  made.push(d.id);
  await page.route('**/presets/**', (r) => r.abort());
  return { path: d.path, id: (s: string) => `${p}-${s}` };
}

/** The name as drawn: whole or cut short, and where it ends; the handle and the red note beside it. */
function nameOf(page: Page, folderId: string) {
  return page.locator(`.tab-canvas [data-node-id="${folderId}"] > .folder-header`).first().evaluate((bar) => {
    const t = bar.querySelector('.title-text') as HTMLElement;
    const box = (s: string) => { const r = bar.querySelector(s)?.getBoundingClientRect(); return r ? { left: r.left, right: r.right, width: r.width } : null; };
    return { whole: t.scrollWidth <= t.clientWidth, width: t.clientWidth, close: box('.title-close')!, handle: box('.edit-handle'), note: box('.bg-failed-badge, .look-note'), minus: box('.folder-controls button')! };
  });
}

test('turning edit mode on cuts no name: the handle takes its room only while it shows', async ({ page, context }) => {
  const { path, id } = await importNames(page, context);
  await page.goto(path);
  const folder = page.locator(`.tab-canvas [data-node-id="${id('plain')}"]`).first();
  await expect(folder).toBeVisible();
  const view = await nameOf(page, id('plain'));
  expect(view.whole, 'the name is whole in view mode').toBe(true);
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
  const edit = await nameOf(page, id('plain'));
  expect(edit.whole, 'the name is whole in edit mode').toBe(true);
  expect(Math.abs(edit.width - view.width), 'with the same room').toBeLessThanOrEqual(1);
  expect(Math.abs(edit.minus.left - view.minus.left), 'the − has not moved').toBeLessThanOrEqual(0.5);
  await folder.locator(':scope > .folder-header').hover();
  await expect(folder.locator(':scope > .folder-header .edit-handle')).toHaveCSS('opacity', '1');
  const pointed = await nameOf(page, id('plain'));
  expect(pointed.close.right, 'the handle covers none of the name').toBeLessThanOrEqual(pointed.handle!.left + 0.5);
  expect(Math.abs(pointed.minus.left - view.minus.left), 'the − has not moved').toBeLessThanOrEqual(0.5);
});

test("the red note for a picture that can't be loaded gives way before the name does", async ({ page, context }) => {
  const { path, id } = await importNames(page, context);
  await page.goto(path);
  await expect(page.locator(`.tab-canvas [data-node-id="${id('lost')}"]`).first()).toBeVisible();
  const minus = (await nameOf(page, id('narrow'))).minus.left;
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
  for (const f of ['lost', 'narrow']) await expect(page.locator(`[data-node-id="${id(f)}"] .bg-failed-badge`)).toBeVisible();
  expect((await nameOf(page, id('lost'))).whole, 'where the name and the mark fit, the name is whole').toBe(true);
  const n = await nameOf(page, id('narrow'));
  expect(n.note!.width, 'in a narrow folder the note is its mark alone (16 px and its end room)').toBeLessThanOrEqual(22);
  expect(n.width, 'and the name has the rest').toBeGreaterThan(80);
  expect(n.close.right, 'the note covers none of the name').toBeLessThanOrEqual(n.note!.left + 0.5);
  expect(Math.abs(n.minus.left - minus), 'the − has not moved').toBeLessThanOrEqual(0.5);
  // Its words are a press away, as ever.
  await page.locator(`[data-node-id="${id('narrow')}"] .bg-failed-badge`).click();
  await expect(page.getByText(/Background couldn't be loaded\. To choose another/).last()).toBeVisible();
  // Pointing at the folder moves neither the note nor the −.
  const p = await nameOf(page, id('narrow'));
  expect(Math.abs(p.note!.left - n.note!.left), 'the note stays where it was').toBeLessThanOrEqual(0.5);
});

/** The folder's colour reaches the page as one that can't be read, which no save takes: an old one a browser is sent. */
async function unreadableColour(page: Page, folderId: string) {
  await page.route('**/api/config**', async (r) => {
    const answer = await r.fetch();
    const text = await answer.text();
    if (!text.includes(`"${folderId}"`)) return r.fulfill({ response: answer, body: text });
    const doc = JSON.parse(text, (_k, v) => (v && typeof v === 'object' && v.id === folderId ? { ...v, color: 'no-such-colour' } : v));
    return r.fulfill({ response: answer, json: doc });
  });
}

for (const [how, device] of [['a mouse', {}], ['touch, where the handle always shows', { hasTouch: true, isMobile: true }]] as const) {
  test.describe(`with ${how}`, () => {
    test.use(device);
    test('a name is whole beside its handle while a note still has words to give up', async ({ page, context }) => {
      const { path, id } = await importNames(page, context);
      await unreadableColour(page, id('colour'));
      await page.goto(path);
      await page.locator('[aria-label="Enter edit mode"]').click();
      await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
      for (const [f, note] of [['wide', '.bg-failed-badge'], ['colour', '.look-note']]) {
        const bar = page.locator(`.tab-canvas [data-node-id="${id(f)}"] > .folder-header`);
        await expect(bar.locator(note)).toBeVisible();
        if (!('hasTouch' in device)) await bar.hover();
        await expect(bar.locator('.edit-handle')).toHaveCSS('opacity', '1');
        const n = await nameOf(page, id(f));
        expect(n.note!.width, `${f}: the note still has words`).toBeGreaterThan(30);
        expect(n.whole, `${f}: the name is whole`).toBe(true);
        expect(n.close.right, `${f}: the handle covers none of it`).toBeLessThanOrEqual(n.handle!.left + 0.5);
      }
    });
  });
}
