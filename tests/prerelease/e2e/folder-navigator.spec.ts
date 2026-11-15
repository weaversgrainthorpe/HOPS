import { test, expect, type Page, type BrowserContext, type Locator } from './fixtures';
import { getCsrfToken, flourishesDone, longPress } from '../helpers';

// Batch E (Jonathan, checkpoint B re-check, 2026-11-07).
// 1. An open folder's name closes it (view mode; edit mode too since batch F): its target is the name's whole width — all the bar's
//    free width — and at least 24 px tall, for a folder open in place and for a folder on the tab.
// 2. Every folder's page navigator is « ‹ … x y z … › » (layout/pageNav): at most 3 numbers around the
//    current page, which is bold and boxed; « ‹ › » only where there is a page that way; a narrow bar
//    drops parts and never overflows.

const made: string[] = [];
type Child = Record<string, unknown>;
let seq = 0;

const tile = (id: string, name: string): Child => ({
  id, kind: 'tile', type: 'link', name, url: `https://${name.toLowerCase()}.example.lan/`, icon: 'mdi:lan', openMode: 'newtab', size: 'medium', order: 0
});
const many = (id: (s: string) => string, n: number, p: string) => Array.from({ length: n }, (_, i) => tile(id(`${p}${i}`), `${p.toUpperCase()}${i}`));

