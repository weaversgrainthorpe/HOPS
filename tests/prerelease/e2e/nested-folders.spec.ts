import { test, expect, type Page, type BrowserContext, type Locator } from './fixtures';
import { getCsrfToken, flourishesDone, folderButtonName } from '../helpers';

// 3.2: a sub-folder opens IN PLACE, a folder inside a folder: the box keeps its own title; each opened
// sub-folder is drawn in its block among its parent's items, with its own compact bar — its name on
// the left, the same minimise (–) on the right — and all its items (never a page). Minimise closes it
// back to its tile. Which folder is open inside which is never saved and a reload forgets it. In a
// REAL browser: layout and search need Chromium. (Dragging in and out of open folders: Task 6.)

let seq = 0;
const made: string[] = [];
type Child = Record<string, unknown>;
type AnyNode = { id: string; content?: { children: AnyNode[] } };

const kid = (id: string, name: string, extra: Child = {}): Child => ({
  id, kind: 'tile', type: 'link', name, url: `https://${name.toLowerCase()}.example.lan/`, icon: 'mdi:lan',
  openMode: 'newtab', size: 'medium', order: 0, ...extra
});
const tile = (id: string, name: string, x: number, y: number): Child => kid(id, name, { placement: { x, y, w: 2, h: 2 } });
const folder = (id: string, name: string, box: { x: number; y: number; w: number; h: number } | null, children: Child[], extra: Child = {}): Child => ({
  id, kind: 'folder', name, display: 'expanded', shape: 'rounded', size: 'medium', contentSize: 'medium',
  ...(box ? { placement: box } : {}), content: { children }, ...extra
});
const kids = (id: (s: string) => string, n: number, prefix = 'K') =>
  Array.from({ length: n }, (_, i) => kid(id(`${prefix.toLowerCase()}${i + 1}`), `${prefix}${i + 1}`));

/** Import one dashboard (stored form, layoutVersion 2, one Main tab). */
async function importDash(page: Page, context: BrowserContext, children: (id: (s: string) => string) => Child[], v3 = false) {
  const p = `m5n${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const dash = {
    id: id('dash'), name: `nested ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: {
      statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null,
      editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null
    },
    tabs: [{ id: id('tab'), name: 'Main', order: 0, root: { columns: v3 ? 48 : 24, children: children(id) } }]
  };
  // (v3: the 3.2 grid, 48 columns, imported as it is; otherwise 3.1's 24, doubled on import)
  const doc = {
    format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard',
    config: { layoutVersion: v3 ? 3 : 2, dashboards: [dash] }
  };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'm5n.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  made.push(id('dash'));
  return { path: `/${p}`, id };
}

