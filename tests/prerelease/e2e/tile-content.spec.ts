import { test, expect, type Page, type BrowserContext, type Locator } from './fixtures';
import * as fs from 'node:fs';
import * as path from 'node:path';
import { getCsrfToken, flourishesDone, folderButtonName, seedDashboard, pairComputer, removeComputer } from '../helpers';
import type { Item as WireItem, Folder, Link } from '../../../frontend/src/lib/generated/wire';

// Tiles and minimised folders use their space by ONE rule (name at the top, one description line
// reserved under the icon, the icon taking the rest). Synthetic data; needs real layout.
// HOPS_SHOTS_DIR (test-harness switch, not an app setting): also save before/after screenshots there.

const SHOTS = process.env.HOPS_SHOTS_DIR || '';
const SHOT_TAG = process.env.HOPS_SHOTS_TAG || 'after';

let seq = 0;
const made: string[] = [];
const computers: string[] = []; // paired by a test, removed after its dashboards (a computer a tile uses can't be removed)
// The wire form (data rework §4.1), seeded through seedDashboard. A place is given in 3.1's 24-column cells and
// doubled onto the 48-column grid; a tile is placed by its corner (its Size is its span).
const tile = (id: string, name: string, size: WireItem['size'], box: { x: number; y: number } | null, extra: Partial<WireItem> = {}, link: Partial<Link> = {}): WireItem => ({
  id, kind: 'link', name, icon: 'mdi:home-assistant', size, ...(box ? { placement: { x: 2 * box.x, y: 2 * box.y } } : {}),
  link: { url: `https://${name.toLowerCase().replace(/\W/g, '')}.example.lan/`, openMode: 'newtab', statusCheck: false, ...link }, ...extra
});
/** A minimised folder holding four tiles; `part` its folder settings, `item` its own look. */
const mini = (id: string, name: string, size: WireItem['size'], x: number, y: number, part: Partial<Folder> = {}, item: Partial<WireItem> = {}): WireItem => {
  const span = size === 'small' ? 1 : size === 'large' ? 4 : 2;
  return {
    id, kind: 'folder', name, size, placement: { x: 2 * x, y: 2 * y, w: 2 * Math.max(2, span), h: 2 * Math.max(3, span) }, ...item,
    folder: { open: false, shape: 'rounded', showTitle: true, stopsStatusChecks: false, contentSize: 'small',
      items: ['Alpha', 'Beta', 'Gamma', 'Delta'].map((n, i) => tile(`${id}-k${i}`, n, 'medium', null, { icon: ['mdi:lan', 'mdi:server', 'mdi:router', 'mdi:database'][i] })), ...part }
  };
};