/** Services (14 x 6 in 3.1 cells) holding New folder; Lots (a folder on the tab that pages) below it. */
async function importDash(page: Page, context: BrowserContext, inner: number, lots: number, innerExtra: Child = {}, before = 0) {
  const p = `fnv${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const nf = { id: id('new'), kind: 'folder', name: 'New folder', display: 'collapsed', shape: 'folder-flat', showTitle: true, size: 'medium', contentSize: 'medium', content: { children: many(id, inner, 'n') }, ...innerExtra };
  const svc = { id: id('svc'), kind: 'folder', name: 'Services', color: '#8b5cf6', opacity: 0.95, display: 'expanded', shape: 'rounded', showTitle: true, size: 'medium', contentSize: 'medium', placement: { x: 0, y: 0, w: 14, h: 6 }, content: { children: [...many(id, before, 's'), nf] } };
  const lot = { id: id('lots'), kind: 'folder', name: 'Lots', display: 'expanded', shape: 'rounded', showTitle: true, size: 'medium', contentSize: 'medium', placement: { x: 0, y: 6, w: 14, h: 4 }, content: { children: many(id, lots, 'l') } };
  const dash = { id: id('dash'), name: p, order: 0, path: `/${p}`, revision: 1, settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null }, tabs: [{ id: id('tab'), name: 'Main', order: 0, root: { columns: 24, children: [svc, lot] } }] };
  const doc = { format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard', config: { layoutVersion: 2, dashboards: [dash] } };
  const r = await page.request.post('/api/config/import', { headers: { 'X-CSRF-Token': await getCsrfToken(context) }, multipart: { file: { name: 'p.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } } });
  expect(r.status(), await r.text()).toBe(200);
  made.push(id('dash'));
  return { path: `/${p}`, id };
}
test.afterEach(async ({ page, context }) => {
  while (made.length) {
    const id = made.pop()!;
    const cfg = await (await page.request.get('/api/config')).json();
    const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, { headers: { 'X-CSRF-Token': await getCsrfToken(context) } });
    expect(r.ok(), `cleanup ${id}`).toBeTruthy();
  }
});

const node = (page: Page, id: string) => page.locator(`.tab-canvas [data-node-id="${id}"]`).first();
const inPlace = (page: Page, id: string) => page.locator(`.tab-canvas [data-open-in-place="${id}"]`).first();

/**
 * The name in a bar: its drawn box, its text's own width, the bar's free width (its content box less every
 * other part's margin box) and whether elementFromPoint finds the name's target across its width and 24 px
 * down from `topEdge`.
 */
async function nameIn(bar: Locator, nameSel: string, topEdge: number) {
  return bar.evaluate((hdr, [sel, top]) => {
    const name = hdr.querySelector(sel as string) as HTMLElement;
    const close = name.querySelector('[data-folder-title-close]') as HTMLElement;
    const text = (name.querySelector('.title-text') ?? close ?? name) as HTMLElement;
    const cs = getComputedStyle(hdr);
    let free = hdr.clientWidth - parseFloat(cs.paddingLeft) - parseFloat(cs.paddingRight);
    const gap = parseFloat(cs.columnGap) || 0;
    const parts = Array.from(hdr.children).filter((c) => getComputedStyle(c).position !== 'absolute' && (c as HTMLElement).offsetWidth + parseFloat(getComputedStyle(c).marginLeft) + parseFloat(getComputedStyle(c).marginRight) > 0);
    for (const c of parts) {
      if (c === name || c.contains(name)) continue;
      const s = getComputedStyle(c);
      free -= c.getBoundingClientRect().width + parseFloat(s.marginLeft) + parseFloat(s.marginRight);
    }
    free -= gap * Math.max(0, parts.length - 1);
    // A tab's name sits in its tab, whose width is the tab's (its own padding aside).
    const box = name.getBoundingClientRect();
    const hit = (x: number, y: number) => document.elementFromPoint(x, y)?.closest('[data-folder-title-close]') === close;
    const xs = [box.left + 2, (box.left + box.right) / 2, box.right - 2];
    const out = {
      w: box.width, h: box.height, textW: text.scrollWidth, free,
      cx: (box.left + box.right) / 2, cy: (box.top + box.bottom) / 2,
      across: xs.map((x) => hit(x, (box.top + box.bottom) / 2)),
      // From the folder's top edge down to the end of its bar's chrome (the body's top padding), never into
      // its own items (review fix round 1): 24 px where that is room enough, else that chrome's height.
      chrome: (() => {
        const body = (hdr.closest('[data-open-in-place]')?.querySelector(':scope > .inplace-body') ?? hdr.nextElementSibling) as HTMLElement | null;
        if (!body) return 24;
        return Math.min(24, body.getBoundingClientRect().top + parseFloat(getComputedStyle(body).paddingTop) - (top as number));
      })(),
      down: [] as boolean[],
      above: hit((box.left + box.right) / 2, (top as number) - 1.5),
      // Its own first item, just inside its top edge: never the name's target.
      intoItem: (() => {
        const body = (hdr.closest('[data-open-in-place]')?.querySelector(':scope > .inplace-body') ?? hdr.nextElementSibling) as HTMLElement | null;
        const it = body?.querySelector('[data-node-id]') as HTMLElement | null;
        if (!it) return false;
        const r = it.getBoundingClientRect();
        return hit((r.left + r.right) / 2, r.top + 1);
      })()
    };
    out.down = xs.map((x) => [hit(x, (top as number) + 1), hit(x, (top as number) + out.chrome - 1)]).flat();
    return out;
  }, [nameSel, topEdge] as const);
}

for (const W of [1920, 1280, 1024]) {
  test.describe(`at ${W}`, () => {
    test.beforeEach(async ({ page }) => {
      await page.setViewportSize({ width: W, height: 1000 });
    });

    test('view mode: a real click at the centre of an open folder\'s name closes it; its target is its whole width and 24 px tall', async ({ page, context }) => {
      const d = await importDash(page, context, 3, 2);
      await page.goto(d.path);
      await node(page, d.id('new')).locator('.folder-collapsed-tile').click();
      const nf = inPlace(page, d.id('new'));
      await expect(nf).toBeVisible();
      await flourishesDone(page);
      const top = (await nf.boundingBox())!.y;
      // New folder is a tab shape: it keeps its tab open in place (Jonathan 2026-11-09), its name on the tab
      // and taking the tab's free width.
      const m = await nameIn(nf.locator(':scope > .inplace-header > [data-folder-tab]'), '.tab-name', top);
      expect(m.w, `${W}: the inner name takes the tab's free width (${m.free}) or its text's (${m.textW})`).toBeGreaterThanOrEqual(Math.min(m.textW, m.free) - 1);
      expect(m.w, `${W}: the tab's free width`).toBeGreaterThanOrEqual(m.free - 1);
      expect(m.across, `${W}: its target is its whole width`).toEqual([true, true, true]);
      expect(m.down, `${W}: and from the folder's top edge down to its bar's chrome (${m.chrome.toFixed(1)} px)`).toEqual([true, true, true, true, true, true]);
      expect(m.intoItem, `${W}: never over its own first item`).toBe(false);
      console.log(`${W}: the inner name's target is ${m.chrome.toFixed(1)} px tall`);
      expect(m.above, `${W}: never over its parent's items above`).toBe(false);
      // Clear of the close's target: just right of the name is the close (or the bar), never the name.
      await page.mouse.click(m.cx, m.cy);
      await expect(inPlace(page, d.id('new'))).toHaveCount(0);
      await expect(node(page, d.id('new')).locator('.folder-collapsed-tile')).toBeVisible();

      // A folder on the tab: its name closes it too, and its target is as big.
      await flourishesDone(page);
      const svc = node(page, d.id('svc'));
      const st = (await svc.boundingBox())!.y;
      const hdr = svc.locator(':scope > .folder-header');
      const hb = (await hdr.boundingBox())!;
      const t = await nameIn(hdr, 'h3', hb.y + (hb.height - 24) / 2);
      expect(t.w, `${W}: the tab folder's name takes its bar's free width`).toBeGreaterThanOrEqual(Math.min(t.textW, t.free) - 1);
      expect(t.h, `${W}: its name is 24 px tall`).toBeGreaterThanOrEqual(24 - 0.5);
      expect(t.across).toEqual([true, true, true]);
      expect(st).toBeLessThan(hb.y + 1);
      await page.mouse.click(t.cx, t.cy);
      await expect(svc.locator('.folder-collapsed-tile')).toBeVisible();
    });

    // Batch F (Jonathan, 2026-11-07): in edit mode too, a click on an open folder's name closes it; a press
    // on the name that moves is a drag of the folder, which moves it and leaves it open.
    test('edit mode: a click on an open folder\'s name closes it (inner and on the tab); Enter closes too', async ({ page, context }) => {
      const d = await importDash(page, context, 3, 2);
      await page.goto(d.path);
      await page.locator('[aria-label="Enter edit mode"]').click();
      await expect(page.locator('[aria-label="Exit edit mode"]')).toBeVisible();
      await node(page, d.id('new')).locator('.folder-collapsed-tile').click();
      const nf = inPlace(page, d.id('new'));
      await expect(nf).toBeVisible();
      await flourishesDone(page);
      await nf.locator(':scope > .inplace-header [data-folder-title-close]').click();
      await expect(inPlace(page, d.id('new'))).toHaveCount(0);
      await expect(node(page, d.id('new')).locator('.folder-collapsed-tile')).toBeVisible();
      // The pencil and the minimise control keep working on an open inner folder.
      await node(page, d.id('new')).locator('.folder-collapsed-tile').click();
      await expect(inPlace(page, d.id('new'))).toBeVisible();
      await flourishesDone(page);
      await inPlace(page, d.id('new')).locator(':scope > .inplace-header').getByRole('button', { name: /^Minimise/ }).click();
      await expect(inPlace(page, d.id('new'))).toHaveCount(0);

      // A folder on the tab: its name minimises it, as its minimise control does.
      const lots = node(page, d.id('lots'));
      await flourishesDone(page);
      await lots.locator(':scope > .folder-header [data-folder-title-close]').click();
      await expect(lots.locator('.folder-collapsed-tile')).toBeVisible();
      // Keyboard: Enter on the name closes it.
      await node(page, d.id('new')).locator('.folder-collapsed-tile').click();
      await expect(inPlace(page, d.id('new'))).toBeVisible();
      await flourishesDone(page);
      await inPlace(page, d.id('new')).locator(':scope > .inplace-header [data-folder-title-close]').focus();
      await page.keyboard.press('Enter');
      await expect(inPlace(page, d.id('new'))).toHaveCount(0);
    });

    test('edit mode: dragging an open folder by its name moves it and it stays open', async ({ page, context }) => {
      const d = await importDash(page, context, 3, 2);
      await page.goto(d.path);
      await page.locator('[aria-label="Enter edit mode"]').click();
      await expect(page.locator('[aria-label="Exit edit mode"]')).toBeVisible();
      await flourishesDone(page);
      const svc = node(page, d.id('svc'));
      const name = svc.locator(':scope > .folder-header [data-folder-title-close]');
      const s0 = (await svc.boundingBox())!;
      const n0 = (await name.boundingBox())!;
      const cell = s0.width / 28; // Services is 3.1's 14 wide, doubled
      const x0 = n0.x + Math.min(20, n0.width / 2), y0 = n0.y + n0.height / 2;
      await page.mouse.move(x0, y0);
      await page.mouse.down();
      for (let i = 1; i <= 20; i++) {
        await page.mouse.move(x0 + (30 * cell * i) / 20, y0);
        await page.waitForTimeout(16);
      }
      await page.waitForTimeout(120);
      await expect(page.locator('.drag-layer .reason')).toHaveCount(0);
      await page.mouse.up();
      await flourishesDone(page);
      const s1 = (await svc.boundingBox())!;
      expect(s1.x - s0.x, 'it moved right by the drag (to the tab\'s right edge)').toBeGreaterThan(15 * cell);
      // Still open: its bar and items are drawn, and no minimised tile.
      await expect(svc.locator(':scope > .folder-header [data-folder-title-close]')).toBeVisible();
      await expect(svc.locator(':scope > .folder-collapsed-tile')).toHaveCount(0);
      await expect(page.getByRole('toolbar', { name: 'Editing' }).getByRole('status').filter({ hasText: 'Unsaved changes' })).toBeVisible();
    });

    test('edit mode: a note in the inner bar (a background that fails to load) is counted; the bar never overflows on any page', async ({ page, context }) => {
      const d = await importDash(page, context, 60, 2, { background: { type: 'image', value: `/backgrounds/fnv-missing-${Date.now()}.jpg` } });
      await page.goto(d.path);
      await page.locator('[aria-label="Enter edit mode"]').click();
      await expect(page.locator('[aria-label="Exit edit mode"]')).toBeVisible();
      await node(page, d.id('new')).locator('.folder-collapsed-tile').click();
      const nf = inPlace(page, d.id('new'));
      await expect(nf).toBeVisible();
      const hdr = nf.locator(':scope > .inplace-header');
      await expect(hdr.locator('[data-bg-failed]'), `${W}: the note is in the bar`).toBeVisible();
      const nav = hdr.locator('nav.inplace-pages');
      await expect(nav).toBeVisible();
      for (const step of ['first page', 'second page']) {
        if (step === 'second page') await nav.getByRole('button', { name: 'Next page' }).click();
        await flourishesDone(page);
        const m = await hdr.evaluate((h) => {
          const f = h.parentElement!.getBoundingClientRect();
          const parts = Array.from(h.querySelectorAll('nav button, .folder-controls button')).map((b) => b.getBoundingClientRect());
          return { overflow: h.scrollWidth - h.clientWidth, right: Math.max(...parts.map((r) => r.right)), fr: f.right, note: (h.querySelector('[data-bg-failed]') as HTMLElement).getBoundingClientRect().width };
        });
        expect(m.overflow, `${W} ${step}: the bar never overflows`).toBeLessThanOrEqual(0);
        expect(m.right, `${W} ${step}: its controls are inside the folder`).toBeLessThanOrEqual(m.fr + 0.5);
        expect(m.note, `${W} ${step}: the note shows`).toBeGreaterThan(20);
      }
      // Its text on keyboard focus (and hover).
      const note = hdr.locator('[data-bg-failed]');
      await note.focus();
      await expect(note.locator('.note-tip')).toBeVisible();
      await expect(note.locator('.note-tip')).toHaveText("Background image couldn't be loaded");
    });

    test('the navigator: « ‹ … x y z … › », the current page marked, numbers / « / » go there, nothing overflows, 24 px targets', async ({ page, context }) => {
      const d = await importDash(page, context, 60, 60);
      await page.goto(d.path);
      await node(page, d.id('new')).locator('.folder-collapsed-tile').click();
      const nf = inPlace(page, d.id('new'));
      await expect(nf).toBeVisible();
      await flourishesDone(page);
      const places: [string, Locator, Locator, Locator][] = [
        ['inner', nf, nf.locator(':scope > .inplace-header nav.inplace-pages'), nf.locator(':scope > .inplace-body')],
        ['tab', node(page, d.id('lots')), node(page, d.id('lots')).locator(':scope > .folder-body > nav.page-bar'), node(page, d.id('lots')).locator(':scope > .folder-body')]
      ];
      for (const [where, folder, nav, body] of places) {
        const at = `${W} ${where}`;
        await expect(nav, `${at}: it pages`).toBeVisible();
        const pageNow = async () => Number(await body.getAttribute('data-folder-page'));
        const total = async () => Number(/of (\d+)/.exec((await nav.evaluate((n) => document.getElementById(n.getAttribute('aria-describedby')!)!.textContent))!)![1]);
        const pages = await total();
        expect(pages, `${at}: pages`).toBeGreaterThanOrEqual(4);
        const reads = () => nav.evaluate((n) => Array.from(n.querySelectorAll('button, .nav-gap')).map((e) => (e.getAttribute('aria-current') === 'page' ? `[${e.textContent}]` : e.textContent)).join(' '));
        const check = async (label: string) => {
          await flourishesDone(page);
          // The page slide (playPageSlide) runs to its end: a bar is measured at rest, never mid-slide.
          await page.evaluate(() => Promise.all(document.getAnimations().filter((x) => x.effect?.getComputedTiming().iterations !== Infinity).map((x) => x.finished.catch(() => null))));
          const m = await folder.evaluate((f, navSel) => {
            const n = f.querySelector(navSel as string) as HTMLElement;
            const fr = f.getBoundingClientRect();
            const bar = n.parentElement!;
            const top = fr.top;
            const btns = Array.from(n.querySelectorAll('button')) as HTMLElement[];
            const hit = (x: number, y: number) => document.elementFromPoint(x, y)?.closest('button');
            const cur = n.querySelector('[aria-current="page"]') as HTMLElement;
            const cs = getComputedStyle(cur);
            return {
              overflow: bar.scrollWidth - bar.clientWidth,
              navL: n.getBoundingClientRect().left, navR: n.getBoundingClientRect().right, fl: fr.left, fr: fr.right,
              bold: Number(cs.fontWeight), boxed: cs.boxShadow !== 'none' || cs.borderTopColor !== 'rgba(0, 0, 0, 0)' && cs.borderTopWidth !== '0px',
              targets: btns.map((b) => {
                const r = b.getBoundingClientRect();
                const cx = (r.left + r.right) / 2, cy = (r.top + r.bottom) / 2;
                const ys = n.classList.contains('inplace-pages') ? [top + 1, cy, top + 23] : [cy - 11, cy, cy + 11];
                return { label: b.getAttribute('aria-label'), cx, w: r.width, ok: [...ys.map((y) => hit(cx, y) === b), hit(cx - 11, cy) === b, hit(cx + 11, cy) === b] };
              })
            };
          }, where === 'inner' ? ':scope > .inplace-header nav.inplace-pages' : ':scope > .folder-body > nav.page-bar');
          expect(m.overflow, `${at} ${label}: its bar never overflows`).toBeLessThanOrEqual(0);
          expect(m.navL, `${at} ${label}: inside its folder`).toBeGreaterThanOrEqual(m.fl - 0.5);
          expect(m.navR, `${at} ${label}: inside its folder`).toBeLessThanOrEqual(m.fr + 0.5);
          expect(m.bold, `${at} ${label}: the current page is bold`).toBeGreaterThanOrEqual(700);
          expect(m.boxed, `${at} ${label}: and boxed`).toBe(true);
          for (const t of m.targets) expect(t.ok, `${at} ${label}: ${t.label} is a 24 x 24 px target`).toEqual([true, true, true, true, true]);
          const cxs = m.targets.map((t) => t.cx);
          for (let i = 1; i < cxs.length; i++) expect(cxs[i] - cxs[i - 1], `${at} ${label}: targets never overlap`).toBeGreaterThanOrEqual(24 - 0.5);
          return m;
        };
        // The first page: no « ‹ (nothing before it).
        expect(await pageNow()).toBe(0);
        const first = await reads();
        expect(first, `${at}: first page`).toMatch(/^\[1\]/);
        await expect(nav.getByRole('button', { name: 'Previous page' })).toHaveCount(0);
        await expect(nav.getByRole('button', { name: 'First page' })).toHaveCount(0);
        await check('first page');
        // A number goes to that page (when the bar has room for numbers), else ›.
        const two = nav.getByRole('button', { name: 'Page 2', exact: true });
        if (await two.count()) await two.click();
        else await nav.getByRole('button', { name: 'Next page' }).click();
        await expect.poll(pageNow).toBe(1);
        await expect(nav.locator('[aria-current="page"]')).toHaveText('2');
        await check('page 2');
        // » goes to the last page (or › page by page when the bar has no room for »).
        const last = nav.getByRole('button', { name: 'Last page' });
        if (await last.count()) await last.click();
        else for (let p = 1; p < pages - 1; p++) await nav.getByRole('button', { name: 'Next page' }).click();
        await expect.poll(pageNow).toBe(pages - 1);
        await expect(nav.locator('[aria-current="page"]')).toHaveText(String(pages));
        await expect(nav.getByRole('button', { name: 'Next page' })).toHaveCount(0);
        await check('last page');
        // « goes back to the first.
        const firstBtn = nav.getByRole('button', { name: 'First page' });
        if (await firstBtn.count()) await firstBtn.click();
        else for (let p = pages - 1; p > 0; p--) await nav.getByRole('button', { name: 'Previous page' }).click();
        await expect.poll(pageNow).toBe(0);
        // In the middle: the current page between its neighbours.
        if (pages >= 5) {
          await nav.getByRole('button', { name: 'Page 3', exact: true }).click().catch(async () => {
            await nav.getByRole('button', { name: 'Next page' }).click();
            await nav.getByRole('button', { name: 'Next page' }).click();
          });
          await expect.poll(pageNow).toBe(2);
          const mid = await reads();
          console.log(`${at}: ${first} … ${mid}`);
          await check('a middle page');
        }
      }
    });
  });
}