test.afterEach(async ({ page, context }) => {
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

const node = (page: Page, id: string) => page.locator(`.tab-canvas [data-node-id="${id}"]`).first();
const inPlace = (scope: Page | Locator, id: string) => scope.locator(`[data-open-in-place="${id}"]`).first();
const header = (l: Locator) => l.locator(':scope > .inplace-header');
const box = async (l: Locator) => {
  await flourishesDone(l.page()); // boxes at rest
  const b = await l.boundingBox();
  if (!b) throw new Error('no box');
  return b;
};
type Box = { x: number; y: number; width: number; height: number };
const near = (a: number, b: number, what: string) => expect(Math.abs(a - b), `${what}: ${a} vs ${b}`).toBeLessThanOrEqual(1);
/** `inner` lies inside `outer`, inset by at least `by` px on every side. */
function inside(inner: Box, outer: Box, by: number, what: string) {
  expect(inner.x - outer.x, `${what}: left inset`).toBeGreaterThanOrEqual(by - 0.5);
  expect(inner.y - outer.y, `${what}: top inset`).toBeGreaterThanOrEqual(by - 0.5);
  expect(outer.x + outer.width - (inner.x + inner.width), `${what}: right inset`).toBeGreaterThanOrEqual(by - 0.5);
  expect(outer.y + outer.height - (inner.y + inner.height), `${what}: bottom inset`).toBeGreaterThanOrEqual(by - 0.5);
}
/** The ids drawn directly on a box's page (a folder open in place counts as one of them). */
async function shown(page: Page, folderId: string): Promise<string[]> {
  return node(page, folderId)
    .locator(':scope > .folder-body [data-container-id]').first()
    .evaluate((c) => Array.from(c.children).map((e) => e.getAttribute('data-node-id') ?? '').filter(Boolean));
}
const openSub = (page: Page, name: string, n: number) =>
  page.getByRole('button', { name: folderButtonName(name, n) }).click();
async function enterEdit(page: Page) {
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
}

/** Services › New folder › Deeper, beside a Medium tab tile (one level more). */
const servicesIn = (shape: string) => (id: (s: string) => string) => [
  tile(id('tabmed'), 'TabMed', 20, 0),
  folder(id('svc'), 'Services', { x: 0, y: 0, w: 18, h: 9 }, [
    kid(id('plex'), 'Plex'),
    folder(id('nf'), 'New folder', null, [
      kid(id('yt'), 'YouTube'), kid(id('gh'), 'GitHub'),
      folder(id('deeper'), 'Deeper', null, [kid(id('wiki'), 'Wiki')], { shape })
    ], { shape })
  ], { color: '#7c3aed', shape })
];
const services = servicesIn('rounded');
/** The narrowest an inner bar's name draws (about three letters and an ellipsis at 11 px). */
const NAME_MIN_PX = 24;

test.describe('a sub-folder opens in place, a folder inside a folder', () => {
  test.use({ viewport: { width: 1280, height: 900 } });

  test("Services › New folder: Services' own title, plus New folder in place with its name and minimise holding its items", async ({ page, context }) => {
    const f = await importDash(page, context, services);
    await page.goto(f.path);
    const svc = node(page, f.id('svc'));
    await openSub(page, 'New folder', 3);
    // The box keeps its title; there is no breadcrumb.
    await expect(svc.locator('.folder-header h3')).toHaveText('Services');
    await expect(svc.getByRole('navigation', { name: 'Folder path' })).toHaveCount(0);
    // Open in place: inside Services' body, an item of its page, with its name and minimise in its own bar.
    const nf = inPlace(svc, f.id('nf'));
    await expect(nf).toBeVisible();
    expect(await shown(page, f.id('svc'))).toEqual(['plex', 'nf'].map(f.id));
    await expect(header(nf).getByRole('button', { name: 'Minimise New folder' })).toBeVisible();
    await expect(header(nf)).not.toContainText('‹');
    await expect(header(nf)).toContainText('New folder');
    const body = await box(svc.locator(':scope > .folder-body'));
    const nb = await box(nf);
    inside(nb, body, 8, 'New folder in Services\' body');
    const hb = await box(header(nf));
    // Its bar scales with the cells (ruling E: 3/4 of a cell, with its 1 px top border).
    const cellPx = (await box(page.locator('.tab-canvas'))).width / 48;
    near(hb.height, cellPx * 0.75 - 1, 'compact bar (NESTED_CHROME_CELLS)');
    near(hb.y, nb.y + 1, 'the bar at the top, inside the 1 px border (no tab)');
    // Its items sit inside it, under its bar, at a Medium tab tile's size (R6: tiles keep their size).
    const med = await box(node(page, f.id('tabmed')));
    for (const k of ['yt', 'gh', 'deeper']) {
      const kb = await box(node(page, f.id(k)));
      // (its padding scales with the cells — ruling E: an eighth of a cell, and its 1 px border)
      inside(kb, nb, 2, `${k} inside New folder`);
      expect(kb.y).toBeGreaterThanOrEqual(hb.y + hb.height);
      near(kb.width, med.width, `${k} at its size`);
    }
    // The name sits above the icon, as everywhere.
    const yt = node(page, f.id('yt'));
    const nameB = await box(yt.locator('.title').first());
    const iconB = await box(yt.locator('svg, img').first());
    expect(nameB.y + nameB.height).toBeLessThanOrEqual(iconB.y + 1);
  });

  test('the inner bar\'s controls are 24 x 24 px targets at every width (WCAG 2.5.8), drawn no bigger than the bar; its text is not cut', async ({ page, context }) => {
    for (const W of [1920, 1280, 1024]) {
      await page.setViewportSize({ width: W, height: 1000 });
      const f = await importDash(page, context, services);
      await page.goto(f.path);
      await openSub(page, 'New folder', 3);
      const nf = inPlace(node(page, f.id('svc')), f.id('nf'));
      const close = header(nf).getByRole('button', { name: 'Minimise New folder' });
      await expect(close).toBeVisible();
      const b = await box(close);
      // Drawn no bigger than its bar; its target is 24 px across (its ::before, from its centre).
      const across = await page.evaluate(([x, y]) => [-11, 11].map((d) =>
        document.elementFromPoint(x + d, y)?.closest('button')?.getAttribute('aria-label') ?? null
      ), [b.x + b.width / 2, b.y + b.height / 2]);
      expect(across, `${W}: target width`).toEqual(['Minimise New folder', 'Minimise New folder']);
      // Its ::before is 24 px tall from its folder's top edge down (never over its parent's items above):
      // 1 px and 23 px below that edge, and its centre, hit it.
      const top = (await box(nf)).y;
      const hits = await page.evaluate(([x, ys]) => ys.map((y) => {
        const el = document.elementFromPoint(x, y);
        return el?.closest('button')?.getAttribute('aria-label') ?? null;
      }), [b.x + b.width / 2, [top + 1, b.y + b.height / 2, top + 23]] as const);
      expect(hits, `${W}: the whole 24 px is the close`).toEqual(['Minimise New folder', 'Minimise New folder', 'Minimise New folder']);
      const name = header(nf).locator('.nested-name .title-text');
      const cut = await name.evaluate((el) => el.scrollHeight - el.clientHeight);
      expect(cut, `${W}: the name is not cut vertically`).toBeLessThanOrEqual(1);
    }
  });
  test('2 deep: each open folder inside the last, each with its own bar; nothing drawn over another', async ({ page, context }) => {
    const f = await importDash(page, context, services);
    await page.goto(f.path);
    await openSub(page, 'New folder', 3);
    await openSub(page, 'Deeper', 1);
    const svc = node(page, f.id('svc'));
    const nf = inPlace(svc, f.id('nf'));
    const dp = inPlace(nf, f.id('deeper'));
    await expect(svc.locator('.folder-header h3')).toHaveText('Services');
    await expect(header(nf)).toContainText('New folder');
    await expect(header(dp)).toContainText('Deeper');
    inside(await box(nf), await box(svc.locator(':scope > .folder-body')), 8, 'New folder in Services');
    inside(await box(dp), await box(nf.locator(':scope > .inplace-body')), 0, 'Deeper in New folder');
    inside(await box(node(page, f.id('wiki'))), await box(dp), 2, 'Wiki inside Deeper');
    // Tiles keep their size at every depth (R6): all Medium, as a tab tile.
    const med = (await box(node(page, f.id('tabmed')))).width;
    const yt = (await box(node(page, f.id('yt')))).width;
    const wiki = (await box(node(page, f.id('wiki')))).width;
    near(yt, med, 'New folder items vs a tab tile');
    near(wiki, med, 'Deeper items vs a tab tile');
    await expect(page.locator('[data-folder-open-no-room]')).toHaveCount(0);
    const d = await box(dp);
    for (const k of ['yt', 'gh']) {
      const kb = await box(node(page, f.id(k)));
      const meet = kb.x < d.x + d.width - 1 && d.x < kb.x + kb.width - 1 && kb.y < d.y + d.height - 1 && d.y < kb.y + kb.height - 1;
      expect(meet, `${k} not under Deeper`).toBe(false);
    }
    await expect(svc.locator('[data-page-bar]')).toHaveCount(0);
  });

  test('minimise closes one level; a reload forgets every folder open in place', async ({ page, context }) => {
    const f = await importDash(page, context, services);
    await page.goto(f.path);
    await openSub(page, 'New folder', 3);
    await openSub(page, 'Deeper', 1);
    const svc = node(page, f.id('svc'));
    await header(inPlace(svc, f.id('deeper'))).getByRole('button', { name: 'Minimise Deeper' }).click();
    await expect(inPlace(svc, f.id('deeper'))).toHaveCount(0);
    await expect(node(page, f.id('deeper')).locator('.folder-collapsed-tile')).toBeFocused();
    await expect(inPlace(svc, f.id('nf'))).toBeVisible();
    // By keyboard: a labelled button; Enter closes it and focus goes to its tile.
    await header(inPlace(svc, f.id('nf'))).getByRole('button', { name: 'Minimise New folder' }).focus();
    await page.keyboard.press('Enter');
    await expect(svc.locator('[data-open-in-place]')).toHaveCount(0);
    expect(await shown(page, f.id('svc'))).toEqual(['plex', 'nf'].map(f.id));
    await expect(node(page, f.id('nf')).locator('.folder-collapsed-tile')).toBeFocused();
    // Open again, reload: closed (never remembered, never saved).
    await openSub(page, 'New folder', 3);
    await expect(inPlace(svc, f.id('nf'))).toBeVisible();
    await page.reload();
    await expect(svc).toBeVisible();
    await expect(svc.locator('[data-open-in-place]')).toHaveCount(0);
    const nav = await page.evaluate((d) => localStorage.getItem(`hops.folderNav.${d}`), f.id('dash'));
    expect(nav ?? '').not.toContain(f.id('nf'));
    // The box's own minimise still minimises the whole box.
    await svc.locator(':scope > .folder-header').getByRole('button', { name: 'Minimise Services' }).click();
    await expect(node(page, f.id('svc'))).toHaveClass(/collapsed/);
  });

  test('every control on the page has its own name, with folders open in place (WCAG 2.4.6)', async ({ page, context }) => {
    const f = await importDash(page, context, services);
    await page.goto(f.path);
    await openSub(page, 'New folder', 3);
    await openSub(page, 'Deeper', 1);
    const dupes = await page.evaluate(() => {
      const seen = new Map<string, number>();
      for (const e of document.querySelectorAll<HTMLElement>('button, a[href], [role="button"], [role="tab"], [role="menuitem"]')) {
        const b = e.getBoundingClientRect();
        if (b.width === 0 || b.height === 0) continue;
        const name = (e.getAttribute('aria-label') ?? e.textContent ?? '').replace(/\s+/g, ' ').trim();
        seen.set(name, (seen.get(name) ?? 0) + 1);
      }
      return [...seen].filter(([, n]) => n > 1).map(([name, n]) => `${name} ×${n}`);
    });
    expect(dupes).toEqual([]);
  });

  test('a paged inner folder in the smallest box at 1024 and 1280: its bar never overflows, its close is inside it, its name shows, 24 px targets that never overlap', async ({ page, context }) => {
    for (const W of [1024, 1280]) {
      await page.setViewportSize({ width: W, height: 1000 });
      for (const shape of ['rounded', 'folder-flat']) {
        // 13 x 9: the smallest box that holds a folder (R5, its chrome and its title bar — batch D2), with a
        // folder of 12 items that pages.
        const f = await importDash(page, context, (id) => [
          folder(id('svc'), 'Services', { x: 0, y: 0, w: 13, h: 9 }, [
            folder(id('nf'), 'New folder with a name', null, kids(id, 12), { shape }), kid(id('plex'), 'Plex')
          ], { shape })
        ], true);
        await page.goto(f.path);
        await openSub(page, 'New folder with a name', 12);
        await flourishesDone(page);
        const at = `${W} ${shape}`;
        const nf = inPlace(node(page, f.id('svc')), f.id('nf'));
        await expect(header(nf).getByRole('navigation', { name: /pages$/ }), `${at}: it pages`).toBeVisible();
        // On its first page (« ‹ … x y z … › : no ‹) and on a middle one (‹ current › at least, beside the name).
        for (const step of ['page 1', 'page 2']) {
          if (step === 'page 2') {
            await header(nf).getByRole('button', { name: 'Next page' }).click();
            await flourishesDone(page);
          }
          const m = await header(nf).evaluate((hdr) => {
            const inner = hdr.parentElement!;
            const r = (e: Element) => { const b = e.getBoundingClientRect(); return { l: b.left, t: b.top, r: b.right, b: b.bottom, w: b.width, h: b.height }; };
            // A tab shape keeps its tab (Jonathan 2026-11-09): its name is on the tab, in the bar.
            const name = hdr.querySelector('.nested-name, :scope > [data-folder-tab] .tab-name') as HTMLElement;
            const nameBtn = (name.querySelector('[role="button"]') ?? name) as HTMLElement;
            // Each control is a 24 x 24 px target: elementFromPoint finds it at its centre and 11 px either side (a
            // point 1 px inside each edge: hit-testing snaps to whole pixels), and 1 px and 23 px below the
            // folder's top edge (its target never reaches over its parent's items above).
            const targets = [nameBtn, ...Array.from(hdr.querySelectorAll(':scope button')).filter((b) => !nameBtn.contains(b))] as HTMLElement[];
            const hitAt = (x: number, y: number) => {
              const e = document.elementFromPoint(x, y);
              return e?.closest('button, [role="button"]') ?? null;
            };
            const reach = targets.slice(1).map((b) => {
              const q = r(b), cx = (q.l + q.r) / 2, cy = (q.t + q.b) / 2, top = inner.getBoundingClientRect().top;
              return {
                label: b.getAttribute('aria-label'), drawn: q, cx,
                hits: [[cx, cy], [cx - 11, cy], [cx + 11, cy], [cx, top + 1], [cx, top + 23]].map(([x, y]) => hitAt(x, y) === b),
                above: hitAt(cx, top - 1.5) === b
              };
            });
            // (the name's own box: its text runs on past it, hidden)
            const nr = { ...r(nameBtn), r: Math.min(r(nameBtn).r, r(name).r) };
            return {
              inner: r(inner), hdr: r(hdr), overflow: hdr.scrollWidth - hdr.clientWidth,
              name: r(name), nameText: name.textContent?.trim(), nameCut: ((t) => t.scrollHeight - t.clientHeight)((name.querySelector('.title-text') ?? name) as HTMLElement),
              nameHit: hitAt(nr.r - 1, (nr.t + nr.b) / 2) === nameBtn,
              reach
            };
          });
          expect(m.overflow, `${at} ${step}: the bar never overflows`).toBeLessThanOrEqual(0);
          for (const t of m.reach) {
            expect(t.drawn.r, `${at} ${step}: ${t.label} drawn inside its folder`).toBeLessThanOrEqual(m.inner.r - 1 + 0.5);
            expect(t.hits, `${at} ${step}: ${t.label} is a 24 x 24 px target (its own at the centre, 11 px either side, 1 and 23 px below the folder's top)`).toEqual([true, true, true, true, true]);
            expect(t.drawn.h, `${at} ${step}: ${t.label} drawn no taller than its bar`).toBeLessThanOrEqual(m.hdr.h + 0.5);
          }
          for (const t of m.reach) expect(t.above, `${at} ${step}: ${t.label}'s target stops at its folder's top edge`).toBe(false);
          const close = m.reach.find((t) => t.label?.startsWith('Minimise'))!;
          expect(close.cx + 12, `${at} ${step}: the close's target stays inside its folder`).toBeLessThanOrEqual(m.inner.r + 0.5);
          expect(m.nameHit, `${at} ${step}: the name is its own target up to its right edge, not under a control's`).toBe(true);
          // Targets never overlap: each control's 24 px is clear of the next's and of the name (WCAG 2.5.8).
          const cxs = m.reach.map((t) => t.cx).sort((x, y) => x - y);
          for (let i = 1; i < cxs.length; i++) expect(cxs[i] - cxs[i - 1], `${at} ${step}: targets ${i - 1} and ${i} apart`).toBeGreaterThanOrEqual(24 - 0.5);
          expect(cxs[0] - 12, `${at} ${step}: the first control's target is clear of the name`).toBeGreaterThanOrEqual(m.name.r - 0.5);
          // Ruling H1 resolved (batch D2): the minimum width counts the name's minimum, ‹ current ›, the close
          // and a note, so the name keeps its readable width in the smallest box at 1024 too, on every page.
          expect(m.name.w, `${at} ${step}: the name keeps a readable width (it ellipses)`).toBeGreaterThanOrEqual(NAME_MIN_PX);
          expect(m.nameCut, `${at} ${step}: the name is not cut vertically`).toBeLessThanOrEqual(1);
          const navReads = await header(nf).locator('nav').evaluate((n) => Array.from(n.querySelectorAll('button, .nav-gap')).map((e) => (e.getAttribute('aria-current') === 'page' ? `[${e.textContent}]` : e.textContent)).join(' '));
          console.log(`${at} ${step}: folder ${m.inner.w.toFixed(1)} px, bar ${m.hdr.h.toFixed(1)} px, name ${m.name.w.toFixed(1)} px, navigator "${navReads}"`);
        }
      }
    }
  });

  test('edit mode, the smallest box at 1024 and 1280, a note in the inner bar (a failed background): counted, the bar never overflows on any page', async ({ page, context }) => {
    for (const W of [1024, 1280]) {
      await page.setViewportSize({ width: W, height: 1000 });
      const f = await importDash(page, context, (id) => [
        folder(id('svc'), 'Services', { x: 0, y: 0, w: 13, h: 9 }, [
          folder(id('nf'), 'New folder with a name', null, kids(id, 12), { background: { type: 'image', value: `/backgrounds/${id('nope')}.jpg` } }), kid(id('plex'), 'Plex')
        ])
      ], true);
      await page.goto(f.path);
      await enterEdit(page);
      await openSub(page, 'New folder with a name', 12);
      const nf = inPlace(node(page, f.id('svc')), f.id('nf'));
      await expect(header(nf).locator('[data-bg-failed]'), `${W}: the note is in the bar`).toHaveCount(1);
      for (const step of ['page 1', 'page 2']) {
        if (step === 'page 2') await header(nf).getByRole('button', { name: 'Next page' }).click();
        await flourishesDone(page);
        // The page slide runs to its end: the bar is measured at rest.
        await page.evaluate(() => Promise.all(document.getAnimations().filter((x) => x.effect?.getComputedTiming().iterations !== Infinity).map((x) => x.finished.catch(() => null))));
        const m = await header(nf).evaluate((h) => {
          const f = h.parentElement!.getBoundingClientRect();
          const parts = Array.from(h.querySelectorAll('nav button, .folder-controls button')).map((b) => b.getBoundingClientRect());
          const note = h.querySelector('[data-bg-failed]') as HTMLElement;
          const r = note.getBoundingClientRect(), cx = (r.left + r.right) / 2, cy = (r.top + r.bottom) / 2;
          const hit = (x: number, y: number) => document.elementFromPoint(x, y)?.closest('[data-bg-failed]') === note;
          return {
            overflow: h.scrollWidth - h.clientWidth, right: Math.max(...parts.map((q) => q.right)), fr: f.right, fl: f.left,
            note: { l: r.left, r: r.right, w: r.width, role: note.getAttribute('role'), text: note.textContent,
              hits: [hit(cx, cy), hit(cx - 11, cy), hit(cx + 11, cy), hit(cx, f.top + 1), hit(cx, f.top + 23)] }
          };
        });
        // Edit mode's note is an icon (a 24 px target, its text on hover and focus), never squeezed away —
        // even here (the smallest box, a middle page, 1024): the name gives way first.
        const at = `${W} ${step}`;
        // Ruling J resolved (batch D2): the minimum width counts the note, ‹ current ›, the close and the name's
        // minimum, so the smallest box at 1024 on a middle page, in edit mode with a note, never overflows.
        expect(m.overflow, `${at}: the bar never overflows`).toBeLessThanOrEqual(0);
        expect(m.right, `${at}: the navigator and close are inside the folder`).toBeLessThanOrEqual(m.fr - 1 + 0.5);
        expect(m.note.w, `${at}: the note's icon shows`).toBeGreaterThanOrEqual(24 - 0.5);
        expect(m.note.l, `${at}: inside the folder`).toBeGreaterThanOrEqual(m.fl + 1 - 0.5);
        expect(m.note.hits, `${at}: the note is a 24 x 24 px target`).toEqual([true, true, true, true, true]);
        expect(m.note.role).toBe('status');
        expect(m.note.text).toContain("Background image couldn't be loaded");
      }
    }
  });

  test('a small folder with deep nesting is drawn at its saved size, viewing and editing: each level opens, nothing clipped, never "no room"', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      folder(id('f'), 'Tiny', { x: 0, y: 0, w: 6, h: 4 }, [
        folder(id('a'), 'A', null, [folder(id('b'), 'B', null, [folder(id('c'), 'C', null, [kid(id('z'), 'Zed')])])])
      ])
    ]);
    await page.goto(f.path);
    const tiny = node(page, f.id('f'));
    const stored = await box(tiny);
    await openSub(page, 'A', 1);
    await openSub(page, 'B', 1);
    await openSub(page, 'C', 1);
    const check = async (mode: string) => {
      await expect(page.locator('[data-folder-open-no-room]')).toHaveCount(0);
      await expect(page.locator('.tab-canvas')).not.toContainText(/Not enough room/);
      near((await box(tiny)).height, stored.height, `${mode}: the saved box`);
      // Each level opens: never a "too small" note in place of the page (batch D2, R5).
      await expect(tiny.locator('[data-folder-too-small]')).toHaveCount(0);
      await expect(tiny).not.toContainText(/too small/i);
      // Every level's bar shows, inside Tiny, with its close reachable (deep nesting in a box this small
      // draws the deepest items as small as needed, and names them when the note fits).
      for (const [id, name] of [['a', 'A'], ['b', 'B'], ['c', 'C']]) {
        const close = header(inPlace(tiny, f.id(id))).getByRole('button', { name: `Minimise ${name}` });
        await expect(close, `${mode}: ${name}'s close`).toBeVisible();
        inside(await box(close), await box(tiny), 0, `${mode}: ${name}'s close inside Tiny`);
      }
      const cut = await tiny.locator(':scope > .folder-body').evaluate((b) => b.scrollHeight - b.clientHeight);
      expect(cut, `${mode}: nothing runs past Tiny`).toBeLessThanOrEqual(1);
    };
    await check('viewing');
    await enterEdit(page);
    // Entering edit mode closes folders opened inside folders (one state for everyone, as a reload): open them
    // again in edit mode.
    await openSub(page, 'A', 1);
    await openSub(page, 'B', 1);
    await openSub(page, 'C', 1);
    await check('editing');
    // The saved box is never changed by opening a sub-folder.
    const cfg = await (await page.request.get('/api/config')).json();
    const saved = cfg.dashboards.find((d: { id: string }) => d.id === f.id('dash')).tabs[0].root.children[0];
    // As imported: 3.1's 6 x 4 doubled, made 11 high by the import (ruling E: A, B and C open inside it
    // each need a cell of chrome around a Medium row: 4 + 3 + its own 4 rows of chrome) and 15 wide (batch
    // D2: C's title bar is 11 cells, B and A a cell of chrome each around it, and its own padding).
    expect(saved.placement).toEqual({ x: 0, y: 0, w: 15, h: 11 });
  });

  test('a box too narrow for a folder deep inside it: that folder still opens (never "no room"); its bar always shows', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      folder(id('f'), 'Narrow', { x: 0, y: 0, w: 4, h: 4 }, [
        folder(id('a'), 'A', null, [folder(id('b'), 'B', null, [folder(id('c'), 'C', null, [kid(id('z'), 'Zed')])])])
      ])
    ]);
    await page.goto(f.path);
    const box_ = node(page, f.id('f'));
    const stored = await box(box_);
    await openSub(page, 'A', 1);
    await openSub(page, 'B', 1);
    await openSub(page, 'C', 1);
    await expect(box_.locator('[data-folder-open-no-room]')).toHaveCount(0);
    await expect(page.locator('.tab-canvas')).not.toContainText(/Not enough room/);
    near((await box(box_)).height, stored.height, 'the saved box');
    inside(await box(inPlace(box_, f.id('b'))), await box(box_), 0, 'B inside the box');
    const plain = box_.locator('[data-folder-too-small]');
    if ((await plain.count()) === 0) {
      await expect(inPlace(box_, f.id('c'))).toBeVisible();
      await expect(page.locator(`[data-node-id="${f.id('z')}"]`)).toBeVisible();
      inside(await box(page.locator(`[data-node-id="${f.id('z')}"]`).first()), await box(box_), 0, 'Zed inside the box');
    }
  });

  test('search reveal opens the chain in place, shows the page holding the tile at every level and focuses it', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      folder(id('f'), 'Outer', { x: 0, y: 0, w: 12, h: 9 }, [
        kid(id('a'), 'First'),
        folder(id('s'), 'Middle', null, [folder(id('s2'), 'Inner', null, [...kids(id, 30), kid(id('needle'), 'Needlefind')])])
      ], { display: 'collapsed' })
    ]);
    await page.goto(f.path);
    await expect(node(page, f.id('f'))).toHaveClass(/collapsed/);
    await page.keyboard.press('/');
    const input = page.getByRole('textbox', { name: /search tiles/i });
    await expect(input).toBeVisible();
    await input.fill('needlefind');
    await page.getByRole('button', { name: /Needlefind/ }).click({ modifiers: ['Shift'] }); // Shift: show it (a plain click opens the tile)
    const outer = node(page, f.id('f'));
    await expect(outer).toHaveAttribute('role', 'group');
    await expect(outer.locator('.folder-header h3')).toHaveText('Outer');
    const inner = inPlace(inPlace(outer, f.id('s')), f.id('s2'));
    await expect(inner).toBeVisible();
    await expect(header(inner)).toContainText('Inner');
    // Inner (31 items) is bigger than Middle's page: it pages its own items and shows the one holding Needlefind.
    await expect(inner.locator(`[data-node-id="${f.id('needle')}"]`)).toBeVisible();
    inside(await box(inner.locator(`[data-node-id="${f.id('needle')}"]`)), await box(outer), 0, 'Needlefind inside Outer');
    await expect(page.locator('[data-folder-open-no-room]')).toHaveCount(0);
    await expect.poll(() => page.evaluate((id) => !!document.activeElement?.closest(`[data-node-id="${id}"]`), f.id('needle'))).toBe(true);
  });

  test('edit mode: right-click on a folder open in place\'s bar is its own menu (Close; Edit edits it); never the draft', async ({ page, context }) => {
    const f = await importDash(page, context, services);
    await page.goto(f.path);
    // Opened in edit mode (entering it closes folders opened inside folders: one state for everyone).
    await enterEdit(page);
    await openSub(page, 'New folder', 3);
    const svc = node(page, f.id('svc'));
    const grip = async () => {
      const h = await box(header(inPlace(svc, f.id('nf'))));
      return { x: h.x + h.width * 0.4, y: h.y + h.height / 2 };
    };
    let g = await grip();
    await page.mouse.click(g.x, g.y, { button: 'right' });
    const menu = page.getByRole('menu');
    await expect(menu).toBeVisible();
    await expect(menu.getByRole('menuitem', { name: 'Open', exact: true })).toHaveCount(0);
    await menu.getByRole('menuitem', { name: 'Edit…', exact: true }).click();
    const dlg = page.getByRole('dialog', { name: 'Edit folder' });
    await expect(dlg.getByRole('textbox', { name: /^Name/ })).toHaveValue('New folder');
    await dlg.getByRole('button', { name: 'Cancel', exact: true }).click();
    await expect(dlg).toHaveCount(0);
    g = await grip();
    await page.mouse.click(g.x, g.y, { button: 'right' });
    await page.getByRole('menu').getByRole('menuitem', { name: 'Minimise', exact: true }).click();
    await expect(svc.locator('[data-open-in-place]')).toHaveCount(0);
    expect(await shown(page, f.id('svc'))).toEqual(['plex', 'nf'].map(f.id));
    await expect(page.getByRole('status').filter({ hasText: 'Unsaved changes' })).toHaveCount(0);
  });
});

