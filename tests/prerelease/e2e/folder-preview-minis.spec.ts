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
  const svc = page.locator(`.tab-canvas [data-node-id="${f.id('svc')}"]`);
  await expect(svc).toBeVisible();
  const before = (await svc.boundingBox())!;
  await svc.locator(':scope > .folder-header h3').click({ button: 'right' });
  await page.getByRole('menu').getByRole('menuitem', { name: 'Fit to contents' }).click();
  await flourishesDone(page);
  // Three Small items in one row: 3 x 2 + 2 columns of padding = 8 columns, at the Small minimum's height.
  await expect.poll(async () => (await svc.boundingBox())!.width).toBeLessThan(before.width * 0.4);
  // Already fits: the menu says so on the item, and choosing it changes nothing.
  await svc.locator(':scope > .folder-header h3').click({ button: 'right' });
  const again = page.getByRole('menu').getByRole('menuitem', { name: 'Fit to contents' });
  await expect(again).toHaveAttribute('title', 'Already fits its contents.');
  await page.keyboard.press('Escape');
  await page.keyboard.press('Control+z');
  await flourishesDone(page);
  await expect.poll(async () => Math.round((await svc.boundingBox())!.width)).toBe(Math.round(before.width));
});