// Review fix round 1, Important 2: the narrowest tab folder (its minimum: Small contents, 3 x 6 cells of the
// 48-column grid) on a middle page — its page bar is ‹ current › at its compact 24 px buttons.
test.describe('the narrowest tab folder, a middle page', () => {
  for (const W of [1920, 1280, 1024]) {
    test(`at ${W}: ‹ current › fits its page bar (24 px buttons where needed); never overflows`, async ({ page, context }) => {
      await page.setViewportSize({ width: W, height: 1000 });
      const p = `fnn${Date.now().toString(36)}${(seq++).toString(36)}`;
      const id = (s: string) => `${p}-${s}`;
      const kidsS = Array.from({ length: 30 }, (_, i) => ({ ...tile(id(`k${i}`), `K${i}`), size: 'small' }));
      const box = { id: id('n'), kind: 'folder', name: 'Narrow', display: 'expanded', shape: 'rounded', showTitle: true, size: 'medium', contentSize: 'small', placement: { x: 0, y: 0, w: 3, h: 6 }, content: { children: kidsS } };
      const dash = { id: id('dash'), name: p, order: 0, path: `/${p}`, revision: 1, settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null }, tabs: [{ id: id('tab'), name: 'Main', order: 0, root: { columns: 48, children: [box] } }] };
      const doc = { format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard', config: { layoutVersion: 3, dashboards: [dash] } };
      const r = await page.request.post('/api/config/import', { headers: { 'X-CSRF-Token': await getCsrfToken(context) }, multipart: { file: { name: 'p.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } } });
      expect(r.status(), await r.text()).toBe(200);
      made.push(id('dash'));
      await page.goto(`/${p}`);
      const f = node(page, id('n'));
      const nav = f.locator(':scope > .folder-body > nav.page-bar');
      await expect(nav).toBeVisible();
      // (stored below its minimum, it is drawn at its minimum: the narrowest a tab folder of Small contents draws)
      await nav.getByRole('button', { name: 'Next page' }).click();
      await expect(f.locator(':scope > .folder-body')).toHaveAttribute('data-folder-page', '1');
      await flourishesDone(page);
      await page.evaluate(() => Promise.all(document.getAnimations().filter((x) => x.effect?.getComputedTiming().iterations !== Infinity).map((x) => x.finished.catch(() => null))));
      const m = await f.evaluate((el) => {
        const body = el.querySelector(':scope > .folder-body') as HTMLElement;
        const n = body.querySelector(':scope > nav') as HTMLElement;
        const fr = el.getBoundingClientRect(), nr = n.getBoundingClientRect();
        const btns = Array.from(n.querySelectorAll('button')).map((b) => b.getBoundingClientRect());
        return { folder: fr.width, nav: nr.width, overflow: body.scrollWidth - body.clientWidth, outside: Math.max(0, fr.left - Math.min(...btns.map((b) => b.left)), Math.max(...btns.map((b) => b.right)) - fr.right), compact: n.classList.contains('compact'), minBtn: Math.min(...btns.map((b) => Math.min(b.width, b.height))) };
      });
      console.log(`${W}: narrowest tab folder ${m.folder.toFixed(1)} px, navigator ${m.nav.toFixed(1)} px, overflow ${m.overflow} px, outside ${m.outside.toFixed(1)} px, compact ${m.compact}`);
      expect(m.minBtn, `${W}: each button a 24 px target`).toBeGreaterThanOrEqual(24 - 0.5);
      // Never overflows: the page bar's 24 px compact buttons fit ‹ current › in the narrowest folder's body.
      expect(m.overflow, `${W}: its page bar never overflows`).toBeLessThanOrEqual(0);
      expect(m.outside, `${W}: every button inside the folder`).toBeLessThanOrEqual(0.5);
    });
  }
});

// Batch D2 fix round 2: a tab folder AT its minimum (Small contents, 4 x 6 cells) on the narrowest desktop grid
// (an 847 px window: less the page's 15 px scrollbar room, a 768 px canvas, 16 px cells — an 800 px window's
// canvas is a phone's) and at 879 px (16.7 px cells) keeps its page bar — its navigator shrinks to ‹ › rather
// than going — and every item is reachable by paging, in view mode. It is drawn at its stored size (Task 38: no
// render growth), so on these narrowest grids an item may be drawn smaller or not drawn: it is then named in
// the folder's note, never silently lost.
for (const W of [847, 879]) test(`at ${W} px: a Small folder at its minimum keeps its page bar (‹ › at the least) and pages to every item, drawn or named`, async ({ page, context }) => {
  test.setTimeout(180_000); // 30 pages, each page change a 1.5–2 s slide with animations On
  await page.setViewportSize({ width: W, height: 1000 });
  const p = `fnm${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const kidsS = Array.from({ length: 30 }, (_, i) => ({ ...tile(id(`k${i}`), `K${i}`), size: 'small' }));
  const box = { id: id('n'), kind: 'folder', name: 'Narrow', display: 'expanded', shape: 'rounded', showTitle: true, size: 'medium', contentSize: 'small', placement: { x: 0, y: 0, w: 4, h: 6 }, content: { children: kidsS } };
  const dash = { id: id('dash'), name: p, order: 0, path: `/${p}`, revision: 1, settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null }, tabs: [{ id: id('tab'), name: 'Main', order: 0, root: { columns: 48, children: [box] } }] };
  const doc = { format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard', config: { layoutVersion: 3, dashboards: [dash] } };
  const r = await page.request.post('/api/config/import', { headers: { 'X-CSRF-Token': await getCsrfToken(context) }, multipart: { file: { name: 'p.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } } });
  expect(r.status(), await r.text()).toBe(200);
  made.push(id('dash'));
  await page.goto(`/${p}`);
  const f = node(page, id('n'));
  const nav = f.locator(':scope > .folder-body > nav.page-bar');
  await expect(nav).toBeVisible();
  const seen = new Set<string>();
  const shown = () => f.locator(':scope > .folder-body .page [data-container-id] > [data-node-id]').evaluateAll((els) => els.map((e) => e.getAttribute('data-node-id')!));
  // The names its note gives (in its title bar, or its strip): what this page draws smaller or not at all.
  const named = () => f.evaluate((el) => Array.from(el.querySelectorAll('[data-folder-notes-in-bar], [data-folder-item-too-big]'))
    .map((n) => `${n.getAttribute('title') ?? ''} ${n.textContent ?? ''}`).join(' '));
  for (let i = 0; i < 40; i++) {
    await flourishesDone(page);
    for (const x of await shown()) seen.add(x);
    const said = await named();
    for (let k = 0; k < 30; k++) if (new RegExp(`\\bK${k}\\b`).test(said)) seen.add(id(`k${k}`));
    const m = await f.evaluate((el) => {
      const fr = el.getBoundingClientRect();
      const btns = Array.from(el.querySelectorAll(':scope > .folder-body > nav button')).map((b) => b.getBoundingClientRect());
      return { outside: Math.max(0, fr.left - Math.min(...btns.map((b) => b.left)), Math.max(...btns.map((b) => b.right)) - fr.right), minBtn: Math.min(...btns.map((b) => Math.min(b.width, b.height))) };
    });
    expect(m.outside, 'every navigator button inside the folder').toBeLessThanOrEqual(0.5);
    expect(m.minBtn, 'each a 24 px target').toBeGreaterThanOrEqual(24 - 0.5);
    const next = nav.getByRole('button', { name: 'Next page' });
    if ((await next.count()) === 0) break;
    await next.click();
  }
  expect(seen.size, 'every item reached by paging, drawn or named').toBe(30);
});

// Batch F review fix round 1: a double-click on an open folder's name in edit mode edits it (the dialog,
// the folder still open, nothing changed); touch: a tap closes, a long-press opens the menu and leaves it
// open; an inner folder dragged by its name moves and stays open.
test.describe('edit mode: an open folder\'s name — double-click, touch and an inner drag', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 1000 });
  });
  const unsaved = (page: Page) => page.getByRole('toolbar', { name: 'Editing' }).getByRole('status').filter({ hasText: 'Unsaved changes' });

  test('a double-click on the name opens the folder dialog; the folder stays open and nothing changes; a single click closes', async ({ page, context }) => {
    const d = await importDash(page, context, 3, 2);
    await page.goto(d.path);
    await page.locator('[aria-label="Enter edit mode"]').click();
    await expect(page.locator('[aria-label="Exit edit mode"]')).toBeVisible();
    await flourishesDone(page);
    const lots = node(page, d.id('lots'));
    const name = lots.locator(':scope > .folder-header [data-folder-title-close]');
    await name.dblclick();
    const dlg = page.getByRole('dialog', { name: 'Edit folder' });
    await expect(dlg).toBeVisible();
    await page.waitForTimeout(500); // past the double-click window
    await expect(lots).toHaveClass(/\bopen\b/);
    await expect(unsaved(page)).toHaveCount(0);
    await page.keyboard.press('Escape');
    await expect(dlg).toHaveCount(0);
    await expect(lots).toHaveClass(/\bopen\b/);
    await expect(unsaved(page)).toHaveCount(0);

    // An open inner folder: the same.
    await node(page, d.id('new')).locator('.folder-collapsed-tile').click();
    const nf = inPlace(page, d.id('new'));
    await expect(nf).toBeVisible();
    await flourishesDone(page);
    await nf.locator(':scope > .inplace-header [data-folder-title-close]').dblclick();
    await expect(dlg).toBeVisible();
    await page.waitForTimeout(500);
    await expect(inPlace(page, d.id('new'))).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(dlg).toHaveCount(0);
    await expect(inPlace(page, d.id('new'))).toBeVisible();

    // A single click closes (after the double-click window).
    await nf.locator(':scope > .inplace-header [data-folder-title-close]').click();
    await expect(inPlace(page, d.id('new'))).toHaveCount(0);
    await name.click();
    await expect(lots.locator(':scope > .folder-collapsed-tile')).toBeVisible();
  });

  test('an inner folder dragged by its name moves within its folder and stays open', async ({ page, context }) => {
    const d = await importDash(page, context, 3, 2, {}, 2); // Services: S0, S1, New folder
    await page.goto(d.path);
    await page.locator('[aria-label="Enter edit mode"]').click();
    await expect(page.locator('[aria-label="Exit edit mode"]')).toBeVisible();
    await node(page, d.id('new')).locator('.folder-collapsed-tile').click();
    const nf = inPlace(page, d.id('new'));
    await expect(nf).toBeVisible();
    await flourishesDone(page);
    const order = () => page.locator(`.tab-canvas [data-node-id="${d.id('svc')}"] [data-node-id]`).evaluateAll(
      (els, ids) => els.map((e) => e.getAttribute('data-node-id')).filter((x) => (ids as string[]).includes(x!)), [d.id('s0'), d.id('s1'), d.id('new')]);
    expect(await order()).toEqual([d.id('s0'), d.id('s1'), d.id('new')]);
    const n0 = (await nf.locator(':scope > .inplace-header [data-folder-title-close]').boundingBox())!;
    const s0 = (await node(page, d.id('s0')).boundingBox())!;
    const x0 = n0.x + Math.min(20, n0.width / 2), y0 = n0.y + n0.height / 2;
    const x1 = s0.x + 6, y1 = s0.y + s0.height / 2; // the first item's left half: before it
    await page.mouse.move(x0, y0);
    await page.mouse.down();
    for (let i = 1; i <= 20; i++) {
      await page.mouse.move(x0 + ((x1 - x0) * i) / 20, y0 + ((y1 - y0) * i) / 20);
      await page.waitForTimeout(16);
    }
    await page.waitForTimeout(150);
    await expect(page.locator('.drag-layer .reason')).toHaveCount(0);
    await page.mouse.up();
    await flourishesDone(page);
    await page.waitForTimeout(500); // past any double-click window: a drag never closes
    expect((await order())[0], 'New folder moved to the front of Services').toBe(d.id('new'));
    await expect(inPlace(page, d.id('new'))).toBeVisible();
    await expect(unsaved(page)).toBeVisible();
  });
});

test.describe('edit mode on touch: an open folder\'s name', () => {
  test.use({ hasTouch: true, isMobile: true, viewport: { width: 1280, height: 1000 } });

  test('a tap on the name closes it; a long-press opens its menu and leaves it open', async ({ page, context }) => {
    const d = await importDash(page, context, 3, 2);
    await page.goto(d.path);
    await page.locator('[aria-label="Enter edit mode"]').tap();
    await expect(page.locator('[aria-label="Exit edit mode"]')).toBeVisible();
    await flourishesDone(page);
    const lots = node(page, d.id('lots'));
    const name = lots.locator(':scope > .folder-header [data-folder-title-close]');

    // Long-press: the menu, the folder still open (also past the double-click window).
    await longPress(page, name, 650, { fx: 0.2, fy: 0.5 });
    const menu = page.getByRole('menu');
    await expect(menu).toBeVisible();
    await page.waitForTimeout(500);
    await expect(lots).toHaveClass(/\bopen\b/);
    await page.touchscreen.tap(1200, 800); // a tap outside closes the menu
    await expect(menu).toHaveCount(0);
    await expect(lots).toHaveClass(/\bopen\b/);

    // Tap: closes.
    const b = (await name.boundingBox())!;
    await page.touchscreen.tap(b.x + Math.min(20, b.width / 2), b.y + b.height / 2);
    await expect(lots.locator(':scope > .folder-collapsed-tile')).toBeVisible();
  });
});