test.describe('T1 (owner try): a new folder inside a folder resizes and moves inside the folder holding it', () => {
  test.use({ viewport: { width: 1280, height: 900 } });

  test('Add folder here after two tiles, open it in place: its handles never outline or set it past its parent; it still moves', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      folder(id('out'), 'Outer', { x: 0, y: 0, w: 18, h: 14 }, [kid(id('nf'), 'Netflix'), kid(id('sp'), 'Spotify')], { itemSizing: 'own' })
    ], true);
    await page.goto(f.path);
    await enterEdit(page);
    const out = node(page, f.id('out'));
    const outBody = out.locator(':scope > .folder-body');
    // The owner's way: right-click the empty space in Outer, Add folder here, Create.
    const ob = await box(outBody);
    await page.mouse.click(ob.x + ob.width - 20, ob.y + ob.height - 20, { button: 'right' });
    await page.getByRole('menuitem', { name: 'Add folder here' }).click();
    await page.getByRole('dialog').getByRole('button', { name: 'Create', exact: true }).click();
    await expect(page.getByRole('dialog')).toHaveCount(0);
    // Open it in place (it is the third item, after Netflix and Spotify).
    await page.getByRole('button', { name: /^New folder, (?:empty )?folder/ }).click();
    const nf = out.locator('[data-open-in-place]').first();
    await expect(nf).toBeVisible();
    const inner = async (what: string) => {
      const o = await box(outBody);
      const b = await box(nf);
      expect(b.x + b.width, `${what}: inside Outer (right)`).toBeLessThanOrEqual(o.x + o.width + 0.5);
      expect(b.y + b.height, `${what}: inside Outer (bottom)`).toBeLessThanOrEqual(o.y + o.height + 0.5);
      return b;
    };
    await inner('opened');
    const preview = page.locator('[data-max-preview]');
    const inOuter = async (what: string) => {
      const o = await box(outBody);
      const p = await preview.boundingBox();
      expect(p, `${what}: the outline is drawn`).not.toBeNull();
      expect(p!.x + p!.width, `${what}: the outline stays inside Outer (right)`).toBeLessThanOrEqual(o.x + o.width + 1);
      expect(p!.y + p!.height, `${what}: the outline stays inside Outer (bottom)`).toBeLessThanOrEqual(o.y + o.height + 1);
    };
    // Pressed: the outline it shows straight away (its stored maximum) is inside Outer — no jump past it.
    const c = await box(nf.locator(':scope > [data-resize="corner"]'));
    const c0 = { x: c.x + c.width / 2, y: c.y + c.height / 2 };
    await page.mouse.move(c0.x, c0.y);
    await page.mouse.down();
    await page.mouse.move(c0.x + 6, c0.y + 1);
    await expect(preview).toBeVisible();
    await inOuter('pressed');
    // Dragged far past Outer: it stops at Outer's edge.
    for (let i = 1; i <= 10; i++) await page.mouse.move(c0.x + 6 + 120 * i, c0.y + 1 + 80 * i);
    await inOuter('dragged far');
    // Never a silent stop (review fix 1): it says why, in true words — it sits after two tiles in its row.
    await expect(page.locator('[data-resize-readout]')).toContainText('as wide as there is room for from here; move it to the start of a row to make it wider');
    await page.mouse.up();
    await flourishesDone(page);
    await inner('after the drag');
    // Empty, it is still drawn as its one row; ticked, its new maximum stays outlined with its size, inside
    // Outer, and a note says what changed (review fix 2).
    const shownMax = nf.locator(':scope > [data-max-shown]');
    await expect(shownMax).toBeVisible();
    await expect(shownMax).toContainText(/^max \d+ × \d+$/);
    {
      const o = await box(outBody);
      const m = await box(shownMax);
      expect(m.x + m.width, 'the kept outline stays inside Outer').toBeLessThanOrEqual(o.x + o.width + 1);
      expect(m.y + m.height, 'the kept outline stays inside Outer').toBeLessThanOrEqual(o.y + o.height + 1);
    }
    // (Already at its room on both axes, that drag changed nothing: no step, no note.)
    // Back down to 1 x 1 and then up again: the handles keep working.
    const c1 = await box(nf.locator(':scope > [data-resize="corner"]'));
    await page.mouse.move(c1.x + c1.width / 2, c1.y + c1.height / 2);
    await page.mouse.down();
    for (let i = 1; i <= 10; i++) await page.mouse.move(c1.x + c1.width / 2 - 40 * i, c1.y + c1.height / 2 - 30 * i);
    await expect(page.locator('[data-resize-readout]')).toHaveText(/^1 × 1/);
    await page.mouse.up();
    await flourishesDone(page);
    await expect(nf.locator('[data-max-readout]')).toHaveText('max 1 × 1');
    await expect(nf.locator(':scope > [data-max-shown]')).toHaveText('max 1 × 1');
    // Empty, it still looks the same: a note says what changed.
    await expect(page.locator('.toast').filter({ hasText: '"New folder" now shows at most 1 × 1 tiles; it grows to that as you add tiles.' })).toBeVisible();
    // It still moves: dragged by its bar onto Netflix's place, it goes first.
    const h = await box(nf.locator(':scope > .inplace-header'));
    const nfx = await box(node(page, f.id('nf')));
    await page.mouse.move(h.x + h.width * 0.4, h.y + h.height / 2);
    await page.mouse.down();
    for (let i = 1; i <= 12; i++) await page.mouse.move(h.x + h.width * 0.4 + (nfx.x + 6 - h.x - h.width * 0.4) * i / 12, h.y + h.height / 2 + (nfx.y + nfx.height / 2 - h.y - h.height / 2) * i / 12);
    await page.mouse.up();
    await flourishesDone(page);
    await expect.poll(async () => (await shown(page, f.id('out')))[0]).not.toBe(f.id('nf'));
    await inner('after the move');
  });
});

test.describe('on a 390 x 844 phone: the same, at full width', () => {
  test.use({ viewport: { width: 390, height: 844 } });
  test('a folder open in place takes a full row inside the box, no sideways scroll, all its items inside it', async ({ page, context }) => {
    const f = await importDash(page, context, services);
    await page.goto(f.path);
    await openSub(page, 'New folder', 3);
    await openSub(page, 'Deeper', 1);
    const svc = node(page, f.id('svc'));
    const nf = inPlace(svc, f.id('nf'));
    const dp = inPlace(nf, f.id('deeper'));
    await expect(svc.locator('.folder-header h3')).toHaveText('Services');
    await expect(header(nf)).toContainText('New folder');
    await expect(header(dp)).toContainText('Deeper');
    inside(await box(nf), await box(svc.locator(':scope > .folder-body')), 8, 'New folder in Services');
    inside(await box(dp), await box(nf.locator(':scope > .inplace-body')), 0, 'Deeper in New folder');
    inside(await box(node(page, f.id('wiki'))), await box(dp), 2, 'Wiki inside Deeper');
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
    await header(dp).getByRole('button', { name: 'Minimise Deeper' }).click();
    await expect(dp).toHaveCount(0);
  });
});
