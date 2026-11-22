import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, flourishesDone } from '../helpers';

// Task 34: a closed folder's preview looks like what's inside. Each item is a miniature of how it looks
// open in the folder: a tile in its own colour (no bare icon), a folder inside it in its colour and shape
// with its own items' icons (never a plain folder glyph unless it is empty). In a real browser: the
// colours are the computed ones the page draws.

const made: string[] = [];
type Child = Record<string, unknown>;

async function importDash(page: Page, context: BrowserContext, children: (id: (s: string) => string) => Child[]) {
  const p = `fpm${Date.now().toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const dash = {
    id: id('dash'), name: `previews ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
    tabs: [{ id: id('tab'), name: 'Main', order: 0, root: { columns: 48, children: children(id) } }]
  };
  const doc = {
    format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard',
    config: { layoutVersion: 3, dashboards: [dash] }
  };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'fpm.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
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
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
      headers: { 'X-CSRF-Token': await getCsrfToken(context) }
    });
    expect(r.ok(), `cleanup: ${r.status()}`).toBeTruthy();
  }
});

const kid = (id: string, name: string, extra: Child = {}): Child => ({
  id, kind: 'tile', type: 'link', name, url: `https://${name.toLowerCase()}.example.lan/`, icon: 'mdi:lan', openMode: 'newtab', size: 'small', order: 0, ...extra
});

test('closing a folder shows a coloured tile and a nested folder as miniatures in their own colours', async ({ page, context }) => {
  const f = await importDash(page, context, (id) => [{
    id: id('svc'), kind: 'folder', name: 'Services', display: 'expanded', shape: 'rounded', size: 'medium', contentSize: 'small',
    color: '#8b5cf6', itemSizing: 'one', placement: { x: 0, y: 0, w: 32, h: 13 },
    content: { children: [
      {
        id: id('long'), kind: 'folder', name: 'this folder has a much longer name', display: 'collapsed', shape: 'folder-flat',
        color: '#16a34a', size: 'medium', contentSize: 'medium',
        content: { children: [kid(id('yt'), 'YouTube', { icon: 'mdi:youtube' }), kid(id('gh'), 'GitHub', { icon: 'mdi:github' })] }
      },
      kid(id('red'), 'Red', { color: '#dc2626', iconOpacity: 0.5 })
    ] }
  }]);
  await page.goto(f.path);
  const svc = page.locator(`.tab-canvas [data-node-id="${f.id('svc')}"]`);
  await expect(svc).toHaveAttribute('role', 'group');
  await svc.locator(`[data-folder-title-close="${f.id('svc')}"]`).click();
  const face = svc.locator('.folder-collapsed-tile');
  await expect(face).toBeVisible();
  await flourishesDone(page);

  // The tile: a mini tile in its own colour (red), its icon at its icon opacity, its name only as a label.
  const red = face.locator('[data-mini="tile"]');
  await expect(red).toHaveAttribute('aria-label', 'Red');
  const redLook = await red.evaluate((m) => ({
    bg: getComputedStyle(m.querySelector('[data-mini-bg]')!).backgroundColor,
    icon: getComputedStyle(m.querySelector('[data-mini-icon]')!).opacity,
    box: m.getBoundingClientRect().width
  }));
  // The fill is the red the full tile draws (textColourOn may darken it a little for its text): red, not grey or purple.
  const [r, g, b] = redLook.bg.match(/\d+/g)!.map(Number);
  expect(r, `mini tile fill ${redLook.bg}`).toBeGreaterThan(150);
  expect(g).toBeLessThan(80);
  expect(b).toBeLessThan(80);
  expect(redLook.icon).toBe('0.5');
  expect(redLook.box).toBeGreaterThan(10);

  // The folder inside: its own colour (green) on its Flat shape, YouTube and GitHub inside, no plain glyph.
  const mini = face.locator('[data-mini="folder"]');
  await expect(mini).toHaveAttribute('data-mini-inside', 'items');
  await expect(mini.locator('[data-folder-shape="folder-flat"]')).toHaveCount(1);
  const fills = await mini.locator('[data-folder-shape] path.panel').evaluateAll((ps) => ps.map((p) => getComputedStyle(p).fill));
  expect(fills.length).toBeGreaterThan(0);
  for (const fill of fills) {
    const [fr, fg, fb] = fill.match(/\d+/g)!.map(Number);
    expect(fg, `nested folder panel ${fill} is green`).toBeGreaterThan(fr);
    expect(fg).toBeGreaterThan(fb);
  }
  await expect(mini.locator('.mini-item svg')).toHaveCount(2);
  await expect(mini.locator('[data-mini-glyph]')).toBeHidden();
});