async function importOk(page: Page, context: BrowserContext, children: (id: (s: string) => string) => WireItem[]) {
  const p = `tc${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const d = await seedDashboard(page, context, `content ${p}`, `/${p}`, [{ id: id('tab'), name: 'Main', stopsStatusChecks: false, items: children(id) }]);
  made.push(d.id);
  return { path: d.path, id, dashId: d.id };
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
  while (computers.length) await removeComputer(page, context, computers.pop()!);
});

/** Every size beside each other: tiles with and without a description, minimised folders (Icons inside, Its own icon, a tab shape). */
const showcase = (id: (s: string) => string): WireItem[] => [
  tile(id('l1'), 'WARP', 'large', { x: 0, y: 0 }),
  tile(id('l2'), 'VISTA', 'large', { x: 4, y: 0 }, { description: 'Vision and stats' }),
  mini(id('lf'), 'Ulanzi Matrix', 'large', 8, 0),
  mini(id('lo'), 'Servers', 'large', 12, 0, { minimisedIcon: 'own' }, { icon: 'mdi:folder-home' }),
  tile(id('l3'), 'HomeAssistant', 'large', { x: 16, y: 0 }),
  mini(id('lt'), 'Paper folder', 'large', 20, 0, { shape: 'folder-paper' }),
  tile(id('m1'), 'WARP', 'medium', { x: 0, y: 4 }),
  tile(id('m2'), 'VISTA', 'medium', { x: 2, y: 4 }, { description: 'Vision and stats' }),
  mini(id('mf'), 'Ulanzi Matrix', 'medium', 4, 4),
  mini(id('mo'), 'Servers', 'medium', 6, 4, { minimisedIcon: 'own' }, { icon: 'mdi:folder-home' }),
  tile(id('m3'), 'HomeAssistant', 'medium', { x: 8, y: 4 }),
  mini(id('mt'), 'Paper folder', 'medium', 10, 4, { shape: 'folder-paper' }),
  tile(id('s1'), 'WARP', 'small', { x: 0, y: 7 }),
  tile(id('s2'), 'VISTA', 'small', { x: 1, y: 7 }, { description: 'Vision and stats' }),
  mini(id('sf'), 'Ulanzi Matrix', 'small', 2, 7),
  mini(id('so'), 'Servers', 'small', 4, 7, { minimisedIcon: 'own' }, { icon: 'mdi:folder-home' }),
  tile(id('s3'), 'HomeAssistant', 'small', { x: 6, y: 7 }),
  tile(id('s4'), 'Home Assistant Server', 'small', { x: 7, y: 7 }),
  mini(id('st'), 'Paper folder', 'small', 8, 7, { shape: 'folder-paper' }),
  {
    id: id('box'), kind: 'folder', name: 'Home Automation', size: 'medium', placement: { x: 0, y: 20, w: 44, h: 12 },
    folder: { open: true, shape: 'rounded', showTitle: true, stopsStatusChecks: false, contentSize: 'large', items: [
      tile(id('b1'), 'HomeAssistant', 'large', null), tile(id('b2'), 'WARP', 'large', null), tile(id('b3'), 'HALo', 'large', null),
      tile(id('b4'), 'HAV5', 'large', null), tile(id('b5'), 'VISTA', 'large', null, { description: 'VISTA' })
    ] }
  }
];

const node = (page: Page, id: string) => page.locator(`.tab-canvas [data-node-id="${id}"]`).first();

async function shot(page: Page, name: string) {
  if (!SHOTS) return;
  fs.mkdirSync(SHOTS, { recursive: true });
  await page.screenshot({ path: path.join(SHOTS, `${SHOT_TAG}-${name}.png`), fullPage: true });
}

async function open(page: Page, p: string) {
  await page.goto(p);
  await expect(page.locator('.tab-canvas').first()).toBeVisible();
  await flourishesDone(page);
  await page.evaluate(() => document.fonts.ready);
}

type Rect = { x: number; y: number; width: number; height: number };
const inside = (r: Rect, box: Rect, slack = 1) =>
  r.x >= box.x - slack && r.y >= box.y - slack && r.x + r.width <= box.x + box.width + slack && r.y + r.height <= box.y + box.height + slack;

/** Every drawn part of every tile and minimised folder (name, icon, description) inside its box. */
async function contentStaysInside(page: Page) {
  const bad = await page.evaluate(() => {
    const out: string[] = [];
    for (const box of Array.from(document.querySelectorAll('.tab-canvas .tc-box'))) {
      const b = box.getBoundingClientRect();
      for (const part of Array.from(box.querySelectorAll('.tc-name, .tc-icon, .tc-desc'))) {
        const r = part.getBoundingClientRect();
        if (r.width === 0 && r.height === 0) continue;
        if (getComputedStyle(part).display === 'none') continue;
        if (r.left < b.left - 1 || r.top < b.top - 1 || r.right > b.right + 1 || r.bottom > b.bottom + 1) {
          out.push(`${box.closest('[data-node-id]')?.getAttribute('data-node-id')} ${part.className}: ${JSON.stringify(r)} outside ${JSON.stringify(b)}`);
        }
      }
    }
    return out;
  });
  expect(bad, 'content spilled out of its tile').toEqual([]);
}

const iconOf = (page: Page, id: string) => node(page, id).locator('.tc-icon').first();

test.describe('tile content uses the tile', () => {
  test.use({ viewport: { width: 1640, height: 1100 } });

  test('one rule: icons line up with or without a description; minimised folders match tiles; Small folders show their name', async ({ page, context }) => {
    const f = await importOk(page, context, showcase);
    await open(page, f.path);
    for (const [a, b] of [['l1', 'l2'], ['m1', 'm2'], ['s1', 's2']]) {
      const ra = (await iconOf(page, f.id(a)).boundingBox())!;
      const rb = (await iconOf(page, f.id(b)).boundingBox())!;
      expect(Math.abs(ra.y - rb.y), `${a}/${b}: the icon does not move for a description`).toBeLessThan(1);
      expect(Math.abs(ra.height - rb.height), `${a}/${b}: the icon keeps its size`).toBeLessThan(1);
    }
    // A Rounded minimised folder: its name and preview where a tile's name and icon are.
    // (Small: beside a tile whose name also takes two lines.)
    for (const [t, fo] of [['l1', 'lf'], ['m1', 'mf'], ['s4', 'sf']]) {
      const ti = (await iconOf(page, f.id(t)).boundingBox())!;
      const fi = (await iconOf(page, f.id(fo)).boundingBox())!;
      expect(Math.abs(ti.height - fi.height), `${fo}: the preview takes the icon's share`).toBeLessThan(2);
      const tn = node(page, f.id(t)).locator('.tc-name');
      const fn = node(page, f.id(fo)).locator('.tc-name');
      await expect(fn).toBeVisible();
      const [tfs, ffs] = await Promise.all([tn.evaluate((e) => getComputedStyle(e).fontSize), fn.evaluate((e) => getComputedStyle(e).fontSize)]);
      expect(ffs, `${fo}: the name is a tile's size`).toBe(tfs);
    }
    // The icon takes the tile's height less the name and ONE reserved description line: no tall empty band
    // under it on a tile without a description (it was 27% of a Large tile).
    for (const k of ['l1', 'm1']) {
      const band = await node(page, f.id(k)).evaluate((cell) => {
        const tc = cell.querySelector('.tc') as HTMLElement;
        const box = tc.getBoundingClientRect();
        const icon = cell.querySelector('.tc-icon')!.getBoundingClientRect();
        const content = box.bottom - parseFloat(getComputedStyle(tc).paddingBottom);
        return { inBox: (content - icon.bottom) / box.height, toEdge: (box.bottom - icon.bottom) / box.height, icon: icon.height / box.height };
      });
      console.log(`${k} at 100%: icon ${(band.icon * 100).toFixed(1)}% of the tile; empty band under it ${(band.inBox * 100).toFixed(1)}% (to the edge ${(band.toEdge * 100).toFixed(1)}%)`);
      expect(band.inBox, `${k}: the band under the icon is one description line`).toBeLessThanOrEqual(0.13);
      expect(band.icon, `${k}: the icon fills the tile`).toBeGreaterThan(0.55);
    }
    // A Small minimised folder's preview stays readable (Rounded and a tab shape): at least 12 px a cell.
    for (const k of ['sf', 'st']) {
      const cells = await node(page, f.id(k)).locator('.preview-cell').evaluateAll((els) =>
        els.filter((e) => getComputedStyle(e).display !== 'none').map((e) => Math.min(e.getBoundingClientRect().width, e.getBoundingClientRect().height)));
      console.log(`${k}: preview cells ${cells.map((c) => c.toFixed(1)).join(', ')} px`);
      expect(cells.length, `${k}: shows icons`).toBeGreaterThanOrEqual(2);
      for (const c of cells) expect(c, `${k}: a preview cell is readable`).toBeGreaterThanOrEqual(12);
    }
    // "HomeAssistant" at Small breaks between its words ("Home / Assistant"), never mid-word.
    const lines = await node(page, f.id('s3')).locator('.tc-name').evaluate((el) => {
      const r = document.createRange();
      const t = el.childNodes;
      const tops = new Map<number, string>();
      for (const n of Array.from(t)) {
        if (n.nodeType !== Node.TEXT_NODE || !n.textContent?.trim()) continue;
        r.selectNodeContents(n);
        const top = Math.round(r.getClientRects()[0]?.top ?? 0);
        tops.set(top, (tops.get(top) ?? '') + n.textContent);
      }
      return [...tops.values()];
    });
    expect(lines.join('|').replace(/\s/g, '')).toMatch(/^(Home\|Assistant|HomeAssistant)$/);
    await contentStaysInside(page);
  });

  test('Large and Medium descriptions show (at least one whole line) in the line reserved for them', async ({ page, context }) => {
    const f = await importOk(page, context, showcase);
    await open(page, f.path);
    for (const k of ['l2', 'm2']) {
      const d = node(page, f.id(k)).locator('.tc-desc');
      await expect(d, `${k}: its description shows`).toBeVisible();
      const lh = await d.evaluate((e) => ({ h: e.getBoundingClientRect().height, l: parseFloat(getComputedStyle(e).lineHeight) }));
      expect(lh.h, `${k}: at least one whole line`).toBeGreaterThanOrEqual(lh.l - 0.5);
    }
  });

  test('a minimised tab-shaped folder carries its name IN its tab (Large, Medium); its preview takes the whole body', async ({ page, context }) => {
    const SHAPES = ['folder-paper', 'folder-outline'];
    const f = await importOk(page, context, (id) => [
      ...SHAPES.flatMap((shape, i) => [
        mini(id(`l${i}`), 'Ulanzi Matrix', 'large', i * 4, 0, { shape }),
        mini(id(`m${i}`), 'Ulanzi Matrix', 'medium', 8 + i * 2, 0, { shape })
      ]),
      mini(id('lr'), 'Ulanzi Matrix', 'large', 12, 0),
      mini(id('mr'), 'Ulanzi Matrix', 'medium', 16, 0)
    ]);
    await open(page, f.path);
    for (const [k, rounded] of SHAPES.flatMap((_, i) => [[`l${i}`, 'lr'], [`m${i}`, 'mr']])) {
      const tab = page.locator(`[data-folder-mini-tab="${f.id(k)}"]`);
      await expect(tab, `${k}: its name is in the tab`).toBeVisible();
      await expect(tab).toHaveAttribute('aria-hidden', 'true');
      const tb = (await tab.boundingBox())!;
      const name = (await tab.locator('.tab-name').boundingBox())!;
      const tile = (await node(page, f.id(k)).boundingBox())!;
      expect(inside(name, tb), `${k}: the name sits inside the tab's box`).toBe(true);
      expect(Math.abs(tb.y - tile.y), `${k}: the tab is at the tile's top`).toBeLessThan(2);
      const fs = await tab.evaluate((e) => parseFloat(getComputedStyle(e).fontSize));
      expect(fs, `${k}: a readable name`).toBeGreaterThanOrEqual(10);
      // No second copy of the name in the body; the preview fills it, bigger than a Rounded tile's beside it.
      await expect(node(page, f.id(k)).locator('.tc-name')).toHaveCount(0);
      const pv = (await iconOf(page, f.id(k)).boundingBox())!;
      const pr = (await iconOf(page, f.id(rounded)).boundingBox())!;
      console.log(`${k}: tab ${tb.height.toFixed(0)}px, name ${fs}px; preview ${pv.height.toFixed(1)}px vs Rounded ${pr.height.toFixed(1)}px`);
      expect(pv.height, `${k}: the preview grows into the body`).toBeGreaterThan(pr.height);
      // The tile keeps its one accessible name.
      await expect(node(page, f.id(k)).getByRole('button', { name: folderButtonName('Ulanzi Matrix', 4) })).toHaveCount(1);
    }
    await contentStaysInside(page);
  });

  test('screenshot: every tab shape minimised at Large, Medium and Small beside a tile, and open', async ({ page, context }) => {
    test.skip(!SHOTS, 'screenshots only (HOPS_SHOTS_DIR)');
    const SHAPES = ['simple-tab', 'folder-flat', 'folder-paper', 'folder-outline', 'folder-cartoon', 'folder-open'];
    const f = await importOk(page, context, (id) => SHAPES.flatMap((shape, i) => {
      const y = i * 5;
      return [
        tile(id(`t${i}`), 'WARP', 'large', { x: 0, y }),
        mini(id(`l${i}`), shape, 'large', 4, y, { shape }),
        tile(id(`tm${i}`), 'WARP', 'medium', { x: 8, y }),
        mini(id(`m${i}`), shape, 'medium', 10, y, { shape }),
        tile(id(`ts${i}`), 'WARP', 'small', { x: 12, y }),
        mini(id(`s${i}`), shape, 'small', 13, y, { shape }),
        { ...mini(id(`o${i}`), shape, 'small', 15, y, { shape, open: true }), placement: { x: 30, y: 2 * y, w: 18, h: 8 } }
      ];
    }));
    await page.setViewportSize({ width: 1640, height: 2400 });
    await open(page, f.path);
    await shot(page, 'tab-folders-1640');
  });

  test('phone: the same rule inside the phone tiles; nothing spills', async ({ page, context }) => {
    await page.setViewportSize({ width: 390, height: 1400 });
    const f = await importOk(page, context, showcase);
    await open(page, f.path);
    await contentStaysInside(page);
    await shot(page, 'phone-390');
  });

  test('screenshots of every size (before/after)', async ({ page, context }) => {
    const f = await importOk(page, context, showcase);
    await open(page, f.path);
    await shot(page, 'sizes-1640');
    if (SHOTS) {
      // A Large row with and without descriptions, side by side, at 100%.
      const a = (await node(page, f.id('l1')).boundingBox())!;
      const b = (await node(page, f.id('l3')).boundingBox())!;
      await page.screenshot({ path: path.join(SHOTS, `${SHOT_TAG}-no-desc-large-100.png`), clip: { x: a.x - 4, y: a.y - 4, width: b.x + b.width - a.x + 8, height: a.height + 8 } });
    }
    await page.setViewportSize({ width: 1920, height: 1200 });
    await flourishesDone(page);
    await shot(page, 'sizes-1920');
  });
  // A tile's dot (a remote script tile's computer dot, a link tile's status dot) never covers its name, at Small, 1½×
  // and Medium. The two kinds are separate tests: a remote script tile can only be seeded on a computer HOPS has
  // paired.
  const NAME = 'Wireless Access Point Controller';
  const sizes = ['small', 'smallplus', 'medium'] as const;
  async function dotsClearTheName(page: Page, f: { path: string; id: (s: string) => string }, kind: 'sc' | 'lk') {
    await open(page, f.path);
    // Two window widths: a cell scales with the window, the dot's size follows the tile's size, not its pixels.
    for (const vw of [1280, 2560]) {
    await page.setViewportSize({ width: vw, height: 1100 });
    await flourishesDone(page);
    for (const sz of sizes) {
      {
        const t = node(page, f.id(`${kind}-${sz}`));
        const label = `${kind} ${sz} @${vw}`;
        const dot = t.locator('[data-testid="script-dot"], .status-badge').first();
        await expect(dot, `${label}: the dot is drawn`).toBeVisible();
        const [d, box] = [(await dot.boundingBox())!, (await t.boundingBox())!];
        // Small and Small+ draw the small dot (14 px), Medium the usual one (20 px), at any window width.
        const want = sz === 'medium' ? 20 : 14;
        expect(Math.abs(d.width - want), `${label}: the dot is ${want} px, not ${d.width}`).toBeLessThanOrEqual(1);
        expect(inside(d, box, 0.5), `${label}: the dot is inside the tile`).toBe(true);
        const rects: Rect[] = await t.locator('.tc-name').evaluate((el) => {
          const out: Rect[] = [];
          // Only what is drawn: a one-line name wider than its box is cut (ellipsis) at the content box.
          const cs = getComputedStyle(el);
          const eb = el.getBoundingClientRect();
          const lo = eb.left + parseFloat(cs.paddingLeft), hi = eb.right - parseFloat(cs.paddingRight);
          const w = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
          for (let n = w.nextNode(); n; n = w.nextNode()) {
            const r = document.createRange();
            r.selectNodeContents(n);
            for (const c of Array.from(r.getClientRects())) {
              const x0 = Math.max(c.left, lo), x1 = Math.min(c.right, hi);
              if (x1 > x0) out.push({ x: x0, y: c.y, width: x1 - x0, height: c.height });
            }
          }
          return out;
        });
        expect(rects.length, `${label}: the name has text`).toBeGreaterThan(0);
        for (const r of rects) {
          const hit = r.x < d.x + d.width - 0.5 && r.x + r.width > d.x + 0.5 && r.y < d.y + d.height - 0.5 && r.y + r.height > d.y + 0.5;
          expect(hit, `${label}: name text ${JSON.stringify(r)} must clear the dot ${JSON.stringify(d)}`).toBe(false);
        }
        if (sz !== 'medium') {
          expect(Math.max(...rects.map((r) => r.width)), `${label}: the name still shows 3+ characters on a line`).toBeGreaterThanOrEqual(18);
        }
      }
    }
    await shot(page, `dot-${kind}-${vw}`);
    }
  }

  test('a link tile\'s status dot never covers its name, at Small, 1½× and Medium', async ({ page, context }) => {
    const f = await importOk(page, context, (id) => sizes.map((sz, i) =>
      tile(id(`lk-${sz}`), NAME, sz, null, { placement: { x: i * 5, y: 5 } }, { statusCheck: true, timeoutSeconds: 10, upCodes: [{ from: 200, to: 299 }] })));
    await dotsClearTheName(page, f, 'lk');
  });

  test('a remote script tile\'s computer dot never covers its name, at Small, 1½× and Medium', async ({ page, context }) => {
    // A computer paired through HOPS's own routes that never connects: its dot is red, no helper needed.
    const computer = await pairComputer(page, context, 'e2e-dots.example.lan');
    computers.push(computer);
    const f = await importOk(page, context, (id) => sizes.map((sz, i): WireItem => ({
      id: id(`sc-${sz}`), kind: 'script', name: NAME, icon: 'mdi:script-text-play-outline', size: sz, placement: { x: i * 5, y: 0 },
      script: { computer, action: 'say-hello', showOutput: true, whenClicked: 'run', signedInOnly: true }
    })));
    await dotsClearTheName(page, f, 'sc');
    for (const sz of sizes) await expect(node(page, f.id(`sc-${sz}`)).getByTestId('script-dot')).toHaveAttribute('data-look', 'offline');
  });
});