test('Fit to contents (edit mode, the folder\'s menu) makes "Services" its smallest size, then says it already fits; Undo puts it back', async ({ page, context }) => {
  const f = await importDash(page, context, (id) => [{
    id: id('svc'), kind: 'folder', name: 'Services', display: 'expanded', shape: 'rounded', size: 'medium', contentSize: 'small',
    color: '#8b5cf6', placement: { x: 0, y: 0, w: 32, h: 13 },
    content: { children: [kid(id('a'), 'Alpha'), kid(id('b'), 'Bravo'), kid(id('c'), 'Charlie')] }
  }]);
  await page.goto(f.path);
  await page.locator('[aria-label="Enter edit mode"]').click();
  // Measured once the editor is up: entering edit mode draws the canvas again, so the view-mode folder
  // measured sooner can be gone by then (no box; the full run caught that race).
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
  const svc = page.locator(`.tab-canvas [data-node-id="${f.id('svc')}"]`);
  await expect(svc).toBeVisible();
  const before = await svc.boundingBox();
  expect(before, 'Services is drawn in edit mode').not.toBeNull();
  await svc.locator(':scope > .folder-header h3').click({ button: 'right' });
  await page.getByRole('menu').getByRole('menuitem', { name: 'Fit to contents' }).click();
  await flourishesDone(page);
  // Three Small items in one row: 3 x 2 + 2 columns of padding = 8 columns, at the Small minimum's height.
  await expect.poll(async () => (await svc.boundingBox())!.width).toBeLessThan(before!.width * 0.4);
  // Every item still shows, on one page: no page bar (M-5).
  for (const k of ['a', 'b', 'c']) await expect(svc.locator(`[data-node-id="${f.id(k)}"]`)).toBeVisible();
  await expect(svc.locator('[data-page-bar]')).toHaveCount(0);
  await expect(svc.getByRole('navigation')).toHaveCount(0);
  // Already fits: the menu says so on the item, and choosing it changes nothing.
  await svc.locator(':scope > .folder-header h3').click({ button: 'right' });
  const again = page.getByRole('menu').getByRole('menuitem', { name: 'Fit to contents' });
  await expect(again).toHaveAttribute('title', 'Already fits its contents.');
  await page.keyboard.press('Escape');
  await page.keyboard.press('Control+z');
  await flourishesDone(page);
  await expect.poll(async () => Math.round((await svc.boundingBox())!.width)).toBe(Math.round(before!.width));
});

test('a preview dot is drawn scaled on its mini tile, and only where it is drawn is its status asked for', async ({ page, context }) => {
  const checked = (id: string, name: string): Child => kid(id, name, { statusCheck: { enabled: true, type: 'http' } });
  const f = await importDash(page, context, (id) => [
    {
      id: id('big'), kind: 'folder', name: 'Big', display: 'collapsed', shape: 'rounded', size: 'large', contentSize: 'medium',
      placement: { x: 0, y: 0, w: 16, h: 12 }, content: { children: [checked(id('b1'), 'Bone')] }
    },
    {
      // A Small 3 x 3 preview: its cells are under 16 px, so no dot is drawn, mounted or polled.
      id: id('small'), kind: 'folder', name: 'Small', display: 'collapsed', shape: 'rounded', size: 'small', contentSize: 'medium',
      minimisedIcon: 'contents9', placement: { x: 20, y: 0, w: 16, h: 12 },
      content: { children: [checked(id('s1'), 'Sone'), checked(id('s2'), 'Stwo'), checked(id('s3'), 'Sthree')] }
    }
  ]);
  const asked = new Set<string>();
  page.on('request', (r) => {
    const u = new URL(r.url());
    if (u.pathname === '/api/status') for (const v of u.searchParams.getAll('id')) asked.add(v);
    else if (u.pathname.startsWith('/api/status/')) asked.add(decodeURIComponent(u.pathname.slice('/api/status/'.length)));
  });
  await page.goto(f.path);
  const big = page.locator(`.tab-canvas [data-node-id="${f.id('big')}"] .folder-collapsed-tile`);
  const wrap = big.locator('[data-mini-wrap]');
  const dot = wrap.locator('[data-mini-dot="status"] .status-badge');
  await expect(dot).toBeVisible();
  // The dot is about 38% of the mini, inside it (M-3: never stretched to the mini's size).
  const wb = (await wrap.boundingBox())!;
  const db = (await dot.boundingBox())!;
  expect(db.width / wb.width).toBeGreaterThan(0.25);
  expect(db.width / wb.width).toBeLessThan(0.5);
  expect(db.x).toBeGreaterThanOrEqual(wb.x - 1);
  expect(db.x + db.width).toBeLessThanOrEqual(wb.x + wb.width + 1);
  expect(db.y).toBeGreaterThanOrEqual(wb.y - 1);
  await expect.poll(() => asked.has(f.id('b1'))).toBe(true);
  // The small folder's 3 x 3 preview: a dot is mounted only on a mini drawn at least 16 px wide, and only
  // those tiles' status is asked for (a hidden or tiny one costs the server nothing).
  const small = page.locator(`.tab-canvas [data-node-id="${f.id('small')}"] .folder-collapsed-tile`);
  await expect(small.locator('[data-mini="tile"]')).toHaveCount(3);
  await flourishesDone(page);
  const minis = await small.locator('[data-mini-wrap]').evaluateAll((ws) => ws.map((w) => ({
    id: w.querySelector('[data-mini]')!.getAttribute('data-mini-id')!,
    width: w.getBoundingClientRect().width,
    dot: !!w.querySelector('[data-mini-dot]')
  })));
  expect(minis.some((m) => m.width < 16), `some minis are under 16 px: ${JSON.stringify(minis)}`).toBe(true);
  for (const m of minis) {
    expect(m.dot, `${m.id} (${m.width} px)`).toBe(m.width >= 16);
    if (!m.dot) expect(asked.has(m.id), `${m.id} not asked for`).toBe(false);
  }
});
